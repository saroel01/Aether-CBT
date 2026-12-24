package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// AttemptHeader carries the attempt token of a device that saves its answers. The token is
// the authority here, as it is for handing in.
const AttemptHeader = "X-Aether-Attempt"

// maxCopied is far above the number of questions in any exam.
const maxCopied = 1000

// SaveExamAnswers keeps a copy of the answers of a running attempt. 409 and 403 tell the
// device to stop: another one took over, or the time is over.
func SaveExamAnswers(c *fiber.Ctx) error {
	token := strings.TrimSpace(c.Get(AttemptHeader))
	if token == "" || SubmissionIntake == nil {
		return utils.ErrorResponse(c, fiber.StatusConflict, "Ujian ini tidak berjalan di perangkat ini.")
	}
	var in submission.AnswerCopy
	if err := json.Unmarshal(c.Body(), &in); err != nil || in.Rev < 1 || in.Index < 0 || in.Total < 0 || in.Total > maxCopied ||
		in.Answered < 0 || in.Answered > in.Total || len(in.Answers) > maxCopied || len(in.Unsure) > maxCopied {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Jawaban tidak terbaca.")
	}
	rev, err := SubmissionIntake.SaveCopy(c.UserContext(), token, in, time.Now())
	switch {
	case errors.Is(err, submission.ErrAttemptNotFound):
		return utils.ErrorResponse(c, fiber.StatusConflict, "Ujian ini tidak berjalan di perangkat ini.")
	case errors.Is(err, submission.ErrGraceExceeded):
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Waktu ujian sudah habis.")
	case err != nil:
		log.Printf("[EXAM] save answers: %v", err)
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Jawaban belum tersimpan di server.")
	}
	return utils.SuccessResponse(c, fiber.Map{"rev": rev}, "Jawaban tersimpan")
}

// fileCopy puts saved answers up for a decision by the supervisor.
func fileCopy(ctx context.Context, saved *submission.UnsentCopy) (*submission.IntakeResult, error) {
	detail, err := composeAnswers(ctx, saved.AttemptToken, saved.Copy.Answers)
	if err != nil {
		return nil, err
	}
	return SubmissionIntake.FileCopy(ctx, saved.AttemptToken, detail, saved.Copy.SavedAt)
}

// keepUnsentAnswers files the saved answers of an attempt that is about to be closed without
// a submission, so that they wait for a decision instead of disappearing. It reports whether
// there were any. Answers that cannot be filed stay in their table; they must not keep the
// attempt open, because a student with an open attempt cannot start the next exam.
func keepUnsentAnswers(ctx context.Context, tenant, student, session int) bool {
	if SubmissionIntake == nil {
		return false
	}
	saved, err := submission.OpenCopy(ctx, db.DB, tenant, student, session)
	if err == nil {
		_, err = fileCopy(ctx, saved)
	}
	if err != nil && !errors.Is(err, submission.ErrNoCopy) && !errors.Is(err, submission.ErrReviewWaiting) && !errors.Is(err, submission.ErrOverwriteRejected) {
		log.Printf("[EXAM] keep answers of student %d in session %d: %v", student, session, err)
	}
	return err == nil
}

// CollectUnsentCopies files the saved answers of every attempt whose time and grace are over
// and whose device never handed in. The supervisor decides about each one.
func CollectUnsentCopies(ctx context.Context, now time.Time) (int, error) {
	if SubmissionIntake == nil {
		return 0, nil
	}
	list, err := submission.ExpiredCopies(ctx, db.DB, now)
	if err != nil {
		return 0, err
	}
	filed := 0
	for i := range list {
		// One attempt that cannot be read must not hold up the others.
		if _, err := fileCopy(ctx, &list[i]); err != nil {
			if ctx.Err() != nil {
				return filed, ctx.Err()
			}
			log.Printf("[EXAM] file saved answers: %v", err)
			continue
		}
		filed++
	}
	return filed, nil
}

// RunCopyCollector collects unsent answers every minute until ctx is done.
func RunCopyCollector(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		if _, err := CollectUnsentCopies(ctx, time.Now()); err != nil && ctx.Err() == nil {
			log.Printf("[EXAM] collect saved answers: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// submitSavedAnswers hands in what the server holds for a student whose device is gone. The
// supervisor's press is the decision, so the result counts at once.
func submitSavedAnswers(c *fiber.Ctx, tenant, student, session, actor int, role string) error {
	if SubmissionIntake == nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Jawaban belum bisa dikumpulkan.")
	}
	ctx := c.UserContext()
	saved, err := submission.OpenCopy(ctx, db.DB, tenant, student, session)
	var filed *submission.IntakeResult
	if err == nil {
		filed, err = fileCopy(ctx, saved)
	}
	if err == nil {
		_, err = SubmissionIntake.DecideQuarantined(ctx, tenant, filed.ReceiptID, "approve", actor, role, "Dikumpulkan dari jawaban yang tersimpan di server")
	}
	switch {
	case errors.Is(err, submission.ErrNoCopy), errors.Is(err, submission.ErrAttemptNotFound):
		return utils.ErrorResponse(c, fiber.StatusConflict, "Belum ada jawaban siswa ini yang tersimpan di server.")
	case errors.Is(err, submission.ErrReviewWaiting):
		return utils.ErrorResponse(c, fiber.StatusConflict, "Perangkat siswa sudah mengirim jawabannya. Periksa kiriman itu dulu.")
	case errors.Is(err, submission.ErrOverwriteRejected), errors.Is(err, submission.ErrIntakeNotReviewable):
		return utils.ErrorResponse(c, fiber.StatusConflict, "Jawaban siswa ini sudah diterima.")
	case err != nil:
		log.Printf("[EXAM] hand in saved answers of student %d: %v", student, err)
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Jawaban belum bisa dikumpulkan.")
	}
	return utils.SuccessResponse(c, fiber.Map{"mode": "saved", "receipt_id": filed.ReceiptID, "answered": saved.Copy.Answered}, "Jawaban yang tersimpan sudah dikumpulkan.")
}
