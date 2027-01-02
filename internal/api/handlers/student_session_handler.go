package handlers

import (
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/models"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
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
	alternatives []models.ExamSession // every enterable session sharing the token
	all          []models.ExamSession // also those not enterable now
	notEnterable string               // human reason when a session matched but cannot be entered now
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
	enterable := []models.ExamSession{}
	for i := range sessions {
		if svc.EffectiveEnterable(&sessions[i]) {
			enterable = append(enterable, sessions[i])
		}
	}
	if len(enterable) > 0 {
		return resolvedSession{session: &enterable[0], alternatives: enterable, all: sessions}
	}
	if next := waitingRoom(tenantID, sessions, time.Now()); next != nil {
		return resolvedSession{session: next, alternatives: []models.ExamSession{*next}, all: sessions}
	}
	// Matched but none enterable: report why (prefer the clearest reason).
	reason := "session is not active"
	for i := range sessions {
		if r := svc.NotEnterableReason(&sessions[i]); r != "" {
			reason = r
			// One that is still ahead matters more than one that is over.
			if r == "session has not started yet" {
				break
			}
		}
	}
	return resolvedSession{notEnterable: reason}
}

// sessionFor picks the session this student may enter. Without a match it keeps the
// first one: the start request still refuses anyone who is not eligible.
func (r resolvedSession) sessionFor(tenantID, pesertaID int) *models.ExamSession {
	if len(r.alternatives) < 2 && (r.session == nil || r.session.TryoutID == nil) {
		return r.session
	}
	svc, attempts := newSchedulingService(), repository.NewCekLoginRepository(db.DB)
	var done *models.ExamSession
	for i := range r.alternatives {
		if ok, err := svc.IsParticipantEligible(tenantID, pesertaID, r.alternatives[i].ID); err != nil || !ok {
			continue
		}
		if submitted, err := attempts.HasSubmission(tenantID, pesertaID, r.alternatives[i].ID); err == nil && submitted {
			done = &r.alternatives[i]
			continue
		}
		return &r.alternatives[i]
	}
	if done != nil || r.session.TryoutID == nil {
		if done == nil {
			done = r.session
		}
		return done
	}
	// Others take their elective now. Any part of the student's own leads to the tryout.
	for i := range r.all {
		if r.all[i].TryoutID == nil || *r.all[i].TryoutID != *r.session.TryoutID {
			continue
		}
		if ok, err := svc.IsParticipantEligible(tenantID, pesertaID, r.all[i].ID); err == nil && ok {
			return &r.all[i]
		}
	}
	return r.session
}

// questionsPerStudent is only information before the start, so a package that cannot be read
// gives 0 and the page leaves the number out.
func questionsPerStudent(tenantID, packageID int) (n int, practice bool) {
	var uuid string
	if err := db.DB.QueryRow(`SELECT package_uuid FROM soal_package WHERE id = ? AND tenant_id = ?`, packageID, tenantID).Scan(&uuid); err != nil {
		return 0, false
	}
	slug, err := tenantSlug(tenantID)
	if err != nil {
		return 0, false
	}
	doc, err := soalpkg.LoadDocument(filepath.Join(soalStorageDir, slug, uuid))
	if err != nil {
		return 0, false
	}
	return doc.Drawn(), doc.Steps != nil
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
	cekRepo := repository.NewCekLoginRepository(db.DB)

	type sessionItem struct {
		models.ExamSession
		ExamNama   string `json:"exam_nama"`
		Jenis      string `json:"jenis"`
		MapelNama  string `json:"mapel_nama,omitempty"`
		TryoutNama string `json:"tryout_nama,omitempty"`
		// Parts that follow each other: the page counts down and opens the next one by itself.
		Berurutan  bool `json:"berurutan,omitempty"`
		MulaiDalam int  `json:"mulai_dalam,omitempty"` // seconds, so the clock of the phone does not matter
		HasPackage bool `json:"has_package"`
		// Questions one student gets, counted as the exam counts them.
		QuestionCount int  `json:"question_count,omitempty"`
		Practice      bool `json:"practice,omitempty"` // question by question, which needs the server
		Submitted     bool `json:"submitted"`
		Enterable     bool `json:"enterable"`
	}
	type tryout struct {
		name       string
		sequential bool
	}
	tryouts := map[int]tryout{}
	out := make([]sessionItem, 0, len(sessions))
	for i := range sessions {
		eligible, eligErr := svc.IsParticipantEligible(tenantID, pesertaID, sessions[i].ID)
		if eligErr != nil || !eligible {
			continue
		}

		var series tryout
		examNama, mapelNama, jenis := "", "", models.ExamKindSemester
		if id := sessions[i].TryoutID; id != nil {
			if _, known := tryouts[*id]; !known {
				var t tryout
				if err := db.DB.QueryRow(`SELECT nama, berurutan FROM tryout WHERE id = ? AND tenant_id = ?`, *id, tenantID).Scan(&t.name, &t.sequential); err != nil {
					return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Jadwal tryout belum dapat dibaca.")
				}
				tryouts[*id] = t
			}
			series = tryouts[*id]
		}
		hasPackage := false
		var packageID *int
		if ex, exErr := examRepo.GetByID(tenantID, sessions[i].ExamID); exErr == nil && ex != nil {
			packageID = ex.SoalPackageID
			hasPackage = packageID != nil
			jenis = ex.Jenis
			minutes := sessions[i].Minutes(ex)
			sessions[i].DurasiMenit = &minutes
			if ex.Nama != nil && strings.TrimSpace(*ex.Nama) != "" {
				examNama = strings.TrimSpace(*ex.Nama)
			}
			if examNama == "" || sessions[i].TryoutID != nil {
				if err := db.DB.QueryRow(
					`SELECT nama_mapel FROM mapel WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL`,
					ex.MapelID, tenantID,
				).Scan(&mapelNama); err == nil && examNama == "" {
					examNama = mapelNama
				}
			}
		}

		submitted, err := cekRepo.HasSubmission(tenantID, pesertaID, sessions[i].ID)
		if err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Status pengiriman jawaban belum dapat diperiksa.")
		}

		enterable := svc.EffectiveEnterable(&sessions[i]) && hasPackage && !submitted
		questions, practice := 0, false
		if enterable {
			questions, practice = questionsPerStudent(tenantID, *packageID)
		}
		untilStart := 0
		if wait := time.Until(sessions[i].WaktuMulai); series.sequential && wait > 0 {
			untilStart = int(math.Ceil(wait.Seconds()))
		}
		// M1: never disclose session tokens to students; the token is the entry secret.
		sessions[i].Token = ""
		out = append(out, sessionItem{
			ExamSession:   sessions[i],
			ExamNama:      examNama,
			Jenis:         jenis,
			MapelNama:     mapelNama,
			TryoutNama:    series.name,
			Berurutan:     series.sequential,
			MulaiDalam:    untilStart,
			HasPackage:    hasPackage,
			QuestionCount: questions,
			Practice:      practice,
			Submitted:     submitted,
			Enterable:     enterable,
		})
	}
	return utils.SuccessResponse(c, out, "Sessions retrieved")
}
