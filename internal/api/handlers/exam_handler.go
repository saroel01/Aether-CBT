package handlers

import (
	"context"
	"database/sql"
	"errors"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/models"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// ListExams returns the tenant's exam definitions (Requirement 2.4).
func ListExams(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	exams, err := repository.NewExamRepository(db.DB).List(tenantID)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to list exams")
	}
	if len(exams) == 0 {
		return utils.SuccessResponse(c, exams, "Exams retrieved")
	}
	// The immutable upload scope is used by scheduling SQL too. Keep an empty
	// teacher package scope distinct from a general package with no restriction.
	rows, err := db.DB.QueryContext(c.UserContext(), `
		SELECT tp.package_id, k.id
		FROM teaching_package tp
		LEFT JOIN teaching_package_class pc ON pc.package_id=tp.package_id
		LEFT JOIN kelas k ON k.id=pc.class_id AND k.tenant_id=tp.tenant_id AND k.deleted_at IS NULL
		WHERE tp.tenant_id=?
		ORDER BY tp.package_id, k.id
	`, tenantID)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Cakupan kelas belum dapat dimuat.")
	}
	defer rows.Close()
	scope := map[int][]int{}
	for rows.Next() {
		var packageID int
		var classID sql.NullInt64
		if err := rows.Scan(&packageID, &classID); err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Cakupan kelas belum dapat dibaca.")
		}
		if _, exists := scope[packageID]; !exists {
			scope[packageID] = []int{}
		}
		if classID.Valid {
			scope[packageID] = append(scope[packageID], int(classID.Int64))
		}
	}
	if rows.Err() != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Cakupan kelas belum dapat dibaca.")
	}
	type adminExam struct {
		models.Exam
		EligibleClassIDs *[]int `json:"eligible_class_ids,omitempty"`
		// How much of the kisi-kisi is filled, for a reminder that never blocks.
		QuestionCount  int `json:"question_count"`
		BlueprintCount int `json:"blueprint_count"`
	}
	counts, err := packageCounts(c.UserContext(), tenantID)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Kisi-kisi belum dapat dibaca.")
	}
	out := make([]adminExam, 0, len(exams))
	for _, e := range exams {
		row := adminExam{Exam: e}
		if e.SoalPackageID != nil {
			if ids, scoped := scope[*e.SoalPackageID]; scoped {
				row.EligibleClassIDs = &ids
			}
			row.QuestionCount, row.BlueprintCount = counts[*e.SoalPackageID][0], counts[*e.SoalPackageID][1]
		}
		out = append(out, row)
	}
	return utils.SuccessResponse(c, out, "Exams retrieved")
}

// packageCounts returns the number of questions and of filled kisi-kisi per linked package.
func packageCounts(ctx context.Context, tenantID int) (map[int][2]int, error) {
	rows, err := db.DB.QueryContext(ctx, `SELECT p.id,`+packageQuestionCount+`,`+packageBlueprintCount+` FROM soal_package p
 WHERE p.tenant_id=? AND p.id IN (SELECT soal_package_id FROM exam WHERE tenant_id=? AND deleted_at IS NULL)`, tenantID, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int][2]int{}
	for rows.Next() {
		var id int
		var n [2]int
		if err := rows.Scan(&id, &n[0], &n[1]); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// CreateExam creates a new exam definition (Requirement 2.1, 2.2, 2.3).
func CreateExam(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	in, ok := readExamInput(c)
	if !ok {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body")
	}
	exam, err := repository.NewExamRepository(db.DB).Create(tenantID, in)
	if err != nil {
		if handled, response := teachingScheduleError(c, err); handled {
			return response
		}
		if errors.Is(err, repository.ErrInvalidReference) {
			return utils.ErrorResponse(c, fiber.StatusBadRequest, "Referenced mapel or soal package not found in tenant")
		}
		if errors.Is(err, repository.ErrPracticeTryout) {
			return utils.ErrorResponse(c, fiber.StatusConflict, practiceTryout)
		}
		if errors.Is(err, repository.ErrAbilityTryout) {
			return utils.ErrorResponse(c, fiber.StatusConflict, abilityTryout)
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to create exam")
	}
	return utils.SuccessResponse(c, exam, "Exam created")
}

const practiceTryout = "Kuis latihan dikerjakan satu per satu, jadi tidak bisa dipakai untuk tryout. Pilih jenis atau soal lain."
const abilityTryout = "Tes kemampuan tidak memakai nilai, jadi tidak bisa dipakai untuk tryout. Pilih jenis atau soal lain."

// UpdateExam updates an exam definition (Requirement 2.2, 2.3).
func UpdateExam(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid exam id")
	}
	in, ok := readExamInput(c)
	if !ok {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body")
	}
	exam, err := repository.NewExamRepository(db.DB).Update(tenantID, id, in)
	if err != nil {
		if handled, response := teachingScheduleError(c, err); handled {
			return response
		}
		switch {
		case errors.Is(err, repository.ErrNotFound):
			return utils.ErrorResponse(c, fiber.StatusNotFound, "Exam not found")
		case errors.Is(err, repository.ErrInvalidReference):
			return utils.ErrorResponse(c, fiber.StatusBadRequest, "Referenced mapel or soal package not found in tenant")
		case errors.Is(err, repository.ErrPracticeTryout):
			return utils.ErrorResponse(c, fiber.StatusConflict, practiceTryout)
		case errors.Is(err, repository.ErrAbilityTryout):
			return utils.ErrorResponse(c, fiber.StatusConflict, abilityTryout)
		case errors.Is(err, repository.ErrScreenLocked):
			return utils.ErrorResponse(c, fiber.StatusConflict, screenLocked)
		case errors.Is(err, repository.ErrConflict):
			return utils.ErrorResponse(c, fiber.StatusConflict, "Cannot unlink soal package while exam has a scheduled or active session")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to update exam")
	}
	return utils.SuccessResponse(c, exam, "Exam updated")
}

// DeleteExam soft-deletes an exam definition, rejecting if a session is scheduled/active
// (Requirement 2.5, 2.6).
func DeleteExam(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid exam id")
	}
	if err := repository.NewExamRepository(db.DB).Delete(tenantID, id); err != nil {
		switch {
		case errors.Is(err, repository.ErrNotFound):
			return utils.ErrorResponse(c, fiber.StatusNotFound, "Exam not found")
		case errors.Is(err, repository.ErrConflict):
			return utils.ErrorResponse(c, fiber.StatusConflict, "Exam has a scheduled or active session")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to delete exam")
	}
	return utils.SuccessResponse(c, nil, "Exam deleted")
}

const screenLocked = "Tampilan soal tidak bisa diubah lagi karena sudah ada siswa yang membuka ujian ini."

// readExamInput parses and validates the exam request body. The second return is false
// when parsing fails.
func readExamInput(c *fiber.Ctx) (repository.ExamInput, bool) {
	var req struct {
		MapelID          int     `json:"mapel_id"`
		Tingkat          *string `json:"tingkat"`
		SoalPackageID    *int    `json:"soal_package_id"`
		DurasiMenit      int     `json:"durasi_menit"`
		KKM              float64 `json:"kkm"`
		ShuffleQuestions bool    `json:"shuffle_questions"`
		ShuffleAnswers   bool    `json:"shuffle_answers"`
		Nama             *string `json:"nama"`
		Jenis            string  `json:"jenis"`
		Layar            *string `json:"layar"`
		Animasi          bool    `json:"layar_animasi"`
		Counted          *bool   `json:"masuk_nilai"`
	}
	if err := c.BodyParser(&req); err != nil {
		return repository.ExamInput{}, false
	}
	switch req.Jenis {
	case "", models.ExamKindSemester, models.ExamKindQuiz, models.ExamKindTryout:
	default:
		return repository.ExamInput{}, false
	}
	var screen *models.ExamScreen
	if req.Layar != nil {
		if *req.Layar != models.ScreenCBT && *req.Layar != models.ScreenCrafter {
			return repository.ExamInput{}, false
		}
		screen = &models.ExamScreen{Layar: *req.Layar, Animasi: req.Animasi}
	}
	return repository.ExamInput{
		MapelID:          req.MapelID,
		Tingkat:          req.Tingkat,
		SoalPackageID:    req.SoalPackageID,
		DurasiMenit:      req.DurasiMenit,
		KKM:              req.KKM,
		ShuffleQuestions: req.ShuffleQuestions,
		ShuffleAnswers:   req.ShuffleAnswers,
		Nama:             req.Nama,
		Jenis:            req.Jenis,
		Screen:           screen,
		Counted:          req.Counted,
	}, true
}
