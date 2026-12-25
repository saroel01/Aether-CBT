package soal

import (
	"encoding/json"
	"math/rand/v2"
	"strings"
	"testing"
)

func items(names ...string) []Item {
	out := make([]Item, len(names))
	for i, n := range names {
		out[i] = Item{HTML: n, Label: n}
	}
	return out
}

func gap(i int) Part { return Part{Gap: &i} }

func sample() *Document {
	return &Document{Title: "Uji", Files: []string{"data/images/a.png", "data/images/b.png"}, Questions: []Question{
		{ID: "id-single", Type: TypeSingle, Shuffle: true, Points: 5, Options: items("a", "b", "c", "d"), Media: []Media{{Kind: "image", File: 1}}},
		{ID: "id-order", Type: TypeOrder, Points: 5, Options: items("satu", "dua", "tiga", "empat")},
		{ID: "id-match", Type: TypeMatch, Points: 5, Targets: items("k1", "k2"), Options: items("r1", "r2", "lebih")},
		{ID: "id-select", Type: TypeSelect, Shuffle: true, Points: 5, Text: [][]Part{{{HTML: "x"}, gap(0), gap(1)}}, Lists: [][]string{{"p", "q"}, {"r", "s", "t"}}},
		{ID: "id-place", Type: TypePlace, Points: 5, Options: items("o1", "o2"), Targets: items("t1", "t2")},
		{ID: "id-info", Type: TypeInfo, HTML: "Bacaan"},
		{ID: "id-text", Type: TypeText, Points: 5},
	}, Groups: []Group{{Questions: []int{0, 1, 2, 3, 4, 5, 6}}}}
}

// Whatever order a student sees, the same answer in words must reach the server.
func TestAnswersFollowTheShownOrder(t *testing.T) {
	doc := sample()
	random := rand.New(rand.NewPCG(1, 2))
	for range 200 {
		paper := NewPaper(doc, random.Perm)
		sheet, ok := paper.Sheet(doc)
		if !ok {
			t.Fatal("paper does not fit its own document")
		}
		find := func(q int, name string) int {
			for i, o := range sheet.Questions[q].Options {
				if o.HTML == name {
					return i
				}
			}
			t.Fatalf("option %q is not shown", name)
			return -1
		}
		choose := func(gap int, name string) int {
			for i, o := range sheet.Questions[3].Lists[gap] {
				if o == name {
					return i
				}
			}
			t.Fatalf("list option %q is not shown", name)
			return -1
		}
		place := []int{-1, -1}
		place[find(4, "o2")] = 0
		detail, refused, err := Compose(doc, paper, []Answer{
			{Picks: []int{find(0, "c")}},
			{Order: []int{find(1, "dua"), find(1, "satu"), find(1, "empat"), find(1, "tiga")}},
			{Slots: []int{find(2, "lebih"), find(2, "r2")}},
			{Slots: []int{choose(0, "q"), choose(1, "t")}},
			{Slots: place},
			{},
			{Text: "  Uap   air "},
		})
		if err != nil || len(refused) > 0 {
			t.Fatal(refused, err)
		}
		var d Detail
		if err := json.Unmarshal([]byte(detail), &d); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, q := range d.Questions {
			got = append(got, q.Words())
		}
		want := "c|1. dua; 2. satu; 3. empat; 4. tiga|k1 - lebih; k2 - r2|q; t|o2 - t1|Uap air"
		if strings.Join(got, "|") != want {
			t.Fatalf("answers = %q", got)
		}
		// Read back, the stored record stands where the student left it.
		var again []Answer
		for i, item := range paper.Items {
			q := &doc.Questions[item.Question]
			a := Answer{}
			for _, row := range d.Questions {
				if row.ID == q.ID {
					a = item.Shown(q, q.Restore(row))
				}
			}
			again = append(again, a)
			if q.Type == TypeOrder && sheet.Questions[i].Options[a.Order[0]].HTML != "dua" {
				t.Fatalf("first in order = %+v", a)
			}
		}
		if second, _, err := Compose(doc, paper, again); err != nil || second != detail {
			t.Fatalf("restored answers = %s, %v", second, err)
		}
	}
}

func TestSheetGivesNothingAway(t *testing.T) {
	doc := sample()
	sorted := 0
	for seed := range uint64(300) {
		paper := NewPaper(doc, rand.New(rand.NewPCG(seed, 9)).Perm)
		sheet, _ := paper.Sheet(doc)
		raw, err := json.Marshal(sheet)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "id-") || strings.Contains(string(raw), "abel") {
			t.Fatalf("sheet names questions: %s", raw)
		}
		if len(sheet.Files) != 1 || sheet.Files[0] != 1 {
			t.Fatalf("files = %v", sheet.Files)
		}
		if o := sheet.Questions[1].Options; o[0].HTML == "satu" && o[1].HTML == "dua" && o[2].HTML == "tiga" {
			sorted++
		}
	}
	if sorted > 0 {
		t.Fatalf("the right order was shown %d times", sorted)
	}
}

func TestDrawTakesPartOfAGroup(t *testing.T) {
	doc := sample()
	doc.Groups = []Group{{Draw: 2, Questions: []int{0, 1, 2}}, {Draw: 9, Questions: []int{3, 4}}}
	if doc.Drawn() != 4 {
		t.Fatalf("Drawn = %d, want the 4 a student gets", doc.Drawn())
	}
	seen := map[int]bool{}
	for seed := range uint64(50) {
		p := NewPaper(doc, rand.New(rand.NewPCG(seed, 1)).Perm)
		if len(p.Items) != 4 || p.Items[2].Question != 3 || p.Items[3].Question != 4 {
			t.Fatalf("paper = %+v", p.Items)
		}
		seen[p.Items[0].Question] = true
	}
	if len(seen) != 3 {
		t.Fatalf("questions drawn first: %v", seen)
	}
}

func TestImpossibleAnswersCountAsEmpty(t *testing.T) {
	doc := sample()
	doc.Questions = append(doc.Questions, Question{ID: "h", Type: TypeHotspot, Limit: 1})
	paper := &Paper{Items: []PaperItem{{Question: 0}, {Question: 1}, {Question: 2}, {Question: 3}, {Question: 4}, {Question: 7}}}
	for name, answers := range map[string][]Answer{
		"two picks":         {{Picks: []int{0, 1}}},
		"unknown option":    {{Picks: []int{4}}},
		"negative option":   {{Picks: []int{-1}}},
		"part of an order":  {{}, {Order: []int{0, 1}}},
		"repeated step":     {{}, {Order: []int{0, 0, 1, 2}}},
		"option used twice": {{}, {}, {Slots: []int{1, 1}}},
		"extra gap":         {{}, {}, {}, {Slots: []int{0, 0, 0}}},
		"unknown target":    {{}, {}, {}, {}, {Slots: []int{5}}},
		"point outside":     {{}, {}, {}, {}, {}, {Points: [][2]float64{{1.2, 0}}}},
		"too many points":   {{}, {}, {}, {}, {}, {Points: [][2]float64{{0, 0}, {.1, .1}}}},
	} {
		detail, refused, err := Compose(doc, paper, answers)
		if err != nil || len(refused) != 1 || refused[0] != len(answers) || strings.Contains(detail, `"answered":true`) {
			t.Errorf("%s: refused %v, err %v, %s", name, refused, err, detail)
		}
	}
	// One bad answer leaves the others alone, and too many answers do no harm.
	detail, refused, err := Compose(doc, paper, append([]Answer{{Picks: []int{9}}, {Order: []int{3, 2, 1, 0}}}, make([]Answer, 9)...))
	if err != nil || len(refused) != 1 || strings.Count(detail, `"answered":true`) != 1 {
		t.Errorf("refused %v, err %v, %s", refused, err, detail)
	}
}
