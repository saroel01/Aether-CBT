package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// WaveDeviceTransfer preserves portable audit evidence without exporting old
// device identifiers or credentials. The complete original audit and attempt
// history remain on the originating server. Actor IDs are source-local and
// always interpreted under the signed sender identity, never as VPS users.
type WaveDeviceTransfer struct {
	SourceActor int64     `json:"source_actor"`
	Role        string    `json:"role"`
	Reason      string    `json:"reason"`
	At          time.Time `json:"at"`
	From        int64     `json:"from_lease"`
	To          int64     `json:"to_lease"`
	Digest      string    `json:"source_metadata_sha256"`
}

const maxWaveDeviceTransfers = 64

func validateWaveDeviceTransfers(events []WaveDeviceTransfer) bool {
	if len(events) > maxWaveDeviceTransfers {
		return false
	}
	for i, e := range events {
		if e.SourceActor <= 0 || (e.Role != "teacher" && e.Role != "admin") ||
			strings.TrimSpace(e.Reason) == "" || len(e.Reason) > 2<<20 || !utf8.ValidString(e.Reason) ||
			e.At.IsZero() || e.From < 1 || e.To <= e.From || e.To-e.From != 1 ||
			!validHandoffDigest(e.Digest) || (i > 0 && (events[i-1].To != e.From || events[i-1].At.After(e.At))) {
			return false
		}
	}
	return true
}

func readWaveDeviceTransfers(ctx context.Context, tx *sql.Tx, h Handoff, student int64) ([]WaveDeviceTransfer, error) {
	// Pair every event with one archived old lease and the corresponding
	// final graded lease of the *same attempt*. A transferred row can only
	// be ignored by other validation once both halves are independently verified.
	rows, err := tx.QueryContext(ctx, `
SELECT a.actor_id,a.actor_role,a.reason,a.created_at,a.metadata_json,
       a.entity_id,json_extract(a.metadata_json,'$.old_lease_epoch'),json_extract(a.metadata_json,'$.new_lease_epoch'),
       (SELECT count(*) FROM cek_login_history x
        WHERE x.tenant_id=a.tenant_id AND x.session_id=a.session_id AND x.peserta_id=a.peserta_id
          AND x.attempt_id=a.entity_id AND x.attempt_status='transferred'
          AND x.lease_epoch=json_extract(a.metadata_json,'$.old_lease_epoch') AND x.close_reason=a.reason AND x.closed_by=a.actor_id)
FROM submission_review_audit a
WHERE a.tenant_id=?1 AND a.session_id=?2 AND a.peserta_id=?3
  AND a.entity_type='cek_login' AND a.action='device_transfer'
  AND json_valid(a.metadata_json) AND json_extract(a.metadata_json,'$.attempt_id')=a.entity_id
ORDER BY a.id LIMIT ?4`, h.TenantID, h.SessionID, student, maxWaveDeviceTransfers+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []WaveDeviceTransfer
	var attemptID string
	for rows.Next() {
		var e WaveDeviceTransfer
		var raw, id string
		var oldCount int
		if err := rows.Scan(&e.SourceActor, &e.Role, &e.Reason, &e.At, &raw, &id, &e.From, &e.To, &oldCount); err != nil {
			return nil, err
		}
		if id == "" || oldCount != 1 || (attemptID != "" && attemptID != id) || len(events) == maxWaveDeviceTransfers {
			return nil, unsupportedEvidence
		}
		attemptID = id
		sum := sha256.Sum256([]byte(raw))
		e.Digest = hex.EncodeToString(sum[:])
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if !validateWaveDeviceTransfers(events) {
		return nil, unsupportedEvidence
	}
	var audits, histories int
	if err := tx.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM submission_review_audit WHERE tenant_id=?1 AND session_id=?2 AND peserta_id=?3),
		(SELECT count(*) FROM cek_login_history WHERE tenant_id=?1 AND session_id=?2 AND peserta_id=?3 AND attempt_status='transferred')`,
		h.TenantID, h.SessionID, student).Scan(&audits, &histories); err != nil {
		return nil, err
	}
	if len(events) != audits || len(events) != histories {
		return nil, unsupportedEvidence
	}
	if len(events) != 0 {
		var final int
		if err := tx.QueryRowContext(ctx, `
SELECT count(*) FROM cek_login_history x JOIN submission_intake i
	ON i.tenant_id=x.tenant_id AND i.session_id=x.session_id AND i.peserta_id=x.peserta_id
	AND i.attempt_id=x.attempt_id AND i.attempt_token=x.attempt_token
WHERE x.tenant_id=? AND x.session_id=? AND x.peserta_id=? AND x.attempt_id=? AND x.lease_epoch=?
	AND x.attempt_status='submitted' AND i.status='graded' AND i.reviewed_by IS NULL AND i.quarantine_reason=''`,
			h.TenantID, h.SessionID, student, attemptID, events[len(events)-1].To).Scan(&final); err != nil {
			return nil, err
		}
		if final != 1 {
			return nil, unsupportedEvidence
		}
	}
	return events, nil
}

func insertWaveDeviceTransfers(ctx context.Context, tx *sql.Tx, h Handoff, student int64, receipt string, events []WaveDeviceTransfer) error {
	for index, e := range events {
		_, err := tx.ExecContext(ctx, `INSERT INTO submission_review_audit(tenant_id,entity_type,entity_id,peserta_id,session_id,actor_role,action,reason,metadata_json)
			VALUES(?,'handoff_result',?,?,?,?,'handoff_device_transfer',?,json_object('transfer_id',?,'peer_id',?,
				'source_actor_id',?,'source_timestamp',?,'old_lease_epoch',?,'new_lease_epoch',?,'source_metadata_sha256',?,'order',?))`,
			h.TenantID, receipt, student, h.SessionID, e.Role, e.Reason, h.ID, h.PeerID, e.SourceActor, e.At.UTC().Format(time.RFC3339Nano), e.From, e.To, e.Digest, index+1)
		if err != nil {
			return fmt.Errorf("import device transfer audit: %w", err)
		}
	}
	return nil
}
