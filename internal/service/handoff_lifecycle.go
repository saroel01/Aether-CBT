package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
)

// ErrHandoffConflict means the local session and the authenticated transfer do
// not agree. Callers must not silently accept or overwrite it.
var ErrHandoffConflict = errors.New("handoff does not match local authority")

// Handoff is the local record of a wave transfer. ID denotes the same transfer
// everywhere; SessionID and TenantID are local database references only. PeerID
// is the lowercase hex SHA-256 fingerprint of the pinned public identity.
type Handoff struct {
	ID, PeerID, SnapshotDigest string
	TenantID, SessionID        int64
}

type HandoffLifecycle struct {
	DB *sql.DB
}

type handoffStep struct {
	direction, before, after string
}

// HandoffHook runs inside the same write transaction as the authority update.
// It may validate the data snapshot or write imported SQL rows, but must not
// expose irreversible external effects. The caller must authenticate the
// envelope, its direction, and the currently trusted peer before using these
// operations. This layer deliberately exposes no HTTP or file I/O.
type HandoffHook func(context.Context, *sql.Tx) error

func (s HandoffLifecycle) Prepare(ctx context.Context, h Handoff, hook HandoffHook) error {
	return s.create(ctx, h, "source", "prepared", hook)
}

func (s HandoffLifecycle) Stage(ctx context.Context, h Handoff, hook HandoffHook) error {
	return s.create(ctx, h, "destination", "imported", hook)
}

// StageProvisioned binds a fresh session and its authority atomically. The
// caller supplies authenticated source metadata; provision must write only to
// tx and return the new local session ID. It is not called during a replay of
// an identical prepared transfer.
func (s HandoffLifecycle) StageProvisioned(ctx context.Context, h Handoff, provision func(context.Context, *sql.Tx) (int64, error)) (int64, error) {
	if h.SessionID != 0 || provision == nil {
		return 0, ErrHandoffConflict
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var existing Handoff
	var direction, state string
	err = tx.QueryRowContext(ctx, `SELECT id,peer_id,snapshot_digest,tenant_id,session_id,direction,state
		FROM exam_handoff WHERE id=?`, h.ID).Scan(&existing.ID, &existing.PeerID, &existing.SnapshotDigest, &existing.TenantID, &existing.SessionID, &direction, &state)
	if err == nil {
		h.SessionID = existing.SessionID
		if h != existing || direction != "destination" || state != "imported" {
			return 0, ErrHandoffConflict
		}
		return h.SessionID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	h.SessionID, err = provision(ctx, tx)
	if err != nil {
		return 0, err
	}
	if err = createHandoffInTx(ctx, tx, h, "destination", "imported", nil); err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return h.SessionID, nil
}

func (s HandoffLifecycle) Assign(ctx context.Context, h Handoff, revalidate HandoffHook) error {
	if revalidate == nil {
		return ErrHandoffConflict
	}
	return s.advance(ctx, h, handoffStep{"source", "prepared", "assigned"}, "", revalidate)
}

func (s HandoffLifecycle) Abandon(ctx context.Context, h Handoff) error {
	return s.advance(ctx, h, handoffStep{"source", "prepared", "abandoned"}, "", nil)
}

func (s HandoffLifecycle) Activate(ctx context.Context, h Handoff, revalidate HandoffHook) error {
	if revalidate == nil {
		return ErrHandoffConflict
	}
	return s.advance(ctx, h, handoffStep{"destination", "imported", "active"}, "", revalidate)
}

func (s HandoffLifecycle) Seal(ctx context.Context, h Handoff, digest string, checkDrained HandoffHook) error {
	if !validHandoffDigest(digest) || checkDrained == nil {
		return ErrHandoffConflict
	}
	return s.advance(ctx, h, handoffStep{"destination", "active", "sealed"}, digest, checkDrained)
}

func (s HandoffLifecycle) AcceptReturn(ctx context.Context, h Handoff, digest string, writeResults HandoffHook) error {
	if !validHandoffDigest(digest) || writeResults == nil {
		return ErrHandoffConflict
	}
	return s.advance(ctx, h, handoffStep{"source", "assigned", "returned"}, digest, writeResults)
}

func validHandoffDigest(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size && hex.EncodeToString(decoded) == value
}

func (h Handoff) valid() bool {
	b, err := hex.DecodeString(h.ID)
	return err == nil && len(b) == 16 && hex.EncodeToString(b) == h.ID &&
		h.TenantID > 0 && h.SessionID > 0 && validHandoffDigest(h.PeerID) && validHandoffDigest(h.SnapshotDigest)
}

func (s HandoffLifecycle) create(ctx context.Context, h Handoff, direction, state string, hook HandoffHook) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := createHandoffInTx(ctx, tx, h, direction, state, hook); err != nil {
		return err
	}
	return tx.Commit()
}

func createHandoffInTx(ctx context.Context, tx *sql.Tx, h Handoff, direction, state string, hook HandoffHook) error {
	if !h.valid() {
		return ErrHandoffConflict
	}
	var current Handoff
	var currentDirection, currentState string
	err := tx.QueryRowContext(ctx, `SELECT id, peer_id, snapshot_digest, tenant_id, session_id, direction, state
		FROM exam_handoff WHERE id=?`, h.ID).Scan(&current.ID, &current.PeerID, &current.SnapshotDigest,
		&current.TenantID, &current.SessionID, &currentDirection, &currentState)
	switch {
	case err == nil:
		if current != h || currentDirection != direction || currentState != state {
			return ErrHandoffConflict
		}
		return nil
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	var localStatus string
	err = tx.QueryRowContext(ctx, `SELECT status FROM exam_session WHERE tenant_id=? AND id=? AND deleted_at IS NULL`,
		h.TenantID, h.SessionID).Scan(&localStatus)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && localStatus != "draft" && localStatus != "terjadwal") {
		return ErrHandoffConflict
	}
	if err != nil {
		return err
	}
	var occupied bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM exam_handoff
		WHERE tenant_id=? AND session_id=? AND state <> 'abandoned')`, h.TenantID, h.SessionID).Scan(&occupied); err != nil {
		return err
	}
	if occupied {
		return ErrHandoffConflict
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO exam_handoff
		(id,tenant_id,session_id,peer_id,direction,state,snapshot_digest) VALUES (?,?,?,?,?,?,?)`,
		h.ID, h.TenantID, h.SessionID, h.PeerID, direction, state, h.SnapshotDigest); err != nil {
		return err
	}
	if hook != nil {
		if err := hook(ctx, tx); err != nil {
			return err
		}
	}
	return nil
}

func (s HandoffLifecycle) advance(ctx context.Context, h Handoff, step handoffStep, digest string, hook HandoffHook) error {
	if !h.valid() {
		return ErrHandoffConflict
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var state, previousDigest string
	err = tx.QueryRowContext(ctx, `SELECT state,coalesce(return_digest,'') FROM exam_handoff
		WHERE id=? AND tenant_id=? AND session_id=? AND peer_id=? AND direction=? AND snapshot_digest=?`,
		h.ID, h.TenantID, h.SessionID, h.PeerID, step.direction, h.SnapshotDigest).Scan(&state, &previousDigest)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrHandoffConflict
	}
	if err != nil {
		return err
	}
	if state == step.after && previousDigest == digest {
		return nil
	}
	if state != step.before {
		return ErrHandoffConflict
	}
	if step.after == "assigned" || step.after == "active" {
		var eligible bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM exam_session s WHERE s.tenant_id=? AND s.id=? AND s.deleted_at IS NULL
			AND s.status IN ('draft','terjadwal')
			AND NOT EXISTS (SELECT 1 FROM cek_login l WHERE l.tenant_id=s.tenant_id AND l.session_id=s.id)
			AND NOT EXISTS (SELECT 1 FROM cek_login_history l WHERE l.tenant_id=s.tenant_id AND l.session_id=s.id)
			AND NOT EXISTS (SELECT 1 FROM hasil_tes r WHERE r.tenant_id=s.tenant_id AND r.exam_session_id=s.id)
			AND NOT EXISTS (SELECT 1 FROM submission_intake i WHERE i.tenant_id=s.tenant_id AND i.session_id=s.id)
			AND NOT EXISTS (SELECT 1 FROM signed_exam_documents d WHERE d.tenant_id=s.tenant_id AND d.session_id=s.id)
		)`, h.TenantID, h.SessionID).Scan(&eligible)
		if err != nil {
			return err
		}
		if !eligible {
			return fmt.Errorf("%w: sesi tidak lagi kosong", ErrHandoffConflict)
		}
	}
	if step.after == "sealed" {
		var eligible bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM exam_session s WHERE s.tenant_id=? AND s.id=? AND s.deleted_at IS NULL AND s.status='selesai'
			AND NOT EXISTS (SELECT 1 FROM cek_login l WHERE l.tenant_id=s.tenant_id AND l.session_id=s.id)
			AND NOT EXISTS (SELECT 1 FROM submission_intake i WHERE i.tenant_id=s.tenant_id AND i.session_id=s.id
				AND i.status IN ('accepted','grading','approved','pending_review','failed'))
		)`, h.TenantID, h.SessionID).Scan(&eligible)
		if err != nil {
			return err
		}
		if !eligible {
			return fmt.Errorf("%w: sesi atau kiriman belum selesai", ErrHandoffConflict)
		}
	}
	if hook != nil && step.after != "returned" {
		if err := hook(ctx, tx); err != nil {
			return err
		}
	}
	if step.after == "assigned" {
		// A stale student page must not offer a scheduled window on the
		// source. The persisted authority lock also blocks old write paths.
		if _, err := tx.ExecContext(ctx, `UPDATE exam_session SET status='draft',updated_at=CURRENT_TIMESTAMP
			WHERE id=? AND tenant_id=? AND status<>'draft'`, h.SessionID, h.TenantID); err != nil {
			return err
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE exam_handoff SET state=?,return_digest=nullif(?,''),updated_at=CURRENT_TIMESTAMP
		WHERE id=? AND state=?`, step.after, digest, h.ID, step.before)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return fmt.Errorf("%w: cannot transition authority", ErrHandoffConflict)
	}
	if step.after == "returned" {
		if err := hook(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE exam_session SET status='selesai',updated_at=CURRENT_TIMESTAMP
			WHERE id=? AND tenant_id=? AND status<>'selesai'`, h.SessionID, h.TenantID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
