package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/soal"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// maxStep is far above the longest essay an event can carry.
const maxStep = 200_000

// startSteps opens a quiz that is given question by question: what every student sees, and the
// questions this one has reached.
func startSteps(c *fiber.Ctx, ctx *service.ContentContext, doc *soal.Document) error {
	if SubmissionIntake == nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Soal belum bisa dibuka.")
	}
	out, err := SubmissionIntake.Step(c.UserContext(), ctx.AttemptToken, doc, nil, time.Now())
	if err != nil {
		return stepError(c, err)
	}
	// How often recordings were played is all that is kept the way other exams keep answers.
	saved, err := submission.ReadCopy(c.UserContext(), db.DB, ctx.AttemptID)
	if err != nil && !errors.Is(err, submission.ErrNoCopy) {
		return stepError(c, err)
	}
	if saved != nil {
		saved.Answers, saved.Unsure, saved.Index = []soal.Answer{}, []bool{}, 0
	}
	return utils.SuccessResponse(c, fiber.Map{"attempt_key": ctx.AttemptKey, "epoch": ctx.Epoch, "saved": saved,
		"sheet": soal.Sheet{Title: ctx.Title, Questions: []soal.Question{}, Files: []int{}},
		"steps": fiber.Map{"start": out, "animate": ctx.Screen.Animasi}}, "Soal ujian")
}

// TakeExamStep takes one thing the student did in such a quiz and returns what follows from it.
func TakeExamStep(c *fiber.Ctx) error {
	c.Set("Cache-Control", "no-store")
	token := strings.TrimSpace(c.Get(AttemptHeader))
	if token == "" || SubmissionIntake == nil {
		return stepError(c, submission.ErrAttemptNotFound)
	}
	var in struct {
		N     int64           `json:"n"`
		Event json.RawMessage `json:"event"`
	}
	if len(c.Body()) > maxStep || json.Unmarshal(c.Body(), &in) != nil || in.N < 1 || in.N > 1<<40 || len(in.Event) == 0 {
		return stepError(c, submission.ErrBadStep)
	}
	doc, err := attemptDocument(c.UserContext(), token)
	if err != nil {
		return stepError(c, err)
	}
	if doc.Steps == nil {
		return stepError(c, submission.ErrBadStep)
	}
	// The body belongs to the request and is used again after it.
	event := append(json.RawMessage(nil), in.Event...)
	out, err := SubmissionIntake.Step(c.UserContext(), token, doc, &submission.StepEvent{N: in.N, Event: event}, time.Now())
	if err != nil {
		return stepError(c, err)
	}
	return utils.SuccessResponse(c, out, "Tersimpan")
}

// takeHeldAnswer takes the last answer of practice when the device hands in. It returns the
// answer when it came too late, for example from a phone that was offline for long.
func takeHeldAnswer(ctx context.Context, token string, held json.RawMessage) (late json.RawMessage, practice bool, err error) {
	doc, err := attemptDocument(ctx, token)
	if err != nil || doc.Steps == nil {
		return nil, false, nil // the hand-in itself says what is the matter
	}
	if len(held) == 0 || string(held) == "null" || len(held) > maxStep {
		return nil, true, nil
	}
	_, err = SubmissionIntake.Step(ctx, token, doc, &submission.StepEvent{Event: held}, time.Now())
	switch {
	case errors.Is(err, submission.ErrGraceExceeded), errors.Is(err, submission.ErrAttemptNotFound):
		return held, true, nil
	case errors.Is(err, submission.ErrBadStep), errors.Is(err, submission.ErrAttemptHeld), errors.Is(err, submission.ErrNoPaper):
		return nil, true, nil
	}
	return nil, true, err
}

func attemptDocument(ctx context.Context, token string) (*soal.Document, error) {
	found, err := submission.PaperByToken(ctx, db.DB, token)
	if err != nil {
		return nil, err
	}
	return soalpkg.LoadDocument(filepath.Join(soalStorageDir, found.TenantSlug, found.PackageUUID))
}

// stepError answers in the codes the saving of answers uses: 409 and 403 tell the device to ask
// what became of its attempt.
func stepError(c *fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, submission.ErrAttemptNotFound), errors.Is(err, submission.ErrNoPaper):
		return utils.ErrorResponse(c, fiber.StatusConflict, "Ujian ini tidak berjalan di perangkat ini.")
	case errors.Is(err, submission.ErrGraceExceeded):
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Waktu ujian sudah habis.")
	case errors.Is(err, submission.ErrAttemptHeld):
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Ujian ini dikunci. Panggil pengawas.")
	case errors.Is(err, submission.ErrBadStep):
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Langkah tidak terbaca.")
	}
	log.Printf("[EXAM] step: %v", err)
	return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Jawaban belum tersimpan di server.")
}
