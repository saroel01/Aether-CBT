package crafter

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/saroel01/aether-cbt/internal/crafter/preview"
	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/soal"
)

// abilitySource is the sample test in two parts, or the same questions as one long test.
func abilitySource(t *testing.T, staged, drawn bool) *Source {
	t.Helper()
	s := open(t, "kemampuan")
	apply := func(x quiz.Edit) {
		out, err := quiz.Apply(s.Draft, x)
		if err != nil {
			t.Fatal(x, err)
		}
		s.Draft = out.Draft
	}
	switch {
	case !staged:
		apply(quiz.Edit{Op: "ability", Kind: "fixed"})
	case drawn: // a short Part 1, and sets that draw some of their questions
		apply(quiz.Edit{Op: "composeAbility", Draws: []int{6, 6}})
	}
	return s
}

func rightAnswer(s *Source, src *quiz.Question) preview.Answer {
	k := preview.Judge(quiz.Exam, preview.Keys(s.Draft, src), preview.Answer{}, preview.Cost{}, 0).Key
	a := preview.Answer{Option: k.Option, IDs: k.IDs, Rows: k.Rows}
	if k.Number != nil {
		a.Text, a.Unit = k.Number.Low, k.Number.Unit
	}
	return a
}

// TestAbilityIsCrafters plays thousands of made-up attempts here and in Crafter's own engine.
// The set that follows and everything that is said at the end must be the same.
func TestAbilityIsCrafters(t *testing.T) {
	sources := []*Source{abilitySource(t, true, false), abilitySource(t, true, true), abilitySource(t, false, false)}
	type ready struct {
		s   *Source
		doc *soal.Document
		key *ispring.AnswerKey
	}
	list := []ready{}
	for _, s := range sources {
		doc := s.Document()
		raw, err := json.Marshal(s.Key(doc)) // as it is stored
		if err != nil {
			t.Fatal(err)
		}
		key, err := ispring.ReadKey(string(raw))
		if err != nil || !doc.Ability || key.Ability == nil {
			t.Fatal(err)
		}
		list = append(list, ready{s, doc, key})
	}
	routes, edges, exact := map[int]int{}, map[string]int{}, map[string]int{}
	for seed := range uint64(3000) {
		random := rand.New(rand.NewPCG(seed, 5))
		x := list[seed%uint64(len(list))]
		s, doc, key := x.s, x.doc, x.key
		src := map[string]*quiz.Question{}
		for _, q := range s.Draft.Items {
			src[q.ID] = q
		}
		code := fmt.Sprintf("%08x", random.Uint32())
		paper, err := doc.Arrange(0, code)
		if err != nil {
			t.Fatal(err)
		}
		a, err := quiz.DrawStudent(s.Draft, code, "")
		if err != nil {
			t.Fatal(err)
		}
		d := s.Draft
		flow := *d.Flow
		flow.Seconds = 600
		d.Flow = &flow
		run, issue := preview.StartAssigned(d, a)
		if issue != nil {
			t.Fatal(issue)
		}
		now := time.Unix(5000, 0)
		run.Event(preview.Event{Action: "begin"}, now)
		// The stronger a student, the fewer mistakes at higher levels; some leave much open.
		skill, open := 1.6*random.Float64()-0.1, random.Float64()*0.5
		if random.IntN(2) == 0 {
			open = 0
		}
		theirs, ours := map[string]preview.Answer{}, []soal.Answer{}
		answer := func() {
			for at := len(ours); at < len(paper.Items); at++ {
				item := paper.Items[at]
				q := &doc.Questions[item.Question]
				given := soal.Answer{}
				if q.Type == soal.TypeEssay {
					given.Text = "uraian"
					theirs[q.ID] = preview.Answer{Text: "uraian"}
				} else if q.Type != soal.TypeInfo && random.Float64() >= open {
					one := typed(random, s, doc, item)
					if random.Float64() < skill-0.4*float64(key.Ability.Of[q.ID]) {
						one = rightAnswer(s, src[q.ID])
					}
					raw, _ := json.Marshal(one)
					own, ok := q.Back(raw)
					if !ok {
						t.Fatal("answer", q.Type)
					}
					given = item.Shown(q, own)
					theirs[q.ID] = one
				}
				ours = append(ours, given)
			}
		}
		answer()
		late := random.IntN(4)
		expired := late == 0
		if paper.Part() == 1 && late != 1 {
			graded, _ := grade(t, key, doc, paper, ours)
			right := 0
			for _, q := range graded.Questions {
				if q.Status == "correct" {
					right++
				}
			}
			route := key.Ability.Route(right)
			part := len(paper.Items)
			// Nothing of the other sets, or of the one to come, can be read or fetched before.
			sealed(t, s, doc, paper)
			paper.Close(route, ours)
			sealed(t, s, doc, paper)
			run.Event(preview.Event{Action: "next", Answers: theirs}, now)
			clear(theirs) // Crafter refuses an answer to Part 1 from here on
			answer()
			if len(ours) <= part {
				t.Fatal("no second part")
			}
			// Part 1 is over: a changed answer to it changes nothing.
			ours[1+random.IntN(part-1)] = soal.Answer{}
		} else if paper.Part() == 1 {
			expired = true
		}
		var p preview.Progress
		if expired {
			run.Event(preview.Event{Action: "save", Answers: theirs}, now)
			p = run.Event(preview.Event{Action: "poll"}, now.Add(time.Hour))
		} else {
			p = run.Event(preview.Event{Action: "next", Answers: theirs}, now)
		}
		want := p.Result.Ability
		if want == nil {
			t.Fatalf("seed %d: Crafter has no result: %+v", seed, p.Issue)
		}
		detail, refused, err := soal.ComposeEnded(doc, paper, ours, expired)
		if err != nil || len(refused) > 0 {
			t.Fatal(refused, err)
		}
		report, err := ispring.ParseDetailedResults(detail)
		if err != nil {
			t.Fatal(err)
		}
		marks := []quiz.Mark{}
		for _, q := range ispring.Grade(key, report).Questions {
			marks = append(marks, quiz.Mark{ID: q.ID, Right: q.Status == "correct", Blank: q.AnswerState == ispring.AnswerStateEmpty})
		}
		how := soal.ReadAbility(detail)
		got := key.Outcome(marks, how)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d, expired %v:\nhere    %+v\nCrafter %+v", seed, expired, got, want)
		}
		routes[how.Route]++
		edges[got.Edge]++
		for _, l := range got.Levels {
			if 10*l.Right == 7*l.Of {
				exact["70%"]++
			}
			if 10*l.Right == 4*l.Of {
				exact["40%"]++
			}
		}
	}
	for n := range 4 {
		if routes[n] == 0 {
			t.Error("a way nobody went:", routes)
		}
	}
	if edges["late"] < 20 || edges["some"] == 0 || edges["none"] == 0 || edges["untested"] == 0 || exact["70%"] < 50 || exact["40%"] < 50 {
		t.Error("too few of a kind:", edges, exact)
	}
	t.Log(routes, edges, exact)
}

// sealed checks that a paper tells nothing of the questions that are not part of it yet.
func sealed(t *testing.T, s *Source, doc *soal.Document, paper *soal.Paper) {
	t.Helper()
	mine, files := map[int]bool{}, map[int]bool{}
	for _, item := range paper.Items {
		mine[item.Question] = true
		q := &doc.Questions[item.Question]
		for _, n := range slices.Concat(q.Files(), q.ScreenFiles, doc.ScreenFiles) {
			files[n] = true
		}
	}
	sheet, ok := paper.Sheet(doc)
	if !ok {
		t.Fatal("sheet")
	}
	screen, listed, err := doc.Screen(paper)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal([]any{sheet, screen})
	for i := range doc.Questions {
		if q := &doc.Questions[i]; !mine[i] && (strings.Contains(string(raw), q.ID) || q.Type != soal.TypeInfo && q.Type != soal.TypeEssay && strings.Contains(string(raw), q.Plain)) {
			t.Fatal("a question of another part is told:", q.Plain)
		}
	}
	for n := range doc.Files {
		if !files[n] && (paper.Shows(doc, n) || slices.Contains(listed, n) || slices.Contains(sheet.Files, n)) {
			t.Fatal("a file of another part can be fetched")
		}
	}
	for _, name := range []string{"Dasar", "Lanjut", "Olimpiade", "easy", "medium", "hard", `"parts"`, `"cuts"`, "ability"} {
		if strings.Contains(string(raw), name) {
			t.Fatal("the student could read how the test is built:", name)
		}
	}
}
