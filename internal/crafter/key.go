package crafter

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"

	"github.com/saroel01/aether-cbt/internal/crafter/preview"
	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/soal"
)

var keyTypes = map[string]string{
	"multipleChoice": ispring.KeyTypeMultipleChoice, "trueFalse": ispring.KeyTypeTrueFalse, "multipleResponse": ispring.KeyTypeMultipleResponse,
	"shortAnswer": ispring.KeyTypeTypeIn, "numeric": ispring.KeyTypeNumeric, "sequence": ispring.KeyTypeSequence, "matching": ispring.KeyTypeMatching,
	"fillBlanks": ispring.KeyTypeBlanks, "selectLists": ispring.KeyTypeSelect, "wordBank": ispring.KeyTypeWordBank, "dragDrop": ispring.KeyTypeDND,
	"hotspot": ispring.KeyTypeHotspot, "essay": ispring.KeyTypeEssay, quiz.StatementTable: ispring.KeyTypeStatements,
}

// Key is the answer key of the quiz, for the server only. Names of options are those of doc.
func (s *Source) Key(doc *soal.Document) *ispring.AnswerKey {
	d := s.Draft
	key := &ispring.AnswerKey{Version: ispring.CrafterKeyVersion, Rules: Rules, Status: ispring.AnswerKeyFull, MaxScoreKnown: true, Steps: d.Flow.Mode != "batch", Minutes: (d.Flow.Seconds + 59) / 60, Quiz: d.QuizID}
	routed, digests := routed(d), s.digests()
	plan, parts := d.AbilityPlan()
	key.Ability = plan
	items := map[string]*quiz.Question{}
	for _, q := range d.Items {
		items[q.ID] = q
	}
	points := map[int]float64{} // position in the document -> points
	for _, g := range doc.Groups {
		group := ispring.KeyGroup{Title: g.Title, Selection: "allQuestions"}
		if g.Draw > 0 {
			group.Selection, group.RandomCount = "randomSelection", g.Draw
		}
		for _, at := range g.Questions {
			q := &doc.Questions[at]
			if q.Opinion {
				key.Opinions = append(key.Opinions, opinion(q))
			}
			if q.Type == soal.TypeInfo || q.Points <= 0 {
				continue
			}
			kq := keyQuestion(d, items[q.ID], q)
			if !kq.Gradable {
				key.Status = ispring.AnswerKeyPartial
			}
			kq.Routed = routed[q.ID]
			sum := sha256.Sum256([]byte(s.meaning(items[q.ID], digests)))
			kq.Print = hex.EncodeToString(sum[:12])
			points[at] = kq.Points
			group.Set = parts[q.ID] // all of a group are in one part
			group.QuestionIDs = append(group.QuestionIDs, q.ID)
			key.Questions = append(key.Questions, kq)
		}
		key.Groups = append(key.Groups, group)
	}
	if len(key.Questions) == 0 {
		key.Status = ispring.AnswerKeyNone
	}
	// Crafter refuses draws of unequal worth, so any paper tells the maximum.
	if paper, err := doc.Arrange(1, "00000000"); err == nil {
		for _, item := range paper.Whole().Items {
			key.MaxScore += points[item.Question]
		}
	}
	return key
}

func opinion(q *soal.Question) ispring.Opinion {
	o := ispring.Opinion{ID: q.ID, Type: ispring.OpinionType(q.Type), Text: q.Plain}
	switch q.Type {
	case soal.TypeTable:
		for _, row := range q.Targets {
			o.Rows = append(o.Rows, row.Label)
		}
		fallthrough
	case soal.TypeSingle, soal.TypeTrueFalse, soal.TypeMultiple:
		for _, choice := range q.Options {
			o.Choices = append(o.Choices, choice.Label)
		}
	}
	return o
}

// routed lists the questions a branch can pass over.
func routed(d quiz.Draft) map[string]bool {
	out := map[string]bool{}
	place := func(target string) int {
		if at := slices.IndexFunc(d.Items, func(q *quiz.Question) bool { return q.ID == target }); at >= 0 {
			return at
		}
		first := len(d.Items) // the end of the quiz
		for _, g := range d.Flow.Groups {
			if "group:"+g.ID != target {
				continue
			}
			for at, q := range d.Items {
				if slices.Contains(g.Members, q.ID) {
					first = min(first, at)
				}
			}
		}
		return first
	}
	for at, q := range d.Items {
		b, ok := d.Flow.Branches[q.ID]
		if !ok {
			continue
		}
		for _, target := range b.Targets() {
			for _, passed := range d.Items[at+1 : max(at+1, place(target))] {
				out[passed.ID] = true
			}
		}
	}
	return out
}

func keyQuestion(d quiz.Draft, src *quiz.Question, q *soal.Question) ispring.KeyQuestion {
	kq := ispring.KeyQuestion{ID: q.ID, Type: keyTypes[src.Type], Text: q.Plain, Points: q.Points}
	if q.Type == soal.TypeEssay {
		if src.Essay != nil {
			kq.Rubric = strings.TrimSpace(src.Essay.Rubric)
		}
		return kq
	}
	rule := d.Flow.Effective(src.ID)
	if n := rule.Penalty; n != nil {
		kq.Penalty = float64(*n)
	}
	if n := rule.RetryPenalty; n != nil && d.Style() == quiz.Practice {
		kq.RetryPenalty = *n
	}
	c := preview.Keys(d, src)
	kq.Gradable, kq.Crafter, kq.Style, kq.Partial = true, c, d.Style(), quiz.Parts(c) > 1
	// Texts and pictures are not needed to judge an answer.
	c.Prompt, c.Passage = quiz.Content{}, ""
	for i := range c.Options {
		c.Options[i].Body = quiz.Content{}
	}
	if c.Statements != nil {
		t := *c.Statements
		t.Rows = slices.Clone(t.Rows)
		for i := range t.Rows {
			t.Rows[i].Body, t.Rows[i].Why = quiz.Content{}, nil
		}
		c.Statements = &t
	}
	name := func(id string) string {
		if at := optionIndex(src, id); at >= 0 && at < len(q.Options) {
			return q.Options[at].Label
		}
		return ""
	}
	i := src.Interaction
	switch q.Type {
	case soal.TypeSingle:
		kq.Correct = []string{name(src.Key)}
	case soal.TypeTrueFalse, soal.TypeMultiple, soal.TypeOrder:
		for _, id := range i.Keys {
			kq.Correct = append(kq.Correct, name(id))
		}
	case soal.TypeText:
		kq.Correct, kq.CaseSensitive = slices.Clone(i.Accept), i.MatchCase
	case soal.TypeNumber:
		kq.Shown = numberInWords(i)
	case soal.TypeMatch:
		kq.Short = len(q.Options) <= 3
		for n, slot := range i.Slots {
			kq.Pairs = append(kq.Pairs, [2]string{q.Targets[n].Label, name(slot.Key)})
		}
	case soal.TypePlace:
		kq.Short = i.Partial && len(q.Targets) <= 3
		for n, slot := range i.Slots {
			if at := optionIndex(src, slot.Key); at >= 0 {
				kq.Pairs = append(kq.Pairs, [2]string{q.Options[n].Label, q.Targets[at].Label})
			}
		}
	case soal.TypeTable:
		for n, row := range src.Statements.Rows {
			at := slices.IndexFunc(src.Statements.Columns, func(c quiz.Column) bool { return c.ID == row.Key })
			if at >= 0 {
				kq.Pairs = append(kq.Pairs, [2]string{q.Targets[n].Label, q.Options[at].Label})
			}
		}
	case soal.TypeBlanks:
		kq.CaseSensitive = i.MatchCase
		for _, slot := range i.Slots {
			kq.Blanks = append(kq.Blanks, append([]string{slot.Accept}, slot.Alternatives...))
		}
	case soal.TypeSelect:
		kq.Short = true
		for n, slot := range i.Slots {
			kq.Short = kq.Short && len(q.Lists[n]) <= 3
			word := ""
			if at := slices.Index(allowed(src, slot), optionIndex(src, slot.Key)); at >= 0 {
				word = q.Lists[n][at]
			}
			kq.Blanks = append(kq.Blanks, []string{word})
		}
	case soal.TypeWords:
		kq.Short = i.Partial && len(q.Options) <= 3
		for _, slot := range i.Slots {
			kq.Blanks = append(kq.Blanks, []string{name(slot.Key)})
		}
	case soal.TypeHotspot:
		kq.Areas = areas(src)
	}
	switch q.Type {
	case soal.TypeSingle, soal.TypeTrueFalse, soal.TypeMultiple:
		for _, o := range q.Options {
			kq.Choices = append(kq.Choices, o.Label)
		}
	}
	return kq
}

func areas(src *quiz.Question) (out []ispring.KeyArea) {
	s := src.Spatial
	if s == nil {
		r := src.Interaction.Rect
		if len(r) != 4 {
			return nil
		}
		return []ispring.KeyArea{{Shape: "rectangle", Box: [4]float64{share(r[0]), share(r[1]), share(r[2] - r[0]), share(r[3] - r[1])}, Correct: true}}
	}
	for _, z := range s.Zones {
		a := ispring.KeyArea{Shape: "rectangle", Box: bounds(s, z), Correct: !z.Wrong}
		switch z.Kind {
		case "ellipse":
			a.Shape = "oval"
		case "polygon":
			a.Shape = "freeform"
			for i := 0; i+1 < len(z.Points); i += 2 {
				p := shown(s, float64(z.Points[i]), float64(z.Points[i+1]))
				a.Points = append(a.Points, [2]float64{fraction(p[0]), fraction(p[1])})
			}
		}
		out = append(out, a)
	}
	return out
}

func numberInWords(i *quiz.Interaction) string {
	number := func(s string) string { return strings.Replace(strings.TrimSpace(s), ".", ",", 1) }
	out := ""
	switch low, high := number(i.Low), number(i.High); i.NumericOp {
	case "eq":
		out = low
	case "ne":
		out = "selain " + low
	case "gt":
		out = "lebih dari " + low
	case "ge":
		out = low + " atau lebih"
	case "lt":
		out = "kurang dari " + low
	case "le":
		out = low + " atau kurang"
	default:
		switch {
		case low != high:
			if i.ExcludeLow {
				low = "lebih dari " + low
			}
			if i.ExcludeHigh {
				high = "kurang dari " + high
			}
			out = low + " sampai " + high
		case strings.Trim(number(i.Tolerance), "0,") != "":
			out = low + " dengan selisih paling banyak " + number(i.Tolerance)
		default:
			out = low
		}
	}
	if i.Unit != "" {
		out += " " + strings.TrimSpace(i.Unit)
	}
	return out
}
