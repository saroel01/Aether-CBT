package crafter

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/saroel01/aether-cbt/internal/crafter/preview"
	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
	"github.com/saroel01/aether-cbt/internal/soal"
)

// toCrafter writes an answer in positions of the document the way Crafter judges it.
func toCrafter(q *quiz.Question, a soal.Answer) ([]byte, error) {
	out := preview.Answer{}
	option := func(at int) string {
		if at < 0 || at >= len(q.Options) {
			return ""
		}
		return q.Options[at].ID
	}
	row := func(key, value string) {
		if value == "" {
			return
		}
		if out.Rows == nil {
			out.Rows = map[string]string{}
		}
		out.Rows[key] = value
	}
	switch q.Type {
	case "multipleChoice", "trueFalse":
		if len(a.Picks) > 0 {
			out.Option = option(a.Picks[0])
		}
	case "multipleResponse":
		for _, at := range a.Picks {
			out.IDs = append(out.IDs, option(at))
		}
	case "sequence":
		for _, at := range a.Order {
			out.IDs = append(out.IDs, option(at))
		}
		out.Confirmed = len(out.IDs) > 0
	case "shortAnswer":
		out.Text = a.Text
	case "numeric":
		out.Text = number(a.Text)
		if q.Interaction.Unit != "" {
			out.Unit = strings.TrimSpace(a.Unit)
		}
	case "matching", "wordBank":
		for n, at := range a.Slots {
			// An option that does not belong to this row is a wrong answer for it, not for all.
			if s := q.Interaction.Slots[n]; slices.Contains(s.Allowed, option(at)) {
				row(s.ID, option(at))
			}
		}
	case "selectLists":
		for n, at := range a.Slots {
			s := q.Interaction.Slots[n]
			if own := allowed(q, s); at >= 0 && at < len(own) {
				row(s.ID, option(own[at]))
			}
		}
	case "fillBlanks":
		for n, text := range a.Texts {
			if strings.TrimSpace(text) != "" {
				row(q.Interaction.Slots[n].ID, text)
			}
		}
	case "dragDrop":
		for n, at := range a.Slots {
			if s := q.Interaction.Slots[n]; slices.Contains(s.Allowed, option(at)) {
				row(s.ID, option(at))
			}
		}
	case quiz.StatementTable, "likert":
		t := tableOf(q)
		for n, at := range a.Slots {
			if at >= 0 {
				row(t.rows[n].ID, t.columns[at].ID)
			}
		}
	case "hotspot":
		several := q.Spatial != nil && (q.Spatial.CoverAll || q.Spatial.Layered)
		for _, p := range a.Points {
			at := source(q.Spatial, p)
			if !several {
				out.Point = at
			} else if !slices.ContainsFunc(out.Points, func(o []int) bool { return slices.Equal(o, at) }) {
				out.Points = append(out.Points, at)
			}
		}
	default:
		return nil, fmt.Errorf("crafter: unknown question type %q", q.Type)
	}
	return json.Marshal(out)
}

// number writes a typed number the way Crafter reads it. Of 1.000,5 and 1,000.5 the last mark
// is the decimal one; Crafter's own page does not let a student hand those in.
func number(s string) string {
	s = strings.ReplaceAll(strings.Join(strings.Fields(s), ""), "−", "-")
	comma, point := strings.LastIndex(s, ","), strings.LastIndex(s, ".")
	switch {
	case comma < 0 || point < 0:
	case comma > point:
		s = strings.ReplaceAll(s, ".", "")
	default:
		s = strings.ReplaceAll(s, ",", "")
	}
	return s
}

// fromCrafter reads such an answer again. What no longer fits the question is left out.
func fromCrafter(q *quiz.Question, raw []byte) (soal.Answer, bool) {
	var in preview.Answer
	if json.Unmarshal(raw, &in) != nil {
		return soal.Answer{}, false
	}
	return positions(q, in), true
}

func positions(q *quiz.Question, in preview.Answer) soal.Answer {
	a := soal.Answer{}
	list := func(ids []string) (out []int) {
		for _, id := range ids {
			if at := optionIndex(q, id); at >= 0 {
				out = append(out, at)
			}
		}
		return out
	}
	slots := func(n int, id func(int) string, find func(int, string) int) {
		for i := range n {
			at := -1
			if v := in.Rows[id(i)]; v != "" {
				at = find(i, v)
			}
			a.Slots = append(a.Slots, at)
		}
	}
	slot := func(i int) string { return q.Interaction.Slots[i].ID }
	option := func(_ int, id string) int { return optionIndex(q, id) }
	switch q.Type {
	case "multipleChoice", "trueFalse":
		a.Picks = list([]string{in.Option})
	case "multipleResponse":
		a.Picks = list(in.IDs)
		slices.Sort(a.Picks)
	case "sequence":
		if a.Order = list(in.IDs); len(a.Order) != len(q.Options) {
			a.Order = nil
		}
	case "shortAnswer", "numeric":
		a.Text, a.Unit = in.Text, in.Unit
	case "matching", "wordBank", "dragDrop":
		slots(len(q.Interaction.Slots), slot, option)
	case "selectLists":
		slots(len(q.Interaction.Slots), slot, func(i int, id string) int {
			return slices.Index(allowed(q, q.Interaction.Slots[i]), optionIndex(q, id))
		})
	case "fillBlanks":
		for _, s := range q.Interaction.Slots {
			a.Texts = append(a.Texts, in.Rows[s.ID])
		}
	case quiz.StatementTable, "likert":
		t := tableOf(q)
		slots(len(t.rows), func(i int) string { return t.rows[i].ID }, func(_ int, id string) int {
			return slices.IndexFunc(t.columns, func(c quiz.Column) bool { return c.ID == id })
		})
	case "hotspot":
		points := in.Points
		if len(in.Point) == 2 {
			points = [][]int{in.Point}
		}
		for _, p := range points {
			if len(p) == 2 {
				at := shown(q.Spatial, float64(p[0]), float64(p[1]))
				a.Points = append(a.Points, [2]float64{fraction(at[0]), fraction(at[1])})
			}
		}
	}
	return a
}
