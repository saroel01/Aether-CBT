package handlers

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/saroel01/aether-cbt/internal/blueprint"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/itemstats"
	"github.com/saroel01/aether-cbt/internal/submission"
)

type choiceCount struct {
	Text  string `json:"text"`
	Count int    `json:"count"`
}

// Only publish question content and aggregate evidence, never the key, raw
// responses, participant identities or the correct order of matching pairs.
type responseItem struct {
	PackageID    int           `json:"soal_package_id"`
	PackageName  string        `json:"package_nama"`
	SubjectID    int           `json:"mapel_id"`
	SubjectName  string        `json:"mapel_nama"`
	SessionID    int           `json:"session_id"`
	QuestionID   string        `json:"question_id"`
	QuestionType string        `json:"question_type"`
	Text         string        `json:"question_text"`
	GroupIndex   int           `json:"group_index"`
	GroupName    string        `json:"group_name"`
	Correct      int           `json:"correct_count"`
	Partial      int           `json:"partial_count"`
	Incorrect    int           `json:"incorrect_count"`
	Empty        int           `json:"empty_count"`
	Unknown      int           `json:"unknown_count"`
	Total        int           `json:"total_attempts"`
	NotDrawn     *int          `json:"not_drawn_count"`
	SuccessRate  *float64      `json:"success_rate"`
	Choices      []choiceCount `json:"choices,omitempty"`
	BankPosition int           `json:"bank_position,omitempty"`
	blueprint.Labels
	Correction string `json:"correction,omitempty"` // key or all, when scores were corrected after the exam
	CanCorrect bool   `json:"can_correct,omitempty"`
	// Reading reads the results in this report, Overall those of every class that had the
	// same question. Power and Suggestion come from the latter.
	Reading    *itemstats.Reading  `json:"reading,omitempty"`
	Overall    *itemstats.Reading  `json:"overall,omitempty"`
	Power      *itemstats.Power    `json:"power,omitempty"`
	Rival      string              `json:"rival,omitempty"`      // the wrong option strong students chose
	Suggestion string              `json:"suggestion,omitempty"` // easy, medium or hard
	Decision   *blueprint.Decision `json:"decision,omitempty"`
	CanLabel   bool                `json:"can_label,omitempty"`
	// NoClass tells why a question only has numbers: guess, routed or given.
	NoClass   string `json:"no_class,omitempty"`
	tally     itemstats.Tally
	taken     map[int]bool // students whose first time is in tally
	choiceMap map[string]int
	apart     bool   // of Part 2 of a test of ability: only students of one level got it
	identity  string // equal for the same question with the same key in another edition
}

func (r *responseItem) add(a answerRow) {
	state, status, payload := a.state, a.status, a.payload
	r.Total++
	if cell, ok := r.firstTry(a); ok && !r.taken[a.person] {
		if r.taken == nil {
			r.taken = map[int]bool{}
		}
		r.taken[a.person] = true
		r.tally.Add(cell.Share)
	}
	switch state {
	case ispring.AnswerStateAnswered:
		switch status {
		case "correct":
			r.Correct++
		case "partially", "partial":
			r.Partial++
		case "incorrect":
			r.Incorrect++
		default:
			r.Unknown++
		}
		if r.choiceMap != nil && !r.recordChoices(payload) {
			// Don't publish a partial histogram when an option cannot be matched.
			r.choiceMap = nil
			r.Choices = nil
		}
	case ispring.AnswerStateEmpty:
		r.Empty++
	default:
		r.Unknown++
	}
}

func (r *responseItem) recordChoices(payload string) bool {
	var evidence submission.ResponseEvidence
	if json.Unmarshal([]byte(payload), &evidence) != nil || len(evidence.Choices) == 0 || (len(evidence.Choices) > 1 && r.QuestionType != "multipleResponseQuestion") {
		return false
	}
	seen := make(map[int]bool, len(evidence.Choices))
	for _, opt := range evidence.Choices {
		idx, ok := r.choiceMap[ispring.NormalizeText(opt)]
		if !ok || seen[idx] {
			return false
		}
		seen[idx] = true
		r.Choices[idx].Count++
	}
	return true
}

func (r *responseItem) finalize() {
	r.Reading = r.read(r.tally)
	if r.Total > r.Unknown {
		rate := 100 * float64(r.Correct) / float64(r.Total)
		r.SuccessRate = &rate
	} else {
		r.Choices = nil
	}
}

type responseBank struct {
	quiz     string
	items    map[string]*responseItem
	opinions []*opinionItem
	expected []int
	sets     []int // of Part 2 of a test of ability, by group; 0 for other groups
	attempts int
	complete bool
}

func (b *responseBank) opinion(id string) *opinionItem {
	if i := slices.IndexFunc(b.opinions, func(o *opinionItem) bool { return o.QuestionID == id }); i >= 0 {
		return b.opinions[i]
	}
	return nil
}

type drawEvidence struct {
	resultID int
	bank     *responseBank
	counts   []int
	seen     map[string]bool
}

func (d drawEvidence) finish() {
	if d.bank != nil && !d.fits() {
		d.bank.complete = false
	}
}

// fits tells whether the student got what the package gives: in a test of ability one set of
// Part 2, or none when time ran out before it.
func (d drawEvidence) fits() bool {
	given := 0
	for i, set := range d.bank.sets {
		if set > 0 && d.counts[i] > 0 {
			given = set
		}
	}
	staged := slices.Max(append([]int{0}, d.bank.sets...)) > 0
	for i, n := range d.counts {
		switch set := d.bank.sets[i]; {
		case n == d.bank.expected[i] && (set == 0 || set == given):
		case n == 0 && staged && (set != given || given == 0):
		default:
			return false
		}
	}
	return true
}

// The key expresses types in PascalCase; result XML uses lowerCamelCase+Question.
func newResponseBank(id int, name string, source ispring.AnswerKey) *responseBank {
	b := &responseBank{quiz: source.Quiz, items: make(map[string]*responseItem, len(source.Questions)), complete: len(source.Groups) > 0}
	for i, q := range source.Questions {
		if strings.TrimSpace(q.ID) == "" || q.Type == "" || b.items[q.ID] != nil {
			return nil
		}
		kind := ispring.ResultType(q.Type)
		item := &responseItem{PackageID: id, PackageName: name, QuestionID: q.ID, QuestionType: kind, Text: q.Text, BankPosition: i + 1}
		switch {
		case q.Routed:
			item.NoClass = "routed"
		case q.Guessable():
			item.NoClass = "guess"
		}
		if item.identity = fmt.Sprintf("%d:%s", id, q.ID); source.Quiz != "" && q.Print != "" {
			item.identity = q.ID + ":" + q.Print
		}
		switch q.Type {
		case ispring.KeyTypeMultipleChoice, ispring.KeyTypeMultipleResponse, ispring.KeyTypeTrueFalse:
			item.choiceMap = map[string]int{}
			for idx, opt := range q.Choices {
				norm := ispring.NormalizeText(opt)
				if _, exists := item.choiceMap[norm]; exists || norm == "" {
					item.Choices = nil
					item.choiceMap = nil
					break
				}
				item.choiceMap[norm] = idx
				item.Choices = append(item.Choices, choiceCount{Text: opt})
			}
		}
		b.items[q.ID] = item
	}
	for _, o := range source.Opinions {
		b.opinions = append(b.opinions, newOpinion(id, name, o))
	}
	for i, g := range source.Groups {
		n := len(g.QuestionIDs)
		switch g.Selection {
		case "randomSelection":
			if g.RandomCount <= 0 {
				b.complete = false
			}
			// Like the grader, cap oversized random draws at the pool size.
			n = min(n, g.RandomCount)
		case "allQuestions":
		default:
			b.complete = false
		}
		b.expected = append(b.expected, n)
		b.sets = append(b.sets, g.Set)
		for _, qid := range g.QuestionIDs {
			item := b.items[qid]
			if item == nil || item.GroupIndex != 0 {
				return nil
			}
			item.GroupIndex = i + 1
			item.GroupName = g.Title
			if g.Set > 0 {
				item.NoClass, item.apart = "routed", true
			}
		}
	}
	for _, item := range b.items {
		if item.GroupIndex == 0 {
			b.complete = false
		}
	}
	return b
}
