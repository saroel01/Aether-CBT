package soal

import "slices"

// Paper is what one student receives: which questions, in which order, with which order of
// the options. It is stored with the attempt, so reloading or changing device shows the same.
type Paper struct {
	Version int         `json:"v"`
	Items   []PaperItem `json:"q"`
	Pack    int         `json:"p,omitempty"` // the package drawn, counted from 1
	Code    string      `json:"c,omitempty"` // names the draw, so that it can be made again
	Steps   *StepMarks  `json:"s,omitempty"` // of a quiz given question by question
}

// Counted is the paper without the questions that a branch passed over.
func (p *Paper) Counted() *Paper {
	if p.Steps == nil || len(p.Steps.Exempt) == 0 {
		return p
	}
	out := *p
	out.Items, out.Steps = nil, nil
	for i, item := range p.Items {
		if !slices.Contains(p.Steps.Exempt, i) {
			out.Items = append(out.Items, item)
		}
	}
	return &out
}

// Drawn is the number of questions one student receives, without pages to read.
func (d *Document) Drawn() int {
	total := 0
	if d.Arrange != nil {
		paper, err := d.Arrange(1, "00000000")
		if err != nil {
			return 0
		}
		for _, item := range paper.Items {
			if d.Questions[item.Question].Type != TypeInfo {
				total++
			}
		}
		return total
	}
	for _, group := range d.Groups {
		n := len(group.Questions)
		if group.Draw > 0 && group.Draw < n {
			n = group.Draw
		} else {
			for _, at := range group.Questions {
				if d.Questions[at].Type == TypeInfo {
					n--
				}
			}
		}
		total += n
	}
	return total
}

// PaperItem is one question of a paper. An empty order means the order of the document.
type PaperItem struct {
	Question int     `json:"i"`
	Options  []int   `json:"o,omitempty"`
	Lists    [][]int `json:"l,omitempty"`
	Targets  []int   `json:"t,omitempty"` // of TypePlace
}

// NewPaper draws a paper. perm returns a random order of n things.
func NewPaper(doc *Document, perm func(n int) []int) *Paper {
	p := &Paper{Version: 1}
	for _, group := range doc.Groups {
		n := len(group.Questions)
		order := make([]int, n)
		for i := range order {
			order[i] = i
		}
		if (group.Draw > 0 && group.Draw < n) || doc.Shuffle {
			order = perm(n)
		}
		if group.Draw > 0 && group.Draw < n {
			order = order[:group.Draw]
		}
		for _, at := range order {
			index := group.Questions[at]
			p.Items = append(p.Items, newItem(&doc.Questions[index], index, perm))
		}
	}
	return p
}

func newItem(q *Question, index int, perm func(n int) []int) PaperItem {
	item := PaperItem{Question: index}
	n := len(q.Options)
	switch q.Type {
	case TypeSingle, TypeTrueFalse, TypeMultiple:
		if q.Shuffle {
			item.Options = perm(n)
		}
	case TypeOrder:
		// The document has the right order; showing it would give the answer away.
		if n > 1 {
			item.Options = perm(n)
			if n > 2 && slices.IsSorted(item.Options) {
				item.Options = append(item.Options[1:], item.Options[0])
			}
		}
	case TypeMatch, TypeWords, TypePlace:
		// The document lists the options next to their targets.
		if n > 1 {
			item.Options = perm(n)
		}
	case TypeSelect:
		if q.Shuffle {
			for _, list := range q.Lists {
				item.Lists = append(item.Lists, perm(len(list)))
			}
		}
	}
	return item
}

// Sheet is what a student's screen receives.
type Sheet struct {
	Title     string     `json:"title"`
	Questions []Question `json:"questions"`
	Files     []int      `json:"files"` // files used by these questions
	Passages  []Passage  `json:"passages,omitempty"`
}

// Sheet lays out a paper. Nothing in it tells which answer is right.
func (p *Paper) Sheet(doc *Document) (Sheet, bool) {
	s := Sheet{Title: doc.Title, Questions: make([]Question, 0, len(p.Items)), Files: []int{}}
	used, passages := map[int]bool{}, map[int]int{}
	for _, item := range p.Items {
		if item.Question < 0 || item.Question >= len(doc.Questions) {
			return Sheet{}, false
		}
		q := doc.Questions[item.Question]
		if len(item.Options) > 0 {
			options, ok := arrange(q.Options, item.Options)
			if !ok {
				return Sheet{}, false
			}
			q.Options = options
		}
		if len(item.Targets) > 0 {
			targets, ok := arrange(q.Targets, item.Targets)
			if !ok {
				return Sheet{}, false
			}
			q.Targets = targets
		}
		if q.Passage != nil {
			at, sent := passages[*q.Passage]
			if !sent {
				if *q.Passage < 0 || *q.Passage >= len(doc.Passages) {
					return Sheet{}, false
				}
				passage := doc.Passages[*q.Passage]
				at = len(s.Passages)
				passages[*q.Passage], s.Passages = at, append(s.Passages, passage)
				for _, file := range passage.files() {
					used[file] = true
				}
			}
			q.Passage = &at
		}
		if len(item.Lists) > 0 {
			if len(item.Lists) != len(q.Lists) {
				return Sheet{}, false
			}
			lists := make([][]string, len(q.Lists))
			for i := range lists {
				var ok bool
				if lists[i], ok = arrange(q.Lists[i], item.Lists[i]); !ok {
					return Sheet{}, false
				}
			}
			q.Lists = lists
		}
		for _, file := range q.Files() {
			used[file] = true
		}
		s.Questions = append(s.Questions, q)
	}
	for file := range doc.Files {
		if used[file] {
			s.Files = append(s.Files, file)
		}
	}
	return s, true
}

func arrange[T any](list []T, order []int) ([]T, bool) {
	if len(order) != len(list) {
		return nil, false
	}
	out := make([]T, len(list))
	for i, at := range order {
		if at < 0 || at >= len(list) {
			return nil, false
		}
		out[i] = list[at]
	}
	return out, true
}

// Shows reports whether a file belongs to one of the paper's questions.
func (p *Paper) Shows(doc *Document, file int) bool {
	if file < 0 || file >= len(doc.Files) {
		return false
	}
	items := p.Items
	if p.Steps != nil {
		for _, at := range p.Steps.Over {
			if at >= 0 && at < len(p.Items) && slices.Contains(doc.Questions[p.Items[at].Question].AfterFiles, file) {
				return true
			}
		}
		items = make([]PaperItem, 0, len(p.Steps.Open))
		for _, at := range p.Steps.Open {
			if at >= 0 && at < len(p.Items) {
				items = append(items, p.Items[at])
			}
		}
	}
	return slices.Contains(doc.ScreenFiles, file) || slices.ContainsFunc(items, func(item PaperItem) bool {
		if item.Question < 0 || item.Question >= len(doc.Questions) {
			return false
		}
		q := &doc.Questions[item.Question]
		return slices.Contains(q.Files(), file) || slices.Contains(q.ScreenFiles, file) ||
			q.Passage != nil && *q.Passage >= 0 && *q.Passage < len(doc.Passages) && slices.Contains(doc.Passages[*q.Passage].files(), file)
	})
}
