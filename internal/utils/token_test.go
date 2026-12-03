package utils

import (
	"strings"
	"testing"
)

func TestGenerateExamToken(t *testing.T) {
	modes := []struct {
		mode    string
		allowed string
	}{
		{"mixed", ExamTokenMixed},
		{"letters", ExamTokenLetters},
		{"digits", ExamTokenDigits},
	}

	for _, tc := range modes {
		for _, length := range []int{6, 7} {
			tok, err := GenerateExamToken(length, tc.mode)
			if err != nil {
				t.Fatalf("GenerateExamToken(%d, %s): %v", length, tc.mode, err)
			}
			if len(tok) != length {
				t.Fatalf("len(%q) = %d, want %d", tok, len(tok), length)
			}
			if strings.ContainsAny(tok, "O0I1") {
				t.Fatalf("token %q must never contain O, 0, I, or 1", tok)
			}
			for _, r := range tok {
				if !strings.ContainsRune(tc.allowed, r) {
					t.Fatalf("token %q contains unexpected rune %q for mode %s", tok, r, tc.mode)
				}
			}
		}
	}
}
