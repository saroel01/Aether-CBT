// Package itemstats tells what the results of a question say about it: how difficult it was,
// whether the label of the teacher fits, and whether it separates those who know the subject
// from those who do not. Every screen takes its words and limits from here.
package itemstats

import "math"

// The three classes are the same as the labels teachers give.
const (
	Easy   = "easy"
	Medium = "medium"
	Hard   = "hard"
)

const (
	// Fewer students than this only get numbers.
	MinStudents = 20
	// After a teacher decided about a suggestion it takes this many more students to ask again.
	MoreStudents = 20

	hardLimit, easyLimit = 30, 70 // percent; the limits belong to the harder class
	extremeShare         = 0.9
	z90                  = 1.6448536269514722
)

// Tally collects the first tries of a question: 1 for full points, 0 for none.
type Tally struct {
	Students   int
	Sum        float64
	Full, None int // students with all and with no points
}

func (t *Tally) Add(share float64) {
	share = min(1, max(0, share))
	t.Students++
	t.Sum += share
	switch {
	case share >= 1-1e-9:
		t.Full++
	case share <= 1e-9:
		t.None++
	}
}

func (t *Tally) Merge(o Tally) {
	t.Students += o.Students
	t.Sum += o.Sum
	t.Full += o.Full
	t.None += o.None
}

// Reading is what a tally says.
type Reading struct {
	Students int     `json:"students"`
	Sum      float64 `json:"sum"`            // of the shares, so that questions can be added up
	Share    float64 `json:"share"`          // mean of the points in percent, with one decimal
	Full     float64 `json:"full"`           // percent of the students with all points
	Band     string  `json:"band,omitempty"` // easy, medium or hard; empty with too few students
	// Rough means that another class of students could well have ended in another band.
	Rough bool `json:"rough,omitempty"`
	// Extreme is "right" or "wrong" when nearly everybody had all points or none.
	Extreme string `json:"extreme,omitempty"`
}

// Read returns nil for a question nobody received.
func (t Tally) Read() *Reading {
	if t.Students == 0 {
		return nil
	}
	n := float64(t.Students)
	r := &Reading{Students: t.Students, Sum: math.Round(1e4*t.Sum) / 1e4, Share: tenth(100 * t.Sum / n), Full: tenth(100 * float64(t.Full) / n)}
	if t.Students < MinStudents {
		return r
	}
	r.Band = Band(r.Share)
	low, high := wilson(t.Sum/n, n)
	r.Rough = Band(100*low) != Band(100*high)
	switch {
	case float64(t.Full) >= extremeShare*n:
		r.Extreme = "right"
	case float64(t.None) >= extremeShare*n:
		r.Extreme = "wrong"
	}
	return r
}

func tenth(x float64) float64 { return math.Round(10*x) / 10 }

// Band names the class of a share in percent.
func Band(share float64) string {
	switch {
	case share <= hardLimit:
		return Hard
	case share <= easyLimit:
		return Medium
	}
	return Easy
}

// wilson is the 90% interval of a share. It counts students, never points.
func wilson(p, n float64) (low, high float64) {
	z2 := z90 * z90
	mid := (p + z2/(2*n)) / (1 + z2/n)
	half := z90 / (1 + z2/n) * math.Sqrt(p*(1-p)/n+z2/(4*n*n))
	return mid - half, mid + half
}

// Suggest returns the class a label should be changed to, or nothing. A label only comes under
// review when the results lie clearly outside its class. decided is the number of students at
// the last decision of the teacher, 0 without one.
func (t Tally) Suggest(label string, decided int) string {
	r := t.Read()
	if r == nil || r.Band == "" || r.Band == label || decided > 0 && t.Students < decided+MoreStudents {
		return ""
	}
	low, high := wilson(t.Sum/float64(t.Students), float64(t.Students))
	low, high = 100*low, 100*high
	switch label {
	case Easy:
		if high > easyLimit {
			return ""
		}
	case Medium:
		if low <= easyLimit && high > hardLimit {
			return ""
		}
	case Hard:
		if low <= hardLimit {
			return ""
		}
	}
	return r.Band
}
