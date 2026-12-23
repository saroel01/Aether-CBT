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

	var pesertaID int
	var storedNoID string
	var storedPassword string
	var namaPeserta string
	var kelasID int
	var ruangID int
	var tokenVersion int
	rawNoID := strings.TrimSpace(req.NoID)
	sanitizedNoID := SanitizeFormulaField(rawNoID)
	err = db.DB.QueryRow(`
		SELECT id, no_id, password, COALESCE(nama_peserta, no_id), COALESCE(kelas_id, 0), COALESCE(ruang_id, 0), token_version
		FROM peserta
		WHERE (no_id = ? OR no_id = ?) AND tenant_id = ? AND deleted_at IS NULL
		LIMIT 1
	`, rawNoID, sanitizedNoID, tenantID).Scan(
		&pesertaID,
		&storedNoID,
		&storedPassword,
		&namaPeserta,
		&kelasID,
		&ruangID,
		&tokenVersion,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return utils.ErrorResponse(c, fiber.StatusUnauthorized, "Student ID not found")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to verify student credentials")
	}

	if !utils.CheckPasswordHash(req.Password, storedPassword) {
		return utils.ErrorResponse(c, fiber.StatusUnauthorized, "Incorrect student password")
	}

	// A makeup sitting shares one token between exams; enter this student's own.
	session := resolved.sessionFor(tenantID, pesertaID)

	jwtToken, err := utils.GenerateTokenWithVersion(pesertaID, tenantID, "student", tokenVersion)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to generate student session token")
	}

	resp := fiber.Map{
		"peserta_id":   pesertaID,
		"no_id":        storedNoID,
		"nama_peserta": namaPeserta,
		"kelas_id":     kelasID,
		"ruang_id":     ruangID,
		"tenant_id":    tenantID,
		"token":        jwtToken,
		"session_id":   session.ID,
		"exam_id":      session.ExamID,
		"user": fiber.Map{
			"id":           pesertaID,
			"username":     storedNoID,
			"no_id":        storedNoID,
			"nama_peserta": namaPeserta,
			"kelas_id":     kelasID,
			"ruang_id":     ruangID,
			"role":         "student",
			"tenant_id":    tenantID,
		},
	}
	return utils.SuccessResponse(c, resp, "Login successful")
}
