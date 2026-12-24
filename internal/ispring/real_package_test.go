package ispring

import (
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/saroel01/aether-cbt/internal/soal"
)

// The sample packages were made by teachers in iSpring. They keep the assumptions about
// draws, points and time limits honest.
func TestTeacherPackages(t *testing.T) {
	for _, tt := range []struct {
		dir                                 string
		total, perStudent, minutes, partial int
		points                              float64
		findings                            map[string]int // code -> question, 0 for a group
	}{
		{"KIMIA_XII_UAS_2025 (Published)", 80, 45, 90, 32, 315, map[string]int{"answers_copied": 29}},
		{"INFORMATIKA X (W) (Published)", 60, 60, 90, 33, 444, map[string]int{"draw_exceeds_pool": 0}},
	} {
		t.Run(tt.dir, func(t *testing.T) {
			html, err := os.ReadFile(filepath.Join("..", "..", "contoh_soal", tt.dir, "index.html"))
			if err != nil {
				t.Skip(err)
			}
			key, err := ExtractAnswerKey(html)
			if err != nil {
				t.Fatal(err)
			}
			s := SummarizeKey(key)
			if s.TotalQuestions != tt.total || s.QuestionsPerStudent != tt.perStudent || s.Minutes != tt.minutes || s.ServerGradableCount != tt.total {
				t.Fatalf("summary = %+v", s)
			}
			partial := 0
			for _, q := range key.Questions {
				if q.Partial {
					partial++
				}
			}
			if partial != tt.partial {
				t.Fatalf("%d questions with partial scores", partial)
			}
			report := CheckPackage(html, nil, missing())
			if report.PerStudent != tt.perStudent || report.ErrorCount != 0 {
				t.Fatalf("report = %+v", report)
			}
			for _, f := range report.Findings {
				if question, ok := tt.findings[f.Code]; !ok || f.Question != question {
					t.Errorf("finding = %+v", f)
				}
			}
			if len(report.Findings) == 0 {
				t.Error("no findings")
			}
			// Students get different questions, but always as many and worth as much.
			doc, _, err := ReadDocument(html)
			if err != nil {
				t.Fatal(err)
			}
			random := rand.New(rand.NewPCG(1, 2))
			for range 20 {
				paper, points := soal.NewPaper(doc, random.Perm), 0.0
				for _, item := range paper.Items {
					points += doc.Questions[item.Question].Points
				}
				if len(paper.Items) != tt.perStudent || points != tt.points {
					t.Fatalf("%d questions worth %v", len(paper.Items), points)
				}
				// The key a student is shown afterwards is an answer worth full points.
				answers := make([]soal.Answer, len(paper.Items))
				for i, item := range paper.Items {
					q := &doc.Questions[item.Question]
					k, _ := key.Question(q.ID)
					answers[i] = Solve(q, k).Shown(item, q).Answer
				}
				detail, refused, err := soal.Compose(doc, paper, answers)
				if err != nil || len(refused) > 0 {
					t.Fatal(refused, err)
				}
				sent, err := ParseDetailedResults(detail)
				if err != nil {
					t.Fatal(err)
				}
				if got := Grade(key, sent); math.Abs(got.Score-tt.points) > 1e-9 {
					t.Fatalf("the key earns %v of %v", got.Score, tt.points)
				}
			}
		})
	}
}
