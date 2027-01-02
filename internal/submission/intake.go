package submission

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	ispringparser "github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/soal"
)

const (
	IntakeStatusAccepted      = "accepted"
	IntakeStatusGrading       = "grading"
	IntakeStatusGraded        = "graded"
	IntakeStatusPendingReview = "pending_review"
	IntakeStatusApproved      = "approved"
	IntakeStatusRejected      = "rejected"
	IntakeStatusFailed        = "failed"

	DefaultMaxQuarantinePerAttempt = 3
	DefaultQuarantineRetentionDays = 30
)

var (
	ErrOverwriteRejected    = errors.New("submission: final submission already recorded with different payload")
	ErrQuarantineCapReached = errors.New("submission: quarantine submission cap reached for this attempt")
	ErrIntakeNotFound       = errors.New("submission: intake record not found")
	ErrIntakeNotReviewable  = errors.New("submission: intake record is not awaiting review")
	ErrReviewReasonRequired = errors.New("submission: review reason is required")
	ErrAttemptNotFound      = errors.New("submission: active session not found")
	ErrAttemptLocked        = errors.New("submission: session is locked")
	ErrEssayGraded          = errors.New("submission: an essay of this result was graded already")
	ErrAttemptSuperseded    = errors.New("submission: attempt token superseded or reset")
)

// WebhookIntakeRequest carries raw webhook identity + validated payload so attempt state
// resolution, grace check, quarantine/accept decision, and intake persistence execute inside
// one atomic SQLite transaction (R0-01).
type WebhookIntakeRequest struct {
	AttemptToken  string
	NoID          string
	SanitizedNoID string
	ScoreRaw      string
	MaxScoreRaw   string
	DetailXML     string
	Answers       []soal.Answer // the same as on the device, kept in case the student gets more time
	// Part is the part the answers were written out for; see ErrPart.
	Part int
	// TimeOver tells that the student did not hand in, but the clock.
	TimeOver    bool
	SubmittedAt time.Time
}

// IntakeRequest carries a validated final submission entering the SQLite durable intake.
type IntakeRequest struct {
	TenantID         int
	PesertaID        int
	NoID             string
	SessionID        sql.NullInt64
	MapelID          sql.NullInt64
	AttemptID        string
	AttemptToken     string
	Validasi         string
	ScoreRaw         string
	MaxScoreRaw      string
	DetailXML        string
	Quarantine       bool
	QuarantineReason string
	Answers          []soal.Answer
	Collected        string // collectedAuto or collectedTime when it was not the student who handed in
	SubmittedAt      time.Time
}

// IntakeResult is returned synchronously after durable SQLite commit.
type IntakeResult struct {
	TenantID         int
	ReceiptID        string
	PayloadSHA256    string
	Status           string
	Deduplicated     bool
	Quarantined      bool
	QuarantineReason string
	SubmittedAt      time.Time
}

// IntakeRecord represents one row from submission_intake.
type IntakeRecord struct {
	FromCopy         bool // made from the answers saved on the server
	CurrentAttempt   bool
	ID               int64
	ReceiptID        string
	TenantID         int
	PesertaID        int
	NoID             string
	SessionID        sql.NullInt64
	MapelID          sql.NullInt64
	AttemptID        string
	AttemptToken     string
	Validasi         string
	PayloadSHA256    string
	ScoreRaw         string
	MaxScoreRaw      string
	DetailXML        string
	Status           string
	QuarantineReason string
	SubmittedAt      time.Time
	GradedAt         sql.NullTime
	RetryCount       int
	NextRetryAt      sql.NullTime
	LastError        string
	ReviewedBy       sql.NullInt64
	ReviewedByRole   string
	ReviewReason     string
	ReviewedAt       sql.NullTime
	RetentionUntil   sql.NullTime
	CreatedAt        time.Time
}

// IntakeStats summarizes submission_intake states for operational monitoring.
type IntakeStats struct {
	AcceptedCount      int `json:"accepted_count"`
	GradingCount       int `json:"grading_count"`
	GradedCount        int `json:"graded_count"`
	PendingReviewCount int `json:"pending_review_count"`
	FailedCount        int `json:"failed_count"`
}

// IntakeService manages durable, transactional, idempotent final submissions in SQLite.
type IntakeService struct {
	db              *sql.DB
	writeMu         sync.Mutex
	plays           map[string]*play // attempts at practice, under writeMu
	maxRetries      int
	maxQuarantine   int
	retentionWindow time.Duration
	nowFn           func() time.Time
}

type IntakeConfig struct {
	MaxRetries      int
	MaxQuarantine   int
	RetentionWindow time.Duration
	Now             func() time.Time
}

func NewIntakeService(db *sql.DB, cfgs ...IntakeConfig) *IntakeService {
	var cfg IntakeConfig
	if len(cfgs) > 0 {
		cfg = cfgs[0]
	}
	if cfg.MaxRetries <= 0 {
		cfg.MaxRetries = 5
	}
	if cfg.MaxQuarantine <= 0 {
		cfg.MaxQuarantine = DefaultMaxQuarantinePerAttempt
	}
	if cfg.RetentionWindow <= 0 {
		cfg.RetentionWindow = DefaultQuarantineRetentionDays * 24 * time.Hour
	}
	return &IntakeService{
		db:              db,
		maxRetries:      cfg.MaxRetries,
		maxQuarantine:   cfg.MaxQuarantine,
		retentionWindow: cfg.RetentionWindow,
		nowFn:           cfg.Now,
	}
}

func (s *IntakeService) now() time.Time {
	if s.nowFn != nil {
		return s.nowFn().UTC()
	}
	return time.Now().UTC()
}

// PayloadHash computes the deterministic SHA-256 hex digest of a submission payload.
func PayloadHash(detailXML string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(detailXML)))
	return hex.EncodeToString(sum[:])
}

func generateReceiptID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate receipt id: %w", err)
	}
	return "rcpt_" + hex.EncodeToString(b), nil
}

// RecordWebhookSubmission resolves attempt state (active cek_login, archived cek_login_history,
// or existing submission_intake), evaluates grace period, decides accept vs quarantine, and
// commits the canonical submission_intake row inside ONE SQLite transaction. Because SQLite
// serializes BEGIN IMMEDIATE write transactions, concurrent ForceClose and webhook submissions
// observe a single total order with zero TOCTOU mismatch (R0-01).
func (s *IntakeService) RecordWebhookSubmission(ctx context.Context, req WebhookIntakeRequest) (*IntakeResult, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	now := req.SubmittedAt.UTC()
	if now.IsZero() {
		now = s.now()
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("webhook intake begin tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	var resolvedTenantID, pesertaID int
	var mapelID, sessionID sql.NullInt64
	var locked bool
	var attemptID, attemptStatus string
	var quarantine bool
	var quarantineReason string
	var replayOnly bool

	err = tx.QueryRowContext(ctx, `
		SELECT cl.tenant_id, cl.peserta_id, cl.mapel_id, cl.session_id,
		       COALESCE(cl.locked, 0), COALESCE(cl.attempt_id, ''), COALESCE(cl.attempt_status, 'active')
		FROM cek_login cl
		JOIN peserta p ON cl.peserta_id = p.id AND cl.tenant_id = p.tenant_id
		WHERE cl.attempt_token = ? AND (p.no_id = ? OR p.no_id = ?)
		LIMIT 1
	`, req.AttemptToken, req.NoID, req.SanitizedNoID).Scan(
		&resolvedTenantID, &pesertaID, &mapelID, &sessionID, &locked, &attemptID, &attemptStatus,
	)
	if err == nil {
		if locked {
			return nil, ErrAttemptLocked
		}
		switch attemptStatus {
		case "transferred", "archived_reset":
			return nil, ErrAttemptSuperseded
		case "closed_no_submission":
			quarantine = true
			quarantineReason = "submitted after force-close"
		case "submitted":
			replayOnly = true
		case "", "active":
			if graceErr := CheckGrace(ctx, tx, resolvedTenantID, req.AttemptToken, now); graceErr != nil {
				if errors.Is(graceErr, ErrGraceExceeded) {
					quarantine = true
					quarantineReason = "grace period exceeded"
				} else {
					return nil, fmt.Errorf("webhook intake grace check: %w", graceErr)
				}
			}
		default:
			quarantine = true
			quarantineReason = "submitted after session closed"
		}
	} else if errors.Is(err, sql.ErrNoRows) {
		var histStatus string
		histErr := tx.QueryRowContext(ctx, `
			SELECT h.tenant_id, h.peserta_id, h.mapel_id, h.session_id,
			       COALESCE(h.attempt_id, ''), COALESCE(h.attempt_status, '')
			FROM cek_login_history h
			JOIN peserta p ON h.peserta_id = p.id AND h.tenant_id = p.tenant_id
			WHERE h.attempt_token = ? AND (p.no_id = ? OR p.no_id = ?)
			ORDER BY h.id DESC
			LIMIT 1
		`, req.AttemptToken, req.NoID, req.SanitizedNoID).Scan(
			&resolvedTenantID, &pesertaID, &mapelID, &sessionID, &attemptID, &histStatus,
		)
		if histErr == nil {
			switch histStatus {
			case "transferred", "archived_reset":
				return nil, ErrAttemptSuperseded
			case "closed_no_submission":
				quarantine = true
				quarantineReason = "submitted after force-close"
			case "submitted":
				replayOnly = true
			default:
				quarantine = true
				quarantineReason = "submitted after session closed"
			}
		} else if errors.Is(histErr, sql.ErrNoRows) || isSQLTableMissingErr(histErr) {
			var intakeStatus, intakeReason string
			inErr := tx.QueryRowContext(ctx, `
				SELECT si.tenant_id, si.peserta_id, si.mapel_id, si.session_id,
				       COALESCE(si.attempt_id, ''), si.status, COALESCE(si.quarantine_reason, '')
				FROM submission_intake si
				JOIN peserta p ON si.peserta_id = p.id AND si.tenant_id = p.tenant_id
				WHERE si.attempt_token = ? AND (p.no_id = ? OR p.no_id = ?)
				ORDER BY si.id DESC
				LIMIT 1
			`, req.AttemptToken, req.NoID, req.SanitizedNoID).Scan(
				&resolvedTenantID, &pesertaID, &mapelID, &sessionID, &attemptID, &intakeStatus, &intakeReason,
			)
			if inErr != nil {
				if errors.Is(inErr, sql.ErrNoRows) {
					return nil, ErrAttemptNotFound
				}
				return nil, fmt.Errorf("webhook intake fallback lookup: %w", inErr)
			}
			if intakeStatus == IntakeStatusPendingReview || intakeStatus == IntakeStatusRejected {
				quarantine = true
				quarantineReason = intakeReason
			} else {
				replayOnly = true
			}
		} else {
			return nil, fmt.Errorf("webhook intake history lookup: %w", histErr)
		}
	} else {
		return nil, fmt.Errorf("webhook intake active lookup: %w", err)
	}

	if !mapelID.Valid && sessionID.Valid {
		_ = tx.QueryRowContext(ctx, `
			SELECT e.mapel_id
			FROM exam_session es
			JOIN exam e ON es.exam_id = e.id
			WHERE es.id = ? AND es.tenant_id = ?
		`, sessionID.Int64, resolvedTenantID).Scan(&mapelID)
	}

	if _, err := inPart(ctx, tx, attemptID, req.Part); err != nil {
		return nil, fmt.Errorf("webhook intake: %w", err)
	}
	collected := ""
	if req.TimeOver && !quarantine && !replayOnly {
		collected = collectedTime
	}
	validasi := fmt.Sprintf("%d_%s_%d", resolvedTenantID, req.NoID, mapelID.Int64)
	if sessionID.Valid {
		validasi = fmt.Sprintf("%d_%s_%d", resolvedTenantID, req.NoID, int(sessionID.Int64))
	}

	res, err := s.recordFinalSubmissionTx(ctx, tx, IntakeRequest{
		TenantID:         resolvedTenantID,
		PesertaID:        pesertaID,
		NoID:             req.NoID,
		SessionID:        sessionID,
		MapelID:          mapelID,
		AttemptID:        attemptID,
		AttemptToken:     req.AttemptToken,
		Validasi:         validasi,
		ScoreRaw:         req.ScoreRaw,
		MaxScoreRaw:      req.MaxScoreRaw,
		DetailXML:        req.DetailXML,
		Answers:          req.Answers,
		Quarantine:       quarantine,
		QuarantineReason: quarantineReason,
		Collected:        collected,
		SubmittedAt:      now,
	}, now, replayOnly)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("webhook intake commit: %w", err)
	}
	committed = true
	return res, nil
}

// RecordFinalSubmission persists a final submission (accepted or quarantined pending_review)
// inside a single SQLite transaction BEFORE returning ACK.
func (s *IntakeService) RecordFinalSubmission(ctx context.Context, req IntakeRequest) (*IntakeResult, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	now := req.SubmittedAt.UTC()
	if now.IsZero() {
		now = s.now()
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("intake begin tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	res, err := s.recordFinalSubmissionTx(ctx, tx, req, now, false)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("intake commit: %w", err)
	}
	committed = true
	return res, nil
}

func (s *IntakeService) recordFinalSubmissionTx(
	ctx context.Context,
	tx *sql.Tx,
	req IntakeRequest,
	now time.Time,
	replayOnly bool,
) (*IntakeResult, error) {
	hash := PayloadHash(req.DetailXML)

	// 1. Check canonical final submission in submission_intake first (Single Source of Truth).
	var existingReceipt, existingHash, existingStatus string
	var existingSubmittedAt time.Time
	var existingCopy, replaceable bool
	err := tx.QueryRowContext(ctx, `
		SELECT receipt_id, payload_sha256, status, submitted_at, `+fromCopy+`
		FROM submission_intake
		WHERE tenant_id = ? AND validasi = ?
		  AND status IN ('accepted', 'grading', 'graded', 'approved')
		LIMIT 1
	`, req.TenantID, req.Validasi).Scan(&existingReceipt, &existingHash, &existingStatus, &existingSubmittedAt, &existingCopy)
	if err == nil {
		if existingHash == hash {
			return &IntakeResult{
				TenantID:      req.TenantID,
				ReceiptID:     existingReceipt,
				PayloadSHA256: existingHash,
				Status:        existingStatus,
				Deduplicated:  true,
				SubmittedAt:   existingSubmittedAt,
			}, nil
		}
		if !existingCopy || req.Collected == collectedAuto || req.QuarantineReason == ServerCopyReason {
			return nil, ErrOverwriteRejected
		}
		// The device was away when its saved answers were handed in. What it holds must not
		// get lost, and must not count by itself either.
		replaceable = true
		req.Quarantine, req.QuarantineReason = true, LaterAnswersReason
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("intake lookup canonical: %w", err)
	}

	// 2. Also guard against legacy pre-upgrade finalized hasil_tes rows without an intake row.
	var htStatus string
	var htXML, htReceipt, htHash sql.NullString
	err = tx.QueryRowContext(ctx, `
		SELECT status, detail_xml, receipt_id, payload_sha256
		FROM hasil_tes
		WHERE tenant_id = ? AND validasi = ?
		LIMIT 1
	`, req.TenantID, req.Validasi).Scan(&htStatus, &htXML, &htReceipt, &htHash)
	if err == nil && htStatus == "submitted" && !replaceable {
		storedHash := htHash.String
		if storedHash == "" && htXML.Valid {
			storedHash = PayloadHash(htXML.String)
		}
		if storedHash == hash {
			receipt := htReceipt.String
			if receipt == "" {
				receipt = "legacy_" + hash[:16]
			}
			return &IntakeResult{
				TenantID:      req.TenantID,
				ReceiptID:     receipt,
				PayloadSHA256: hash,
				Status:        IntakeStatusGraded,
				Deduplicated:  true,
				SubmittedAt:   now,
			}, nil
		}
		return nil, ErrOverwriteRejected
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("intake lookup hasil_tes: %w", err)
	}

	// 2.5 Fail-closed guard: a closed/submitted attempt without an active cek_login row must
	// never silently mint a fresh 'accepted' submission if no canonical record exists.
	if replayOnly && !req.Quarantine {
		return nil, ErrAttemptNotFound
	}

	// 3. Quarantine path (late past grace period OR submitted after force-close).
	if req.Quarantine {
		var qReceipt string
		var qSubmittedAt time.Time
		err = tx.QueryRowContext(ctx, `
			SELECT receipt_id, submitted_at
			FROM submission_intake
			WHERE tenant_id = ? AND validasi = ? AND payload_sha256 = ? AND status = 'pending_review'
			LIMIT 1
		`, req.TenantID, req.Validasi, hash).Scan(&qReceipt, &qSubmittedAt)
		if err == nil {
			return &IntakeResult{
				TenantID:         req.TenantID,
				ReceiptID:        qReceipt,
				PayloadSHA256:    hash,
				Status:           IntakeStatusPendingReview,
				Deduplicated:     true,
				Quarantined:      true,
				QuarantineReason: req.QuarantineReason,
				SubmittedAt:      qSubmittedAt,
			}, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("intake lookup quarantine dedup: %w", err)
		}

		// The server's own copy never uses up the attempts of the student's device.
		serverCopy := req.QuarantineReason == ServerCopyReason
		var qCount int
		if err := tx.QueryRowContext(ctx, `
			SELECT COUNT(*)
			FROM submission_intake
			WHERE tenant_id = ? AND validasi = ? AND status IN ('pending_review', 'rejected') AND quarantine_reason <> ?
		`, req.TenantID, req.Validasi, ServerCopyReason).Scan(&qCount); err != nil {
			return nil, fmt.Errorf("intake count quarantine: %w", err)
		}
		if qCount >= s.maxQuarantine && !serverCopy {
			return nil, ErrQuarantineCapReached
		}

		receiptID, err := generateReceiptID()
		if err != nil {
			return nil, err
		}
		retentionUntil := now.Add(s.retentionWindow)
		reason := strings.TrimSpace(req.QuarantineReason)
		if reason == "" {
			reason = "grace period exceeded"
		}

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO submission_intake (
				receipt_id, tenant_id, peserta_id, no_id, session_id, mapel_id,
				attempt_id, attempt_token, validasi, payload_sha256,
				score_raw, max_score_raw, detail_xml, status, quarantine_reason,
				submitted_at, retention_until, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending_review', ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		`, receiptID, req.TenantID, req.PesertaID, req.NoID, req.SessionID, req.MapelID,
			req.AttemptID, req.AttemptToken, req.Validasi, hash,
			req.ScoreRaw, req.MaxScoreRaw, req.DetailXML, reason,
			now, retentionUntil,
		); err != nil {
			return nil, fmt.Errorf("intake insert quarantine: %w", err)
		}
		if reason == LaterAnswersReason {
			if err := keepLaterAnswers(ctx, tx, req.AttemptID, req.Answers, now); err != nil {
				return nil, err
			}
		}

		// Record in submission_failure (once per attempt_token + reason) for existing banners.
		var sfExists int
		_ = tx.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM submission_failure
			WHERE tenant_id = ? AND attempt_token = ? AND error_message = ?
		`, req.TenantID, req.AttemptToken, reason).Scan(&sfExists)
		if sfExists == 0 && !serverCopy && reason != LaterAnswersReason {
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO submission_failure (tenant_id, no_id, validasi, attempt_token, error_message, submitted_at)
				VALUES (?, ?, ?, ?, ?, ?)
			`, req.TenantID, req.NoID, req.Validasi, req.AttemptToken, reason, now)
		}

		return &IntakeResult{
			TenantID:         req.TenantID,
			ReceiptID:        receiptID,
			PayloadSHA256:    hash,
			Status:           IntakeStatusPendingReview,
			Deduplicated:     false,
			Quarantined:      true,
			QuarantineReason: reason,
			SubmittedAt:      now,
		}, nil
	}

	// 4. Normal on-time acceptance: insert canonical 'accepted' row atomically before ACK.
	if err := dropCopies(ctx, tx, req.TenantID, req.Validasi, 0); err != nil {
		return nil, err
	}
	receiptID, err := generateReceiptID()
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO submission_intake (
			receipt_id, tenant_id, peserta_id, no_id, session_id, mapel_id,
			attempt_id, attempt_token, validasi, payload_sha256,
			score_raw, max_score_raw, detail_xml, status, submitted_at, collected,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'accepted', ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
	`, receiptID, req.TenantID, req.PesertaID, req.NoID, req.SessionID, req.MapelID,
		req.AttemptID, req.AttemptToken, req.Validasi, hash,
		req.ScoreRaw, req.MaxScoreRaw, req.DetailXML, now, req.Collected,
	); err != nil {
		return nil, fmt.Errorf("intake insert accepted: %w", err)
	}
	if req.Collected == collectedTime {
		if err := keepLastAnswers(ctx, tx, req, now); err != nil {
			return nil, err
		}
	}

	return &IntakeResult{
		TenantID:      req.TenantID,
		ReceiptID:     receiptID,
		PayloadSHA256: hash,
		Status:        IntakeStatusAccepted,
		Deduplicated:  false,
		SubmittedAt:   now,
	}, nil
}

func isSQLTableMissingErr(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "no such table")
}

// RecoverStartup resets any rows left in 'grading' after an unexpected process crash back to 'accepted'.
func (s *IntakeService) RecoverStartup(ctx context.Context) (int64, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	res, err := s.db.ExecContext(ctx, `
		UPDATE submission_intake
		SET status = 'accepted', next_retry_at = NULL, updated_at = CURRENT_TIMESTAMP
		WHERE status = 'grading'
	`)
	if err != nil {
		return 0, fmt.Errorf("intake recover startup: %w", err)
	}
	n, _ := res.RowsAffected()
	// Answers that failed only because this version could not read the key get another chance,
	// for the application may have been updated.
	unread := "%" + ispringparser.ErrKeyUnusable.Error() + "%"
	if res, err = s.db.ExecContext(ctx, `UPDATE OR IGNORE submission_intake SET status='accepted',retry_count=0,next_retry_at=NULL,updated_at=CURRENT_TIMESTAMP
 WHERE status='failed' AND last_error LIKE ?`, unread); err != nil {
		return n, fmt.Errorf("intake recover startup: %w", err)
	}
	if again, _ := res.RowsAffected(); again > 0 {
		n += again
		if _, err := s.db.ExecContext(ctx, `DELETE FROM submission_failure WHERE error_message LIKE ?
 AND attempt_token IN (SELECT attempt_token FROM submission_intake WHERE status='accepted')`, unread); err != nil {
			return n, fmt.Errorf("intake recover startup: %w", err)
		}
	}
	return n, nil
}

// releaseClaims is for a live worker whose grading transaction failed.
// Unlike RecoverStartup, it must not touch a different in-flight batch, or
// undo rows that were committed before the error was reported.
func (s *IntakeService) releaseClaims(ctx context.Context, batch []IntakeRecord) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, rec := range batch {
		if _, err := tx.ExecContext(ctx, `
			UPDATE submission_intake SET status = 'accepted', next_retry_at = NULL, updated_at = CURRENT_TIMESTAMP
			WHERE id = ? AND tenant_id = ? AND receipt_id = ? AND status = 'grading'`, rec.ID, rec.TenantID, rec.ReceiptID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ClaimBatch atomically claims up to limit due 'accepted' rows into 'grading' for the worker.
func (s *IntakeService) ClaimBatch(ctx context.Context, limit int) ([]IntakeRecord, error) {
	if limit <= 0 {
		limit = 5
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("intake claim begin tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	rows, err := tx.QueryContext(ctx, `
		SELECT id, receipt_id, tenant_id, peserta_id, no_id, session_id, mapel_id,
		       attempt_id, attempt_token, validasi, payload_sha256,
		       score_raw, max_score_raw, detail_xml, status, quarantine_reason,
		       submitted_at, retry_count, last_error
		FROM submission_intake
		WHERE status = 'accepted'
		  AND (next_retry_at IS NULL OR next_retry_at <= ?)
		ORDER BY id ASC
		LIMIT ?
	`, now, limit)
	if err != nil {
		return nil, fmt.Errorf("intake claim select: %w", err)
	}

	var batch []IntakeRecord
	for rows.Next() {
		var rec IntakeRecord
		if err := rows.Scan(
			&rec.ID, &rec.ReceiptID, &rec.TenantID, &rec.PesertaID, &rec.NoID,
			&rec.SessionID, &rec.MapelID, &rec.AttemptID, &rec.AttemptToken,
			&rec.Validasi, &rec.PayloadSHA256, &rec.ScoreRaw, &rec.MaxScoreRaw,
			&rec.DetailXML, &rec.Status, &rec.QuarantineReason, &rec.SubmittedAt,
			&rec.RetryCount, &rec.LastError,
		); err != nil {
			rows.Close()
			return nil, fmt.Errorf("intake claim scan: %w", err)
		}
		batch = append(batch, rec)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("intake claim rows: %w", err)
	}
	if len(batch) == 0 {
		_ = tx.Rollback()
		return nil, nil
	}

	for i := range batch {
		if _, err := tx.ExecContext(ctx, `
			UPDATE submission_intake
			SET status = 'grading', updated_at = CURRENT_TIMESTAMP
			WHERE id = ? AND status = 'accepted'
		`, batch[i].ID); err != nil {
			return nil, fmt.Errorf("intake claim update id=%d: %w", batch[i].ID, err)
		}
		batch[i].Status = IntakeStatusGrading
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("intake claim commit: %w", err)
	}
	committed = true
	return batch, nil
}

// ProcessClaimedBatch grades claimed intake records atomically in one transaction with
// per-record SAVEPOINT isolation, updating hasil_tes, hasil_tes_detail, cek_login, and submission_intake.
func (s *IntakeService) ProcessClaimedBatch(ctx context.Context, batch []IntakeRecord) error {
	if len(batch) == 0 {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("intake grade begin tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	for i, rec := range batch {
		sp := fmt.Sprintf("sp_intake_%d", i)
		if _, err := tx.ExecContext(ctx, "SAVEPOINT "+sp); err != nil {
			return fmt.Errorf("intake savepoint %s: %w", sp, err)
		}

		procErr := gradeAndPersistIntakeTx(ctx, tx, rec, IntakeStatusGraded, now)
		if procErr != nil {
			if _, rbErr := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+sp); rbErr != nil {
				return fmt.Errorf("intake rollback savepoint %s: %w", sp, rbErr)
			}
			if _, relErr := tx.ExecContext(ctx, "RELEASE SAVEPOINT "+sp); relErr != nil {
				return fmt.Errorf("intake release savepoint %s: %w", sp, relErr)
			}
			if err := s.markRetryOrFailTx(ctx, tx, rec, procErr, now); err != nil {
				return fmt.Errorf("intake mark retry/fail id=%d: %w", rec.ID, err)
			}
			continue
		}

		if _, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT "+sp); err != nil {
			return fmt.Errorf("intake release savepoint %s: %w", sp, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("intake grade commit: %w", err)
	}
	committed = true
	return nil
}

func (s *IntakeService) markRetryOrFailTx(ctx context.Context, tx *sql.Tx, rec IntakeRecord, cause error, now time.Time) error {
	nextRetry := rec.RetryCount + 1
	permanent := IsPermanent(cause) || nextRetry >= s.maxRetries
	if permanent {
		if _, err := tx.ExecContext(ctx, `
			UPDATE submission_intake
			SET status = 'failed', retry_count = ?, last_error = ?, next_retry_at = NULL, updated_at = CURRENT_TIMESTAMP
			WHERE id = ?
		`, nextRetry, cause.Error(), rec.ID); err != nil {
			return err
		}
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO submission_failure (tenant_id, no_id, validasi, attempt_token, error_message, submitted_at)
			VALUES (?, ?, ?, ?, ?, ?)
		`, rec.TenantID, rec.NoID, rec.Validasi, rec.AttemptToken, cause.Error(), rec.SubmittedAt)
		return nil
	}

	backoffSec := math.Min(math.Pow(2, float64(nextRetry-1)), 30)
	due := now.Add(time.Duration(backoffSec) * time.Second)
	_, err := tx.ExecContext(ctx, `
		UPDATE submission_intake
		SET status = 'accepted', retry_count = ?, last_error = ?, next_retry_at = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, nextRetry, cause.Error(), due, rec.ID)
	return err
}

// DecideQuarantined lets an authorized supervisor or admin approve or reject a pending_review submission.
func (s *IntakeService) DecideQuarantined(
	ctx context.Context,
	tenantID int,
	receiptID string,
	action string,
	actorID int,
	actorRole string,
	reason string,
) (*IntakeRecord, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, ErrReviewReasonRequired
	}
	action = strings.ToLower(strings.TrimSpace(action))
	if action != "approve" && action != "reject" {
		return nil, fmt.Errorf("submission: invalid review action %q", action)
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("review begin tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	var rec IntakeRecord
	err = tx.QueryRowContext(ctx, `
		SELECT id, receipt_id, tenant_id, peserta_id, no_id, session_id, mapel_id,
		       attempt_id, attempt_token, validasi, payload_sha256,
		       score_raw, max_score_raw, detail_xml, status, quarantine_reason,
		       submitted_at, retry_count, last_error
		FROM submission_intake
		WHERE tenant_id = ? AND receipt_id = ?
		LIMIT 1
	`, tenantID, receiptID).Scan(
		&rec.ID, &rec.ReceiptID, &rec.TenantID, &rec.PesertaID, &rec.NoID,
		&rec.SessionID, &rec.MapelID, &rec.AttemptID, &rec.AttemptToken,
		&rec.Validasi, &rec.PayloadSHA256, &rec.ScoreRaw, &rec.MaxScoreRaw,
		&rec.DetailXML, &rec.Status, &rec.QuarantineReason, &rec.SubmittedAt,
		&rec.RetryCount, &rec.LastError,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrIntakeNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("review lookup intake: %w", err)
	}
	if rec.Status != IntakeStatusPendingReview {
		return nil, ErrIntakeNotReviewable
	}

	if action == "approve" {
		// The attempt may have moved to another device after its answers were filed.
		if rec.QuarantineReason == ServerCopyReason {
			err := tx.QueryRowContext(ctx, `SELECT attempt_token FROM cek_login WHERE tenant_id = ? AND peserta_id = ? AND attempt_id = ?`,
				rec.TenantID, rec.PesertaID, rec.AttemptID).Scan(&rec.AttemptToken)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, fmt.Errorf("review find attempt: %w", err)
			}
		}
		// Ensure no conflicting canonical submission already exists.
		var existingID int64
		var existingStatus string
		var existingCopy bool
		checkErr := tx.QueryRowContext(ctx, `
			SELECT id, status, `+fromCopy+`
			FROM submission_intake
			WHERE tenant_id = ? AND validasi = ?
			  AND status IN ('accepted', 'grading', 'graded', 'approved')
			  AND id != ?
			LIMIT 1
		`, rec.TenantID, rec.Validasi, rec.ID).Scan(&existingID, &existingStatus, &existingCopy)
		if checkErr == nil {
			if !existingCopy || (existingStatus != IntakeStatusGraded && existingStatus != IntakeStatusApproved) {
				return nil, ErrOverwriteRejected
			}
			// Answers of the student's own device take the place of the copy the server kept.
			if err := makeRoomForLaterAnswers(ctx, tx, rec, existingID); err != nil {
				return nil, err
			}
		}
		if checkErr != nil && !errors.Is(checkErr, sql.ErrNoRows) {
			return nil, fmt.Errorf("review check conflict: %w", checkErr)
		}

		if err := gradeAndPersistIntakeTx(ctx, tx, rec, IntakeStatusApproved, now); err != nil {
			if strings.Contains(err.Error(), "graded essay response cannot be replaced") {
				return nil, ErrEssayGraded
			}
			return nil, fmt.Errorf("review grade approved submission: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE submission_intake
			SET reviewed_by = ?, reviewed_by_role = ?, review_reason = ?, reviewed_at = ?, updated_at = CURRENT_TIMESTAMP
			WHERE id = ?
		`, actorID, actorRole, reason, now, rec.ID); err != nil {
			return nil, fmt.Errorf("review stamp approval: %w", err)
		}
		rec.Status = IntakeStatusApproved
	} else {
		if _, err := tx.ExecContext(ctx, `
			UPDATE submission_intake
			SET status = 'rejected', reviewed_by = ?, reviewed_by_role = ?, review_reason = ?, reviewed_at = ?, updated_at = CURRENT_TIMESTAMP
			WHERE id = ?
		`, actorID, actorRole, reason, now, rec.ID); err != nil {
			return nil, fmt.Errorf("review stamp rejection: %w", err)
		}
		rec.Status = IntakeStatusRejected
	}

	metaBytes, _ := json.Marshal(map[string]any{
		"receipt_id":        rec.ReceiptID,
		"payload_sha256":    rec.PayloadSHA256,
		"validasi":          rec.Validasi,
		"quarantine_reason": rec.QuarantineReason,
		"decision":          action,
	})
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO submission_review_audit (
			tenant_id, entity_type, entity_id, peserta_id, session_id,
			actor_id, actor_role, action, reason, metadata_json
		) VALUES (?, 'submission_intake', ?, ?, ?, ?, ?, ?, ?, ?)
	`, rec.TenantID, rec.ReceiptID, rec.PesertaID, rec.SessionID,
		actorID, actorRole, "quarantine_"+action, reason, string(metaBytes),
	); err != nil {
		return nil, fmt.Errorf("review insert audit: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("review commit: %w", err)
	}
	committed = true
	rec.ReviewReason = reason
	rec.ReviewedByRole = actorRole
	rec.ReviewedAt = sql.NullTime{Time: now, Valid: true}
	return &rec, nil
}

// makeRoomForLaterAnswers lets grading overwrite the result of a copy. The decision itself is
// written to the audit by the caller.
func makeRoomForLaterAnswers(ctx context.Context, tx *sql.Tx, rec IntakeRecord, copyID int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM submission_intake WHERE id = ?`, copyID); err != nil {
		return fmt.Errorf("replace saved answers: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE hasil_tes SET status = 'in_progress', waktu_selesai = ? WHERE tenant_id = ? AND validasi = ?`,
		rec.SubmittedAt, rec.TenantID, rec.Validasi); err != nil {
		return fmt.Errorf("replace result of saved answers: %w", err)
	}
	return nil
}

// GetByReceipt fetches one intake row scoped to tenant.
func (s *IntakeService) GetByReceipt(ctx context.Context, tenantID int, receiptID string) (*IntakeRecord, error) {
	var rec IntakeRecord
	err := s.db.QueryRowContext(ctx, `
		SELECT id, receipt_id, tenant_id, peserta_id, no_id, session_id, mapel_id,
		       attempt_id, attempt_token, validasi, payload_sha256,
		       score_raw, max_score_raw, detail_xml, status, quarantine_reason,
		       submitted_at, graded_at, retry_count, last_error,
		       reviewed_by, reviewed_by_role, review_reason, reviewed_at, retention_until, created_at
		FROM submission_intake
		WHERE tenant_id = ? AND receipt_id = ?
		LIMIT 1
	`, tenantID, receiptID).Scan(
		&rec.ID, &rec.ReceiptID, &rec.TenantID, &rec.PesertaID, &rec.NoID,
		&rec.SessionID, &rec.MapelID, &rec.AttemptID, &rec.AttemptToken,
		&rec.Validasi, &rec.PayloadSHA256, &rec.ScoreRaw, &rec.MaxScoreRaw,
		&rec.DetailXML, &rec.Status, &rec.QuarantineReason, &rec.SubmittedAt,
		&rec.GradedAt, &rec.RetryCount, &rec.LastError,
		&rec.ReviewedBy, &rec.ReviewedByRole, &rec.ReviewReason, &rec.ReviewedAt,
		&rec.RetentionUntil, &rec.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrIntakeNotFound
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// GetStatusByAttemptToken reads only the public receipt fields needed when
// polling. Raw XML and reviewer metadata stay out of the polling path.
func (s *IntakeService) GetStatusByAttemptToken(ctx context.Context, tenantID, pesertaID int, attemptToken string) (*IntakeRecord, error) {
	return s.GetStatusForStudent(ctx, tenantID, pesertaID, attemptToken, 0, "")
}

// GetStatusForStudent verifies a receipt against the authenticated student and
// either the original attempt or its session. Only receipt metadata is returned.
func (s *IntakeService) GetStatusForStudent(ctx context.Context, tenantID, pesertaID int, attemptToken string, sessionID int, receiptID string) (*IntakeRecord, error) {
	if attemptToken == "" && sessionID <= 0 {
		return nil, ErrIntakeNotFound
	}
	// A copy that the server made says nothing to the student until it counts: the device can
	// still hand in its own answers.
	where := "tenant_id = ? AND peserta_id = ? AND NOT (quarantine_reason = ? AND status IN ('pending_review', 'rejected'))"
	args := []any{tenantID, pesertaID, ServerCopyReason}
	if attemptToken != "" {
		where += " AND attempt_token = ?"
		args = append(args, attemptToken)
	}
	if sessionID > 0 {
		where += " AND session_id = ?"
		args = append(args, sessionID)
	}
	if receiptID != "" {
		where += " AND receipt_id = ?"
		args = append(args, receiptID)
	}

	var rec IntakeRecord
	err := s.db.QueryRowContext(ctx, `
		SELECT receipt_id, payload_sha256, status, quarantine_reason, submitted_at, `+fromCopy+`,
		       EXISTS (SELECT 1 FROM cek_login active
		               WHERE active.tenant_id = candidate.tenant_id
		                 AND active.peserta_id = candidate.peserta_id
		                 AND active.session_id = candidate.session_id
		                 AND ((candidate.attempt_id <> '' AND active.attempt_id = candidate.attempt_id)
		                      OR active.attempt_token = candidate.attempt_token))
		FROM submission_intake candidate
		WHERE `+where+`
		ORDER BY CASE
			WHEN status IN ('graded', 'approved') THEN 1
			WHEN status IN ('accepted', 'grading') THEN 2
			WHEN status = 'pending_review' THEN 3
			ELSE 4
		END, id DESC
		LIMIT 1
	`, args...).Scan(
		&rec.ReceiptID, &rec.PayloadSHA256, &rec.Status, &rec.QuarantineReason, &rec.SubmittedAt, &rec.FromCopy, &rec.CurrentAttempt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrIntakeNotFound
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// Stats returns counts of submission_intake rows grouped by status.
func (s *IntakeService) Stats(ctx context.Context) (IntakeStats, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM submission_intake GROUP BY status`)
	if err != nil {
		return IntakeStats{}, err
	}
	defer rows.Close()

	var st IntakeStats
	for rows.Next() {
		var status string
		var cnt int
		if err := rows.Scan(&status, &cnt); err != nil {
			return IntakeStats{}, err
		}
		switch status {
		case IntakeStatusAccepted:
			st.AcceptedCount = cnt
		case IntakeStatusGrading:
			st.GradingCount = cnt
		case IntakeStatusGraded, IntakeStatusApproved:
			st.GradedCount += cnt
		case IntakeStatusPendingReview:
			st.PendingReviewCount = cnt
		case IntakeStatusFailed:
			st.FailedCount = cnt
		}
	}
	return st, rows.Err()
}

// gradeAndPersistIntakeTx performs authoritative grading, writes hasil_tes + hasil_tes_detail,
// archives/clears active cek_login, and marks submission_intake as finalStatus ('graded' or 'approved').
func gradeAndPersistIntakeTx(ctx context.Context, tx *sql.Tx, rec IntakeRecord, finalStatus string, now time.Time) error {
	// 1. Immutability guard on hasil_tes (protects finalized results and teacher essay grades).
	var existingStatus string
	var existingXML, existingHash sql.NullString
	errHT := tx.QueryRowContext(ctx, `
		SELECT status, detail_xml, payload_sha256
		FROM hasil_tes
		WHERE tenant_id = ? AND validasi = ?
		LIMIT 1
	`, rec.TenantID, rec.Validasi).Scan(&existingStatus, &existingXML, &existingHash)
	if errHT == nil && existingStatus == "submitted" {
		storedHash := existingHash.String
		if storedHash == "" && existingXML.Valid {
			storedHash = PayloadHash(existingXML.String)
		}
		if storedHash == rec.PayloadSHA256 {
			// Idempotent replay: ensure intake row is marked graded and active cek_login cleared.
			if _, err := tx.ExecContext(ctx, `
				UPDATE submission_intake
				SET status = ?, graded_at = COALESCE(graded_at, ?), last_error = '', updated_at = CURRENT_TIMESTAMP
				WHERE id = ?
			`, finalStatus, now, rec.ID); err != nil {
				return fmt.Errorf("update intake idempotent: %w", err)
			}
			_, err := archiveAndDeleteActiveCekLoginTx(ctx, tx, rec.TenantID, rec.PesertaID, rec.AttemptToken, "submitted", 0, "final submission graded", now)
			return err
		}
		return Permanent(ErrOverwriteRejected)
	}
	if errHT != nil && !errors.Is(errHT, sql.ErrNoRows) {
		return fmt.Errorf("check hasil_tes immutability: %w", errHT)
	}

	// 2. Parse detail_xml.
	if strings.TrimSpace(rec.DetailXML) == "" {
		return Permanent(fmt.Errorf("detail XML is required"))
	}
	detailReport, err := ispringparser.ParseDetailedResults(rec.DetailXML)
	if err != nil {
		return Permanent(fmt.Errorf("invalid detail XML: %w", err))
	}
	if detailReport == nil {
		return Permanent(fmt.Errorf("detail report is nil"))
	}

	// 3. Resolve mapel_id if absent on the intake record.
	mapelID := rec.MapelID
	if !mapelID.Valid && rec.SessionID.Valid {
		var fallbackMapelID int
		if fErr := tx.QueryRowContext(ctx, `
			SELECT e.mapel_id
			FROM exam_session es
			JOIN exam e ON es.exam_id = e.id
			WHERE es.id = ? AND es.tenant_id = ?
		`, rec.SessionID.Int64, rec.TenantID).Scan(&fallbackMapelID); fErr == nil {
			mapelID = sql.NullInt64{Int64: int64(fallbackMapelID), Valid: true}
		}
	}

	// 4. Authoritative server-side grading against package answer key when available.
	key, snapshot, err := loadAnswerKey(ctx, tx, rec.TenantID, rec.SessionID)
	if err != nil {
		return err
	}
	var graded ispringparser.GradeResult
	if key != nil {
		graded = ispringparser.Grade(key, detailReport)
		if graded.MaxScore <= 0 {
			return fmt.Errorf("answer key max score must be positive, got %.2f", graded.MaxScore)
		}
	} else {
		derivedScore, derivedMax := ispringparser.DerivedScore(detailReport)
		if derivedMax <= 0 {
			return fmt.Errorf("derived max score must be positive, got %.2f", derivedMax)
		}
		clientScore, parseErr := strconv.ParseFloat(rec.ScoreRaw, 64)
		if parseErr != nil {
			return Permanent(fmt.Errorf("invalid client score %q: %w", rec.ScoreRaw, parseErr))
		}
		const scoreTolerance = 0.05
		if !ispringparser.ScoresConsistent(clientScore, derivedScore, scoreTolerance) {
			return Permanent(fmt.Errorf("score mismatch (client=%.2f, derived=%.2f) for peserta %d", clientScore, derivedScore, rec.PesertaID))
		}
		graded = ispringparser.GradeResult{
			Score:     derivedScore,
			MaxScore:  derivedMax,
			Source:    ispringparser.ScoreSourceClient,
			Questions: detailReport.Questions,
		}
	}

	scoreStr := strconv.FormatFloat(graded.Score, 'f', 2, 64)
	maxScoreStr := strconv.FormatFloat(graded.MaxScore, 'f', 2, 64)

	// 5. Insert/upsert hasil_tes carrying receipt_id and payload_sha256.
	_, err = tx.ExecContext(ctx, `
		INSERT INTO hasil_tes (
			tenant_id, peserta_id, mapel_id, exam_session_id,
			skor, skor_maks, score_source, detail_xml,
			status, validasi, waktu_selesai, receipt_id, payload_sha256
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'submitted', ?, ?, ?, ?)
		ON CONFLICT(tenant_id, validasi) DO UPDATE SET
			exam_session_id = COALESCE(excluded.exam_session_id, hasil_tes.exam_session_id),
			skor = excluded.skor,
			skor_maks = excluded.skor_maks,
			score_source = excluded.score_source,
			detail_xml = excluded.detail_xml,
			status = 'submitted',
			receipt_id = excluded.receipt_id,
			payload_sha256 = excluded.payload_sha256,
			waktu_selesai = COALESCE(hasil_tes.waktu_selesai, excluded.waktu_selesai)
	`, rec.TenantID, rec.PesertaID, mapelID, rec.SessionID,
		scoreStr, maxScoreStr, graded.Source, rec.DetailXML,
		rec.Validasi, rec.SubmittedAt, rec.ReceiptID, rec.PayloadSHA256,
	)
	if err != nil {
		return fmt.Errorf("upsert hasil_tes: %w", err)
	}

	var hasilTesID int
	if err := tx.QueryRowContext(ctx,
		`SELECT id FROM hasil_tes WHERE tenant_id = ? AND validasi = ?`,
		rec.TenantID, rec.Validasi,
	).Scan(&hasilTesID); err != nil {
		return fmt.Errorf("select hasil_tes id: %w", err)
	}

	// If a late submission was approved, its attempt can already be in
	// history. Never borrow placement from another attempt or today's roster.
	if err := tx.QueryRowContext(ctx, `
		SELECT max(analysis_class_id), max(ruang_id) FROM (
			SELECT analysis_class_id, ruang_id FROM cek_login
			WHERE tenant_id=?1 AND peserta_id=?2 AND session_id IS ?3 AND attempt_token=?4
				AND (?5='' OR attempt_id=?5)
			UNION ALL
			SELECT analysis_class_id, ruang_id FROM cek_login_history
			WHERE tenant_id=?1 AND peserta_id=?2 AND session_id IS ?3 AND attempt_token=?4
				AND (?5='' OR attempt_id=?5)
		) HAVING count(*)=1`, rec.TenantID, rec.PesertaID, rec.SessionID, rec.AttemptToken,
		rec.AttemptID).Scan(&snapshot.classID, &snapshot.roomID); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read attempt placement: %w", err)
	}
	if err := replaceDetails(ctx, tx, hasilTesID, snapshot, len(detailReport.Questions), graded.Questions); err != nil {
		return err
	}

	// 6. Archive (if cek_login_history exists) & delete active cek_login row scoped by attempt_token.
	if _, err := archiveAndDeleteActiveCekLoginTx(ctx, tx, rec.TenantID, rec.PesertaID, rec.AttemptToken, "submitted", 0, "final submission graded", now); err != nil {
		return fmt.Errorf("close active cek_login: %w", err)
	}

	// 7. The result is settled, so the copies the server kept have done their work.
	if err := dropCopies(ctx, tx, rec.TenantID, rec.Validasi, rec.ID); err != nil {
		return err
	}
	// After an automatic one the saved answers stay: with more time the student goes on.
	if _, err := tx.ExecContext(ctx, `DELETE FROM exam_answer_copy WHERE attempt_id = ? AND tenant_id = ?
		AND NOT EXISTS (SELECT 1 FROM submission_intake WHERE id = ? AND collected <> '')`,
		rec.AttemptID, rec.TenantID, rec.ID); err != nil {
		return fmt.Errorf("drop answer copy: %w", err)
	}
	if err := dropSteps(ctx, tx, rec.AttemptID); err != nil {
		return err
	}

	// 8. Transition submission_intake to finalStatus atomically.
	if _, err := tx.ExecContext(ctx, `
		UPDATE submission_intake
		SET status = ?, graded_at = ?, last_error = '', updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, finalStatus, now, rec.ID); err != nil {
		return fmt.Errorf("update submission_intake final status: %w", err)
	}

	return nil
}

// archiveAndDeleteActiveCekLoginTx copies an active cek_login row into cek_login_history (when the
// history table is present) before removing it from cek_login so attempt history is preserved.
func archiveAndDeleteActiveCekLoginTx(
	ctx context.Context,
	tx *sql.Tx,
	tenantID, pesertaID int,
	attemptToken, finalStatus string,
	closedBy int,
	closeReason string,
	now time.Time,
) (int64, error) {
	var hasHistory int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='cek_login_history'
	`).Scan(&hasHistory); err != nil {
		return 0, fmt.Errorf("check attempt history table: %w", err)
	}
	if hasHistory > 0 {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO cek_login_history (
				attempt_id, tenant_id, peserta_id, ruang_id, mapel_id, session_id,
				attempt_token, device_id, lease_epoch, attempt_status,
				tab_switch_count, exit_total, answered_count, total_questions,
				login_time, closed_at, closed_by, close_reason
			)
			SELECT COALESCE(attempt_id, ''), tenant_id, peserta_id, ruang_id, mapel_id, session_id,
			       COALESCE(attempt_token, ''), COALESCE(device_id, ''), COALESCE(lease_epoch, 1), ?,
			       COALESCE(tab_switch_count, 0), COALESCE(exit_total, 0), COALESCE(answered_count, 0), COALESCE(total_questions, 0),
			       login_time, ?, ?, ?
			FROM cek_login
			WHERE tenant_id = ? AND peserta_id = ? AND attempt_token = ?
		`, finalStatus, now, closedBy, closeReason, tenantID, pesertaID, attemptToken); err != nil {
			return 0, fmt.Errorf("archive submitted attempt: %w", err)
		}
	}

	res, err := tx.ExecContext(ctx,
		`DELETE FROM cek_login WHERE peserta_id = ? AND tenant_id = ? AND attempt_token = ?`,
		pesertaID, tenantID, attemptToken,
	)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}
