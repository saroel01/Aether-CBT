package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/api/middleware"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/models"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/utils"
)

const tryoutMaxParts = 20

// RegisterTryoutRoutes adds the tryout pages of the admin and the read-only ones of teachers.
func RegisterTryoutRoutes(r fiber.Router) {
	private := func(c *fiber.Ctx) error {
		c.Set("Cache-Control", "private, no-store")
		return c.Next()
	}
	a := r.Group("/admin/tryouts", middleware.RequireRoles("admin", "superadmin"), private)
	a.Get("", listTryouts)
	a.Post("", createTryout)
	a.Get("/options", tryoutOptions)
	a.Get("/:id", tryoutRecap)
	a.Put("/:id", updateTryout)
	a.Delete("/:id", deleteTryout)
	a.Post("/:id/token", rotateTryoutToken)
	a.Post("/:id/parts/:session/extend", extendTryoutPart)
	a.Post("/:id/parts/:session/start", startTryoutPart)
	a.Get("/:id/scores/xlsx", exportTryoutScores)
	a.Post("/:id/calculation", calculateTryout)
	a.Put("/:id/results", showTryoutResults)
	a.Get("/:id/results/pdf", tryoutResultSheets)

	e := r.Group("/admin/electives", middleware.RequireRoles("admin", "superadmin"), private)
	e.Get("", listElectives)
	e.Put("", saveElectives)
	e.Get("/xlsx", exportElectives)
	e.Post("/xlsx", importElectives)

	t := r.Group("/teacher/tryouts", middleware.RequireRoles("teacher"), private)
	t.Get("", listTryouts)
	t.Get("/:id", tryoutRecap)
	t.Get("/:id/scores/xlsx", exportTryoutScores)
	t.Get("/:id/results/pdf", tryoutResultSheets)
}

func tryoutError(c *fiber.Ctx, err error) error {
	var refusal *quizRefusal
	switch {
	case errors.As(err, &refusal):
		return utils.ErrorResponse(c, refusal.status, refusal.message)
	case errors.Is(err, sql.ErrNoRows):
		return utils.ErrorResponse(c, fiber.StatusNotFound, "Tryout tidak ditemukan.")
	}
	log.Printf("[TRYOUT] %v", err)
	return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Tryout belum dapat diproses. Coba lagi.")
}

type tryoutPart struct {
	SessionID   int       `json:"session_id"`
	SubjectID   int       `json:"subject_id"`
	Subject     string    `json:"subject"`
	PackageID   int       `json:"package_id"`
	PackageName string    `json:"package_name"`
	StartAt     time.Time `json:"start_at"`
	EndAt       time.Time `json:"end_at"`
	Minutes     int       `json:"minutes"`
	Elective    bool      `json:"elective"`
	State       string    `json:"state"` // upcoming, running or over
	Begun       bool      `json:"begun"` // over, running, or already opened by a student
	Submitted   int       `json:"submitted"`
	Expected    int       `json:"expected"`
	// What the committee can do with the part now.
	Extendable bool `json:"extendable,omitempty"`
	Startable  bool `json:"startable,omitempty"`
	quizScreen

	examID int
	opened bool
}

type tryoutClass struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type tryoutItem struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Token string `json:"token,omitempty"`
	// Sequential parts follow each other on one clock, with a pause in between.
	Sequential bool          `json:"sequential"`
	GapMinutes int           `json:"gap_minutes"`
	State      string        `json:"state"`
	Classes    []tryoutClass `json:"classes"`
	Parts      []tryoutPart  `json:"parts"`
}

// sessionTaker is who takes the session s through its classes.
const sessionTaker = `(EXISTS(SELECT 1 FROM exam_session_kelas sk WHERE sk.session_id=s.id AND sk.kelas_id=p.kelas_id)
 AND NOT EXISTS(SELECT 1 FROM exam_elective_out x WHERE x.session_id=s.id AND x.peserta_id=p.id))`

const sessionOpened = repository.SessionOpened

// readTryouts loads tryouts with their parts in the order they are held. id 0 reads all.
// A teacher sees the tryouts of the classes they teach.
func readTryouts(ctx context.Context, q queryer, tenant, teacher, id int) ([]tryoutItem, error) {
	rows, err := q.QueryContext(ctx, `SELECT t.id,t.nama,t.token,t.berurutan,t.jeda_menit FROM tryout t WHERE t.tenant_id=?1 AND t.deleted_at IS NULL AND (?2=0 OR t.id=?2)
 AND (?3=0 OR EXISTS(SELECT 1 FROM exam_session s JOIN exam_session_kelas sk ON sk.session_id=s.id
  WHERE s.tryout_id=t.id AND s.deleted_at IS NULL AND sk.kelas_id IN (SELECT a.class_id`+teachingAssignmentTables+`
   WHERE a.tenant_id=t.tenant_id AND a.teacher_id=?3 AND a.revoked_at IS NULL)))
 ORDER BY t.id DESC`, tenant, id, teacher)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []tryoutItem{}
	for rows.Next() {
		t := tryoutItem{Classes: []tryoutClass{}, Parts: []tryoutPart{}}
		if err := rows.Scan(&t.ID, &t.Name, &t.Token, &t.Sequential, &t.GapMinutes); err != nil {
			return nil, err
		}
		if teacher != 0 {
			t.Token = ""
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for i := range out {
		if err := readTryoutParts(ctx, q, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readTryoutParts(ctx context.Context, q queryer, t *tryoutItem) error {
	rows, err := q.QueryContext(ctx, `SELECT s.id,e.id,m.id,m.nama_mapel,COALESCE(k.id,0),COALESCE(k.nama,''),e.layar,e.layar_animasi,s.waktu_mulai,s.waktu_selesai,
 COALESCE(s.durasi_menit,e.durasi_menit),s.pilihan,
 CASE WHEN s.status='selesai' OR unixepoch(s.waktu_selesai)<=unixepoch('now') THEN 'over'
  WHEN unixepoch(s.waktu_mulai)<=unixepoch('now') THEN 'running' ELSE 'upcoming' END,
 `+sessionOpened+`,
 (SELECT count(DISTINCT h.peserta_id) FROM hasil_tes h WHERE h.tenant_id=s.tenant_id AND h.exam_session_id=s.id AND h.status='submitted'),
 (SELECT count(*) FROM peserta p WHERE p.tenant_id=s.tenant_id AND p.deleted_at IS NULL AND `+sessionTaker+`)
 FROM exam_session s JOIN exam e ON e.id=s.exam_id JOIN mapel m ON m.id=e.mapel_id LEFT JOIN soal_package k ON k.id=e.soal_package_id
 WHERE s.tryout_id=? AND s.deleted_at IS NULL ORDER BY s.waktu_mulai,s.id`, t.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	over := true
	t.State = "upcoming"
	for rows.Next() {
		var p tryoutPart
		if err := rows.Scan(&p.SessionID, &p.examID, &p.SubjectID, &p.Subject, &p.PackageID, &p.PackageName, &p.Screen, &p.Animate, &p.StartAt, &p.EndAt, &p.Minutes,
			&p.Elective, &p.State, &p.opened, &p.Submitted, &p.Expected); err != nil {
			return err
		}
		p.Begun = p.opened || p.State != "upcoming"
		over = over && p.State == "over"
		if p.State != "upcoming" {
			t.State = "running"
		}
		t.Parts = append(t.Parts, p)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	if over && len(t.Parts) > 0 {
		t.State = "over"
	}
	t.mark(time.Now())
	classes, err := q.QueryContext(ctx, `SELECT DISTINCT k.id,k.nama_kelas FROM exam_session s JOIN exam_session_kelas sk ON sk.session_id=s.id
 JOIN kelas k ON k.id=sk.kelas_id WHERE s.tryout_id=? AND s.deleted_at IS NULL`, t.ID)
	if err != nil {
		return err
	}
	defer classes.Close()
	for classes.Next() {
		var k tryoutClass
		if err := classes.Scan(&k.ID, &k.Name); err != nil {
			return err
		}
		t.Classes = append(t.Classes, k)
	}
	slices.SortFunc(t.Classes, func(a, b tryoutClass) int { return compareLabels(a.Name, b.Name) })
	return classes.Err()
}

// tryoutReader is the tenant and, for a teacher, whose classes limit what is shown.
func tryoutReader(c *fiber.Ctx) (tenant, teacher int) {
	tenant, actor, role := teachingActor(c)
	if role == "teacher" {
		return tenant, actor
	}
	return tenant, 0
}

func readTryout(ctx context.Context, q queryer, tenant, teacher, id int) (tryoutItem, error) {
	list, err := readTryouts(ctx, q, tenant, teacher, id)
	if err != nil {
		return tryoutItem{}, err
	}
	if id <= 0 || len(list) == 0 {
		return tryoutItem{}, sql.ErrNoRows
	}
	return list[0], nil
}

func listTryouts(c *fiber.Ctx) error {
	tenant, teacher := tryoutReader(c)
	list, err := readTryouts(c.UserContext(), db.DB, tenant, teacher, 0)
	if err != nil {
		return tryoutError(c, err)
	}
	return utils.SuccessResponse(c, list, "Tryout")
}

type tryoutPackage struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	// Set for questions a teacher uploaded: they belong to a subject and to classes.
	SubjectID int    `json:"subject_id,omitempty"`
	Teacher   string `json:"teacher,omitempty"`
	ClassIDs  []int  `json:"class_ids,omitempty"`
	Scored    bool   `json:"scored"`
	// Practice cannot be part of a tryout.
	Practice bool `json:"practice,omitempty"`
	// Neither can a test of ability, which has no score.
	Ability bool `json:"ability,omitempty"`
	// Set for a copy that was made for one section of a tryout.
	CopyOf int `json:"copy_of,omitempty"`
	// What iSpring says about the questions. A student may get only some of them.
	Questions  int `json:"questions"`
	PerStudent int `json:"questions_per_student,omitempty"`
	Minutes    int `json:"minutes,omitempty"`
	// Crafter tells that the student page of Aether Quiz Crafter can be used.
	Crafter bool `json:"crafter,omitempty"`
}

// tryoutOptions lists what a tryout can be made of.
func tryoutOptions(c *fiber.Ctx) error {
	tenant, _, _ := teachingActor(c)
	ctx := c.UserContext()
	out := struct {
		Classes  []tryoutClass   `json:"classes"`
		Subjects []tryoutClass   `json:"subjects"`
		Packages []tryoutPackage `json:"packages"`
	}{[]tryoutClass{}, []tryoutClass{}, []tryoutPackage{}}
	for _, list := range []struct {
		query string
		to    *[]tryoutClass
	}{
		{`SELECT id,nama_kelas FROM kelas WHERE tenant_id=? AND deleted_at IS NULL`, &out.Classes},
		{`SELECT id,nama_mapel FROM mapel WHERE tenant_id=? AND deleted_at IS NULL`, &out.Subjects},
	} {
		rows, err := db.DB.QueryContext(ctx, list.query, tenant)
		if err != nil {
			return tryoutError(c, err)
		}
		defer rows.Close()
		for rows.Next() {
			var item tryoutClass
			if err := rows.Scan(&item.ID, &item.Name); err != nil {
				return tryoutError(c, err)
			}
			*list.to = append(*list.to, item)
		}
		if err := rows.Err(); err != nil {
			return tryoutError(c, err)
		}
		slices.SortFunc(*list.to, func(a, b tryoutClass) int { return compareLabels(a.Name, b.Name) })
	}
	rows, err := db.DB.QueryContext(ctx, `SELECT p.id,p.nama,COALESCE(tp.subject_id,0),COALESCE(t.name,''),
 COALESCE((SELECT json_group_array(pc.class_id) FROM teaching_package_class pc WHERE pc.package_id=p.id),'[]'),
 p.answer_key_status NOT IN ('',?),`+packageQuestionCount+`,
 COALESCE(json_extract(p.grading_summary_json,'$.questions_per_student'),0),COALESCE(json_extract(p.grading_summary_json,'$.minutes'),0),
 CASE WHEN tp.package_id IS NULL THEN COALESCE(p.salinan_dari,0) ELSE 0 END,p.entry_path='quiz.json',`+practicePackage("p")+`,`+abilityPackage("p")+`
 FROM soal_package p LEFT JOIN teaching_package tp ON tp.package_id=p.id LEFT JOIN teacher_account t ON t.id=tp.teacher_id
 WHERE p.tenant_id=? AND p.deleted_at IS NULL AND NOT `+packageReplaced+` AND NOT `+packageTransfer+` ORDER BY p.id DESC`, ispring.AnswerKeyNone, tenant)
	if err != nil {
		return tryoutError(c, err)
	}
	defer rows.Close()
	for rows.Next() {
		var p tryoutPackage
		var classes string
		if err := rows.Scan(&p.ID, &p.Name, &p.SubjectID, &p.Teacher, &classes, &p.Scored, &p.Questions, &p.PerStudent, &p.Minutes, &p.CopyOf, &p.Crafter, &p.Practice, &p.Ability); err != nil {
			return tryoutError(c, err)
		}
		if err := json.Unmarshal([]byte(classes), &p.ClassIDs); err != nil {
			return tryoutError(c, err)
		}
		out.Packages = append(out.Packages, p)
	}
	if err := rows.Err(); err != nil {
		return tryoutError(c, err)
	}
	return utils.SuccessResponse(c, out, "Pilihan tryout")
}

type tryoutPartInput struct {
	SessionID int `json:"session_id"`
	SubjectID int `json:"subject_id"`
	// Instead of an id, for a subject that may not exist yet.
	SubjectName string `json:"subject_name"`
	PackageID   int    `json:"package_id"`
	StartAt     string `json:"start_at"`
	Minutes     int    `json:"minutes"`
	Elective    bool   `json:"elective"`
	quizScreen

	start, end time.Time
	subject    string
	fixed      bool // Under way or over: start and end stay as they are.
	copied     *packageCopy
}

type tryoutInput struct {
	Name     string            `json:"name"`
	ClassIDs []int             `json:"class_ids"`
	Parts    []tryoutPartInput `json:"parts"`
	// For parts that follow each other. Their own start times are ignored then.
	Sequential bool   `json:"sequential"`
	StartAt    string `json:"start_at"`
	GapMinutes int    `json:"gap_minutes"`
}

// check validates everything that does not depend on parts already begun.
func (in *tryoutInput) check(ctx context.Context, tenant int) error {
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	slices.Sort(in.ClassIDs)
	in.ClassIDs = slices.Compact(in.ClassIDs)
	switch {
	case in.Name == "" || len([]rune(in.Name)) > 80:
		return quizRefuse("Isi nama tryout, paling panjang 80 huruf.")
	case len(in.ClassIDs) == 0:
		return quizRefuse("Pilih minimal satu kelas.")
	case len(in.Parts) == 0:
		return quizRefuse("Tambahkan minimal satu mapel.")
	case len(in.Parts) > tryoutMaxParts:
		return quizRefuse(fmt.Sprintf("Satu tryout paling banyak %d mapel.", tryoutMaxParts))
	}
	classes, err := json.Marshal(in.ClassIDs)
	if err != nil {
		return err
	}
	var known int
	if err := db.DB.QueryRowContext(ctx, `SELECT count(*) FROM kelas WHERE tenant_id=? AND deleted_at IS NULL AND id IN (SELECT value FROM json_each(?))`,
		tenant, string(classes)).Scan(&known); err != nil {
		return err
	}
	if known != len(in.ClassIDs) {
		return quizRefuse("Ada kelas yang sudah tidak tersedia. Muat ulang halamannya.")
	}
	seen := map[string]bool{}
	for i := range in.Parts {
		p := &in.Parts[i]
		if err := p.findSubject(ctx, db.DB, tenant, i+1); err != nil {
			return err
		}
		key := strings.ToLower(p.subject)
		if seen[key] {
			return quizRefuse(p.subject + " tertulis dua kali.")
		}
		seen[key] = true
		if p.fixed {
			continue
		}
		if p.Minutes < 5 || p.Minutes > quizMaxMinutes {
			return quizRefuse(fmt.Sprintf("Lama %s diisi antara 5 dan %d menit.", p.subject, quizMaxMinutes))
		}
		if in.Sequential {
			continue
		}
		if p.start, err = time.Parse(time.RFC3339, p.StartAt); err != nil {
			return quizRefuse("Isi tanggal dan jam mulai " + p.subject + ".")
		}
		p.start = p.start.UTC().Truncate(time.Second)
		p.end = p.start.Add(time.Duration(p.Minutes)*time.Minute + quizEntrySlack)
	}
	if in.Sequential {
		return in.line(time.Now())
	}
	in.GapMinutes = 1
	return in.checkOverlap()
}

// checkOverlap keeps every student in one exam at a time. Electives may share an hour, as
// long as nobody chose both; that is checked with the choices themselves.
func (in *tryoutInput) checkOverlap() error {
	for i := range in.Parts {
		for j := range in.Parts[:i] {
			a, b := &in.Parts[i], &in.Parts[j]
			if a.start.Before(b.end) && b.start.Before(a.end) && !(a.Elective && b.Elective) {
				return quizRefuse(fmt.Sprintf("Waktu %s dan %s berimpit. Beri jarak minimal %d menit setelah waktu mengerjakan.", b.subject, a.subject, int(quizEntrySlack.Minutes())))
			}
		}
	}
	return nil
}

// checkPackage makes sure the questions fit the subject and every class.
func (p *tryoutPartInput) checkPackage(ctx context.Context, tx *sql.Tx, tenant int, classes []int) error {
	otherSubject, otherClass, err := p.packageFit(ctx, tx, tenant, classes)
	switch {
	case err != nil:
		return err
	case otherSubject:
		return quizRefuse("Soal yang dipilih untuk " + p.subject + " milik mapel lain.")
	case otherClass:
		return quizRefuse("Soal " + p.subject + " belum dipakai untuk semua kelas tryout ini. Tambahkan kelasnya di menu Tugas mengajar.")
	}
	return nil
}

// packageFit refuses questions nobody can use now, and tells whether they belong to
// another subject or miss one of the classes.
func (p *tryoutPartInput) packageFit(ctx context.Context, q queryer, tenant int, classes []int) (otherSubject, otherClass bool, err error) {
	ids, err := json.Marshal(classes)
	if err != nil {
		return
	}
	var keyStatus string
	var replaced, transferring, practice, ability bool
	err = q.QueryRowContext(ctx, `SELECT p.answer_key_status,`+practicePackage("p")+`,`+abilityPackage("p")+`,`+packageReplaced+`,`+packageTransfer+`,
 EXISTS(SELECT 1 FROM teaching_package tp WHERE tp.package_id=p.id AND tp.subject_id<>?),
 EXISTS(SELECT 1 FROM teaching_package tp JOIN json_each(?) x WHERE tp.package_id=p.id
  AND NOT EXISTS(SELECT 1 FROM teaching_package_class pc WHERE pc.package_id=tp.package_id AND pc.class_id=x.value))
 FROM soal_package p WHERE p.id=? AND p.tenant_id=? AND p.deleted_at IS NULL`, p.SubjectID, string(ids), p.PackageID, tenant).
		Scan(&keyStatus, &practice, &ability, &replaced, &transferring, &otherSubject, &otherClass)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		err = quizRefuse("Pilih soal untuk " + p.subject + ".")
	case err != nil:
	case replaced:
		err = quizRefuse("Soal " + p.subject + " sudah diganti. Pakai soal penggantinya.")
	case transferring:
		err = quizRefuse("Soal " + p.subject + " sedang dipakai ujian di server lain.")
	case practice:
		err = quizRefuse("Soal " + p.subject + " adalah kuis latihan yang dikerjakan satu per satu, jadi tidak bisa dipakai untuk tryout.")
	case ability:
		err = quizRefuse("Soal " + p.subject + " adalah tes kemampuan yang tidak memakai nilai, jadi tidak bisa dipakai untuk tryout.")
	case keyStatus == "" || keyStatus == ispring.AnswerKeyNone:
		err = quizRefuse("Soal " + p.subject + " belum punya nilai. Isi nilai maksimal soal esainya lebih dulu.")
	}
	return
}

func insertTryoutPart(ctx context.Context, tx *sql.Tx, tenant, tryout int, name, token string, classes []int, p *tryoutPartInput) error {
	if p.start.Before(time.Now().Add(-5 * time.Minute)) {
		return quizRefuse("Jam mulai " + p.subject + " sudah lewat.")
	}
	if p.start.After(time.Now().Add(quizMaxAhead)) {
		return quizRefuse("Tanggal " + p.subject + " terlalu jauh.")
	}
	if err := p.checkPackage(ctx, tx, tenant, classes); err != nil {
		return err
	}
	var exam, session int
	// Without a passing grade: a tryout is for practice, nobody passes or fails it.
	if err := tx.QueryRowContext(ctx, `INSERT INTO exam(tenant_id,mapel_id,soal_package_id,durasi_menit,kkm,nama,jenis,layar,layar_animasi) VALUES(?,?,?,?,0,?,?,?,?) RETURNING id`,
		tenant, p.SubjectID, p.PackageID, p.Minutes, name+" "+p.subject, models.ExamKindTryout, p.stored().Layar, p.stored().Animasi).Scan(&exam); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `INSERT INTO exam_session(tenant_id,exam_id,waktu_mulai,waktu_selesai,token,status,durasi_menit,tryout_id,pilihan)
 VALUES(?,?,?,?,?,?,?,?,?) RETURNING id`, tenant, exam, p.start.Format(sqliteTime), p.end.Format(sqliteTime), token,
		models.SessionStatusTerjadwal, p.Minutes, tryout, p.Elective).Scan(&session); err != nil {
		return err
	}
	return linkTryoutClasses(ctx, tx, session, classes)
}

func linkTryoutClasses(ctx context.Context, tx *sql.Tx, session int, classes []int) error {
	for _, class := range classes {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO exam_session_kelas(session_id,kelas_id) VALUES(?,?)`, session, class); err != nil {
			return err
		}
	}
	return nil
}

// syncElectives copies the choices of the students into the parts that are not over yet.
// Someone who already opened a part stays in it.
func syncElectives(ctx context.Context, tx *sql.Tx, tenant int) error {
	const open = `s.tenant_id=? AND s.pilihan=1 AND s.deleted_at IS NULL AND s.status<>'selesai' AND unixepoch(s.waktu_selesai)>unixepoch('now')`
	if _, err := tx.ExecContext(ctx, `DELETE FROM exam_session_pilihan AS c WHERE EXISTS(SELECT 1 FROM exam_session s JOIN exam e ON e.id=s.exam_id
  JOIN peserta p ON p.id=c.peserta_id WHERE s.id=c.session_id AND `+open+`
  AND (NOT EXISTS(SELECT 1 FROM peserta_mapel_pilihan w WHERE w.peserta_id=c.peserta_id AND w.mapel_id=e.mapel_id)
   OR NOT EXISTS(SELECT 1 FROM exam_session_kelas sk WHERE sk.session_id=s.id AND sk.kelas_id=p.kelas_id)))
 AND NOT EXISTS(SELECT 1 FROM cek_login l WHERE l.session_id=c.session_id AND l.peserta_id=c.peserta_id)
 AND NOT EXISTS(SELECT 1 FROM submission_intake l WHERE l.session_id=c.session_id AND l.peserta_id=c.peserta_id)
 AND NOT EXISTS(SELECT 1 FROM hasil_tes l WHERE l.exam_session_id=c.session_id AND l.peserta_id=c.peserta_id)`, tenant); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO exam_session_pilihan(session_id,peserta_id)
 SELECT s.id,p.id FROM exam_session s JOIN exam e ON e.id=s.exam_id JOIN exam_session_kelas sk ON sk.session_id=s.id
 JOIN peserta p ON p.kelas_id=sk.kelas_id AND p.deleted_at IS NULL
 JOIN peserta_mapel_pilihan w ON w.peserta_id=p.id AND w.mapel_id=e.mapel_id WHERE `+open, tenant)
	if err != nil {
		return err
	}
	return electiveClash(ctx, tx, tenant)
}

// electiveClash refuses to seat one student in two electives at the same hour.
func electiveClash(ctx context.Context, tx *sql.Tx, tenant int) error {
	var student, first, second, tryout string
	err := tx.QueryRowContext(ctx, `SELECT p.nama_peserta,ma.nama_mapel,mb.nama_mapel,t.nama FROM exam_session a
 JOIN exam_session b ON b.tryout_id=a.tryout_id AND b.id>a.id AND b.pilihan=1 AND b.deleted_at IS NULL
  AND unixepoch(b.waktu_mulai)<unixepoch(a.waktu_selesai) AND unixepoch(a.waktu_mulai)<unixepoch(b.waktu_selesai)
 JOIN exam_session_pilihan ca ON ca.session_id=a.id JOIN exam_session_pilihan cb ON cb.session_id=b.id AND cb.peserta_id=ca.peserta_id
 JOIN peserta p ON p.id=ca.peserta_id JOIN tryout t ON t.id=a.tryout_id
 JOIN exam ea ON ea.id=a.exam_id JOIN mapel ma ON ma.id=ea.mapel_id JOIN exam eb ON eb.id=b.exam_id JOIN mapel mb ON mb.id=eb.mapel_id
 WHERE a.tenant_id=? AND a.pilihan=1 AND a.deleted_at IS NULL AND unixepoch(b.waktu_selesai)>unixepoch('now') AND unixepoch(a.waktu_selesai)>unixepoch('now')
 ORDER BY p.nama_peserta LIMIT 1`, tenant).Scan(&student, &first, &second, &tryout)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return quizRefuse(fmt.Sprintf("%s memilih %s dan %s, padahal keduanya di jam yang sama pada %s. Pisahkan jamnya.", student, first, second, tryout))
}

func createTryout(c *fiber.Ctx) error {
	var in tryoutInput
	if c.BodyParser(&in) != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Periksa kembali isian tryout.")
	}
	tenant, _, _ := teachingActor(c)
	ctx := c.UserContext()
	if err := in.check(ctx, tenant); err != nil {
		return tryoutError(c, err)
	}
	defer in.discardCopies()
	if err := in.copyPackages(ctx, tenant); err != nil {
		return tryoutError(c, err)
	}
	start, end := in.span()
	id, err := saveQuiz(ctx, tenant, func(tx *sql.Tx, token string) (int, error) {
		if err := in.createSubjects(ctx, tx, tenant); err != nil {
			return 0, err
		}
		if err := in.insertCopies(ctx, tx); err != nil {
			return 0, err
		}
		var id int
		if err := tx.QueryRowContext(ctx, `INSERT INTO tryout(tenant_id,nama,token,berurutan,jeda_menit) VALUES(?,?,?,?,?) RETURNING id`,
			tenant, in.Name, token, in.Sequential, in.GapMinutes).Scan(&id); err != nil {
			return 0, err
		}
		for i := range in.Parts {
			if err := insertTryoutPart(ctx, tx, tenant, id, in.Name, token, in.ClassIDs, &in.Parts[i]); err != nil {
				return 0, err
			}
		}
		return id, syncElectives(ctx, tx, tenant)
	}, start, end)
	if err != nil {
		return tryoutError(c, err)
	}
	in.keepCopies()
	return utils.SuccessResponse(c, fiber.Map{"id": id}, "Tryout dibuat.")
}

func (in *tryoutInput) span() (start, end time.Time) {
	for i, p := range in.Parts {
		if i == 0 || p.start.Before(start) {
			start = p.start
		}
		if p.end.After(end) {
			end = p.end
		}
	}
	return start, end
}

// tokenTaken tells whether an exam outside the tryout uses its token at that time.
func tokenTaken(ctx context.Context, tx *sql.Tx, tenant, tryout int, token string, start, end time.Time) (taken bool, err error) {
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM exam_session WHERE tenant_id=? AND token=? AND deleted_at IS NULL AND COALESCE(tryout_id,0)<>?
 AND unixepoch(waktu_mulai)<? AND unixepoch(waktu_selesai)>?)`, tenant, token, tryout, end.Unix(), start.Unix()).Scan(&taken)
	return
}

// updateTryout brings the tryout to the given state. Parts that have begun stay as they are.
func updateTryout(c *fiber.Ctx) error {
	id, _ := c.ParamsInt("id")
	var in tryoutInput
	if c.BodyParser(&in) != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Periksa kembali isian tryout.")
	}
	tenant, _, _ := teachingActor(c)
	ctx := c.UserContext()
	defer in.discardCopies()
	if err := in.copyPackages(ctx, tenant); err != nil {
		return tryoutError(c, err)
	}
	err := changeTryout(ctx, tenant, id, func(tx *sql.Tx, old tryoutItem) error {
		current := map[int]tryoutPart{}
		for _, p := range old.Parts {
			current[p.SessionID] = p
		}
		kept := map[int]bool{}
		begun := slices.ContainsFunc(old.Parts, func(p tryoutPart) bool { return p.Begun })
		if begun && in.Sequential != old.Sequential {
			return &quizRefusal{fiber.StatusConflict, "Tryout ini sudah dimulai, jadi bentuknya tidak bisa diubah."}
		}
		for i := range in.Parts { // A part under way ignores what the form says about it.
			p := &in.Parts[i]
			if was, ok := current[p.SessionID]; ok && was.Begun {
				p.SubjectID, p.PackageID, p.Minutes, p.Elective = was.SubjectID, was.PackageID, was.Minutes, was.Elective
				p.start, p.end, p.fixed = was.StartAt, was.EndAt, true // It may have been given extra time.
			}
		}
		if err := in.check(ctx, tenant); err != nil {
			return err
		}
		if err := in.createSubjects(ctx, tx, tenant); err != nil {
			return err
		}
		if err := in.insertCopies(ctx, tx); err != nil {
			return err
		}
		start, end := in.span()
		if taken, err := tokenTaken(ctx, tx, tenant, id, old.Token, start, end); err != nil {
			return err
		} else if taken {
			return &quizRefusal{fiber.StatusConflict, "Token tryout ini dipakai jadwal lain di tanggal itu. Ganti tokennya lebih dulu."}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE tryout SET nama=?,berurutan=?,jeda_menit=?,updated_at=CURRENT_TIMESTAMP WHERE id=?`, in.Name, in.Sequential, in.GapMinutes, id); err != nil {
			return err
		}
		for i := range in.Parts {
			p := &in.Parts[i]
			was, ok := current[p.SessionID]
			if !ok || kept[p.SessionID] {
				if err := insertTryoutPart(ctx, tx, tenant, id, in.Name, old.Token, in.ClassIDs, p); err != nil {
					return err
				}
				continue
			}
			if was.SubjectID != p.SubjectID || was.PackageID != p.PackageID {
				if err := insertTryoutPart(ctx, tx, tenant, id, in.Name, old.Token, in.ClassIDs, p); err != nil {
					return err
				}
				continue // The old one is removed below.
			}
			kept[p.SessionID] = true
			if _, err := tx.ExecContext(ctx, `UPDATE exam SET nama=?,updated_at=CURRENT_TIMESTAMP WHERE id=?`, in.Name+" "+p.subject, was.examID); err != nil {
				return err
			}
			if err := updateTryoutPart(ctx, tx, tenant, was, p, old.Classes, in.ClassIDs); err != nil {
				return err
			}
		}
		for _, p := range old.Parts {
			if kept[p.SessionID] {
				continue
			}
			if p.Begun {
				return quizRefuse(p.Subject + " sudah dimulai, jadi tidak bisa dihapus.")
			}
			if err := dropTryoutPart(ctx, tx, p.SessionID); err != nil {
				return err
			}
		}
		return syncElectives(ctx, tx, tenant)
	})
	if err != nil {
		return tryoutError(c, err)
	}
	in.keepCopies()
	return utils.SuccessResponse(c, fiber.Map{"id": id}, "Perubahan disimpan.")
}

func updateTryoutPart(ctx context.Context, tx *sql.Tx, tenant int, was tryoutPart, p *tryoutPartInput, old []tryoutClass, classes []int) error {
	for _, k := range old {
		if slices.Contains(classes, k.ID) {
			continue
		}
		if was.Begun {
			return quizRefuse("Kelas " + k.Name + " tidak bisa dilepas karena " + was.Subject + " sudah dimulai.")
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM exam_session_kelas WHERE session_id=? AND kelas_id=?`, was.SessionID, k.ID); err != nil {
			return err
		}
	}
	if was.State != "over" { // A class added later never owes a subject that is over.
		if len(classes) > len(old) || !was.Begun {
			if err := p.checkPackage(ctx, tx, tenant, classes); err != nil {
				return err
			}
		}
		if err := linkTryoutClasses(ctx, tx, was.SessionID, classes); err != nil {
			return err
		}
	}
	if was.Begun {
		return nil
	}
	if !p.start.Equal(was.StartAt) && p.start.Before(time.Now().Add(-5*time.Minute)) {
		return quizRefuse("Jam mulai " + p.subject + " sudah lewat.")
	}
	if p.start.After(time.Now().Add(quizMaxAhead)) {
		return quizRefuse("Tanggal " + p.subject + " terlalu jauh.")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE exam SET durasi_menit=?,layar=?,layar_animasi=? WHERE id=?`, p.Minutes, p.stored().Layar, p.stored().Animasi, was.examID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE exam_session SET waktu_mulai=?,waktu_selesai=?,durasi_menit=?,pilihan=?,updated_at=CURRENT_TIMESTAMP WHERE id=?`,
		p.start.Format(sqliteTime), p.end.Format(sqliteTime), p.Minutes, p.Elective, was.SessionID)
	return err
}

func dropTryoutPart(ctx context.Context, tx *sql.Tx, session int) error {
	_, err := tx.ExecContext(ctx, `UPDATE exam_session SET deleted_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP WHERE id=?`, session)
	return err
}

// changeTryout runs change on the current tryout while nobody else writes.
func changeTryout(ctx context.Context, tenant, id int, change func(*sql.Tx, tryoutItem) error) error {
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE tryout SET id=id WHERE id=-1`); err != nil {
		return err
	}
	old, err := readTryout(ctx, tx, tenant, 0, id)
	if err != nil {
		return err
	}
	if err := change(tx, old); err != nil {
		return err
	}
	return tx.Commit()
}

func deleteTryout(c *fiber.Ctx) error {
	id, _ := c.ParamsInt("id")
	tenant, _, _ := teachingActor(c)
	ctx := c.UserContext()
	err := changeTryout(ctx, tenant, id, func(tx *sql.Tx, old tryoutItem) error {
		for _, p := range old.Parts {
			var opened bool
			if err := tx.QueryRowContext(ctx, `SELECT `+sessionOpened+` FROM exam_session s WHERE s.id=?`, p.SessionID).Scan(&opened); err != nil {
				return err
			}
			if opened {
				return &quizRefusal{fiber.StatusConflict, "Sudah ada siswa yang mengerjakan tryout ini, jadi tidak bisa dihapus."}
			}
			if err := dropTryoutPart(ctx, tx, p.SessionID); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `UPDATE tryout SET deleted_at=CURRENT_TIMESTAMP WHERE id=?`, id)
		return err
	})
	if err != nil {
		return tryoutError(c, err)
	}
	return utils.SuccessResponse(c, nil, "Tryout dihapus.")
}

func rotateTryoutToken(c *fiber.Ctx) error {
	id, _ := c.ParamsInt("id")
	tenant, _, _ := teachingActor(c)
	token, err := newTryoutToken(c.UserContext(), tenant, id)
	if err != nil {
		return tryoutError(c, err)
	}
	return utils.SuccessResponse(c, fiber.Map{"token": token}, "Token diganti.")
}

func newTryoutToken(ctx context.Context, tenant, id int) (token string, err error) {
	err = changeTryout(ctx, tenant, id, func(tx *sql.Tx, old tryoutItem) error {
		if len(old.Parts) == 0 {
			return quizRefuse("Tryout ini belum punya mapel.")
		}
		start, end := old.Parts[0].StartAt, old.Parts[0].EndAt
		for _, p := range old.Parts {
			if p.EndAt.After(end) {
				end = p.EndAt
			}
		}
		for range 20 {
			var err error
			if token, err = utils.GenerateExamToken(6, "mixed"); err != nil {
				return err
			}
			taken, err := tokenTaken(ctx, tx, tenant, id, token, start, end)
			if err != nil {
				return err
			}
			if taken || token == old.Token {
				continue
			}
			if _, err := tx.ExecContext(ctx, `UPDATE tryout SET token=?,updated_at=CURRENT_TIMESTAMP WHERE id=?`, token, id); err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, `UPDATE exam_session SET token=?,updated_at=CURRENT_TIMESTAMP WHERE tryout_id=? AND deleted_at IS NULL`, token, id)
			return err
		}
		return errors.New("no free exam token")
	})
	return token, err
}

func extendTryoutPart(c *fiber.Ctx) error {
	id, _ := c.ParamsInt("id")
	session, _ := c.ParamsInt("session")
	var in struct {
		Minutes int `json:"minutes"`
	}
	if c.BodyParser(&in) != nil || in.Minutes < 1 || in.Minutes > quizMaxExtra {
		return tryoutError(c, quizRefuse(fmt.Sprintf("Tambahan waktu diisi antara 1 dan %d menit.", quizMaxExtra)))
	}
	tenant, _, _ := teachingActor(c)
	ctx := c.UserContext()
	err := changeTryout(ctx, tenant, id, func(tx *sql.Tx, old tryoutItem) error {
		at := slices.IndexFunc(old.Parts, func(p tryoutPart) bool { return p.SessionID == session })
		if at < 0 {
			return sql.ErrNoRows
		}
		if old.Sequential {
			return extendSequence(ctx, tx, tenant, old, at, in.Minutes)
		}
		part := old.Parts[at]
		if part.State != "running" {
			return &quizRefusal{fiber.StatusConflict, "Waktu hanya bisa ditambah saat mapelnya sedang berjalan."}
		}
		end := part.EndAt.Add(time.Duration(in.Minutes) * time.Minute)
		for _, p := range old.Parts {
			if p.State == "upcoming" && !(p.Elective && part.Elective) && p.StartAt.Before(end) {
				return &quizRefusal{fiber.StatusConflict, p.Subject + " dimulai sebelum tambahan waktu ini selesai. Undurkan dulu jam mulainya."}
			}
		}
		if err := refuseTakenToken(ctx, tx, tenant, old, part.StartAt, end); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE exam_session SET waktu_selesai=?,durasi_menit=min(1440,?),updated_at=CURRENT_TIMESTAMP WHERE id=?`,
			end.UTC().Format(sqliteTime), part.Minutes+in.Minutes, session); err != nil {
			return err
		}
		return electiveClash(ctx, tx, tenant)
	})
	if err != nil {
		return tryoutError(c, err)
	}
	return utils.SuccessResponse(c, nil, fmt.Sprintf("Waktu ditambah %d menit.", in.Minutes))
}
