package ispring

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/saroel01/aether-cbt/internal/soal"
)

// Results keep the type names that existing results already use.
var resultTypes = func() map[string]string {
	out := map[string]string{}
	for kind, name := range documentTypes {
		out[name] = ResultType(kind)
	}
	return out
}()

// QuestionType is the name results use for a type of the application's own format.
func QuestionType(kind string) string { return resultTypes[kind] }

// OpinionType is the name for a type when the question asks what a student thinks. An essay gets
// a name of its own, because nobody has to grade it.
func OpinionType(kind string) string {
	switch kind {
	case soal.TypeTable:
		return "likertScaleQuestion"
	case soal.TypeEssay:
		return "openQuestion"
	}
	return resultTypes[kind]
}

// IsNative reports whether a stored report is the application's own answer record.
func IsNative(detail string) bool { return strings.HasPrefix(strings.TrimSpace(detail), "{") }

func parseNative(detail string) (*Report, error) {
	var d soal.Detail
	if err := json.Unmarshal([]byte(detail), &d); err != nil {
		return nil, fmt.Errorf("parse answer record: %w", err)
	}
	if d.Format != soal.DetailFormat || d.Version != 1 {
		return nil, fmt.Errorf("unsupported answer record %q version %d", d.Format, d.Version)
	}
	r := &Report{Version: fmt.Sprint(d.Version), Native: true, Questions: make([]Question, 0, len(d.Questions))}
	for _, row := range d.Questions {
		kind, ok := resultTypes[row.Type]
		if !ok {
			return nil, fmt.Errorf("unknown question type %q in answer record", row.Type)
		}
		if row.Opinion {
			kind = OpinionType(row.Type)
		}
		q := Question{ID: row.ID, Type: kind, Text: row.Text, MaxPoints: row.Max, EvaluationEnabled: true, MaxAttempts: 1, UsedAttempts: 1,
			UserChoices: row.Choices, UserPairs: row.Pairs, UserOrder: row.Order, UserBlanks: row.Blanks, UserPoints: row.Points, Crafter: row.Crafter, Tries: row.Tries, First: row.First, Unreached: row.Unreached,
			UserAnswer: row.Words(), AnswerState: AnswerStateEmpty, Status: "notAnswered"}
		if row.Answered {
			q.AnswerState, q.Status = AnswerStateAnswered, "answered"
			q.UsedAttempts += row.Tries
			q.MaxAttempts = q.UsedAttempts
		} else {
			q.UsedAttempts, q.UserAnswer = 0, ""
		}
		r.Questions = append(r.Questions, q)
	}
	return r, nil
}
