package soalpkg

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/saroel01/aether-cbt/internal/ispring"
)

// How a question of a new export relates to the package it replaces.
const (
	QuestionSame    = "same"    // identical content, key and pictures
	QuestionChanged = "changed" // recognisably the same question, but edited
	QuestionNew     = "new"
	QuestionRemoved = "removed" // only in the old package
)

// QuestionMatch links one question of the new package to the old one.
type QuestionMatch struct {
	Status      string `json:"status"`
	ID          string `json:"question_id,omitempty"`
	Position    int    `json:"bank_position,omitempty"`
	OldID       string `json:"old_question_id,omitempty"`
	OldPosition int    `json:"old_bank_position,omitempty"`
	Type        string `json:"question_type"`
	Text        string `json:"question_text"`
}

// ReadContent lists the scored questions of an extracted package.
func ReadContent(packageDir string) ([]ispring.ContentQuestion, error) {
	html, err := os.ReadFile(filepath.Join(packageDir, "index.html"))
	if err != nil {
		return nil, fmt.Errorf("soalpkg: read package entry: %w", err)
	}
	return ispring.ReadContent(html)
}

// ComparePackages matches questions by content. iSpring may give a question a new ID on
// every export, so an ID alone never proves that a question is unchanged; and two equal
// questions in one package are only told apart by their IDs.
func ComparePackages(oldDir, newDir string) ([]QuestionMatch, error) {
	before, err := ReadContent(oldDir)
	if err != nil {
		return nil, err
	}
	after, err := ReadContent(newDir)
	if err != nil {
		return nil, err
	}
	oldSig, newSig := signatures(oldDir, before), signatures(newDir, after)
	link := make([]int, len(after)) // index into before, or -1
	used := make([]bool, len(before))
	status := make([]string, len(after))
	for i := range link {
		link[i] = -1
		status[i] = QuestionNew
	}
	pair := func(i, j int, s string) { link[i], used[j], status[i] = j, true, s }
	// match links questions whose key is equal and occurs once among what is left.
	match := func(s string, oldKey, newKey func(int) string) {
		oldAt, newAt := map[string][]int{}, map[string][]int{}
		for j := range before {
			if k := oldKey(j); !used[j] && k != "" {
				oldAt[k] = append(oldAt[k], j)
			}
		}
		for i := range after {
			if k := newKey(i); link[i] < 0 && k != "" {
				newAt[k] = append(newAt[k], i)
			}
		}
		for k, at := range newAt {
			if len(at) == 1 && len(oldAt[k]) == 1 {
				pair(at[0], oldAt[k][0], s)
			}
		}
	}
	match(QuestionSame, func(j int) string { return before[j].ID + "\x00" + oldSig[j] }, func(i int) string { return after[i].ID + "\x00" + newSig[i] })
	match(QuestionSame, func(j int) string { return oldSig[j] }, func(i int) string { return newSig[i] })
	match(QuestionChanged, func(j int) string { return before[j].ID }, func(i int) string { return after[i].ID })
	text := func(q ispring.ContentQuestion) string {
		if t := ispring.NormalizeText(q.Text); t != "" {
			return q.Type + "\x00" + t
		}
		return ""
	}
	match(QuestionChanged, func(j int) string { return text(before[j]) }, func(i int) string { return text(after[i]) })
	// A reworded question in a rebuilt quiz still has its own options. "Benar" and "Salah"
	// say nothing, so they do not count.
	options := func(q ispring.ContentQuestion) string {
		if q.Type == "trueFalseQuestion" || len(q.Choices) < 2 {
			return ""
		}
		out := []string{q.Type}
		for _, c := range q.Choices {
			t := ispring.NormalizeText(c.Text)
			if t == "" {
				return ""
			}
			out = append(out, t)
		}
		return strings.Join(out, "\x00")
	}
	match(QuestionChanged, func(j int) string { return options(before[j]) }, func(i int) string { return options(after[i]) })

	out := make([]QuestionMatch, 0, len(after))
	for i, q := range after {
		m := QuestionMatch{Status: status[i], ID: q.ID, Position: q.Position, Type: q.Type, Text: q.Text}
		if j := link[i]; j >= 0 {
			m.OldID, m.OldPosition = before[j].ID, before[j].Position
		}
		out = append(out, m)
	}
	for j, q := range before {
		if !used[j] {
			out = append(out, QuestionMatch{Status: QuestionRemoved, OldID: q.ID, OldPosition: q.Position, Type: q.Type, Text: q.Text})
		}
	}
	return out, nil
}

func signatures(dir string, questions []ispring.ContentQuestion) []string {
	cache := map[string]string{}
	picture := func(rel string) string {
		if id, ok := cache[rel]; ok {
			return id
		}
		id := "missing:" + rel
		if f, _, err := OpenAsset(dir, filepath.FromSlash(rel)); err == nil {
			h := sha256.New()
			if _, err := io.Copy(h, f); err == nil {
				id = hex.EncodeToString(h.Sum(nil))
			}
			f.Close()
		}
		cache[rel] = id
		return id
	}
	out := make([]string, len(questions))
	for i, q := range questions {
		out[i] = q.Signature(picture)
	}
	return out
}
