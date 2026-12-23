package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"math"
	"mime"
	"os"
	"path/filepath"
	"regexp"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/soal"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// colleaguesSeeKey decides whether a teacher who shares a package, but did not make it,
// sees the answer key next to the questions. The maker and admin always do.
const colleaguesSeeKey = true

var packageImageName = regexp.MustCompile(`^[A-Za-z0-9_-]+\.[A-Za-z0-9]{2,5}$`)

// packageDir resolves a package the caller may see to its folder on disk.
func packageDir(c *fiber.Ctx) (string, packageAccess, error) {
	tenant, _, _ := teachingActor(c)
	id, err := c.ParamsInt("id")
	if err != nil || id < 1 {
		return "", packageAccess{}, sql.ErrNoRows
	}
	tx, err := db.DB.BeginTx(c.UserContext(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", packageAccess{}, err
	}
	defer tx.Rollback()
	access, err := readPackageAccess(c, tx, id)
	if err != nil {
		return "", access, err
	}
	var uuid, slug string
	err = tx.QueryRowContext(c.UserContext(), `SELECT p.package_uuid,t.slug FROM soal_package p JOIN tenants t ON t.id=p.tenant_id WHERE p.id=? AND p.tenant_id=?`, id, tenant).Scan(&uuid, &slug)
	return filepath.Join(soalStorageDir, slug, uuid), access, err
}

// packageQuestion is one question as a teacher sees it.
type packageQuestion struct {
	soal.Question
	ID     string `json:"question_id"`
	Number int    `json:"bank_position,omitempty"` // position in the blueprint and analysis, 0 without points
	Group  string `json:"group_name"`
	Kind   string `json:"question_type"` // type name used in results
	// NeedsPoints marks an essay that has no maximum yet and cannot be corrected.
	NeedsPoints bool              `json:"needs_points,omitempty"`
	OwnPoints   bool              `json:"own_points,omitempty"` // the maximum was entered in the application
	Solution    *ispring.Solution `json:"solution,omitempty"`
}

// getPackageQuestions shows the questions the way students see them, with the key.
func getPackageQuestions(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	dir, access, err := packageDir(c)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 404, "Soal tidak ditemukan.")
	}
	if err != nil {
		return teachingError(c)
	}
	doc, err := soalpkg.LoadDocument(dir)
	if errors.Is(err, os.ErrNotExist) {
		return utils.ErrorResponse(c, 404, "Berkas soal tidak ada di server. Unggah ulang soal ini.")
	}
	if err != nil {
		return utils.ErrorResponse(c, 422, "Isi soal ini tidak bisa ditampilkan.")
	}
	id, _ := c.ParamsInt("id")
	key, err := storedKey(c.UserContext(), db.DB, id)
	if err != nil {
		return teachingError(c)
	}
	numbers := map[string]int{}
	for i, q := range key.Questions {
		numbers[q.ID] = i + 1
	}
	showKey := !access.Viewer || colleaguesSeeKey
	questions := make([]packageQuestion, 0, len(doc.Questions))
	for _, q := range doc.Questions {
		out := packageQuestion{Question: q, ID: q.ID, Number: numbers[q.ID], Group: q.Group, Kind: ispring.QuestionType(q.Type)}
		if k, ok := key.Question(q.ID); ok {
			out.Points, out.OwnPoints = k.Points, k.TeacherPoints
			if showKey {
				solution := ispring.Solve(&q, k)
				out.Solution = &solution
			}
		}
		out.NeedsPoints = q.Type == soal.TypeEssay && out.Points <= 0
		questions = append(questions, out)
	}
	return utils.SuccessResponse(c, fiber.Map{"title": doc.Title, "show_key": showKey, "can_edit": !access.Viewer && !access.Started && !access.Transferring, "questions": questions}, "Isi soal")
}

// storedKey returns the key of a package, empty when it has none.
func storedKey(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, packageID int) (*ispring.AnswerKey, error) {
	var raw string
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(answer_key,'') FROM soal_package WHERE id=?`, packageID).Scan(&raw); err != nil {
		return nil, err
	}
	key := &ispring.AnswerKey{}
	if raw == "" {
		return key, nil
	}
	return key, json.Unmarshal([]byte(raw), key)
}

// getPackageFile serves a picture, sound or video of a package by its number.
func getPackageFile(c *fiber.Ctx) error {
	dir, _, err := packageDir(c)
	if err != nil {
		return utils.ErrorResponse(c, 404, "Berkas tidak ditemukan.")
	}
	doc, err := soalpkg.LoadDocument(dir)
	n, numberErr := c.ParamsInt("file")
	if err != nil || numberErr != nil || n < 0 || n >= len(doc.Files) {
		return utils.ErrorResponse(c, 404, "Berkas tidak ditemukan.")
	}
	c.Set("Cache-Control", "private, max-age=3600")
	return servePackageFile(c, dir, filepath.FromSlash(doc.Files[n]))
}

// setEssayPoints stores the maximum of essays that iSpring exported without points.
func setEssayPoints(c *fiber.Ctx) error {
	var in struct {
		Points map[string]float64 `json:"points"`
	}
	if c.BodyParser(&in) != nil || len(in.Points) == 0 {
		return utils.ErrorResponse(c, 400, "Isi nilai maksimalnya.")
	}
	for _, p := range in.Points {
		if !(p > 0 && p <= 1000) || math.Round(p*100)/100 != p {
			return utils.ErrorResponse(c, 400, "Nilai maksimal harus lebih dari 0 dan paling banyak 1000, dengan dua angka di belakang koma.")
		}
	}
	id, _ := c.ParamsInt("id")
	tenant, _, _ := teachingActor(c)
	ctx := c.UserContext()
	dir, _, err := packageDir(c)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 404, "Soal tidak ditemukan.")
	}
	if err != nil {
		return teachingError(c)
	}
	html, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		return utils.ErrorResponse(c, 404, "Berkas soal tidak ada di server. Unggah ulang soal ini.")
	}
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return teachingError(c)
	}
	defer tx.Rollback()
	if _, err := packageForReplacement(c, tx, id); err != nil {
		return packageChangeError(c, err)
	}
	current, err := storedKey(ctx, tx, id)
	if err != nil {
		return teachingError(c)
	}
	points := current.EssayPoints()
	for question, p := range in.Points {
		points[question] = p
	}
	key, err := ispring.ExtractAnswerKeyWith(html, points)
	if err != nil {
		return utils.ErrorResponse(c, 422, "Isi soal ini tidak bisa dibaca.")
	}
	saved := key.EssayPoints()
	for question := range in.Points {
		if saved[question] == 0 {
			return utils.ErrorResponse(c, 400, "Nilai soal ini sudah diatur di iSpring.")
		}
	}
	if err := service.SetPackageKey(ctx, tx, tenant, id, key); err != nil {
		log.Printf("[SOAL] essay points of package %d: %v", id, err)
		return teachingError(c)
	}
	if tx.Commit() != nil {
		return teachingError(c)
	}
	return utils.SuccessResponse(c, nil, "Nilai maksimal tersimpan.")
}

// getPackageImage serves one picture of a package. Only names inside the package's own
// picture folder are possible.
func getPackageImage(c *fiber.Ctx) error {
	name := c.Params("name")
	if !packageImageName.MatchString(name) {
		return utils.ErrorResponse(c, 404, "Gambar tidak ditemukan.")
	}
	kind := mime.TypeByExtension(filepath.Ext(name))
	switch kind {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp":
	default:
		return utils.ErrorResponse(c, 404, "Gambar tidak ditemukan.")
	}
	dir, _, err := packageDir(c)
	if err != nil {
		return utils.ErrorResponse(c, 404, "Gambar tidak ditemukan.")
	}
	f, info, err := soalpkg.OpenAsset(dir, filepath.Join("data", "images", name))
	if err != nil {
		return utils.ErrorResponse(c, 404, "Gambar tidak ditemukan.")
	}
	c.Set("Content-Type", kind)
	c.Set("Cache-Control", "private, max-age=3600")
	c.Set("X-Content-Type-Options", "nosniff")
	return c.SendStream(f, int(info.Size())) // fasthttp closes the file
}

type packageEvent struct {
	Action string `json:"action"` // upload, replace or share
	Role   string `json:"actor_role"`
	Name   string `json:"actor_name"`
	At     string `json:"at"`
	Class  string `json:"class_name,omitempty"`
}

// getPackageHistory lists uploads, replacements and added classes across all versions.
func getPackageHistory(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	ctx := c.UserContext()
	tenant, _, _ := teachingActor(c)
	id, _ := c.ParamsInt("id")
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return teachingError(c)
	}
	defer tx.Rollback()
	if _, err := readPackageAccess(c, tx, id); errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 404, "Soal tidak ditemukan.")
	} else if err != nil {
		return teachingError(c)
	}
	const actorName = `CASE ev.actor_role WHEN 'teacher' THEN (SELECT name FROM teacher_account WHERE id=ev.actor_id AND tenant_id=ev.tenant_id)
 ELSE (SELECT COALESCE(NULLIF(trim(full_name),''),username) FROM users WHERE id=ev.actor_id) END`
	rows, err := tx.QueryContext(ctx, `WITH RECURSIVE line(id) AS (SELECT ?1 UNION SELECT r.old_package_id FROM teaching_replacement r JOIN line ON r.new_package_id=line.id WHERE r.status='done')
 SELECT CASE ev.action WHEN 'assign' THEN 'share' ELSE 'upload' END,ev.actor_role,COALESCE(`+actorName+`,''),strftime('%Y-%m-%dT%H:%M:%SZ',ev.occurred_at) at,COALESCE(k.nama_kelas,'')
 FROM teaching_event ev LEFT JOIN teaching_assignment a ON a.id=ev.assignment_id LEFT JOIN kelas k ON k.id=a.class_id
 WHERE ev.tenant_id=?2 AND ev.package_id IN (SELECT id FROM line) AND ev.action IN ('upload','assign')
 UNION ALL SELECT 'replace',r.actor_role,r.actor_name,strftime('%Y-%m-%dT%H:%M:%SZ',r.finished_at),'' FROM teaching_replacement r
 WHERE r.tenant_id=?2 AND r.status='done' AND r.new_package_id IN (SELECT id FROM line)
 ORDER BY at DESC`, id, tenant)
	if err != nil {
		return teachingError(c)
	}
	defer rows.Close()
	out := []packageEvent{}
	for rows.Next() {
		var e packageEvent
		if err := rows.Scan(&e.Action, &e.Role, &e.Name, &e.At, &e.Class); err != nil {
			return teachingError(c)
		}
		out = append(out, e)
	}
	if rows.Err() != nil {
		return teachingError(c)
	}
	return utils.SuccessResponse(c, out, "Riwayat soal")
}

// addPackageClasses lets classes of the same subject, grade and semester use a package
// that already exists.
func addPackageClasses(c *fiber.Ctx) error {
	var in struct {
		AssignmentIDs []int `json:"assignment_ids"`
	}
	if c.BodyParser(&in) != nil || len(in.AssignmentIDs) == 0 {
		return utils.ErrorResponse(c, 400, "Pilih kelas yang ditambahkan.")
	}
	id, _ := c.ParamsInt("id")
	tenant, _, _ := teachingActor(c)
	ctx := c.UserContext()
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return teachingError(c)
	}
	defer tx.Rollback()
	owner, err := packageForChange(c, tx, id)
	if err != nil {
		return packageChangeError(c, err)
	}
	grants, err := teachingUploadGrants(ctx, tx, tenant, in.AssignmentIDs)
	if err == nil {
		// Every class already in the package must match, not just the maker's own.
		var mismatch bool
		first := grants[0]
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM teaching_package tp WHERE tp.package_id=?1
 AND (tp.subject_id<>?2 OR tp.academic_year<>?3 OR tp.semester<>?4 OR EXISTS(SELECT 1 FROM teaching_package_class pc JOIN kelas k ON k.id=pc.class_id
 WHERE pc.package_id=tp.package_id AND (?5='' OR upper(trim(COALESCE(k.tingkat,'')))<>?5))))`, id, first.SubjectID, first.AcademicYear, first.Semester, first.Grade).Scan(&mismatch)
		if err == nil && mismatch {
			err = errTeachingGrant
		}
	}
	if errors.Is(err, errTeachingGrant) {
		return utils.ErrorResponse(c, 403, "Pilih kelas dengan mata pelajaran, tingkat, dan semester yang sama.")
	}
	if err != nil {
		return teachingError(c)
	}
	for _, g := range classGrants(grants, owner) {
		res, err := tx.ExecContext(ctx, `INSERT INTO teaching_package_class(package_id,class_id,assignment_id) VALUES(?,?,?) ON CONFLICT DO NOTHING`, id, g.ClassID, g.ID)
		if err != nil {
			return teachingError(c)
		}
		if n, _ := res.RowsAffected(); n == 1 {
			if err := teachingEvent(ctx, tx, c, owner, "assign", g.ID, id, nil); err != nil {
				return teachingError(c)
			}
		}
	}
	if tx.Commit() != nil {
		return teachingError(c)
	}
	return utils.SuccessResponse(c, nil, "Kelas ditambahkan.")
}
