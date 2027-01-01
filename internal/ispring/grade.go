package ispring

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Score source values stored in hasil_tes.score_source (audit C1, D5).
const (
	ScoreSourceServer = "server" // every question graded from the package answer key
	ScoreSourceMixed  = "mixed"  // manual review or client-reported points
	ScoreSourceClient = "client" // no usable key: the client-reported points were used
	// ScoreSourceUnmatched: a key exists but no dr question matched it by id or text, so the
	// score is 0 and the package most likely does not belong to this report (review b).
	ScoreSourceUnmatched = "unmatched"
)

// GradeResult is the server-side grading of one detail report.
type GradeResult struct {
	Score     float64
	MaxScore  float64
	Source    string
	Questions []Question // report questions with Status/AwardedPoints/MaxPoints/CorrectAnswer from the key
}

// Grade scores a parsed report against the package answer key (audit C1, D2-D5). The client's
// awardedPoints/sp are ignored for every question the key can grade; answers are matched by
// normalised text because iSpring shuffles options. Essays require an exact ID and
// earn zero until manual correction. Other questions the server cannot grade
// keep the client's awardedPoints clamped to [0, max] and mark the result "mixed"; a dr
// question absent from the key earns 0. MaxScore comes from the key (D4), randomSelection
// pools count at most RandomCount questions, and Score is clamped to MaxScore. A nil key
// returns the client-derived score with Source "client".
func Grade(key *AnswerKey, r *Report) GradeResult {
	if r == nil {
		r = &Report{}
	}
	if key == nil {
		score, max := DerivedScore(r)
		return GradeResult{Score: score, MaxScore: max, Source: ScoreSourceClient, Questions: r.Questions}
	}

	if r.Native {
		return gradeNative(key, r)
	}

	byID := make(map[string]*KeyQuestion, len(key.Questions))
	essayOnly := key.Status == AnswerKeyPartial && len(key.Questions) > 0
	textCount := make(map[string]int, len(key.Questions))
	for i := range key.Questions {
		kq := &key.Questions[i]
		byID[kq.ID] = kq
		essayOnly = essayOnly && isEssay(kq.Type)
		textCount[NormalizeText(kq.Text)]++
	}
	byText := make(map[string]*KeyQuestion, len(key.Questions))
	for i := range key.Questions {
		kq := &key.Questions[i]
		if t := NormalizeText(kq.Text); t != "" && textCount[t] == 1 {
			byText[t] = kq
		}
	}

	// randomSelection pools draw only RandomCount questions; key.MaxScore counts only that
	// many, so a forged dr answering the whole pool must not score more (review finding).
	drawCount := len(key.Questions)
	poolOf := make(map[string]int)
	poolCap := make(map[int]int)
	for gi, g := range key.Groups {
		if g.Selection == "randomSelection" && g.RandomCount > 0 && g.RandomCount < len(g.QuestionIDs) {
			drawCount -= len(g.QuestionIDs) - g.RandomCount
			poolCap[gi] = g.RandomCount
			for _, id := range g.QuestionIDs {
				poolOf[id] = gi
			}
		}
	}
	poolUsed := make(map[int]int)

	res := GradeResult{MaxScore: key.MaxScore}
	seenID := make(map[string]bool, len(r.Questions))
	usedKey := make(map[string]bool, len(r.Questions))
	serverGraded, fallback, manual, matched := 0, 0, 0, 0
	for _, q := range r.Questions {
		// A duplicated question id in dr must not be counted twice.
		if q.ID != "" {
			if seenID[q.ID] {
				continue
			}
			seenID[q.ID] = true
		}
		kq := byID[q.ID]
		if kq == nil && q.Type != "essayQuestion" {
			kq = byText[NormalizeText(q.Text)]
		}
		if kq != nil {
			// A text match or a different type cannot establish an essay's identity.
			manualKey := isEssay(kq.Type)
			if manualKey != (q.Type == "essayQuestion") || (manualKey && (q.ID == "" || q.ID != kq.ID)) {
				kq = nil
			}
		}
		if kq != nil {
			if usedKey[kq.ID] {
				continue // second report entry resolving to the same key question
			}
			usedKey[kq.ID] = true
			matched++
			if gi, ok := poolOf[kq.ID]; ok {
				if poolUsed[gi] >= poolCap[gi] {
					continue // beyond the questions this pool actually draws
				}
				poolUsed[gi]++
			}
		}

		if kq == nil {
			// Not in the key: the key is readable in the browser, so a fabricated question
			// must earn nothing and must not raise MaxScore (review finding). The row stays
			// in the details and the result is labelled mixed/client.
			q.AwardedPoints = 0
			q.MaxPoints = math.Max(q.MaxPoints, 0)
			if q.Type == "essayQuestion" {
				q.MaxPoints = 0 // never let an unknown item enter scored manual correction
			}
			fallback++
		} else if isEssay(kq.Type) {
			q.AwardedPoints = 0
			q.MaxPoints = math.Max(kq.Points, 0)
			manual++
		} else if kq.reportGradable() {
			awarded := gradeQuestion(kq, q)
			q.AwardedPoints = awarded
			q.MaxPoints = kq.Points
			q.Status = gradeStatus(awarded, kq.Points)
			q.CorrectAnswer = keyCorrectAnswer(kq)
			serverGraded++
		} else {
			limit := q.MaxPoints
			if kq.Points > 0 {
				limit = kq.Points
			}
			q.AwardedPoints = round2(math.Min(math.Max(q.AwardedPoints, 0), math.Max(limit, 0)))
			q.MaxPoints = math.Max(limit, 0)
			fallback++
		}
		res.Score += q.AwardedPoints
		res.Questions = append(res.Questions, q)
	}

	if essayOnly && (manual != drawCount || manual != len(r.Questions)) {
		// No automatic items provide a cross-check. Every expected slot must
		// appear exactly once, including explicitly unanswered questions.
		return GradeResult{Source: ScoreSourceUnmatched}
	}
	res.MaxScore = round2(res.MaxScore)
	res.Score = round2(math.Min(res.Score, res.MaxScore))
	switch {
	case matched == 0 && len(r.Questions) > 0:
		res.Source = ScoreSourceUnmatched
	case manual > 0 && fallback == 0:
		res.Source = ScoreSourceMixed
	case fallback == 0:
		res.Source = ScoreSourceServer
	case serverGraded > 0:
		res.Source = ScoreSourceMixed
	default:
		res.Source = ScoreSourceClient
	}
	return res
}

// gradeNative scores the application's own answer record. The server wrote it, so every
// question a student received is present exactly once and carries the names of the key.
func gradeNative(key *AnswerKey, r *Report) GradeResult {
	res := GradeResult{Source: ScoreSourceServer}
	matched := 0
	for _, q := range r.Questions {
		kq := key.byID(q.ID)
		switch {
		case kq.ID == "":
			q.AwardedPoints, q.MaxPoints, q.EvaluationEnabled = 0, 0, false // a question without points
		case isEssay(kq.Type):
			matched++
			q.AwardedPoints, q.MaxPoints = 0, math.Max(kq.Points, 0)
			res.Source = ScoreSourceMixed
		case kq.Gradable:
			matched++
			q.MaxPoints = kq.Points
			q.AwardedPoints = gradeQuestion(&kq, q)
			q.Status = gradeStatus(q.AwardedPoints, kq.Points)
			q.CorrectAnswer = keyCorrectAnswer(&kq)
		default:
			matched++
			q.AwardedPoints, q.MaxPoints = 0, math.Max(kq.Points, 0)
			res.Source = ScoreSourceMixed
		}
		res.Score += q.AwardedPoints
		res.MaxScore += q.MaxPoints
		res.Questions = append(res.Questions, q)
	}
	if matched == 0 && len(r.Questions) > 0 {
		res.Source = ScoreSourceUnmatched
	}
	res.MaxScore = round2(res.MaxScore)
	res.Score = round2(math.Max(0, math.Min(res.Score, res.MaxScore)))
	return res
}

// gradeQuestion scores one answer the way the iSpring player does (docs/penilaian-soal.md).
// The result is negative when a wrong answer costs points.
func gradeQuestion(kq *KeyQuestion, q Question) float64 {
	if q.AnswerState == AnswerStateEmpty {
		return 0
	}
	if kq.Crafter != nil {
		return kq.judge(q)
	}
	switch kq.Type {
	case KeyTypeMultipleChoice, KeyTypeTrueFalse:
		if len(kq.Scores) > 0 {
			return kq.sumScores(q.UserChoices)
		}
		return kq.credit(0, 0, len(q.UserChoices) == 1 && containsNorm(kq.Correct, q.UserChoices[0]))
	case KeyTypeMultipleResponse:
		if len(kq.Scores) > 0 {
			return kq.sumScores(q.UserChoices)
		}
		picked := make(map[string]bool, len(q.UserChoices))
		right, wrong := 0, 0
		for _, c := range q.UserChoices {
			n := NormalizeText(c)
			if n == "" || picked[n] {
				continue
			}
			picked[n] = true
			if containsNorm(kq.Correct, c) {
				right++
			} else {
				wrong++
			}
		}
		return kq.credit(right, len(kq.Correct)+wrong, right == len(kq.Correct) && wrong == 0)
	case KeyTypeMatching, KeyTypeDND:
		want := make(map[string]string, len(kq.Pairs))
		for _, p := range kq.Pairs {
			want[NormalizeText(p[0])] = NormalizeText(p[1])
		}
		done := make(map[string]bool, len(q.UserPairs))
		right, wrong := 0, 0
		for _, p := range q.UserPairs {
			premise := NormalizeText(p[0])
			if done[premise] {
				continue
			}
			done[premise] = true
			if r, ok := want[premise]; ok && r == NormalizeText(p[1]) {
				right++
			} else {
				wrong++
			}
		}
		points := kq.credit(right, len(kq.Pairs), right == len(kq.Pairs) && wrong == 0)
		if points == 0-kq.Penalty && (kq.Type == KeyTypeDND || right+wrong < len(kq.Pairs)) {
			return 0 // like the player: no penalty for an unfinished answer or drag and drop
		}
		return points
	case KeyTypeSequence:
		right := 0
		for i, item := range kq.Correct {
			if i < len(q.UserOrder) && NormalizeText(q.UserOrder[i]) == NormalizeText(item) {
				right++
			}
		}
		return kq.credit(right, len(kq.Correct), right == len(kq.Correct) && len(q.UserOrder) == len(kq.Correct))
	case KeyTypeTypeIn:
		return kq.credit(0, 0, kq.accepts(kq.Correct, q.UserAnswer))
	case KeyTypeNumeric:
		value, ok := typedNumber(q.UserAnswer)
		return kq.credit(0, 0, ok && slices.ContainsFunc(kq.Numbers, func(r NumberRule) bool { return r.accepts(value) }))
	case KeyTypeBlanks, KeyTypeSelect, KeyTypeWordBank:
		right := 0
		for i, accepted := range kq.Blanks {
			if i < len(q.UserBlanks) && kq.accepts(accepted, q.UserBlanks[i]) {
				right++
			}
		}
		return kq.credit(right, len(kq.Blanks), right == len(kq.Blanks))
	case KeyTypeHotspot:
		return kq.gradeHotspot(q.UserPoints)
	}
	return 0
}

// accepts compares typed or chosen words. Spaces at the ends and double spaces never count.
func (kq *KeyQuestion) accepts(accepted []string, answer string) bool {
	if clean(answer) == "" {
		return false
	}
	if kq.CaseSensitive {
		return slices.Contains(accepted, clean(answer))
	}
	return containsNorm(accepted, answer)
}

func (kq *KeyQuestion) sumScores(choices []string) float64 {
	total := 0.0
	for i, name := range kq.Choices {
		if i < len(kq.Scores) && containsNorm(choices, name) {
			total += kq.Scores[i]
		}
	}
	return round2(total)
}

// credit gives full points, a share when the question allows it, or takes the penalty.
func (kq *KeyQuestion) credit(right, total int, allCorrect bool) float64 {
	if allCorrect {
		return kq.Points
	}
	if kq.Partial && total > 0 && right > 0 {
		return round2(kq.Points * float64(right) / float64(total))
	}
	if kq.Partial && total > 0 {
		return 0 // the player takes no points where a part could have earned some
	}
	return 0 - kq.Penalty
}

// typedNumber reads a number typed with a comma or a point as decimal mark.
func typedNumber(s string) (float64, bool) {
	s = strings.ReplaceAll(strings.ReplaceAll(clean(s), " ", ""), "−", "-")
	if comma, point := strings.LastIndex(s, ","), strings.LastIndex(s, "."); comma >= 0 && point >= 0 {
		// 1.234,5 or 1,234.5: the last mark is the decimal one.
		if comma > point {
			s = strings.ReplaceAll(s, ".", "")
		} else {
			s = strings.ReplaceAll(s, ",", "")
		}
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
	return v, err == nil && !math.IsInf(v, 0) && !math.IsNaN(v)
}

func (r NumberRule) accepts(v float64) bool {
	same := func(a float64) bool { return math.Abs(v-a) <= 1e-9*math.Max(1, math.Abs(a)) }
	switch r.Op {
	case "equal":
		return same(r.A)
	case "notEqual":
		return !same(r.A)
	case "greaterThan":
		return v > r.A && !same(r.A)
	case "greaterThanOrEqual":
		return v > r.A || same(r.A)
	case "lessThan":
		return v < r.A && !same(r.A)
	case "lessThanOrEqual":
		return v < r.A || same(r.A)
	case "between":
		return (v > r.A || same(r.A)) && (v < r.B || same(r.B))
	}
	return false
}

func (kq *KeyQuestion) gradeHotspot(points [][2]float64) float64 {
	hit := make([]bool, len(kq.Areas))
	wrong := 0
	for _, p := range points {
		found := false
		for i, a := range kq.Areas {
			if a.contains(p) {
				found = true
				if a.Correct {
					hit[i] = true
				} else {
					wrong++
				}
			}
		}
		if !found {
			wrong++
		}
	}
	right, total := 0, 0
	for i, a := range kq.Areas {
		if a.Correct {
			total++
			if hit[i] {
				right++
			}
		}
	}
	return kq.credit(right, total+wrong, right == total && wrong == 0)
}

func (a KeyArea) contains(p [2]float64) bool {
	x, y := p[0]-a.Box[0], p[1]-a.Box[1]
	switch a.Shape {
	case "oval":
		dx, dy := x/a.Box[2]-.5, y/a.Box[3]-.5
		return dx*dx+dy*dy <= .25
	case "freeform":
		inside := false
		for i, j := 0, len(a.Points)-1; i < len(a.Points); j, i = i, i+1 {
			q, r := a.Points[i], a.Points[j]
			if (q[1] > p[1]) != (r[1] > p[1]) && p[0] < (r[0]-q[0])*(p[1]-q[1])/(r[1]-q[1])+q[0] {
				inside = !inside
			}
		}
		return inside
	}
	return x >= 0 && y >= 0 && x <= a.Box[2] && y <= a.Box[3]
}

// GradeWithKey grades one stored answer again, for a key corrected after the exam.
func GradeWithKey(kq KeyQuestion, q Question) (points float64, status, correct string) {
	points = gradeQuestion(&kq, q)
	return points, gradeStatus(points, kq.Points), keyCorrectAnswer(&kq)
}

func gradeStatus(awarded, max float64) string {
	switch {
	case awarded >= max && max > 0:
		return "correct"
	case awarded > 0:
		return "partially"
	default:
		return "incorrect"
	}
}

// keyCorrectAnswer formats the key like the parser's CorrectAnswer display strings.
func keyCorrectAnswer(kq *KeyQuestion) string {
	if kq.Shown != "" {
		return kq.Shown
	}
	switch kq.Type {
	case KeyTypeMatching, KeyTypeDND, KeyTypeStatements:
		out := make([]string, 0, len(kq.Pairs))
		for _, p := range kq.Pairs {
			out = append(out, p[0]+" - "+p[1])
		}
		return strings.Join(out, "; ")
	case KeyTypeSequence:
		out := make([]string, 0, len(kq.Correct))
		for i, item := range kq.Correct {
			out = append(out, fmt.Sprintf("%d. %s", i+1, item))
		}
		return strings.Join(out, "; ")
	case KeyTypeNumeric:
		out := make([]string, 0, len(kq.Numbers))
		for _, r := range kq.Numbers {
			out = append(out, r.words())
		}
		return strings.Join(out, " atau ")
	case KeyTypeBlanks, KeyTypeSelect, KeyTypeWordBank:
		out := make([]string, 0, len(kq.Blanks))
		for _, accepted := range kq.Blanks {
			out = append(out, strings.Join(accepted, " / "))
		}
		return strings.Join(out, "; ")
	case KeyTypeHotspot:
		return "Area yang ditandai pada gambar"
	default:
		return strings.Join(kq.Correct, "; ")
	}
}

func (r NumberRule) words() string {
	number := func(v float64) string { return strings.Replace(strconv.FormatFloat(v, 'f', -1, 64), ".", ",", 1) }
	switch r.Op {
	case "between":
		return number(r.A) + " sampai " + number(r.B)
	case "notEqual":
		return "selain " + number(r.A)
	case "greaterThan":
		return "lebih dari " + number(r.A)
	case "greaterThanOrEqual":
		return number(r.A) + " atau lebih"
	case "lessThan":
		return "kurang dari " + number(r.A)
	case "lessThanOrEqual":
		return number(r.A) + " atau kurang"
	}
	return number(r.A)
}

func containsNorm(values []string, v string) bool {
	n := NormalizeText(v)
	for _, x := range values {
		if NormalizeText(x) == n {
			return true
		}
	}
	return false
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
