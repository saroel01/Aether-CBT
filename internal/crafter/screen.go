package crafter

import (
	"cmp"
	"slices"
	"strings"

	"github.com/saroel01/aether-cbt/internal/crafter/presentation"
	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
	"github.com/saroel01/aether-cbt/internal/soal"
)

// Screen is what Crafter's own student page needs to show a paper. It holds the questions of
// this student in the order of the sheet, and nothing that tells which answer is right.
type Screen struct {
	View  presentation.View     `json:"view"`
	Look  quiz.Look             `json:"look"`
	Files map[string]screenFile `json:"files"` // by the name the questions use
	At    []int                 `json:"at"`    // position in the sheet of every question
	Pages map[string]int        `json:"pages"` // position in the sheet of pages to read
}

type screenFile struct {
	File   int    `json:"file"`
	Type   string `json:"type"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// extras are the files only Crafter's page shows: the picture on the cover and the grounds
// behind questions.
func (w *writer) extras(d quiz.Draft) {
	if asset := d.PageLook().Picture; asset != "" {
		w.doc.ScreenFiles = append(w.doc.ScreenFiles, w.file(asset))
	}
	for i := range w.doc.Questions {
		q := &w.doc.Questions[i]
		for _, src := range d.Items {
			if src.ID != q.ID {
				continue
			}
			if asset := d.DesignFor(src).Asset(); asset != "" {
				q.ScreenFiles = append(q.ScreenFiles, w.file(asset))
			}
		}
	}
}

// screen lays out a paper for Crafter's page.
func (p *printer) screen(paper *soal.Paper) (any, []int, error) {
	d := p.draft
	s := &Screen{Look: d.PageLook(), Files: map[string]screenFile{}, At: []int{}, Pages: map[string]int{}}
	rules := presentation.Delivery{Style: quiz.Exam, PageBatch: true, Back: true}
	rules.Assignment.Options = map[string][]string{}
	// Who answers is known here; nothing of the end of the quiz is told.
	pages := d.Flow.Pages.Public()
	pages.Identity, pages.Terminals, pages.Result = false, nil, ""
	if pages.Book != nil {
		book := *pages.Book
		book.Fields, book.IdentityTitle = nil, ""
		pages.Book = &book
	}
	rules.Pages = pages
	s.View = presentation.View{Title: d.Title, Items: []presentation.Item{}, Delivery: &rules}
	for at, item := range paper.Items {
		if item.Question < 0 || item.Question >= len(p.doc.Questions) {
			return nil, nil, errDraw
		}
		id := p.doc.Questions[item.Question].ID
		src := p.items[id]
		if src == nil { // a page to read
			s.Pages[id] = at
			continue
		}
		v := p.view(src, item)
		for _, g := range d.Flow.Groups {
			if page := d.Opening(g); page != nil && slices.Contains(g.Members, id) {
				if rules.Openings == nil {
					rules.Openings = map[string]*presentation.Passage{}
				}
				v.Opening, rules.Openings[page.ID] = page.ID, presentation.PublicPassage(page)
			}
		}
		s.View.Items, s.At = append(s.View.Items, v), append(s.At, at)
	}
	number := map[string]int{}
	for i, name := range p.doc.Files {
		number[name] = i
	}
	files := []int{}
	use := func(asset string) {
		if _, known := s.Files[asset]; known || asset == "" {
			return
		}
		i := slices.IndexFunc(d.Assets, func(a quiz.Asset) bool { return a.ID == asset })
		if i < 0 {
			return
		}
		a := d.Assets[i]
		if n, ok := number[mediaPath(a)]; ok {
			s.Files[asset] = screenFile{n, a.MediaType, a.Width, a.Height}
			files = append(files, n)
		}
	}
	use(s.Look.Picture)
	for _, f := range s.View.Contents() {
		quiz.Walk(*f.Body, func(n quiz.Node) {
			if n.Image != nil {
				use(n.Image.AssetID)
			}
			if n.Media != nil {
				use(n.Media.AssetID)
			}
		})
	}
	for i := range s.View.Items {
		if v := &s.View.Items[i]; v.Spatial != nil {
			use(v.Spatial.AssetID)
		}
		use(s.View.Items[i].Design.Asset())
	}
	slices.Sort(files)
	return s, slices.Compact(files), nil
}

// view is one question with its options in the order of the paper. In Crafter's own file the key
// travels along, so the order of a list does not matter there. Here every list that follows the
// order in which the teacher wrote is put in the order the student sees, or in one of its own.
func (p *printer) view(src *quiz.Question, item soal.PaperItem) presentation.Item {
	q := *src
	order := item.Options
	switch p.doc.Questions[item.Question].Type {
	case soal.TypePlace:
		order = item.Targets
	case soal.TypeSelect:
		order = merged(src, item.Lists)
	}
	if len(order) == len(src.Options) && len(order) > 0 {
		ids := make([]string, len(order))
		q.Options = make([]quiz.Option, len(order))
		for i, at := range order {
			q.Options[i] = src.Options[at]
			ids[i] = src.Options[at].ID
		}
		q.Slide = quiz.SlideInOrder(src, ids)
	}
	v := presentation.Public(&q)
	v.Passage, v.Design = presentation.PublicPassage(p.draft.PassageOf(src)), p.draft.DesignFor(src)
	rank := func(id string) int { return optionIndex(&q, id) }
	for i := range v.Slots {
		v.Slots[i].Allowed = slices.SortedFunc(slices.Values(v.Slots[i].Allowed), func(a, b string) int { return cmp.Compare(rank(a), rank(b)) })
	}
	if s := v.Spatial; s != nil {
		slices.SortFunc(s.Targets, func(a, b quiz.Zone) int {
			return cmp.Or(cmp.Compare(rank(a.Target), rank(b.Target)), strings.Compare(a.ID, b.ID))
		})
		for i := range s.Targets {
			s.Targets[i].Wrong = false
		}
		if s.Drag != nil {
			board := *s.Drag
			board.Bindings = slices.SortedFunc(slices.Values(board.Bindings), func(a, b quiz.DragBinding) int { return strings.Compare(a.Ref, b.Ref) })
			s.Drag = &board
		}
	}
	return v
}

// merged finds one order of all options that gives every list its own order. The paper took
// the lists from such an order. Options no list puts in order follow their IDs, which say nothing
// about how the teacher wrote them.
func merged(q *quiz.Question, lists [][]int) []int {
	before := make([]map[int]bool, len(q.Options))
	for i := range before {
		before[i] = map[int]bool{}
	}
	for n, list := range lists {
		own := allowed(q, q.Interaction.Slots[n])
		for i := 1; i < len(list); i++ {
			before[own[list[i]]][own[list[i-1]]] = true
		}
	}
	byID := make([]int, len(q.Options))
	for i := range byID {
		byID[i] = i
	}
	slices.SortFunc(byID, func(a, b int) int { return strings.Compare(q.Options[a].ID, q.Options[b].ID) })
	out, done := []int{}, map[int]bool{}
	for len(out) < len(q.Options) {
		found := false
		for _, at := range byID {
			if done[at] {
				continue
			}
			free := true
			for other := range before[at] {
				free = free && done[other]
			}
			if free {
				out, done[at], found = append(out, at), true, true
				break
			}
		}
		if !found {
			return nil
		}
	}
	return out
}
