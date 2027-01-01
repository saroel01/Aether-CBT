package ispring

import (
	"slices"

	"github.com/saroel01/aether-cbt/internal/soal"
)

// Solution is the key of a question in the terms of the document, for teachers' screens.
type Solution struct {
	soal.Answer
	Accepted [][]string `json:"accepted,omitempty"` // every accepted text, per gap
	Rule     string     `json:"rule,omitempty"`     // accepted numbers in words
	Areas    []KeyArea  `json:"areas,omitempty"`
	Scores   []float64  `json:"scores,omitempty"` // points of every option when each has its own
	Partial  bool       `json:"partial,omitempty"`
	Penalty  float64    `json:"penalty,omitempty"`
	Case     bool       `json:"case_sensitive,omitempty"`
}

// Solve translates a key into the positions of the document's question.
func Solve(q *soal.Question, key KeyQuestion) Solution {
	s := Solution{Partial: key.Partial, Penalty: key.Penalty, Case: key.CaseSensitive}
	if key.Crafter != nil {
		return solveCrafter(q, key, s)
	}
	at := func(list []soal.Item, label string) int {
		return slices.IndexFunc(list, func(i soal.Item) bool { return NormalizeText(i.Label) == NormalizeText(label) })
	}
	switch q.Type {
	case soal.TypeSingle, soal.TypeTrueFalse, soal.TypeMultiple:
		s.Scores = key.Scores
		for i, o := range q.Options {
			if containsNorm(key.Correct, o.Label) {
				s.Picks = append(s.Picks, i)
			}
		}
	case soal.TypeOrder:
		for i := range q.Options {
			s.Order = append(s.Order, i)
		}
	case soal.TypeMatch:
		for i := range key.Pairs {
			s.Slots = append(s.Slots, i) // the document lists the options in this order
		}
	case soal.TypePlace:
		for _, o := range q.Options {
			target := -1
			for _, p := range key.Pairs {
				if p[0] == o.Label {
					target = at(q.Targets, p[1])
				}
			}
			s.Slots = append(s.Slots, target)
		}
	case soal.TypeSelect:
		s.Accepted = key.Blanks
		for i, list := range q.Lists {
			slot := -1
			if i < len(key.Blanks) && len(key.Blanks[i]) > 0 {
				slot = slices.Index(list, key.Blanks[i][0])
			}
			s.Slots = append(s.Slots, slot)
		}
	case soal.TypeWords:
		for i := range key.Blanks {
			s.Slots = append(s.Slots, i)
		}
	case soal.TypeBlanks:
		s.Accepted = key.Blanks
		for _, accepted := range key.Blanks {
			text := ""
			if len(accepted) > 0 {
				text = accepted[0]
			}
			s.Texts = append(s.Texts, text)
		}
	case soal.TypeText:
		s.Accepted = [][]string{key.Correct}
	case soal.TypeNumber:
		s.Rule = keyCorrectAnswer(&key)
	case soal.TypeHotspot:
		s.Areas = key.Areas
	}
	return s
}

// Question returns the key of one question.
func (k *AnswerKey) Question(id string) (KeyQuestion, bool) {
	if k == nil {
		return KeyQuestion{}, false
	}
	q := k.byID(id)
	return q, q.ID != ""
}

// Shown puts a solution in the order of a student's screen.
func (s Solution) Shown(item soal.PaperItem, q *soal.Question) Solution {
	s.Answer = item.Shown(q, s.Answer)
	if len(item.Options) == len(s.Scores) && len(s.Scores) > 0 {
		scores := make([]float64, len(s.Scores))
		for shown, at := range item.Options {
			scores[shown] = s.Scores[at]
		}
		s.Scores = scores
	}
	return s
}
