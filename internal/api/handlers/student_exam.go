package handlers

import (
	"crypto/subtle"
	"database/sql"
	"errors"
	"log"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// GetActiveExamInfo returns configuration title and active status
func GetActiveExamInfo(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)

	var title, proctor, footer string
	var isActive bool
	err := db.DB.QueryRow(`
		SELECT exam_title, COALESCE(proctor_name, ''), COALESCE(footer_text, ''), is_exam_active
		FROM settings
		WHERE tenant_id = ?
	`, tenantID).Scan(&title, &proctor, &footer, &isActive)

	// Exam times on the student's phone follow the school, not the phone's own zone.
	var rawZone string
	if zoneErr := db.DB.QueryRow("SELECT COALESCE(timezone,'') FROM school_profiles WHERE tenant_id=?", tenantID).Scan(&rawZone); zoneErr != nil {
		rawZone = ""
	}
	_, zone, _ := schoolLocation(rawZone)

	if errors.Is(err, sql.ErrNoRows) {
		// A new school has no configured exam title yet.
		return utils.SuccessResponse(c, fiber.Map{
			"exam_title":     "",
			"proctor_name":   "",
			"footer_text":    "",
			"is_exam_active": true,
			"timezone":       zone,

			"infraction_limit": antiCheatLockThreshold,
		}, "Default settings retrieved")
	}
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to retrieve active exam settings")
	}

	return utils.SuccessResponse(c, fiber.Map{
		"exam_title":     title,
		"proctor_name":   proctor,
		"footer_text":    footer,
		"is_exam_active": isActive,
		"timezone":       zone,

		// Students read before they start how often they may leave the exam.
		"infraction_limit": antiCheatLockThreshold,
	}, "Active exam settings retrieved")
}

// GetAvailableMapels returns subjects active for the current tenant, filtered by student's class if peserta_id is provided
func GetAvailableMapels(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	pesertaID := c.QueryInt("peserta_id", 0)
	if role, _ := c.Locals("role").(string); role == "student" {
		// L6: a student only ever sees their own class mapping; the query is ignored.
		pesertaID, _ = c.Locals("user_id").(int)
	}

	var rows *sql.Rows
	var err error

	if pesertaID > 0 {
		// Resolve student's class ID. kelas_id became nullable with clause 2.2, so COALESCE
		// keeps an unassigned student on exactly the pre-fix path: the class-scoped query
		// below matches no kelas_mapel row and the student sees no subjects, rather than
		// falling through to the "all subjects in tenant" branch (clause 2.17, 3.14).
		var kelasID int
		err = db.DB.QueryRow(`
			SELECT COALESCE(kelas_id, 0)
			FROM peserta
			WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL
		`, pesertaID, tenantID).Scan(&kelasID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return utils.ErrorResponse(c, fiber.StatusNotFound, "Student not found")
			}
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to resolve student class")
		}

		// Query only subjects mapped to this class. Do not fall through on 0 rows or query error.
		rows, err = db.DB.Query(`
			SELECT m.id, m.nama_mapel, m.kode_mapel
			FROM mapel m
			JOIN kelas_mapel km ON m.id = km.mapel_id
			WHERE km.kelas_id = ? AND km.is_active = TRUE AND m.tenant_id = ? AND m.deleted_at IS NULL
		`, kelasID, tenantID)
		if err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to fetch mapped subjects")
		}
	} else {
		// No peserta_id specified: return all tenant subjects
		rows, err = db.DB.Query(`
			SELECT id, nama_mapel, kode_mapel
			FROM mapel
			WHERE tenant_id = ? AND deleted_at IS NULL
		`, tenantID)
		if err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to fetch mapels")
		}
	}
	defer rows.Close()

	type MapelItem struct {
		ID        int    `json:"id"`
		NamaMapel string `json:"nama_mapel"`
		KodeMapel string `json:"kode_mapel"`
	}

	var list []MapelItem
	for rows.Next() {
		var m MapelItem
		if err := rows.Scan(&m.ID, &m.NamaMapel, &m.KodeMapel); err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to read subject")
		}
		list = append(list, m)
	}
	if err := rows.Err(); err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to iterate subjects")
	}

	return utils.SuccessResponse(c, list, "Subjects list retrieved successfully")
}

// StartExamSession registers a student's active exam session for a session_id (eligibility +
// lock + content cookie, Requirements 7.1-7.4). session_id is required (audit M6).
func StartExamSession(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	role := c.Locals("role").(string)

	var req struct {
		PesertaID int    `json:"peserta_id"`
		SessionID int    `json:"session_id"`
		Token     string `json:"token"`
		DeviceID  string `json:"device_id"`
	}
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body")
	}
	if req.DeviceID == "" {
		req.DeviceID = strings.TrimSpace(c.Get("X-Aether-Device-Id"))
	}
	if req.PesertaID <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid student ID")
	}
	if role == "student" {
		if userID, _ := c.Locals("user_id").(int); userID != req.PesertaID {
			return utils.ErrorResponse(c, fiber.StatusForbidden, "Students can only start their own exam session")
		}
	}

	attemptToken, err := utils.GenerateSecureToken(32)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to create exam attempt token")
	}
	attemptID, err := utils.GenerateSecureToken(16)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to create exam attempt id")
	}

	cekRepo := repository.NewCekLoginRepository(db.DB)

	if req.SessionID <= 0 {
		// The legacy mapel_id path was removed (audit M6): it bypassed session eligibility,
		// the window check and the content cookie.
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "session_id is required")
	}

	svc := newSchedulingService()
	sessionRepo := repository.NewExamSessionRepository(db.DB)

	session, err := sessionRepo.GetByID(tenantID, req.SessionID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return utils.ErrorResponse(c, fiber.StatusNotFound, "Session not found")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load session")
	}
	// M1: the caller must present this session's own token, so a token for one session
	// cannot be used to enter another session the student is also eligible for.
	if strings.TrimSpace(req.Token) == "" ||
		subtle.ConstantTimeCompare([]byte(req.Token), []byte(session.Token)) != 1 {
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Token sesi tidak valid untuk sesi ini")
	}
	if reason := svc.NotEnterableReason(session); reason != "" {
		return utils.ErrorResponse(c, fiber.StatusForbidden, reason)
	}
	eligible, err := svc.IsParticipantEligible(tenantID, req.PesertaID, req.SessionID)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to verify eligibility")
	}
	if !eligible {
		return utils.ErrorResponse(c, fiber.StatusForbidden, "You are not eligible for this session")
	}
	examRepo := repository.NewExamRepository(db.DB)
	exam, err := examRepo.GetByID(tenantID, session.ExamID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return utils.ErrorResponse(c, fiber.StatusNotFound, "Exam definition not found")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load exam definition")
	}
	if exam.SoalPackageID == nil {
		return utils.ErrorResponse(c, fiber.StatusUnprocessableEntity, "Exam content is not available")
	}
	pkgRepo := repository.NewSoalPackageRepository(db.DB)
	pkg, err := pkgRepo.GetByID(tenantID, *exam.SoalPackageID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return utils.ErrorResponse(c, fiber.StatusUnprocessableEntity, "Exam content is not available")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to verify soal package")
	}

	if pkg.AnswerKeyStatus == ispring.AnswerKeyNone {
		return utils.ErrorResponse(c, fiber.StatusUnprocessableEntity, "Soal ini belum punya nilai, jadi ujiannya belum bisa dimulai. Hubungi pengawas.")
	}
	slug, err := tenantSlug(tenantID)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Gagal menyiapkan akses soal.")
	}
	// Refuse before the attempt starts, so that the student's time does not run on
	// questions that cannot be opened.
	doc, err := soalpkg.LoadDocument(filepath.Join(soalStorageDir, slug, pkg.PackageUUID))
	if err != nil {
		log.Printf("[EXAM] package %s cannot be read: %v", pkg.PackageUUID, err)
		return utils.ErrorResponse(c, fiber.StatusUnprocessableEntity, "Soal belum bisa dibuka. Hubungi pengawas.")
	}

	contentToken, err := utils.GenerateSecureToken(32)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Gagal menyiapkan akses soal.")
	}
	if err := releaseEndedAttempt(c.UserContext(), tenantID, req.PesertaID, req.SessionID); err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Ujian sebelumnya belum bisa ditutup. Tekan Mulai ujian sekali lagi.")
	}
	startRes, err := cekRepo.StartWithContent(tenantID, req.PesertaID, req.SessionID, req.DeviceID, "att_"+attemptID, attemptToken, contentToken)
	if err != nil {
		if errors.Is(err, repository.ErrAttemptLocked) {
			return utils.ErrorResponse(c, fiber.StatusForbidden, "Sesi terkunci. Hubungi pengawas ruang.")
		}
		if errors.Is(err, repository.ErrSubmitted) {
			return utils.ErrorResponse(c, fiber.StatusForbidden, "Jawaban untuk sesi ini sudah diterima.")
		}
		if errors.Is(err, repository.ErrDeviceConflict) {
			return utils.ErrorResponse(c, fiber.StatusConflict, "Ujian Anda sudah dibuka di perangkat lain. Minta pengawas memilih Pindah perangkat, lalu tekan Mulai ujian lagi.")
		}
		if errors.Is(err, repository.ErrAttemptSuperseded) {
			return utils.ErrorResponse(c, fiber.StatusForbidden, "Sesi ujian ini sudah ditutup atau digantikan.")
		}
		if errors.Is(err, repository.ErrConflict) {
			return utils.ErrorResponse(c, fiber.StatusConflict, "Masih ada ujian lain yang Anda buka. Kumpulkan dulu ujian itu, atau hubungi pengawas.")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to register exam session")
	}

	if _, err := submission.EnsurePaper(c.UserContext(), db.DB, submission.PaperOwner{
		AttemptID: startRes.AttemptID, TenantID: tenantID, PesertaID: req.PesertaID, PackageID: pkg.ID, SessionID: req.SessionID}, doc); err != nil {
		log.Printf("[EXAM] paper for student %d: %v", req.PesertaID, err)
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Soal belum bisa disiapkan. Tekan Mulai ujian sekali lagi.")
	}

	setContentCookie(c, contentToken)
	return utils.SuccessResponse(c, fiber.Map{
		"attempt_id":       startRes.AttemptID,
		"attempt_token":    startRes.AttemptToken,
		"lease_epoch":      startRes.LeaseEpoch,
		"resumed":          startRes.Resumed,
		"claimed_transfer": startRes.ClaimedTransfer,
		"session_id":       req.SessionID,
	}, "Exam session registered successfully")
}

// GetRemainingTime computes remaining seconds. For session-based sessions it is
// min(duration, sessionEnd - now) clamped to 0 (Requirement 7.5, Property 6); the legacy
// mapel-based path keeps the original duration-minus-elapsed behavior (Req 6.6).
func GetRemainingTime(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	role := c.Locals("role").(string)

	pesertaID := c.QueryInt("peserta_id", 0)
	sessionID := c.QueryInt("session_id", 0)
	mapelID := c.QueryInt("mapel_id", 0)

	if role == "student" {
		pesertaID = c.Locals("user_id").(int)
	}
	if pesertaID <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid peserta_id")
	}

	if sessionID > 0 {
		cekRepo := repository.NewCekLoginRepository(db.DB)
		attemptToken := strings.TrimSpace(c.Query("attempt_token"))
		deviceID := strings.TrimSpace(c.Query("device_id"))
		if deviceID == "" {
			deviceID = strings.TrimSpace(c.Get("X-Aether-Device-Id"))
		}
		if attemptToken != "" || deviceID != "" {
			if leaseErr := cekRepo.ValidateActiveLease(tenantID, pesertaID, sessionID, attemptToken, deviceID); errors.Is(leaseErr, repository.ErrAttemptSuperseded) {
				return utils.ErrorResponse(c, fiber.StatusConflict, "Sesi perangkat ini telah dipindahkan ke perangkat lain atau ditutup oleh pengawas")
			}
		}
		cek, err := cekRepo.GetBySession(tenantID, pesertaID, sessionID)
		if err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				return utils.SuccessResponse(c, fiber.Map{"remaining_seconds": 0, "is_active": false}, "No active session found, remaining time is 0")
			}
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to check session active time")
		}
		session, err := repository.NewExamSessionRepository(db.DB).GetByID(tenantID, sessionID)
		if err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load session")
		}
		exam, err := repository.NewExamRepository(db.DB).GetByID(tenantID, session.ExamID)
		if err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load exam")
		}
		remaining := newSchedulingService().RemainingSeconds(session, exam, cek.LoginTime)
		return utils.SuccessResponse(c, fiber.Map{
			"remaining_seconds": remaining,
			"is_active":         remaining > 0 && !cek.Locked,
			"locked":            cek.Locked,
			"infraction_count":  cek.TabSwitchCount,
			"infraction_limit":  antiCheatLockThreshold,
			// At zero on the server's clock the exam page submits by itself. It polls this, so a
			// lost message at the moment of expiry cannot lose the signal, and it submits only once.
			"force_submit": remaining <= 0 || cek.ForceSubmit,
		}, "Remaining time calculated successfully")
	}

	// Legacy mapel-based path (transition).
	if mapelID <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid session_id or mapel_id")
	}

	var loginTime time.Time
	var lockedInt int
	err := db.DB.QueryRow(`
		SELECT login_time, COALESCE(locked, 0)
		FROM cek_login
		WHERE tenant_id = ? AND peserta_id = ? AND mapel_id = ?
	`, tenantID, pesertaID, mapelID).Scan(&loginTime, &lockedInt)
	if err != nil {
		if err == sql.ErrNoRows {
			return utils.SuccessResponse(c, fiber.Map{
				"remaining_seconds": 0,
				"is_active":         false,
				"locked":            false,
				"force_submit":      false,
			}, "No active session found, remaining time is 0")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to check session active time")
	}

	var durasiMenit int = 90
	if err := db.DB.QueryRow(`SELECT COALESCE(durasi_menit, 90) FROM mapel WHERE tenant_id = ? AND id = ?`, tenantID, mapelID).Scan(&durasiMenit); err != nil {
		durasiMenit = 90
	}

	duration := time.Duration(durasiMenit) * time.Minute
	elapsed := time.Now().UTC().Sub(loginTime.UTC())
	remainingSeconds := int((duration - elapsed).Seconds())
	if remainingSeconds < 0 {
		remainingSeconds = 0
	}

	isLocked := lockedInt == 1
	return utils.SuccessResponse(c, fiber.Map{
		"remaining_seconds": remainingSeconds,
		"login_time":        loginTime,
		"duration_minutes":  durasiMenit,
		"is_active":         remainingSeconds > 0 && !isLocked,
		"locked":            isLocked,
		"force_submit":      remainingSeconds <= 0,
	}, "Remaining time calculated successfully")
}
