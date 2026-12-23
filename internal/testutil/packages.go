package testutil

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ExamQuiz is a small iSpring export: a picture-less question with a sound, whose options
// Jakarta (the key) and Bandung are shuffled, and a true/false question.
const ExamQuiz = `{"d":{"T":"Ujian contoh","sl":{"g":[{"T":"Bagian 1","s":{"st":"allQuestions"},"S":[
 {"i":"q1","tp":"MultipleChoice","D":{"d":["TEKS_SOAL"]},"at":{"a":{"a":"storage://sounds/a.mp3"}},"s":{"s":true,"e":{"t":"byQuestion","pt":10}},
  "C":{"chs":[{"c":true,"t":{"d":["Jakarta"]}},{"c":false,"t":{"d":["Bandung"]}}]}},
 {"i":"q2","tp":"TrueFalse","D":{"d":["Air mendidih pada 100 derajat Celsius."]},"s":{"e":{"t":"byQuestion","pt":10}},
  "C":{"chs":[{"c":true,"t":{"d":["True"]}},{"c":false,"t":{"d":["False"]}}]}}]}]}},
 "rs":{"i":{},"a":{"storage://sounds/a.mp3":{"s":"data/listening.mp3"}},"v":{}}}`

// ExamIndexHTML is the index.html of ExamQuiz. text is its first question.
func ExamIndexHTML(text string) string {
	data := base64.StdEncoding.EncodeToString([]byte(strings.Replace(ExamQuiz, "TEKS_SOAL", text, 1)))
	return `<html><head></head><body><script>var data = "` + data + `";</script></body></html>`
}

// ExamFiles lists the files of ExamQuiz by path.
func ExamFiles(text string) map[string]string {
	return map[string]string{
		"index.html":         ExamIndexHTML(text),
		"data/player.js":     "// player",
		"data/listening.mp3": "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ",
	}
}

// WriteExamPackage stores ExamQuiz as an uploaded package. text is its first question.
func WriteExamPackage(t *testing.T, soalDir, slug, uuid, text string) {
	t.Helper()
	dir := filepath.Join(soalDir, slug, uuid)
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range ExamFiles(text) {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
