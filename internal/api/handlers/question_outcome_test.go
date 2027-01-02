package handlers

import "testing"

func TestQuestionOutcome(t *testing.T) {
	for _, c := range []struct {
		essay         bool
		max           float64
		state, status string
		want          string
	}{
		{false, 0, "answered", "answered", "unscored"}, // a statement to agree with or not is never wrong
		{false, 0, "empty", "notAnswered", "unscored"},
		{false, 5, "answered", "incorrect", "wrong"},
		{false, 5, "answered", "partially", "partial"},
		{false, 5, "empty", "incorrect", "empty"},
		{false, 5, "empty", "correct", "right"}, // everybody gets the points of a wrong question
		{true, 0, "answered", "answered", "essay"},
	} {
		if got := questionOutcome(c.essay, c.max, c.state, c.status); got != c.want {
			t.Errorf("questionOutcome(%+v) = %q", c, got)
		}
	}
}
