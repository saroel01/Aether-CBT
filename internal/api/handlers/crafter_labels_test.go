package handlers

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/saroel01/aether-cbt/internal/soal"
)

// changedZIP is a sample from Crafter after the teacher went on working on it there.
func changedZIP(t *testing.T, name string, change func(quiz map[string]any, items []map[string]any)) []byte {
	t.Helper()
	raw := crafterZIP(t, name)
	in, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, f := range in.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		if files[f.Name], err = io.ReadAll(r); err != nil {
			t.Fatal(err)
		}
	}
	var quiz, manifest map[string]any
	if json.Unmarshal(files["quiz.json"], &quiz) != nil || json.Unmarshal(files["manifest.json"], &manifest) != nil {
		t.Fatal("sample")
	}
	var items []map[string]any
	for _, q := range quiz["items"].([]any) {
		items = append(items, q.(map[string]any))
	}
	change(quiz, items)
	files["quiz.json"], _ = json.Marshal(quiz)
	for _, f := range manifest["files"].([]any) {
		if f := f.(map[string]any); f["path"] == "quiz.json" {
			sum := sha256.Sum256(files["quiz.json"])
			f["bytes"], f["sha256"] = len(files["quiz.json"]), hex.EncodeToString(sum[:])
		}
	}
	files["manifest.json"], _ = json.Marshal(manifest)
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, f := range in.File {
		part, err := w.Create(f.Name)
		if err == nil {
			_, err = part.Write(files[f.Name])
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func reword(q map[string]any) {
	for _, b := range q["prompt"].(map[string]any)["blocks"].([]any) {
		nodes, _ := b.(map[string]any)["children"].([]any)
		for _, n := range nodes {
			if n := n.(map[string]any); n["kind"] == "text" {
				n["text"] = "Kalimat yang sudah diperbaiki."
				return
			}
		}
	}
	panic("no text")
}

// The labels from Crafter fill a new package. Once it is here, what the teacher writes here wins.
func TestLabelsFromCrafter(t *testing.T) {
	s := newSharedSchool(t)
	row := strings.Repeat("ab12", 8)
	first := changedZIP(t, "ujian", func(quiz map[string]any, items []map[string]any) {
		quiz["plan"] = map[string]any{"rows": []any{map[string]any{"id": row, "material": "Materi baris", "goal": "Tujuan baris", "level": "C4", "difficulty": "hard", "solo": "R", "count": 1}}}
		items[0]["tags"] = map[string]any{"row": row, "material": "Fotosintesis"}
		items[1]["tags"] = map[string]any{"material": "Sel", "difficulty": "easy"}
		items[2]["tags"] = map[string]any{"indicator": "Menyebutkan bagian sel", "level": "L1"}
	})
	var pkg struct{ ID int }
	s.want(200)(s.call(s.bu, "POST", "/teacher/teaching/packages", map[string]string{"assignment_ids": "[1]"}, first, "Ujian.zip", &pkg))
	base := fmt.Sprintf("/teacher/teaching/packages/%d", pkg.ID)
	read := func() (plan blueprintDocument) {
		t.Helper()
		s.want(200)(s.call(s.bu, "GET", base+"/blueprint", nil, nil, "", &plan))
		return
	}
	plan := read()
	for i, want := range []blueprintLabels{
		{Material: "Fotosintesis", TP: "Tujuan baris", Level: "C4", Difficulty: "hard", Solo: "R"},
		{Material: "Sel", Difficulty: "easy"}, {Indicator: "Menyebutkan bagian sel", Level: "L1"}, {},
	} {
		if got := plan.Questions[i].blueprintLabels; got != want {
			t.Errorf("question %d: %+v, want %+v", i+1, got, want)
		}
	}
	save := func(plan blueprintDocument, change map[string]any) {
		t.Helper()
		s.want(200)(s.call(s.bu, "PUT", base+"/blueprint", map[string]any{"version": plan.Version, "revision": plan.Revision, "changes": []any{change}}, nil, "", nil))
	}
	// A change without the newer labels leaves them alone.
	save(plan, map[string]any{"question_id": plan.Questions[1].ID, "material": "Struktur sel", "tp": "", "indicator": ""})
	save(read(), map[string]any{"question_id": plan.Questions[3].ID, "material": "Jaringan", "tp": "", "indicator": "", "difficulty": "medium"})

	second := changedZIP(t, "ujian", func(_ map[string]any, items []map[string]any) {
		items[1]["tags"] = map[string]any{"material": "Sel", "goal": "Tujuan baru", "difficulty": "hard"}
		items[2]["tags"] = map[string]any{"indicator": "Indikator baru"}
		reword(items[2])
		reword(items[3])
	})
	var staged packageReplacement
	s.want(200)(s.call(s.bu, "POST", base+"/replace", nil, second, "Ujian.zip", &staged))
	s.want(200)(s.call(s.bu, "POST", fmt.Sprintf("%s/replace/%d/confirm", base, staged.ID), nil, nil, "", &pkg))
	base = fmt.Sprintf("/teacher/teaching/packages/%d", pkg.ID)
	plan = read()
	for i, want := range []struct {
		labels    blueprintLabels
		suggested *blueprintLabels
	}{
		{blueprintLabels{Material: "Fotosintesis", TP: "Tujuan baris", Level: "C4", Difficulty: "hard", Solo: "R"}, nil},
		{blueprintLabels{Material: "Struktur sel", TP: "Tujuan baru", Difficulty: "easy"}, nil},
		{blueprintLabels{Indicator: "Indikator baru"}, &blueprintLabels{Indicator: "Menyebutkan bagian sel", Level: "L1"}},
		{blueprintLabels{}, &blueprintLabels{Material: "Jaringan", Difficulty: "medium"}},
	} {
		q := plan.Questions[i]
		if q.blueprintLabels != want.labels || (q.Suggestion == nil) != (want.suggested == nil) || q.Suggestion != nil && *q.Suggestion != *want.suggested {
			t.Errorf("question %d after the replacement: %+v, suggested %+v", i+1, q.blueprintLabels, q.Suggestion)
		}
	}
	// Once the teacher has edited the question, what is still blank is blank on purpose.
	save(plan, map[string]any{"question_id": plan.Questions[2].ID, "material": "Organel", "tp": "", "indicator": "Indikator baru"})
	if plan = read(); plan.Questions[2].Suggestion != nil || plan.Questions[3].Suggestion == nil {
		t.Errorf("suggestions after an edit: %+v, %+v", plan.Questions[2].Suggestion, plan.Questions[3].Suggestion)
	}
}

// What the teacher wrote about the answers in Crafter reaches the teacher and nobody else.
func TestExplanationsAndRubrics(t *testing.T) {
	e := newCrafterExam(t, "ujian")
	var shown shownPackage
	e.want(200)(e.call(e.bu, "GET", fmt.Sprintf("/teacher/teaching/packages/%d/questions", e.pkg), nil, nil, "", &shown))
	for i, q := range shown.Questions {
		if q.Number > 0 && (q.Explanation == nil || !strings.Contains(q.Explanation.HTML, fmt.Sprintf("PEMBAHASAN soal %d.", i))) {
			t.Errorf("question %d is explained with %+v", i+1, q.Explanation)
		}
		if want := q.Kind == "essayQuestion"; (q.Rubric == "PEDOMAN RAHASIA") != want {
			t.Errorf("question %d has the rubric %q", i+1, q.Rubric)
		}
	}
	paper := e.sitCrafter(300, solved)
	e.gradeCrafter()
	e.exec(`UPDATE hasil_tes SET analysis_class_id=2,analysis_package_id=?`, e.pkg)
	if body := e.want(200)(e.call(e.bu, "GET", "/teacher/teaching/essays?page=1&limit=20", nil, nil, "", nil)); !strings.Contains(body, `"rubric":"PEDOMAN RAHASIA"`) {
		t.Error("no rubric next to the essay", body)
	}
	sheet, _ := paper.Sheet(e.doc)
	raw, err := json.Marshal(struct {
		Sheet any
		Doc   []soal.Question
	}{sheet, e.doc.Questions})
	if err != nil || strings.Contains(string(raw), "PEMBAHASAN") || strings.Contains(string(raw), "RAHASIA") {
		t.Fatal("a student could read how to answer", err)
	}
}
