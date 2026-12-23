package soalpkg

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func quizDir(t *testing.T, slides []map[string]any, images map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	resources := map[string]any{}
	for name, content := range images {
		if err := os.MkdirAll(filepath.Join(dir, "data", "images"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "data", "images", name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		resources["storage://images/"+name] = map[string]any{"s": `data\images\` + name}
	}
	raw, err := json.Marshal(map[string]any{"rs": map[string]any{"i": resources},
		"d": map[string]any{"sl": map[string]any{"g": []any{map[string]any{"T": "Grup", "s": map[string]any{"st": "allQuestions"}, "S": slides}}}}})
	if err != nil {
		t.Fatal(err)
	}
	writeQuiz(t, dir, raw)
	return dir
}

func writeQuiz(t *testing.T, dir string, data []byte) {
	t.Helper()
	html := `<script>var data = "` + base64.StdEncoding.EncodeToString(data) + `";</script>`
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(html), 0o644); err != nil {
		t.Fatal(err)
	}
}

func slide(id, text, image string, right int, choices ...string) map[string]any {
	list := []any{}
	for i, c := range choices {
		list = append(list, map[string]any{"i": id + fmt.Sprint(i), "c": i == right, "t": map[string]any{"d": []string{c}}})
	}
	s := map[string]any{"i": id, "tp": "MultipleChoice", "D": map[string]any{"d": []string{text}},
		"s": map[string]any{"e": map[string]any{"t": "byQuestion", "pt": 1}}, "C": map[string]any{"chs": list}}
	if image != "" {
		s["at"] = map[string]any{"i": map[string]any{"i": "storage://images/" + image}}
	}
	return s
}

func TestComparePackagesMatchesByContent(t *testing.T) {
	before := quizDir(t, []map[string]any{
		slide("a", "Satu", "", 0, "x", "y"),
		slide("b", "Dua", "lama.png", 0, "x", "y"),
		slide("c", "Tiga", "sama.png", 0, "x", "y"),
		slide("d", "Empat", "", 0, "x", "y"),
		slide("e", "Lima", "", 0, "x", "y"),
		slide("f", "Kembar", "", 0, "x", "y"),
		slide("g", "Kembar", "", 0, "x", "y"),
		slide("h", "Enam", "", 0, "x", "y"),
	}, map[string]string{"lama.png": "1", "sama.png": "2"})
	after := quizDir(t, []map[string]any{
		slide("a9", "Satu", "", 1, "y", "x"),          // new ID, options shuffled
		slide("b9", "Dua", "baru.png", 0, "x", "y"),   // same words, other picture
		slide("c9", "Tiga", "ganti.png", 0, "x", "y"), // same picture under another name
		slide("d9", "Empat", "", 1, "x", "y"),         // other key
		slide("e", "Lima diubah", "", 0, "x", "y"),    // kept its ID, new words
		slide("f9", "Kembar", "", 0, "x", "y"),        // cannot be told apart
		slide("g9", "Kembar", "", 0, "x", "y"),
		slide("z", "Tujuh", "", 0, "x", "y"),
	}, map[string]string{"baru.png": "3", "ganti.png": "2"})
	got, err := ComparePackages(before, after)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"same:a", "changed:b", "same:c", "changed:d", "changed:e", "new:", "new:", "new:", "removed:f", "removed:g", "removed:h"}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i, m := range got {
		if m.Status+":"+m.OldID != want[i] {
			t.Errorf("%d: %s:%s, want %s", i, m.Status, m.OldID, want[i])
		}
	}
	// Equal questions are still matched when the export keeps their IDs.
	same, err := ComparePackages(before, before)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range same {
		if m.Status != QuestionSame || m.OldID != m.ID {
			t.Errorf("unchanged package: %+v", m)
		}
	}
}

// The school's own quizzes with every ID replaced, as after a fresh export, and one
// question edited.
func TestComparePackagesRealQuizzes(t *testing.T) {
	dirs, _ := filepath.Glob(filepath.Join("..", "..", "contoh_soal", "*"))
	if len(dirs) == 0 {
		t.Skip("no sample packages")
	}
	blob := regexp.MustCompile(`var data = "([A-Za-z0-9+/=]+)"`)
	for _, dir := range dirs {
		html, err := os.ReadFile(filepath.Join(dir, "index.html"))
		if err != nil {
			t.Fatal(err)
		}
		data, err := base64.StdEncoding.DecodeString(string(blob.FindSubmatch(html)[1]))
		if err != nil {
			t.Fatal(err)
		}
		var root map[string]any
		if err := json.Unmarshal(data, &root); err != nil {
			t.Fatal(err)
		}
		n, total := 0, 0
		edited := false
		for _, g := range root["d"].(map[string]any)["sl"].(map[string]any)["g"].([]any) {
			for _, s := range g.(map[string]any)["S"].([]any) {
				var renew func(any)
				renew = func(node any) {
					switch v := node.(type) {
					case map[string]any:
						if id, ok := v["i"].(string); ok && len(id) < 40 {
							n++
							v["i"] = fmt.Sprint("baru-", n)
						}
						for _, c := range v {
							renew(c)
						}
					case []any:
						for _, c := range v {
							renew(c)
						}
					}
				}
				renew(s)
				total++
				if d := s.(map[string]any)["D"].(map[string]any)["d"].([]any); !edited && total == 5 {
					d[0], edited = "Kalimat baru.", true
				}
			}
		}
		raw, _ := json.Marshal(root)
		after := t.TempDir()
		writeQuiz(t, after, raw)
		got, err := ComparePackages(dir, after)
		if err != nil {
			t.Fatal(err)
		}
		same := 0
		for _, m := range got {
			if m.Status == QuestionSame {
				same++
				if m.Position != m.OldPosition {
					t.Errorf("%s: soal %d linked to %d", dir, m.Position, m.OldPosition)
				}
			}
		}
		if same != total-1 {
			t.Errorf("%s: %d of %d carried", dir, same, total)
		}
	}
}
