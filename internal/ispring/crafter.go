package ispring

import (
	"encoding/json"
	"slices"

	"github.com/saroel01/aether-cbt/internal/crafter/preview"
	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
	"github.com/saroel01/aether-cbt/internal/soal"
)

// judge lets Crafter's own code score an answer, with the penalty taken off.
func (kq *KeyQuestion) judge(q Question) float64 {
	c := kq.corrected()
	var a preview.Answer
	if len(q.Crafter) == 0 {
		a = kq.chosen(q.UserChoices) // stored evidence holds the names of the options
	} else if json.Unmarshal(q.Crafter, &a) != nil {
		return 0
	}
	r := preview.Judge(kq.Style, c, a, preview.Cost{Wrong: int(kq.Penalty), Retry: kq.RetryPenalty}, q.Tries)
	points := 0.0
	if r.Earned != nil {
		points = float64(*r.Earned)
	}
	// A key corrected after the exam may have a number of answers that does not divide the
	// points. Crafter would give nothing for a part; the student gets the share.
	if points == 0 && c.Interaction != nil && c.Interaction.Partial {
		if n := len(c.Interaction.Keys); n > 0 && *c.Max%n != 0 && len(r.Right) > 0 && len(r.Right) == len(a.IDs) {
			points = round2(float64(*c.Max) * float64(len(r.Right)) / float64(n))
			return points - min(points, float64(q.Tries*kq.RetryPenalty))
		}
	}
	return points - float64(r.Penalty)
}

// corrected is the question with the right options that Correct names, which a teacher may
// have changed after the exam.
func (kq *KeyQuestion) corrected() *quiz.Question {
	c := *kq.Crafter
	switch kq.Type {
	case KeyTypeMultipleChoice:
		c.Key = ""
		if ids := kq.optionIDs(kq.Correct); len(ids) == 1 {
			c.Key = ids[0]
		}
	case KeyTypeTrueFalse, KeyTypeMultipleResponse:
		if c.Interaction != nil {
			i := *c.Interaction
			i.Keys = kq.optionIDs(kq.Correct)
			c.Interaction = &i
		}
	}
	return &c
}

func (kq *KeyQuestion) optionIDs(names []string) (out []string) {
	for i, name := range kq.Choices {
		if i < len(kq.Crafter.Options) && containsNorm(names, name) {
			out = append(out, kq.Crafter.Options[i].ID)
		}
	}
	return out
}

func (kq *KeyQuestion) chosen(names []string) preview.Answer {
	ids := kq.optionIDs(names)
	if kq.Type == KeyTypeMultipleResponse {
		return preview.Answer{IDs: ids}
	}
	if len(ids) != 1 {
		return preview.Answer{}
	}
	return preview.Answer{Option: ids[0]}
}

// solveCrafter writes the key of a Crafter question as an answer in the document's positions.
func solveCrafter(q *soal.Question, key KeyQuestion, s Solution) Solution {
	c := key.corrected()
	a := preview.Answer{Option: c.Key}
	if i := c.Interaction; i != nil {
		switch key.Type {
		case KeyTypeTrueFalse:
			if len(i.Keys) > 0 {
				a.Option = i.Keys[0]
			}
		case KeyTypeMultipleResponse, KeyTypeSequence:
			a.IDs, a.Confirmed = i.Keys, key.Type == KeyTypeSequence
		default:
			a.Rows = map[string]string{}
			for _, slot := range i.Slots {
				if a.Rows[slot.ID] = slot.Key; key.Type == KeyTypeBlanks {
					a.Rows[slot.ID] = slot.Accept
				}
			}
		}
	}
	if c.Statements != nil {
		a.Rows = map[string]string{}
		for _, row := range c.Statements.Rows {
			a.Rows[row.ID] = row.Key
		}
	}
	if raw, err := json.Marshal(a); err == nil && q.Back != nil {
		s.Answer, _ = q.Back(raw)
	}
	switch q.Type {
	case soal.TypeBlanks, soal.TypeSelect:
		s.Accepted = key.Blanks
	case soal.TypeText:
		s.Accepted = [][]string{slices.Clone(key.Correct)}
	case soal.TypeNumber:
		s.Rule = keyCorrectAnswer(&key)
	case soal.TypeHotspot:
		s.Areas = key.Areas
	}
	return s
}
