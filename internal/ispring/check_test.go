package ispring

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

// checkFixture is a complete two-question package: question 1 has a picture whose exported
// file name differs from its reference, the way iSpring converts some PNG files to JPG.
const checkFixture = `{"d":{
 "sl":{"g":[{"T":"PG","s":{"st":"randomSelection","rs":1},"S":[
  {"i":"q1","tp":"MultipleChoice","D":{"d":["Perhatikan gambar"]},"at":{"i":{"i":"storage://images/a.png"}},
   "s":{"ee":true,"e":{"t":"byQuestion","pt":5}},
   "C":{"chs":[{"c":true,"t":{"d":["RahasiaBenar"]}},{"c":false,"t":{"d":["Salah"]}}]}},
  {"i":"q2","tp":"Matching","D":{"d":["Jodohkan"]},"s":{"ee":true,"e":{"t":"byQuestion","pt":5}},
   "C":{"m":[{"p":{"t":{"d":["A"]}},"r":{"t":{"d":["1"]}}},{"p":{"t":{"d":["B"]}},"r":{"t":{"d":["2"]}}}]}}]}]},
 "T":"Kimia kelas 11","s":{"q":{"t":{"e":false}},"r":{"ss":{"e":true}}}},
 "rs":{"i":{"storage://images/a.png":{"s":"data\\images\\a.jpg"},"storage://images/cover.jpg":{"s":"data\\images\\cover.jpg"}},"a":{},"v":{}}}`

func checkFixtureHTML(t *testing.T, edits ...string) []byte {
	t.Helper()
	data := checkFixture
	for i := 0; i+1 < len(edits); i += 2 {
		if !strings.Contains(data, edits[i]) {
			t.Fatalf("fixture has no %q", edits[i])
		}
		data = strings.Replace(data, edits[i], edits[i+1], 1)
	}
	return []byte(`<html><script src="data/player.js?s=1"></script><script>var data = "` +
		base64.StdEncoding.EncodeToString([]byte(data)) + `";
		QuizPlayer.start("content", "abc-1", data, 1, "https://example.test", false, false, "prompt", function(player) {});</script></html>`)
}

func missing(names ...string) func(string) string {
	return func(rel string) string {
		for _, n := range names {
			if rel == n {
				return "tidak ditemukan"
			}
		}
		return ""
	}
}

func TestCheckPackage(t *testing.T) {
	key := `{"c":true,"t":{"d":["RahasiaBenar"]}}`
	tests := []struct {
		name     string
		edits    []string
		missing  []string
		code     string // the only expected finding; "" for a clean package
		severity string
		question int
	}{
		// Drawing part of a pool is how schools give each student a different set.
		{name: "complete with random draw"},
		{name: "no key", edits: []string{key, strings.Replace(key, "true", "false", 1)}, code: "no_key", severity: SeverityError, question: 1},
		{name: "zero points", edits: []string{`"pt":5`, `"pt":0`}, code: "no_points", severity: SeverityError, question: 1},
		{name: "no pairs", edits: []string{`"C":{"m":[`, `"C":{"m":[],"x":[`}, code: "no_key", severity: SeverityError, question: 2},
		{name: "question picture", missing: []string{"data/images/a.jpg"}, code: "asset", severity: SeverityError, question: 1},
		{name: "cover picture", missing: []string{"data/images/cover.jpg"}, code: "asset", severity: SeverityError},
		{name: "player", missing: []string{"data/player.js"}, code: "player_file", severity: SeverityError},
		{name: "incomplete ZIP is one finding", missing: []string{"data/player.js", "data/images/a.jpg", "data/images/cover.jpg"}, code: "player_file", severity: SeverityError},
		{name: "result sending off", edits: []string{`"ss":{"e":true}`, `"ss":{"e":false}`}},
		{name: "penalty", edits: []string{`"pt":5`, `"pt":5,"p":-2`}, code: "penalty", severity: SeverityWarning, question: 1},
		{name: "result sending unknown", edits: []string{`"ss":{"e":true}`, `"ss":{}`}},
		{name: "draw exceeds pool", edits: []string{`"rs":1`, `"rs":10`}, code: "draw_exceeds_pool", severity: SeverityWarning},
		{name: "drawn questions with other points", edits: []string{`"pt":5`, `"pt":8`}, code: "draw_points_differ", severity: SeverityWarning},
		{name: "other points without a draw", edits: []string{`"pt":5`, `"pt":8`, `"st":"randomSelection","rs":1`, `"st":"allQuestions","rs":1`}},
		{name: "all questions ignores draw count", edits: []string{`"st":"randomSelection","rs":1`, `"st":"allQuestions","rs":10`}},
		{name: "repeated option", edits: []string{"Salah", "rahasiabenar"}, code: "option_repeated", severity: SeverityWarning, question: 1},
		{name: "empty option", edits: []string{`"d":["Salah"]`, `"d":[]`}, code: "option_empty", severity: SeverityWarning, question: 1},
		{name: "points per answer", edits: []string{`"byQuestion","pt":5`, `"byAnswer","pt":0`}, code: "points_per_answer", severity: SeverityError, question: 1},
		{name: "survey question", edits: []string{`"ee":true`, `"ee":false`}, code: "not_scored", severity: SeverityWarning, question: 1},
		{name: "essay needs no key", edits: []string{"MultipleChoice", "Essay"}},
		{name: "typed answer without key", edits: []string{"MultipleChoice", "Numeric"}, code: "no_key", severity: SeverityError, question: 1},
		{name: "unknown type", edits: []string{"MultipleChoice", "Mystery"}, code: "type_unknown", severity: SeverityError, question: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := CheckPackage(checkFixtureHTML(t, tt.edits...), nil, missing(tt.missing...))
			raw, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			if !r.Readable || r.QuizTitle != "Kimia kelas 11" || r.TotalQuestions != 2 || r.ImageQuestions != 1 {
				t.Fatalf("summary = %s", raw)
			}
			if strings.Contains(string(raw), "RahasiaBenar") {
				t.Fatalf("report leaks an answer: %s", raw)
			}
			if tt.code == "" {
				if len(r.Findings) != 0 {
					t.Fatalf("unexpected findings: %s", raw)
				}
				return
			}
			if len(r.Findings) != 1 {
				t.Fatalf("want one finding, got %s", raw)
			}
			f := r.Findings[0]
			if f.Message == "" || f.Fix == "" {
				t.Fatalf("finding must say what is wrong and how to fix it: %+v", f)
			}
			if f.Code != tt.code || f.Severity != tt.severity || f.Question != tt.question {
				t.Fatalf("finding = %+v", f)
			}
			if wantErrors := tt.severity == SeverityError; (r.ErrorCount == 1) != wantErrors || r.ErrorCount+r.WarningCount != 1 {
				t.Fatalf("counts = %s", raw)
			}
		})
	}
}

func TestCheckPackageRefusesUnreadable(t *testing.T) {
	r := CheckPackage([]byte("<html></html>"), nil, missing())
	if r.Readable || r.ErrorCount != 1 || r.Findings[0].Code != "unreadable" {
		t.Fatalf("report = %+v", r)
	}
}

func TestCheckPackageSurveyAndOpenEssays(t *testing.T) {
	unscored := []string{`"ee":true,"e":{"t":"byQuestion","pt":5}`, `"ee":false`, `"ee":true,"e":{"t":"byQuestion","pt":5}`, `"ee":false`}
	r := CheckPackage(checkFixtureHTML(t, unscored...), nil, missing())
	if r.ErrorCount != 1 || r.Findings[0].Code != "survey_only" {
		t.Fatalf("survey = %+v", r)
	}
	// An essay without points can still be used: the teacher enters the maximum later.
	html := checkFixtureHTML(t, append([]string{"MultipleChoice", "Essay", `"tp":"Matching"`, `"tp":"Essay"`}, unscored...)...)
	r = CheckPackage(html, nil, missing())
	if r.ErrorCount != 0 || r.WarningCount != 2 || r.Findings[0].Code != "essay_points" {
		t.Fatalf("essays = %+v", r)
	}
	key, err := ExtractAnswerKeyWith(html, map[string]float64{"q1": 10, "q2": 20})
	if err != nil || len(key.Questions) != 2 || !key.Questions[0].TeacherPoints || key.EssayPoints()["q2"] != 20 {
		t.Fatalf("key = %+v, %v", key, err)
	}
}
