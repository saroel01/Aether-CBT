package handlers

import (
	"database/sql"
	"errors"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// StudentLogin authenticates a participant strictly against an enterable exam_session token
// (no settings.token fallback), enforces settings.is_exam_active for new logins, and
// returns full participant identity including nama_peserta.
func StudentLogin(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)

	var req struct {
		NoID     string `json:"no_id"`
		Password string `json:"password"`
		Token    string `json:"token"`
	}
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request")
	}

	// Enforce portal open/close toggle for new student logins.
	var portalActive bool
	err := db.DB.QueryRow(
		`SELECT COALESCE(is_exam_active, 1) FROM settings WHERE tenant_id = ?`,
		tenantID,
	).Scan(&portalActive)
	if err == nil && !portalActive {
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Exam portal is currently closed")
	}

	// Clause 2.12: reject empty or whitespace-only token before session resolution.
	cleanToken := strings.TrimSpace(req.Token)
	if cleanToken == "" {
		return utils.ErrorResponse(c, fiber.StatusUnauthorized, "Invalid exam token")
	}

	resolved := resolveSessionForToken(tenantID, cleanToken)
	if resolved.session == nil {
		if resolved.notEnterable != "" {
			return utils.ErrorResponse(c, fiber.StatusUnauthorized, resolved.notEnterable)
		}
		return utils.ErrorResponse(c, fiber.StatusUnauthorized, "Invalid exam token")
	}

	student, status, message := checkStudent(tenantID, req.NoID, req.Password)
	if message != "" {
		return utils.ErrorResponse(c, status, message)
	}

	// A makeup sitting shares one token between exams; enter this student's own.
	session := resolved.sessionFor(tenantID, student.id)

	return student.enter(c, fiber.Map{"session_id": session.ID, "exam_id": session.ExamID})
}

type studentIdentity struct {
	id, tenant, class, room, tokenVersion int
	number, name                          string
}

// checkStudent verifies number and password. A message means that the student is refused.
func checkStudent(tenant int, number, password string) (s studentIdentity, status int, message string) {
	s.tenant = tenant
	number = strings.TrimSpace(number)
	var hash string
	err := db.DB.QueryRow(`
		SELECT id, no_id, password, COALESCE(nama_peserta, no_id), COALESCE(kelas_id, 0), COALESCE(ruang_id, 0), token_version
		FROM peserta
		WHERE (no_id = ? OR no_id = ?) AND tenant_id = ? AND deleted_at IS NULL
		LIMIT 1
	`, number, SanitizeFormulaField(number), tenant).Scan(&s.id, &s.number, &hash, &s.name, &s.class, &s.room, &s.tokenVersion)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return s, fiber.StatusUnauthorized, "Student ID not found"
	case err != nil:
		return s, fiber.StatusInternalServerError, "Failed to verify student credentials"
	case !utils.CheckPasswordHash(password, hash):
		return s, fiber.StatusUnauthorized, "Incorrect student password"
	}
	return s, 0, ""
}

// enter answers a login with a fresh token and who the student is.
func (s studentIdentity) enter(c *fiber.Ctx, extra fiber.Map) error {
	token, err := utils.GenerateTokenWithVersion(s.id, s.tenant, "student", s.tokenVersion)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to generate student session token")
	}
	resp := fiber.Map{
		"peserta_id":   s.id,
		"no_id":        s.number,
		"nama_peserta": s.name,
		"kelas_id":     s.class,
		"ruang_id":     s.room,
		"tenant_id":    s.tenant,
		"token":        token,
		"user": fiber.Map{
			"id":           s.id,
			"username":     s.number,
			"no_id":        s.number,
			"nama_peserta": s.name,
			"kelas_id":     s.class,
			"ruang_id":     s.room,
			"role":         "student",
			"tenant_id":    s.tenant,
		},
	}
	for key, value := range extra {
		resp[key] = value
	}
	return utils.SuccessResponse(c, resp, "Login successful")
}
