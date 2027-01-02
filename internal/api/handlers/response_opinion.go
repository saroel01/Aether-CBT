package handlers

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/submission"
)

// maxOpinionTexts is how many different written answers one report carries.
const maxOpinionTexts = 200

// opinionItem counts what students think. Who said what stays out of it.
type opinionItem struct {
	PackageID   int           `json:"soal_package_id"`
	PackageName string        `json:"package_nama"`
	QuestionID  string        `json:"question_id"`
	Type        string        `json:"question_type"`
	Text        string        `json:"question_text"`
	Choices     []string      `json:"choices,omitempty"`
	Rows        []opinionRow  `json:"rows,omitempty"`  // one without a name for a question with choices
	Texts       []choiceCount `json:"texts,omitempty"` // written and other answers, the most frequent first
	More        int           `json:"more,omitempty"`  // different texts beyond those
	Answered    int           `json:"answered"`
	Empty       int           `json:"empty"`
	texts       map[string]int
}

type opinionRow struct {
	Name     string `json:"name,omitempty"`
	Counts   []int  `json:"counts"` // for every choice
	Answered int    `json:"answered"`
}

func newOpinion(id int, name string, o ispring.Opinion) *opinionItem {
	out := &opinionItem{PackageID: id, PackageName: name, QuestionID: o.ID, Type: o.Type, Text: o.Text, Choices: o.Choices, texts: map[string]int{}}
	rows := o.Rows
	if len(rows) == 0 && len(o.Choices) > 0 {
		rows = []string{""}
	}
	for _, name := range rows {
		out.Rows = append(out.Rows, opinionRow{Name: name, Counts: make([]int, len(o.Choices))})
	}
	return out
}

// add counts one answer; words is the answer as text.
func (o *opinionItem) add(state, payload, words string) {
	if state != ispring.AnswerStateAnswered {
		o.Empty++
		return
	}
	o.Answered++
	if len(o.Rows) == 0 {
		if words = strings.TrimSpace(words); words != "" {
			o.texts[words]++
		}
		return
	}
	var evidence submission.ResponseEvidence
	if json.Unmarshal([]byte(payload), &evidence) != nil {
		return
	}
	pairs := evidence.Pairs
	for _, choice := range evidence.Choices {
		pairs = append(pairs, [2]string{"", choice})
	}
	seen := map[int]bool{}
	for _, pair := range pairs {
		row := slices.IndexFunc(o.Rows, func(r opinionRow) bool { return r.Name == pair[0] })
		choice := slices.Index(o.Choices, pair[1])
		if row < 0 || choice < 0 {
			continue
		}
		o.Rows[row].Counts[choice]++
		if !seen[row] {
			seen[row] = true
			o.Rows[row].Answered++
		}
	}
}

func (o *opinionItem) finish() {
	for text, n := range o.texts {
		o.Texts = append(o.Texts, choiceCount{Text: text, Count: n})
	}
	slices.SortFunc(o.Texts, func(a, b choiceCount) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Text, b.Text)
	})
	if n := len(o.Texts) - maxOpinionTexts; n > 0 {
		o.Texts, o.More = o.Texts[:maxOpinionTexts], n
	}
}

// opinionsOf lists what was asked in the banks of a report and answered by somebody in it.
func opinionsOf(banks map[int]*responseBank) []*opinionItem {
	ids := make([]int, 0, len(banks))
	for id := range banks {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := []*opinionItem{}
	for _, id := range ids {
		for _, o := range banks[id].opinions {
			if o.Answered+o.Empty > 0 {
				o.finish()
				out = append(out, o)
			}
		}
	}
	return out
}
