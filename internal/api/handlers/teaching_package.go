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
	// Classes include those of colleagues, with the teacher who sees each result.
	Classes        []teachingPackageClass `json:"classes,omitempty"`
	Viewer         bool                   `json:"viewer"` // a colleague may look, only the maker and admin may change
	UploadedBy     string                 `json:"uploaded_by_role"`
	QuestionCount  int                    `json:"question_count"`
	BlueprintCount int                    `json:"blueprint_count"`
	Started        bool                   `json:"started"`
	Transferring   bool                   `json:"transferring"`
	Replaced       bool                   `json:"replaced"`
}

type teachingPackageClass struct {
	ID          int    `json:"class_id"`
	Name        string `json:"class_name"`
	Grade       string `json:"grade"`
	TeacherID   int    `json:"teacher_id"`
	TeacherName string `json:"teacher_name"`
}

var errTeachingGrant = errors.New("teaching assignment unavailable")
var errTeachingViewer = errors.New("teaching package belongs to a colleague")
var errTeachingLock = errors.New("teaching package locked")

// All IDs are authorized and revalidated after extraction, in the package metadata
// transaction, so a concurrent revocation cannot publish an orphan package.
func teachingUploadGrants(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, tenant int, ids []int) ([]teachingAssignment, error) {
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
		err := a.scan(q.QueryRowContext(ctx, "SELECT "+teachingAssignmentColumns+teachingAssignmentTables+
			" WHERE a.tenant_id=? AND a.id=? AND a.revoked_at IS NULL", tenant, id))
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errTeachingGrant
		}
		if err != nil {
			return nil, err
		}
		if len(out) > 0 && !a.shares(out[0]) {
			return nil, errTeachingGrant
		}
		out = append(out, a)
	}
	return out, nil
}

// shares reports whether one set of questions may cover both classes. Classes of
// different teachers must be in the same known grade.
func (a teachingAssignment) shares(b teachingAssignment) bool {
	return a.SubjectID == b.SubjectID && a.AcademicYear == b.AcademicYear && a.Semester == b.Semester &&
		(a.TeacherID == b.TeacherID || (a.Grade != "" && a.Grade == b.Grade))
}

// packageMaker picks the teacher who is responsible for the questions. A teacher uploads
// under their own name; an admin names the teacher, or the first class decides.
func packageMaker(grants []teachingAssignment, actor int, role string, chosen int) (teachingAssignment, error) {
	if role == "teacher" {
		chosen = actor
	}
	for _, g := range grants {
		if g.TeacherID == chosen || chosen == 0 {
			return g, nil
		}
	}
	return teachingAssignment{}, errTeachingGrant
}

// classGrants keeps one teacher per class. When two teachers share a class, the maker
// stands for it; both still see its results.
func classGrants(grants []teachingAssignment, maker int) []teachingAssignment {
	at := map[int]int{}
	var out []teachingAssignment
	for _, g := range grants {
		i, ok := at[g.ClassID]
		if !ok {
			at[g.ClassID] = len(out)
			out = append(out, g)
		} else if g.TeacherID == maker {
			out[i] = g
		}
	}
	return out
}

func persistTeachingPackage(c *fiber.Ctx, in repository.SoalPackageInput, ids []int, chosen int, attempt string) (*teachingPackage, error) {
	tenant, actor, role := teachingActor(c)
	ctx := c.UserContext()
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	grants, err := teachingUploadGrants(ctx, tx, tenant, ids)
	if err != nil {
		return nil, err
	}
	a, err := packageMaker(grants, actor, role, chosen)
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
	if err := assignPackage(ctx, tx, c, pkg.ID, a, grants); err != nil {
		return nil, err
	}
	if attempt != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO teaching_upload_attempt(tenant_id,actor_role,actor_id,attempt,fingerprint,package_id) VALUES (?,?,?,?,?,?)`,
			tenant, role, actor, attempt, fingerprint, pkg.ID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &teachingPackage{SoalPackage: pkg, TeacherID: a.TeacherID, TeacherName: a.TeacherName, SubjectID: a.SubjectID, SubjectName: a.SubjectName, AcademicYear: a.AcademicYear, Semester: a.Semester, AssignmentIDs: ids}, nil
}

// assignPackage puts new questions in the name of teacher a, for the granted classes.
func assignPackage(ctx context.Context, tx *sql.Tx, c *fiber.Ctx, id int, a teachingAssignment, grants []teachingAssignment) error {
	tenant, _, _ := teachingActor(c)
	if _, err := tx.ExecContext(ctx, `INSERT INTO teaching_package(package_id,tenant_id,teacher_id,subject_id,academic_year,semester) VALUES(?,?,?,?,?,?)`, id, tenant, a.TeacherID, a.SubjectID, a.AcademicYear, a.Semester); err != nil {
		return err
	}
	for _, g := range classGrants(grants, a.TeacherID) {
		if _, err := tx.ExecContext(ctx, `INSERT INTO teaching_package_class(package_id,class_id,assignment_id) VALUES(?,?,?)`, id, g.ClassID, g.ID); err != nil {
			return err
		}
	}
	return teachingEvent(ctx, tx, c, a.TeacherID, "upload", nil, id, nil)
}

// The maker keeps access while one of the maker's own classes in the package is still
// assigned. Changes require all of those classes to be assigned; a colleague leaving a
// shared package does not take the questions away from the maker.
const liveClassGrant = teachingAssignmentTables + ` WHERE a.tenant_id=tp.tenant_id AND a.class_id=pc.class_id
 AND a.subject_id=tp.subject_id AND a.academic_year=tp.academic_year AND a.semester=tp.semester AND a.revoked_at IS NULL`
const authorizedClassGrant = `EXISTS(SELECT 1` + liveClassGrant + ` AND a.id=pc.assignment_id AND a.teacher_id=tp.teacher_id)`
const someOwnerGrant = `EXISTS(SELECT 1 FROM teaching_package_class pc WHERE pc.package_id=tp.package_id AND ` + authorizedClassGrant + `)`
const missingOwnerGrant = `EXISTS(SELECT 1 FROM teaching_package_class pc JOIN teaching_assignment x ON x.id=pc.assignment_id
 AND x.teacher_id=tp.teacher_id WHERE pc.package_id=tp.package_id AND NOT ` + authorizedClassGrant + `)`

// A teacher may see the questions used in a class they teach now. One parameter: teacher.
const colleagueGrant = `EXISTS(SELECT 1 FROM teaching_package_class pc WHERE pc.package_id=tp.package_id
 AND EXISTS(SELECT 1` + liveClassGrant + ` AND a.teacher_id=?))`

// Two parameters: the teacher, twice.
const packageReadGrant = `((tp.teacher_id=? AND ` + someOwnerGrant + `) OR ` + colleagueGrant + `)`

// A replaced package is kept, but only its successor is used.
const packageReplaced = `EXISTS(SELECT 1 FROM teaching_replacement r WHERE r.old_package_id=p.id AND r.status='done')`

const sessionBegun = `(s.status='aktif' OR (s.status='terjadwal' AND unixepoch(s.waktu_mulai)<=unixepoch('now')))`

// An offline transfer carries a copy of the questions, so nothing may change until it ends.
const packageTransfer = `EXISTS(SELECT 1 FROM exam e JOIN exam_session s ON s.exam_id=e.id AND s.tenant_id=e.tenant_id
 JOIN exam_handoff eh ON eh.session_id=s.id AND eh.tenant_id=s.tenant_id
 WHERE e.soal_package_id=p.id AND e.tenant_id=p.tenant_id AND eh.state IN ('prepared','assigned','imported','active','sealed'))`

// Labels stay editable before and after an exam, but not while students are working on it.
// The last answers may arrive a few minutes after the end.
const teachingBlueprintPending = `(` + packageTransfer + ` OR EXISTS(SELECT 1 FROM exam e
 JOIN exam_session s ON s.exam_id=e.id AND s.tenant_id=e.tenant_id
 WHERE e.soal_package_id=p.id AND e.tenant_id=p.tenant_id AND s.deleted_at IS NULL AND e.deleted_at IS NULL AND unixepoch(s.waktu_selesai)+300>unixepoch('now') AND ` + sessionBegun + `))`

// Questions are fixed from the first exam on: a finished session, a running one, or any
// trace of a student in one.
const packageStarted = `EXISTS(SELECT 1 FROM exam e JOIN exam_session s ON s.exam_id=e.id AND s.tenant_id=e.tenant_id
 WHERE e.soal_package_id=p.id AND e.tenant_id=p.tenant_id AND ((s.deleted_at IS NULL AND (s.status='selesai' OR ` + sessionBegun + `))
 OR EXISTS(SELECT 1 FROM cek_login l WHERE l.session_id=s.id)
 OR EXISTS(SELECT 1 FROM cek_login_history l WHERE l.session_id=s.id)
 OR EXISTS(SELECT 1 FROM submission_intake l WHERE l.session_id=s.id)
 OR EXISTS(SELECT 1 FROM hasil_tes l WHERE l.exam_session_id=s.id)))`

// Rows of question_blueprint hold filled questions only.
const packageBlueprintCount = `COALESCE((SELECT count(*) FROM question_blueprint qb, json_each(qb.labels) WHERE qb.tenant_id=p.tenant_id AND qb.package_id=p.id
 AND qb.rowid=(SELECT max(rowid) FROM question_blueprint WHERE package_id=p.id)),0)`
const packageQuestionCount = `COALESCE(json_array_length(p.answer_key,'$.questions'),0)`

func listTeachingPackages(c *fiber.Ctx) error {
	tenant, actor, role := teachingActor(c)
	c.Set("Cache-Control", "private, no-store")
	lockCondition := teachingBlueprintPending
	viewer := "0"
	var args []any
	if role == "teacher" {
		viewer = "NOT (tp.teacher_id=? AND " + someOwnerGrant + ")"
		args = append(args, actor)
		lockCondition += " OR " + missingOwnerGrant
	}
	// Name the teacher who holds the class today, or else the one it was uploaded for.
	const classes = `COALESCE((SELECT json_group_array(json_object('class_id',x.id,'class_name',x.nama_kelas,'grade',x.grade,'teacher_id',x.teacher_id,'teacher_name',x.name))
	  FROM (SELECT k.id,k.nama_kelas,upper(trim(COALESCE(k.tingkat,''))) grade,h.id teacher_id,h.name
	  FROM teaching_package_class pc JOIN kelas k ON k.id=pc.class_id AND k.tenant_id=tp.tenant_id
	  JOIN teaching_assignment o ON o.id=pc.assignment_id
	  JOIN teacher_account h ON h.id=COALESCE((SELECT a.teacher_id` + liveClassGrant + ` ORDER BY a.id=pc.assignment_id DESC,a.id LIMIT 1),o.teacher_id)
	  WHERE pc.package_id=tp.package_id ORDER BY k.nama_kelas) x),'[]')`
	q := `SELECT tp.package_id,tp.tenant_id,p.nama,p.package_uuid,p.entry_path,p.ispring_version,p.total_size,p.checksum,p.uploaded_by,
 p.answer_key_status,COALESCE(p.client_key_exposure,'embedded_in_package'),p.grading_summary_json,p.check_errors,p.check_warnings,p.created_at,p.updated_at,
 tp.teacher_id,t.name,tp.subject_id,m.nama_mapel,tp.academic_year,tp.semester,
 COALESCE((SELECT json_group_array(pc.assignment_id) FROM teaching_package_class pc
    WHERE pc.package_id=tp.package_id),'[]'),
 ` + classes + `, ` + lockCondition + `, ` + viewer + `,
 COALESCE((SELECT r.actor_role FROM teaching_replacement r WHERE r.new_package_id=tp.package_id AND r.status='done'),(SELECT ev.actor_role FROM teaching_event ev WHERE ev.package_id=tp.package_id AND ev.action='upload' ORDER BY ev.id LIMIT 1),''),
 ` + packageQuestionCount + `,` + packageBlueprintCount + `,` + packageStarted + `,` + packageTransfer + `,
 EXISTS(SELECT 1 FROM teaching_replacement r WHERE r.new_package_id=tp.package_id AND r.status='done')
 FROM teaching_package tp JOIN soal_package p ON p.id=tp.package_id AND p.tenant_id=tp.tenant_id AND p.deleted_at IS NULL
 JOIN teacher_account t ON t.id=tp.teacher_id AND t.tenant_id=tp.tenant_id
 JOIN mapel m ON m.id=tp.subject_id AND m.tenant_id=tp.tenant_id
 WHERE tp.tenant_id=?`
	q += " AND NOT " + packageReplaced
	args = append(args, tenant)
	if role == "teacher" {
		q += " AND " + packageReadGrant
		args = append(args, actor, actor)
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
		var ids, classNames string
		var summary *string
		if err := rows.Scan(&p.ID, &p.TenantID, &p.Nama, &p.PackageUUID, &p.EntryPath, &p.IspringVersion, &p.TotalSize, &p.Checksum, &p.SoalPackage.UploadedBy,
			&p.AnswerKeyStatus, &p.ClientKeyExposure, &summary, &p.CheckErrors, &p.CheckWarnings, &p.CreatedAt, &p.UpdatedAt, &p.TeacherID, &p.TeacherName, &p.SubjectID, &p.SubjectName,
			&p.AcademicYear, &p.Semester, &ids, &classNames, &p.BlueprintLocked,
			&p.Viewer, &p.UploadedBy, &p.QuestionCount, &p.BlueprintCount, &p.Started, &p.Transferring, &p.Replaced); err != nil {
			return teachingError(c)
		}
		if summary != nil {
			var gs models.PackageGradingSummary
			if err := json.Unmarshal([]byte(*summary), &gs); err == nil {
				p.GradingSummary = &gs
			}
		}
		if json.Unmarshal([]byte(ids), &p.AssignmentIDs) != nil || json.Unmarshal([]byte(classNames), &p.Classes) != nil {
			return teachingError(c)
		}
		if role != "teacher" {
			for _, k := range p.Classes {
				p.OriginalClassNames = append(p.OriginalClassNames, k.Name)
			}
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

type packageAccess struct {
	Owner        int // 0 for a package without a teacher
	Viewer       bool
	Locked       bool // running exam, transfer, or a class of the maker is no longer assigned
	Started      bool
	Transferring bool
}

// readPackageAccess returns sql.ErrNoRows for a package the caller may not see.
func readPackageAccess(c *fiber.Ctx, tx *sql.Tx, id int) (packageAccess, error) {
	tenant, actor, role := teachingActor(c)
	q := `SELECT COALESCE(tp.teacher_id,0),(` + teachingBlueprintPending + ` OR ` + packageReplaced + `),` + missingOwnerGrant + `,COALESCE(tp.teacher_id=? AND ` + someOwnerGrant + `,0),` + packageStarted + `,` + packageTransfer + `
 FROM soal_package p LEFT JOIN teaching_package tp ON tp.tenant_id=p.tenant_id AND tp.package_id=p.id
 WHERE p.tenant_id=? AND p.id=? AND p.deleted_at IS NULL`
	args := []any{actor, tenant, id}
	if role == "teacher" {
		q += " AND " + packageReadGrant
		args = append(args, actor, actor)
	} else if c.Locals("teaching_blueprint") == true {
		q += " AND tp.package_id IS NOT NULL"
	}
	var a packageAccess
	var missing, owns bool
	if err := tx.QueryRowContext(c.UserContext(), q, args...).Scan(&a.Owner, &a.Locked, &missing, &owns, &a.Started, &a.Transferring); err != nil {
		return a, err
	}
	a.Viewer = role == "teacher" && !owns
	a.Locked = a.Locked || (role == "teacher" && missing)
	return a, nil
}

func teachingBlueprintCheck(c *fiber.Ctx, tx *sql.Tx, id int, write bool) (int, error) {
	a, err := readPackageAccess(c, tx, id)
	if err != nil {
		return 0, err
	}
	if write && a.Viewer {
		return 0, errTeachingViewer
	}
	if write && a.Locked {
		return 0, errTeachingLock
	}
	return a.Owner, nil
}

// sessionOver is true once nobody can still be working: an admin closed the exam, or its time ran out.
const sessionOver = `(es.status='selesai' OR (es.status IN ('terjadwal','aktif') AND unixepoch(es.waktu_selesai)<=unixepoch('now')))`

// sessionHeld leaves out exams that were never scheduled or were called off.
const sessionHeld = `es.status IN ('terjadwal','aktif','selesai')`

// responseScope limits the analysis of a teacher. It waits for the end of the exam, because
// figures per question shift with every student who hands in.
func responseScope(c *fiber.Ctx) (string, []any, error) {
	return teachingResultScope(c, sessionOver)
}

// Teaching permissions are evaluated for both available selectors and aggregate rows.
// Staffing, current class, draft waves, and unscoped legacy results cannot supply a
// teaching grant. when is the condition on the exam session es.
func teachingResultScope(c *fiber.Ctx, when string) (string, []any, error) {
	tenant, actor, role := teachingActor(c)
	if role != "teacher" {
		return resultScope(c)
	}
	if actor < 1 || tenant < 1 {
		return "", nil, errScopeForbidden
	}
	return ` AND ` + when + ` AND es.deleted_at IS NULL AND EXISTS(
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
	when := sessionOver
	if c.Query("for") == "scores" { // Scores are open while others still work, the analysis is not.
		when = sessionHeld
	}
	scope, args, err := teachingResultScope(c, when)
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
