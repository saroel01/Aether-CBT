package itemstats

import "math"

const (
	// minReceived and minOthers keep chance out of the numbers: in a class of 30 the discrimination
	// of a good question can still come out 0.3 too low.
	minReceived = 30
	minOthers   = 10

	// Usual limits in Indonesian schools (Arikunto) and, for the two lower ones, those of Ebel.
	weakLimit, goodLimit = 0.2, 0.4

	// A right key also has to stay below the wrong option, so 80% is enough there.
	z80 = 1.2815515655446004
)

// Power tells how well a question separates strong students from weak ones.
type Power struct {
	Value    float64 `json:"value"`           // correlation with the other questions, two decimals
	Label    string  `json:"label"`           // good, fair, weak, or unclear
	Check    bool    `json:"check,omitempty"` // strong students had it wrong: look at the key
	Rival    int     `json:"-"`               // the option strong students chose instead, from 1; 0 when unknown
	Students int     `json:"students"`
}

// Matrix holds the first tries of many students. Questions are numbered by the caller.
type Matrix struct {
	questions int
	rows      []row
}

type row struct {
	group string
	cells []Cell
}

// Cell is the share of the points a student got for one question.
type Cell struct {
	Question int
	Share    float64
	Choice   int // the one option that was chosen, from 1; 0 for none or for other kinds of questions
}

// Add stores one student. group is the class and the sitting: groups are only compared within
// themselves, because a strong class would make every question of its own look good.
func (m *Matrix) Add(group string, cells []Cell) {
	for _, c := range cells {
		m.questions = max(m.questions, c.Question+1)
	}
	m.rows = append(m.rows, row{group, cells})
}

// Powers returns one value per question, nil where there are too few answers.
//
// A student is compared on the other questions they received: how far they were above or below
// the mean of each. Students who drew other questions are thereby on the same scale.
func (m *Matrix) Powers() []*Power {
	out := make([]*Power, m.questions)
	sum, n := make([]float64, m.questions), make([]float64, m.questions)
	for _, r := range m.rows {
		for _, c := range r.cells {
			sum[c.Question] += c.Share
			n[c.Question]++
		}
	}
	groups := make([]map[string][]point, m.questions)
	for _, r := range m.rows {
		if len(r.cells) <= minOthers {
			continue
		}
		total := 0.0
		for _, c := range r.cells {
			total += c.Share - sum[c.Question]/n[c.Question]
		}
		for _, c := range r.cells {
			rest := (total - (c.Share - sum[c.Question]/n[c.Question])) / float64(len(r.cells)-1)
			if groups[c.Question] == nil {
				groups[c.Question] = map[string][]point{}
			}
			groups[c.Question][r.group] = append(groups[c.Question][r.group], point{c.Share, rest, c.Choice})
		}
	}
	for q, parts := range groups {
		students := 0
		for _, points := range parts {
			students += len(points)
		}
		r, used, ok := correlation(parts, func(p point) float64 { return p.share })
		if students < minReceived || used < minReceived-5 || !ok {
			continue
		}
		p := &Power{Value: math.Round(100*r) / 100, Students: students}
		_, high := interval(r, used, z90)
		switch {
		case r < 0 && high < 0:
			p.Label, p.Check = "weak", true
		case r < 0:
			p.Label = "unclear"
		case p.Value < weakLimit:
			p.Label = "weak"
		case p.Value < goodLimit:
			p.Label = "fair"
		default:
			p.Label = "good"
		}
		p.rival(parts, r)
		out[q] = p
	}
	return out
}

type point struct {
	share, rest float64
	choice      int
}

// rival looks for a wrong option that strong students prefer over the right one. That tells
// of a wrong key long before the value itself is surely below zero.
func (p *Power) rival(parts map[string][]point, key float64) {
	right, chosen := map[int]bool{}, map[int]int{}
	for _, points := range parts {
		for _, x := range points {
			if right[x.choice] = right[x.choice] || x.share > 0; x.choice > 0 {
				chosen[x.choice]++
			}
		}
	}
	best := key
	for option, n := range chosen {
		if right[option] || n < 5 {
			continue
		}
		r, used, ok := correlation(parts, func(x point) float64 {
			if x.choice == option {
				return 1
			}
			return 0
		})
		if low, _ := interval(r, used, z80); ok && low > 0 && (r > best || r == best && option < p.Rival) {
			best, p.Rival, p.Check = r, option, true
		}
	}
}

// correlation compares within every group. used is the number of students less one per group.
func correlation(parts map[string][]point, value func(point) float64) (r, used float64, ok bool) {
	var xx, yy, xy float64
	for _, points := range parts {
		n, x, y := float64(len(points)), 0.0, 0.0
		for _, p := range points {
			x, y = x+value(p)/n, y+p.rest/n
		}
		used += n - 1
		for _, p := range points {
			dx, dy := value(p)-x, p.rest-y
			xx, yy, xy = xx+dx*dx, yy+dy*dy, xy+dx*dy
		}
	}
	if xx < 1e-9 || yy < 1e-9 || used < 4 {
		return 0, used, false
	}
	return min(0.999, max(-0.999, xy/math.Sqrt(xx*yy))), used, true
}

// interval holds the true value as often as z says.
func interval(r, used, z float64) (low, high float64) {
	half := z / math.Sqrt(used-2)
	return math.Tanh(math.Atanh(r) - half), math.Tanh(math.Atanh(r) + half)
}
