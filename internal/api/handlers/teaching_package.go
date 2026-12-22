package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/models"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/utils"
)

type teachingPackage struct {
	*models.SoalPackage
	TeacherID          int      `json:"teacher_id"`
	TeacherName        string   `json:"teacher_name"`
	SubjectID          int      `json:"subject_id"`
	SubjectName        string   `json:"subject_name"`
	AcademicYear       string   `json:"academic_year"`
	Semester           int      `json:"semester"`
	AssignmentIDs      []int    `json:"assignment_ids"`
	OriginalClassNames []string `json:"original_class_names,omitempty"`
	BlueprintLocked    bool     `json:"blueprint_locked"`
}

var errTeachingGrant = errors.New("teaching assignment unavailable")
var errTeachingLock = errors.New("teaching package locked")

// All IDs are authorized and revalidated after extraction, in the package metadata
// transaction, so a concurrent revocation cannot publish an orphan package.
func teachingUploadGrants(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, tenant, actor int, role string, ids []int) ([]teachingAssignment, error) {
	if len(ids) == 0 || len(ids) > 128 {
		return nil, errTeachingGrant
	}
	out := make([]teachingAssignment, 0, len(ids))
	seen := map[int]bool{}
	for _, id := range ids {
		if id < 1 || seen[id] {
			return nil, errTeachingGrant
		}
		seen[id] = true
		var a teachingAssignment
		err := q.QueryRowContext(ctx, "SELECT "+teachingAssignmentColumns+teachingAssignmentTables+
			" WHERE a.tenant_id=? AND a.id=? AND a.revoked_at IS NULL", tenant, id).
			Scan(&a.ID, &a.TeacherID, &a.TeacherName, &a.ClassID, &a.ClassName, &a.SubjectID, &a.SubjectName, &a.AcademicYear, &a.Semester)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errTeachingGrant
		}
		if err != nil {
			return nil, err
		}
		if role == "teacher" && actor != a.TeacherID {
			return nil, errTeachingGrant
		}
		if len(out) > 0 {
			first := out[0]
			if a.TeacherID != first.TeacherID || a.SubjectID != first.SubjectID || a.AcademicYear != first.AcademicYear || a.Semester != first.Semester {
				return nil, errTeachingGrant
			}
		}
		out = append(out, a)
	}
	return out, nil
}

func persistTeachingPackage(c *fiber.Ctx, in repository.SoalPackageInput, ids []int, attempt string) (*teachingPackage, error) {
	tenant, actor, role := teachingActor(c)
	ctx := c.UserContext()
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	grants, err := teachingUploadGrants(ctx, tx, tenant, actor, role, ids)
	if err != nil {
		return nil, err
	}
	var fingerprint string
	if attempt != "" {
		fingerprint = teachingUploadFingerprint(ids, in.Nama, *in.Checksum)
		previous, savedFingerprint, err := readTeachingUploadAttempt(ctx, tx, tenant, actor, role, attempt)
		if err == nil {
			if savedFingerprint != fingerprint {
				return nil, errTeachingUploadChanged
			}
			return &teachingPackage{SoalPackage: &models.SoalPackage{ID: previous.ID, Nama: previous.Nama}}, errTeachingReplay
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	pkg, err := repository.CreateSoalPackageTx(tx, tenant, in)
	if err != nil {
		return nil, err
	}
	a := grants[0]
	if _, err = tx.ExecContext(ctx, `INSERT INTO teaching_package(package_id,tenant_id,teacher_id,subject_id,academic_year,semester) VALUES(?,?,?,?,?,?)`, pkg.ID, tenant, a.TeacherID, a.SubjectID, a.AcademicYear, a.Semester); err != nil {
		return nil, err
	}
	for _, g := range grants {
		if _, err := tx.ExecContext(ctx, `INSERT INTO teaching_package_class(package_id,class_id,assignment_id) VALUES(?,?,?)`, pkg.ID, g.ClassID, g.ID); err != nil {
			return nil, err
		}
	}
	if attempt != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO teaching_upload_attempt(tenant_id,actor_role,actor_id,attempt,fingerprint,package_id) VALUES (?,?,?,?,?,?)`,
			tenant, role, actor, attempt, fingerprint, pkg.ID); err != nil {
			return nil, err
		}
	}
	if err := teachingEvent(ctx, tx, c, a.TeacherID, "upload", nil, pkg.ID, nil); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &teachingPackage{SoalPackage: pkg, TeacherID: a.TeacherID, TeacherName: a.TeacherName, SubjectID: a.SubjectID, SubjectName: a.SubjectName, AcademicYear: a.AcademicYear, Semester: a.Semester, AssignmentIDs: ids}, nil
}

// Reads require at least one live owner grant. A write requires all selected owner grants
// to still be active because the same blueprint affects every class in the package.
const authorizedClassGrant = `EXISTS(SELECT 1` + teachingAssignmentTables + ` WHERE a.id=pc.assignment_id
 AND a.tenant_id=tp.tenant_id AND a.teacher_id=tp.teacher_id AND a.class_id=pc.class_id
 AND a.subject_id=tp.subject_id AND a.academic_year=tp.academic_year AND a.semester=tp.semester AND a.revoked_at IS NULL)`
const someOwnerGrant = `EXISTS(SELECT 1 FROM teaching_package_class pc WHERE pc.package_id=tp.package_id AND ` + authorizedClassGrant + `)`
const missingOwnerGrant = `EXISTS(SELECT 1 FROM teaching_package_class pc WHERE pc.package_id=tp.package_id AND NOT ` + authorizedClassGrant + `)`

// Labels remain editable after an exam. Pending examination or transfer keeps
// the course-authoring snapshot fixed without preventing later interpretation.
const teachingBlueprintPending = `EXISTS(SELECT 1 FROM exam e
 JOIN exam_session s ON s.exam_id=e.id AND s.tenant_id=e.tenant_id
 LEFT JOIN exam_handoff eh ON eh.session_id=s.id AND eh.tenant_id=s.tenant_id
 WHERE e.soal_package_id=p.id AND e.tenant_id=p.tenant_id
 AND ((s.status IN ('terjadwal','aktif') AND s.deleted_at IS NULL AND e.deleted_at IS NULL)
    OR eh.state IN ('prepared','assigned','imported','active','sealed')))`

func listTeachingPackages(c *fiber.Ctx) error {
	tenant, actor, role := teachingActor(c)
	c.Set("Cache-Control", "private, no-store")
	lockCondition := teachingBlueprintPending
	classNames := `COALESCE((SELECT json_group_array(k.nama_kelas)
	  FROM teaching_package_class pc JOIN kelas k ON k.id=pc.class_id AND k.tenant_id=tp.tenant_id
	  WHERE pc.package_id=tp.package_id),'[]')`
	if role == "teacher" {
		lockCondition += " OR " + missingOwnerGrant
		classNames = "'[]'"
	}
	q := `SELECT tp.package_id,tp.tenant_id,p.nama,p.package_uuid,p.entry_path,p.ispring_version,p.total_size,p.checksum,p.uploaded_by,
 p.answer_key_status,COALESCE(p.client_key_exposure,'embedded_in_package'),p.grading_summary_json,p.check_errors,p.check_warnings,p.created_at,p.updated_at,
 tp.teacher_id,t.name,tp.subject_id,m.nama_mapel,tp.academic_year,tp.semester,
 COALESCE((SELECT json_group_array(pc.assignment_id) FROM teaching_package_class pc
    WHERE pc.package_id=tp.package_id),'[]'),
 ` + classNames + `, ` + lockCondition + `
 FROM teaching_package tp JOIN soal_package p ON p.id=tp.package_id AND p.tenant_id=tp.tenant_id AND p.deleted_at IS NULL
 JOIN teacher_account t ON t.id=tp.teacher_id AND t.tenant_id=tp.tenant_id
 JOIN mapel m ON m.id=tp.subject_id AND m.tenant_id=tp.tenant_id
 WHERE tp.tenant_id=?`
	args := []any{tenant}
	if role == "teacher" {
		q += " AND tp.teacher_id=? AND " + someOwnerGrant
		args = append(args, actor)
	} else if raw := c.Query("teacher_id"); raw != "" {
		id, e := strconv.Atoi(raw)
		if e != nil || id < 1 {
			return utils.ErrorResponse(c, 400, "Guru tidak valid.")
		}
		q += " AND tp.teacher_id=?"
		args = append(args, id)
	}
	rows, err := db.DB.QueryContext(c.UserContext(), q+" ORDER BY p.created_at DESC,p.id DESC", args...)
	if err != nil {
		return teachingError(c)
	}
	defer rows.Close()
	out := []teachingPackage{}
	for rows.Next() {
		p := teachingPackage{SoalPackage: &models.SoalPackage{}}
		var ids, names string
		var summary *string
		if err := rows.Scan(&p.ID, &p.TenantID, &p.Nama, &p.PackageUUID, &p.EntryPath, &p.IspringVersion, &p.TotalSize, &p.Checksum, &p.UploadedBy,
			&p.AnswerKeyStatus, &p.ClientKeyExposure, &summary, &p.CheckErrors, &p.CheckWarnings, &p.CreatedAt, &p.UpdatedAt, &p.TeacherID, &p.TeacherName, &p.SubjectID, &p.SubjectName,
			&p.AcademicYear, &p.Semester, &ids, &names, &p.BlueprintLocked); err != nil {
			return teachingError(c)
		}
		if summary != nil {
			var gs models.PackageGradingSummary
			if err := json.Unmarshal([]byte(*summary), &gs); err == nil {
				p.GradingSummary = &gs
			}
		}
		if json.Unmarshal([]byte(ids), &p.AssignmentIDs) != nil || json.Unmarshal([]byte(names), &p.OriginalClassNames) != nil {
			return teachingError(c)
		}
		out = append(out, p)
	}
	if rows.Err() != nil {
		return teachingError(c)
	}
	return utils.SuccessResponse(c, out, "Paket soal")
}

func teachingBlueprintAccess(c *fiber.Ctx) error {
	c.Locals("teaching_blueprint", true)
	return c.Next()
}

func teachingBlueprintCheck(c *fiber.Ctx, tx *sql.Tx, id int, write bool) (int, error) {
	tenant, actor, role := teachingActor(c)
	q := `SELECT COALESCE(tp.teacher_id,0),` + teachingBlueprintPending + `,` + missingOwnerGrant + `
 FROM soal_package p LEFT JOIN teaching_package tp ON tp.tenant_id=p.tenant_id AND tp.package_id=p.id
 WHERE p.tenant_id=? AND p.id=? AND p.deleted_at IS NULL`
	args := []any{tenant, id}
	if role == "teacher" {
		q += " AND tp.teacher_id=? AND " + someOwnerGrant
		args = append(args, actor)
	} else if c.Locals("teaching_blueprint") == true {
		q += " AND tp.package_id IS NOT NULL"
	}
	var owner int
	var locked, missing bool
	err := tx.QueryRowContext(c.UserContext(), q, args...).Scan(&owner, &locked, &missing)
	if err != nil {
		return 0, err
	}
	if write && (locked || (role == "teacher" && missing)) {
		return 0, errTeachingLock
	}
	return owner, nil
}

// Teaching permissions apply only to response analysis and are evaluated for both
// available selectors and aggregate rows. Staffing, current class, draft waves,
// and unscoped legacy results cannot supply a teaching grant.
func responseScope(c *fiber.Ctx) (string, []any, error) {
	tenant, actor, role := teachingActor(c)
	if role != "teacher" {
		return resultScope(c)
	}
	if actor < 1 || tenant < 1 {
		return "", nil, errScopeForbidden
	}
	return ` AND es.status='selesai' AND es.deleted_at IS NULL AND EXISTS(
   SELECT 1 FROM teaching_package tp
   JOIN teaching_package_class pc ON pc.package_id=tp.package_id AND pc.class_id=h.analysis_class_id
   WHERE tp.tenant_id=h.tenant_id AND tp.package_id=h.analysis_package_id AND tp.subject_id=h.mapel_id
   AND EXISTS(SELECT 1` + teachingAssignmentTables + ` WHERE a.tenant_id=tp.tenant_id AND a.teacher_id=?
        AND a.class_id=pc.class_id AND a.subject_id=tp.subject_id AND a.academic_year=tp.academic_year
        AND a.semester=tp.semester AND a.revoked_at IS NULL)
 )`, []any{actor}, nil
}

// This scoped, lightweight lookup restores an analysis destination without
// reading complete reports or requiring ownership of the original package.
func getTeacherAnalysisFilters(c *fiber.Ctx) error {
	tenant, _, _ := teachingActor(c)
	scope, args, err := responseScope(c)
	if err != nil {
		return utils.ErrorResponse(c, 403, "Tugas mengajar tidak tersedia.")
	}
	c.Set("Cache-Control", "private, no-store")
	ctx := c.UserContext()
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return teachingError(c)
	}
	defer tx.Rollback()
	var result responseAnalysis
	if err := result.filters(ctx, tx, ` WHERE h.status='submitted' AND h.tenant_id=?`+scope,
		append([]any{tenant}, args...)); err != nil {
		return teachingError(c)
	}
	if err := tx.Commit(); err != nil {
		return teachingError(c)
	}
	return utils.SuccessResponse(c, fiber.Map{"packages": result.Packages, "sessions": result.Sessions, "classes": result.Classes}, "Pilihan analisis")
}
