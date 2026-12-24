package handlers

import (
	"errors"
	"log"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/utils"
)

func makeupError(c *fiber.Ctx, err error) error {
	if refusal, ok := service.IsMakeupError(err); ok {
		status := fiber.StatusBadRequest
		if refusal.Changed {
			status = fiber.StatusConflict
		}
		return utils.ErrorResponse(c, status, refusal.Message)
	}
	if errors.Is(err, repository.ErrNotFound) {
		return utils.ErrorResponse(c, fiber.StatusNotFound, "Jadwal susulan tidak ditemukan.")
	}
	log.Printf("makeup exam: %v", err)
	return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Data susulan belum bisa diproses. Silakan coba lagi.")
}

// GetMakeup returns students who still owe an exam and the sittings already scheduled.
func GetMakeup(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	tenantID := c.Locals("tenant_id").(int)
	svc := service.NewMakeupService(db.DB)
	missing, err := svc.Missing(c.UserContext(), tenantID)
	if err != nil {
		return makeupError(c, err)
	}
	sittings, err := svc.Sittings(c.UserContext(), tenantID)
	if err != nil {
		return makeupError(c, err)
	}
	return utils.SuccessResponse(c, fiber.Map{"missing": missing, "sittings": sittings}, "OK")
}

// PlanMakeup previews the timetable; nothing is saved.
func PlanMakeup(c *fiber.Ctx) error {
	var in service.MakeupRequest
	if err := c.BodyParser(&in); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Periksa kembali isian jadwal susulan.")
	}
	plan, err := service.NewMakeupService(db.DB).Plan(c.UserContext(), c.Locals("tenant_id").(int), in)
	if err != nil {
		return makeupError(c, err)
	}
	return utils.SuccessResponse(c, plan, "OK")
}

// CreateMakeup saves the previewed timetable.
func CreateMakeup(c *fiber.Ctx) error {
	var in service.MakeupRequest
	if err := c.BodyParser(&in); err != nil || in.Digest == "" {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Periksa kembali isian jadwal susulan.")
	}
	actorID, _ := c.Locals("user_id").(int)
	if err := service.NewMakeupService(db.DB).Create(c.UserContext(), c.Locals("tenant_id").(int), actorID, in); err != nil {
		return makeupError(c, err)
	}
	return utils.SuccessResponse(c, nil, "Jadwal susulan dibuat.")
}

// CancelMakeup removes a sitting nobody has entered.
func CancelMakeup(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Jadwal susulan tidak sah.")
	}
	if err := service.NewMakeupService(db.DB).Cancel(c.UserContext(), c.Locals("tenant_id").(int), id); err != nil {
		return makeupError(c, err)
	}
	return utils.SuccessResponse(c, nil, "Jadwal susulan dibatalkan.")
}

// RegularSessionOnly keeps makeup sessions out of the ordinary schedule editor: changing
// one session alone would split a sitting that shares its time, token and rooms.
func RegularSessionOnly(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return c.Next()
	}
	session, err := repository.NewExamSessionRepository(db.DB).GetByID(c.Locals("tenant_id").(int), id)
	if err == nil && session.GuruID != nil {
		return utils.ErrorResponse(c, fiber.StatusConflict, "Ulangan ini diatur oleh guru yang mengadakannya.")
	}
	if err == nil && session.SusulanID != nil {
		return utils.ErrorResponse(c, fiber.StatusConflict, "Atur jadwal ini di halaman Ujian susulan.")
	}
	if err == nil && session.TryoutID != nil {
		return utils.ErrorResponse(c, fiber.StatusConflict, "Atur jadwal ini di halaman Tryout.")
	}
	return c.Next()
}
