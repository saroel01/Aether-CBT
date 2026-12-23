package ispring

import (
	"compress/gzip"
	"encoding/json"
	"math"
	"os"
	"testing"

	"github.com/saroel01/aether-cbt/internal/soal"
)

// The fixture was recorded by answering a synthetic quiz at random in the iSpring player
// and keeping the points it reported. It covers every question type with and without
// partial credit, penalties and points per choice.
func TestScoresMatchPlayer(t *testing.T) {
	f, err := os.Open("testdata/player-scores.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Root  json.RawMessage `json:"root"`
		Cases []struct {
			Score   float64 `json:"score"`
			Answers []struct {
				soal.Answer
				ID      string  `json:"id"`
				Awarded float64 `json:"awarded"`
			} `json:"answers"`
		} `json:"cases"`
	}
	if err := json.NewDecoder(z).Decode(&fixture); err != nil {
		t.Fatal(err)
	}
	html := encodePlayerData(string(fixture.Root))
	key, err := ExtractAnswerKey(html)
	if err != nil {
		t.Fatal(err)
	}
	doc, problems, err := ReadDocument(html)
	if err != nil || len(problems) > 0 {
		t.Fatalf("read document: %v %+v", err, problems)
	}
	if key.Status != AnswerKeyFull {
		t.Fatalf("key status = %s", key.Status)
	}
	paper := &soal.Paper{Version: 1}
	for i := range doc.Questions {
		paper.Items = append(paper.Items, soal.PaperItem{Question: i})
	}
	compared, different := 0, map[string]int{}
	for n, c := range fixture.Cases {
		answers := make([]soal.Answer, len(c.Answers))
		for i, a := range c.Answers {
			answers[i] = a.Answer
		}
		detail, refused, err := soal.Compose(doc, paper, answers)
		if err != nil || len(refused) > 0 {
			t.Fatalf("case %d: %v %v", n, refused, err)
		}
		report, err := ParseDetailedResults(detail)
		if err != nil {
			t.Fatal(err)
		}
		graded := Grade(key, report)
		if graded.Source != ScoreSourceServer || len(graded.Questions) != len(c.Answers) {
			t.Fatalf("case %d: source %s, %d questions", n, graded.Source, len(graded.Questions))
		}
		for i, q := range graded.Questions {
			want := c.Answers[i]
			if want.ID != q.ID {
				t.Fatalf("question order: %s, want %s", q.ID, want.ID)
			}
			compared++
			if math.Abs(q.AwardedPoints-want.Awarded) > .001 {
				if different[q.ID]++; different[q.ID] <= 3 {
					raw, _ := json.Marshal(want.Answer)
					t.Errorf("case %d %s %s: %v points, player gave %v", n, q.ID, raw, q.AwardedPoints, want.Awarded)
				}
			}
		}
		if math.Abs(graded.Score-c.Score) > .02 {
			t.Errorf("case %d: total %v, player gave %v", n, graded.Score, c.Score)
		}
	}
	t.Logf("%d answers compared, %v", compared, different)
}
