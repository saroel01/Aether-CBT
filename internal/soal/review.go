package soal

import "slices"

// Restore turns a stored record back into an answer in the positions of the document. What no
// longer fits the question is left out, so an old record never breaks a page.
func (q *Question) Restore(d DetailQuestion) Answer {
	at := func(list []Item, label string) int {
		return slices.IndexFunc(list, func(i Item) bool { return i.Label == label })
	}
	empty := func(n int) []int {
		slots := make([]int, n)
		for i := range slots {
			slots[i] = -1
		}
		return slots
	}
	// Two options may read the same. Each is taken once.
	used := map[int]bool{}
	take := func(label string) int {
		i := slices.IndexFunc(q.Options, func(o Item) bool { return o.Label == label })
		for i >= 0 && used[i] {
			next := slices.IndexFunc(q.Options[i+1:], func(o Item) bool { return o.Label == label })
			if next < 0 {
				return -1
			}
			i += 1 + next
		}
		used[i] = i >= 0
		return i
	}
	var a Answer
	if !d.Answered || d.Type != q.Type {
		return a
	}
	if q.Back != nil && len(d.Crafter) > 0 {
		a, _ = q.Back(d.Crafter)
		return a
	}
	switch q.Type {
	case TypeSingle, TypeTrueFalse, TypeMultiple:
		for _, label := range d.Choices {
			if i := at(q.Options, label); i >= 0 {
				a.Picks = append(a.Picks, i)
			}
		}
		slices.Sort(a.Picks)
	case TypeOrder:
		for _, label := range d.Order {
			i := at(q.Options, label)
			if i < 0 || len(d.Order) != len(q.Options) {
				return Answer{}
			}
			a.Order = append(a.Order, i)
		}
	case TypeMatch:
		a.Slots = empty(len(q.Targets))
		for _, pair := range d.Pairs {
			if target := at(q.Targets, pair[0]); target >= 0 {
				a.Slots[target] = take(pair[1])
			}
		}
	case TypeTable: // only reached without the record of the program that made the quiz
		a.Slots = empty(len(q.Targets))
		for _, pair := range d.Pairs {
			if row := at(q.Targets, pair[0]); row >= 0 {
				a.Slots[row] = at(q.Options, pair[1])
			}
		}
	case TypePlace:
		a.Slots = empty(len(q.Options))
		for _, pair := range d.Pairs {
			if option := at(q.Options, pair[0]); option >= 0 {
				a.Slots[option] = at(q.Targets, pair[1])
			}
		}
	case TypeWords:
		a.Slots = empty(q.Gaps())
		for gap := range min(len(d.Blanks), len(a.Slots)) {
			if d.Blanks[gap] != "" {
				a.Slots[gap] = take(d.Blanks[gap])
			}
		}
	case TypeSelect:
		a.Slots = empty(len(q.Lists))
		for gap := range min(len(d.Blanks), len(a.Slots)) {
			if d.Blanks[gap] != "" {
				a.Slots[gap] = slices.Index(q.Lists[gap], d.Blanks[gap])
			}
		}
	case TypeBlanks:
		a.Texts = d.Blanks
	case TypeText, TypeNumber, TypeEssay:
		a.Text = d.Answer
	case TypeHotspot:
		a.Points = d.Points
	}
	return a
}

// own translates an answer from the student's screen into the positions of the document. The
// answer was checked before.
func (item PaperItem) own(q *Question, a Answer) Answer {
	move := func(order, list []int) []int {
		out := slices.Clone(list)
		for i, shown := range out {
			if shown >= 0 && shown < len(order) {
				out[i] = order[shown]
			}
		}
		return out
	}
	switch q.Type {
	case TypeSingle, TypeTrueFalse, TypeMultiple:
		a.Picks = move(item.Options, a.Picks)
	case TypeOrder:
		a.Order = move(item.Options, a.Order)
	case TypeMatch, TypeWords, TypeTable:
		a.Slots = move(item.Options, a.Slots)
	case TypePlace:
		slots := make([]int, len(q.Options))
		for i := range slots {
			slots[i] = -1
		}
		for shown, target := range move(item.Targets, a.Slots) {
			if at, ok := original(item.Options, len(slots), shown); ok {
				slots[at] = target
			}
		}
		a.Slots = slots
	case TypeSelect:
		a.Slots = slices.Clone(a.Slots)
		for gap := range a.Slots {
			if gap < len(item.Lists) {
				a.Slots[gap] = move(item.Lists[gap], a.Slots[gap:gap+1])[0]
			}
		}
	}
	return a
}

// Shown translates an answer from the positions of the document into those on the student's
// screen. It is the reverse of what Compose does with an answer that comes in.
func (item PaperItem) Shown(q *Question, a Answer) Answer {
	position := func(order []int, at int) int {
		if at < 0 || len(order) == 0 {
			return at
		}
		return slices.Index(order, at)
	}
	move := func(list []int) []int {
		var out []int
		for _, at := range list {
			out = append(out, position(item.Options, at))
		}
		return out
	}
	switch q.Type {
	case TypeSingle, TypeTrueFalse, TypeMultiple:
		a.Picks = move(a.Picks)
		slices.Sort(a.Picks)
	case TypeOrder:
		a.Order = move(a.Order)
	case TypeMatch, TypeWords, TypeTable:
		a.Slots = move(a.Slots)
	case TypePlace: // one entry per option, so the entries move and not what they hold
		if len(item.Targets) > 0 {
			a.Slots = slices.Clone(a.Slots)
			for i, target := range a.Slots {
				a.Slots[i] = position(item.Targets, target)
			}
		}
		if len(item.Options) == len(a.Slots) && len(a.Slots) > 0 {
			slots := make([]int, len(a.Slots))
			for shown, at := range item.Options {
				slots[shown] = a.Slots[at]
			}
			a.Slots = slots
		}
	case TypeSelect:
		if len(item.Lists) == len(a.Slots) {
			slots := make([]int, len(a.Slots))
			for gap, at := range a.Slots {
				slots[gap] = position(item.Lists[gap], at)
			}
			a.Slots = slots
		}
	}
	return a
}
