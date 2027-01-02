package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	ispringparser "github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/soal"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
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
	// Only the server writes its own answer record; a client cannot hand one in.
	if ispringparser.IsNative(detailXML) {
		return c.Status(fiber.StatusBadRequest).SendString("Invalid iSpring detailed results XML")
	}
	if _, err := ispringparser.ParseDetailedResults(detailXML); err != nil {
		return c.Status(fiber.StatusBadRequest).SendString("Invalid iSpring detailed results XML")
	}

	sanitizedNoID := SanitizeFormulaField(noID)
	submittedAt := time.Now().UTC()

	// P0-B / R0-01 Single-Source-of-Truth durable SQLite intake path: attempt state resolution,
	// grace check, quarantine/accept decision, and canonical receipt persistence execute inside
	// ONE SQLite BEGIN IMMEDIATE transaction so concurrent ForceClose and webhook submissions
	// strictly serialize without TOCTOU drift.
	if SubmissionIntake != nil {
		// An attempt with a paper is answered on the application's own screen. A report made
		// up for the player would bring its own points for some question types.
		if _, err := submission.PaperByToken(c.Context(), db.DB, attemptToken); err == nil {
			return c.Status(fiber.StatusForbidden).SendString("attempt token superseded or reset")
		}
		return recordSubmission(c, submission.WebhookIntakeRequest{
			AttemptToken: attemptToken, NoID: noID, SanitizedNoID: sanitizedNoID,
			ScoreRaw: score, MaxScoreRaw: maxScore, DetailXML: detailXML, SubmittedAt: submittedAt,
		})
	}

	// Legacy filesystem queue fallback path (preserved for unit tests injecting bare SubmissionQueue).
	var resolvedTenantID int
	var pesertaID int
	var mapelID sql.NullInt64
	var sessionID sql.NullInt64
	var locked bool
	err = db.DB.QueryRowContext(c.Context(), `
		SELECT cl.tenant_id, cl.peserta_id, cl.mapel_id, cl.session_id, COALESCE(cl.locked, 0)
		  FROM cek_login cl
		  JOIN peserta p ON cl.peserta_id = p.id AND cl.tenant_id = p.tenant_id
		 WHERE cl.attempt_token = ? AND (p.no_id = ? OR p.no_id = ?)
		 LIMIT 1
	`, attemptToken, noID, sanitizedNoID).Scan(&resolvedTenantID, &pesertaID, &mapelID, &sessionID, &locked)
	if errors.Is(err, sql.ErrNoRows) {
		return c.Status(fiber.StatusForbidden).SendString("active session not found")
	}
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString("session lookup failed")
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

	validasi := fmt.Sprintf("%d_%s_%d", tenantID, noID, mapelID.Int64)
	if sessionID.Valid {
		validasi = fmt.Sprintf("%d_%s_%d", tenantID, noID, int(sessionID.Int64))
	}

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

// recordSubmission stores a final submission and answers with its receipt.
func recordSubmission(c *fiber.Ctx, req submission.WebhookIntakeRequest) error {
	res, intakeErr := SubmissionIntake.RecordWebhookSubmission(c.Context(), req)
	if intakeErr != nil {
		switch {
		case errors.Is(intakeErr, submission.ErrAttemptNotFound):
			return c.Status(fiber.StatusForbidden).SendString("active session not found")
		case errors.Is(intakeErr, submission.ErrPart):
			return c.Status(statusOtherPart).SendString("another part of the test is open")
		case errors.Is(intakeErr, submission.ErrAttemptLocked):
			return c.Status(fiber.StatusForbidden).SendString("session is locked")
		case errors.Is(intakeErr, submission.ErrAttemptSuperseded):
			return c.Status(fiber.StatusForbidden).SendString("attempt token superseded or reset")
		case errors.Is(intakeErr, submission.ErrOverwriteRejected):
			return c.Status(fiber.StatusConflict).SendString("final submission already recorded; overwrite rejected")
		case errors.Is(intakeErr, submission.ErrQuarantineCapReached):
			return c.Status(fiber.StatusTooManyRequests).SendString("quarantine submission limit reached for this attempt")
		default:
			log.Printf("[WEBHOOK] durable intake error (no_id=%s): %v", req.NoID, intakeErr)
			return c.Status(fiber.StatusInternalServerError).SendString("Failed to store submission")
		}
	}

	c.Locals("tenant_id", res.TenantID)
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

// SubmitExamAnswers receives the answers of an attempt. The positions refer to the paper the
// server drew; it writes them out in words and grades them itself.
func SubmitExamAnswers(c *fiber.Ctx) error {
	var in struct {
		AttemptToken string        `json:"attempt_token"`
		NoID         string        `json:"no_id"`
		Answers      []soal.Answer `json:"answers"`
		// Held is the last answer of practice that only the device has; see exam_steps.go.
		Held json.RawMessage `json:"held"`
		// Part is the part of a test in two parts that the page shows.
		Part int `json:"part"`
		// TimeOver tells that the clock handed in, not the student.
		TimeOver bool `json:"time_over"`
	}
	if err := json.Unmarshal(c.Body(), &in); err != nil {
		return c.Status(fiber.StatusBadRequest).SendString("Invalid answers")
	}
	in.AttemptToken, in.NoID = strings.TrimSpace(in.AttemptToken), strings.TrimSpace(in.NoID)
	if in.NoID == "" {
		return c.Status(fiber.StatusBadRequest).SendString("Missing student identifier (sid / USER_NAME)")
	}
	if in.AttemptToken == "" {
		return c.Status(fiber.StatusForbidden).SendString("invalid attempt token")
	}
	collectBeforeLate(c.Context(), in.AttemptToken)
	late, practice, err := takeHeldAnswer(c.Context(), in.AttemptToken, in.Held)
	var detail string
	var paper *soal.Paper
	var byClock bool
	if err == nil {
		detail, paper, byClock, err = composeHandIn(c.Context(), in.AttemptToken, in.Answers, late, in.Part, in.TimeOver)
	}
	if errors.Is(err, submission.ErrPart) {
		return c.Status(statusOtherPart).SendString("another part of the test is open")
	}
	if errors.Is(err, submission.ErrAttemptNotFound) || errors.Is(err, submission.ErrNoPaper) {
		return c.Status(fiber.StatusForbidden).SendString("active session not found")
	}
	if err != nil {
		log.Printf("[EXAM] answers (no_id=%s): %v", in.NoID, err)
		return c.Status(fiber.StatusInternalServerError).SendString("Failed to store submission")
	}
	later := paper.Settled(in.Answers)
	// Practice goes on from its steps. And a page that is behind knows nothing of Part 2: it
	// must not empty what another page saved there.
	if practice || paper.Part() != 0 && in.Part != paper.Part() {
		later = nil
	}
	return recordSubmission(c, submission.WebhookIntakeRequest{
		AttemptToken: in.AttemptToken, NoID: in.NoID, SanitizedNoID: SanitizeFormulaField(in.NoID),
		ScoreRaw: "0", MaxScoreRaw: "0", DetailXML: detail, Answers: later, SubmittedAt: time.Now().UTC(),
		Part: paper.Part(), TimeOver: byClock,
	})
}

// composeHandIn writes out what a device hands in. part is the one its page shows, and timeOver
// what it says about who handed in; byClock is whether the time was really over. When a
// supervisor ended the exam it was not the student either, but more time changes nothing then.
func composeHandIn(ctx context.Context, token string, answers []soal.Answer, late json.RawMessage, part int, timeOver bool) (detail string, paper *soal.Paper, byClock bool, err error) {
	now := time.Now()
	var tenant int
	var forced, running bool
	err = db.DB.QueryRowContext(ctx, `SELECT tenant_id,COALESCE(force_submit,0),COALESCE(attempt_status,'active') IN ('','active') FROM cek_login WHERE attempt_token=?`, token).Scan(&tenant, &forced, &running)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", nil, false, err
	}
	over := !running || submission.CheckOver(ctx, db.DB, tenant, token, now) != nil
	byClock = over || timeOver && submission.AlmostOver(ctx, db.DB, tenant, token, now)
	ended := byClock || timeOver && forced
	detail, paper, err = composeAnswers(ctx, token, answers, late, ended)
	if err != nil || soal.ReadAbility(detail) == nil {
		return detail, paper, byClock, err
	}
	// While the exam goes on, a page that is behind asks for its questions again, and Part 1
	// is not the end. Afterwards nothing may get lost, so what it has is taken as it is.
	if paper.Part() > 0 && running && submission.CheckGrace(ctx, db.DB, tenant, token, now) == nil && (part != paper.Part() || part == 1 && !ended) {
		return "", nil, false, submission.ErrPart
	}
	// The same answers can arrive again a moment later, when the clock says something else.
	other, _, err := composeAnswers(ctx, token, answers, late, !ended)
	if err != nil {
		return "", nil, false, err
	}
	known := func(detail string) (known bool) {
		err = errors.Join(err, db.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM submission_intake WHERE attempt_token=? AND payload_sha256=?)`, token, submission.PayloadHash(detail)).Scan(&known))
		return
	}
	if !known(detail) && known(other) {
		detail = other
	}
	return detail, paper, byClock, err
}

// composeAnswers writes the answers of an attempt out in words, against the paper it received.
// late is an answer of practice that came after the end, for a person to decide about. expired
// tells that it was not the student who ended the exam.
func composeAnswers(ctx context.Context, attemptToken string, answers []soal.Answer, late json.RawMessage, expired bool) (string, *soal.Paper, error) {
	found, err := submission.PaperByToken(ctx, db.DB, attemptToken)
	if err != nil {
		return "", nil, err
	}
	doc, err := soalpkg.LoadDocument(filepath.Join(soalStorageDir, found.TenantSlug, found.PackageUUID))
	if err != nil {
		return "", nil, fmt.Errorf("package %s cannot be read: %w", found.PackageUUID, err)
	}
	if doc.Steps != nil {
		if late != nil {
			paper, all, err := submission.LateAnswer(ctx, db.DB, found.AttemptID, doc, late)
			if err != nil {
				return "", nil, err
			}
			if paper != nil {
				detail, _, err := soal.Compose(doc, paper, all)
				return detail, paper, err
			}
		}
		var handed string
		if answers, handed, err = submission.StepAnswers(ctx, db.DB, found.AttemptID); err != nil || handed != "" {
			return handed, found.Paper, err
		}
	}
	detail, refused, err := soal.ComposeEnded(doc, found.Paper, answers, expired)
	if len(refused) > 0 {
		log.Printf("[EXAM] answers that do not fit questions %v of package %s count as empty", refused, found.PackageUUID)
	}
	return detail, found.Paper, err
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
