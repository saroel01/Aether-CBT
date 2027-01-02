package crafter

import (
	"cmp"
	"html"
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
	// Opinions are the questions that count for nothing, which the page tells.
	Opinions []string `json:"opinions,omitempty"`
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
			if d.Style() == quiz.Practice { // explanations come with every question
				for _, c := range explained(d, src) {
					eachAsset(*c, func(asset string) { w.file(asset) })
				}
			}
		}
	}
}

// explanations collects what the teacher wrote about the right answers. Its files come last.
func (w *writer) explanations(d quiz.Draft) {
	w.doc.Explanations = map[string]soal.Passage{}
	names := map[string]*soal.Question{}
	for i := range w.doc.Questions {
		names[w.doc.Questions[i].ID] = &w.doc.Questions[i]
	}
	for _, src := range d.Items {
		q := names[src.ID]
		if q == nil || d.SurveyItem(src.ID) {
			continue
		}
		var p soal.Passage
		if src.Solution != nil {
			p.HTML, p.Media = w.text(src.Solution.Blocks)
		}
		add := func(label string, about quiz.Content, c *quiz.Content) {
			if c == nil || !c.Visible() {
				return
			}
			head := "<p><b>" + html.EscapeString(label) + "</b></p>"
			// A picture has no name that holds for everybody: each student has an order of their own.
			if text, media := w.text(about.Blocks); len(media) > 0 {
				head = text
				p.Media = append(p.Media, media...)
			}
			text, media := w.text(c.Blocks)
			p.HTML += head + text
			p.Media = append(p.Media, media...)
		}
		for i, o := range src.Options {
			if i < len(q.Options) {
				add(q.Options[i].Label, o.Body, o.Why)
			}
		}
		if src.Statements != nil {
			for i, r := range src.Statements.Rows {
				if i < len(q.Targets) {
					add(q.Targets[i].Label, r.Body, r.Why)
				}
			}
		}
		if p.HTML != "" || len(p.Media) > 0 {
			w.doc.Explanations[src.ID] = p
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
		if p.doc.Questions[item.Question].Opinion {
			s.Opinions = append(s.Opinions, id)
		}
		v := p.view(src, item)
		if page := p.openingOf(id); page != nil {
			if rules.Openings == nil {
				rules.Openings = map[string]*presentation.Passage{}
			}
			v.Opening, rules.Openings[page.ID] = page.ID, presentation.PublicPassage(page)
		}
		s.View.Items, s.At = append(s.View.Items, v), append(s.At, at)
	}
	use := p.media(s.Files)
	use.asset(s.Look.Picture)
	for _, page := range rules.Openings {
		use.content(page.Body)
	}
	for i := range s.View.Items {
		use.item(&s.View.Items[i])
	}
	return s, use.numbers(), nil
}

// openingOf is the page a student reads before the first question of a group.
func (p *printer) openingOf(id string) *quiz.Passage {
	for _, g := range p.draft.Flow.Groups {
		if slices.Contains(g.Members, id) {
			return p.draft.Opening(g)
		}
	}
	return nil
}

// media collects the files that something on the screen needs.
type media struct {
	files map[string]screenFile
	find  func(asset string) (screenFile, bool)
}

func (p *printer) media(into map[string]screenFile) media {
	return media{into, func(asset string) (screenFile, bool) {
		i := slices.IndexFunc(p.draft.Assets, func(a quiz.Asset) bool { return a.ID == asset })
		if i < 0 {
			return screenFile{}, false
		}
		a := p.draft.Assets[i]
		n := slices.Index(p.doc.Files, mediaPath(a))
		return screenFile{n, a.MediaType, a.Width, a.Height}, n >= 0
	}}
}
func (m media) asset(id string) {
	if _, known := m.files[id]; known || id == "" {
		return
	}
	if f, ok := m.find(id); ok {
		m.files[id] = f
	}
}
func (m media) content(c quiz.Content) { eachAsset(c, m.asset) }
func (m media) item(v *presentation.Item) {
	for _, f := range v.Contents() {
		m.content(*f.Body)
	}
	if v.Spatial != nil {
		m.asset(v.Spatial.AssetID)
	}
	m.asset(v.Design.Asset())
}
func (m media) numbers() []int {
	out := []int{}
	for _, f := range m.files {
		out = append(out, f.File)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func eachAsset(c quiz.Content, use func(asset string)) {
	quiz.Walk(c, func(n quiz.Node) {
		if n.Image != nil {
			use(n.Image.AssetID)
		}
		if n.Media != nil {
			use(n.Media.AssetID)
		}
	})
}

// order is the order in which the student sees the options, empty for the order of the teacher.
func (p *printer) order(src *quiz.Question, item soal.PaperItem) []int {
	switch p.doc.Questions[item.Question].Type {
	case soal.TypePlace:
		return item.Targets
	case soal.TypeSelect:
		return merged(src, item.Lists)
	}
	return item.Options
}

// view is one question with its options in the order of the paper. In Crafter's own file the key
// travels along, so the order of a list does not matter there. Here every list that follows the
// order in which the teacher wrote is put in the order the student sees, or in one of its own.
func (p *printer) view(src *quiz.Question, item soal.PaperItem) presentation.Item {
	q := *src
	order := p.order(src, item)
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
