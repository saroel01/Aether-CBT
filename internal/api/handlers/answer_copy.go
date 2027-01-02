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
	in, ok := readCopy(c)
	if !ok {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Jawaban tidak terbaca.")
	}
	if in.Total == 0 { // a quiz given question by question; its answers come as steps
		if err := SubmissionIntake.SavePlays(c.UserContext(), token, in.Plays, time.Now()); err != nil {
			return stepError(c, err)
		}
		return utils.SuccessResponse(c, fiber.Map{"rev": in.Rev}, "Tersimpan")
	}
	rev, err := SubmissionIntake.SaveCopy(c.UserContext(), token, in, time.Now())
	switch {
	case errors.Is(err, submission.ErrAttemptNotFound):
		return utils.ErrorResponse(c, fiber.StatusConflict, "Ujian ini tidak berjalan di perangkat ini.")
	case errors.Is(err, submission.ErrPart):
		return utils.ErrorResponse(c, statusOtherPart, otherPart)
	case errors.Is(err, submission.ErrGraceExceeded):
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Waktu ujian sudah habis.")
	case err != nil:
		log.Printf("[EXAM] save answers: %v", err)
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Jawaban belum tersimpan di server.")
	}
	return utils.SuccessResponse(c, fiber.Map{"rev": rev}, "Jawaban tersimpan")
}

func readCopy(c *fiber.Ctx) (in submission.AnswerCopy, ok bool) {
	err := json.Unmarshal(c.Body(), &in)
	return in, err == nil && in.Rev >= 1 && in.Index >= 0 && in.Total >= 0 && in.Total <= maxCopied &&
		in.Answered >= 0 && in.Answered <= in.Total && len(in.Answers) <= maxCopied && len(in.Unsure) <= maxCopied && playsFit(in.Plays)
}

// statusOtherPart tells a page that the test went on without it: it has to ask for its
// questions again.
const (
	statusOtherPart = fiber.StatusPreconditionFailed
	otherPart       = "Bagian ini sudah dikumpulkan."
)

// CloseExamPart hands in Part 1 of a test of ability. Afterwards the questions of Part 2 are
// among those of the attempt.
func CloseExamPart(c *fiber.Ctx) error {
	token := strings.TrimSpace(c.Get(AttemptHeader))
	if token == "" || SubmissionIntake == nil {
		return stepError(c, submission.ErrAttemptNotFound)
	}
	in, ok := readCopy(c)
	if !ok {
		return stepError(c, submission.ErrBadStep)
	}
	doc, err := attemptDocument(c.UserContext(), token)
	if err == nil {
		err = SubmissionIntake.ClosePart(c.UserContext(), token, doc, in, time.Now())
	}
	if errors.Is(err, submission.ErrPart) {
		return utils.ErrorResponse(c, statusOtherPart, otherPart)
	}
	if err != nil {
		return stepError(c, err)
	}
	return utils.SuccessResponse(c, fiber.Map{}, "Bagian 1 dikumpulkan")
}

func playsFit(plays map[string]submission.Played) bool {
	for key, p := range plays {
		if len(key) > 40 || p.Times < 0 || p.Times > 1000 || p.At < 0 {
			return false
		}
	}
	return len(plays) <= maxCopied
}

// fileCopy hands in saved answers. With auto they count at once, otherwise a supervisor decides.
func fileCopy(ctx context.Context, saved *submission.UnsentCopy, auto bool) (*submission.IntakeResult, error) {
	var res *submission.IntakeResult
	err := submission.ErrCopyMoved
	for tries := 0; tries < 3 && errors.Is(err, submission.ErrCopyMoved); tries++ {
		if tries > 0 {
			if saved.Copy, err = submission.CopyByToken(ctx, db.DB, saved.AttemptToken); err != nil {
				return nil, err
			}
		}
		var detail string
		if detail, _, err = composeAnswers(ctx, saved.AttemptToken, saved.Copy.Answers, nil, true); err != nil {
			return nil, err
		}
		res, err = SubmissionIntake.FileCopy(ctx, saved.AttemptToken, detail, saved.Copy, auto)
	}
	if err == nil && auto && SubmissionIntakeNotify != nil {
		SubmissionIntakeNotify()
	}
	return res, err
}

// collectBeforeLate hands in the saved answers of an attempt before a submission from after
// its time is looked at. The same answers are then simply received, and other ones wait for a
// decision without leaving the student empty-handed.
func collectBeforeLate(ctx context.Context, attemptToken string) {
	saved, err := submission.ExpiredCopy(ctx, db.DB, attemptToken, time.Now())
	if err == nil {
		_, err = fileCopy(ctx, saved, true)
	}
	if err != nil && !errors.Is(err, submission.ErrNoCopy) && !errors.Is(err, submission.ErrOverwriteRejected) {
		log.Printf("[EXAM] collect saved answers of a late device: %v", err)
	}
}

// keepUnsentAnswers files the saved answers of an attempt that is about to be closed without
// a submission, so that they do not disappear: with auto they count, otherwise they wait for a
// decision. It reports whether
// there were any. Answers that cannot be filed stay in their table; they must not keep the
// attempt open, because a student with an open attempt cannot start the next exam.
func keepUnsentAnswers(ctx context.Context, tenant, student, session int, auto bool) bool {
	if SubmissionIntake == nil {
		return false
	}
	saved, err := submission.OpenCopy(ctx, db.DB, tenant, student, session)
	if err == nil {
		_, err = fileCopy(ctx, saved, auto)
	}
	if err != nil && !errors.Is(err, submission.ErrNoCopy) && !errors.Is(err, submission.ErrReviewWaiting) && !errors.Is(err, submission.ErrOverwriteRejected) {
		log.Printf("[EXAM] keep answers of student %d in session %d: %v", student, session, err)
	}
	return err == nil
}

// CollectUnsentCopies hands in the saved answers of every attempt whose time and grace are
// over and whose device never did. Nobody has to think of it, and it makes no difference
// whether the server was running at that moment.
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
		if _, err := fileCopy(ctx, &list[i], true); err != nil {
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

// RunCopyCollector keeps doing so until ctx is done, and undoes it where students got more
// time after all.
func RunCopyCollector(ctx context.Context) {
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for round := 0; ; round++ {
		if intake := SubmissionIntake; intake != nil {
			if round%180 == 0 { // once an hour
				if err := intake.DropOldCopies(ctx, time.Now()); err != nil && ctx.Err() == nil {
					log.Printf("[EXAM] %v", err)
				}
			}
			if _, err := intake.ReopenExtended(ctx, time.Now()); err != nil && ctx.Err() == nil {
				log.Printf("[EXAM] reopen exams with more time: %v", err)
			}
		}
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
		filed, err = fileCopy(ctx, saved, false)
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
