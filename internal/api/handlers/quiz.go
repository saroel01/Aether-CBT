package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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

const (
	quizMakeup   = "susulan"
	quizRemedial = "remedial"

	// A class never presses Start at the same moment. Entry stays open this long, so that a
	// student who starts a little late still gets the full working time.
	quizEntrySlack = 10 * time.Minute
	// Answers may still arrive this long after the end (submission.gracePeriod).
	lateAnswers    = 5 * time.Minute
	quizMaxMinutes = 300
	quizMaxExtra   = 60
	quizMaxAhead   = 180 * 24 * time.Hour
)

// quizRefusal is a reason the teacher can act on.
type quizRefusal struct {
	status  int
	message string
}

func (e *quizRefusal) Error() string { return e.message }

func quizRefuse(message string) error { return &quizRefusal{fiber.StatusUnprocessableEntity, message} }

func quizError(c *fiber.Ctx, err error) error {
	var refusal *quizRefusal
	switch {
	case errors.As(err, &refusal):
		return utils.ErrorResponse(c, refusal.status, refusal.message)
	case errors.Is(err, sql.ErrNoRows):
		return utils.ErrorResponse(c, fiber.StatusNotFound, "Ulangan tidak ditemukan.")
	}
	if handled, response := teachingScheduleError(c, err); handled {
		return response
	}
	return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Ulangan belum dapat diproses. Coba lagi.")
}

// RegisterQuizRoutes lets teachers hold quizzes for their own classes without an admin.
func RegisterQuizRoutes(r fiber.Router) {
	q := r.Group("/teacher/quizzes", middleware.RequireRoles("teacher"), func(c *fiber.Ctx) error {
		c.Set("Cache-Control", "private, no-store")
		return c.Next()
	})
	q.Get("", listQuizzes)
	q.Post("", createQuiz)
	q.Post("/clashes", quizClashes)
	q.Get("/reserved", quizReserved)
	q.Get("/:id", quizOwner, getQuiz)
	q.Put("/:id", quizOwner, renameQuiz)
	q.Delete("/:id", quizOwner, cancelQuiz)
	q.Post("/:id/extend", quizOwner, extendQuiz)
	q.Post("/:id/end", quizOwner, endQuiz)
	q.Post("/:id/follow-ups", quizOwner, createQuizFollowUp)
	q.Get("/:id/scores/xlsx", quizOwner, exportQuizScores)
	q.Get("/:id/scores/lembar", quizOwner, exportQuizSheets)

	// The same help for students as a room supervisor gives.
	q.Post("/:id/supervision/reset", quizOwner, ResetStudentSession)
	q.Post("/:id/supervision/unlock", quizOwner, UnlockStudentSession)
	q.Post("/:id/supervision/transfer-device", quizOwner, TransferStudentDevice)
	q.Post("/:id/supervision/force-submit", quizOwner, ForceSubmitStudentSession)
	q.Get("/:id/supervision/submission-failures", quizOwner, GetSubmissionFailures)
	q.Get("/:id/supervision/submission-reviews", quizOwner, ListSubmissionReviews)
	q.Post("/:id/supervision/submission-reviews/:receipt_id/decision", quizOwner, DecideSubmissionReview)
}

// quizOwner admits only the teacher who holds the quiz.
func quizOwner(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Ulangan tidak valid.")
	}
	tenant, actor, _ := teachingActor(c)
	quiz, err := readQuiz(c.UserContext(), tenant, actor, id)
	if err != nil {
		return quizError(c, err)
	}
	c.Locals("quiz", quiz)
	c.Locals("session_id", id)
	return c.Next()
}

type quizItem struct {
	ID          int       `json:"id"`
	RootID      int       `json:"root_id"`
	Kind        string    `json:"kind,omitempty"` // susulan or remedial for a follow-up
	Name        string    `json:"name"`
	Label       string    `json:"label"` // names a follow-up among its siblings
	Subject     string    `json:"subject"`
	SubjectID   int       `json:"subject_id"`
	PackageID   int       `json:"package_id"`
	PackageName string    `json:"package_name"`
	KKM         float64   `json:"kkm"`
	Classes     []string  `json:"classes"`
	StartAt     time.Time `json:"start_at"`
	EndAt       time.Time `json:"end_at"`
	Minutes     int       `json:"minutes"`
	Token       string    `json:"token"`
	State       string    `json:"state"` // upcoming, running or over
	Submitted   int       `json:"submitted"`
	Expected    int       `json:"expected"`

	quizScreen
	// Crafter tells that the questions can use the student page of Aether Quiz Crafter, and
	// ScreenLocked that a student already opened the quiz or a follow-up of it.
	Crafter      bool `json:"crafter,omitempty"`
	ScreenLocked bool `json:"screen_locked,omitempty"`
	// Practice comes question by question; its results only are scores when Counted.
	Practice bool `json:"practice,omitempty"`
	Counted  bool `json:"counted,omitempty"`
	// Ability tells how far a student can go: no score, no passing grade, no remedial.
	Ability bool `json:"ability,omitempty"`

	examID int
}

// quizScreen is what students see: "crafter" or the screen of this application.
type quizScreen struct {
	Screen  string `json:"screen,omitempty"`
	Animate bool   `json:"animate,omitempty"`
}

func (s quizScreen) stored() models.ExamScreen {
	return models.ExamScreen{Layar: s.Screen, Animasi: s.Animate}.Clean()
}

// practicePackage tells whether the questions of soal_package p are practice that is given
// question by question.
func practicePackage(p string) string {
	return `COALESCE(json_extract(NULLIF(` + p + `.grading_summary_json,''),'$.steps'),0)`
}

// abilityPackage tells whether the questions of soal_package p are a test of ability, whose
// results say how far a student can go.
func abilityPackage(p string) string {
	return `COALESCE(json_type(NULLIF(` + p + `.grading_summary_json,''),'$.ability') IS 'object',0)`
}

// kindPractice stands for practice whose results are not scores, next to the kinds of exam.
const kindPractice = "latihan"

// kindAbility stands for a test of ability, whose results are levels and never scores.
const kindAbility = "kemampuan"

// abilityOnly tells whether a result of exam e with the questions pkg is of a test of ability.
func abilityOnly(e, pkg string) string {
	return `EXISTS(SELECT 1 FROM soal_package jp WHERE jp.id=COALESCE(` + pkg + `,` + e + `.soal_package_id) AND ` + abilityPackage("jp") + `)`
}

// abilityResult tells the same of result ht, also without an exam.
var abilityResult = `EXISTS(SELECT 1 FROM soal_package jp WHERE jp.id=COALESCE(ht.analysis_package_id,(SELECT je.soal_package_id FROM exam_session js JOIN exam je ON je.id=js.exam_id WHERE js.id=ht.exam_session_id)) AND ` + abilityPackage("jp") + `)`

// practiceOnly tells whether a result of exam e with the questions pkg is practice that stays out
// of the scores. The questions are those that were answered: an exam can get others later.
func practiceOnly(e, pkg string) string {
	return `(` + e + `.masuk_nilai=0 AND EXISTS(SELECT 1 FROM soal_package jp WHERE jp.id=COALESCE(` + pkg + `,` + e + `.soal_package_id) AND ` + practicePackage("jp") + `))`
}

// practiceResult tells the same of result ht.
var practiceResult = `EXISTS(SELECT 1 FROM exam_session js JOIN exam je ON je.id=js.exam_id WHERE js.id=ht.exam_session_id AND ` + practiceOnly("je", "ht.analysis_package_id") + `)`

// examKind is the kind of exam e that result r belongs to.
func examKind(r string) string {
	return `CASE WHEN ` + abilityOnly("e", r+".analysis_package_id") + ` THEN '` + kindAbility + `' WHEN ` + practiceOnly("e", r+".analysis_package_id") + ` THEN '` + kindPractice + `' ELSE COALESCE(e.jenis,'') END`
}

// quizRoster is who may take the quiz s: its classes, or the students named for a follow-up.
const quizRoster = `(EXISTS(SELECT 1 FROM exam_session_kelas sk WHERE sk.session_id=s.id AND sk.kelas_id=p.kelas_id)
 OR EXISTS(SELECT 1 FROM exam_session_peserta sp WHERE sp.session_id=s.id AND sp.peserta_id=p.id))`

var quizQuery = `SELECT s.id,COALESCE(s.asal_id,s.id),COALESCE(s.tindak,''),COALESCE(NULLIF(trim(e.nama),''),m.nama_mapel),COALESCE(s.nama,''),
 m.nama_mapel,m.id,e.id,e.soal_package_id,p.nama,e.kkm,e.layar,e.layar_animasi,p.entry_path='quiz.json',` + practicePackage("p") + `,` + abilityPackage("p") + `,e.masuk_nilai,
 EXISTS(SELECT 1 FROM exam_session o WHERE o.exam_id=e.id AND ` + strings.ReplaceAll(sessionOpened, "=s.id", "=o.id") + `),
 COALESCE((SELECT json_group_array(x.n) FROM (SELECT DISTINCT k.nama_kelas n FROM kelas k WHERE k.id IN (
   SELECT sk.kelas_id FROM exam_session_kelas sk WHERE sk.session_id=s.id
   UNION SELECT ps.kelas_id FROM exam_session_peserta sp JOIN peserta ps ON ps.id=sp.peserta_id WHERE sp.session_id=s.id) ORDER BY 1) x),'[]'),
 s.waktu_mulai,s.waktu_selesai,COALESCE(s.durasi_menit,e.durasi_menit),s.token,
 CASE WHEN s.status='selesai' OR unixepoch(s.waktu_selesai)<=unixepoch('now') THEN 'over'
  WHEN unixepoch(s.waktu_mulai)<=unixepoch('now') THEN 'running' ELSE 'upcoming' END,
 (SELECT count(DISTINCT h.peserta_id) FROM hasil_tes h WHERE h.tenant_id=s.tenant_id AND h.exam_session_id=s.id AND h.status='submitted'),
 (SELECT count(*) FROM peserta p WHERE p.tenant_id=s.tenant_id AND p.deleted_at IS NULL AND ` + quizRoster + `)
 FROM exam_session s JOIN exam e ON e.id=s.exam_id AND e.tenant_id=s.tenant_id
 JOIN mapel m ON m.id=e.mapel_id JOIN soal_package p ON p.id=e.soal_package_id
 WHERE s.tenant_id=? AND s.guru_id=? AND s.deleted_at IS NULL`

func readQuizzes(ctx context.Context, where string, args ...any) ([]quizItem, error) {
	rows, err := db.DB.QueryContext(ctx, quizQuery+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []quizItem{}
	for rows.Next() {
		var q quizItem
		var classes string
		if err := rows.Scan(&q.ID, &q.RootID, &q.Kind, &q.Name, &q.Label, &q.Subject, &q.SubjectID, &q.examID, &q.PackageID, &q.PackageName, &q.KKM, &q.Screen, &q.Animate, &q.Crafter, &q.Practice, &q.Ability, &q.Counted, &q.ScreenLocked,
			&classes, &q.StartAt, &q.EndAt, &q.Minutes, &q.Token, &q.State, &q.Submitted, &q.Expected); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(classes), &q.Classes); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

func readQuiz(ctx context.Context, tenant, teacher, id int) (quizItem, error) {
	list, err := readQuizzes(ctx, " AND s.id=?", tenant, teacher, id)
	if err != nil {
		return quizItem{}, err
	}
	if len(list) == 0 {
		return quizItem{}, sql.ErrNoRows
	}
	return list[0], nil
}

func listQuizzes(c *fiber.Ctx) error {
	tenant, actor, _ := teachingActor(c)
	list, err := readQuizzes(c.UserContext(), " ORDER BY s.waktu_mulai DESC,s.id DESC", tenant, actor)
	if err != nil {
		return quizError(c, err)
	}
	return utils.SuccessResponse(c, list, "Ulangan")
}

// quizTime is when a quiz runs. Without a start it begins now.
type quizTime struct {
	StartAt string `json:"start_at"`
	Minutes int    `json:"minutes"`
}

func (t quizTime) window() (start, end time.Time, err error) {
	now := time.Now().UTC().Truncate(time.Second)
	start = now
	if t.StartAt != "" {
		if start, err = time.Parse(time.RFC3339, t.StartAt); err != nil {
			return start, end, quizRefuse("Periksa kembali tanggal dan jam mulainya.")
		}
		if start.Before(now.Add(-5 * time.Minute)) {
			return start, end, quizRefuse("Jam mulainya sudah lewat.")
		}
		if start.After(now.Add(quizMaxAhead)) {
			return start, end, quizRefuse("Tanggal mulainya terlalu jauh.")
		}
	}
	if t.Minutes < 5 || t.Minutes > quizMaxMinutes {
		return start, end, quizRefuse(fmt.Sprintf("Isi lama ulangan antara 5 dan %d menit.", quizMaxMinutes))
	}
	return start, start.Add(time.Duration(t.Minutes)*time.Minute + quizEntrySlack), nil
}

type quizPackage struct {
	id, subject int
	name        string
	ability     bool // a test of ability, without a passing grade
	practice    bool
	classes     map[int]bool // the classes this teacher teaches with it
	covered     map[int]bool // every class the questions are meant for
}

// readQuizPackage loads questions the teacher may hold a quiz with.
func readQuizPackage(ctx context.Context, tenant, teacher, id int) (quizPackage, error) {
	pkg := quizPackage{id: id, classes: map[int]bool{}, covered: map[int]bool{}}
	var keyStatus string
	var replaced, transferring bool
	err := db.DB.QueryRowContext(ctx, `SELECT p.nama,tp.subject_id,p.answer_key_status,`+abilityPackage("p")+`,`+practicePackage("p")+`,`+packageReplaced+`,`+packageTransfer+`
 FROM teaching_package tp JOIN soal_package p ON p.id=tp.package_id AND p.tenant_id=tp.tenant_id AND p.deleted_at IS NULL
 WHERE tp.tenant_id=? AND tp.package_id=? AND `+packageReadGrant, tenant, id, teacher, teacher).
		Scan(&pkg.name, &pkg.subject, &keyStatus, &pkg.ability, &pkg.practice, &replaced, &transferring)
	if errors.Is(err, sql.ErrNoRows) {
		return pkg, quizRefuse("Soal ini tidak tersedia untuk Anda.")
	}
	if err != nil {
		return pkg, err
	}
	switch {
	case replaced:
		return pkg, quizRefuse("Soal ini sudah diganti. Pakai soal penggantinya.")
	case transferring:
		return pkg, quizRefuse("Soal ini sedang dipakai ujian di server lain. Coba lagi setelah ujiannya selesai.")
	case keyStatus == ispring.AnswerKeyNone || keyStatus == "":
		return pkg, quizRefuse("Soal ini belum punya nilai. Isi nilai maksimal soal esainya di Lihat soal lebih dulu.")
	}
	rows, err := db.DB.QueryContext(ctx, `SELECT pc.class_id,EXISTS(SELECT 1`+liveClassGrant+` AND a.teacher_id=?)
 FROM teaching_package tp JOIN teaching_package_class pc ON pc.package_id=tp.package_id WHERE tp.package_id=?`, teacher, id)
	if err != nil {
		return pkg, err
	}
	defer rows.Close()
	for rows.Next() {
		var class int
		var mine bool
		if err := rows.Scan(&class, &mine); err != nil {
			return pkg, err
		}
		pkg.covered[class] = true
		if mine {
			pkg.classes[class] = true
		}
	}
	return pkg, rows.Err()
}

func createQuiz(c *fiber.Ctx) error {
	var in struct {
		quizTime
		PackageID int     `json:"package_id"`
		ClassIDs  []int   `json:"class_ids"`
		Name      string  `json:"name"`
		KKM       float64 `json:"kkm"`
		Counted   bool    `json:"counted"`
		quizScreen
	}
	if c.BodyParser(&in) != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Periksa kembali isian ulangan.")
	}
	tenant, actor, _ := teachingActor(c)
	ctx := c.UserContext()
	start, end, err := in.window()
	if err != nil {
		return quizError(c, err)
	}
	name, err := quizName(in.Name, in.KKM)
	if err != nil {
		return quizError(c, err)
	}
	if len(in.ClassIDs) == 0 {
		return quizError(c, quizRefuse("Pilih minimal satu kelas."))
	}
	pkg, err := readQuizPackage(ctx, tenant, actor, in.PackageID)
	if err != nil {
		return quizError(c, err)
	}
	for _, id := range in.ClassIDs {
		if !pkg.classes[id] {
			return quizError(c, quizRefuse("Pilih kelas yang Anda ajar dan sudah memakai soal ini."))
		}
	}
	id, err := saveQuiz(ctx, tenant, func(tx *sql.Tx, token string) (int, error) {
		exam, err := insertQuizExam(ctx, tx, tenant, pkg, name, in.Minutes, in.KKM, in.stored(), in.Counted)
		if err != nil {
			return 0, err
		}
		id, err := insertQuizSession(ctx, tx, tenant, actor, exam, start, end, in.Minutes, token)
		if err != nil {
			return 0, err
		}
		for _, class := range in.ClassIDs {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO exam_session_kelas(session_id,kelas_id) VALUES(?,?)`, id, class); err != nil {
				return 0, err
			}
		}
		return id, nil
	}, start, end)
	if err != nil {
		return quizError(c, err)
	}
	return utils.SuccessResponse(c, fiber.Map{"id": id}, "Ulangan dibuat.")
}

func quizName(name string, kkm float64) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	switch {
	case name == "" || len([]rune(name)) > 120:
		return "", quizRefuse("Isi nama ulangan, paling panjang 120 huruf.")
	case kkm < 0 || kkm > 100:
		return "", quizRefuse("KKM diisi antara 0 dan 100.")
	}
	return name, nil
}

// renameQuiz corrects the name and the KKM of a quiz and of everything that follows it.
// The scores stay; who passed is worked out from the KKM each time.
func renameQuiz(c *fiber.Ctx) error {
	quiz := c.Locals("quiz").(quizItem)
	var in struct {
		Name    string   `json:"name"`
		KKM     *float64 `json:"kkm"`
		Counted *bool    `json:"counted"`
		quizScreen
	}
	if c.BodyParser(&in) != nil || in.KKM == nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Periksa kembali nama dan KKM.")
	}
	name, err := quizName(in.Name, *in.KKM)
	if err != nil {
		return quizError(c, err)
	}
	if quiz.Ability {
		*in.KKM = 0
	}
	screen := quiz.stored()
	if in.Screen != "" {
		screen = in.stored()
	}
	tx, err := db.DB.BeginTx(c.UserContext(), nil)
	if err != nil {
		return quizError(c, err)
	}
	defer tx.Rollback()
	// The screen can change until a student opens the quiz.
	if _, err := tx.ExecContext(c.UserContext(), `UPDATE exam SET layar=?1,layar_animasi=?2 WHERE id=?3 AND (layar<>?1 OR layar_animasi<>?2)
 AND NOT EXISTS(SELECT 1 FROM exam_session s WHERE s.exam_id=exam.id AND `+sessionOpened+`)`, screen.Layar, screen.Animasi, quiz.examID); err != nil {
		return quizError(c, err)
	}
	var refused bool
	if err := tx.QueryRowContext(c.UserContext(), `SELECT (layar<>?1 OR layar_animasi<>?2) AND EXISTS(SELECT 1 FROM exam_session s WHERE s.exam_id=exam.id AND `+sessionOpened+`) FROM exam WHERE id=?3`,
		screen.Layar, screen.Animasi, quiz.examID).Scan(&refused); err != nil {
		return quizError(c, err)
	}
	if refused {
		return quizError(c, &quizRefusal{fiber.StatusConflict, screenLocked})
	}
	// A remedial was made for the students below the KKM of that moment.
	res, err := tx.ExecContext(c.UserContext(), `UPDATE exam SET nama=?1,kkm=?2,masuk_nilai=COALESCE(?5,masuk_nilai),updated_at=CURRENT_TIMESTAMP
 WHERE id IN (SELECT s.exam_id FROM exam_session s WHERE (s.id=?3 OR s.asal_id=?3) AND s.deleted_at IS NULL)
 AND (?2=?4 OR NOT EXISTS(SELECT 1 FROM exam_session r WHERE r.asal_id=?3 AND r.tindak='remedial' AND r.deleted_at IS NULL))`,
		name, *in.KKM, quiz.RootID, quiz.KKM, in.Counted)
	if err != nil {
		return quizError(c, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return quizError(c, &quizRefusal{fiber.StatusConflict, "Remedialnya sudah dibuat, jadi KKM tidak bisa diubah lagi."})
	}
	if err := tx.Commit(); err != nil {
		return quizError(c, err)
	}
	return utils.SuccessResponse(c, nil, "Perubahan disimpan.")
}

// saveQuiz runs save in one write transaction with a token nobody else uses at that time.
func saveQuiz(ctx context.Context, tenant int, save func(*sql.Tx, string) (int, error), start, end time.Time) (int, error) {
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE exam_session SET status=status WHERE id=-1`); err != nil {
		return 0, err
	}
	var token string
	for range 20 {
		if token, err = utils.GenerateExamToken(6, "mixed"); err != nil {
			return 0, err
		}
		var used bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM exam_session WHERE tenant_id=? AND token=? AND deleted_at IS NULL
 AND unixepoch(waktu_mulai)<? AND unixepoch(waktu_selesai)>?)`, tenant, token, end.Unix(), start.Unix()).Scan(&used); err != nil {
			return 0, err
		}
		if !used {
			id, err := save(tx, token)
			if err != nil {
				return 0, err
			}
			return id, tx.Commit()
		}
	}
	return 0, errors.New("no free exam token")
}

func insertQuizExam(ctx context.Context, tx *sql.Tx, tenant int, pkg quizPackage, name string, minutes int, kkm float64, screen models.ExamScreen, counted bool) (int, error) {
	if pkg.ability {
		kkm = 0
	}
	var id int
	err := tx.QueryRowContext(ctx, `INSERT INTO exam(tenant_id,mapel_id,soal_package_id,durasi_menit,kkm,nama,jenis,layar,layar_animasi,masuk_nilai)
 VALUES(?,?,?,?,?,?,?,?,?,?) RETURNING id`, tenant, pkg.subject, pkg.id, minutes, kkm, name, models.ExamKindQuiz, screen.Layar, screen.Animasi, counted).Scan(&id)
	return id, err
}

const sqliteTime = "2006-01-02 15:04:05"

// A quiz stays 'terjadwal': the clock alone opens and closes it, nobody has to activate it.
func insertQuizSession(ctx context.Context, tx *sql.Tx, tenant, teacher, exam int, start, end time.Time, minutes int, token string) (int, error) {
	var id int
	err := tx.QueryRowContext(ctx, `INSERT INTO exam_session(tenant_id,exam_id,waktu_mulai,waktu_selesai,token,status,durasi_menit,guru_id)
 VALUES(?,?,?,?,?,?,?,?) RETURNING id`, tenant, exam, start.UTC().Format(sqliteTime), end.UTC().Format(sqliteTime), token,
		models.SessionStatusTerjadwal, minutes, teacher).Scan(&id)
	return id, err
}

type quizClash struct {
	Name    string    `json:"name"`
	Classes []string  `json:"classes"`
	StartAt time.Time `json:"start_at"`
	EndAt   time.Time `json:"end_at"`
}

// quizClashes warns about other exams of the same classes at that time. It never forbids:
// the teacher in the room knows best.
func quizClashes(c *fiber.Ctx) error {
	var in struct {
		quizTime
		ClassIDs []int `json:"class_ids"`
	}
	if c.BodyParser(&in) != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Periksa kembali isian ulangan.")
	}
	start, end, err := in.window()
	if err != nil {
		return quizError(c, err)
	}
	tenant, _, _ := teachingActor(c)
	ids, err := json.Marshal(in.ClassIDs)
	if err != nil {
		return quizError(c, err)
	}
	rows, err := db.DB.QueryContext(c.UserContext(), `SELECT COALESCE(NULLIF(trim(e.nama),''),m.nama_mapel),
 (SELECT json_group_array(k.nama_kelas) FROM exam_session_kelas sk JOIN kelas k ON k.id=sk.kelas_id JOIN json_each(?1) x ON x.value=k.id WHERE sk.session_id=s.id),
 s.waktu_mulai,s.waktu_selesai
 FROM exam_session s JOIN exam e ON e.id=s.exam_id JOIN mapel m ON m.id=e.mapel_id
 WHERE s.tenant_id=?2 AND s.deleted_at IS NULL AND s.status IN ('terjadwal','aktif') AND unixepoch(s.waktu_mulai)<?3 AND unixepoch(s.waktu_selesai)>?4
 AND EXISTS(SELECT 1 FROM exam_session_kelas sk JOIN json_each(?1) x ON x.value=sk.kelas_id WHERE sk.session_id=s.id)
 ORDER BY s.waktu_mulai,s.id LIMIT 5`, string(ids), tenant, end.Unix(), start.Unix())
	if err != nil {
		return quizError(c, err)
	}
	return sendClashes(c, rows, "Jadwal lain di jam yang sama")
}

func sendClashes(c *fiber.Ctx, rows *sql.Rows, message string) error {
	defer rows.Close()
	out := []quizClash{}
	for rows.Next() {
		var q quizClash
		var classes string
		if err := rows.Scan(&q.Name, &classes, &q.StartAt, &q.EndAt); err != nil {
			return quizError(c, err)
		}
		if err := json.Unmarshal([]byte(classes), &q.Classes); err != nil {
			return quizError(c, err)
		}
		out = append(out, q)
	}
	if err := rows.Err(); err != nil {
		return quizError(c, err)
	}
	return utils.SuccessResponse(c, out, message)
}

// quizReserved lists the exams of the committee that will use the same questions. A teacher
// who holds a quiz with them shows the students the exam beforehand.
func quizReserved(c *fiber.Ctx) error {
	tenant, actor, _ := teachingActor(c)
	pkg, err := readQuizPackage(c.UserContext(), tenant, actor, c.QueryInt("package_id"))
	if err != nil {
		return quizError(c, err)
	}
	rows, err := db.DB.QueryContext(c.UserContext(), `SELECT COALESCE(NULLIF(trim(e.nama),''),m.nama_mapel),
 COALESCE((SELECT json_group_array(k.nama_kelas) FROM exam_session_kelas sk JOIN kelas k ON k.id=sk.kelas_id WHERE sk.session_id=s.id),'[]'),
 s.waktu_mulai,s.waktu_selesai
 FROM soal_package k JOIN soal_package o ON `+sameQuestions+` JOIN exam e ON e.soal_package_id=o.id AND e.tenant_id=k.tenant_id
 JOIN exam_session s ON s.exam_id=e.id JOIN mapel m ON m.id=e.mapel_id
 WHERE k.id=? AND s.deleted_at IS NULL AND s.guru_id IS NULL AND s.status IN ('draft','terjadwal','aktif') AND unixepoch(s.waktu_selesai)>unixepoch('now')
 ORDER BY s.waktu_mulai,s.id LIMIT 5`, pkg.id)
	if err != nil {
		return quizError(c, err)
	}
	return sendClashes(c, rows, "Ujian yang memakai soal ini")
}

// getQuiz returns what the page of one quiz shows: its students now, and the scores of the
// quiz together with its makeups and remedials.
func getQuiz(c *fiber.Ctx) error {
	quiz := c.Locals("quiz").(quizItem)
	tenant, _, _ := teachingActor(c)
	book, err := readQuizBook(c, quiz.RootID)
	if err != nil {
		return quizError(c, err)
	}
	students := book.live[quiz.ID]
	session, err := liveSession(tenant, quiz.ID)
	if err != nil {
		return quizError(c, err)
	}
	return utils.SuccessResponse(c, fiber.Map{
		"now": time.Now().UTC(), "quiz": quiz, "family": book.family, "session": session, "students": students,
		"scores": book.scores, "makeup": len(book.due(quizMakeup)), "remedial": len(book.due(quizRemedial)), "waiting": book.waiting(),
	}, "Ulangan")
}

func extendQuiz(c *fiber.Ctx) error {
	quiz := c.Locals("quiz").(quizItem)
	var in struct {
		Minutes int `json:"minutes"`
	}
	if c.BodyParser(&in) != nil || in.Minutes < 1 || in.Minutes > quizMaxExtra {
		return quizError(c, quizRefuse(fmt.Sprintf("Tambahan waktu diisi antara 1 dan %d menit.", quizMaxExtra)))
	}
	end := quiz.EndAt.Add(time.Duration(in.Minutes) * time.Minute)
	res, err := db.DB.ExecContext(c.UserContext(), `UPDATE exam_session AS s SET waktu_selesai=?,durasi_menit=min(1440,?+COALESCE(durasi_menit,0)),updated_at=CURRENT_TIMESTAMP
 WHERE id=? AND status<>'selesai' AND unixepoch(waktu_selesai)=? AND unixepoch(waktu_selesai)>unixepoch('now')
 AND NOT EXISTS(SELECT 1 FROM exam_session o WHERE o.tenant_id=s.tenant_id AND o.token=s.token AND o.id<>s.id AND o.deleted_at IS NULL
  AND unixepoch(o.waktu_mulai)<? AND unixepoch(o.waktu_selesai)>unixepoch(s.waktu_mulai))`,
		end.UTC().Format(sqliteTime), in.Minutes, quiz.ID, quiz.EndAt.Unix(), end.Unix())
	if err != nil {
		return quizError(c, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return quizError(c, &quizRefusal{fiber.StatusConflict, "Waktu ulangan tidak bisa ditambah karena sudah berakhir atau baru saja diubah."})
	}
	return utils.SuccessResponse(c, nil, fmt.Sprintf("Waktu ditambah %d menit.", in.Minutes))
}

// endQuiz closes the quiz now. The page of each student hands in by itself once its time is
// up, so the end moves to this moment and the status stays open for those last answers.
func endQuiz(c *fiber.Ctx) error {
	quiz := c.Locals("quiz").(quizItem)
	if quiz.State != "running" {
		return quizError(c, &quizRefusal{fiber.StatusConflict, "Ulangan ini tidak sedang berjalan."})
	}
	if _, err := db.DB.ExecContext(c.UserContext(), `UPDATE exam_session SET waktu_selesai=?,updated_at=CURRENT_TIMESTAMP
 WHERE id=? AND unixepoch(waktu_selesai)>unixepoch('now')`, time.Now().UTC().Format(sqliteTime), quiz.ID); err != nil {
		return quizError(c, err)
	}
	return utils.SuccessResponse(c, nil, "Ulangan diakhiri. Jawaban siswa yang masih mengerjakan dikumpulkan otomatis.")
}

// cancelQuiz removes a quiz nobody has opened.
func cancelQuiz(c *fiber.Ctx) error {
	quiz := c.Locals("quiz").(quizItem)
	res, err := db.DB.ExecContext(c.UserContext(), `UPDATE exam_session AS s SET deleted_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP
 WHERE id=? AND deleted_at IS NULL
 AND NOT EXISTS(SELECT 1 FROM cek_login l WHERE l.session_id=s.id)
 AND NOT EXISTS(SELECT 1 FROM cek_login_history l WHERE l.session_id=s.id)
 AND NOT EXISTS(SELECT 1 FROM submission_intake l WHERE l.session_id=s.id)
 AND NOT EXISTS(SELECT 1 FROM hasil_tes l WHERE l.exam_session_id=s.id)
 AND NOT EXISTS(SELECT 1 FROM exam_session f WHERE f.asal_id=s.id AND f.deleted_at IS NULL)`, quiz.ID)
	if err != nil {
		return quizError(c, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return quizError(c, &quizRefusal{fiber.StatusConflict, "Sudah ada siswa yang membuka ulangan ini, jadi tidak bisa dihapus."})
	}
	return utils.SuccessResponse(c, nil, "Ulangan dihapus.")
}

// createQuizFollowUp schedules a makeup or a remedial. The app picks the students.
func createQuizFollowUp(c *fiber.Ctx) error {
	quiz := c.Locals("quiz").(quizItem)
	var in struct {
		quizTime
		Kind      string `json:"kind"`
		PackageID int    `json:"package_id"`
	}
	if c.BodyParser(&in) != nil || (in.Kind != quizMakeup && in.Kind != quizRemedial) {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Periksa kembali isian jadwal.")
	}
	tenant, actor, _ := teachingActor(c)
	ctx := c.UserContext()
	start, end, err := in.window()
	if err != nil {
		return quizError(c, err)
	}
	book, err := readQuizBook(c, quiz.RootID)
	if err != nil {
		return quizError(c, err)
	}
	if book.root.State != "over" {
		return quizError(c, quizRefuse("Tunggu sampai ulangan utamanya selesai."))
	}
	due := book.due(in.Kind)
	if len(due) == 0 {
		return quizError(c, quizRefuse(map[string]string{
			quizMakeup:   "Tidak ada siswa yang perlu ikut susulan.",
			quizRemedial: "Tidak ada siswa yang perlu ikut remedial.",
		}[in.Kind]))
	}
	exam := book.root.examID
	var pkg quizPackage
	if in.PackageID != 0 && in.PackageID != book.root.PackageID {
		if pkg, err = readQuizPackage(ctx, tenant, actor, in.PackageID); err != nil {
			return quizError(c, err)
		}
		if pkg.subject != book.root.SubjectID {
			return quizError(c, quizRefuse("Pilih soal dari mata pelajaran yang sama."))
		}
		if pkg.ability != book.root.Ability {
			return quizError(c, quizRefuse("Tes kemampuan hanya bisa disusul dengan tes kemampuan, dan ulangan bernilai dengan soal bernilai."))
		}
		if pkg.practice != book.root.Practice {
			return quizError(c, quizRefuse("Latihan hanya bisa diikuti dengan soal latihan, dan ulangan dengan soal ulangan."))
		}
		for _, s := range due {
			if !pkg.covered[s.ClassID] {
				return quizError(c, quizRefuse("Soal itu belum dipakai untuk kelas "+s.Class+". Tambahkan kelasnya di menu Mengajar."))
			}
		}
		exam = 0
	}
	id, err := saveQuiz(ctx, tenant, func(tx *sql.Tx, token string) (int, error) {
		// Count deleted ones too, so that two follow-ups never share a name.
		var held int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM exam_session WHERE asal_id=? AND tindak=?`, book.root.ID, in.Kind).Scan(&held); err != nil {
			return 0, err
		}
		if exam == 0 {
			var err error
			if exam, err = insertQuizExam(ctx, tx, tenant, pkg, book.root.Name, in.Minutes, book.root.KKM, book.root.stored(), book.root.Counted); err != nil {
				return 0, err
			}
		}
		id, err := insertQuizSession(ctx, tx, tenant, actor, exam, start, end, in.Minutes, token)
		if err != nil {
			return 0, err
		}
		label := map[string]string{quizMakeup: "Susulan", quizRemedial: "Remedial"}[in.Kind]
		if held > 0 {
			label = fmt.Sprintf("%s %d", label, held+1)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE exam_session SET nama=?,asal_id=?,tindak=? WHERE id=?`, label, book.root.ID, in.Kind, id); err != nil {
			return 0, err
		}
		added := 0
		for _, s := range due {
			// A second click must not schedule the same student twice.
			res, err := tx.ExecContext(ctx, `INSERT INTO exam_session_peserta(session_id,peserta_id,source_session_id)
 SELECT ?,?,? WHERE NOT EXISTS(SELECT 1 FROM exam_session_peserta sp JOIN exam_session f ON f.id=sp.session_id
  WHERE f.asal_id=? AND f.tindak=? AND f.deleted_at IS NULL AND sp.peserta_id=? AND unixepoch(f.waktu_selesai)>unixepoch('now'))`,
				id, s.ID, book.root.ID, book.root.ID, in.Kind, s.ID)
			if err != nil {
				return 0, err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return 0, err
			}
			added += int(n)
		}
		if added == 0 {
			return 0, &quizRefusal{fiber.StatusConflict, "Siswa ini sudah dijadwalkan. Muat ulang halamannya."}
		}
		return id, nil
	}, start, end)
	if err != nil {
		return quizError(c, err)
	}
	return utils.SuccessResponse(c, fiber.Map{"id": id}, "Jadwal dibuat.")
}

// releaseEndedAttempt closes an attempt left open in an exam that is over. A student holds
// one open attempt, so a phone that died last week would block today's exam.
func releaseEndedAttempt(ctx context.Context, tenant, student, session int) error {
	var open int
	err := db.DB.QueryRowContext(ctx, `SELECT l.session_id FROM cek_login l JOIN exam_session s ON s.id=l.session_id AND s.tenant_id=l.tenant_id
 WHERE l.tenant_id=? AND l.peserta_id=? AND l.session_id<>? AND (s.status='selesai' OR unixepoch(s.waktu_selesai)<=?)`,
		tenant, student, session, time.Now().Add(-lateAnswers).Unix()).Scan(&open)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	keepUnsentAnswers(ctx, tenant, student, open, true)
	_, err = repository.NewCekLoginRepository(db.DB).ForceClose(tenant, student, open, 0, "system", "Ujian sebelumnya sudah berakhir")
	if errors.Is(err, repository.ErrNotFound) {
		return nil
	}
	return err
}
