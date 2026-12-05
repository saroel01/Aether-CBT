package repository

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/saroel01/aether-cbt/internal/models"
)

// CekLoginRepository manages active exam-session records (the cek_login table) on a
// session_id basis: starting/resuming attempts with device lease enforcement, explicit device
// transfer, archival resets, honest force-close, locking/unlocking, infraction and progress
// tracking, and lookups by session or content token. All session-keyed access is tenant-scoped
// (Requirement 15.2).
type CekLoginRepository struct {
	db *sql.DB
}

func NewCekLoginRepository(db *sql.DB) *CekLoginRepository {
	return &CekLoginRepository{db: db}
}

const cekLoginColumns = `id, tenant_id, peserta_id, ruang_id, mapel_id, session_id, COALESCE(attempt_id, ''), attempt_token, content_token, COALESCE(device_id, ''), COALESCE(lease_epoch, 1), COALESCE(attempt_status, 'active'), COALESCE(transfer_pending, 0), locked, COALESCE(force_submit, 0), tab_switch_count, answered_count, total_questions, login_time, last_activity`

func scanCekLogin(s scanner) (*models.CekLogin, error) {
	c := &models.CekLogin{}
	var ruangID, mapelID, sessionID sql.NullInt64
	var attemptToken, contentToken sql.NullString
	var transferPending, locked, forceSubmit int
	var lastActivity sql.NullTime
	if err := s.Scan(
		&c.ID, &c.TenantID, &c.PesertaID, &ruangID, &mapelID, &sessionID,
		&c.AttemptID, &attemptToken, &contentToken, &c.DeviceID, &c.LeaseEpoch, &c.AttemptStatus, &transferPending,
		&locked, &forceSubmit, &c.TabSwitchCount, &c.AnsweredCount, &c.TotalQuestions,
		&c.LoginTime, &lastActivity,
	); err != nil {
		return nil, err
	}
	c.RuangID = nullInt(ruangID)
	c.MapelID = nullInt(mapelID)
	c.SessionID = nullInt(sessionID)
	c.AttemptToken = nullString(attemptToken)
	c.ContentToken = nullString(contentToken)
	c.TransferPending = transferPending != 0
	c.Locked = locked != 0
	c.ForceSubmit = forceSubmit != 0
	c.LastActivity = nullTime(lastActivity)
	return c, nil
}

// StartOrResumeResult describes the outcome of starting or resuming a session attempt.
type StartOrResumeResult struct {
	AttemptID       string
	AttemptToken    string
	DeviceID        string
	LeaseEpoch      int
	Resumed         bool
	ClaimedTransfer bool
}

// TransferDeviceResult describes the outcome of an explicit supervisor/admin device transfer.
type TransferDeviceResult struct {
	AttemptID       string
	NewAttemptToken string
	NewLeaseEpoch   int
	OldDeviceID     string
}

// ForceCloseResult describes the honest outcome of force-closing an active attempt.
type ForceCloseResult struct {
	AttemptID           string
	HasServerSubmission bool
	ReceiptID           string
	SubmissionStatus    string
	ClosedStatus        string
}

// Start creates a participant's active session or resumes the existing attempt without
// silently rotating attempt_token. Prefer StartOrResume when a client device_id is available.
func (r *CekLoginRepository) Start(tenantID, pesertaID, sessionID int, attemptToken string) error {
	_, err := r.StartOrResume(tenantID, pesertaID, sessionID, "", "", attemptToken)
	return err
}

// StartOrResume enforces at most one active attempt per participant, allows same-device
// reconnects (preserving attempt_token and login_time), rejects concurrent logins from a
// different device with ErrDeviceConflict without modifying attempt_token, and allows a
// new device to claim an explicitly transferred attempt (transfer_pending = 1).
func (r *CekLoginRepository) StartOrResume(
	tenantID, pesertaID, sessionID int,
	deviceID, newAttemptID, newAttemptToken string,
) (*StartOrResumeResult, error) {
	deviceID = strings.TrimSpace(deviceID)
	newAttemptID = strings.TrimSpace(newAttemptID)
	if newAttemptID == "" {
		newAttemptID = newAttemptToken
	}

	tx, err := r.db.Begin()
	if err != nil {
		return nil, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	var existingID int
	var existingAttemptID, existingDeviceID, existingStatus string
	var existingToken sql.NullString
	var existingEpoch, transferPending int
	err = tx.QueryRow(`
		SELECT id, COALESCE(attempt_id, ''), attempt_token, COALESCE(device_id, ''),
		       COALESCE(lease_epoch, 1), COALESCE(attempt_status, 'active'), COALESCE(transfer_pending, 0)
		FROM cek_login
		WHERE tenant_id = ? AND peserta_id = ? AND session_id = ?
		LIMIT 1
	`, tenantID, pesertaID, sessionID).Scan(
		&existingID, &existingAttemptID, &existingToken, &existingDeviceID,
		&existingEpoch, &existingStatus, &transferPending,
	)

	if err == nil {
		if existingStatus != "" && existingStatus != "active" {
			return nil, ErrAttemptSuperseded
		}
		curToken := strings.TrimSpace(existingToken.String)
		if curToken == "" {
			curToken = newAttemptToken
		}
		if existingAttemptID == "" {
			existingAttemptID = curToken
		}

		// Explicit supervisor transfer waiting for the new device to claim the lease.
		if transferPending != 0 {
			if _, err := tx.Exec(`
				UPDATE cek_login
				SET device_id = ?, transfer_pending = 0, last_activity = CURRENT_TIMESTAMP
				WHERE id = ?
			`, deviceID, existingID); err != nil {
				return nil, err
			}
			if err := tx.Commit(); err != nil {
				return nil, err
			}
			committed = true
			return &StartOrResumeResult{
				AttemptID:       existingAttemptID,
				AttemptToken:    curToken,
				DeviceID:        deviceID,
				LeaseEpoch:      existingEpoch,
				Resumed:         true,
				ClaimedTransfer: true,
			}, nil
		}

		// Existing row bound to a specific device: only that exact device may resume.
		if existingDeviceID != "" {
			if deviceID == "" || deviceID != existingDeviceID {
				return nil, ErrDeviceConflict
			}
			if _, err := tx.Exec(`
				UPDATE cek_login
				SET last_activity = CURRENT_TIMESTAMP
				WHERE id = ?
			`, existingID); err != nil {
				return nil, err
			}
			if err := tx.Commit(); err != nil {
				return nil, err
			}
			committed = true
			return &StartOrResumeResult{
				AttemptID:    existingAttemptID,
				AttemptToken: curToken,
				DeviceID:     existingDeviceID,
				LeaseEpoch:   existingEpoch,
				Resumed:      true,
			}, nil
		}

		// Legacy unbound row (device_id == ""): bind deviceID if now provided, KEEP existing attempt_token.
		if _, err := tx.Exec(`
			UPDATE cek_login
			SET attempt_id = CASE WHEN COALESCE(attempt_id, '') = '' THEN ? ELSE attempt_id END,
			    attempt_token = CASE WHEN COALESCE(attempt_token, '') = '' THEN ? ELSE attempt_token END,
			    device_id = CASE WHEN ? != '' THEN ? ELSE device_id END,
			    last_activity = CURRENT_TIMESTAMP
			WHERE id = ?
		`, existingAttemptID, curToken, deviceID, deviceID, existingID); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		committed = true
		return &StartOrResumeResult{
			AttemptID:    existingAttemptID,
			AttemptToken: curToken,
			DeviceID:     deviceID,
			LeaseEpoch:   existingEpoch,
			Resumed:      true,
		}, nil
	}

	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	var mapelID sql.NullInt64
	_ = tx.QueryRow(`
		SELECT e.mapel_id
		FROM exam_session es
		JOIN exam e ON es.exam_id = e.id
		WHERE es.id = ? AND es.tenant_id = ?
	`, sessionID, tenantID).Scan(&mapelID)

	_, err = tx.Exec(`
		INSERT INTO cek_login (
			tenant_id, peserta_id, mapel_id, session_id,
			attempt_id, attempt_token, device_id, lease_epoch,
			attempt_status, transfer_pending, login_time, last_activity
		) VALUES (?, ?, ?, ?, ?, ?, ?, 1, 'active', 0, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
	`, tenantID, pesertaID, mapelID, sessionID, newAttemptID, newAttemptToken, deviceID)
	if err != nil {
		if strings.Contains(err.Error(), "idx_cek_login_one_active_session") ||
			strings.Contains(err.Error(), "idx_cek_login_unique_session") ||
			strings.Contains(err.Error(), "UNIQUE constraint failed: cek_login.tenant_id, cek_login.peserta_id") {
			return nil, ErrConflict
		}
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	committed = true
	return &StartOrResumeResult{
		AttemptID:    newAttemptID,
		AttemptToken: newAttemptToken,
		DeviceID:     deviceID,
		LeaseEpoch:   1,
		Resumed:      false,
	}, nil
}

// ValidateActiveLease verifies that optional attemptToken / deviceID match the active lease
// for (tenantID, pesertaID, sessionID). When a device has been superseded by an explicit
// transfer, stale attempt_token or device_id callers receive ErrAttemptSuperseded.
func (r *CekLoginRepository) ValidateActiveLease(tenantID, pesertaID, sessionID int, attemptToken, deviceID string) error {
	attemptToken = strings.TrimSpace(attemptToken)
	deviceID = strings.TrimSpace(deviceID)
	if attemptToken == "" && deviceID == "" {
		return nil
	}
	cek, err := r.GetBySession(tenantID, pesertaID, sessionID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrAttemptSuperseded
		}
		return err
	}
	if cek.AttemptStatus != "" && cek.AttemptStatus != "active" {
		return ErrAttemptSuperseded
	}
	if attemptToken != "" {
		if cek.AttemptToken == nil || *cek.AttemptToken != attemptToken {
			return ErrAttemptSuperseded
		}
	}
	if deviceID != "" && cek.DeviceID != "" && cek.DeviceID != deviceID {
		return ErrAttemptSuperseded
	}
	return nil
}

// TransferDevice explicitly transfers an active attempt to a new device: archives the old
// lease snapshot, bumps lease_epoch, rotates attempt_token & content_token (immediately
// invalidating the old device), sets transfer_pending=1, and writes an audit entry.
func (r *CekLoginRepository) TransferDevice(
	tenantID, pesertaID, sessionID, actorID int,
	actorRole, reason, newAttemptToken, newContentToken string,
) (*TransferDeviceResult, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, fmt.Errorf("transfer reason is required")
	}

	tx, err := r.db.Begin()
	if err != nil {
		return nil, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	var row *sql.Row
	if sessionID > 0 {
		row = tx.QueryRow(`SELECT `+cekLoginColumns+` FROM cek_login WHERE tenant_id = ? AND peserta_id = ? AND session_id = ? LIMIT 1`, tenantID, pesertaID, sessionID)
	} else {
		row = tx.QueryRow(`SELECT `+cekLoginColumns+` FROM cek_login WHERE tenant_id = ? AND peserta_id = ? ORDER BY id DESC LIMIT 1`, tenantID, pesertaID)
	}
	cek, err := scanCekLogin(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	now := time.Now().UTC()
	if err := insertCekLoginHistoryTx(tx, cek, "transferred", actorID, reason, now); err != nil {
		return nil, err
	}

	newEpoch := cek.LeaseEpoch + 1
	if newEpoch < 2 {
		newEpoch = 2
	}
	if _, err := tx.Exec(`
		UPDATE cek_login
		SET lease_epoch = ?, attempt_token = ?, content_token = ?,
		    device_id = '', transfer_pending = 1, locked = 0, last_activity = CURRENT_TIMESTAMP
		WHERE id = ?
	`, newEpoch, newAttemptToken, newContentToken, cek.ID); err != nil {
		return nil, err
	}

	meta, _ := json.Marshal(map[string]any{
		"attempt_id":      cek.AttemptID,
		"old_device_id":   cek.DeviceID,
		"old_lease_epoch": cek.LeaseEpoch,
		"new_lease_epoch": newEpoch,
	})
	_ = writeAuditTx(tx, tenantID, "cek_login", cek.AttemptID, pesertaID, cek.SessionID, actorID, actorRole, "device_transfer", reason, string(meta))

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	committed = true
	return &TransferDeviceResult{
		AttemptID:       cek.AttemptID,
		NewAttemptToken: newAttemptToken,
		NewLeaseEpoch:   newEpoch,
		OldDeviceID:     cek.DeviceID,
	}, nil
}

// ArchiveAndReset preserves active attempt row(s) in cek_login_history before removing them
// from cek_login so a fresh attempt can start while full history remains intact.
func (r *CekLoginRepository) ArchiveAndReset(
	tenantID, pesertaID, sessionID, actorID int,
	actorRole, reason string,
) error {
	if strings.TrimSpace(reason) == "" {
		reason = "supervisor reset session"
	}

	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	var rows *sql.Rows
	if sessionID > 0 {
		rows, err = tx.Query(`SELECT `+cekLoginColumns+` FROM cek_login WHERE tenant_id = ? AND peserta_id = ? AND session_id = ?`, tenantID, pesertaID, sessionID)
	} else {
		rows, err = tx.Query(`SELECT `+cekLoginColumns+` FROM cek_login WHERE tenant_id = ? AND peserta_id = ?`, tenantID, pesertaID)
	}
	if err != nil {
		return err
	}
	var active []*models.CekLogin
	for rows.Next() {
		c, scanErr := scanCekLogin(rows)
		if scanErr != nil {
			rows.Close()
			return scanErr
		}
		active = append(active, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	now := time.Now().UTC()
	for _, c := range active {
		if err := insertCekLoginHistoryTx(tx, c, "archived_reset", actorID, reason, now); err != nil {
			return err
		}
		meta, _ := json.Marshal(map[string]any{
			"attempt_id":  c.AttemptID,
			"device_id":   c.DeviceID,
			"lease_epoch": c.LeaseEpoch,
		})
		_ = writeAuditTx(tx, tenantID, "cek_login", c.AttemptID, pesertaID, c.SessionID, actorID, actorRole, "attempt_reset", reason, string(meta))
	}

	if sessionID > 0 {
		_, err = tx.Exec(`DELETE FROM cek_login WHERE peserta_id = ? AND tenant_id = ? AND session_id = ?`, pesertaID, tenantID, sessionID)
	} else {
		_, err = tx.Exec(`DELETE FROM cek_login WHERE peserta_id = ? AND tenant_id = ?`, pesertaID, tenantID)
	}
	if err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	committed = true
	return nil
}

// ForceClose closes an active attempt without deleting history and without fabricating any
// snapshot for legacy iSpring packages. It reports honestly whether the server already holds
// an accepted/graded submission for this attempt.
func (r *CekLoginRepository) ForceClose(
	tenantID, pesertaID, sessionID, actorID int,
	actorRole, reason string,
) (*ForceCloseResult, error) {
	if strings.TrimSpace(reason) == "" {
		reason = "force-close by supervisor"
	}

	tx, err := r.db.Begin()
	if err != nil {
		return nil, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	var row *sql.Row
	if sessionID > 0 {
		row = tx.QueryRow(`SELECT `+cekLoginColumns+` FROM cek_login WHERE tenant_id = ? AND peserta_id = ? AND session_id = ? LIMIT 1`, tenantID, pesertaID, sessionID)
	} else {
		row = tx.QueryRow(`SELECT `+cekLoginColumns+` FROM cek_login WHERE tenant_id = ? AND peserta_id = ? ORDER BY id DESC LIMIT 1`, tenantID, pesertaID)
	}
	cek, err := scanCekLogin(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	var noID string
	_ = tx.QueryRow(`SELECT no_id FROM peserta WHERE id = ? AND tenant_id = ?`, pesertaID, tenantID).Scan(&noID)

	validasi := ""
	if noID != "" {
		if cek.SessionID != nil {
			validasi = fmt.Sprintf("%d_%s_%d", tenantID, noID, *cek.SessionID)
		} else if cek.MapelID != nil {
			validasi = fmt.Sprintf("%d_%s_%d", tenantID, noID, *cek.MapelID)
		}
	}

	hasServerSubmission := false
	receiptID := ""
	subStatus := ""

	attemptTok := ""
	if cek.AttemptToken != nil {
		attemptTok = strings.TrimSpace(*cek.AttemptToken)
	}
	if validasi != "" || attemptTok != "" {
		// Check submission_intake first (Single Source of Truth) inside this BEGIN IMMEDIATE tx.
		var inReceipt, inStatus string
		inErr := tx.QueryRow(`
			SELECT receipt_id, status
			FROM submission_intake
			WHERE tenant_id = ?
			  AND ((? != '' AND validasi = ?) OR (? != '' AND attempt_token = ?))
			  AND status IN ('accepted', 'grading', 'graded', 'approved')
			LIMIT 1
		`, tenantID, validasi, validasi, attemptTok, attemptTok).Scan(&inReceipt, &inStatus)
		if inErr == nil {
			hasServerSubmission = true
			receiptID = inReceipt
			subStatus = inStatus
		} else if validasi != "" {
			var htStatus string
			var htReceipt sql.NullString
			if htErr := tx.QueryRow(`
				SELECT status, receipt_id FROM hasil_tes
				WHERE tenant_id = ? AND validasi = ? AND status = 'submitted'
				LIMIT 1
			`, tenantID, validasi).Scan(&htStatus, &htReceipt); htErr == nil {
				hasServerSubmission = true
				receiptID = htReceipt.String
				subStatus = "graded"
			}
		}
	}

	closedStatus := "closed_no_submission"
	auditAction := "force_close_no_submission"
	if hasServerSubmission {
		closedStatus = "submitted"
		auditAction = "force_close_with_submission"
	}

	now := time.Now().UTC()
	if err := insertCekLoginHistoryTx(tx, cek, closedStatus, actorID, reason, now); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM cek_login WHERE id = ?`, cek.ID); err != nil {
		return nil, err
	}

	meta, _ := json.Marshal(map[string]any{
		"attempt_id":            cek.AttemptID,
		"device_id":             cek.DeviceID,
		"lease_epoch":           cek.LeaseEpoch,
		"has_server_submission": hasServerSubmission,
		"receipt_id":            receiptID,
		"submission_status":     subStatus,
	})
	_ = writeAuditTx(tx, tenantID, "cek_login", cek.AttemptID, pesertaID, cek.SessionID, actorID, actorRole, auditAction, reason, string(meta))

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	committed = true
	return &ForceCloseResult{
		AttemptID:           cek.AttemptID,
		HasServerSubmission: hasServerSubmission,
		ReceiptID:           receiptID,
		SubmissionStatus:    subStatus,
		ClosedStatus:        closedStatus,
	}, nil
}

func insertCekLoginHistoryTx(tx *sql.Tx, c *models.CekLogin, status string, closedBy int, reason string, now time.Time) error {
	var hasHistory int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='cek_login_history'`).Scan(&hasHistory); err != nil || hasHistory == 0 {
		return nil
	}
	tok := ""
	if c.AttemptToken != nil {
		tok = *c.AttemptToken
	}
	_, err := tx.Exec(`
		INSERT INTO cek_login_history (
			attempt_id, tenant_id, peserta_id, ruang_id, mapel_id, session_id,
			attempt_token, device_id, lease_epoch, attempt_status,
			tab_switch_count, answered_count, total_questions,
			login_time, closed_at, closed_by, close_reason
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, c.AttemptID, c.TenantID, c.PesertaID, c.RuangID, c.MapelID, c.SessionID,
		tok, c.DeviceID, c.LeaseEpoch, status,
		c.TabSwitchCount, c.AnsweredCount, c.TotalQuestions,
		c.LoginTime, now, closedBy, reason,
	)
	return err
}

func writeAuditTx(tx *sql.Tx, tenantID int, entityType, entityID string, pesertaID int, sessionID *int, actorID int, actorRole, action, reason, metadataJSON string) error {
	var hasAudit int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='submission_review_audit'`).Scan(&hasAudit); err != nil || hasAudit == 0 {
		return nil
	}
	_, err := tx.Exec(`
		INSERT INTO submission_review_audit (
			tenant_id, entity_type, entity_id, peserta_id, session_id,
			actor_id, actor_role, action, reason, metadata_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, tenantID, entityType, entityID, pesertaID, sessionID, actorID, actorRole, action, reason, metadataJSON)
	return err
}

// SetContentToken records the content-serving token issued for the active session
// (Requirement 8.1, AD-2).
func (r *CekLoginRepository) SetContentToken(tenantID, pesertaID, sessionID int, contentToken string) error {
	res, err := r.db.Exec(
		`UPDATE cek_login SET content_token = ?, last_activity = CURRENT_TIMESTAMP WHERE tenant_id = ? AND peserta_id = ? AND session_id = ?`,
		contentToken, tenantID, pesertaID, sessionID,
	)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// Lock marks the active session as server-locked (Requirement 10.2).
func (r *CekLoginRepository) Lock(tenantID, pesertaID, sessionID int) error {
	res, err := r.db.Exec(
		`UPDATE cek_login SET locked = 1 WHERE tenant_id = ? AND peserta_id = ? AND session_id = ?`,
		tenantID, pesertaID, sessionID,
	)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// Unlock clears the server lock and the infraction counter (Requirement 10.4, L1), so a
// single further infraction after an unlock does not re-lock the student immediately.
func (r *CekLoginRepository) Unlock(tenantID, pesertaID, sessionID int) error {
	res, err := r.db.Exec(
		`UPDATE cek_login SET locked = 0, tab_switch_count = 0 WHERE tenant_id = ? AND peserta_id = ? AND session_id = ?`,
		tenantID, pesertaID, sessionID,
	)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// SetForceSubmit flags an active session so the student's exam screen triggers iSpring submit
// on its next remaining-time sync.
func (r *CekLoginRepository) SetForceSubmit(tenantID, pesertaID, sessionID int) error {
	var (
		res sql.Result
		err error
	)
	if sessionID > 0 {
		res, err = r.db.Exec(
			`UPDATE cek_login SET force_submit = 1, last_activity = CURRENT_TIMESTAMP WHERE tenant_id = ? AND peserta_id = ? AND session_id = ?`,
			tenantID, pesertaID, sessionID,
		)
	} else {
		res, err = r.db.Exec(
			`UPDATE cek_login SET force_submit = 1, last_activity = CURRENT_TIMESTAMP WHERE tenant_id = ? AND peserta_id = ?`,
			tenantID, pesertaID,
		)
	}
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// IsLocked reports whether the active session is currently locked.
func (r *CekLoginRepository) IsLocked(tenantID, pesertaID, sessionID int) (bool, error) {
	var locked int
	err := r.db.QueryRow(
		`SELECT locked FROM cek_login WHERE tenant_id = ? AND peserta_id = ? AND session_id = ?`,
		tenantID, pesertaID, sessionID,
	).Scan(&locked)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrNotFound
		}
		return false, err
	}
	return locked != 0, nil
}

// IncrementInfraction advances the infraction counter and returns the new count
// (Requirement 10.1, Clause 2.22). Atomic via UPDATE ... RETURNING.
func (r *CekLoginRepository) IncrementInfraction(tenantID, pesertaID, sessionID int) (int, error) {
	var count int
	err := r.db.QueryRow(
		`UPDATE cek_login SET tab_switch_count = tab_switch_count + 1, last_activity = CURRENT_TIMESTAMP WHERE tenant_id = ? AND peserta_id = ? AND session_id = ? RETURNING tab_switch_count`,
		tenantID, pesertaID, sessionID,
	).Scan(&count)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, err
	}
	return count, nil
}

// UpdateProgress records the answered/total counts. The client debounces the calls; the
// server performs a single light UPDATE (Requirement 13.2, AD-6).
func (r *CekLoginRepository) UpdateProgress(tenantID, pesertaID, sessionID, answeredCount, totalQuestions int) error {
	res, err := r.db.Exec(
		`UPDATE cek_login SET answered_count = ?, total_questions = ?, last_activity = CURRENT_TIMESTAMP WHERE tenant_id = ? AND peserta_id = ? AND session_id = ?`,
		answeredCount, totalQuestions, tenantID, pesertaID, sessionID,
	)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// GetBySession returns the active session for (tenant, peserta, session), or ErrNotFound.
func (r *CekLoginRepository) GetBySession(tenantID, pesertaID, sessionID int) (*models.CekLogin, error) {
	c, err := scanCekLogin(r.db.QueryRow(
		`SELECT `+cekLoginColumns+` FROM cek_login WHERE tenant_id = ? AND peserta_id = ? AND session_id = ?`,
		tenantID, pesertaID, sessionID,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return c, nil
}

// GetByContentToken returns the active session that owns the content token, or
// ErrNotFound. The token is the authorization secret for content serving (Requirement
// 8.1); the caller re-checks tenant/window/lock against the returned row.
func (r *CekLoginRepository) GetByContentToken(contentToken string) (*models.CekLogin, error) {
	c, err := scanCekLogin(r.db.QueryRow(
		`SELECT `+cekLoginColumns+` FROM cek_login WHERE content_token = ?`,
		contentToken,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return c, nil
}

// requireAffected translates a zero-rows-affected UPDATE into ErrNotFound, so tenant- or
// session-keyed updates that match nothing surface as a clear not-found rather than a
// silent no-op.
func requireAffected(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
