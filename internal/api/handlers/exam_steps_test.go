package handlers

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/saroel01/aether-cbt/internal/crafter/preview"
	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
	"github.com/saroel01/aether-cbt/internal/submission"
)

// stepSchool is the student of copySchool in practice made with Quiz Crafter. The first
// question has 60 seconds, and who knows it goes straight to the third.
type stepSchool struct {
	*copySchool
	n     int64
	draft quiz.Draft
}

func newStepSchool(t *testing.T) *stepSchool { return newSampleSchool(t, "latihan") }

// newSampleSchool gives the exam of copySchool the questions of a sample from Quiz Crafter.
func newSampleSchool(t *testing.T, sample string) *stepSchool {
	t.Helper()
	s := &stepSchool{copySchool: newCopySchool(t)}
	s.app.Post("/api/exam/steps", TakeExamStep)
	s.app.Post("/api/exam/part", CloseExamPart)
	s.app.Get("/api/exam/content/files/:file", GetExamFile)
	dir := filepath.Join(soalStorageDir, "default", "pkg-"+sample)
	raw := crafterZIP(t, sample)
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(r)
		target := filepath.Join(dir, filepath.FromSlash(f.Name))
		_ = os.MkdirAll(filepath.Dir(target), 0o755)
		if err := os.WriteFile(target, data, 0o644); err != nil {
			t.Fatal(err)
		}
		if f.Name == "quiz.json" {
			if err := json.Unmarshal(data, &s.draft); err != nil {
				t.Fatal(err)
			}
		}
	}
	key, err := soalpkg.ReadStoredKey(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := json.Marshal(key)
	s.exec(`UPDATE soal_package SET package_uuid=?,entry_path='quiz.json',answer_key=?,answer_key_status='full'`, "pkg-"+sample, string(stored))
	return s
}

type stepSeen struct {
	Next  int64
	Stale bool
	Reply struct {
		Progress  preview.Progress
		Left      int64
		Items     map[string]json.RawMessage
		Load      []int
		Solutions map[string]any
		All       *struct {
			Started bool
			Answers map[string]preview.Answer
			Past    []preview.ItemResult
		}
	}
}

func (s *stepSchool) load(d copyDevice) stepSeen {
	s.t.Helper()
	code, data, _ := s.call("GET", "/api/exam/content/questions", "", "Cookie", "aether_exam="+d.cookie)
	if code != 200 {
		s.t.Fatalf("questions: %d", code)
	}
	var out struct{ Steps struct{ Start stepSeen } }
	raw, _ := json.Marshal(data)
	if err := json.Unmarshal(raw, &out); err != nil {
		s.t.Fatal(err)
	}
	s.n = out.Steps.Start.Next
	return out.Steps.Start
}

// post sends an event with a number of its own choice.
func (s *stepSchool) post(d copyDevice, n int64, event map[string]any) (int, stepSeen) {
	s.t.Helper()
	body, _ := json.Marshal(map[string]any{"n": n, "event": event})
	code, data, _ := s.call("POST", "/api/exam/steps", string(body), "X-Aether-Attempt", d.token)
	var out stepSeen
	raw, _ := json.Marshal(data)
	_ = json.Unmarshal(raw, &out)
	return code, out
}

func (s *stepSchool) step(d copyDevice, action string, at int, more ...any) stepSeen {
	s.t.Helper()
	ev := map[string]any{"action": action}
	if at >= 0 {
		ev["id"] = s.draft.Items[at].ID
	}
	for _, x := range more {
		switch x := x.(type) {
		case preview.Answer:
			ev["answers"] = map[string]any{s.draft.Items[at].ID: x}
		case int:
			ev["round"] = x
		}
	}
	code, out := s.post(d, s.n, ev)
	if code != 200 {
		s.t.Fatalf("%s: %d", action, code)
	}
	s.n = out.Next
	return out
}

// right is the key of a question as an answer.
func (s *stepSchool) rightAnswer(at int) preview.Answer {
	q := s.draft.Items[at]
	if q.Type == "essay" {
		return preview.Answer{Text: "Karena begitu."}
	}
	if q.Max == nil {
		a := preview.Answer{Rows: map[string]string{}}
		for _, r := range q.Scale.Rows {
			a.Rows[r.ID] = q.Scale.Labels[0].ID
		}
		return a
	}
	k := preview.Judge(quiz.Practice, preview.Keys(s.draft, q), preview.Answer{}, preview.Cost{}, 0).Key
	a := preview.Answer{Option: k.Option, IDs: k.IDs, Rows: k.Rows, Confirmed: q.Type == "sequence"}
	if len(k.Accept) > 0 {
		a.Text = k.Accept[0]
	}
	if k.Number != nil {
		a.Text, a.Unit = k.Number.Low, k.Number.Unit
	}
	for _, z := range k.Zones {
		if z.Wrong {
			continue
		}
		p := []int{(z.Points[0] + z.Points[2]) / 2, (z.Points[1] + z.Points[3]) / 2}
		if q.Spatial != nil && (q.Spatial.CoverAll || q.Spatial.Layered) {
			a.Points = append(a.Points, p)
		} else {
			a.Point = p
		}
	}
	return a
}
func (s *stepSchool) wrongAnswer(at int) preview.Answer {
	q := s.draft.Items[at]
	for _, o := range q.Options {
		if o.ID != s.rightAnswer(at).Option {
			return preview.Answer{Option: o.ID}
		}
	}
	return preview.Answer{}
}

// pass lets time go by: everything that happened did so this long ago.
func (s *stepSchool) pass(d time.Duration) {
	ms := d.Milliseconds()
	s.exec(`UPDATE exam_step SET at_ms=at_ms-?`, ms)
	s.exec(`UPDATE exam_step_pause SET from_ms=from_ms-?1,to_ms=to_ms-?1`, ms)
	s.exec(`UPDATE server_beat SET at_ms=at_ms-?`, ms)
}

func TestPracticeQuestionByQuestion(t *testing.T) {
	s := newStepSchool(t)
	a := s.start("dev-A")
	first := s.load(a)
	if len(first.Reply.Items) != 0 || first.Reply.All == nil || first.Reply.All.Started {
		t.Fatalf("%+v", first)
	}
	for _, q := range s.draft.Items { // nothing of any question is told before the student begins
		code, data, _ := s.call("GET", "/api/exam/content/questions", "", "Cookie", "aether_exam="+a.cookie)
		raw, _ := json.Marshal(data)
		if code != 200 || len(q.Options) > 0 && strings.Contains(string(raw), q.Options[0].ID) {
			t.Fatal(code, string(raw))
		}
	}
	doc, err := attemptDocument(context.Background(), a.token)
	if err != nil {
		t.Fatal(err)
	}
	file := func(n int) int {
		code, _, _ := s.call("GET", fmt.Sprintf("/api/exam/content/files/%d", n), "", "Cookie", "aether_exam="+a.cookie)
		return code
	}
	for n := range doc.Files {
		if want := slices.Contains(doc.ScreenFiles, n); (file(n) == 200) != want {
			t.Fatalf("file %s before the start", doc.Files[n])
		}
	}
	// A device cannot bring answers another way.
	if code, _, _ := s.call("POST", "/api/exam/answers", `{"rev":9,"answers":[{"picks":[1]}],"unsure":[],"index":0,"answered":1,"total":1}`, "X-Aether-Attempt", a.token); code != 409 {
		t.Fatalf("answers taken: %d", code)
	}
	p := s.step(a, "begin", -1)
	if len(p.Reply.Items) != 1 || p.Reply.Left < 58_000 || p.Reply.Left > 60_000 {
		t.Fatalf("%+v", p)
	}
	p = s.step(a, "next", 0, s.rightAnswer(0))
	if p.Reply.Progress.Review == nil || p.Reply.Progress.Review.State != "correct" || len(p.Reply.Solutions) != 1 || len(p.Reply.Items) != 1 {
		t.Fatalf("%+v", p)
	}
	if p = s.step(a, "continue", 0); p.Reply.Progress.Index != 2 || p.Reply.Items[s.draft.Items[2].ID] == nil {
		t.Fatalf("the branch: %+v", p)
	}
	// One wrong try of the third question costs a point.
	wrong := preview.Answer{IDs: s.rightAnswer(2).IDs[:1]}
	if p = s.step(a, "next", 2, wrong, 0); p.Reply.Progress.Round != 1 || p.Reply.Progress.Review != nil || len(p.Reply.Solutions) != 0 {
		t.Fatalf("%+v", p)
	}
	round := 1
	for at := 2; at < len(s.draft.Items); at++ {
		p = s.step(a, "next", at, s.rightAnswer(at), round)
		round = 0
		if x := p.Reply.Progress.Issue; x != nil {
			t.Fatalf("question %d %s: %s", at+1, s.draft.Items[at].Type, x.Message)
		}
		for _, n := range p.Reply.Load {
			if file(n) != 200 {
				t.Fatalf("question %d: file %s is missing", at+1, doc.Files[n])
			}
		}
		if p.Reply.Progress.AwaitContinue {
			p = s.step(a, "continue", at)
		}
	}
	r := p.Reply.Progress.Result
	if !r.Submitted || r.Recap == nil || r.Recap.Pending != 1 {
		t.Fatalf("%+v", r)
	}
	if code, data := s.submit(a, "x"); code != 200 || data["receipt_id"] == "" {
		t.Fatalf("hand in: %d %v", code, data)
	}
	s.grade()
	if code, data := s.submit(a, "x"); code != 200 || data["deduplicated"] != true {
		t.Fatalf("sent again after a lost reply: %d %v", code, data)
	}
	var score, most float64
	if err := db.DB.QueryRow(`SELECT skor,skor_maks FROM hasil_tes WHERE status='submitted'`).Scan(&score, &most); err != nil {
		t.Fatal(err)
	}
	// 15 questions of 6 points, without the one that was passed over; the essay waits.
	if most != 90 || score != 90-6-1 {
		t.Fatalf("%v of %v", score, most)
	}
	if n := s.count(`SELECT count(*) FROM hasil_tes_detail WHERE question_id=?`, s.draft.Items[1].ID) + s.count(`SELECT count(*) FROM exam_step`); n != 0 {
		t.Fatalf("%d rows of what does not count are left", n)
	}
}

func TestStepsSurviveALostReply(t *testing.T) {
	s := newStepSchool(t)
	a := s.start("dev-A")
	s.load(a)
	s.step(a, "begin", -1)
	save := func(text preview.Answer) { s.step(a, "save", 0, text) }
	save(s.wrongAnswer(0))
	save(s.rightAnswer(0))
	if n := s.count(`SELECT count(*) FROM exam_step`); n != 2 {
		t.Fatalf("%d rows; an answer on the screen takes one", n)
	}
	event := map[string]any{"action": "next", "id": s.draft.Items[0].ID, "answers": map[string]any{s.draft.Items[0].ID: s.rightAnswer(0)}}
	n := s.n
	code, one := s.post(a, n, event)
	// The server restarts before the page hears of it.
	s.intake = submission.NewIntakeService(db.DB)
	SetSubmissionIntake(s.intake, nil)
	again, two := s.post(a, n, event)
	if code != 200 || again != 200 || two.Stale || two.Reply.Progress.Review == nil || one.Next != two.Next || two.Reply.Progress.Index != 0 || len(two.Reply.Solutions) != 1 {
		t.Fatalf("%d %+v\n%d %+v", code, one, again, two)
	}
	rows := s.count(`SELECT count(*) FROM exam_step`)
	// An old tab, or a request that was long on its way.
	for _, late := range []int64{1, n} {
		if code, old := s.post(a, late, map[string]any{"action": "save", "id": s.draft.Items[0].ID, "answers": map[string]any{s.draft.Items[0].ID: s.wrongAnswer(0)}}); code != 200 || !old.Stale || old.Reply.All == nil {
			t.Fatalf("%d %+v", code, old)
		}
	}
	if s.count(`SELECT count(*) FROM exam_step`) != rows {
		t.Fatal("an old event was taken")
	}
	// Opening the page again shows the same place, with what was right.
	if x := s.load(a); !x.Reply.Progress.AwaitContinue || len(x.Reply.All.Past) != 1 || x.Reply.All.Answers[s.draft.Items[0].ID].Option != s.rightAnswer(0).Option {
		t.Fatalf("%+v", x)
	}
	for _, bad := range []map[string]any{{"action": "back"}, {"action": "begin", "identity": "x"}, {"action": "next", "points": 5}} {
		if code, _ := s.post(a, s.n, bad); code != 400 {
			t.Fatalf("%v: %d", bad, code)
		}
	}
}

func TestQuestionTimeStopsWhileTheStudentCannotGoOn(t *testing.T) {
	s := newStepSchool(t)
	a := s.start("dev-A")
	s.load(a)
	s.step(a, "begin", -1)
	left := func(what string, d copyDevice, lo, hi time.Duration) {
		t.Helper()
		if x := s.load(d); x.Reply.Left < lo.Milliseconds() || x.Reply.Left > hi.Milliseconds() {
			t.Fatalf("%s: %v ms left", what, x.Reply.Left)
		}
	}
	s.pass(10 * time.Second)
	left("running", a, 47*time.Second, 50*time.Second)
	s.exec(`UPDATE cek_login SET locked=1`)
	s.pass(5 * time.Minute)
	if code, _ := s.post(a, s.n, map[string]any{"action": "poll"}); code != 403 {
		t.Fatalf("locked: %d", code)
	}
	s.exec(`UPDATE cek_login SET locked=0`)
	left("after the lock", a, 47*time.Second, 50*time.Second)
	// The server goes off for an hour; its last sign of life was three seconds before.
	if err := submission.Beat(context.Background(), db.DB, time.Now()); err != nil {
		t.Fatal(err)
	}
	s.pass(40 * time.Minute)
	if err := submission.Resume(context.Background(), db.DB, time.Now()); err != nil {
		t.Fatal(err)
	}
	left("after the server was off", a, 45*time.Second, 50*time.Second)
	// Another device takes over after two minutes.
	if code, _ := s.supervise("transfer-device", `{"peserta_id":101,"session_id":1,"reason":"HP mati"}`); code != 200 {
		t.Fatal(code)
	}
	s.pass(2 * time.Minute)
	b := s.start("dev-B")
	left("on the other device", b, 45*time.Second, 50*time.Second)
	if code, _ := s.post(a, s.n, map[string]any{"action": "poll"}); code != 409 {
		t.Fatalf("the old device: %d", code)
	}
	// Without a reason the time runs out, and who comes back reads so.
	s.pass(time.Minute)
	if x := s.load(b); !x.Reply.Progress.AwaitContinue || x.Reply.Progress.Review == nil || x.Reply.Progress.Review.State != "blank" {
		t.Fatalf("%+v", x.Reply.Progress)
	}
}

// The server hands in an attempt at any moment, and with more time it goes on from there.
func TestStepsAreCollectedAndGoOn(t *testing.T) {
	for name, c := range map[string]struct {
		play      func(s *stepSchool, a copyDevice)
		collected int
		score     float64
		index     int
	}{
		"before the first answer": {func(s *stepSchool, a copyDevice) {}, 0, 0, 0},
		"an answer on the screen": {func(s *stepSchool, a copyDevice) { s.step(a, "save", 0, s.rightAnswer(0)) }, 1, 6, 0},
		"reading what was right":  {func(s *stepSchool, a copyDevice) { s.step(a, "next", 0, s.rightAnswer(0)) }, 1, 6, 0},
		"in the second try": {func(s *stepSchool, a copyDevice) {
			s.step(a, "next", 0, s.rightAnswer(0))
			s.step(a, "continue", 0)
			s.step(a, "next", 2, preview.Answer{IDs: s.rightAnswer(2).IDs[:1]}, 0)
			s.step(a, "save", 2, s.rightAnswer(2), 1)
		}, 1, 6 + 6 - 1, 2},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStepSchool(t)
			a := s.start("dev-A")
			s.load(a)
			s.step(a, "begin", -1)
			c.play(s, a)
			s.left(10)
			if code, _ := s.post(a, s.n, map[string]any{"action": "poll"}); code != 403 {
				t.Fatalf("after the end: %d", code)
			}
			if n := s.collect(); n != c.collected {
				t.Fatalf("collected %d", n)
			}
			if c.collected == 0 {
				return
			}
			s.grade()
			var score float64
			if err := db.DB.QueryRow(`SELECT skor FROM hasil_tes`).Scan(&score); err != nil || score != c.score {
				t.Fatalf("%v, %v", score, err)
			}
			s.exec(`UPDATE exam_session SET durasi_menit=90`)
			if n, err := s.intake.ReopenExtended(context.Background(), time.Now()); n != 1 || err != nil {
				t.Fatal(n, err)
			}
			b := s.start("dev-A")
			x := s.load(b)
			if x.Reply.Progress.Index != c.index || x.Reply.Progress.TimedOutItem != "" {
				t.Fatalf("%+v", x.Reply.Progress)
			}
		})
	}
}
