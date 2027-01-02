package soal

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// MaxText is the longest typed answer the server keeps.
const MaxText = 20000

// Answer is what a student entered for one question. Which field is used follows from the
// question type; numbers are positions in the order the student saw.
type Answer struct {
	Picks  []int        `json:"picks,omitempty"`  // options chosen
	Order  []int        `json:"order,omitempty"`  // option on every position
	Slots  []int        `json:"slots,omitempty"`  // option in every target or gap; target of every option (place); -1 for none
	Text   string       `json:"text,omitempty"`   // text, number, essay
	Unit   string       `json:"unit,omitempty"`   // unit of a number
	Texts  []string     `json:"texts,omitempty"`  // typed text of every gap
	Points [][2]float64 `json:"points,omitempty"` // fractions of the picture
}

// DetailFormat marks the answer record the server writes itself.
const DetailFormat = "aether-answers"

// Detail is the record of a finished exam, in words, so that it can be read and graded
// without the question set. Only the server writes it.
type Detail struct {
	Format    string           `json:"format"`
	Version   int              `json:"version"`
	Questions []DetailQuestion `json:"questions"`
	Ability   *DetailAbility   `json:"ability,omitempty"`
}

// DetailAbility is what the outcome of a test of ability needs beside the answers.
type DetailAbility struct {
	Staged  bool `json:"staged,omitempty"`
	Route   int  `json:"route,omitempty"`   // the set of Part 2, from 1; 0 when Part 1 was never closed
	Expired bool `json:"expired,omitempty"` // the student did not decide to stop
}

// ReadAbility returns that part of a stored record, or nil.
func ReadAbility(detail string) *DetailAbility {
	var d struct {
		Ability *DetailAbility `json:"ability"`
	}
	if json.Unmarshal([]byte(detail), &d) != nil {
		return nil
	}
	return d.Ability
}

// DetailQuestion is one question a student received, with the answer.
type DetailQuestion struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Text     string       `json:"text"`
	Max      float64      `json:"max"`
	Answered bool         `json:"answered"`
	Choices  []string     `json:"choices,omitempty"`
	Pairs    [][2]string  `json:"pairs,omitempty"`
	Order    []string     `json:"order,omitempty"`
	Blanks   []string     `json:"blanks,omitempty"` // "" for an empty gap
	Answer   string       `json:"answer,omitempty"` // typed text
	Points   [][2]float64 `json:"points,omitempty"`
	// Crafter is the same answer as Aether Quiz Crafter judges it, for a quiz made there.
	Crafter json.RawMessage `json:"crafter,omitempty"`
	Tries   int             `json:"tries,omitempty"` // after the first, in a quiz that allows them
	// First is the share of the points that the first of several tries earned. Unreached means
	// that the student never saw the question. Both say how difficult a question is; neither
	// changes a score.
	First     *float64 `json:"first,omitempty"`
	Unreached bool     `json:"unreached,omitempty"`
	Opinion   bool     `json:"opinion,omitempty"` // see Question.Opinion
}

// errBadAnswer means that an answer does not fit the questions the student received.
var errBadAnswer = errors.New("answer does not fit the question")

// Compose turns the answers of a paper into the record that is graded and stored. answers
// follows the order of the paper; missing ones count as empty. An answer that does not fit
// its question also counts as empty, so that one of them never costs a student the whole
// exam; refused lists the numbers of those questions.
func Compose(doc *Document, paper *Paper, answers []Answer) (detail string, refused []int, err error) {
	return ComposeEnded(doc, paper, answers, false)
}

// ComposeEnded does so for an exam that also tells how it ended: expired when time ran out or
// somebody else handed it in.
func ComposeEnded(doc *Document, paper *Paper, answers []Answer, expired bool) (detail string, refused []int, err error) {
	d := Detail{Format: DetailFormat, Version: 1, Questions: []DetailQuestion{}}
	if doc.Ability {
		d.Ability = &DetailAbility{Staged: paper.Stage != nil, Expired: expired}
		if paper.Stage != nil {
			d.Ability.Route = paper.Stage.Route
		}
	}
	answers = paper.Settled(answers)
	for i, item := range paper.Items {
		if item.Question < 0 || item.Question >= len(doc.Questions) {
			return "", nil, fmt.Errorf("paper does not fit the question set (question %d)", i+1)
		}
		q := &doc.Questions[item.Question]
		if q.Type == TypeInfo || paper.Steps != nil && slices.Contains(paper.Steps.Exempt, i) {
			continue
		}
		var a Answer
		if i < len(answers) {
			a = answers[i]
		}
		row, err := q.record(a, item)
		if errors.Is(err, errBadAnswer) {
			refused = append(refused, i+1)
			row, err = q.record(Answer{}, item)
		}
		if err != nil {
			return "", nil, fmt.Errorf("question %d: %w", i+1, err)
		}
		if paper.Steps != nil {
			row.Tries = paper.Steps.Tries[i]
			if share, ok := paper.Steps.First[i]; ok && row.Tries > 0 {
				row.First = &share
			}
			row.Unreached = !slices.Contains(paper.Steps.Open, i)
		}
		d.Questions = append(d.Questions, row)
	}
	raw, err := json.Marshal(d)
	return string(raw), refused, err
}

func (q *Question) record(a Answer, item PaperItem) (DetailQuestion, error) {
	d, err := q.detail(a, item)
	if err != nil || q.Foreign == nil || !d.Answered {
		return d, err
	}
	a.Text, a.Unit = limit(a.Text), limit(a.Unit)
	for i, text := range a.Texts {
		a.Texts[i] = limit(text)
	}
	d.Crafter, err = q.Foreign(item.own(q, a))
	return d, err
}

func (q *Question) detail(a Answer, item PaperItem) (DetailQuestion, error) {
	d := DetailQuestion{ID: q.ID, Type: q.Type, Text: q.Plain, Max: q.Points, Opinion: q.Opinion}
	// option returns the option a shown position stands for.
	option := func(shown int) (Item, error) {
		at, ok := original(item.Options, len(q.Options), shown)
		if !ok {
			return Item{}, errBadAnswer
		}
		return q.Options[at], nil
	}
	distinct := func(list []int) bool {
		seen := make(map[int]bool, len(list))
		for _, v := range list {
			if v >= 0 && seen[v] {
				return false
			}
			seen[v] = true
		}
		return true
	}
	switch q.Type {
	case TypeSingle, TypeTrueFalse, TypeMultiple:
		if !distinct(a.Picks) || (q.Type != TypeMultiple && len(a.Picks) > 1) || (q.Limit > 0 && len(a.Picks) > q.Limit) {
			return d, errBadAnswer
		}
		for _, p := range a.Picks {
			o, err := option(p)
			if err != nil {
				return d, err
			}
			d.Choices = append(d.Choices, o.Label)
		}
		d.Answered = len(d.Choices) > 0
	case TypeOrder:
		if len(a.Order) > 0 && (len(a.Order) != len(q.Options) || !distinct(a.Order)) {
			return d, errBadAnswer
		}
		for _, p := range a.Order {
			o, err := option(p)
			if err != nil {
				return d, err
			}
			d.Order = append(d.Order, o.Label)
		}
		d.Answered = len(d.Order) > 0
	case TypeMatch, TypeWords:
		n := len(q.Targets)
		if q.Type == TypeWords {
			n = q.Gaps()
		}
		if len(a.Slots) > n || !q.Reuse && !distinct(a.Slots) {
			return d, errBadAnswer
		}
		if q.Type == TypeWords {
			d.Blanks = make([]string, n)
		}
		for slot, p := range a.Slots {
			if p < 0 {
				continue
			}
			o, err := option(p)
			if err != nil {
				return d, err
			}
			if q.Type == TypeWords {
				d.Blanks[slot] = o.Label
			} else {
				d.Pairs = append(d.Pairs, [2]string{q.Targets[slot].Label, o.Label})
			}
			d.Answered = true
		}
	case TypePlace:
		if len(a.Slots) > len(q.Options) {
			return d, errBadAnswer
		}
		held := make([]int, len(q.Targets))
		for shown, target := range a.Slots {
			if target < 0 {
				continue
			}
			o, err := option(shown)
			target, ok := original(item.Targets, len(q.Targets), target)
			if err != nil || !ok {
				return d, errBadAnswer
			}
			if held[target]++; q.Targets[target].Limit > 0 && held[target] > q.Targets[target].Limit {
				return d, errBadAnswer
			}
			d.Pairs = append(d.Pairs, [2]string{o.Label, q.Targets[target].Label})
			d.Answered = true
		}
	case TypeTable:
		if len(a.Slots) > len(q.Targets) {
			return d, errBadAnswer
		}
		for row, p := range a.Slots {
			if p < 0 {
				continue
			}
			o, err := option(p)
			if err != nil {
				return d, err
			}
			d.Pairs = append(d.Pairs, [2]string{q.Targets[row].Label, o.Label})
			d.Answered = true
		}
	case TypeSelect:
		if len(a.Slots) > len(q.Lists) {
			return d, errBadAnswer
		}
		d.Blanks = make([]string, len(q.Lists))
		for gap, p := range a.Slots {
			if p < 0 {
				continue
			}
			var order []int
			if gap < len(item.Lists) {
				order = item.Lists[gap]
			}
			at, ok := original(order, len(q.Lists[gap]), p)
			if !ok {
				return d, errBadAnswer
			}
			d.Blanks[gap] = q.Lists[gap][at]
			d.Answered = true
		}
	case TypeBlanks:
		n := q.Gaps()
		if len(a.Texts) > n {
			return d, errBadAnswer
		}
		d.Blanks = make([]string, n)
		for gap, text := range a.Texts {
			d.Blanks[gap] = tidy(text)
			d.Answered = d.Answered || d.Blanks[gap] != ""
		}
	case TypeText, TypeNumber, TypeEssay:
		d.Answer = strings.TrimSpace(limit(a.Text))
		if q.Type != TypeEssay {
			d.Answer = tidy(d.Answer)
		}
		if unit := tidy(a.Unit); q.Unit && d.Answer != "" && unit != "" {
			d.Answer += " " + unit
		}
		d.Answered = d.Answer != ""
	case TypeHotspot:
		if q.Limit > 0 && len(a.Points) > q.Limit || len(a.Points) > 100 {
			return d, errBadAnswer
		}
		for _, p := range a.Points {
			if !(p[0] >= 0 && p[0] <= 1 && p[1] >= 0 && p[1] <= 1) {
				return d, errBadAnswer
			}
			d.Points = append(d.Points, [2]float64{math.Round(p[0]*1e5) / 1e5, math.Round(p[1]*1e5) / 1e5})
		}
		d.Answered = len(d.Points) > 0
	default:
		return d, fmt.Errorf("unknown question type %q", q.Type)
	}
	return d, nil
}

// original translates a shown position back. An empty order means that nothing was shuffled.
func original(order []int, n, shown int) (int, bool) {
	if shown < 0 || shown >= n {
		return 0, false
	}
	if len(order) == 0 {
		return shown, true
	}
	if shown >= len(order) || order[shown] < 0 || order[shown] >= n {
		return 0, false
	}
	return order[shown], true
}

func tidy(s string) string { return strings.Join(strings.Fields(limit(s)), " ") }

func limit(s string) string {
	s = strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "")
	if utf8.RuneCountInString(s) > MaxText {
		s = string([]rune(s)[:MaxText])
	}
	return s
}
