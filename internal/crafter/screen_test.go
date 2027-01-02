package crafter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/saroel01/aether-cbt/internal/crafter/presentation"
	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
	"github.com/saroel01/aether-cbt/internal/soal"
)

func screenOf(t *testing.T, doc *soal.Document, paper *soal.Paper) (*Screen, []int) {
	t.Helper()
	out, files, err := doc.Screen(paper)
	if err != nil {
		t.Fatal(err)
	}
	return out.(*Screen), files
}

func clone(t *testing.T, d quiz.Draft) (out quiz.Draft) {
	t.Helper()
	raw, err := json.Marshal(d)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Two quizzes that differ only in what the teacher must keep secret give the same page: the key,
// how answers are judged, and every order in which the teacher happened to write things.
func TestTheScreenHoldsNoKey(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for _, name := range samples {
		s := open(t, name)
		doc := s.Document()
		paper, err := doc.Arrange(1, "0000beef")
		if err != nil {
			t.Fatal(err)
		}
		here, _ := screenOf(t, doc, paper)
		want, _ := json.Marshal(here)

		other := &Source{Manifest: s.Manifest, Draft: clone(t, s.Draft)}
		moved := map[string][]int{} // the old place of every option
		for _, q := range other.Draft.Items {
			for i := range q.Options {
				q.Options[i].Why = nil
			}
			q.Key, q.Solution, q.Tags, q.Migration, q.MigrationScore = "", nil, nil, nil, ""
			if q.Essay != nil {
				q.Essay.Rubric = "lain"
			}
			if q.Statements != nil {
				for i := range q.Statements.Rows {
					q.Statements.Rows[i].Key, q.Statements.Rows[i].Why = "", nil
				}
			}
			if i := q.Interaction; i != nil {
				i.Keys, i.Accept, i.Low, i.High, i.Rect, i.TrueID = nil, nil, "", "", nil, ""
				i.Tolerance, i.NumericOp, i.MatchCase, i.Partial = "", "", false, false
				for n := range i.Slots {
					v := &i.Slots[n]
					v.Key, v.Accept, v.Alternatives = "", "", nil
					r.Shuffle(len(v.Allowed), func(a, b int) { v.Allowed[a], v.Allowed[b] = v.Allowed[b], v.Allowed[a] })
				}
			}
			if z := q.Spatial; z != nil {
				for n := range z.Zones {
					if q.Type == "hotspot" { // as many areas, in other places
						z.Zones[n].Points, z.Zones[n].Label = []int{1, 2, 3, 4}, ""
					} else {
						z.Zones[n].Wrong = !z.Zones[n].Wrong
					}
				}
				r.Shuffle(len(z.Zones), func(a, b int) { z.Zones[a], z.Zones[b] = z.Zones[b], z.Zones[a] })
				if z.Drag != nil {
					b := z.Drag.Bindings
					r.Shuffle(len(b), func(x, y int) { b[x], b[y] = b[y], b[x] })
				}
			}
			order := r.Perm(len(q.Options))
			moved[q.ID] = order
			if q.Type == "selectLists" || q.Type == "statementTable" || q.Type == "likert" {
				continue // shown in the order the teacher chose, or compared by TestScreenAnswers
			}
			options := slices.Clone(q.Options)
			ids := make([]string, len(order))
			for i, at := range order {
				ids[i] = options[at].ID
			}
			q.Slide = quiz.SlideInOrder(q, ids) // the first option keeps the first place on a slide
			for i, at := range order {
				q.Options[i] = options[at]
			}
		}
		twin := other.Document()
		same := *paper
		same.Items = slices.Clone(paper.Items)
		for i, item := range same.Items {
			q := &doc.Questions[item.Question]
			back := func(list []int) []int {
				out := make([]int, 0, len(list))
				for _, at := range list {
					out = append(out, slices.Index(moved[q.ID], at))
				}
				return out
			}
			switch q.Type {
			case soal.TypePlace:
				same.Items[i].Targets = back(item.Targets)
			case soal.TypeSingle, soal.TypeTrueFalse, soal.TypeMultiple, soal.TypeOrder, soal.TypeMatch, soal.TypeWords:
				if len(item.Options) == 0 {
					t.Fatalf("%s %s: no order of its own", name, q.Type)
				}
				same.Items[i].Options = back(item.Options)
			}
		}
		there, _ := screenOf(t, twin, &same)
		got, _ := json.Marshal(there)
		if !bytes.Equal(got, want) {
			at := 0
			for at < min(len(got), len(want)) && got[at] == want[at] {
				at++
			}
			from := max(0, at-200)
			t.Errorf("%s: the page differs:\n%s\n%s", name, want[from:min(len(want), at+200)], got[from:min(len(got), at+200)])
		}
		for _, word := range []string{"correctOptionId", "solution", "rubric", "\"tags\"", "paperText", "\"why\"", "\"accept", "\"keys\"", "\"wrong\""} {
			if strings.Contains(string(want), word) {
				t.Errorf("%s: the page holds %s", name, word)
			}
		}
	}
}

// Every file the page asks for is one the student may read, and the questions are those of the sheet.
func TestTheScreenFollowsTheSheet(t *testing.T) {
	for _, name := range samples {
		s := open(t, name)
		doc := s.Document()
		for n := range 20 {
			paper, err := doc.Arrange(1, fmt.Sprintf("%08x", n))
			if err != nil {
				t.Fatal(err)
			}
			sheet, _ := paper.Sheet(doc)
			screen, files := screenOf(t, doc, paper)
			used := []int{}
			for _, f := range screen.Files {
				used = append(used, f.File)
			}
			slices.Sort(used)
			if !slices.Equal(slices.Compact(used), files) {
				t.Fatalf("%s: files %v, listed %v", name, used, files)
			}
			for _, f := range files {
				if !paper.Shows(doc, f) {
					t.Fatalf("%s: file %d is refused", name, f)
				}
			}
			questions := 0
			for _, q := range sheet.Questions {
				if q.Type != soal.TypeInfo {
					questions++
				}
			}
			if len(screen.At) != questions || len(screen.View.Items) != questions || !slices.IsSorted(screen.At) {
				t.Fatalf("%s: %v for %d questions", name, screen.At, questions)
			}
			for i, v := range screen.View.Items {
				if doc.Questions[paper.Items[screen.At[i]].Question].ID != v.ID {
					t.Fatalf("%s: question %d is another one", name, i)
				}
				if v.Passage != nil && v.Passage.Alone {
					if _, ok := screen.Pages[v.Passage.ID]; !ok {
						t.Fatalf("%s: the page %s has no place", name, v.Passage.ID)
					}
				}
			}
			for id := range screen.View.Delivery.Openings {
				if _, ok := screen.Pages[id]; !ok {
					t.Fatalf("%s: the opening %s has no place", name, id)
				}
			}
			rules := screen.View.Delivery
			if rules.Pages.Identity || rules.Pages.Terminals != nil || rules.Pages.Result != "" || rules.Reveal != "" {
				t.Fatalf("%s: %+v", name, rules.Pages)
			}
		}
	}
}

type pair struct {
	Question presentation.Item `json:"question"`
	Sheet    soal.Answer       `json:"sheet"`   // positions on the student's sheet
	Crafter  json.RawMessage   `json:"crafter"` // the same answer on Crafter's page
}

// The browser translates between both pages. What it must arrive at is written here by the code
// that grades; web/tests/crafter-answers.test.ts reads the file.
func TestScreenAnswers(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	count, out := map[string]int{}, []pair{}
	for _, name := range samples {
		doc := open(t, name).Document()
		for n := range 12 {
			paper, err := doc.Arrange(1, fmt.Sprintf("%08x", n))
			if err != nil {
				t.Fatal(err)
			}
			sheet, _ := paper.Sheet(doc)
			screen, _ := screenOf(t, doc, paper)
			answers := make([]soal.Answer, len(sheet.Questions))
			for i := range sheet.Questions {
				answers[i] = guess(r, &sheet.Questions[i])
			}
			raw, refused, err := soal.Compose(doc, paper, answers)
			if err != nil || len(refused) > 0 {
				t.Fatal(refused, err)
			}
			var detail soal.Detail
			if err := json.Unmarshal([]byte(raw), &detail); err != nil {
				t.Fatal(err)
			}
			for i, v := range screen.View.Items {
				if count[v.Type] >= 6 {
					continue
				}
				count[v.Type]++
				out = append(out, pair{v, answers[screen.At[i]], detail.Questions[i].Crafter})
			}
		}
	}
	if len(count) != 15 {
		t.Errorf("%d types of questions: %v", len(count), count)
	}
	got, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	got = append(bytes.ReplaceAll(got, []byte(`{"question"`), []byte("\n{\"question\"")), '\n')
	file := filepath.Join("..", "..", "web", "tests", "crafter-answers.json")
	if os.Getenv("AETHER_WRITE") != "" {
		if err := os.WriteFile(file, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")), got) {
		t.Errorf("crafter-answers.json is out of date (%v); run AETHER_WRITE=1 go test ./internal/crafter -run TestScreenAnswers", err)
	}
}

// Lists that leave the order of their options open do not show how the teacher wrote them.
func TestMergedListsKeepNoSourceOrder(t *testing.T) {
	q := quiz.Question{Options: []quiz.Option{{ID: "c"}, {ID: "a"}, {ID: "d"}, {ID: "b"}},
		Interaction: &quiz.Interaction{Slots: []quiz.Slot{{Allowed: []string{"a", "b"}}, {Allowed: []string{"c", "d"}}}}}
	shown := func(q *quiz.Question) (ids string) {
		var lists [][]int
		for _, want := range [][]string{{"b", "a"}, {"c", "d"}} {
			var list []int
			for i, s := range q.Interaction.Slots {
				if i != len(lists) {
					continue
				}
				for _, id := range want {
					for at, own := range allowed(q, s) {
						if q.Options[own].ID == id {
							list = append(list, at)
						}
					}
				}
			}
			lists = append(lists, list)
		}
		for _, at := range merged(q, lists) {
			ids += q.Options[at].ID
		}
		return ids
	}
	first := shown(&q)
	slices.Reverse(q.Options)
	if second := shown(&q); first != second || first != "bacd" {
		t.Fatalf("%q and %q", first, second)
	}
}
