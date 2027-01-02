package soal

import "time"

// Steps is an attempt at a quiz that is given question by question: the next question, and what
// was right about the last one, only come after the student went on. The server plays the events
// of an attempt again to know where it is.
type Steps interface {
	// Do plays one event that a page sent. kept tells whether it has to be stored.
	Do(event []byte, at time.Time) (kept Kept, err error)
	// Shift gives time back that the student could not use.
	Shift(by time.Duration)
	State() StepState
	// Again goes back to the reply of the last event that was kept, after one that was not.
	Again()
	// Reply is what the page receives: what changed with the last event, or everything with all.
	Reply(at time.Time, all bool) (any, error)
}

// Kept tells what became of an event.
type Kept int

const (
	KeptNot  Kept = iota // refused, or nothing changed
	KeptSave             // an answer on the screen; only the newest matters
	KeptStep             // the attempt went on
)

// StepState is what the rest of the application has to know about such an attempt.
type StepState struct {
	Steps           StepMarks
	Answers         []Answer // by position in the paper
	Index           int      // position in the paper
	Answered, Total int
}

// StepMarks is the part of a paper that grows with the attempt. Only the server writes it.
type StepMarks struct {
	Open   []int `json:"o,omitempty"` // positions the student may see
	Over   []int `json:"e,omitempty"` // of those, the ones whose explanation they may see
	Exempt []int `json:"x,omitempty"` // passed over by a branch: they do not count
	Done   bool  `json:"d,omitempty"`
	Files  []int `json:"f,omitempty"` // pictures and sounds of the explanations they may see
	// Tries counts the tries after the first, by position. They may cost points.
	Tries map[int]int `json:"t,omitempty"`
	// First is the share of the points that the first try earned, where there were more.
	First map[int]float64 `json:"s,omitempty"`
}
