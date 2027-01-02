package crafter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/saroel01/aether-cbt/internal/crafter/presentation"
	"github.com/saroel01/aether-cbt/internal/crafter/preview"
	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
	"github.com/saroel01/aether-cbt/internal/soal"
)

// StepGrace is how late an answer may arrive that was sent before the time of its question was
// over, because of a slow network.
const StepGrace = 3 * time.Second

// steps is an attempt at practice, where the next question and what was right about the last
// one only come after the student went on. Crafter's own engine decides everything.
type steps struct {
	p     *printer
	paper *soal.Paper
	run   *preview.Run
	ids   []string
	at    map[string]int // question or page to read -> position in the paper
	place preview.Place
	last  preview.Progress
	marks soal.StepMarks
	fresh []string // questions that changed with the last event

	// The same of the last event that was kept.
	keptLast  preview.Progress
	keptFresh []string
}

// StepReply is what the student page receives. Only what the student has reached is in it.
type StepReply struct {
	Progress  preview.Progress                    `json:"progress"`
	Left      int64                               `json:"left,omitempty"` // of the question, in milliseconds
	Items     map[string]presentation.Item        `json:"items,omitempty"`
	Openings  map[string]*presentation.Passage    `json:"openings,omitempty"`
	Files     map[string]screenFile               `json:"files,omitempty"`
	Load      []int                               `json:"load,omitempty"` // numbers of these files
	Solutions map[string]*quiz.Content            `json:"solutions,omitempty"`
	Whys      map[string]map[string]*quiz.Content `json:"whys,omitempty"`
	All       *StepStart                          `json:"all,omitempty"`
}

// StepStart is what a page needs to begin, or to go on where the student was.
type StepStart struct {
	Screen  *Screen                   `json:"screen"`
	Started bool                      `json:"started"`
	Answers map[string]preview.Answer `json:"answers"`
	Read    []string                  `json:"read"`
	Past    []preview.ItemResult      `json:"past"`
	Pass    *quiz.Pass                `json:"pass,omitempty"`
	Scale   *quiz.GradeScale          `json:"scale,omitempty"`
}

func (p *printer) steps(paper *soal.Paper) (soal.Steps, error) {
	s := &steps{p: p, paper: paper, at: map[string]int{}}
	a := quiz.Assignment{ID: "cbt", Options: map[string][]string{}, Groups: map[string]string{}}
	for at, item := range paper.Items {
		if item.Question < 0 || item.Question >= len(p.doc.Questions) {
			return nil, errDraw
		}
		id := p.doc.Questions[item.Question].ID
		s.at[id] = at
		src := p.items[id]
		if src == nil {
			continue
		}
		s.ids = append(s.ids, id)
		order := p.order(src, item)
		if len(order) != len(src.Options) {
			order = nil
			for i := range src.Options {
				order = append(order, i)
			}
		}
		a.Options[id] = []string{}
		for _, i := range order {
			if i < 0 || i >= len(src.Options) {
				return nil, errDraw
			}
			a.Options[id] = append(a.Options[id], src.Options[i].ID)
		}
		for _, g := range p.draft.Flow.Groups {
			if slices.Contains(g.Members, id) {
				a.Groups[id] = g.ID
			}
		}
	}
	a.IDs = s.ids
	run, issue := preview.StartSteps(p.draft, a, StepGrace)
	if issue != nil {
		return nil, fmt.Errorf("crafter: begin steps: %s", issue.Message)
	}
	s.run, s.place = run, run.Place()
	return s, nil
}

var stepActions = []string{"begin", "poll", "open", "save", "next", "continue", "stop", "skip"}

func (s *steps) Again() { s.last, s.fresh = s.keptLast, s.keptFresh }

func (s *steps) Do(raw []byte, at time.Time) (kept soal.Kept, err error) {
	defer func() {
		if kept != soal.KeptNot {
			s.keptLast, s.keptFresh = s.last, s.fresh
		}
	}()
	var ev preview.Event
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ev); err != nil {
		return soal.KeptNot, fmt.Errorf("crafter: read step: %w", err)
	}
	if !slices.Contains(stepActions, ev.Action) || ev.Identity != "" || ev.Fields != nil {
		return soal.KeptNot, fmt.Errorf("crafter: unknown step %q", ev.Action)
	}
	before := s.place
	s.last = s.run.Event(ev, at)
	if ev.Action == "poll" {
		s.last.Issue = nil
	}
	now := s.run.Place()
	s.place = now
	s.fresh = nil
	if before.Round == 0 && now.Round == 1 && now.Index == before.Index { // another try was given
		id := s.ids[now.Index]
		v := preview.Judge(s.p.draft.Style(), preview.Keys(s.p.draft, s.p.items[id]), now.Answers[id], preview.Cost{}, 0)
		if v.Earned != nil && v.Max != nil && *v.Max > 0 {
			first := map[int]float64{s.at[id]: float64(*v.Earned) / float64(*v.Max)}
			maps.Copy(first, s.marks.First)
			s.marks.First = first
		}
	}
	moved := before.Started != now.Started || before.Waiting != now.Waiting || before.Done != now.Done ||
		before.Index != now.Index || before.Round != now.Round || len(before.Read) != len(now.Read)
	if !moved {
		if !reflect.DeepEqual(before.Answers, now.Answers) {
			return soal.KeptSave, nil
		}
		return soal.KeptNot, nil
	}
	s.mark()
	return soal.KeptStep, nil
}

// mark notes what the student reached.
func (s *steps) mark() {
	now, m := s.place, &s.marks
	open := func(at int, id string) {
		if !slices.Contains(m.Open, at) {
			m.Open = append(m.Open, at)
		}
		s.fresh = append(s.fresh, id)
	}
	if now.Started && now.Index < len(s.ids) {
		id := s.ids[now.Index]
		if pages := s.unread(id); len(pages) > 0 {
			for _, page := range pages {
				open(s.at[page], id)
			}
		} else {
			open(s.at[id], id)
		}
	}
	m.Exempt, m.Over = nil, nil
	for _, id := range now.Exempt {
		m.Exempt = append(m.Exempt, s.at[id])
	}
	for _, id := range s.over() {
		m.Over = append(m.Over, s.at[id])
	}
	slices.Sort(m.Exempt)
	m.Done = now.Done
}

// over lists the questions the student is done with.
func (s *steps) over() (out []string) {
	n := min(s.place.Index, len(s.ids))
	if s.place.Waiting {
		n++
	}
	for _, id := range s.ids[:n] {
		if !slices.Contains(s.place.Exempt, id) {
			out = append(out, id)
		}
	}
	return out
}

// unread lists the pages the student has to read before a question. Until then the question
// stays on the server, because its time has not begun.
func (s *steps) unread(id string) (out []string) {
	if page := s.p.openingOf(id); page != nil && !slices.Contains(s.place.Read, page.ID) {
		out = append(out, page.ID)
	}
	if page := s.p.draft.PassageOf(s.p.items[id]); page != nil && page.Alone && !slices.Contains(s.place.Read, page.ID) {
		out = append(out, page.ID)
	}
	return out
}

func (s *steps) Shift(by time.Duration) { s.run.Shift(by) }

func (s *steps) State() soal.StepState {
	out := soal.StepState{Steps: s.marks, Answers: make([]soal.Answer, len(s.paper.Items))}
	out.Steps.Tries = nil
	told := s.p.media(map[string]screenFile{})
	s.explain(s.over(), told)
	out.Steps.Files = told.numbers()
	for id, n := range s.place.Tries {
		if out.Steps.Tries == nil {
			out.Steps.Tries = map[int]int{}
		}
		out.Steps.Tries[s.at[id]] = n
	}
	for _, id := range s.ids {
		if slices.Contains(s.place.Exempt, id) {
			continue
		}
		out.Total++
		src, a := s.p.items[id], s.place.Answers[id]
		if !preview.Filled(src, a) {
			continue
		}
		out.Answered++
		item := s.paper.Items[s.at[id]]
		if src.Type == "essay" {
			out.Answers[s.at[id]] = soal.Answer{Text: a.Text}
		} else {
			out.Answers[s.at[id]] = item.Shown(&s.p.doc.Questions[item.Question], positions(src, a))
		}
	}
	if s.place.Started {
		out.Index = s.at[s.ids[min(s.place.Index, len(s.ids)-1)]]
	}
	return out
}

func (s *steps) Reply(at time.Time, all bool) (any, error) {
	r := &StepReply{Progress: s.last, Items: map[string]presentation.Item{}, Openings: map[string]*presentation.Passage{}, Files: map[string]screenFile{}}
	if r.Progress.Deadline > 0 { // the clock of a phone may be wrong
		r.Left = max(1, r.Progress.Deadline-at.UnixMilli())
		r.Progress.Deadline = 0
	}
	use := s.p.media(r.Files)
	ids := s.fresh
	if all {
		ids = slices.Clone(s.over())
		if s.place.Started && !s.place.Done && !s.place.Waiting {
			ids = append(ids, s.ids[s.place.Index])
		}
		start, err := s.start()
		if err != nil {
			return nil, err
		}
		r.All = start
		use.asset(start.Screen.Look.Picture)
	}
	for _, id := range ids {
		v := s.item(id)
		if page := s.p.openingOf(id); page != nil {
			r.Openings[page.ID] = presentation.PublicPassage(page)
			use.content(r.Openings[page.ID].Body)
		}
		use.item(&v)
		r.Items[id] = v
	}
	told := []string{}
	if all {
		told = s.over()
	} else if r.Progress.Review != nil {
		told = append(told, r.Progress.Review.ID)
	} else if s.place.Done { // the time of the last question was over
		told = append(told, s.over()...)
	}
	r.Solutions, r.Whys = s.explain(told, use)
	r.Load = use.numbers()
	return r, nil
}

// item is a question as far as the student may see it.
func (s *steps) item(id string) presentation.Item {
	at := s.at[id]
	v := presentation.Item{ID: id, Prompt: quiz.Content{Blocks: []quiz.Node{}}}
	src := s.p.items[id]
	if slices.Contains(s.marks.Open, at) {
		v = s.p.view(src, s.paper.Items[at])
	}
	if page := s.p.draft.PassageOf(src); page != nil && v.Passage == nil {
		v.Passage = &presentation.Passage{ID: page.ID, Body: quiz.Content{Blocks: []quiz.Node{}}}
		if page.Alone && slices.Contains(s.marks.Open, s.at[page.ID]) {
			v.Passage = presentation.PublicPassage(page)
		}
	}
	if page := s.p.openingOf(id); page != nil {
		v.Opening = page.ID
	}
	return v
}

func (s *steps) start() (*StepStart, error) {
	d := s.p.draft
	rules := presentation.Delivery{Style: quiz.Practice, Reveal: d.Reveal(), Step: true, Skip: map[string]bool{}, Stop: map[string]bool{}, Pages: d.Flow.Pages.Public()}
	rules.Assignment.Options = map[string][]string{}
	if rules.Pages.Identity = false; rules.Pages.Book != nil {
		book := *rules.Pages.Book
		book.Fields, book.IdentityTitle = nil, ""
		rules.Pages.Book = &book
	}
	view := presentation.View{Title: d.Title, Items: []presentation.Item{}, Delivery: &rules}
	out := &StepStart{Started: s.place.Started, Answers: s.place.Answers, Read: s.place.Read, Past: s.run.Past(), Pass: d.Flow.Pass, Scale: d.Flow.Scale,
		Screen: &Screen{Look: d.PageLook(), Files: map[string]screenFile{}, At: []int{}, Pages: map[string]int{}}}
	if out.Read == nil {
		out.Read = []string{}
	}
	for _, id := range s.ids {
		// What was opened travels in Items; here every question only holds its place.
		v := presentation.Item{ID: id, Prompt: quiz.Content{Blocks: []quiz.Node{}}}
		if page := d.PassageOf(s.p.items[id]); page != nil {
			v.Passage = &presentation.Passage{ID: page.ID, Body: quiz.Content{Blocks: []quiz.Node{}}}
		}
		if page := s.p.openingOf(id); page != nil {
			v.Opening = page.ID
		}
		view.Items, out.Screen.At = append(view.Items, v), append(out.Screen.At, s.at[id])
		if s.p.doc.Questions[s.paper.Items[s.at[id]].Question].Opinion {
			out.Screen.Opinions = append(out.Screen.Opinions, id)
		}
		rule := d.Flow.Effective(id)
		if rule.Skip != nil && *rule.Skip {
			rules.Skip[id] = true
		}
		if rule.NoLimit != nil && *rule.NoLimit && !d.SurveyItem(id) {
			rules.Stop[id] = true
		}
	}
	out.Screen.View = view
	return out, nil
}

// explain collects what the teacher wrote about questions the student is done with.
func (s *steps) explain(ids []string, use media) (solutions map[string]*quiz.Content, whys map[string]map[string]*quiz.Content) {
	if len(ids) == 0 {
		return nil, nil
	}
	keys := s.run.Script().Keys // leaves out what the teacher keeps closed
	solutions, whys = map[string]*quiz.Content{}, map[string]map[string]*quiz.Content{}
	for _, id := range ids {
		k := keys[id]
		if k.Solution != nil {
			solutions[id] = k.Solution
			use.content(*k.Solution)
		}
		if len(k.Whys) > 0 {
			whys[id] = map[string]*quiz.Content{}
			for part, c := range k.Whys {
				if s.toldWhy(id, part) {
					whys[id][part] = c
					use.content(*c)
				}
			}
		}
	}
	return solutions, whys
}

// toldWhy tells whether the student may read the explanation of a part of an answer: all of
// them, or those of their own answer, because the others can give the right one away.
func (s *steps) toldWhy(id, part string) bool {
	a := s.place.Answers[id]
	return s.p.draft.Reveal() == "full" || a.Option == part || slices.Contains(a.IDs, part) || a.Rows[part] != ""
}

// explained lists the explanations students may see, for their files.
func explained(d quiz.Draft, q *quiz.Question) (out []*quiz.Content) {
	if d.SurveyItem(q.ID) {
		return nil
	}
	reveal := d.Reveal()
	if q.Solution != nil && reveal == "full" {
		out = append(out, q.Solution)
	}
	if reveal == "full" || reveal == "own" {
		for _, c := range q.Whys() {
			out = append(out, c)
		}
	}
	return out
}
