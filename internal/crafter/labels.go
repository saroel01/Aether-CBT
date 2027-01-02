package crafter

import (
	"github.com/saroel01/aether-cbt/internal/blueprint"
	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
)

// Labels are what the teacher said about the questions in Aether Quiz Crafter. They fill the
// kisi-kisi of a new package once; from then on they belong to the teacher here.
func (s *Source) Labels() map[string]blueprint.Labels {
	rows := map[string]quiz.PlanRow{}
	if s.Draft.Plan != nil {
		for _, r := range s.Draft.Plan.Rows {
			rows[r.ID] = r
		}
	}
	out := map[string]blueprint.Labels{}
	for _, q := range s.Draft.Items {
		if q.Tags == nil || s.Draft.EffectiveMax(q) == nil {
			continue
		}
		t, row := q.Tags, rows[q.Tags.Row]
		l := blueprint.Labels{Material: t.Material, TP: t.Goal, Indicator: t.Indicator, Level: t.Level, Difficulty: t.Difficulty, Solo: t.Solo}
		l.Fill(blueprint.Labels{Material: row.Material, TP: row.Goal, Indicator: row.Indicator, Level: row.Level, Difficulty: row.Difficulty, Solo: row.Solo})
		if l != (blueprint.Labels{}) && l.Clean() {
			out[q.ID] = l
		}
	}
	return out
}
