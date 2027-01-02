package handlers

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/crafter/preview"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/submission"
)

// words is an answer to the first question that is still on the screen.
func (s *stepSchool) words(a preview.Answer) map[string]any {
	id := s.draft.Items[0].ID
	return map[string]any{"action": "save", "id": id, "answers": map[string]any{id: a}}
}

// handIn hands in from a device that still holds its last words.
func (s *stepSchool) handIn(d copyDevice, held any) (int, map[string]any) {
	s.t.Helper()
	body, _ := json.Marshal(map[string]any{"attempt_token": d.token, "no_id": "2026101", "answers": []any{}, "held": held})
	code, data, _ := s.call("POST", "/api/exam/submit", string(body), "X-Aether-Client-Protocol", "2")
	return code, data
}

func (s *stepSchool) score() (score float64) {
	s.t.Helper()
	if err := db.DB.QueryRow(`SELECT skor FROM hasil_tes`).Scan(&score); err != nil {
		s.t.Fatal(err)
	}
	return score
}

// What a student wrote while the phone was offline is not lost when the time ends.
func TestLastWordsComeWithTheHandIn(t *testing.T) {
	for name, late := range map[string]int{"in time": -20, "in the grace": 2} {
		t.Run(name, func(t *testing.T) {
			s := newStepSchool(t)
			a := s.start("dev-A")
			s.load(a)
			s.step(a, "begin", -1)
			s.left(late)
			if code, data := s.handIn(a, s.words(s.rightAnswer(0))); code != 200 || data["receipt_id"] == "" {
				t.Fatalf("%d %v", code, data)
			}
			s.grade()
			if got := s.score(); got != 6 {
				t.Fatalf("score %v", got)
			}
		})
	}
	// Far too late it does not count by itself, and a supervisor sees it.
	t.Run("after the grace", func(t *testing.T) {
		s := newStepSchool(t)
		a := s.start("dev-A")
		s.load(a)
		s.step(a, "begin", -1)
		s.step(a, "save", 0, s.wrongAnswer(0))
		s.left(10)
		code, data := s.handIn(a, s.words(s.rightAnswer(0)))
		if code != 202 || data["quarantine_reason"] == "" {
			t.Fatalf("%d %v", code, data)
		}
		s.grade()
		if got := s.score(); got != 0 {
			t.Fatalf("score %v", got)
		}
		if again, two := s.handIn(a, s.words(s.rightAnswer(0))); again != 202 || two["receipt_id"] != data["receipt_id"] {
			t.Fatalf("sent again: %d %v", again, two)
		}
	})
	t.Run("the same as the server has", func(t *testing.T) {
		s := newStepSchool(t)
		a := s.start("dev-A")
		s.load(a)
		s.step(a, "begin", -1)
		s.step(a, "save", 0, s.rightAnswer(0))
		s.left(10)
		if code, data := s.handIn(a, s.words(s.rightAnswer(0))); code != 200 {
			t.Fatalf("%d %v", code, data)
		}
	})
	t.Run("nonsense", func(t *testing.T) {
		s := newStepSchool(t)
		a := s.start("dev-A")
		s.load(a)
		s.step(a, "begin", -1)
		s.step(a, "save", 0, s.rightAnswer(0))
		if code, data := s.handIn(a, map[string]any{"action": "back"}); code != 200 {
			t.Fatalf("%d %v", code, data)
		}
		s.grade()
		if got := s.score(); got != 6 {
			t.Fatalf("score %v", got)
		}
	})
}

// After the end the answer on the screen still counts, and no other question is opened.
func TestNothingNewOpensAfterTheEnd(t *testing.T) {
	s := newStepSchool(t)
	a := s.start("dev-A")
	s.load(a)
	s.step(a, "begin", -1)
	s.step(a, "save", 0, s.wrongAnswer(0))
	s.left(2)
	id := s.draft.Items[0].ID
	code, out := s.post(a, s.n, map[string]any{"action": "next", "id": id, "answers": map[string]any{id: s.rightAnswer(0)}})
	if code != 403 || len(out.Reply.Solutions) != 0 {
		t.Fatalf("%d %+v", code, out)
	}
	for _, action := range []string{"continue", "skip", "poll", "open"} {
		if code, _ := s.post(a, s.n+1, map[string]any{"action": action, "id": id}); code != 403 {
			t.Fatalf("%s: %d", action, code)
		}
	}
	s.left(10)
	if n := s.collect(); n != 1 {
		t.Fatalf("collected %d", n)
	}
	s.grade()
	if got := s.score(); got != 6 {
		t.Fatalf("score %v", got)
	}
}

func playUntilKilled(t *testing.T, kill func(s *stepSchool)) (string, int) {
	s := newStepSchool(t)
	a := s.start("dev-A")
	s.load(a)
	s.step(a, "begin", -1)
	kill(s)
	s.step(a, "save", 0, s.wrongAnswer(0))
	kill(s)
	s.step(a, "next", 0, s.rightAnswer(0))
	kill(s)
	s.step(a, "continue", 0)
	s.step(a, "next", 2, preview.Answer{IDs: s.rightAnswer(2).IDs[:1]}, 0)
	kill(s)
	s.step(a, "next", 2, s.rightAnswer(2), 1)
	kill(s)
	x := s.load(a).Reply
	x.Left = 0
	raw, _ := json.Marshal(x)
	return string(raw), s.count(`SELECT count(*) FROM exam_step`)
}

// A server that was killed goes on from the same place, whether it was before an event was
// stored or after the answer to it.
func TestStepsGoOnAfterTheServerWasKilled(t *testing.T) {
	play := func(kill func(s *stepSchool)) (seen string, rows int) {
		t.Run("", func(t *testing.T) { seen, rows = playUntilKilled(t, kill) }) // each closes its own database
		return
	}
	restart := func(s *stepSchool) {
		s.intake = submission.NewIntakeService(db.DB)
		SetSubmissionIntake(s.intake, nil)
	}
	one, rows := play(func(*stepSchool) {})
	two, again := play(restart)
	// The disk refuses an event: the page hears of it and sends it again.
	three, refused := play(func(s *stepSchool) {
		s.exec(`CREATE TRIGGER full BEFORE UPDATE ON exam_answer_copy BEGIN SELECT RAISE(ABORT,'disk full'); END`)
		id := s.draft.Items[0].ID
		var token string
		if err := db.DB.QueryRow(`SELECT attempt_token FROM cek_login`).Scan(&token); err != nil {
			t.Fatal(err)
		}
		before := s.count(`SELECT COALESCE(max(at_ms),0)+count(*) FROM exam_step`)
		if code, _ := s.post(copyDevice{token: token}, s.n, map[string]any{"action": "save", "id": id, "answers": map[string]any{id: preview.Answer{}}}); code == 200 && s.count(`SELECT COALESCE(max(at_ms),0)+count(*) FROM exam_step`) != before {
			t.Error("stored on a full disk")
		}
		s.exec(`DROP TRIGGER full`)
	})
	if one != two || one != three || rows != again || rows != refused {
		t.Fatalf("%d %s\n%d %s\n%d %s", rows, one, again, two, refused, three)
	}
}

// A supervisor closes an attempt at practice: nothing that was answered disappears.
func TestSupervisorClosesPractice(t *testing.T) {
	for _, mode := range []string{"saved", "close"} {
		t.Run(mode, func(t *testing.T) {
			s := newStepSchool(t)
			a := s.start("dev-A")
			s.load(a)
			s.step(a, "begin", -1)
			s.step(a, "next", 0, s.rightAnswer(0))
			if code, data := s.supervise("force-submit", `{"peserta_id":101,"session_id":1,"mode":"`+mode+`","reason":"HP mati"}`); code != 200 {
				t.Fatalf("%d %v", code, data)
			}
			if code, _ := s.post(a, s.n, map[string]any{"action": "poll"}); code == 200 {
				t.Fatal("it still runs")
			}
			if mode == "close" {
				if n := s.count(`SELECT count(*) FROM submission_intake WHERE status='pending_review' AND quarantine_reason=?`, submission.ServerCopyReason); n != 1 {
					t.Fatalf("%d wait", n)
				}
				return
			}
			s.grade()
			if got := s.score(); got != 6 {
				t.Fatalf("score %v", got)
			}
		})
	}
	t.Run("the session ends", func(t *testing.T) {
		s := newStepSchool(t)
		a := s.start("dev-A")
		s.load(a)
		s.step(a, "begin", -1)
		s.step(a, "save", 0, s.rightAnswer(0))
		s.exec(`UPDATE exam_session SET waktu_mulai=datetime('now','-3 hours'),waktu_selesai=datetime('now','-10 minutes')`)
		if err := releaseEndedAttempt(context.Background(), 1, 101, 2); err != nil {
			t.Fatal(err)
		}
		s.grade()
		if got := s.score(); got != 6 {
			t.Fatalf("score %v", got)
		}
	})
}

// An attempt that was locked when it was handed in keeps the time of its question.
func TestLockedPracticeKeepsItsTimeWhenItOpensAgain(t *testing.T) {
	s := newStepSchool(t)
	a := s.start("dev-A")
	s.load(a)
	s.step(a, "begin", -1)
	s.step(a, "save", 0, s.rightAnswer(0))
	s.exec(`UPDATE cek_login SET locked=1`)
	if code, _ := s.post(a, s.n, map[string]any{"action": "poll"}); code != 403 {
		t.Fatal(code)
	}
	s.pass(3 * time.Minute)
	s.left(10)
	if n := s.collect(); n != 1 {
		t.Fatalf("collected %d", n)
	}
	s.grade()
	s.exec(`UPDATE exam_session SET durasi_menit=90`)
	if n, err := s.intake.ReopenExtended(context.Background(), time.Now()); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	x := s.load(s.start("dev-A"))
	if x.Reply.Left < 50_000 || x.Reply.Left > 60_000 || x.Reply.Progress.AwaitContinue {
		t.Fatalf("%d ms left, %+v", x.Reply.Left, x.Reply.Progress)
	}
	if n := s.count(`SELECT count(*) FROM exam_step_pause WHERE to_ms IS NULL`); n != 0 {
		t.Fatalf("%d pauses are open", n)
	}
}

// Points for an essay come on top of what the tries cost.
func TestEssayOfPracticeKeepsTheCostOfTries(t *testing.T) {
	s := newStepSchool(t)
	s.app.Put("/essay", func(c *fiber.Ctx) error {
		c.Locals("tenant_id", 1)
		c.Locals("role", "admin")
		c.Locals("user_id", 1)
		return GradeEssayAnswer(c)
	})
	s.exec(`INSERT OR IGNORE INTO users(id,tenant_id,username,password_hash,role,is_active) VALUES(1,1,'admin','x','admin',1)`)
	a := s.start("dev-A")
	s.load(a)
	s.step(a, "begin", -1)
	s.step(a, "next", 0, s.rightAnswer(0))
	s.step(a, "continue", 0)
	s.step(a, "next", 2, preview.Answer{IDs: s.rightAnswer(2).IDs[:1]}, 0)
	round := 1
	for at := 2; at < len(s.draft.Items); at++ {
		p := s.step(a, "next", at, s.rightAnswer(at), round)
		if round = 0; p.Reply.Progress.AwaitContinue {
			s.step(a, "continue", at)
		}
	}
	if code, data := s.handIn(a, nil); code != 200 {
		t.Fatalf("%d %v", code, data)
	}
	s.grade()
	before := s.score()
	var first float64
	if err := db.DB.QueryRow(`SELECT json_extract(response_json,'$.first') FROM hasil_tes_detail WHERE question_id=?`, s.draft.Items[2].ID).Scan(&first); err != nil || first <= 0 || first >= 1 {
		t.Errorf("one right pick of two was worth %v on the first try: %v", first, err)
	}
	var id, most int
	if err := db.DB.QueryRow(`SELECT id,max_points FROM hasil_tes_detail WHERE question_type='essayQuestion'`).Scan(&id, &most); err != nil {
		t.Fatal(err)
	}
	for version, points := range []int{most, most - 2} {
		body, _ := json.Marshal(map[string]any{"detail_id": id, "version": version, "awarded_points": points, "reason": "Diperiksa lagi"})
		if code, data, resp := s.call("PUT", "/essay", string(body)); code != 200 {
			t.Fatal(code, data, resp.Status)
		}
		if got := s.score(); got != before+float64(points) {
			t.Fatalf("%v, want %v", got, before+float64(points))
		}
	}
}
