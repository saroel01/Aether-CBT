package handlers

import (
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/models"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// contentCookieSecureMode controls the Secure attribute of the content cookie:
// "auto" (default): inspects TLS scheme and X-Forwarded-Proto header
// "true": always Secure
// "false": never Secure (Requirement 2.14, 3.12)
var contentCookieSecureMode = "auto"

// SetContentCookieSecureMode configures the tri-state cookie secure mode.
func SetContentCookieSecureMode(mode string) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "true" || mode == "false" {
		contentCookieSecureMode = mode
	} else {
		contentCookieSecureMode = "auto"
	}
}

// SetContentCookieSecure forces the content-session cookie to be Secure (backward compat).
func SetContentCookieSecure(force bool) {
	if force {
		contentCookieSecureMode = "true"
	} else {
		contentCookieSecureMode = "false"
	}
}

func isContentCookieSecure(c *fiber.Ctx) bool {
	switch contentCookieSecureMode {
	case "true":
		return true
	case "false":
		return false
	default: // "auto"
		if c.Secure() {
			return true
		}
		if strings.EqualFold(c.Protocol(), "https") {
			return true
		}
		proto := c.Get("X-Forwarded-Proto")
		return strings.EqualFold(proto, "https")
	}
}

// setContentCookie writes the same-origin content-session cookie (AD-2).
func setContentCookie(c *fiber.Ctx, contentToken string) {
	c.Cookie(&fiber.Cookie{
		Name:     "aether_exam",
		Value:    contentToken,
		Path:     "/api/exam/content",
		HTTPOnly: true,
		SameSite: fiber.CookieSameSiteStrictMode,
		Secure:   isContentCookieSecure(c),
	})
}

// resolvedSession is the outcome of matching a login token to an exam session.
type resolvedSession struct {
	session      *models.ExamSession
	notEnterable string // human reason when a session matched but cannot be entered now
}

// resolveSessionForToken matches the token strictly to an enterable exam_session. If a
// session matches but none is currently enterable, notEnterable explains why. There is no
// legacy settings.token fallback.
func resolveSessionForToken(tenantID int, token string) resolvedSession {
	// Clause 2.12: whitespace/empty token must never match any exam_session
	if strings.TrimSpace(token) == "" {
		return resolvedSession{}
	}
	svc := newSchedulingService()
	sessions, err := repository.NewExamSessionRepository(db.DB).FindByToken(tenantID, token)
	if err != nil || len(sessions) == 0 {
		return resolvedSession{}
	}
	for i := range sessions {
		if svc.EffectiveEnterable(&sessions[i]) {
			return resolvedSession{session: &sessions[i]}
		}
	}
	// Matched but none enterable: report why (prefer the clearest reason).
	reason := "session is not active"
	for i := range sessions {
		if r := svc.NotEnterableReason(&sessions[i]); r != "" {
			reason = r
			if r == "session has ended" {
				break
			}
		}
	}
	return resolvedSession{notEnterable: reason}
}

// MySessions returns the sessions the student is linked to, enriched with exam name,
// package readiness, and submission status (so submitted or unpackaged sessions cannot be started).
func MySessions(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	pesertaID := c.Locals("user_id").(int)

	sessions, err := repository.NewExamSessionRepository(db.DB).SessionsForPeserta(tenantID, pesertaID)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to list sessions")
	}
	svc := newSchedulingService()
	examRepo := repository.NewExamRepository(db.DB)

	type sessionItem struct {
		models.ExamSession
		ExamNama   string `json:"exam_nama"`
		HasPackage bool   `json:"has_package"`
		Submitted  bool   `json:"submitted"`
		Enterable  bool   `json:"enterable"`
	}
	out := make([]sessionItem, 0, len(sessions))
	for i := range sessions {
		eligible, eligErr := svc.IsParticipantEligible(tenantID, pesertaID, sessions[i].ID)
		if eligErr != nil || !eligible {
			continue
		}

		examNama := ""
		hasPackage := false
		if ex, exErr := examRepo.GetByID(tenantID, sessions[i].ExamID); exErr == nil && ex != nil {
			hasPackage = ex.SoalPackageID != nil
			if ex.Nama != nil && strings.TrimSpace(*ex.Nama) != "" {
				examNama = strings.TrimSpace(*ex.Nama)
			} else {
				var mapelNama string
				if err := db.DB.QueryRow(
					`SELECT nama_mapel FROM mapel WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL`,
					ex.MapelID, tenantID,
				).Scan(&mapelNama); err == nil {
					examNama = mapelNama
				}
			}
		}

		var submittedFlag int
		submitted := db.DB.QueryRow(`
			SELECT 1 FROM hasil_tes
			WHERE tenant_id = ? AND peserta_id = ? AND exam_session_id = ? AND status = 'submitted'
			LIMIT 1
		`, tenantID, pesertaID, sessions[i].ID).Scan(&submittedFlag) == nil && submittedFlag == 1

		enterable := svc.EffectiveEnterable(&sessions[i]) && hasPackage && !submitted
		// M1: never disclose session tokens to students; the token is the entry secret.
		sessions[i].Token = ""
		out = append(out, sessionItem{
			ExamSession: sessions[i],
			ExamNama:    examNama,
			HasPackage:  hasPackage,
			Submitted:   submitted,
			Enterable:   enterable,
		})
	}
	return utils.SuccessResponse(c, out, "Sessions retrieved")
}
