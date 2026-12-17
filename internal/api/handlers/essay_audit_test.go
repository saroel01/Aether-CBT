package handlers

import (
	"bytes"
	"compress/zlib"
	"io"
	"regexp"
	"testing"
)

// Gofpdf compresses page content with zlib. Inspect labels in the generated
// document without adding an operating-system PDF tool to the tests.
func testPDFContains(raw []byte, text string) bool {
	streams := regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\nendstream`).FindAllSubmatch(raw, -1)
	for _, stream := range streams {
		r, err := zlib.NewReader(bytes.NewReader(stream[1]))
		if err != nil {
			continue
		}
		decoded, err := io.ReadAll(r)
		r.Close()
		if err == nil && bytes.Contains(decoded, []byte(text)) {
			return true
		}
	}
	return false
}

func TestEssayExportPointsKeepsPendingDistinctFromGradedZero(t *testing.T) {
	for _, tc := range []struct {
		state string
		want  any
	}{
		{"pending", "Perlu dikoreksi"},
		{"blank", "Jawaban kosong"},
		{"graded", float64(0)},
	} {
		if got := essayExportPoints(tc.state, 0); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.state, got, tc.want)
		}
	}
}
