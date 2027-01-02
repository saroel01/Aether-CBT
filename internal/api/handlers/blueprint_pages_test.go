package handlers

import (
	"bytes"
	"strings"
	"testing"
)

// A goal that fills more than a page goes on over the next one instead of running off the paper.
func TestBlueprintRowsTallerThanAPage(t *testing.T) {
	pages := func(goals ...string) int {
		t.Helper()
		var rows []blueprintRowPrint
		for i, goal := range goals {
			rows = append(rows, blueprintRowPrint{number: i + 1, material: "Sel", tp: goal, difficulty: "Mudah"})
		}
		raw, err := renderBlueprint("Ujian", blueprintHeading{subject: "Biologi"}, rows)
		if err != nil {
			t.Fatal(err)
		}
		return bytes.Count(raw, []byte("/Type /Page\n"))
	}
	long := strings.Repeat("menjelaskan ", 166)
	if got := pages("Pendek", "Pendek"); got != 1 {
		t.Errorf("two short rows take %d pages", got)
	}
	if got := pages("Pendek", long, "Pendek"); got != 2 && got != 3 {
		t.Errorf("a long row takes %d pages", got)
	}
}
