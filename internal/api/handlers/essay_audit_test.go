package handlers

import (
	"bytes"
	"strings"
	"testing"

	"github.com/jung-kurt/gofpdf"
	"golang.org/x/image/font/gofont/goregular"
)

// Check the rendered page text, not arbitrary bytes in a compressed stream.
// The same extractor supports legacy core fonts and embedded Unicode fonts.
func testPDFContains(t *testing.T, raw []byte, text string) bool {
	t.Helper()
	for _, page := range extractPDF(t, raw).Pages {
		for _, run := range page.TextRuns {
			if strings.Contains(run, text) {
				return true
			}
		}
	}
	return false
}

func TestPDFContainsSupportsLegacyAndUnicodeFonts(t *testing.T) {
	for _, tc := range []struct{ family, text string }{
		{"Arial", "Penilaian: Perlu dikoreksi"},
		{"Go", "Penilaian: Perlu dikoreksi (H₂O, ΔH →, ∊)"},
	} {
		t.Run(tc.family, func(t *testing.T) {
			pdf := gofpdf.New("P", "mm", "A4", "")
			if tc.family == "Go" {
				pdf.AddUTF8FontFromBytes(tc.family, "", goregular.TTF)
			}
			pdf.AddPage()
			pdf.SetFont(tc.family, "", 10)
			pdf.Cell(150, 6, tc.text)
			var buf bytes.Buffer
			if err := pdf.Output(&buf); err != nil {
				t.Fatal(err)
			}
			if !testPDFContains(t, buf.Bytes(), tc.text) || testPDFContains(t, buf.Bytes(), "Sudah dikoreksi") {
				t.Fatal("PDF text assertion ignored or misread a page label")
			}
		})
	}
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
