package repository

import (
	"database/sql"
	"errors"

	"github.com/saroel01/aether-cbt/internal/models"
)

// defaultExamDurationMinutes mirrors the exam.durasi_menit schema default and is applied
// when a caller omits (zero) the duration.
const defaultExamDurationMinutes = 90

// ExamInput carries the caller-supplied fields for creating/updating an exam definition
// (Requirement 2.1). SoalPackageID and Tingkat/Nama are nullable pointers.
type ExamInput struct {
	MapelID          int
	Tingkat          *string
	SoalPackageID    *int
	DurasiMenit      int
	KKM              float64
	ShuffleQuestions bool
	ShuffleAnswers   bool
	Nama             *string
	// Jenis is one of the exam kinds; empty means a semester exam, or no change on update.
	Jenis string
	// Screen is nil for no change, or on a new exam for the screen of this application.
	Screen *models.ExamScreen
	// Counted is nil for no change; see models.Exam.
	Counted *bool
}

// SessionOpened tells whether any student ever opened the session s.
const SessionOpened = `(EXISTS(SELECT 1 FROM cek_login l WHERE l.session_id=s.id)
 OR EXISTS(SELECT 1 FROM cek_login_history l WHERE l.session_id=s.id)
 OR EXISTS(SELECT 1 FROM submission_intake l WHERE l.session_id=s.id)
 OR EXISTS(SELECT 1 FROM hasil_tes l WHERE l.exam_session_id=s.id))`

// ErrPracticeTryout refuses practice as a tryout.
var ErrPracticeTryout = errors.New("practice cannot be a tryout")

// ErrAbilityTryout refuses a test of ability as a tryout, which compares scores.
var ErrAbilityTryout = errors.New("a test of ability cannot be a tryout")

// ErrScreenLocked refuses another screen for an exam that a student already opened.
var ErrScreenLocked = errors.New("exam screen is fixed once a student opened the exam")

// ExamRepository manages reusable exam definitions. All access is tenant-scoped
// (Requirement 15.2); mapel and soal-package references are validated against the tenant
// on write (Requirements 2.2, 2.3).
type ExamRepository struct {
	db *sql.DB
}

func NewExamRepository(db *sql.DB) *ExamRepository {
	return &ExamRepository{db: db}
}

const examColumns = `id, tenant_id, mapel_id, tingkat, soal_package_id, durasi_menit, kkm, shuffle_questions, shuffle_answers, nama, jenis, layar, layar_animasi, masuk_nilai,
 EXISTS(SELECT 1 FROM exam_session s WHERE s.exam_id=exam.id AND ` + SessionOpened + `), created_at, updated_at, deleted_at`

func scanExam(s scanner) (*models.Exam, error) {
	e := &models.Exam{}
	var tingkat, nama sql.NullString
	var soalPackageID sql.NullInt64
	var deletedAt sql.NullTime
	if err := s.Scan(
		&e.ID, &e.TenantID, &e.MapelID, &tingkat, &soalPackageID, &e.DurasiMenit, &e.KKM,
		&e.ShuffleQuestions, &e.ShuffleAnswers, &nama, &e.Jenis, &e.Layar, &e.Animasi, &e.Counted, &e.ScreenLocked, &e.CreatedAt, &e.UpdatedAt, &deletedAt,
	); err != nil {
		return nil, err
	}
	e.Tingkat = nullString(tingkat)
	e.SoalPackageID = nullInt(soalPackageID)
	e.Nama = nullString(nama)
	e.DeletedAt = nullTime(deletedAt)
	return e, nil
}

func (r *ExamRepository) mapelExists(tenantID, mapelID int) (bool, error) {
	var count int
	err := r.db.QueryRow(
		`SELECT COUNT(*) FROM mapel WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL`,
		mapelID, tenantID,
	).Scan(&count)
	return count > 0, err
}

func (r *ExamRepository) packageExists(tenantID, packageID int) (bool, error) {
	var count int
	err := r.db.QueryRow(
		`SELECT COUNT(*) FROM soal_package WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL`,
		packageID, tenantID,
	).Scan(&count)
	return count > 0, err
}

// validateReferences checks that the mapel (required) and the optional soal package both
// belong to the tenant, returning ErrInvalidReference otherwise (Requirements 2.2, 2.3).
// A test of ability has no score, so its passing grade is dropped.
func (r *ExamRepository) validateReferences(tenantID int, in *ExamInput) error {
	ok, err := r.mapelExists(tenantID, in.MapelID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrInvalidReference
	}
	if in.SoalPackageID != nil {
		ok, err := r.packageExists(tenantID, *in.SoalPackageID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrInvalidReference
		}
		var practice, ability bool
		if err := r.db.QueryRow(`SELECT COALESCE(json_extract(NULLIF(grading_summary_json,''),'$.steps'),0),COALESCE(json_type(NULLIF(grading_summary_json,''),'$.ability') IS 'object',0) FROM soal_package WHERE id=?`, *in.SoalPackageID).Scan(&practice, &ability); err != nil {
			return err
		}
		if practice && in.Jenis == models.ExamKindTryout {
			return ErrPracticeTryout
		}
		if ability {
			if in.Jenis == models.ExamKindTryout {
				return ErrAbilityTryout
			}
			in.KKM = 0
		}
	}
	return nil
}

// Create inserts a new exam definition after validating its references (Requirement 2.1).
func (r *ExamRepository) Create(tenantID int, in ExamInput) (*models.Exam, error) {
	if err := r.validateReferences(tenantID, &in); err != nil {
		return nil, err
	}
	durasi := in.DurasiMenit
	if durasi <= 0 {
		durasi = defaultExamDurationMinutes
	}
	screen := models.ExamScreen{Layar: models.ScreenCBT}
	if in.Screen != nil {
		screen = in.Screen.Clean()
	}
	res, err := r.db.Exec(`
		INSERT INTO exam (tenant_id, mapel_id, tingkat, soal_package_id, durasi_menit, kkm, shuffle_questions, shuffle_answers, nama, jenis, layar, layar_animasi, masuk_nilai)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, COALESCE(NULLIF(?, ''), 'semester'), ?, ?, COALESCE(?, 0))
	`, tenantID, in.MapelID, in.Tingkat, in.SoalPackageID, durasi, in.KKM, in.ShuffleQuestions, in.ShuffleAnswers, in.Nama, in.Jenis, screen.Layar, screen.Animasi, in.Counted)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return r.GetByID(tenantID, int(id))
}

// GetByID returns the exam for the tenant, or ErrNotFound (Requirement 2.4, 15.2).
func (r *ExamRepository) GetByID(tenantID, id int) (*models.Exam, error) {
	e, err := scanExam(r.db.QueryRow(
		`SELECT `+examColumns+` FROM exam WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL`,
		id, tenantID,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return e, nil
}

// List returns every exam definition in the tenant, newest first (Requirement 2.4). The ones
// behind a teacher's own quiz or a tryout are managed there and left out.
func (r *ExamRepository) List(tenantID int) ([]models.Exam, error) {
	rows, err := r.db.Query(
		`SELECT `+examColumns+` FROM exam WHERE tenant_id = ? AND deleted_at IS NULL
		 AND NOT EXISTS (SELECT 1 FROM exam_session q WHERE q.exam_id = exam.id AND (q.guru_id IS NOT NULL OR q.tryout_id IS NOT NULL)) ORDER BY created_at DESC`,
		tenantID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var exams []models.Exam
	for rows.Next() {
		e, err := scanExam(rows)
		if err != nil {
			return nil, err
		}
		exams = append(exams, *e)
	}
	return exams, rows.Err()
}

// Update overwrites the exam definition's fields after validating references. It returns
// ErrNotFound if no such exam belongs to the tenant (Requirement 2.2, 2.3), and
// ErrConflict if clearing soal_package_id while a scheduled or active session references it.
func (r *ExamRepository) Update(tenantID, id int, in ExamInput) (*models.Exam, error) {
	old, err := r.GetByID(tenantID, id)
	if err != nil {
		return nil, err
	}
	if in.Jenis == "" {
		in.Jenis = old.Jenis
	}
	if err := r.validateReferences(tenantID, &in); err != nil {
		return nil, err
	}
	if in.SoalPackageID == nil {
		var active int
		if err := r.db.QueryRow(
			`SELECT COUNT(*) FROM exam_session
			 WHERE exam_id = ? AND tenant_id = ? AND status IN ('terjadwal', 'aktif') AND deleted_at IS NULL`,
			id, tenantID,
		).Scan(&active); err != nil {
			return nil, err
		}
		if active > 0 {
			return nil, ErrConflict
		}
	}
	durasi := in.DurasiMenit
	if durasi <= 0 {
		durasi = defaultExamDurationMinutes
	}
	screen := old.ExamScreen
	if in.Screen != nil {
		screen = in.Screen.Clean()
	}
	// The condition is checked again in the statement: a student may open the exam right now.
	res, err := r.db.Exec(`
		UPDATE exam SET
			mapel_id = ?, tingkat = ?, soal_package_id = ?, durasi_menit = ?, kkm = ?,
			shuffle_questions = ?, shuffle_answers = ?, nama = ?, jenis = COALESCE(NULLIF(?, ''), jenis), layar = ?, layar_animasi = ?, masuk_nilai = COALESCE(?, masuk_nilai), updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL
		AND ((layar = ? AND layar_animasi = ?) OR NOT EXISTS(SELECT 1 FROM exam_session s WHERE s.exam_id = exam.id AND `+SessionOpened+`))
	`, in.MapelID, in.Tingkat, in.SoalPackageID, durasi, in.KKM, in.ShuffleQuestions, in.ShuffleAnswers, in.Nama, in.Jenis, screen.Layar, screen.Animasi, in.Counted, id, tenantID, screen.Layar, screen.Animasi)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := r.GetByID(tenantID, id); err != nil {
			return nil, err
		}
		return nil, ErrScreenLocked
	}
	return r.GetByID(tenantID, id)
}

// Delete soft-deletes the exam definition. It returns ErrConflict if any scheduled or
// active session still references it (Requirement 2.5) and ErrNotFound if no such exam
// belongs to the tenant. Soft delete keeps the row for audit and result history
// (Requirement 2.6).
func (r *ExamRepository) Delete(tenantID, id int) error {
	if _, err := r.GetByID(tenantID, id); err != nil {
		return err
	}
	var active int
	if err := r.db.QueryRow(
		`SELECT COUNT(*) FROM exam_session
		 WHERE exam_id = ? AND tenant_id = ? AND status IN ('terjadwal', 'aktif') AND deleted_at IS NULL`,
		id, tenantID,
	).Scan(&active); err != nil {
		return err
	}
	if active > 0 {
		return ErrConflict
	}
	_, err := r.db.Exec(`UPDATE exam SET deleted_at = CURRENT_TIMESTAMP WHERE id = ? AND tenant_id = ?`, id, tenantID)
	return err
}
