package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/soal"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
	"github.com/saroel01/aether-cbt/internal/submission"
)

// abilitySchool is the student of copySchool in a test of ability: nine questions for everybody,
// then five of one of three sets, then an essay.
type abilitySchool struct {
	*stepSchool
	doc *soal.Document
	key *ispring.AnswerKey
	rev int
}

func newAbilitySchool(t *testing.T) *abilitySchool {
	s := &abilitySchool{stepSchool: newSampleSchool(t, "kemampuan")}
	var err error
	if s.doc, err = soalpkg.LoadDocument(filepath.Join(soalStorageDir, "default", "pkg-kemampuan")); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := db.DB.QueryRow(`SELECT answer_key FROM soal_package`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if s.key, err = ispring.ReadKey(raw); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s *abilitySchool) paper() *soal.Paper {
	s.t.Helper()
	var raw string
	if err := db.DB.QueryRow(`SELECT paper FROM exam_paper`).Scan(&raw); err != nil {
		s.t.Fatal(err)
	}
	var p soal.Paper
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		s.t.Fatal(err)
	}
	return &p
}

// answers fills in what the student sees now, with this many right in the part that is open.
// The others stay empty.
func (s *abilitySchool) answers(right int) []soal.Answer {
	s.t.Helper()
	p := s.paper()
	out := make([]soal.Answer, len(p.Items))
	for i, item := range p.Items {
		q := &s.doc.Questions[item.Question]
		if i < partStart(p) || q.Type == soal.TypeInfo {
			continue
		}
		k, _ := s.key.Question(q.ID)
		if q.Type == soal.TypeEssay || right > 0 {
			out[i] = solved(q, k, item)
		}
		if q.Type != soal.TypeEssay {
			right--
		}
	}
	if right > 0 {
		s.t.Fatalf("%d questions too few", right)
	}
	return out
}

func (s *abilitySchool) body(part int, answers []soal.Answer) string {
	s.rev++
	raw, _ := json.Marshal(map[string]any{"rev": s.rev, "part": part, "answers": answers, "unsure": []bool{true}, "answered": 3, "total": 15, "index": 2})
	return string(raw)
}

func (s *abilitySchool) saveIn(d copyDevice, part int, answers []soal.Answer) int {
	s.t.Helper()
	code, _, _ := s.call("POST", "/api/exam/answers", s.body(part, answers), "X-Aether-Attempt", d.token)
	return code
}

func (s *abilitySchool) closePart(d copyDevice, answers []soal.Answer) int {
	s.t.Helper()
	code, _, _ := s.call("POST", "/api/exam/part", s.body(1, answers), "X-Aether-Attempt", d.token)
	s.rev++ // the server counts one on, and the page goes on from there
	return code
}

func (s *abilitySchool) handInPart(d copyDevice, part int, answers []soal.Answer, timeOver bool) (int, map[string]any) {
	s.t.Helper()
	raw, _ := json.Marshal(map[string]any{"attempt_token": d.token, "no_id": "2026101", "answers": answers, "part": part, "time_over": timeOver})
	code, data, _ := s.call("POST", "/api/exam/submit", string(raw), "X-Aether-Client-Protocol", "2")
	return code, data
}

type abilitySheet struct {
	Part  struct{ Part, From, Total int }
	Sheet struct{ Questions []map[string]any }
	Saved *struct {
		Answers []soal.Answer
		Index   int
		Rev     int
	}
}

func (s *abilitySchool) questions(d copyDevice) (out abilitySheet, raw string) {
	s.t.Helper()
	code, data, _ := s.call("GET", "/api/exam/content/questions", "", "Cookie", "aether_exam="+d.cookie)
	if code != 200 {
		s.t.Fatalf("questions: %d", code)
	}
	b, _ := json.Marshal(data)
	if err := json.Unmarshal(b, &out); err != nil {
		s.t.Fatal(err)
	}
	return out, string(b)
}

// hidden checks that nothing of the questions outside the paper can be read or fetched.
func (s *abilitySchool) hidden(d copyDevice) (closed int) {
	s.t.Helper()
	p := s.paper()
	mine := map[int]bool{}
	for _, item := range p.Items {
		mine[item.Question] = true
	}
	_, raw := s.questions(d)
	for i := range s.doc.Questions {
		if !mine[i] && strings.Contains(raw, s.doc.Questions[i].ID) {
			s.t.Fatal("a question of another set is told of")
		}
	}
	for n := range s.doc.Files {
		code, _, _ := s.call("GET", fmt.Sprintf("/api/exam/content/files/%d", n), "", "Cookie", "aether_exam="+d.cookie)
		if shows := p.Shows(s.doc, n); shows != (code == 200) {
			s.t.Fatalf("file %d: %d, in the paper %v", n, code, shows)
		} else if !shows {
			closed++
		}
	}
	return closed
}

// outcome is what the stored answers say after the worker scored them.
func (s *abilitySchool) outcome() *quiz.AbilityResult {
	s.t.Helper()
	s.grade()
	var detail string
	var id int64
	if err := db.DB.QueryRow(`SELECT id,detail_xml FROM hasil_tes`).Scan(&id, &detail); err != nil {
		s.t.Fatal(err)
	}
	out, err := submission.AbilityOf(context.Background(), db.DB, s.key, id, detail)
	if err != nil || out == nil {
		s.t.Fatal("no outcome", err)
	}
	return out
}

func TestAbilityInTwoParts(t *testing.T) {
	s := newAbilitySchool(t)
	a := s.start("dev-A")
	sheet, _ := s.questions(a)
	first := len(sheet.Sheet.Questions)
	if sheet.Part.Part != 1 || sheet.Part.From != 0 || sheet.Part.Total != 15 || first != 9 {
		t.Fatalf("%+v with %d questions", sheet.Part, first)
	}
	if s.hidden(a) < 3 {
		t.Fatal("the sets have pictures of their own")
	}
	one := s.answers(7) // of nine: the fewest that lead to the last set
	if code := s.saveIn(a, 1, one); code != 200 {
		t.Fatalf("save: %d", code)
	}
	if code := s.saveIn(a, 2, one); code != 412 {
		t.Fatalf("save of a part that is not open: %d", code)
	}
	for _, over := range []bool{false, true} { // and the clock of a device cannot be believed
		if code, _ := s.handInPart(a, 1, one, over); code != 412 {
			t.Fatalf("Part 1 handed in as the whole test: %d", code)
		}
	}
	if code := s.closePart(a, one); code != 200 {
		t.Fatalf("close: %d", code)
	}
	route := s.paper().Stage.Route
	if route != 3 {
		t.Fatalf("set %d after seven right answers", route)
	}
	// The reply got lost and the page asks again, with other answers.
	if code := s.closePart(a, s.answers(0)); code != 200 || s.paper().Stage.Route != route {
		t.Fatalf("close again: %d, set %d", code, s.paper().Stage.Route)
	}
	s.hidden(a)
	sheet, _ = s.questions(a)
	if sheet.Part.Part != 2 || sheet.Part.From != first || sheet.Part.Total != 15 || len(sheet.Sheet.Questions) <= first+5 || sheet.Saved == nil || sheet.Saved.Index != first {
		t.Fatalf("%+v %+v", sheet.Part, sheet.Saved)
	}
	if !reflect.DeepEqual(sheet.Saved.Answers[:first], one[:first]) {
		t.Fatal("the answers of Part 1 are not those handed in")
	}
	if code := s.saveIn(a, 1, one); code != 412 {
		t.Fatalf("a page that still shows Part 1 saves: %d", code)
	}
	two := s.answers(4) // with Part 1 changed to empty
	s.saveIn(a, 2, two)
	if sheet, _ = s.questions(a); !reflect.DeepEqual(sheet.Saved.Answers[:first], one[:first]) {
		t.Fatal("Part 1 was changed afterwards")
	}
	if code, _ := s.handInPart(a, 1, one, false); code != 412 {
		t.Fatalf("a page that still shows Part 1 hands in: %d", code)
	}
	if code, _ := s.handInPart(a, 2, two, false); code != 200 {
		t.Fatalf("hand in: %d", code)
	}
	out := s.outcome()
	if !out.Known || out.Right != 11 || out.Of != 14 {
		t.Fatalf("%+v", out)
	}
}

// However many pages send Part 1 at once, one of them decides and all see the same.
func TestPartOneClosesOnce(t *testing.T) {
	s := newAbilitySchool(t)
	a := s.start("dev-A")
	s.questions(a)
	bodies := []string{}
	for n := range 10 {
		bodies = append(bodies, s.body(1, s.answers(n)))
	}
	var group sync.WaitGroup
	codes := make([]int, len(bodies))
	for i, body := range bodies {
		group.Go(func() {
			codes[i], _, _ = s.call("POST", "/api/exam/part", body, "X-Aether-Attempt", a.token)
		})
	}
	group.Wait()
	p := s.paper()
	right := 0
	for i, item := range p.Items[:p.Stage.First] {
		if q := &s.doc.Questions[item.Question]; q.Type != soal.TypeInfo && !reflect.DeepEqual(p.Stage.Answers[i], soal.Answer{}) {
			right++
		}
	}
	for _, code := range codes {
		if code != 200 {
			t.Fatal(codes)
		}
	}
	if p.Stage.Route != s.key.Ability.Route(right) {
		t.Fatalf("set %d, but the answers that were kept have %d right", p.Stage.Route, right)
	}
}

func TestPartsFollowTheStudentToAnotherDevice(t *testing.T) {
	s := newAbilitySchool(t)
	a := s.start("dev-A")
	s.questions(a)
	one := s.answers(2)
	s.saveIn(a, 1, one)
	move := func(device string) copyDevice {
		if code, _ := s.supervise("transfer-device", `{"peserta_id":101,"session_id":1,"reason":"HP mati"}`); code != 200 {
			t.Fatalf("transfer: %d", code)
		}
		return s.start(device)
	}
	b := move("dev-B")
	if sheet, _ := s.questions(b); sheet.Part.Part != 1 || sheet.Saved == nil || !reflect.DeepEqual(sheet.Saved.Answers, one) {
		t.Fatal("Part 1 did not come along")
	}
	if code := s.closePart(a, s.answers(9)); code != 409 {
		t.Fatalf("the old device closes Part 1: %d", code)
	}
	if code := s.closePart(b, one); code != 200 {
		t.Fatalf("close: %d", code)
	}
	c := move("dev-C")
	sheet, _ := s.questions(c)
	if p := s.paper(); sheet.Part.Part != 2 || p.Stage.Route != 1 || !reflect.DeepEqual(sheet.Saved.Answers[:p.Stage.First], one) {
		t.Fatalf("%+v, set %d", sheet.Part, p.Stage.Route)
	}
	s.exec(`UPDATE cek_login SET locked=1`)
	if code := s.closePart(c, one); code != 403 {
		t.Fatalf("a locked student goes on: %d", code)
	}
}

// The time can be over in either part, and the answers can come in on four ways.
func TestAbilityWhenTheTimeIsOver(t *testing.T) {
	ways := map[string]func(s *abilitySchool, d copyDevice, part int, answers []soal.Answer){
		"clock": func(s *abilitySchool, d copyDevice, part int, answers []soal.Answer) {
			s.left(0)
			if part == 1 {
				if code := s.closePart(d, answers); code != 403 {
					s.t.Fatalf("Part 2 opens after the end: %d", code)
				}
			}
			for _, over := range []bool{true, false, true} { // sent again, also by an older page
				if code, _ := s.handInPart(d, part, answers, over); code != 200 {
					s.t.Fatalf("hand in: %d", code)
				}
			}
		},
		"fast clock": func(s *abilitySchool, d copyDevice, part int, answers []soal.Answer) {
			s.exec(`UPDATE cek_login SET login_time=?`, time.Now().UTC().Add(-59*time.Minute-30*time.Second).Format("2006-01-02 15:04:05"))
			if code, _ := s.handInPart(d, part, answers, true); code != 200 {
				s.t.Fatalf("hand in: %d", code)
			}
			s.left(0)
			if code, _ := s.handInPart(d, part, answers, true); code != 200 {
				s.t.Fatalf("hand in again: %d", code)
			}
		},
		"supervisor": func(s *abilitySchool, d copyDevice, part int, answers []soal.Answer) {
			s.exec(`UPDATE cek_login SET force_submit=1`)
			if code, _ := s.handInPart(d, part, answers, true); code != 200 {
				s.t.Fatalf("hand in: %d", code)
			}
			s.grade()
			// What a supervisor ended stays ended, although there was time left.
			if n, err := s.intake.ReopenExtended(context.Background(), time.Now()); err != nil || n != 0 {
				s.t.Fatalf("opened %d again, %v", n, err)
			}
		},
		"server": func(s *abilitySchool, d copyDevice, part int, answers []soal.Answer) {
			s.saveIn(d, part, answers)
			s.left(6)
			if n := s.collect(); n != 1 {
				s.t.Fatalf("collected %d", n)
			}
			if code, _ := s.handInPart(d, part, answers, true); code != 200 && code != 202 {
				s.t.Fatalf("the device comes later: %d", code)
			}
			if n := s.count(`SELECT count(*) FROM submission_intake WHERE status='quarantined'`); n != 0 {
				s.t.Fatal("the same answers wait for a decision")
			}
		},
	}
	for name, end := range ways {
		for part := 1; part <= 2; part++ {
			t.Run(fmt.Sprint(name, part), func(t *testing.T) {
				s := newAbilitySchool(t)
				a := s.start("dev-A")
				s.questions(a)
				answers := s.answers(5)
				if part == 2 {
					if code := s.closePart(a, answers); code != 200 {
						t.Fatalf("close: %d", code)
					}
					answers = s.paper().Settled(s.answers(4))
				}
				end(s, a, part, answers)
				if n := s.count(`SELECT count(*) FROM submission_intake`); n != 1 {
					t.Fatalf("%d hand-ins", n)
				}
				if out := s.outcome(); out.Known != (part == 2) {
					t.Fatalf("%+v", out)
				}
				var detail string
				if err := db.DB.QueryRow(`SELECT detail_xml FROM hasil_tes`).Scan(&detail); err != nil {
					t.Fatal(err)
				}
				if how := soal.ReadAbility(detail); !how.Expired || how.Route != s.paper().Stage.Route {
					t.Fatalf("%+v", how)
				}
			})
		}
	}
}

// Who gets more time after the clock handed in Part 1 goes on there and still gets Part 2.
func TestMoreTimeInPartOne(t *testing.T) {
	s := newAbilitySchool(t)
	a := s.start("dev-A")
	s.questions(a)
	one := s.answers(3)
	s.left(0)
	if code, _ := s.handInPart(a, 1, one, true); code != 200 {
		t.Fatalf("hand in: %d", code)
	}
	s.outcome()
	if n, err := s.intake.ReopenExtended(context.Background(), time.Now()); err != nil || n != 0 {
		t.Fatalf("opened %d again without more time, %v", n, err)
	}
	s.exec(`UPDATE exam_session SET durasi_menit=90`)
	if n, err := s.intake.ReopenExtended(context.Background(), time.Now()); err != nil || n != 1 {
		t.Fatalf("opened %d again, %v", n, err)
	}
	b := s.start("dev-A")
	if sheet, _ := s.questions(b); sheet.Part.Part != 1 || sheet.Saved == nil || !reflect.DeepEqual(sheet.Saved.Answers, one) {
		t.Fatalf("%+v: the answers are gone", sheet.Part)
	}
	if code := s.closePart(b, one); code != 200 {
		t.Fatalf("close: %d", code)
	}
	if code, _ := s.handInPart(b, 2, s.answers(5), false); code != 200 {
		t.Fatalf("hand in: %d", code)
	}
	if out := s.outcome(); !out.Known {
		t.Fatalf("%+v", out)
	}
}

// A device that was away while another one went on must not lose what it holds.
func TestPageOfPartOneAfterTheEnd(t *testing.T) {
	s := newAbilitySchool(t)
	a := s.start("dev-A")
	s.questions(a)
	one := s.answers(8)
	s.closePart(a, one) // the reply never arrived
	s.left(10)
	if code, _ := s.handInPart(a, 1, one, true); code != 200 && code != 202 {
		t.Fatalf("hand in: %d", code)
	}
	if n := s.count(`SELECT count(*) FROM submission_intake`); n != 1 {
		t.Fatalf("%d hand-ins", n)
	}
}

// An old page that was left open in Part 1 changes nothing of what another one did.
func TestOldPageOfPartOne(t *testing.T) {
	s := newAbilitySchool(t)
	a := s.start("dev-A")
	s.questions(a)
	old := s.body(1, s.answers(0))
	best := s.answers(9)
	if code := s.saveIn(a, 1, best); code != 200 {
		t.Fatalf("save: %d", code)
	}
	if code, _, _ := s.call("POST", "/api/exam/part", old, "X-Aether-Attempt", a.token); code != 412 || s.paper().Part() != 1 {
		t.Fatalf("older answers decide: %d", code)
	}
	if code := s.closePart(a, best); code != 200 || s.paper().Stage.Route != 3 {
		t.Fatalf("close: %d, %+v", code, s.paper().Stage)
	}
	two := s.paper().Settled(s.answers(4))
	if code := s.saveIn(a, 2, two); code != 200 {
		t.Fatalf("save: %d", code)
	}
	s.left(6)
	if n := s.collect(); n != 1 {
		t.Fatalf("collected %d", n)
	}
	s.grade()
	if code, _ := s.handInPart(a, 1, s.answers(0)[:9], true); code != 200 && code != 202 {
		t.Fatalf("the old page: %d", code)
	}
	s.exec(`UPDATE exam_session SET durasi_menit=90`)
	if n, err := s.intake.ReopenExtended(context.Background(), time.Now()); err != nil || n != 1 {
		t.Fatalf("opened %d again, %v", n, err)
	}
	b := s.start("dev-A")
	if sheet, _ := s.questions(b); sheet.Saved == nil || !reflect.DeepEqual(sheet.Saved.Answers, two) {
		t.Fatal("the answers of Part 2 are gone")
	}
}
