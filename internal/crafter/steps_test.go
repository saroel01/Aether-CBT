package crafter

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/saroel01/aether-cbt/internal/crafter/preview"
	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
	"github.com/saroel01/aether-cbt/internal/soal"
)

// practice turns a sample into practice with every rule that only practice has.
func practice(t *testing.T, name, reveal string, random *rand.Rand) *Source {
	t.Helper()
	s := open(t, name)
	out, err := quiz.Apply(s.Draft, quiz.Edit{Op: "style", Kind: quiz.Practice, Field: reveal})
	if err != nil {
		t.Fatal(err)
	}
	d := out.Draft
	d.Packs = nil
	yes := true
	if d.Flow.Items == nil {
		d.Flow.Items = map[string]quiz.Rule{}
	}
	for _, q := range d.Items {
		rule := d.Flow.Items[q.ID]
		if random.IntN(3) == 0 {
			n := 20 + random.IntN(20)
			rule.Seconds = &n
		}
		if !d.SurveyItem(q.ID) && q.Type != "essay" {
			if random.IntN(2) == 0 {
				n := 3
				rule.Tries = &n
			} else {
				rule.NoLimit = &yes
			}
			wrong, again := 2, 1
			rule.Penalty, rule.RetryPenalty = &wrong, &again
		}
		if random.IntN(3) == 0 {
			rule.Skip = &yes
		}
		d.Flow.Items[q.ID] = rule
	}
	s.Draft = d
	return s
}

// typed answers a question at random, sometimes with its key.
func typed(random *rand.Rand, s *Source, doc *soal.Document, item soal.PaperItem) preview.Answer {
	q := &doc.Questions[item.Question]
	src := s.Draft.Items[slices.IndexFunc(s.Draft.Items, func(x *quiz.Question) bool { return x.ID == q.ID })]
	if src.Type == "essay" {
		return preview.Answer{Text: "uraian " + fmt.Sprint(random.IntN(9))}
	}
	a := preview.Answer{}
	if random.IntN(3) == 0 && !s.Draft.SurveyItem(src.ID) && src.Max != nil {
		k := preview.Judge(quiz.Practice, preview.Keys(s.Draft, src), a, preview.Cost{}, 0).Key
		a.Option, a.IDs, a.Rows, a.Confirmed = k.Option, k.IDs, k.Rows, src.Type == "sequence"
		if len(k.Accept) > 0 {
			a.Text = k.Accept[0]
		}
		if k.Number != nil {
			a.Text, a.Unit = k.Number.Low, k.Number.Unit
		}
		return a
	}
	option := func() string { return src.Options[random.IntN(len(src.Options))].ID }
	switch src.Type {
	case "multipleChoice", "trueFalse":
		a.Option = option()
	case "multipleResponse":
		a.IDs = []string{option()}
	case "sequence":
		for _, i := range random.Perm(len(src.Options)) {
			a.IDs = append(a.IDs, src.Options[i].ID)
		}
		a.Confirmed = true
	case "shortAnswer":
		a.Text = "entah"
	case "numeric":
		a.Text, a.Unit = "12", src.Interaction.Unit
	case "hotspot":
		if src.Spatial != nil && (src.Spatial.CoverAll || src.Spatial.Layered) {
			a.Points = [][]int{{random.IntN(10000), random.IntN(10000)}}
		} else {
			a.Point = []int{random.IntN(10000), random.IntN(10000)}
		}
	case quiz.StatementTable, "likert":
		t := tableOf(src)
		a.Rows = map[string]string{}
		for _, r := range t.rows {
			a.Rows[r.ID] = t.columns[random.IntN(len(t.columns))].ID
		}
	default:
		a.Rows = map[string]string{}
		for _, slot := range src.Interaction.Slots {
			if src.Type == "fillBlanks" {
				a.Rows[slot.ID] = "entah"
			} else {
				a.Rows[slot.ID] = slot.Allowed[random.IntN(len(slot.Allowed))]
			}
		}
	}
	return a
}

func TestSteps(t *testing.T) {
	// Much more than the engine needs: what the server adds to it is played as well.
	rounds := uint64(300)
	if v, err := strconv.ParseUint(os.Getenv("AETHER_TEST_STEP_ROUNDS"), 10, 64); err == nil {
		rounds = v
	}
	scored, timeouts, late, shifts := uint64(0), 0, 0, 0
	for seed := range rounds {
		random := rand.New(rand.NewPCG(seed, 11))
		name := samples[seed%uint64(len(samples))]
		reveal := []string{"outcome", "own", "full"}[random.IntN(3)]
		s := practice(t, name, reveal, random)
		doc := s.Document()
		if doc.Steps == nil {
			t.Fatal("no steps")
		}
		paper, err := doc.Arrange(0, fmt.Sprintf("%08x", random.Uint32()))
		if err != nil {
			t.Fatal(name, err)
		}
		begin := func() *steps {
			x, err := doc.Steps(paper)
			if err != nil {
				t.Fatal(name, err)
			}
			return x.(*steps)
		}
		x, now := begin(), time.Unix(9000, 0)
		type entry struct {
			raw  []byte
			at   time.Time
			save bool
			back time.Duration // the server gave time back
		}
		log := []entry{}
		// hidden checks that a reply only holds what the student has reached.
		hidden := func(all bool) *StepReply {
			reply, err := x.Reply(now, all)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(reply)
			over := x.over()
			for _, id := range x.ids {
				src := x.p.items[id]
				if !slices.Contains(x.marks.Open, x.at[id]) {
					for _, o := range src.Options {
						if strings.Contains(string(raw), o.ID) {
							t.Fatalf("%s seed %d: an option of a question that is not open yet", name, seed)
						}
					}
				}
				r := reply.(*StepReply)
				if !slices.Contains(over, id) && (r.Solutions[id] != nil || r.Whys[id] != nil || r.Progress.Review != nil && r.Progress.Review.ID == id) {
					t.Fatalf("%s seed %d: an explanation too early", name, seed)
				}
			}
			p := *paper
			marks := x.State().Steps
			p.Steps = &marks
			for _, n := range reply.(*StepReply).Load {
				if !p.Shows(doc, n) {
					t.Fatalf("%s seed %d: file %s is told of but not given", name, seed, doc.Files[n])
				}
			}
			open := map[int]bool{}
			for _, at := range marks.Open {
				q := doc.Questions[paper.Items[at].Question]
				for _, n := range append(slices.Concat(q.Files(), q.ScreenFiles), doc.ScreenFiles...) {
					open[n] = true
				}
				if q.Passage != nil {
					for _, m := range doc.Passages[*q.Passage].Media {
						open[m.File] = true
					}
				}
			}
			for _, id := range over {
				src, a := x.p.items[id], x.place.Answers[id]
				own := func(part string) bool {
					return a.Option == part || slices.Contains(a.IDs, part) || a.Rows[part] != ""
				}
				for part := range reply.(*StepReply).Whys[id] {
					if reveal != "full" && !own(part) {
						t.Fatalf("%s seed %d: an explanation of what the student did not answer", name, seed)
					}
				}
				told := []*quiz.Content{}
				if reveal == "full" && src.Solution != nil {
					told = append(told, src.Solution)
				}
				for part, c := range src.Whys() {
					if reveal == "full" || reveal == "own" && own(part) {
						told = append(told, c)
					}
				}
				for _, c := range told {
					eachAsset(*c, func(asset string) {
						f, _ := x.p.media(nil).find(asset)
						open[f.File] = true
					})
				}
			}
			for n := range doc.Files {
				if p.Shows(doc, n) && !open[n] {
					t.Fatalf("%s seed %d: file %s too early", name, seed, doc.Files[n])
				}
			}
			return reply.(*StepReply)
		}
		for n := 0; n < 600 && !x.place.Done; n++ {
			now = now.Add(time.Duration(random.IntN(8000)) * time.Millisecond)
			if random.IntN(12) == 0 { // the student was locked out meanwhile
				back := time.Duration(random.IntN(60_000)) * time.Millisecond
				now = now.Add(back)
				x.Shift(back)
				log = append(log, entry{back: back})
				shifts++
			}
			if end := x.last.Deadline; end > 0 && random.IntN(6) == 0 { // sent in time, slow on its way
				if at := time.UnixMilli(end).Add(time.Duration(random.IntN(4000)) * time.Millisecond); at.After(now) {
					now = at
					late++
				}
			}
			id := x.ids[min(x.place.Index, len(x.ids)-1)]
			ev := map[string]any{"action": []string{"begin", "poll", "save", "next", "next", "continue", "stop", "skip", "open"}[random.IntN(9)], "id": id, "round": x.place.Round}
			if ev["action"] == "save" || ev["action"] == "next" {
				ev["answers"] = map[string]any{id: typed(random, s, doc, paper.Items[x.at[id]])}
			}
			raw, _ := json.Marshal(ev)
			kept, err := x.Do(raw, now)
			if err != nil {
				t.Fatal(err)
			}
			if x.last.TimedOutItem != "" {
				timeouts++
			}
			// As the server keeps them: a newer save takes the place of the one before.
			if kept != soal.KeptNot {
				if n := len(log); kept == soal.KeptSave && n > 0 && log[n-1].save {
					log = log[:n-1]
				}
				log = append(log, entry{raw, now, kept == soal.KeptSave, 0})
			} else if random.IntN(4) == 0 { // a server that still has the attempt in its memory
				one, _ := x.Reply(now, true)
				x.Again()
				two, _ := x.Reply(now, true)
				if a, b := one.(*StepReply), two.(*StepReply); a.Progress.Index != b.Progress.Index || a.Progress.AwaitContinue != b.Progress.AwaitContinue || !reflect.DeepEqual(a.Items, b.Items) {
					t.Fatalf("%s seed %d: another place\n%+v\n%+v", name, seed, a.Progress, b.Progress)
				}
			}
			if n%7 == 0 {
				hidden(false)
				hidden(true)
			}
		}
		again := begin()
		for _, e := range log {
			if e.back > 0 {
				again.Shift(e.back)
				continue
			}
			if e.raw == nil {
				continue
			}
			if _, err := again.Do(e.raw, e.at); err != nil {
				t.Fatal(err)
			}
		}
		one, _ := json.Marshal([]any{x.place, x.State()})
		two, _ := json.Marshal([]any{again.place, again.State()})
		if string(one) != string(two) {
			t.Fatalf("%s seed %d\n%s\n%s", name, seed, one, two)
		}
		if !x.place.Done {
			continue
		}
		last := hidden(false)
		p := *paper
		marks := x.State().Steps
		p.Steps = &marks
		got, detail := grade(t, s.Key(doc), doc, &p, x.State().Answers)
		want := 0
		for _, item := range last.Progress.Result.Items {
			if item.State == "waiting" {
				continue
			}
			if item.Earned != nil {
				want += *item.Earned - item.Penalty
			}
		}
		if got.Score != float64(max(0, want)) {
			raw, _ := json.Marshal(detail)
			t.Fatalf("%s seed %d: %v here, %d in the engine\n%s", name, seed, got.Score, want, raw)
		}
		if n := last.Progress.Result.Max; n != nil && got.MaxScore != float64(*n) {
			t.Fatalf("%s seed %d: most %v here, %d in the engine", name, seed, got.MaxScore, *n)
		}
		scored++
	}
	t.Logf("%d attempts, %d to the end, %d questions out of time, %d answers near the end of it, %d times given back", rounds, scored, timeouts, late, shifts)
	if scored < rounds/2 || timeouts < 20 || late < 20 || shifts < 20 {
		t.Fatal("too few attempts came to an end")
	}
}

func BenchmarkSteps(b *testing.B) {
	t := &testing.T{}
	s := practice(t, "ujian", "full", rand.New(rand.NewPCG(1, 1)))
	doc := s.Document()
	paper, _ := doc.Arrange(0, "00000001")
	for b.Loop() {
		x, err := doc.Steps(paper)
		if err != nil {
			b.Fatal(err)
		}
		for range 60 {
			_, _ = x.Do([]byte(`{"action":"begin"}`), time.Unix(1, 0))
		}
		_, _ = x.Reply(time.Unix(2, 0), true)
	}
}
