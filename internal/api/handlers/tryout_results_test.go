package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/irt"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/soal"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

const reviewers = 33 // students 200 to 232, and one of them stays at home

// usePackage stores a real package of a teacher: every student gets 45 of its 80 questions.
func (s *tryoutSchool) usePackage(subject int) *soal.Document {
	s.Helper()
	html, err := os.ReadFile(filepath.Join("..", "..", "..", "contoh_soal", "KIMIA_XII_UAS_2025 (Published)", "index.html"))
	if err != nil {
		s.Skip(err)
	}
	var slug string
	if err := s.d.QueryRow(`SELECT slug FROM tenants WHERE id=1`).Scan(&slug); err != nil {
		s.Fatal(err)
	}
	dir := filepath.Join(soalStorageDir, slug, fmt.Sprintf("tryout-%d", subject))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		s.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), html, 0o600); err != nil {
		s.Fatal(err)
	}
	key, err := ispring.ExtractAnswerKey(html)
	if err != nil {
		s.Fatal(err)
	}
	raw, _ := json.Marshal(key)
	summary, _ := json.Marshal(ispring.SummarizeKey(key))
	s.exec(`UPDATE soal_package SET answer_key=?,answer_key_status=?,grading_summary_json=? WHERE id=?`, string(raw), key.Status, string(summary), s.packages[subject])
	doc, err := soalpkg.LoadDocument(dir)
	if err != nil {
		s.Fatal(err)
	}
	return doc
}

// submit hands in an exam in which every question is right with the given chance.
func (s *tryoutSchool) submit(intake *submission.IntakeService, doc *soal.Document, session, subject, student int, right func() bool) *soal.Paper {
	s.Helper()
	ctx, attempt := context.Background(), fmt.Sprintf("att-%d-%d", session, student)
	paper, err := submission.EnsurePaper(ctx, s.d, submission.PaperOwner{AttemptID: attempt, TenantID: 1, PesertaID: student, PackageID: s.packages[subject]}, doc)
	if err != nil {
		s.Fatal(err)
	}
	key, err := storedKey(ctx, s.d, s.packages[subject])
	if err != nil {
		s.Fatal(err)
	}
	answers := make([]soal.Answer, len(paper.Items))
	for i, item := range paper.Items {
		if q := &doc.Questions[item.Question]; right() {
			k, _ := key.Question(q.ID)
			answers[i] = ispring.Solve(q, k).Shown(item, q).Answer
		}
	}
	detail, refused, err := soal.Compose(doc, paper, answers)
	if err != nil || len(refused) > 0 {
		s.Fatal(refused, err)
	}
	if _, err := intake.RecordFinalSubmission(ctx, submission.IntakeRequest{TenantID: 1, PesertaID: student, NoID: fmt.Sprintf("S-%d", student),
		SessionID: sql.NullInt64{Int64: int64(session), Valid: true}, MapelID: sql.NullInt64{Int64: int64(subject), Valid: true},
		AttemptID: attempt, AttemptToken: attempt, Validasi: attempt, ScoreRaw: "0", MaxScoreRaw: "0", DetailXML: detail, SubmittedAt: time.Now().UTC()}); err != nil {
		s.Fatal(err)
	}
	return paper
}

func (s *tryoutSchool) grade(intake *submission.IntakeService) {
	s.Helper()
	for {
		batch, err := intake.ClaimBatch(context.Background(), 50)
		if err != nil {
			s.Fatal(err)
		}
		if len(batch) == 0 {
			return
		}
		if err := intake.ProcessClaimedBatch(context.Background(), batch); err != nil {
			s.Fatal(err)
		}
	}
}

func studentApp(id int) *fiber.App {
	app := teachingTestApp("student", id)
	RegisterStudentResultRoutes(app)
	return app
}

func TestStudentsReadTheirTryout(t *testing.T) {
	s := newTryoutSchool(t)
	doc := s.usePackage(physics)
	s.exec(`UPDATE peserta SET deleted_at=CURRENT_TIMESTAMP`)
	for id := 200; id < 200+reviewers; id++ {
		testutil.SeedPeserta(t, s.d, id, 1, 2, 1, fmt.Sprintf("S-%d", id), fmt.Sprintf("Siswa %d", id))
	}
	now := time.Now()
	id, status, body := s.create("Tryout 1", []int{2}, s.part(physics, now, 60, false))
	if status != 200 {
		t.Fatalf("create: %d %s", status, body)
	}
	base := fmt.Sprintf("/admin/tryouts/%d", id)
	session := s.book(s.admin, "/admin", id).Tryout.Parts[0].SessionID
	intake, random := submission.NewIntakeService(s.d), rand.New(rand.NewSource(5))
	papers := map[int]*soal.Paper{}
	for i := range reviewers - 1 { // from nearly nothing to everything right
		papers[200+i] = s.submit(intake, doc, session, physics, 200+i, func() bool { return random.Float64() < float64(i)/(reviewers-2) })
	}
	s.grade(intake)

	calculate := func(want int) string {
		t.Helper()
		return s.want(want)(s.call(s.admin, "POST", base+"/calculation", nil, nil, "", nil))
	}
	show := func(shown, review bool) (int, string) {
		return s.call(s.admin, "PUT", base+"/results", map[string]bool{"shown": shown, "review": review}, nil, "", nil)
	}
	best, worst, away := studentApp(200+reviewers-2), studentApp(200), studentApp(200+reviewers-1)
	mine := fmt.Sprintf("/student/results/%d", id)
	see := func(app *fiber.App, want int) (out studentTryout) {
		t.Helper()
		s.want(want)(s.call(app, "GET", mine, nil, nil, "", &out))
		return
	}

	calculate(409) // still running
	if status, _ := show(true, true); status != 409 {
		t.Errorf("shown while running: %d", status)
	}
	s.exec(`UPDATE exam_session SET waktu_mulai=datetime('now','-3 hours'),waktu_selesai=datetime('now','-2 hours') WHERE id=?`, session)
	calculate(200)
	book := s.book(s.admin, "/admin", id)
	c := book.Results.Calculations
	if len(c) != 1 || c[0].State != irtReady || c[0].Participants != reviewers-1 || c[0].Questions != 80 || c[0].Stale || book.Results.Visible {
		t.Fatalf("results = %+v", book.Results)
	}
	high, low := book.student(200+reviewers-2), book.student(200)
	if high.IRT == nil || low.IRT == nil || *high.IRT < 600 || *low.IRT > 400 || *high.IRT > irt.Highest || *low.IRT < irt.Lowest || book.student(200+reviewers-1).IRT != nil {
		t.Errorf("scores = %v, %v", high.IRT, low.IRT)
	}
	see(best, 404) // calculated, but the committee has not decided yet

	s.want(200)(show(true, true))
	result := see(best, 200)
	part := result.Parts[0]
	judged := 0 // drawn questions that enough participants received to say how difficult they are
	for _, item := range papers[200+reviewers-2].Items {
		var received int
		if err := s.d.QueryRow(`SELECT received FROM tryout_question WHERE session_id=? AND question_id=?`, session, doc.Questions[item.Question].ID).Scan(&received); err != nil {
			t.Fatal(err)
		}
		if received >= minForDifficulty {
			judged++
		}
	}
	if *part.Score != 100 || part.Right != 45 || part.Questions != 45 || *part.IRT != *high.IRT || !part.Varied || part.Hard == nil ||
		part.Easy.Of+part.Medium.Of+part.Hard.Of != judged || part.Review != reviewOpen {
		t.Errorf("result = %+v", part)
	}
	if p := see(away, 200).Parts[0]; p.Taken || p.Score != nil || p.Review != reviewMissing {
		t.Errorf("who stayed at home sees %+v", p)
	}
	var list []studentTryout
	if s.want(200)(s.call(worst, "GET", "/student/results", nil, nil, "", &list)); len(list) != 1 || list[0].ID != id {
		t.Errorf("list = %+v", list)
	}

	// The questions come back the way this student saw them, with their own answers.
	review := fmt.Sprintf("%s/parts/%d", mine, session)
	var out struct {
		Questions []struct {
			soal.Question
			Outcome string
			Awarded float64
			Max     float64
			Answer  soal.Answer
			Key     *ispring.Solution
		}
	}
	s.want(200)(s.call(best, "GET", review, nil, nil, "", &out))
	sheet, _ := papers[200+reviewers-2].Sheet(doc)
	for i, q := range out.Questions {
		if q.HTML != sheet.Questions[i].HTML || q.Outcome != "right" || q.Awarded != q.Max || q.Key == nil {
			t.Fatalf("question %d = %+v", i+1, q)
		}
		for n, o := range q.Options {
			if o.HTML != sheet.Questions[i].Options[n].HTML {
				t.Fatalf("question %d has its options in another order", i+1)
			}
		}
		if q.Type != soal.TypeWords && q.Type != soal.TypeMatch && !reflect.DeepEqual(q.Answer, q.Key.Answer) { // Those may hold equal words twice.
			t.Errorf("question %d (%s): answer %+v, key %+v", i+1, q.Type, q.Answer, q.Key.Answer)
		}
	}
	out.Questions = nil
	s.want(200)(s.call(worst, "GET", review, nil, nil, "", &out))
	if len(out.Questions) != 45 || out.Questions[0].Outcome != "empty" || out.Questions[0].Key == nil {
		t.Errorf("empty answers: %+v", out.Questions[0])
	}
	if status, _ := s.call(away, "GET", review, nil, nil, "", nil); status != 404 {
		t.Errorf("who stayed at home reads the key: %d", status)
	}

	// The key stays away while another exam uses the questions, now or later.
	_, status, body = s.create("Tryout 2", []int{3}, s.part(physics, now.Add(24*time.Hour), 60, false))
	if status != 200 {
		t.Fatalf("second tryout: %d %s", status, body)
	}
	if got := see(best, 200).Parts[0].Review; got != reviewBusy {
		t.Errorf("review = %s", got)
	}
	for _, path := range []string{review, review + "/files/0"} {
		if status, _ := s.call(best, "GET", path, nil, nil, "", nil); status != 404 {
			t.Errorf("%s while the questions are in use: %d", path, status)
		}
	}
	s.exec(`UPDATE exam_session SET deleted_at=CURRENT_TIMESTAMP WHERE id<>?`, session)

	// A question everybody gets points for no longer counts, once the scores are worked out again.
	question := doc.Questions[papers[200].Items[0].Question].ID
	s.exec(`INSERT INTO item_correction(tenant_id,package_id,question_id,version,mode,reason,actor_role,actor_id,actor_name) VALUES(1,?,?,1,'all','salah','admin',99,'Panitia')`, s.packages[physics], question)
	if !s.book(s.admin, "/admin", id).Results.Calculations[0].Stale {
		t.Error("a correction goes unnoticed")
	}
	calculate(200)
	if c := s.book(s.admin, "/admin", id).Results.Calculations[0]; c.Stale || c.Questions != 79 {
		t.Errorf("after the correction: %+v", c)
	}
	out.Questions = nil
	if s.want(200)(s.call(worst, "GET", review, nil, nil, "", &out)); out.Questions[0].Key != nil {
		t.Error("the withdrawn key is still shown")
	}

	for app, path := range map[*fiber.App]string{best: mine + "/pdf", s.admin: base + "/results/pdf"} {
		if raw := s.want(200)(s.call(app, "GET", path, nil, nil, "", nil)); !strings.HasPrefix(raw, "%PDF") {
			t.Errorf("%s is no PDF", path)
		} else if dir := os.Getenv("AETHER_TEST_KEEP"); dir != "" {
			_ = os.WriteFile(filepath.Join(dir, strings.ReplaceAll(path[1:], "/", "-")+".pdf"), []byte(raw), 0o600)
		}
	}

	s.want(200)(show(true, false))
	if got := see(best, 200).Parts[0].Review; got != reviewOff {
		t.Errorf("review = %s", got)
	}
	// Reopening a part takes the results away until it is over again.
	s.exec(`UPDATE exam_session SET waktu_selesai=datetime('now','+1 hours') WHERE id=?`, session)
	see(best, 404)
	s.exec(`UPDATE exam_session SET waktu_selesai=datetime('now','-1 hours') WHERE id=?`, session)
	see(best, 200)
	s.want(200)(show(false, false))
	see(best, 404)
}

func TestSmallTryoutHasNoIRTScore(t *testing.T) {
	s := newTryoutSchool(t)
	doc := s.usePackage(physics)
	id, status, body := s.create("Tryout", []int{2}, s.part(physics, time.Now(), 60, false))
	if status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	session := s.book(s.admin, "/admin", id).Tryout.Parts[0].SessionID
	intake := submission.NewIntakeService(s.d)
	for _, student := range []int{12, 21, 22} {
		if student == 12 {
			s.exec(`UPDATE peserta SET no_id='S-12' WHERE id=12`)
		}
		s.submit(intake, doc, session, physics, student, func() bool { return student != 21 })
	}
	s.grade(intake)
	s.exec(`UPDATE exam_session SET waktu_mulai=datetime('now','-3 hours'),waktu_selesai=datetime('now','-2 hours') WHERE id=?`, session)
	s.want(200)(s.call(s.admin, "PUT", fmt.Sprintf("/admin/tryouts/%d/results", id), map[string]bool{"shown": true, "review": true}, nil, "", nil))
	var out studentTryout
	s.want(200)(s.call(studentApp(12), "GET", fmt.Sprintf("/student/results/%d", id), nil, nil, "", &out))
	if p := out.Parts[0]; p.IRT != nil || p.IRTState != irtFewParticipants || *p.Score != 100 || p.Hard != nil || out.IRT != nil {
		t.Errorf("result = %+v", p)
	}
}
