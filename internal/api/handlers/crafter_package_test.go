package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/soal"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

func crafterZIP(t *testing.T, name string) []byte {
	t.Helper()
	if name == "pendapat" { // an exam that also asks for opinions: a scale, a choice and a text
		return changedZIP(t, "ujian", func(quiz map[string]any, items []map[string]any) {
			quiz["flow"].(map[string]any)["items"] = map[string]any{items[0]["id"].(string): map[string]any{"assessment": "survey"}}
			for _, q := range items {
				if q["type"] == "essay" {
					q["essay"] = map[string]any{"mode": "survey"}
					delete(q, "maxPoints")
				}
			}
		})
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "crafter", "testdata", name+".zip"))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// crafterExam is one package made in Aether Quiz Crafter with a session of 24 students.
type crafterExam struct {
	*sharedSchool
	pkg, session int
	doc          *soal.Document
	key          *ispring.AnswerKey
	intake       *submission.IntakeService
}

func newCrafterExam(t *testing.T, sample string) *crafterExam {
	t.Helper()
	s := newSharedSchool(t)
	var pkg struct{ ID int }
	s.want(200)(s.call(s.bu, "POST", "/teacher/teaching/packages", map[string]string{"assignment_ids": "[1,3]"}, crafterZIP(t, sample), "Ujian.zip", &pkg))
	e := &crafterExam{sharedSchool: s, pkg: pkg.ID, session: 70, intake: submission.NewIntakeService(s.d)}
	for n := 300; n < 324; n++ {
		testutil.SeedPeserta(t, s.d, n, 1, 2, 1, fmt.Sprintf("C-%d", n), fmt.Sprintf("Siswa %d", n))
	}
	s.exec(`INSERT INTO exam(id,tenant_id,mapel_id,soal_package_id) VALUES(70,1,2,?)`, pkg.ID)
	s.exec(`INSERT INTO exam_session(id,tenant_id,exam_id,nama,waktu_mulai,waktu_selesai,token,status) VALUES(70,1,70,'Pagi',datetime('now','-3 hours'),datetime('now','-1 hour'),'CRAFT1','selesai')`)
	s.exec(`INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(70,2)`)
	var uuid, slug string
	if err := s.d.QueryRow(`SELECT p.package_uuid,t.slug FROM soal_package p JOIN tenants t ON t.id=p.tenant_id WHERE p.id=?`, pkg.ID).Scan(&uuid, &slug); err != nil {
		t.Fatal(err)
	}
	var err error
	if e.doc, err = soalpkg.LoadDocument(filepath.Join(soalStorageDir, slug, uuid)); err != nil {
		t.Fatal(err)
	}
	if e.key, err = storedKey(context.Background(), s.d, pkg.ID); err != nil {
		t.Fatal(err)
	}
	return e
}

// sitCrafter hands in the answers of one student; pick chooses them question by question.
func (e *crafterExam) sitCrafter(student int, pick func(q *soal.Question, k ispring.KeyQuestion, item soal.PaperItem) soal.Answer) *soal.Paper {
	e.Helper()
	ctx, attempt := context.Background(), fmt.Sprintf("att-%d", student)
	paper, err := submission.EnsurePaper(ctx, e.d, submission.PaperOwner{AttemptID: attempt, TenantID: 1, PesertaID: student, PackageID: e.pkg, SessionID: e.session}, e.doc)
	if err != nil {
		e.Fatal(err)
	}
	answers := make([]soal.Answer, len(paper.Items))
	for i, item := range paper.Items {
		q := &e.doc.Questions[item.Question]
		k, _ := e.key.Question(q.ID)
		answers[i] = pick(q, k, item)
	}
	detail, refused, err := soal.Compose(e.doc, paper, answers)
	if err != nil || len(refused) > 0 {
		e.Fatal(refused, err)
	}
	e.record(student, attempt, detail)
	return paper
}

func (e *crafterExam) record(student int, attempt, detail string) {
	e.Helper()
	if _, err := e.intake.RecordFinalSubmission(e.Context(), submission.IntakeRequest{TenantID: 1, PesertaID: student, NoID: fmt.Sprintf("C-%d", student),
		SessionID: sql.NullInt64{Int64: int64(e.session), Valid: true}, MapelID: sql.NullInt64{Int64: 2, Valid: true},
		AttemptID: attempt, AttemptToken: attempt, Validasi: fmt.Sprintf("1_C-%d_%d", student, e.session), ScoreRaw: "0", MaxScoreRaw: "0", DetailXML: detail, SubmittedAt: time.Now().UTC()}); err != nil {
		e.Fatal(err)
	}
}

func solved(q *soal.Question, k ispring.KeyQuestion, item soal.PaperItem) soal.Answer {
	if q.Type == soal.TypeEssay {
		return soal.Answer{Text: "Karena begitu"}
	}
	a := ispring.Solve(q, k).Shown(item, q).Answer
	switch q.Type {
	case soal.TypeText:
		a.Text = k.Correct[0]
	case soal.TypeNumber:
		a.Text, a.Unit = k.Crafter.Interaction.Low, k.Crafter.Interaction.Unit
	case soal.TypeHotspot:
		for _, z := range k.Areas {
			if z.Correct && len(a.Points) < max(1, q.Limit) {
				a.Points = append(a.Points, [2]float64{z.Box[0] + z.Box[2]/2, z.Box[1] + z.Box[3]/2})
			}
		}
	}
	return a
}

func (e *crafterExam) gradeCrafter() {
	(&tryoutSchool{sharedSchool: e.sharedSchool}).grade(e.intake)
}

func (e *crafterExam) result(student int) (id int64, score, max float64) {
	e.Helper()
	if err := e.d.QueryRow(`SELECT id,skor,skor_maks FROM hasil_tes WHERE exam_session_id=? AND peserta_id=?`, e.session, student).Scan(&id, &score, &max); err != nil {
		e.Fatal(err)
	}
	return
}

// A ZIP from Quiz Crafter goes the same way as one from iSpring, from upload to the last
// correction.
func TestCrafterPackageFromUploadToCorrection(t *testing.T) {
	e := newCrafterExam(t, "ujian")
	base := fmt.Sprintf("/teacher/teaching/packages/%d", e.pkg)
	var shown shownPackage
	e.want(200)(e.call(e.bu, "GET", base+"/questions", nil, nil, "", &shown))
	if len(shown.Questions) == 0 || !shown.ShowKey {
		t.Fatalf("%+v", shown)
	}
	for i, q := range shown.Questions {
		if q.NeedsPoints || q.OwnPoints || (q.Points > 0 && q.Number == 0) {
			t.Errorf("question %d: %+v", i+1, q)
		}
		for _, m := range q.Media {
			e.want(200)(e.call(e.bu, "GET", fmt.Sprintf("%s/files/%d", base, m.File), nil, nil, "", nil))
		}
	}
	var plan blueprintDocument
	e.want(200)(e.call(e.bu, "GET", base+"/blueprint", nil, nil, "", &plan))
	if len(plan.Questions) != len(e.key.Questions) {
		t.Fatalf("%d questions in the blueprint, %d in the key", len(plan.Questions), len(e.key.Questions))
	}

	blank := func(*soal.Question, ispring.KeyQuestion, soal.PaperItem) soal.Answer { return soal.Answer{} }
	e.sitCrafter(300, solved)
	e.sitCrafter(301, blank)
	e.gradeCrafter()

	id, score, max := e.result(300)
	essays := 0.0
	rows, err := e.d.Query(`SELECT d.id,d.question_id,d.max_points FROM hasil_tes_detail d WHERE d.hasil_tes_id=? AND d.question_type='essayQuestion'`, id)
	if err != nil {
		t.Fatal(err)
	}
	type essay struct {
		detail int64
		id     string
		max    float64
	}
	var open []essay
	for rows.Next() {
		var x essay
		if err := rows.Scan(&x.detail, &x.id, &x.max); err != nil {
			t.Fatal(err)
		}
		open = append(open, x)
		essays += x.max
	}
	rows.Close()
	if score <= 0 || math.Abs(score+essays-max) > 1e-9 {
		t.Fatalf("score %v of %v with %v for essays", score, max, essays)
	}
	if _, zero, _ := e.result(301); zero != 0 {
		t.Fatalf("empty answers earn %v", zero)
	}
	for _, x := range open {
		tx, err := e.d.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.AppendEssayGrade(t.Context(), tx, 1, id, x.detail, service.EssayGradeEvent{QuestionID: x.id, Version: 1, Points: x.max,
			ActorRole: "teacher", ActorRef: "teacher:1", ActorName: "Bu A", ActorInstance: strings.Repeat("a", 64), At: time.Now().UTC().Format(time.RFC3339)}); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	if _, score, _ := e.result(300); score != max {
		t.Fatalf("score %v of %v after the essays", score, max)
	}

	// A key that turns out to be wrong is corrected for everyone, and can be put back.
	corrected := 0
	for _, q := range e.key.Questions {
		if !submission.CanCorrectKey(q) || e.count(`SELECT count(*) FROM hasil_tes_detail WHERE hasil_tes_id=? AND question_id=?`, id, q.ID) == 0 {
			continue
		}
		corrected++
		var wrong []string
		for _, c := range q.Choices {
			if !slices.Contains(q.Correct, c) {
				wrong = append(wrong, c)
			}
		}
		for version, c := range []struct {
			right []string
			lost  bool
		}{{wrong[:1], true}, {q.Correct, false}} {
			e.want(200)(e.call(e.bu, "POST", base+"/corrections/"+q.ID, map[string]any{"version": version, "mode": "key", "correct": c.right, "reason": "Kunci keliru"}, nil, "", nil))
			if _, score, _ := e.result(300); (score < max) != c.lost {
				t.Fatalf("%s with key %v: %v of %v", q.Type, c.right, score, max)
			}
		}
	}
	if corrected < 3 {
		t.Fatalf("only %d questions corrected", corrected)
	}
}

// Wrong answers can cost points. The result never shows less than zero, and an essay does not
// win back what the wrong answers lost.
func TestPenaltiesCountBeforeEssays(t *testing.T) {
	d := newSharedSchool(t)
	d.exec(`INSERT INTO exam(id,tenant_id,mapel_id) VALUES(70,1,2)`)
	d.exec(`INSERT INTO hasil_tes(id,tenant_id,peserta_id,mapel_id,skor,skor_maks,status,validasi) VALUES(900,1,12,2,0,20,'submitted','x')`)
	d.exec(`INSERT INTO hasil_tes_detail(id,hasil_tes_id,question_id,question_text,question_type,status,awarded_points,max_points,user_answer,correct_answer,answer_state,response_json) VALUES
 (901,900,'a','A','multipleChoiceQuestion','incorrect',-4,10,'x','y','answered',''),(902,900,'b','B','essayQuestion','answered',0,10,'karena','','answered','')`)
	grade := func(version int64, points float64) float64 {
		tx, err := d.d.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		score, err := service.AppendEssayGrade(t.Context(), tx, 1, 900, 902, service.EssayGradeEvent{QuestionID: "b", Version: version, Points: points, Reason: "Periksa lagi",
			ActorRole: "teacher", ActorRef: "teacher:1", ActorName: "Bu A", ActorInstance: strings.Repeat("a", 64), At: time.Now().UTC().Format(time.RFC3339)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.ReadEssayGradeEvidence(t.Context(), tx, 1, 900); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		return score
	}
	if got := []float64{grade(1, 3), grade(2, 10), grade(3, 0)}; !slices.Equal(got, []float64{0, 6, 0}) {
		t.Fatalf("scores %v", got)
	}
}

// A key from a newer version leaves the answers waiting. The score that a student's computer
// reports never takes its place.
func TestUnreadableKeyKeepsTheAnswersWaiting(t *testing.T) {
	e := newCrafterExam(t, "ujian-nilai")
	var key string
	if err := e.d.QueryRow(`SELECT answer_key FROM soal_package WHERE id=?`, e.pkg).Scan(&key); err != nil {
		t.Fatal(err)
	}
	e.exec(`UPDATE soal_package SET answer_key=? WHERE id=?`, strings.Replace(key, "crafter-1", "crafter-9", 1), e.pkg)
	e.sitCrafter(300, solved)
	batch, err := e.intake.ClaimBatch(t.Context(), 10)
	if err != nil || len(batch) != 1 {
		t.Fatal(batch, err)
	}
	if err := e.intake.ProcessClaimedBatch(t.Context(), batch); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM hasil_tes WHERE exam_session_id=70`); n != 0 {
		t.Fatalf("%d results", n)
	}
	var status string
	if err := e.d.QueryRow(`SELECT status FROM submission_intake WHERE session_id=70`).Scan(&status); err != nil || status != "accepted" {
		t.Fatalf("answers are %s %v", status, err)
	}
	// After the update the same answers are scored.
	e.exec(`UPDATE soal_package SET answer_key=? WHERE id=?`, key, e.pkg)
	// Also those the server had given up on, as soon as it starts again.
	e.exec(`UPDATE submission_intake SET status='failed',retry_count=5`)
	e.exec(`INSERT INTO submission_failure(tenant_id,no_id,validasi,attempt_token,error_message,submitted_at) SELECT tenant_id,'C-300',validasi,attempt_token,last_error,submitted_at FROM submission_intake`)
	if n, err := e.intake.RecoverStartup(t.Context()); err != nil || n != 1 || e.count(`SELECT count(*) FROM submission_failure`) != 0 {
		t.Fatalf("%d go on, %v", n, err)
	}
	e.gradeCrafter()
	if _, score, max := e.result(300); score <= 0 || score > max {
		t.Fatalf("%v of %v", score, max)
	}
}

func TestCrafterUploadsThatAreRefused(t *testing.T) {
	s := newSharedSchool(t)
	fields := map[string]string{"assignment_ids": "[1,3]"}
	body := s.want(422)(s.call(s.bu, "POST", "/teacher/teaching/packages", fields, buildZipBytes(t, map[string]string{"quiz.json": "{}", "manifest.json": "{}"}), "Rusak.zip", nil))
	if !strings.Contains(body, "Quiz Crafter") {
		t.Fatal(body)
	}
	body = s.want(400)(s.call(s.bu, "POST", "/teacher/teaching/packages", fields, buildZipBytes(t, map[string]string{"catatan.txt": "x"}), "Lain.zip", nil))
	if !strings.Contains(body, "Quiz Crafter") || bytes.Contains([]byte(body), []byte("index.html")) {
		t.Fatal(body)
	}
}
