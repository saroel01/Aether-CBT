// Package irt estimates ability with the two-parameter logistic model, so that a tryout can
// show students a score of the kind they will meet in a national test. A question weighs more
// the better it separates strong from weak participants, whatever points the teacher gave it.
//
// The estimate is marginal maximum a posteriori: abilities follow a standard normal
// distribution, and priors keep the questions of a small group within reason. The same
// answers always give the same result.
package irt

import "math"

const (
	// MinParticipants is the least number of participants whose answers say anything about
	// the questions.
	MinParticipants = 30
	// MinQuestions is the least number of questions a score can rest on.
	MinQuestions = 5

	// Lowest and Highest limit the scale, Mean is its middle, one Step is one standard deviation.
	Lowest, Highest, Mean, Step = 200, 800, 500, 100

	gridPoints = 41
	gridEdge   = 4.0
	slopeSD    = 0.35 // of the logarithm of the slope
	placeSD    = 1.5  // of the difficulty
	maxRounds  = 500
	settled    = 1e-5
)

// Response is the answer of one participant to one question, both counted from 0. A question
// the participant never received has no response; it is not a wrong answer.
type Response struct {
	Person, Question int
	Right            bool
}

// Question is what the answers say about one question.
type Question struct {
	Slope      float64 // how sharply it separates
	Difficulty float64 // the ability at which half of the participants are right
}

// Estimate holds the abilities and the questions on one scale, on which the participants
// were assumed to have mean 0 and standard deviation 1.
type Estimate struct {
	Abilities []float64
	Questions []Question
	Settled   bool // the last round changed nothing that matters
}

// Fit estimates persons abilities and questions from the responses.
func Fit(persons, questions int, responses []Response) Estimate {
	var nodes, prior [gridPoints]float64
	total := 0.0
	for k := range nodes {
		nodes[k] = -gridEdge + 2*gridEdge*float64(k)/(gridPoints-1)
		prior[k] = math.Exp(-nodes[k] * nodes[k] / 2)
		total += prior[k]
	}
	for k := range prior {
		prior[k] = math.Log(prior[k] / total)
	}

	est := Estimate{Abilities: make([]float64, persons), Questions: make([]Question, questions)}
	right, seen := make([]float64, questions), make([]float64, questions)
	for _, r := range responses {
		seen[r.Question]++
		if r.Right {
			right[r.Question]++
		}
	}
	for j := range est.Questions {
		p := (right[j] + 0.5) / (seen[j] + 1)
		est.Questions[j] = Question{Slope: 1, Difficulty: -math.Log(p / (1 - p))}
	}

	// Rounds of: who is how able given the questions, then what are the questions given that.
	posterior := make([][gridPoints]float64, persons)
	logRight, logWrong := make([][gridPoints]float64, questions), make([][gridPoints]float64, questions)
	expect := func() {
		for j, q := range est.Questions {
			for k, node := range nodes {
				z := q.Slope * (node - q.Difficulty)
				logRight[j][k], logWrong[j][k] = -softplus(-z), -softplus(z)
			}
		}
		for i := range posterior {
			posterior[i] = prior
		}
		for _, r := range responses {
			row, add := &posterior[r.Person], &logWrong[r.Question]
			if r.Right {
				add = &logRight[r.Question]
			}
			for k := range row {
				row[k] += add[k]
			}
		}
		for i := range posterior {
			row := &posterior[i]
			top, sum := row[0], 0.0
			for _, v := range row {
				top = math.Max(top, v)
			}
			for k := range row {
				row[k] = math.Exp(row[k] - top)
				sum += row[k]
			}
			for k := range row {
				row[k] /= sum
			}
		}
	}
	countRight, countAll := make([][gridPoints]float64, questions), make([][gridPoints]float64, questions)
	for range maxRounds {
		expect()
		clear(countRight)
		clear(countAll)
		for _, r := range responses {
			row, all := &posterior[r.Person], &countAll[r.Question]
			for k := range row {
				all[k] += row[k]
			}
			if r.Right {
				yes := &countRight[r.Question]
				for k := range row {
					yes[k] += row[k]
				}
			}
		}
		change := 0.0
		for j := range est.Questions {
			next := improve(est.Questions[j], &nodes, &countRight[j], &countAll[j])
			change = math.Max(change, math.Max(math.Abs(next.Slope-est.Questions[j].Slope), math.Abs(next.Difficulty-est.Questions[j].Difficulty)))
			est.Questions[j] = next
		}
		if change < settled {
			est.Settled = true
			break
		}
	}
	expect()
	for i := range posterior {
		for k, node := range nodes {
			est.Abilities[i] += node * posterior[i][k]
		}
	}
	return est
}

// improve finds the most likely question for the expected answers at every ability.
func improve(q Question, nodes, right, all *[gridPoints]float64) Question {
	slope, place := math.Log(q.Slope), q.Difficulty
	for range 25 {
		a := math.Exp(slope)
		// First derivatives, and the expected second ones, of the log posterior.
		ds, dp := -slope/(slopeSD*slopeSD), -place/(placeSD*placeSD)
		ss, pp, sp := 1/(slopeSD*slopeSD), 1/(placeSD*placeSD), 0.0
		for k, node := range nodes {
			z := a * (node - place)
			p := 1 / (1 + math.Exp(-z))
			miss, weight := right[k]-all[k]*p, all[k]*p*(1-p)
			ds += miss * z
			dp -= miss * a
			ss += weight * z * z
			pp += weight * a * a
			sp -= weight * a * z
		}
		det := ss*pp - sp*sp
		moveSlope, movePlace := (pp*ds-sp*dp)/det, (ss*dp-sp*ds)/det
		slope += math.Max(-0.5, math.Min(0.5, moveSlope))
		place += math.Max(-1, math.Min(1, movePlace))
		if math.Abs(moveSlope)+math.Abs(movePlace) < 1e-9 {
			break
		}
	}
	return Question{Slope: math.Exp(slope), Difficulty: place}
}

// softplus is log(1+e^x) without overflow.
func softplus(x float64) float64 {
	if x > 0 {
		return x + math.Log1p(math.Exp(-x))
	}
	return math.Log1p(math.Exp(x))
}

// Scores puts abilities on the scale: the participants' own mean is 500.
func Scores(abilities []float64) []int {
	mean := 0.0
	for _, a := range abilities {
		mean += a
	}
	mean /= math.Max(1, float64(len(abilities)))
	out := make([]int, len(abilities))
	for i, a := range abilities {
		out[i] = int(math.Round(math.Max(Lowest, math.Min(Highest, Mean+Step*(a-mean)))))
	}
	return out
}
