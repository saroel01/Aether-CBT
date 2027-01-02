package ispring

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/saroel01/aether-cbt/internal/soal"
)

// What an iSpring package becomes must not change when the application learns to read other
// packages. The recorded quiz has every question type; the other two were made by teachers.
func TestISpringPackagesStayTheSame(t *testing.T) {
	for name, want := range map[string]string{
		"recorded":                       "20e5f811d83af5802f69354c751503497b34e446e038c09bb1de5d2585c802d9",
		"KIMIA_XII_UAS_2025 (Published)": "3090e3a8017a757c53c9c4c5dc503dd4bc7f34406509c6cb59d820bc1834f4b7",
		"INFORMATIKA X (W) (Published)":  "41052b85e7a4ae8035713f3577616fcf36381e956fa59b56bd3a0c8dd05314b8",
	} {
		t.Run(name, func(t *testing.T) {
			html := recordedQuiz(t)
			if name != "recorded" {
				var err error
				if html, err = os.ReadFile(filepath.Join("..", "..", "contoh_soal", name, "index.html")); err != nil {
					t.Skip(err)
				}
			}
			key, err := ExtractAnswerKey(html)
			if err != nil {
				t.Fatal(err)
			}
			doc, problems, err := ReadDocument(html)
			if err != nil {
				t.Fatal(err)
			}
			h := sha256.New()
			out := json.NewEncoder(h)
			add := func(v any) {
				if err := out.Encode(v); err != nil {
					t.Fatal(err)
				}
			}
			add(key)
			add(SummarizeKey(key))
			add(problems)
			add(doc.Files)
			random := rand.New(rand.NewPCG(7, 11))
			for range 25 {
				paper := soal.NewPaper(doc, random.Perm)
				sheet, ok := paper.Sheet(doc)
				if !ok {
					t.Fatal("paper does not fit its own document")
				}
				answers := make([]soal.Answer, len(paper.Items))
				for i, item := range paper.Items {
					q := &doc.Questions[item.Question]
					switch k, _ := key.Question(q.ID); random.IntN(4) {
					case 0: // empty
					case 1: // somebody else's answer, mostly wrong or refused
						answers[i] = soal.Answer{Picks: []int{random.IntN(3)}, Order: random.Perm(len(q.Options)), Text: "7", Texts: []string{"x"}, Points: [][2]float64{{.3, .4}}}
						for range max(len(q.Targets), len(q.Lists), q.Gaps()) {
							answers[i].Slots = append(answers[i].Slots, random.IntN(4)-1)
						}
					default:
						answers[i] = Solve(q, k).Shown(item, q).Answer
					}
				}
				detail, refused, err := soal.Compose(doc, paper, answers)
				if err != nil {
					t.Fatal(err)
				}
				report, err := ParseDetailedResults(detail)
				if err != nil {
					t.Fatal(err)
				}
				add(paper)
				add(sheet)
				add(detail)
				add(refused)
				add(Grade(key, report))
			}
			if got := hex.EncodeToString(h.Sum(nil)); got != want {
				t.Errorf("result changed: %s", got)
			}
		})
	}
}

func recordedQuiz(t *testing.T) []byte {
	t.Helper()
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
		Root json.RawMessage `json:"root"`
	}
	if err := json.NewDecoder(z).Decode(&fixture); err != nil {
		t.Fatal(err)
	}
	return encodePlayerData(string(fixture.Root))
}
