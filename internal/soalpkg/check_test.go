package soalpkg

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckPackagePictures(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 64, 64))); err != nil {
		t.Fatal(err)
	}
	good := buf.Bytes()
	data := `{"d":{"sl":{"g":[{"s":{"st":"allQuestions"},"S":[{"i":"q1","tp":"MultipleChoice","D":{"d":["Q"]},"at":{"i":{"i":"storage://images/a.png"}},"s":{"e":{"t":"byQuestion","pt":5}},"C":{"chs":[{"c":true,"t":{"d":["A"]}},{"c":false,"t":{"d":["B"]}}]}}]}]},"s":{"q":{"t":{}},"r":{"ss":{"e":true}}}},"rs":{"i":{"storage://images/a.png":{"s":"data\\images\\a.png"}}}}`
	index := `<script>var data = "` + base64.StdEncoding.EncodeToString([]byte(data)) + `"; QuizPlayer.start("content", "a-1", data, 1, "", false, false, "prompt", f);</script>`

	for _, tt := range []struct {
		name, file string
		content    []byte
		want       string
	}{
		{"complete", "a.png", good, ""},
		{"other letter case", "A.PNG", good, ""},
		{"missing", "b.png", good, "Gambar tidak ada di dalam ZIP, jadi tidak akan muncul di layar siswa."},
		{"empty", "a.png", nil, "Gambar rusak (filenya kosong), jadi tidak akan muncul di layar siswa."},
		{"not a picture", "a.png", []byte("<html>404</html>"), "Gambar rusak, jadi tidak akan muncul di layar siswa."},
		{"cut short", "a.png", good[:len(good)-20], "Gambar rusak (terpotong), jadi tidak akan muncul di layar siswa."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.MkdirAll(filepath.Join(dir, "data", "images"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(index), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "data", "images", tt.file), tt.content, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "data", "player.js"), []byte("initializationCompleteEvent currentSession slidePoolState persistState"), 0o644); err != nil {
				t.Fatal(err)
			}
			r, err := CheckPackage(dir, nil)
			if err != nil {
				t.Fatal(err)
			}
			got := ""
			if len(r.Findings) > 0 {
				got = r.Findings[0].Message
			}
			if got != tt.want || len(r.Findings) > 1 {
				t.Fatalf("findings = %+v, want %q", r.Findings, tt.want)
			}
		})
	}
}
