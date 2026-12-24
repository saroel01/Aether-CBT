package irt

import (
	_ "embed"
	"encoding/json"
	"math"
	"math/rand"
	"slices"
	"testing"
)

// Computed by a separate program that searches the maximum directly instead of in rounds
// (SciPy, BFGS), from made-up answers. "-" is a question the participant never received.
//
//go:embed testdata/reference.json
var reference []byte

func TestFitAgreesWithAnIndependentCalculation(t *testing.T) {
	var want struct {
		Answers                         []string
		Slopes, Difficulties, Abilities []float64
	}
	if err := json.Unmarshal(reference, &want); err != nil {
		t.Fatal(err)
	}
	var responses []Response
	for i, row := range want.Answers {
		for j, r := range row {
			if r != '-' {
				responses = append(responses, Response{i, j, r == '1'})
			}
		}
	}
	got := Fit(len(want.Answers), len(want.Slopes), responses)
	if !got.Settled {
		t.Error("not settled")
	}
	near := func(what string, i int, got, want float64) {
		if math.Abs(got-want) > 0.002 {
			t.Errorf("%s %d = %.4f, want %.4f", what, i, got, want)
		}
	}
	for j, q := range got.Questions {
		near("slope", j, q.Slope, want.Slopes[j])
		near("difficulty", j, q.Difficulty, want.Difficulties[j])
	}
	for i, a := range got.Abilities {
		near("ability", i, a, want.Abilities[i])
	}
	if again := Fit(len(want.Answers), len(want.Slopes), responses); !slices.Equal(again.Abilities, got.Abilities) || !slices.Equal(again.Questions, got.Questions) {
		t.Error("the same answers gave another result")
	}
}

func TestFitFindsWhoIsAble(t *testing.T) {
	const persons, questions, drawn = 300, 60, 40
	rng := rand.New(rand.NewSource(3))
	ability, slope, place := make([]float64, persons), make([]float64, questions), make([]float64, questions)
	for i := range ability {
		ability[i] = rng.NormFloat64()
	}
	for j := range slope {
		slope[j], place[j] = math.Exp(rng.NormFloat64()*0.3), rng.NormFloat64()
	}
	var responses []Response
	for i := range ability {
		for _, j := range rng.Perm(questions)[:drawn] {
			responses = append(responses, Response{i, j, rng.Float64() < 1/(1+math.Exp(-slope[j]*(ability[i]-place[j])))})
		}
	}
	got := Fit(persons, questions, responses)
	if r := correlation(ability, got.Abilities); !got.Settled || r < 0.93 {
		t.Errorf("settled %v, correlation with the true ability %.3f", got.Settled, r)
	}
}

// A small group where nobody, or everybody, knows a question must still give usable numbers.
func TestFitSurvivesExtremes(t *testing.T) {
	var responses []Response
	for i := range MinParticipants {
		for j := range MinQuestions {
			responses = append(responses, Response{i, j, i == 0 || j == 0})
		}
	}
	got := Fit(MinParticipants+1, MinQuestions+1, responses) // one without answers, one never drawn
	scores := Scores(got.Abilities)
	for i, s := range scores {
		if s < Lowest || s > Highest || math.IsNaN(got.Abilities[i]) {
			t.Errorf("participant %d: %d (%v)", i, s, got.Abilities[i])
		}
	}
	if scores[0] <= scores[1] || scores[1] != scores[2] {
		t.Errorf("scores = %v", scores)
	}
}

func TestScores(t *testing.T) {
	if got := Scores([]float64{-1, 0, 1, 0}); !slices.Equal(got, []int{400, 500, 600, 500}) {
		t.Errorf("scores = %v", got)
	}
	if got := Scores([]float64{-4, -4, -4, -4, -4, 4}); got[5] != Highest || len(Scores(nil)) != 0 {
		t.Errorf("scores = %v", got)
	}
}

func correlation(x, y []float64) float64 {
	n := float64(len(x))
	var sx, sy, xx, yy, xy float64
	for i := range x {
		sx, sy, xx, yy, xy = sx+x[i], sy+y[i], xx+x[i]*x[i], yy+y[i]*y[i], xy+x[i]*y[i]
	}
	return (n*xy - sx*sy) / math.Sqrt((n*xx-sx*sx)*(n*yy-sy*sy))
}
