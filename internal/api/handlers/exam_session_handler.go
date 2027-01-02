package handlers

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/models"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// newSchedulingService wires the scheduling service over fresh repositories bound to the
// global DB (cheap to construct per request).
func newSchedulingService() *service.SchedulingService {
	return service.NewSchedulingService(
		repository.NewExamSessionRepository(db.DB),
		repository.NewExamRepository(db.DB),
		service.WithPackages(repository.NewSoalPackageRepository(db.DB)),
	)
}

type examSessionDetail struct {
	models.ExamSession
	ExamNama           string                        `json:"exam_nama"`
	MapelNama          string                        `json:"mapel_nama"`
	Jenis              string                        `json:"jenis"`
	Latihan            bool                          `json:"latihan,omitempty"`   // its results are not scores
	Kemampuan          bool                          `json:"kemampuan,omitempty"` // its results are levels
	HasPackage         bool                          `json:"has_package"`
	AnswerKeyStatus    string                        `json:"answer_key_status,omitempty"`
	ClientKeyExposure  string                        `json:"client_key_exposure,omitempty"`
	PackageCheckErrors int                           `json:"package_check_errors,omitempty"`
	GradingSummary     *models.PackageGradingSummary `json:"grading_summary,omitempty"`
	PolicyUnspecified  bool                          `json:"policy_unspecified"`
	PackageWarnings    []string                      `json:"package_warnings,omitempty"`
	KelasIDs           []int                         `json:"kelas_ids"`
	RuangIDs           []int                         `json:"ruang_ids"`
	KelasNames         []string                      `json:"kelas_names"`
	RuangNames         []string                      `json:"ruang_names"`
	PesertaIDs         []int                         `json:"peserta_ids,omitempty"`
	BlockingReason     string                        `json:"blocking_reason"`
	GuruNama           string                        `json:"guru_nama,omitempty"` // the teacher who holds this quiz
	TryoutNama         string                        `json:"tryout_nama,omitempty"`
	Pilihan            bool                          `json:"pilihan,omitempty"` // only peserta_ids take it
}

func buildSessionDetails(tenantID int, sessions []models.ExamSession) []examSessionDetail {
	examRepo := repository.NewExamRepository(db.DB)
	pkgRepo := repository.NewSoalPackageRepository(db.DB)
	sessRepo := repository.NewExamSessionRepository(db.DB)

	classNameByID := map[int]string{}
	if rows, err := db.DB.Query(`SELECT id, nama_kelas FROM kelas WHERE tenant_id = ? AND deleted_at IS NULL`, tenantID); err == nil {
		defer rows.Close()
		for rows.Next() {
			var id int
			var name string
			if err := rows.Scan(&id, &name); err == nil {
				classNameByID[id] = name
			}
		}
	}

	roomNameByID := map[int]string{}
	if rows, err := db.DB.Query(`SELECT id, nama_ruang FROM ruang WHERE tenant_id = ? AND deleted_at IS NULL`, tenantID); err == nil {
		defer rows.Close()
		for rows.Next() {
			var id int
			var name string
			if err := rows.Scan(&id, &name); err == nil {
				roomNameByID[id] = name
			}
		}
	}

	out := make([]examSessionDetail, 0, len(sessions))
	for _, s := range sessions {
		examNama, mapelNama, jenis := "", "", models.ExamKindSemester
		hasPackage, practice, ability := false, false, false
		answerKeyStatus := ""
		clientKeyExposure := ""
		checkErrors := 0
		var gradingSummary *models.PackageGradingSummary
		var warnings []string

		if ex, err := examRepo.GetByID(tenantID, s.ExamID); err == nil && ex != nil {
			hasPackage = ex.SoalPackageID != nil
			if ex.SoalPackageID != nil {
				if pkg, pErr := pkgRepo.GetByID(tenantID, *ex.SoalPackageID); pErr == nil && pkg != nil {
					answerKeyStatus = pkg.AnswerKeyStatus
					clientKeyExposure = pkg.ClientKeyExposure
					gradingSummary = pkg.GradingSummary
					practice = gradingSummary != nil && gradingSummary.Steps && !ex.Counted
					ability = gradingSummary != nil && gradingSummary.Ability != nil
					if pkg.ClientKeyExposure != models.ClientKeyExposureServerOnly {
						warnings = append(warnings, "Berkas soal ini belum bisa diperiksa ulang oleh aplikasi. Unggah lagi soalnya sebelum ujian.")
					}
					if pkg.CheckErrors != nil && *pkg.CheckErrors > 0 {
						checkErrors = *pkg.CheckErrors
						warnings = append(warnings, fmt.Sprintf("Pengecekan paket menemukan %d masalah. Unggah paket pengganti sebelum ujian dimulai.", *pkg.CheckErrors))
					}
					switch pkg.AnswerKeyStatus {
					case "partial":
						warnings = append(warnings, "Soal esai perlu dikoreksi guru setelah ujian; soal lainnya dinilai otomatis.")
					case "none", "":
						warnings = append(warnings, "Soal ini belum punya nilai. Isi nilai maksimal soal esainya di Lihat soal sebelum ujian dimulai.")
					}
				}
			}
			jenis = ex.Jenis
			if err := db.DB.QueryRow(
				`SELECT nama_mapel FROM mapel WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL`,
				ex.MapelID, tenantID,
			).Scan(&mapelNama); err != nil {
				mapelNama = ""
			}
			examNama = mapelNama
			if ex.Nama != nil && strings.TrimSpace(*ex.Nama) != "" {
				examNama = strings.TrimSpace(*ex.Nama)
			}
		}

		policyUnspecified := s.KeyExposurePolicy == "" || s.KeyExposurePolicy == models.KeyExposurePolicyUnspecified
		if policyUnspecified {
			warnings = append(warnings, "Pilihan Kerahasiaan kunci jawaban belum diisi. Pilih di Ubah jadwal.")
		}

		kelasIDs, err := sessRepo.GetLinkedClassIDs(tenantID, s.ID)
		if err != nil {
			kelasIDs = []int{}
		}
		ruangIDs, err := sessRepo.GetLinkedRoomIDs(tenantID, s.ID)
		if err != nil {
			ruangIDs = []int{}
		}
		kelasNames := make([]string, 0, len(kelasIDs))
		for _, cid := range kelasIDs {
			if name, ok := classNameByID[cid]; ok {
				kelasNames = append(kelasNames, name)
			}
		}
		ruangNames := make([]string, 0, len(ruangIDs))
		for _, rid := range ruangIDs {
			if name, ok := roomNameByID[rid]; ok {
				ruangNames = append(ruangNames, name)
			}
		}

		var pesertaIDs []int
		elective := false
		if s.TryoutID != nil {
			if err := db.DB.QueryRow(`SELECT pilihan FROM exam_session WHERE id = ? AND tenant_id = ?`, s.ID, tenantID).Scan(&elective); err != nil {
				log.Printf("[Sessions] elective of session %d: %v", s.ID, err)
			}
		}
		if s.SusulanID != nil || s.AsalID != nil || elective {
			if ids, err := sessRepo.NamedStudentIDs(tenantID, s.ID); err == nil {
				pesertaIDs = ids
			}
		}

		teacher, tryout := "", ""
		if s.TryoutID != nil {
			if err := db.DB.QueryRow(`SELECT nama FROM tryout WHERE id = ? AND tenant_id = ?`, *s.TryoutID, tenantID).Scan(&tryout); err != nil {
				tryout = "Tryout"
			}
		}
		if s.GuruID != nil {
			if err := db.DB.QueryRow(`SELECT name FROM teacher_account WHERE id = ? AND tenant_id = ?`, *s.GuruID, tenantID).Scan(&teacher); err != nil {
				teacher = "Guru"
			}
		}

		blocking := ""
		switch {
		case s.SusulanID != nil || s.AsalID != nil:
			// Its students are linked by name, not by class.
		case !hasPackage && len(kelasIDs) == 0:
			blocking = "Soal dan kelasnya belum dipilih. Pilih soal di Daftar ujian, lalu kelasnya di Ubah jadwal."
		case !hasPackage:
			blocking = "Ujian ini belum punya soal. Pilih soalnya di Daftar ujian."
		case len(kelasIDs) == 0:
			blocking = "Kelasnya belum dipilih. Buka Ubah jadwal, lalu pilih kelas."
		case s.KeyExposurePolicy == models.KeyExposurePolicyForbidClientKey && clientKeyExposure != models.ClientKeyExposureServerOnly:
			blocking = "Berkas soal ini belum bisa diperiksa ulang oleh aplikasi, padahal jadwal ini mewajibkan kunci jawaban dirahasiakan. Unggah lagi soalnya."
		}

		out = append(out, examSessionDetail{
			ExamSession:        s,
			ExamNama:           examNama,
			MapelNama:          mapelNama,
			Jenis:              jenis,
			Latihan:            practice && !ability,
			Kemampuan:          ability,
			HasPackage:         hasPackage,
			AnswerKeyStatus:    answerKeyStatus,
			ClientKeyExposure:  clientKeyExposure,
			PackageCheckErrors: checkErrors,
			GradingSummary:     gradingSummary,
			PolicyUnspecified:  policyUnspecified,
			PackageWarnings:    warnings,
			KelasIDs:           kelasIDs,
			RuangIDs:           ruangIDs,
			KelasNames:         kelasNames,
			RuangNames:         ruangNames,
			PesertaIDs:         pesertaIDs,
			BlockingReason:     blocking,
			GuruNama:           teacher,
			TryoutNama:         tryout,
			Pilihan:            elective,
		})
	}
	return out
}

// ListExamSessions returns the tenant's sessions enriched with package and participant link info.
func ListExamSessions(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	sessions, err := repository.NewExamSessionRepository(db.DB).List(tenantID)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to list exam sessions")
	}
	return utils.SuccessResponse(c, buildSessionDetails(tenantID, sessions), "Exam sessions retrieved")
}

// CreateExamSession creates a session (optionally with class/room links atomically) after
// validating window, token overlap, package attachment, and class linkage.
func CreateExamSession(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	payload, ok := readSessionPayload(c)
	if !ok {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body (waktu_mulai/waktu_selesai must be RFC3339)")
	}
	if err := newSchedulingService().ValidateCreateWithLinks(tenantID, payload.Input, payload.KelasIDs); err != nil {
		return mapScheduleError(c, err)
	}
	repo := repository.NewExamSessionRepository(db.DB)
	var sess *models.ExamSession
	var err error
	if payload.HasKelasIDs || payload.HasRuangIDs {
		sess, err = repo.CreateWithLinks(tenantID, payload.Input, payload.KelasIDs, payload.RuangIDs)
	} else {
		sess, err = repo.Create(tenantID, payload.Input)
	}
	if err != nil {
		if handled, response := teachingScheduleError(c, err); handled {
			return response
		}
		if errors.Is(err, repository.ErrConflict) {
			return utils.ErrorResponse(c, fiber.StatusConflict, "Session token overlaps another session's window")
		}
		if errors.Is(err, repository.ErrInvalidReference) {
			return utils.ErrorResponse(c, fiber.StatusBadRequest, "Referenced exam, class, or room not found in tenant")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to create exam session")
	}
	return utils.SuccessResponse(c, sess, "Exam session created")
}

// UpdateExamSession updates a session (and optionally replaces its class/room links) after
// re-validating window/token overlap, package attachment, and class linkage.
func UpdateExamSession(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid session id")
	}
	payload, ok := readSessionPayload(c)
	if !ok {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body (waktu_mulai/waktu_selesai must be RFC3339)")
	}
	var kelasOverride *[]int
	if payload.HasKelasIDs {
		ids := payload.KelasIDs
		kelasOverride = &ids
	}
	if err := newSchedulingService().ValidateUpdateWithLinks(tenantID, id, payload.Input, kelasOverride); err != nil {
		return mapScheduleError(c, err)
	}
	if payload.HasKelasIDs {
		if err := precheckTeachingClasses(c.UserContext(), tenantID, payload.Input.ExamID, payload.KelasIDs); err != nil {
			if handled, response := teachingScheduleError(c, err); handled {
				return response
			}
			return teachingError(c)
		}
	}
	repo := repository.NewExamSessionRepository(db.DB)
	sess, err := repo.UpdateWithLinks(tenantID, id, payload.Input, payload.KelasIDs, payload.RuangIDs)
	if err != nil {
		if handled, response := teachingScheduleError(c, err); handled {
			return response
		}
		switch {
		case errors.Is(err, repository.ErrNotFound):
			return utils.ErrorResponse(c, fiber.StatusNotFound, "Exam session not found")
		case errors.Is(err, repository.ErrInvalidReference):
			return utils.ErrorResponse(c, fiber.StatusBadRequest, "Ujian, kelas, atau ruang yang dipilih sudah tidak tersedia.")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to update exam session")
	}
	return utils.SuccessResponse(c, sess, "Exam session updated")
}

// ReplaceSessionParticipants updates both selections without overwriting the schedule.
func ReplaceSessionParticipants(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Gelombang tidak sah.")
	}
	var req struct {
		ExamID   int    `json:"exam_id"`
		KelasIDs *[]int `json:"kelas_ids"`
		RuangIDs *[]int `json:"ruang_ids"`
	}
	if err := c.BodyParser(&req); err != nil || req.ExamID <= 0 || req.KelasIDs == nil || req.RuangIDs == nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Pilihan ujian, kelas, dan ruang harus disertakan.")
	}
	repo := repository.NewExamSessionRepository(db.DB)
	err = repo.ReplaceParticipants(tenantID, id, req.ExamID, *req.KelasIDs, *req.RuangIDs)
	switch {
	case err == nil:
		return utils.SuccessResponse(c, nil, "Kelas dan ruang diperbarui.")
	case errors.Is(err, repository.ErrConflict):
		return utils.ErrorResponse(c, fiber.StatusConflict, "Ujian pada gelombang berubah. Muat ulang sebelum memilih peserta.")
	case errors.Is(err, repository.ErrSessionRequiresClasses):
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Pilih minimal satu kelas untuk gelombang aktif.")
	default:
		return mapLinkError(c, err, "kelas dan ruang")
	}
}

// DeleteExamSession soft-deletes a session (Requirement 4.7).
func DeleteExamSession(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid session id")
	}
	if err := repository.NewExamSessionRepository(db.DB).Delete(tenantID, id); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return utils.ErrorResponse(c, fiber.StatusNotFound, "Exam session not found")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to delete exam session")
	}
	return utils.SuccessResponse(c, nil, "Exam session deleted")
}

// LinkSessionClasses attaches classes to a session (append-only for backward compatibility).
func LinkSessionClasses(c *fiber.Ctx) error {
	return attachSession(c, "classes", false)
}

// LinkSessionRooms attaches rooms to a session (append-only for backward compatibility).
func LinkSessionRooms(c *fiber.Ctx) error {
	return attachSession(c, "rooms", false)
}

// ReplaceSessionClasses replaces all classes linked to a session atomically.
func ReplaceSessionClasses(c *fiber.Ctx) error {
	return attachSession(c, "classes", true)
}

// ReplaceSessionRooms replaces all rooms linked to a session atomically.
func ReplaceSessionRooms(c *fiber.Ctx) error {
	return attachSession(c, "rooms", true)
}

// RotateSessionToken generates a new 6-7 character exam token (excluding O/0/I/1) for the session.
// Accepts optional JSON body { "length": 6|7, "mode": "mixed"|"letters"|"digits" }.
func RotateSessionToken(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid session id")
	}

	length := 6
	mode := "mixed"
	if len(c.Body()) > 0 {
		var req struct {
			Length int    `json:"length"`
			Mode   string `json:"mode"`
		}
		if err := c.BodyParser(&req); err == nil {
			if req.Length == 6 || req.Length == 7 {
				length = req.Length
			}
			switch strings.ToLower(strings.TrimSpace(req.Mode)) {
			case "mixed", "letters", "digits":
				mode = strings.ToLower(strings.TrimSpace(req.Mode))
			}
		}
	}

	repo := repository.NewExamSessionRepository(db.DB)
	// Every part of a tryout carries the same token.
	if sess, err := repo.GetByID(tenantID, id); err == nil && sess.TryoutID != nil {
		if sess.Token, err = newTryoutToken(c.UserContext(), tenantID, *sess.TryoutID); err != nil {
			return tryoutError(c, err)
		}
		return utils.SuccessResponse(c, sess, "Exam token rotated")
	}
	for attempt := 0; attempt < 5; attempt++ {
		tok, err := utils.GenerateExamToken(length, mode)
		if err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to generate exam token")
		}
		sess, err := repo.RotateToken(tenantID, id, tok)
		if err == nil {
			return utils.SuccessResponse(c, sess, "Exam token rotated")
		}
		if errors.Is(err, repository.ErrNotFound) {
			return utils.ErrorResponse(c, fiber.StatusNotFound, "Exam session not found")
		}
		if !errors.Is(err, repository.ErrConflict) {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to rotate exam token")
		}
	}
	return utils.ErrorResponse(c, fiber.StatusConflict, "Unable to generate a non-overlapping exam token")
}

func attachSession(c *fiber.Ctx, kind string, replace bool) error {
	tenantID := c.Locals("tenant_id").(int)
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid session id")
	}
	var req struct {
		IDs      []int `json:"ids"`
		KelasIDs []int `json:"kelas_ids"`
		RuangIDs []int `json:"ruang_ids"`
	}
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body")
	}
	targetIDs := req.IDs
	if targetIDs == nil {
		if kind == "classes" && req.KelasIDs != nil {
			targetIDs = req.KelasIDs
		} else if kind == "rooms" && req.RuangIDs != nil {
			targetIDs = req.RuangIDs
		}
	}
	repo := repository.NewExamSessionRepository(db.DB)

	// Prevent detaching all classes while the session is active.
	if replace && kind == "classes" && len(targetIDs) == 0 {
		sess, err := repo.GetByID(tenantID, id)
		if err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				return utils.ErrorResponse(c, fiber.StatusNotFound, "Exam session not found")
			}
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load exam session")
		}
		if sess.Status == models.SessionStatusAktif {
			return utils.ErrorResponse(c, fiber.StatusBadRequest, "Active session must have at least one linked class")
		}
	}

	var aErr error
	switch {
	case kind == "classes" && replace:
		aErr = repo.ReplaceClasses(tenantID, id, targetIDs)
	case kind == "classes":
		aErr = repo.AttachClasses(tenantID, id, targetIDs)
	case replace:
		aErr = repo.ReplaceRooms(tenantID, id, targetIDs)
	default:
		aErr = repo.AttachRooms(tenantID, id, targetIDs)
	}
	if aErr != nil {
		return mapLinkError(c, aErr, kind)
	}
	return utils.SuccessResponse(c, nil, kind+" linked")
}

func mapLinkError(c *fiber.Ctx, err error, kind string) error {
	if handled, response := teachingScheduleError(c, err); handled {
		return response
	}
	switch {
	case errors.Is(err, repository.ErrNotFound):
		return utils.ErrorResponse(c, fiber.StatusNotFound, "Exam session not found")
	case errors.Is(err, repository.ErrInvalidReference):
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "One or more "+kind+" do not belong to the tenant")
	}
	return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to link "+kind)
}

type sessionRequestPayload struct {
	Input       repository.SessionInput
	KelasIDs    []int
	RuangIDs    []int
	HasKelasIDs bool
	HasRuangIDs bool
}

// readSessionPayload parses the session body including optional kelas_ids/ruang_ids.
func readSessionPayload(c *fiber.Ctx) (sessionRequestPayload, bool) {
	var req struct {
		ExamID            int     `json:"exam_id"`
		Nama              *string `json:"nama"`
		WaktuMulai        string  `json:"waktu_mulai"`
		WaktuSelesai      string  `json:"waktu_selesai"`
		Token             string  `json:"token"`
		Status            string  `json:"status"`
		KeyExposurePolicy string  `json:"key_exposure_policy"`
		KelasIDs          *[]int  `json:"kelas_ids"`
		RuangIDs          *[]int  `json:"ruang_ids"`
		DurasiMenit       *int    `json:"durasi_menit"`
	}
	if err := c.BodyParser(&req); err != nil {
		return sessionRequestPayload{}, false
	}
	if req.DurasiMenit != nil && (*req.DurasiMenit < 1 || *req.DurasiMenit > 1440) {
		return sessionRequestPayload{}, false
	}
	mulai, err := time.Parse(time.RFC3339, req.WaktuMulai)
	if err != nil {
		return sessionRequestPayload{}, false
	}
	selesai, err := time.Parse(time.RFC3339, req.WaktuSelesai)
	if err != nil {
		return sessionRequestPayload{}, false
	}
	out := sessionRequestPayload{
		Input: repository.SessionInput{
			ExamID:            req.ExamID,
			Nama:              req.Nama,
			WaktuMulai:        mulai,
			WaktuSelesai:      selesai,
			Token:             strings.ToUpper(strings.TrimSpace(req.Token)),
			Status:            req.Status,
			KeyExposurePolicy: req.KeyExposurePolicy,
			DurasiMenit:       req.DurasiMenit,
		},
	}
	if req.KelasIDs != nil {
		out.HasKelasIDs = true
		out.KelasIDs = *req.KelasIDs
	}
	if req.RuangIDs != nil {
		out.HasRuangIDs = true
		out.RuangIDs = *req.RuangIDs
	}
	return out, true
}

// mapScheduleError maps scheduling-service errors to HTTP responses.
func mapScheduleError(c *fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, service.ErrInvalidWindow):
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Session window invalid: end must be after start")
	case errors.Is(err, service.ErrTokenConflict):
		return utils.ErrorResponse(c, fiber.StatusConflict, "Session token overlaps another session's time window")
	case errors.Is(err, service.ErrPackageRequired):
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Link a soal package to the exam before scheduling or activating")
	case errors.Is(err, service.ErrClassesRequired):
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Link at least one class before activating the session")
	case errors.Is(err, service.ErrClientKeyExposureForbidden):
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Berkas soal ini belum bisa diperiksa ulang oleh aplikasi, padahal jadwal ini mewajibkan kunci jawaban dirahasiakan. Unggah lagi soalnya.")
	case errors.Is(err, repository.ErrNotFound):
		return utils.ErrorResponse(c, fiber.StatusNotFound, "Exam session not found")
	}
	return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Session validation failed")
}
