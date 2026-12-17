package ispring

import (
	"strings"
	"testing"
)

// Synthetic player metadata, not an exported school quiz. Ordinary iSpring
// Essay surveys have no authoritative weight and must NOT become graded here.
const manualQuiz = `{"d":{"s":{"q":{"sp":{"st":"selectGroups"}}},"sl":{"g":[
 {"s":{"st":"allQuestions"},"S":[
 {"i":"e1","tp":"Essay","v":true,"s":{"ee":true,"e":{"t":"byQuestion","pt":5}},"D":{"d":["Satu"]}}]},
 {"s":{"st":"randomSelection","rs":1},"S":[
 {"i":"e2","tp":"Essay","v":true,"s":{"ee":true,"e":{"t":"byQuestion","pt":10}},"D":{"d":["Dua"]}},
 {"i":"e3","tp":"Essay","v":true,"s":{"ee":true,"e":{"t":"byQuestion","pt":10}},"D":{"d":["Tiga"]}}]}]}}}`

func TestManualOnlyNeedsUnambiguousScoringMetadata(t *testing.T) {
	for _, tc := range []struct{ name, from, to string }{
		{"survey", `"ee":true`, `"ee":false`},
		{"no evaluation flag", `"ee":true,`, ""},
		{"unscored slide", `"e":{"t":"byQuestion","pt":5}`, `"other":{}`},
		{"unknown maximum", "byQuestion", "byAnswer"},
		{"zero", `"pt":5`, `"pt":0`},
		{"unknown type", `"Essay"`, `"ShortAnswer"`},
		{"hidden", `"v":true`, `"v":false`},
		{"missing id", `"e1"`, `""`},
		{"duplicate id", `"e1"`, `"e2"`},
		{"unknown selection", "allQuestions", "notUseQuestions"},
		{"group subset", "selectGroups", "randomSelection"},
		{"missing draw", `"rs":1`, `"rs":0`},
		{"fractional draw", `"rs":1`, `"rs":1.5`},
		{"oversized draw", `"rs":1`, `"rs":3`},
		{"variable draw weight", `"pt":10`, `"pt":12`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key, err := ExtractAnswerKey(encodePlayerData(strings.Replace(manualQuiz, tc.from, tc.to, 1)))
			if err != nil || key.Status != AnswerKeyNone {
				t.Fatalf("ambiguous package accepted: %+v, %v", key, err)
			}
		})
	}
}

func TestVerifiedManualOnlyDraw(t *testing.T) {
	key, err := ExtractAnswerKey(encodePlayerData(manualQuiz))
	if err != nil || key.Status != AnswerKeyPartial || !key.MaxScoreKnown || key.MaxScore != 15 {
		t.Fatalf("manual key = %+v, %v", key, err)
	}
	s := SummarizeKey(key)
	if s.EssayCount != 3 || s.ServerGradableCount != 0 || s.ClientFallbackCount != 0 {
		t.Fatalf("manual coverage: %+v", s)
	}
	const detail = `<quizReport><questions>
<essayQuestion id="e3" status="answered" awardedPoints="10" maxPoints="900"><direction><text>Tiga</text></direction><userAnswer>Contoh jawaban</userAnswer></essayQuestion>
<essayQuestion id="e1" status="notAnswered"><direction><text>Satu</text></direction></essayQuestion>
</questions></quizReport>`
	report, err := ParseDetailedResults(detail)
	if err != nil {
		t.Fatal(err)
	}
	got := Grade(key, report)
	if got.Source != ScoreSourceMixed || got.Score != 0 || got.MaxScore != 15 || len(got.Questions) != 2 {
		t.Fatalf("manual grade: %+v", got)
	}
	a, b := got.Questions[0], got.Questions[1]
	if a.AwardedPoints != 0 || a.MaxPoints != 10 || a.AnswerState != AnswerStateAnswered || a.UserAnswer != "Contoh jawaban" || b.MaxPoints != 5 || b.AnswerState != AnswerStateEmpty || b.AwardedPoints != 0 {
		t.Fatalf("manual baselines: %+v", got.Questions)
	}
	if report.Questions[0].AwardedPoints != 10 {
		t.Fatal("original evidence mutated")
	}
	for _, bad := range []string{
		strings.Replace(detail, `id="e3"`, `id="other"`, 1),
		strings.Replace(detail, `id="e1"`, `id="e2"`, 1),
		strings.Replace(detail, `id="e1"`, `id="e3"`, 1),
		strings.ReplaceAll(detail, "essayQuestion", "typeInQuestion"),
		strings.Replace(detail, "</questions>", `<essayQuestion id="e2" status="notAnswered"/></questions>`, 1),
		"<quizReport/>",
	} {
		r, err := ParseDetailedResults(bad)
		if err != nil {
			t.Fatal(err)
		}
		if g := Grade(key, r); g.Source != ScoreSourceUnmatched || g.Score != 0 || len(g.Questions) > 0 {
			t.Fatalf("invalid draw accepted: %+v", g)
		}
	}
}

func TestMixedManualAwardComesOnlyFromCorrection(t *testing.T) {
	k := gradeTestKey()
	k.Questions = append(k.Questions, KeyQuestion{Type: "Essay", ID: "essay", Points: 5, Text: "Jelaskan"})
	k.MaxScore += 5
	k.Status = AnswerKeyPartial
	g := Grade(k, &Report{Questions: []Question{{ID: "mc", UserChoices: []string{"Keyboard dan mouse"}}, {ID: "essay", Type: "essayQuestion", AwardedPoints: 5, MaxPoints: 10, UserAnswer: "Jawaban", Status: "answered"}}})
	if g.Source != ScoreSourceMixed || g.Score != 10 || g.Questions[1].AwardedPoints != 0 || g.Questions[1].MaxPoints != 5 {
		t.Fatalf("credited unreviewed essay: %+v", g)
	}
}
