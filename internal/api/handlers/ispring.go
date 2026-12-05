package handlers

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	ispringparser "github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/utils"
)

var SubmissionQueue submission.Queue
var SubmissionIntake *submission.IntakeService
var SubmissionIntakeNotify func()

func SetSubmissionQueue(q submission.Queue) {
	SubmissionQueue = q
}

func SetSubmissionIntake(svc *submission.IntakeService, notify func()) {
	SubmissionIntake = svc
	SubmissionIntakeNotify = notify
}

func isClientProtocolV2(c *fiber.Ctx) bool {
	return strings.TrimSpace(c.Get("X-Aether-Client-Protocol")) == "2"
}

func ISpringWebhook(c *fiber.Ctx) error {
	var tenantID int
	if tid, ok := c.Locals("tenant_id").(int); ok {
		tenantID = tid
	}

	noID := strings.TrimSpace(c.FormValue("sid"))
	if noID == "" {
		noID = strings.TrimSpace(c.FormValue("USER_NAME"))
	}
	if noID == "" {
		return c.Status(fiber.StatusBadRequest).SendString("Missing student identifier (sid / USER_NAME)")
	}

	score := c.FormValue("sp")
	maxScore := c.FormValue("tp")
	detailXML := c.FormValue("dr")
	attemptToken := c.FormValue("attempt_token")
	if attemptToken == "" {
		attemptToken = c.FormValue("AETHER_ATTEMPT_TOKEN")
	}

	// Clause 2.13: explicit guard for empty attempt token before query execution
	if strings.TrimSpace(attemptToken) == "" {
		return c.Status(fiber.StatusForbidden).SendString("invalid attempt token")
	}

	// P0-1: Numeric validation for score (sp) and maxScore (tp)
	clientScore, err := strconv.ParseFloat(score, 64)
	if err != nil || math.IsNaN(clientScore) || math.IsInf(clientScore, 0) || clientScore < 0 {
		return c.Status(fiber.StatusBadRequest).SendString("Invalid or missing score (sp)")
	}

	clientMaxScore, err := strconv.ParseFloat(maxScore, 64)
	if err != nil || math.IsNaN(clientMaxScore) || math.IsInf(clientMaxScore, 0) || clientMaxScore <= 0 {
		return c.Status(fiber.StatusBadRequest).SendString("Invalid or missing max score (tp)")
	}

	// P0-1: detail XML (dr) is mandatory
	if strings.TrimSpace(detailXML) == "" {
		return c.Status(fiber.StatusBadRequest).SendString("Missing iSpring detailed results XML (dr is required)")
	}
	if _, err := ispringparser.ParseDetailedResults(detailXML); err != nil {
		return c.Status(fiber.StatusBadRequest).SendString("Invalid iSpring detailed results XML")
	}

	// Resolve tenant + peserta + session from the attempt_token alone. The webhook is public and
	// the client-controlled X-Tenant-ID (held in c.Locals("tenant_id")) is NOT trusted
	// (review finding H6 / iSpring F3): the attempt_token is crypto-random and globally
	// unique, so it is the authoritative key for both tenant and session.
	var resolvedTenantID int
	var pesertaID int
	var mapelID sql.NullInt64
	var sessionID sql.NullInt64
	var locked bool
	var attemptID string
	var closedForReview bool
	var closedReviewReason string
	sanitizedNoID := SanitizeFormulaField(noID)
	err = db.DB.QueryRowContext(c.Context(), `
		SELECT cl.tenant_id, cl.peserta_id, cl.mapel_id, cl.session_id, COALESCE(cl.locked, 0)
		  FROM cek_login cl
		  JOIN peserta p ON cl.peserta_id = p.id AND cl.tenant_id = p.tenant_id
		 WHERE cl.attempt_token = ? AND (p.no_id = ? OR p.no_id = ?)
		 LIMIT 1
	`, attemptToken, noID, sanitizedNoID).Scan(&resolvedTenantID, &pesertaID, &mapelID, &sessionID, &locked)
	if errors.Is(err, sql.ErrNoRows) {
		// Check if this attempt_token belongs to an already-archived/submitted/closed attempt.
		if SubmissionIntake != nil {
			var histStatus string
			histErr := db.DB.QueryRowContext(c.Context(), `
				SELECT h.tenant_id, h.peserta_id, h.mapel_id, h.session_id,
				       COALESCE(h.attempt_id, ''), COALESCE(h.attempt_status, '')
				FROM cek_login_history h
				JOIN peserta p ON h.peserta_id = p.id AND h.tenant_id = p.tenant_id
				WHERE h.attempt_token = ? AND (p.no_id = ? OR p.no_id = ?)
				ORDER BY h.id DESC
				LIMIT 1
			`, attemptToken, noID, sanitizedNoID).Scan(
				&resolvedTenantID, &pesertaID, &mapelID, &sessionID, &attemptID, &histStatus,
			)
			if histErr == nil {
				if histStatus == "transferred" || histStatus == "archived_reset" {
					return c.Status(fiber.StatusForbidden).SendString("attempt token superseded or reset")
				}
				closedForReview = histStatus == "closed_no_submission"
				if closedForReview {
					closedReviewReason = "submitted after force-close"
				}
				// If histStatus == "submitted", fall through to IntakeService idempotency check
				// so lost-response retries return the original receipt and conflicting payloads 409.
				err = nil
			} else if isTableMissingErr(histErr) || errors.Is(histErr, sql.ErrNoRows) {
				// Also check submission_intake directly for idempotent retries after cek_login cleanup.
				var intakeTenant, intakePeserta int
				var intakeMapel, intakeSession sql.NullInt64
				var intakeAttemptID string
				inErr := db.DB.QueryRowContext(c.Context(), `
					SELECT si.tenant_id, si.peserta_id, si.mapel_id, si.session_id, COALESCE(si.attempt_id, '')
					FROM submission_intake si
					JOIN peserta p ON si.peserta_id = p.id AND si.tenant_id = p.tenant_id
					WHERE si.attempt_token = ? AND (p.no_id = ? OR p.no_id = ?)
					ORDER BY si.id DESC
					LIMIT 1
				`, attemptToken, noID, sanitizedNoID).Scan(&intakeTenant, &intakePeserta, &intakeMapel, &intakeSession, &intakeAttemptID)
				if inErr == nil {
					resolvedTenantID, pesertaID, mapelID, sessionID, attemptID = intakeTenant, intakePeserta, intakeMapel, intakeSession, intakeAttemptID
					err = nil
				} else {
					return c.Status(fiber.StatusForbidden).SendString("active session not found")
				}
			} else {
				return c.Status(fiber.StatusInternalServerError).SendString("session lookup failed")
			}
		} else {
			return c.Status(fiber.StatusForbidden).SendString("active session not found")
		}
	} else if err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString("session lookup failed")
	} else {
		// Best-effort read attempt_id if migration 039 is applied.
		_ = db.DB.QueryRowContext(c.Context(), `
			SELECT COALESCE(attempt_id, '') FROM cek_login
			WHERE tenant_id = ? AND peserta_id = ? AND attempt_token = ?
			LIMIT 1
		`, resolvedTenantID, pesertaID, attemptToken).Scan(&attemptID)
	}
	if locked {
		return c.Status(fiber.StatusForbidden).SendString("session is locked")
	}
	tenantID = resolvedTenantID // override the header-derived tenant with the authoritative value
	c.Locals("tenant_id", resolvedTenantID)

	if !mapelID.Valid && sessionID.Valid {
		_ = db.DB.QueryRowContext(c.Context(), `
			SELECT e.mapel_id
			FROM exam_session es
			JOIN exam e ON es.exam_id = e.id
			WHERE es.id = ? AND es.tenant_id = ?
		`, sessionID.Int64, tenantID).Scan(&mapelID)
	}

	// validasi: session-based key (tenant_noID_sessionID) for new sessions; the legacy
	// mapel-based key for sessions without a session_id so old results stay reachable
	// (Requirement 14.2, AD-1). The unique index hasil_tes(tenant_id, validasi) is unchanged.
	validasi := fmt.Sprintf("%d_%s_%d", tenantID, noID, mapelID.Int64)
	if sessionID.Valid {
		validasi = fmt.Sprintf("%d_%s_%d", tenantID, noID, int(sessionID.Int64))
	}

	submittedAt := time.Now().UTC()

	// P0-B Single-Source-of-Truth durable SQLite intake path.
	if SubmissionIntake != nil {
		quarantine := closedForReview
		quarantineReason := closedReviewReason
		if !quarantine {
			if graceErr := submission.CheckGrace(c.Context(), db.DB, tenantID, attemptToken, submittedAt); graceErr != nil {
				if errors.Is(graceErr, submission.ErrGraceExceeded) {
					quarantine = true
					quarantineReason = graceRejectedMessage
				} else if !errors.Is(graceErr, sql.ErrNoRows) {
					// sql.ErrNoRows happens only on idempotent replay after cek_login was cleared;
					// RecordFinalSubmission will match the existing canonical intake/hasil_tes row.
					return c.Status(fiber.StatusInternalServerError).SendString("session lookup failed")
				}
			}
		}

		res, intakeErr := SubmissionIntake.RecordFinalSubmission(c.Context(), submission.IntakeRequest{
			TenantID:         tenantID,
			PesertaID:        pesertaID,
			NoID:             noID,
			SessionID:        sessionID,
			MapelID:          mapelID,
			AttemptID:        attemptID,
			AttemptToken:     attemptToken,
			Validasi:         validasi,
			ScoreRaw:         score,
			MaxScoreRaw:      maxScore,
			DetailXML:        detailXML,
			Quarantine:       quarantine,
			QuarantineReason: quarantineReason,
			SubmittedAt:      submittedAt,
		})
		if intakeErr != nil {
			switch {
			case errors.Is(intakeErr, submission.ErrOverwriteRejected):
				return c.Status(fiber.StatusConflict).SendString("final submission already recorded; overwrite rejected")
			case errors.Is(intakeErr, submission.ErrQuarantineCapReached):
				return c.Status(fiber.StatusTooManyRequests).SendString("quarantine submission limit reached for this attempt")
			default:
				log.Printf("[WEBHOOK] durable intake error (tenant=%d no_id=%s): %v", tenantID, noID, intakeErr)
				return c.Status(fiber.StatusInternalServerError).SendString("Failed to store submission")
			}
		}

		c.Set("X-Aether-Receipt-Id", res.ReceiptID)
		c.Set("X-Aether-Submission-Status", res.Status)
		c.Set("X-Aether-Payload-Hash", res.PayloadSHA256)

		if res.Quarantined {
			// Only emit 202 to protocol v2 clients that understand quarantine semantics; legacy
			// clients treat any 2xx (res.ok) as final success, so they continue receiving 409
			// while the server still preserves the quarantined payload for supervisor review.
			if isClientProtocolV2(c) {
				return c.Status(fiber.StatusAccepted).JSON(fiber.Map{
					"status":  "success",
					"message": "Kiriman terlambat disimpan di antrean pemeriksaan pengawas",
					"data": fiber.Map{
						"receipt_id":        res.ReceiptID,
						"payload_sha256":    res.PayloadSHA256,
						"submission_status": res.Status,
						"quarantine_reason": res.QuarantineReason,
						"deduplicated":      res.Deduplicated,
					},
				})
			}
			return c.Status(fiber.StatusConflict).SendString(res.QuarantineReason)
		}

		if SubmissionIntakeNotify != nil && !res.Deduplicated {
			SubmissionIntakeNotify()
		}

		if isClientProtocolV2(c) {
			msg := "Result received successfully"
			if res.Deduplicated {
				msg = "Result already submitted successfully"
			}
			return c.Status(fiber.StatusOK).JSON(fiber.Map{
				"status":  "success",
				"message": msg,
				"data": fiber.Map{
					"receipt_id":        res.ReceiptID,
					"payload_sha256":    res.PayloadSHA256,
					"submission_status": res.Status,
					"deduplicated":      res.Deduplicated,
				},
			})
		}
		if res.Deduplicated {
			return c.SendString("Result already submitted successfully")
		}
		return c.SendString("Result received successfully")
	}

	// Legacy filesystem queue fallback path (preserved for unit tests injecting bare SubmissionQueue).
	if err := submission.CheckGrace(c.Context(), db.DB, tenantID, attemptToken, submittedAt); err != nil {
		if errors.Is(err, submission.ErrGraceExceeded) {
			recordGraceRejection(tenantID, noID, validasi, attemptToken, submittedAt)
			return c.Status(fiber.StatusConflict).SendString("grace period exceeded")
		}
		return c.Status(fiber.StatusInternalServerError).SendString("session lookup failed")
	}

	// P0-2: Immutability check - if already submitted, acknowledge idempotently without re-queuing
	var existingStatus string
	_ = db.DB.QueryRowContext(c.Context(), `
		SELECT status FROM hasil_tes WHERE tenant_id = ? AND validasi = ?
	`, tenantID, validasi).Scan(&existingStatus)
	if existingStatus == "submitted" {
		return c.SendString("Result already submitted successfully")
	}

	job := &submission.SubmissionJob{
		TenantID:     tenantID,
		NoID:         noID,
		Score:        score,
		MaxScore:     maxScore,
		DetailXML:    detailXML,
		AttemptToken: attemptToken,
		Validasi:     validasi,
		SubmittedAt:  submittedAt,
	}
	if err := SubmissionQueue.Enqueue(c.Context(), job); err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString("Failed to queue result")
	}
	return c.SendString("Result received successfully")
}

func isTableMissingErr(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "no such table")
}

// graceRejectedMessage is the submission_failure.error_message for a webhook refused by
// CheckGrace.
const graceRejectedMessage = "grace period exceeded"

// recordGraceRejection writes one submission_failure row per attempt for a late webhook.
// Errors are logged only: the 409 response must not change because of a reporting failure.
func recordGraceRejection(tenantID int, noID, validasi, attemptToken string, submittedAt time.Time) {
	var exists int
	if err := db.DB.QueryRow(`
		SELECT COUNT(*) FROM submission_failure
		WHERE tenant_id = ? AND attempt_token = ? AND error_message = ?
	`, tenantID, attemptToken, graceRejectedMessage).Scan(&exists); err != nil {
		log.Printf("[WEBHOOK] grace rejection lookup failed (tenant=%d no_id=%s): %v", tenantID, noID, err)
		return
	}
	if exists > 0 {
		return
	}
	if err := submission.RecordFailure(db.DB, &submission.SubmissionJob{
		TenantID:     tenantID,
		NoID:         noID,
		Validasi:     validasi,
		AttemptToken: attemptToken,
		LastError:    graceRejectedMessage,
		SubmittedAt:  submittedAt,
	}); err != nil {
		log.Printf("[WEBHOOK] %v", err)
	}
}

// GetEducationalAnalysis returns educational breakdowns for mapels
func GetEducationalAnalysis(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)

	stats, err := queryItemStats(c, tenantID)
	if err == errScopeForbidden {
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Unauthorized access")
	}
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load question analytics")
	}

	type QuestionMetric struct {
		SoalPackageID int    `json:"soal_package_id"`
		PackageNama   string `json:"package_nama"`
		MapelID       int    `json:"mapel_id"`
		QuestionID    string `json:"question_id"`
		QuestionText  string `json:"question_text"`
		QuestionType  string `json:"question_type"`
		CorrectCount  int    `json:"correct_count"`
		TotalCount    int    `json:"total_count"`
	}

	var list []QuestionMetric
	for _, s := range stats {
		list = append(list, QuestionMetric{
			SoalPackageID: s.SoalPackageID, PackageNama: s.PackageNama, MapelID: s.MapelID,
			QuestionID: s.QuestionID, QuestionText: s.QuestionText, QuestionType: s.QuestionType,
			CorrectCount: s.CorrectCount, TotalCount: s.TotalCount,
		})
	}

	return utils.SuccessResponse(c, list, "Educational analysis retrieved")
}
