package handlers

import (
	"database/sql"
	"errors"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// SubmissionReviewItem represents one quarantined or failed intake item for supervisor/admin review.
type SubmissionReviewItem struct {
	ReceiptID        string  `json:"receipt_id"`
	PesertaID        int     `json:"peserta_id"`
	NoID             string  `json:"no_id"`
	Nama             *string `json:"nama,omitempty"`
	SessionID        *int    `json:"session_id,omitempty"`
	Status           string  `json:"status"`
	QuarantineReason string  `json:"quarantine_reason"`
	LastError        string  `json:"last_error,omitempty"`
	PayloadSHA256    string  `json:"payload_sha256"`
	SubmittedAt      string  `json:"submitted_at"`
	ReviewedByRole   string  `json:"reviewed_by_role,omitempty"`
	ReviewReason     string  `json:"review_reason,omitempty"`
	ReviewedAt       *string `json:"reviewed_at,omitempty"`
	RetentionUntil   *string `json:"retention_until,omitempty"`
}

// GetStudentSubmissionStatus lets an authenticated student verify the durable server state
// (accepted, pending_review, graded, rejected) of their own attempt_token.
func GetStudentSubmissionStatus(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(int)
	pesertaID, _ := c.Locals("user_id").(int)
	attemptToken := strings.TrimSpace(c.Query("attempt_token"))
	if attemptToken == "" {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "attempt_token is required")
	}
	if SubmissionIntake == nil {
		return utils.SuccessResponse(c, fiber.Map{
			"submission_status": "not_found",
		}, "Submission intake not configured")
	}

	rec, err := SubmissionIntake.GetStatusByAttemptToken(c.Context(), tenantID, pesertaID, attemptToken)
	if err != nil {
		if errors.Is(err, submission.ErrIntakeNotFound) {
			return utils.SuccessResponse(c, fiber.Map{
				"submission_status": "not_found",
			}, "No server submission recorded for this attempt")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to query submission status")
	}

	status := rec.Status
	if status == submission.IntakeStatusApproved {
		status = submission.IntakeStatusGraded
	}
	return utils.SuccessResponse(c, fiber.Map{
		"receipt_id":        rec.ReceiptID,
		"payload_sha256":    rec.PayloadSHA256,
		"submission_status": status,
		"quarantine_reason": rec.QuarantineReason,
		"submitted_at":      rec.SubmittedAt,
	}, "Submission status retrieved")
}

// ListSubmissionReviews lists quarantined/failed submissions scoped to the caller's tenant and
// (for supervisors) strictly to students in their assigned room.
func ListSubmissionReviews(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(int)
	role, _ := c.Locals("role").(string)
	if role != "supervisor" && role != "teacher" && role != "admin" {
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Unauthorized access")
	}

	statusFilter := strings.TrimSpace(c.Query("status"))
	query := `
		SELECT si.receipt_id, si.peserta_id, si.no_id, p.nama_peserta, si.session_id,
		       si.status, si.quarantine_reason, si.last_error, si.payload_sha256,
		       CAST(si.submitted_at AS TEXT), si.reviewed_by_role, si.review_reason,
		       CAST(si.reviewed_at AS TEXT), CAST(si.retention_until AS TEXT)
		FROM submission_intake si
		LEFT JOIN peserta p ON p.id = si.peserta_id AND p.tenant_id = si.tenant_id AND p.deleted_at IS NULL
		WHERE si.tenant_id = ?`
	args := []any{tenantID}

	if statusFilter != "" {
		query += ` AND si.status = ?`
		args = append(args, statusFilter)
	} else {
		query += ` AND si.status IN ('pending_review', 'failed')`
	}

	if role == "teacher" {
		room, sid := teacherRoom(c)
		if sid <= 0 || room <= 0 {
			return utils.ErrorResponse(c, 403, "Pilih ruang dari jadwal Anda.")
		}
		query += " AND si.session_id=?" + teacherMembership
		args = append(args, sid, sid, room, sid)
	}
	if role == "supervisor" {
		ruangID, ok := c.Locals("user_id").(int)
		if !ok || ruangID <= 0 {
			return utils.ErrorResponse(c, fiber.StatusForbidden, "Invalid supervisor room identity")
		}
		query += `
			AND (
				p.ruang_id = ?
				OR (
					(p.ruang_id IS NULL OR p.ruang_id = 0)
					AND EXISTS (
						SELECT 1 FROM exam_session_ruang esr
						JOIN exam_session_kelas esk ON esk.session_id = esr.session_id
						WHERE esr.ruang_id = ? AND esk.kelas_id = p.kelas_id
						  AND (si.session_id IS NULL OR esr.session_id = si.session_id)
					)
				)
			)`
		args = append(args, ruangID, ruangID)
	}

	query += ` ORDER BY si.created_at DESC, si.id DESC LIMIT 200`

	rows, err := db.DB.QueryContext(c.Context(), query, args...)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load submission reviews")
	}
	defer rows.Close()

	list := []SubmissionReviewItem{}
	for rows.Next() {
		var item SubmissionReviewItem
		var nama, reviewedAt, retentionUntil sql.NullString
		var sessionID sql.NullInt64
		if err := rows.Scan(
			&item.ReceiptID, &item.PesertaID, &item.NoID, &nama, &sessionID,
			&item.Status, &item.QuarantineReason, &item.LastError, &item.PayloadSHA256,
			&item.SubmittedAt, &item.ReviewedByRole, &item.ReviewReason,
			&reviewedAt, &retentionUntil,
		); err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to read submission reviews")
		}
		if nama.Valid {
			item.Nama = &nama.String
		}
		if sessionID.Valid {
			sid := int(sessionID.Int64)
			item.SessionID = &sid
		}
		if reviewedAt.Valid {
			item.ReviewedAt = &reviewedAt.String
		}
		if retentionUntil.Valid {
			item.RetentionUntil = &retentionUntil.String
		}
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to iterate submission reviews")
	}
	return utils.SuccessResponse(c, list, "Submission reviews retrieved")
}

// DecideSubmissionReview lets an authorized room supervisor or tenant admin approve or reject
// a quarantined late/closed submission with a mandatory audit reason.
func DecideSubmissionReview(c *fiber.Ctx) error {
	tenantID, _ := c.Locals("tenant_id").(int)
	role, _ := c.Locals("role").(string)
	actorID, _ := c.Locals("user_id").(int)
	if role != "supervisor" && role != "teacher" && role != "admin" {
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Unauthorized access")
	}
	if SubmissionIntake == nil {
		return utils.ErrorResponse(c, fiber.StatusServiceUnavailable, "Submission intake unavailable")
	}

	receiptID := strings.TrimSpace(c.Params("receipt_id"))
	if receiptID == "" {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "receipt_id is required")
	}

	var req struct {
		Action string `json:"action"`
		Reason string `json:"reason"`
	}
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body")
	}

	rec, err := SubmissionIntake.GetByReceipt(c.Context(), tenantID, receiptID)
	if err != nil {
		if errors.Is(err, submission.ErrIntakeNotFound) {
			return utils.ErrorResponse(c, fiber.StatusNotFound, "Quarantined submission not found")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load quarantined submission")
	}

	sessionID := 0
	if rec.SessionID.Valid {
		sessionID = int(rec.SessionID.Int64)
	}
	if err := AssertSupervisorOwnsPeserta(c, rec.PesertaID, sessionID); err != nil {
		return utils.ErrorResponse(c, fiber.StatusForbidden, err.Error())
	}

	decided, err := SubmissionIntake.DecideQuarantined(
		c.Context(), tenantID, receiptID, req.Action, actorID, role, req.Reason,
	)
	if err != nil {
		switch {
		case errors.Is(err, submission.ErrReviewReasonRequired):
			return utils.ErrorResponse(c, fiber.StatusBadRequest, "Alasan keputusan wajib diisi")
		case errors.Is(err, submission.ErrIntakeNotReviewable):
			return utils.ErrorResponse(c, fiber.StatusConflict, "Kiriman tidak lagi berada dalam status menunggu pemeriksaan")
		case errors.Is(err, submission.ErrOverwriteRejected):
			return utils.ErrorResponse(c, fiber.StatusConflict, "Peserta sudah memiliki nilai final; persetujuan ditolak untuk mencegah timpa nilai")
		default:
			return utils.ErrorResponse(c, fiber.StatusBadRequest, err.Error())
		}
	}

	return utils.SuccessResponse(c, fiber.Map{
		"receipt_id":     decided.ReceiptID,
		"status":         decided.Status,
		"review_reason":  decided.ReviewReason,
		"payload_sha256": decided.PayloadSHA256,
	}, "Keputusan pemeriksaan kiriman berhasil dicatat")
}
