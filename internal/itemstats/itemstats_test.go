package itemstats

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
)

func of(right, n int) (t Tally) {
	for i := range n {
		t.Add(map[bool]float64{true: 1}[i < right])
	}
	return t
}

func TestBandsAtTheirLimits(t *testing.T) {
	for _, c := range []struct {
		right, n int
		band     string
	}{{300, 1000, Hard}, {301, 1000, Medium}, {700, 1000, Medium}, {701, 1000, Easy}, {6, 20, Hard}, {14, 20, Medium}, {15, 20, Easy}, {5, 19, ""}} {
		if r := of(c.right, c.n).Read(); r.Band != c.band {
			t.Errorf("%d of %d: %+v", c.right, c.n, r)
		}
	}
	// Parts of the points count, and sums of parts never miss a limit by rounding.
	var parts Tally
	for range 30 {
		parts.Add(0.7)
	}
	if r := parts.Read(); r.Band != Medium || r.Share != 70 || r.Full != 0 || !r.Rough {
		t.Errorf("%+v", r)
	}
	if of(0, 0).Read() != nil {
		t.Error("nobody received it")
	}
}

func TestExtremes(t *testing.T) {
	for _, c := range []struct {
		right, n int
		extreme  string
	}{{18, 20, "right"}, {17, 20, ""}, {2, 20, "wrong"}, {3, 20, ""}, {19, 19, ""}} {
		if r := of(c.right, c.n).Read(); r.Extreme != c.extreme {
			t.Errorf("%d of %d: %+v", c.right, c.n, r)
		}
	}
}

// The numbers teachers were promised for a class of 30.
func TestSuggestionsInAClassOf30(t *testing.T) {
	want := func(label string, right int) string {
		switch label {
		case Medium:
			if right <= 4 {
				return Hard
			} else if right >= 26 {
				return Easy
			}
		case Easy:
			if right <= 9 {
				return Hard
			} else if right <= 16 {
				return Medium
			}
		case Hard:
			if right >= 22 {
				return Easy
			} else if right >= 14 {
				return Medium
			}
		default:
			return Band(float64(right) * 100 / 30)
		}
		return ""
	}
	for _, label := range []string{Easy, Medium, Hard, ""} {
		for right := range 31 {
			if got := of(right, 30).Suggest(label, 0); got != want(label, right) {
				t.Errorf("%q, %d right: %q, want %q", label, right, got, want(label, right))
			}
		}
	}
	if of(0, 30).Suggest(Medium, 11) != "" || of(0, 31).Suggest(Medium, 11) != Hard || of(0, 19).Suggest(Medium, 0) != "" {
		t.Error("a decision holds until 20 more students")
	}
}

// school simulates results: students of a mean ability, questions of their own difficulty.
type school struct {
	random    *rand.Rand
	difficult []float64
}

func (s *school) student(ability float64, draw int, swapped int) (cells []Cell) {
	for _, q := range s.random.Perm(len(s.difficult))[:draw] {
		choice := 1 // the right one
		if s.random.Float64() > 0.2+0.8/(1+math.Exp(-1.2*(ability-s.difficult[q]))) {
			choice = 2 + s.random.IntN(3)
		}
		key := 1
		if q == swapped { // the key names another of the four options
			key = 2
		}
		cells = append(cells, Cell{q, map[bool]float64{true: 1}[choice == key], choice})
	}
	return cells
}

func TestWrongKeysAreFoundAndRightOnesLeftAlone(t *testing.T) {
	for _, c := range []struct {
		name               string
		classes, size      int
		questions, draw    int
		found, falseAlarms float64
	}{
		{"one class of 30", 1, 30, 30, 30, 0, .05},
		{"100 students", 4, 25, 30, 30, .9, .05},
		{"two classes of different strength", 2, 50, 30, 30, .9, .05},
		{"every student draws half", 8, 25, 40, 20, .8, .05},
	} {
		alarms, asked, found := 0, 0, 0
		const rounds = 60
		for round := range rounds {
			s := &school{random: rand.New(rand.NewPCG(uint64(round), 5))}
			for range c.questions {
				s.difficult = append(s.difficult, s.random.NormFloat64())
			}
			swapped := s.random.IntN(c.questions)
			var m Matrix
			tallies := make([]Tally, c.questions)
			for class := range c.classes {
				for range c.size {
					cells := s.student(s.random.NormFloat64()+1.5*float64(class%2), c.draw, swapped)
					for _, x := range cells {
						tallies[x.Question].Add(x.Share)
					}
					m.Add(fmt.Sprint(class), cells)
				}
			}
			for q, p := range m.Powers() {
				if q == swapped {
					// A wrong key makes an easy question look impossible.
					if p != nil && p.Check && p.Rival == 1 || tallies[q].Read().Extreme == "wrong" {
						found++
					}
				} else if asked++; p != nil && p.Check {
					alarms++
				}
			}
		}
		t.Logf("%s: found %d of %d, %.2f%% false alarms", c.name, found, rounds, 100*float64(alarms)/float64(asked))
		if float64(found) < c.found*rounds || float64(alarms) > c.falseAlarms*float64(asked) {
			t.Errorf("%s: found %d of %d, %d false alarms of %d", c.name, found, rounds, alarms, asked)
		}
	}
}

// A strong and a weak class must not make questions look better than they are.
func TestClassesAreComparedWithinThemselves(t *testing.T) {
	var apart, together Matrix
	random := rand.New(rand.NewPCG(1, 1))
	for i := range 200 {
		strong := i%2 == 0
		cells := make([]Cell, 20)
		for q := range cells {
			p := 0.3
			if strong {
				p = 0.8
			}
			cells[q] = Cell{Question: q, Share: map[bool]float64{true: 1}[random.Float64() < p]}
		}
		apart.Add(fmt.Sprint(strong), cells)
		together.Add("", cells)
	}
	a, b := 0.0, 0.0
	for q := range 20 {
		a += apart.Powers()[q].Value / 20
		b += together.Powers()[q].Value / 20
	}
	if math.Abs(a) > 0.05 || b < 0.3 {
		t.Errorf("apart %.2f, together %.2f", a, b)
	}
}

// The value is the plain correlation with the rest of the score when all got the same.
func TestPowerIsTheCorrelationWithTheRest(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 3))
	var m Matrix
	var x, rest []float64
	for range 40 {
		ability, sum := random.Float64(), 0.0
		cells := make([]Cell, 12)
		for q := range cells {
			cells[q] = Cell{Question: q, Share: math.Round(4*min(1, max(0, ability+0.5*random.Float64()-0.25))) / 4}
			if q > 0 {
				sum += cells[q].Share
			}
		}
		m.Add("a", cells)
		x, rest = append(x, cells[0].Share), append(rest, sum)
	}
	mean := func(v []float64) (s float64) {
		for _, a := range v {
			s += a / float64(len(v))
		}
		return
	}
	mx, my, xx, yy, xy := mean(x), mean(rest), 0.0, 0.0, 0.0
	for i := range x {
		xx, yy, xy = xx+(x[i]-mx)*(x[i]-mx), yy+(rest[i]-my)*(rest[i]-my), xy+(x[i]-mx)*(rest[i]-my)
	}
	if got, want := m.Powers()[0].Value, math.Round(100*xy/math.Sqrt(xx*yy))/100; got != want {
		t.Errorf("%v, want %v", got, want)
	}
	var few Matrix
	for range 29 {
		few.Add("a", make([]Cell, 12))
	}
	if few.Powers()[0] != nil {
		t.Error("29 students are too few")
	}
}
