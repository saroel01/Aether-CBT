package crafter

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/soal"
)

// The samples in testdata were exported by Crafter (tests/acceptance/halaman/contoh there).
var samples = []string{"ujian", "slide", "suara", "ujian-nilai", "judul-hasil"}

func unpack(t *testing.T, name string) string {
	t.Helper()
	z, err := zip.OpenReader(filepath.Join("testdata", name+".zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	dir := t.TempDir()
	for _, f := range z.File {
		target := filepath.Join(dir, filepath.FromSlash(f.Name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(r)
		if err == nil {
			err = os.WriteFile(target, raw, 0o644)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func open(t *testing.T, name string) *Source {
	t.Helper()
	dir := unpack(t, name)
	s, err := Open(dir)
	if err != nil {
		t.Fatal(name, err)
	}
	if err := s.Verify(dir); err != nil {
		t.Fatal(name, err)
	}
	return s
}

func grade(t *testing.T, key *ispring.AnswerKey, doc *soal.Document, paper *soal.Paper, answers []soal.Answer) (ispring.GradeResult, soal.Detail) {
	t.Helper()
	raw, refused, err := soal.Compose(doc, paper, answers)
	if err != nil || len(refused) > 0 {
		t.Fatal("compose", refused, err)
	}
	report, err := ispring.ParseDetailedResults(raw)
	if err != nil {
		t.Fatal(err)
	}
	var d soal.Detail
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		t.Fatal(err)
	}
	return ispring.Grade(key, report), d
}

// stored is the key as it comes back from the database.
func stored(t *testing.T, key *ispring.AnswerKey) *ispring.AnswerKey {
	t.Helper()
	raw, err := json.Marshal(key)
	if err != nil {
		t.Fatal(err)
	}
	out, err := ispring.ReadKey(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTheKeyEarnsEveryPoint(t *testing.T) {
	kinds := map[string]bool{}
	for _, name := range samples {
		s := open(t, name)
		for _, f := range s.Check().Findings {
			if f.Severity == ispring.SeverityError {
				t.Errorf("%s: %+v", name, f)
			}
		}
		doc := s.Document()
		key := stored(t, s.Key(doc))
		for n := range 40 {
			paper, err := doc.Arrange(1, fmt.Sprintf("%08x", n*7919))
			if err != nil {
				t.Fatal(name, err)
			}
			if _, ok := paper.Sheet(doc); !ok {
				t.Fatal(name, "sheet")
			}
			answers := make([]soal.Answer, len(paper.Items))
			essays := 0.0
			for i, item := range paper.Items {
				q := &doc.Questions[item.Question]
				kinds[q.Type] = true
				kq, scored := key.Question(q.ID)
				if !scored {
					continue
				}
				if q.Type == soal.TypeEssay {
					answers[i].Text, essays = "Karena", essays+q.Points
					continue
				}
				a := ispring.Solve(q, kq).Shown(item, q).Answer
				switch q.Type {
				case soal.TypeText:
					a.Text = kq.Correct[0]
				case soal.TypeNumber:
					a.Text, a.Unit = kq.Crafter.Interaction.Low, kq.Crafter.Interaction.Unit
				case soal.TypeHotspot:
					for _, z := range kq.Areas {
						if z.Correct && len(a.Points) < max(1, q.Limit) {
							a.Points = append(a.Points, [2]float64{z.Box[0] + z.Box[2]/2, z.Box[1] + z.Box[3]/2})
						}
					}
				}
				answers[i] = a
			}
			r, _ := grade(t, key, doc, paper, answers)
			if r.Score != key.MaxScore-essays || r.MaxScore != key.MaxScore {
				for _, q := range r.Questions {
					if q.AwardedPoints != q.MaxPoints {
						t.Logf("%s %q: %v of %v, answer %s", q.Type, q.Text, q.AwardedPoints, q.MaxPoints, q.Crafter)
					}
				}
				t.Fatalf("%s: %v of %v (key %v, essays %v)", name, r.Score, r.MaxScore, key.MaxScore, essays)
			}
		}
	}
	for _, kind := range types {
		if !kinds[kind] {
			t.Errorf("no sample holds %s", kind)
		}
	}
}

// What a student entered comes back in the same places when the result is read.
func TestAnswersComeBackAsEntered(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, name := range samples {
		s := open(t, name)
		doc := s.Document()
		key := stored(t, s.Key(doc))
		for n := range 60 {
			paper, err := doc.Arrange(1, fmt.Sprintf("%08x", n))
			if err != nil {
				t.Fatal(err)
			}
			sheet, _ := paper.Sheet(doc)
			answers := make([]soal.Answer, len(sheet.Questions))
			for i := range sheet.Questions {
				answers[i] = guess(r, &sheet.Questions[i])
			}
			result, detail := grade(t, key, doc, paper, answers)
			if result.Score < 0 || result.Score > result.MaxScore {
				t.Fatalf("%s: score %v of %v", name, result.Score, result.MaxScore)
			}
			at := 0
			for i, item := range paper.Items {
				q := &doc.Questions[item.Question]
				if q.Type == soal.TypeInfo {
					continue
				}
				got, want := item.Shown(q, q.Restore(detail.Questions[at])), answers[i]
				at++
				if q.Type == soal.TypeHotspot {
					for k := range want.Points {
						for side := range 2 {
							if d := got.Points[k][side] - want.Points[k][side]; d > .0002 || d < -.0002 {
								t.Fatalf("point %v became %v", want.Points[k], got.Points[k])
							}
						}
					}
					continue
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("%s, %s %q: entered %+v, read %+v", name, q.Type, q.Plain, want, got)
				}
			}
		}
	}
}

func guess(r *rand.Rand, q *soal.Question) (a soal.Answer) {
	n := len(q.Options)
	switch q.Type {
	case soal.TypeSingle, soal.TypeTrueFalse:
		a.Picks = []int{r.IntN(n)}
	case soal.TypeMultiple:
		for i := range n {
			if r.IntN(2) == 0 && (q.Limit == 0 || len(a.Picks) < q.Limit) || i == n-1 && len(a.Picks) == 0 {
				a.Picks = append(a.Picks, i)
			}
		}
	case soal.TypeOrder:
		a.Order = r.Perm(n)
	case soal.TypeTable:
		for range q.Targets {
			a.Slots = append(a.Slots, r.IntN(n))
		}
	case soal.TypeSelect:
		for _, list := range q.Lists {
			a.Slots = append(a.Slots, r.IntN(len(list)))
		}
	case soal.TypeMatch, soal.TypeWords:
		places := len(q.Targets)
		if q.Type == soal.TypeWords {
			places = q.Gaps()
		}
		order := r.Perm(n)
		for i := range places {
			if i < n {
				a.Slots = append(a.Slots, order[i])
			} else {
				a.Slots = append(a.Slots, -1)
			}
		}
	case soal.TypePlace:
		room := make([]int, len(q.Targets))
		for i := range room {
			room[i] = q.Targets[i].Limit
		}
		for range n {
			at := r.IntN(len(room))
			if room[at] == 0 {
				at = -1
			} else {
				room[at]--
			}
			a.Slots = append(a.Slots, at)
		}
	case soal.TypeBlanks:
		for i := range q.Gaps() {
			a.Texts = append(a.Texts, fmt.Sprint("isi ", i))
		}
	case soal.TypeText, soal.TypeEssay:
		a.Text = "jawaban saya"
	case soal.TypeNumber:
		if a.Text = "12,5"; q.Unit {
			a.Unit = "cm"
		}
	case soal.TypeHotspot:
		for range max(1, min(3, q.Limit)) {
			a.Points = append(a.Points, [2]float64{r.Float64(), r.Float64()})
		}
	}
	return a
}

// Nothing a student receives may tell which answer is right.
func TestTheSheetHoldsNoKey(t *testing.T) {
	for _, name := range samples {
		s := open(t, name)
		doc := s.Document()
		paper, err := doc.Arrange(1, "0000beef")
		if err != nil {
			t.Fatal(err)
		}
		sheet, _ := paper.Sheet(doc)
		raw, err := json.Marshal(sheet)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range s.Draft.Items {
			ids := []string{q.ID, q.Key}
			for _, o := range q.Options {
				ids = append(ids, o.ID)
			}
			if i := q.Interaction; i != nil {
				for _, slot := range i.Slots {
					ids = append(ids, slot.ID)
				}
			}
			for _, id := range ids {
				if id != "" && strings.Contains(string(raw), id) {
					t.Fatalf("%s: the sheet holds %s", name, id)
				}
			}
		}
	}
}

func TestPackages(t *testing.T) {
	s := open(t, "ujian-nilai")
	d, err := quiz.SetPackCount(func() quiz.Draft { c := s.Draft; p := *c.Play; p.Draw = ""; c.Play = &p; return c }(), 3)
	if err != nil {
		t.Fatal(err)
	}
	s.Draft = d
	doc := s.Document()
	if len(doc.Packs) != 3 || doc.Packs[1] != "Paket B" {
		t.Fatal(doc.Packs)
	}
	first, err := doc.Arrange(2, "")
	if err != nil {
		t.Fatal(err)
	}
	again, _ := doc.Arrange(2, "")
	if first.Pack != 2 || !reflect.DeepEqual(first, again) {
		t.Fatal("the same package gives the same paper")
	}
	for _, pack := range []int{0, 4} {
		if _, err := doc.Arrange(pack, ""); err == nil {
			t.Fatal("there is no package", pack)
		}
	}
}

func TestWhatCannotBeRead(t *testing.T) {
	change := func(file string, edit func(string) string) error {
		dir := unpack(t, "ujian-nilai")
		name := filepath.Join(dir, file)
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(edit(string(raw))), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err = Open(dir)
		return err
	}
	swap := func(from, to string) func(string) string {
		return func(s string) string {
			if !strings.Contains(s, from) {
				t.Fatalf("no %s", from)
			}
			return strings.Replace(s, from, to, 1)
		}
	}
	for name, c := range map[string]struct {
		file, from, to string
		want           error
	}{
		"newer rules":     {manifestFile, `"crafter-1"`, `"crafter-2"`, ErrUpdate},
		"newer format":    {manifestFile, `"1.0"`, `"2.0"`, ErrUpdate},
		"unknown ability": {manifestFile, `"requiredFeatures": []`, `"requiredFeatures": ["steps-9"]`, ErrUpdate},
		"another file":    {manifestFile, `"aether-quiz"`, `"lain"`, ErrDamaged},
		"edited quiz":     {Entry, `"title"`, `"titel"`, ErrDamaged},
	} {
		if err := change(c.file, swap(c.from, c.to)); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	huge := unpack(t, "ujian")
	if err := os.Truncate(filepath.Join(huge, Entry), maxQuiz+1); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(huge); !errors.Is(err, ErrDamaged) {
		t.Errorf("huge quiz: %v", err)
	}
	dir := unpack(t, "ujian")
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	picture := filepath.Join(dir, filepath.FromSlash(mediaPath(s.Draft.Assets[0])))
	if err := os.Truncate(picture, 10); err != nil {
		t.Fatal(err)
	}
	if err := s.Verify(dir); !errors.Is(err, ErrDamaged) {
		t.Errorf("cut picture: %v", err)
	}
}

func TestTurnedPictures(t *testing.T) {
	for _, turn := range []int{0, 90, 180, 270} {
		s := &quiz.Spatial{Crop: []int{1000, 2000, 5000, 4000}, Rotation: turn}
		for _, p := range [][2]int{{1000, 2000}, {6000, 6000}, {2500, 5000}} {
			at := shown(s, float64(p[0]), float64(p[1]))
			if back := source(s, at); back[0] != p[0] || back[1] != p[1] {
				t.Errorf("%d: %v became %v through %v", turn, p, back, at)
			}
		}
	}
	// A quarter turn to the right brings the lower left corner to the upper left.
	if at := shown(&quiz.Spatial{Crop: []int{0, 0, 10000, 10000}, Rotation: 90}, 0, 10000); at != [2]float64{0, 0} {
		t.Error(at)
	}
}

// The order on the screen of a question whose own order is the answer differs between students,
// also when the teacher switched mixing off.
func TestNoOrderGivesTheKeyAway(t *testing.T) {
	s := open(t, "ujian")
	doc := s.Document()
	seen := map[string]map[string]int{}
	const draws = 60
	for i := range draws {
		paper, err := doc.Arrange(0, fmt.Sprintf("%08x", i))
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range paper.Items {
			q := doc.Questions[item.Question]
			order := item.Options
			switch q.Type {
			case soal.TypePlace:
				order = item.Targets
			case soal.TypeOrder, soal.TypeMatch, soal.TypeWords:
			default:
				continue
			}
			if seen[q.Type] == nil {
				seen[q.Type] = map[string]int{}
			}
			seen[q.Type][fmt.Sprint(order)]++
			if len(order) > 2 && slices.IsSorted(order) {
				t.Errorf("%s shows its own order", q.Type)
			}
		}
	}
	if len(seen) != 4 {
		t.Fatal("the sample lacks a type", seen)
	}
	for kind, orders := range seen {
		for order, n := range orders {
			if n > draws*2/3 {
				t.Errorf("%s: order %s in %d of %d papers", kind, order, n, draws)
			}
		}
	}
}

func TestWelcomePage(t *testing.T) {
	doc := open(t, "ujian").Document()
	paper, err := doc.Arrange(0, "00000001")
	if err != nil {
		t.Fatal(err)
	}
	page := doc.Questions[paper.Items[0].Question]
	if page.Type != soal.TypeInfo || page.HTML != "<p><b>Petunjuk</b></p><p>Kerjakan sendiri.</p><p>Baca soal sampai selesai.</p>" {
		t.Errorf("%+v", page)
	}
	if doc := open(t, "suara").Document(); doc.Questions[0].Type == soal.TypeInfo {
		t.Error("a quiz without instructions has no such page")
	}
}

func TestTypedNumbers(t *testing.T) {
	for in, want := range map[string]string{"1.000,5": "1000,5", "1,000.5": "1000.5", " − 3,5 ": "-3,5", "1.5": "1.5", "-": "-"} {
		if got := number(in); got != want {
			t.Errorf("number(%q) = %q", in, got)
		}
	}
}
