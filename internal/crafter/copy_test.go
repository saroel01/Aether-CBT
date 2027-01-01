package crafter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The packages below this folder are copies. An edit here would make CBT judge an answer
// differently from Aether Quiz Crafter, so it is refused: change Crafter and copy again.
func TestCopiesAreUntouched(t *testing.T) {
	raw, err := os.ReadFile("SUMBER.json")
	if err != nil {
		t.Fatal(err)
	}
	var source struct {
		Commit string            `json:"commit"`
		Files  map[string]string `json:"files"`
		Page   map[string]string `json:"page"`
	}
	if err := json.Unmarshal(raw, &source); err != nil || len(source.Commit) != 40 {
		t.Fatalf("SUMBER.json: %v", err)
	}
	found := 0
	for _, name := range []string{"quiz", "presentation", "preview"} {
		files, _ := filepath.Glob(filepath.Join(name, "*"))
		for _, file := range files {
			found++
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(raw)
			if source.Files[filepath.ToSlash(file)] != hex.EncodeToString(sum[:]) {
				t.Errorf("%s was edited here; change it in Crafter and run go run ./scripts/copycrafter", file)
			}
		}
	}
	if len(source.Page) == 0 {
		t.Error("the student page is missing")
	}
	for file, want := range source.Page {
		raw, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		if sum := sha256.Sum256(raw); want != hex.EncodeToString(sum[:]) {
			t.Errorf("%s was edited here; change it in Crafter and run go run ./scripts/copycrafter", file)
		}
	}
	if found != len(source.Files) {
		t.Errorf("%d files, %d expected", found, len(source.Files))
	}
}
