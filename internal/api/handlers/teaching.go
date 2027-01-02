package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/api/middleware"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

func RegisterTeachingRoutes(r fiber.Router, adminOnly fiber.Handler) {
	teacherOnly := middleware.RequireRoles("teacher")
	r.Get("/admin/teaching/options", adminOnly, teachingOptions)
	r.Get("/admin/teaching/assignments", adminOnly, listTeachingAssignments)
	r.Post("/admin/teaching/assignments", adminOnly, createTeachingAssignment)
	r.Delete("/admin/teaching/assignments/:id", adminOnly, revokeTeachingAssignment)
	r.Get("/teacher/teaching/assignments", teacherOnly, listTeachingAssignments)
	r.Get("/teacher/teaching/team", teacherOnly, listTeamAssignments)
	r.Get("/teacher/teaching/results", teacherOnly, ListExamResults)
	r.Get("/teacher/teaching/results/progress", teacherOnly, ResultProgress)
	r.Get("/teacher/teaching/results/export/:format", teacherOnly, ExportResultsByFormat)
	r.Get("/teacher/teaching/essays", teacherOnly, GetEssayAnswers)
	r.Post("/teacher/teaching/essays/grade", teacherOnly, GradeEssayAnswer)
	for _, scope := range []struct {
		prefix string
		role   fiber.Handler
	}{{"/teacher", teacherOnly}, {"/admin", adminOnly}} {
		path := scope.prefix + "/teaching/packages"
		r.Get(path, scope.role, listTeachingPackages)
		r.Get(path+"/_attempt/:attempt", scope.role, getTeachingUploadAttempt)
		r.Post(path, scope.role, func(c *fiber.Ctx) error { c.Locals("teaching_upload", true); return UploadSoalPackage(c) })
		r.Post(path+"/:id/check", scope.role, teachingBlueprintAccess, checkStoredPackage)
		r.Get(path+"/:id/questions", scope.role, teachingBlueprintAccess, getPackageQuestions)
		r.Get(path+"/:id/files/:file", scope.role, teachingBlueprintAccess, getPackageFile)
		r.Put(path+"/:id/essay-points", scope.role, teachingBlueprintAccess, setEssayPoints)
		r.Get(path+"/:id/history", scope.role, teachingBlueprintAccess, getPackageHistory)
		r.Post(path+"/:id/copy", scope.role, teachingBlueprintAccess, copyTeachingPackage)
		r.Post(path+"/:id/classes", scope.role, teachingBlueprintAccess, addPackageClasses)
		r.Post(path+"/:id/replace", scope.role, teachingBlueprintAccess, stagePackageReplacement)
		r.Post(path+"/:id/replace/:replacement/confirm", scope.role, teachingBlueprintAccess, confirmPackageReplacement)
		r.Delete(path+"/:id/replace/:replacement", scope.role, teachingBlueprintAccess, cancelPackageReplacement)
		// So do samples: whoever plans an exam may see what its students will see.
		r.Get(path+"/:id/sample", scope.role, getPackageSample)
		r.Post(path+"/:id/sample/steps", scope.role, playPackageSample)
		r.Get(path+"/:id/sample/files/:file", scope.role, getPackageFile)
		// Corrections also cover general packages, which only an admin can reach.
		r.Get(path+"/:id/corrections/:question", scope.role, getItemCorrection)
		r.Post(path+"/:id/corrections/:question/preview", scope.role, previewItemCorrection)
		r.Post(path+"/:id/corrections/:question", scope.role, saveItemCorrection)
		r.Post(path+"/:id/label-decision", scope.role, decideLabel)
		path += "/:id/blueprint"
		r.Get(path, scope.role, teachingBlueprintAccess, loadBlueprint, getBlueprint)
		r.Put(path, scope.role, teachingBlueprintAccess, saveBlueprint)
		r.Get(path+"/template", scope.role, teachingBlueprintAccess, loadBlueprint, templateBlueprint)
		r.Get(path+"/document", scope.role, teachingBlueprintAccess, loadBlueprint, documentBlueprint)
		r.Post(path+"/preview", scope.role, teachingBlueprintAccess, loadBlueprint, previewBlueprint)
	}
	r.Get("/teacher/teaching/analysis-filters", teacherOnly, getTeacherAnalysisFilters)
	r.Get("/teacher/teaching/item-analysis", teacherOnly, func(c *fiber.Ctx) error {
		tenant, _, _ := teachingActor(c)
		return getResponseAnalysis(c, tenant)
	})
}

type teachingAssignment struct {
	ID           int    `json:"id"`
	TeacherID    int    `json:"teacher_id"`
	TeacherName  string `json:"teacher_name"`
	ClassID      int    `json:"class_id"`
	ClassName    string `json:"class_name"`
	SubjectID    int    `json:"subject_id"`
	SubjectName  string `json:"subject_name"`
	AcademicYear string `json:"academic_year"`
	Semester     int    `json:"semester"`
	Grade        string `json:"grade"` // kelas.tingkat, empty when the school has not set it
}

func (a *teachingAssignment) scan(row interface{ Scan(...any) error }) error {
	return row.Scan(&a.ID, &a.TeacherID, &a.TeacherName, &a.ClassID, &a.ClassName, &a.SubjectID, &a.SubjectName, &a.AcademicYear, &a.Semester, &a.Grade)
}

const teachingAssignmentTables = ` FROM teaching_assignment a
 JOIN teacher_account t ON t.id=a.teacher_id AND t.tenant_id=a.tenant_id AND t.active=1 AND t.deleted_at IS NULL
 JOIN kelas k ON k.id=a.class_id AND k.tenant_id=a.tenant_id AND k.deleted_at IS NULL
 JOIN mapel m ON m.id=a.subject_id AND m.tenant_id=a.tenant_id AND m.deleted_at IS NULL
 JOIN kelas_mapel km ON km.tenant_id=a.tenant_id AND km.kelas_id=a.class_id AND km.mapel_id=a.subject_id AND km.is_active=1`

const teachingAssignmentColumns = `a.id,a.teacher_id,t.name,a.class_id,k.nama_kelas,a.subject_id,m.nama_mapel,a.academic_year,a.semester,upper(trim(COALESCE(k.tingkat,'')))`

func teachingActor(c *fiber.Ctx) (tenant, actor int, role string) {
	tenant, _ = c.Locals("tenant_id").(int)
	actor, _ = c.Locals("user_id").(int)
	role, _ = c.Locals("role").(string)
	return
}

func teachingError(c *fiber.Ctx) error {
	return utils.ErrorResponse(c, 500, "Data mengajar belum dapat diproses. Coba lagi.")
}

func validTeachingPeriod(year string, semester int) bool {
	if len(year) != 9 || year[4] != '/' || (semester != 1 && semester != 2) {
		return false
	}
	for i := range len(year) {
		if i != 4 && (year[i] < '0' || year[i] > '9') {
			return false
		}
	}
	a, _ := strconv.Atoi(year[:4])
	b, _ := strconv.Atoi(year[5:])
	return a >= 1900 && b == a+1
}

func teachingOptions(c *fiber.Ctx) error {
	tenant, _, _ := teachingActor(c)
	rows, err := db.DB.QueryContext(c.UserContext(), `SELECT k.id,k.nama_kelas,m.id,m.nama_mapel
 FROM kelas_mapel km JOIN kelas k ON k.id=km.kelas_id AND k.tenant_id=km.tenant_id AND k.deleted_at IS NULL
 JOIN mapel m ON m.id=km.mapel_id AND m.tenant_id=km.tenant_id AND m.deleted_at IS NULL
 WHERE km.tenant_id=? AND km.is_active=1 ORDER BY k.nama_kelas,m.nama_mapel`, tenant)
	if err != nil {
		return teachingError(c)
	}
	defer rows.Close()
	out := []fiber.Map{}
	for rows.Next() {
		var class, subject int
		var className, subjectName string
		if err := rows.Scan(&class, &className, &subject, &subjectName); err != nil {
			return teachingError(c)
		}
		out = append(out, fiber.Map{"class_id": class, "class_name": className, "subject_id": subject, "subject_name": subjectName})
	}
	if rows.Err() != nil {
		return teachingError(c)
	}
	return utils.SuccessResponse(c, out, "Kelas dan mata pelajaran")
}

func listTeachingAssignments(c *fiber.Ctx) error {
	tenant, actor, role := teachingActor(c)
	c.Set("Cache-Control", "private, no-store")
	q := "SELECT " + teachingAssignmentColumns + teachingAssignmentTables + " WHERE a.tenant_id=? AND a.revoked_at IS NULL"
	args := []any{tenant}
	if role == "teacher" {
		q += " AND a.teacher_id=?"
		args = append(args, actor)
	}
	return sendTeachingAssignments(c, q, args)
}

// listTeamAssignments also lists colleagues who teach the same subject and grade in the
// same semester, so one teacher can prepare questions for all of their classes.
func listTeamAssignments(c *fiber.Ctx) error {
	tenant, actor, _ := teachingActor(c)
	c.Set("Cache-Control", "private, no-store")
	return sendTeachingAssignments(c, "SELECT "+teachingAssignmentColumns+teachingAssignmentTables+
		` WHERE a.tenant_id=? AND a.revoked_at IS NULL AND (a.teacher_id=? OR EXISTS(
 SELECT 1 FROM teaching_assignment own JOIN kelas ok ON ok.id=own.class_id AND ok.tenant_id=own.tenant_id AND ok.deleted_at IS NULL
 WHERE own.tenant_id=a.tenant_id AND own.teacher_id=? AND own.revoked_at IS NULL AND own.subject_id=a.subject_id
 AND own.academic_year=a.academic_year AND own.semester=a.semester
 AND trim(COALESCE(ok.tingkat,''))<>'' AND upper(trim(ok.tingkat))=upper(trim(k.tingkat))))`, []any{tenant, actor, actor})
}

func sendTeachingAssignments(c *fiber.Ctx, q string, args []any) error {
	rows, err := db.DB.QueryContext(c.UserContext(), q+" ORDER BY a.academic_year DESC,a.semester DESC,t.name,m.nama_mapel,k.nama_kelas,a.id", args...)
	if err != nil {
		return teachingError(c)
	}
	defer rows.Close()
	out := []teachingAssignment{}
	for rows.Next() {
		var a teachingAssignment
		if err = a.scan(rows); err != nil {
			return teachingError(c)
		}
		out = append(out, a)
	}
	if rows.Err() != nil {
		return teachingError(c)
	}
	return utils.SuccessResponse(c, out, "Penugasan mengajar")
}

func teachingEvent(ctx context.Context, tx *sql.Tx, c *fiber.Ctx, owner int, action string, assignment, packageID, version any) error {
	tenant, actor, role := teachingActor(c)
	_, err := tx.ExecContext(ctx, `INSERT INTO teaching_event(tenant_id,actor_role,actor_id,teacher_id,action,assignment_id,package_id,version) VALUES(?,?,?,?,?,?,?,?)`, tenant, role, actor, owner, action, assignment, packageID, version)
	return err
}

func createTeachingAssignment(c *fiber.Ctx) error {
	tenant, _, _ := teachingActor(c)
	var a teachingAssignment
	if c.BodyParser(&a) != nil || a.TeacherID < 1 || a.ClassID < 1 || a.SubjectID < 1 {
		return utils.ErrorResponse(c, 400, "Pilih guru, kelas, dan mata pelajaran.")
	}
	a.AcademicYear = strings.TrimSpace(a.AcademicYear)
	if !validTeachingPeriod(a.AcademicYear, a.Semester) {
		return utils.ErrorResponse(c, 400, "Isi tahun ajaran dan semester yang benar.")
	}
	ctx := c.UserContext()
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return teachingError(c)
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `SELECT t.name,k.nama_kelas,m.nama_mapel
 FROM teacher_account t JOIN kelas_mapel km ON km.tenant_id=t.tenant_id AND km.is_active=1
 JOIN kelas k ON k.id=km.kelas_id AND k.tenant_id=t.tenant_id AND k.deleted_at IS NULL
 JOIN mapel m ON m.id=km.mapel_id AND m.tenant_id=t.tenant_id AND m.deleted_at IS NULL
 WHERE t.tenant_id=? AND t.id=? AND t.active=1 AND t.deleted_at IS NULL AND k.id=? AND m.id=?`, tenant, a.TeacherID, a.ClassID, a.SubjectID).Scan(&a.TeacherName, &a.ClassName, &a.SubjectName)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 422, "Guru atau mata pelajaran untuk kelas ini tidak aktif.")
	}
	if err != nil {
		return teachingError(c)
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO teaching_assignment(tenant_id,teacher_id,class_id,subject_id,academic_year,semester)
 VALUES(?,?,?,?,?,?) ON CONFLICT DO NOTHING RETURNING id`, tenant, a.TeacherID, a.ClassID, a.SubjectID, a.AcademicYear, a.Semester).Scan(&a.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 409, "Penugasan ini sudah ada.")
	}
	if err != nil || teachingEvent(ctx, tx, c, a.TeacherID, "assign", a.ID, nil, nil) != nil || tx.Commit() != nil {
		return teachingError(c)
	}
	return utils.SuccessResponse(c, a, "Penugasan ditambahkan.")
}

func revokeTeachingAssignment(c *fiber.Ctx) error {
	tenant, _, _ := teachingActor(c)
	id, err := c.ParamsInt("id")
	if err != nil || id < 1 {
		return utils.ErrorResponse(c, 400, "Penugasan tidak valid.")
	}
	ctx := c.UserContext()
	tx, err := db.DB.BeginTx(ctx, nil)
	if err != nil {
		return teachingError(c)
	}
	defer tx.Rollback()
	var teacher int
	err = tx.QueryRowContext(ctx, `UPDATE teaching_assignment SET revoked_at=CURRENT_TIMESTAMP
 WHERE tenant_id=? AND id=? AND revoked_at IS NULL RETURNING teacher_id`, tenant, id).Scan(&teacher)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 404, "Penugasan tidak ditemukan.")
	}
	if err != nil || teachingEvent(ctx, tx, c, teacher, "revoke", id, nil, nil) != nil || tx.Commit() != nil {
		return teachingError(c)
	}
	return utils.SuccessResponse(c, nil, "Penugasan dicabut.")
}

// These messages come from fixed database constraints, not from request data.
func teachingScheduleError(c *fiber.Ctx, err error) (bool, error) {
	if err == nil {
		return false, nil
	}
	switch {
	case strings.Contains(err.Error(), "teaching subject mismatch"):
		return true, utils.ErrorResponse(c, 422, "Mata pelajaran harus sama dengan mata pelajaran paket guru.")
	case strings.Contains(err.Error(), "teaching class mismatch"):
		return true, utils.ErrorResponse(c, 422, "Pilih kelas yang sudah ditetapkan pada paket guru.")
	case strings.Contains(err.Error(), "teaching revision frozen"):
		return true, utils.ErrorResponse(c, 409, "Soal dan mata pelajaran tidak bisa diganti di sini setelah ujian dijadwalkan. Gunakan Ganti soal di halaman Tugas mengajar.")
	}
	return false, nil
}

// UpdateExamSession persists exam and links separately. Validate the class
// set before changing the session; SQL constraints still gate the final write.
func precheckTeachingClasses(ctx context.Context, tenant, exam int, classes []int) error {
	if len(classes) == 0 {
		return nil
	}
	payload, err := json.Marshal(classes)
	if err != nil {
		return err
	}
	var mismatch bool
	err = db.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM exam e JOIN teaching_package tp
 ON tp.package_id=e.soal_package_id AND tp.tenant_id=e.tenant_id JOIN json_each(?) x
 WHERE e.tenant_id=? AND e.id=? AND NOT EXISTS(
 SELECT 1 FROM teaching_package_class pc WHERE pc.package_id=tp.package_id AND pc.class_id=x.value))`,
		string(payload), tenant, exam).Scan(&mismatch)
	if err != nil {
		return err
	}
	if mismatch {
		return errors.New("teaching class mismatch")
	}
	return nil
}
