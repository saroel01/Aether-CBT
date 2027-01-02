package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/saroel01/aether-cbt/internal/models"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/soal"
	"github.com/saroel01/aether-cbt/internal/submission"
)

// sitAbility takes the whole test: this many right in Part 1, then in the set that follows. Less
// than nothing in Part 2 means that time ran out before it.
func (e *crafterExam) sitAbility(student, one, two int) {
	e.Helper()
	ctx, attempt := e.Context(), fmt.Sprintf("att-%d", student)
	paper, err := submission.EnsurePaper(ctx, e.d, submission.PaperOwner{AttemptID: attempt, TenantID: 1, PesertaID: student, PackageID: e.pkg, SessionID: e.session}, e.doc)
	if err != nil {
		e.Fatal(err)
	}
	fill := func(from, right int) []soal.Answer {
		answers := make([]soal.Answer, len(paper.Items))
		for i, item := range paper.Items {
			q := &e.doc.Questions[item.Question]
			if i < from || q.Type == soal.TypeInfo || right <= 0 {
				continue
			}
			k, _ := e.key.Question(q.ID)
			answers[i] = solved(q, k, item)
			right--
		}
		return answers
	}
	answers := fill(0, one)
	if two >= 0 {
		paper.Close(e.key.Ability.Route(one), answers)
		answers = paper.Settled(fill(paper.Stage.First, two))
	}
	raw, err := json.Marshal(paper)
	if err != nil {
		e.Fatal(err)
	}
	e.exec(`UPDATE exam_paper SET paper=? WHERE attempt_id=?`, string(raw), attempt)
	detail, refused, err := soal.ComposeEnded(e.doc, paper, answers, two < 0)
	if err != nil || len(refused) > 0 {
		e.Fatal(refused, err)
	}
	e.record(student, attempt, detail)
}

// The result of a test of ability is a level in every list, file and print, and never a score.
func TestAbilityResultsForTeachers(t *testing.T) {
	e := newCrafterExam(t, "kemampuan")
	e.exec(`UPDATE exam SET kkm=75 WHERE id=70`) // as if it had been set by an older version
	e.sitAbility(300, 9, 5)
	e.sitAbility(301, 5, 2)
	e.sitAbility(302, 1, 0)
	e.sitAbility(303, 4, -1)
	e.gradeCrafter()
	e.exec(`UPDATE hasil_tes SET analysis_class_id=2`)

	type list []ExamResultRow
	var rows list
	const base = "/teacher/teaching/results"
	e.want(200)(e.call(e.bu, "GET", base, nil, nil, "", &rows))
	if len(rows) != 0 {
		t.Fatalf("%d levels among the scores", len(rows))
	}
	for _, query := range []string{"?jenis=ulangan", "?jenis=semester", "?jenis=latihan", "?jenis=tryout"} {
		e.want(200)(e.call(e.bu, "GET", base+query, nil, nil, "", &rows))
		if len(rows) != 0 {
			t.Fatalf("%s: %d levels", query, len(rows))
		}
	}
	titles := map[string]string{}
	for _, query := range []string{"?jenis=kemampuan", "?session_id=70"} {
		rows = nil
		e.want(200)(e.call(e.bu, "GET", base+query, nil, nil, "", &rows))
		if len(rows) != 4 {
			t.Fatalf("%s: %d results", query, len(rows))
		}
		for _, r := range rows {
			if r.Jenis != kindAbility || r.Ability == nil || r.Nilai != nil || r.NilaiSementara != nil || r.Tuntas != nil || r.KKM != 0 || r.Skor != 0 || r.SkorMaks != 0 {
				t.Fatalf("%+v", r)
			}
			titles[r.NoID] = r.Ability.Title
		}
	}
	levels := e.key.Ability.Levels
	if titles["C-300"] != "Mampu sampai tingkat "+levels[2] || titles["C-303"] != "Tingkat belum bisa ditentukan" || !strings.HasPrefix(titles["C-302"], "Masih berlatih di tingkat ") {
		t.Fatal(titles)
	}

	file := func(path string) []byte {
		code, raw := e.call(e.bu, "GET", path, nil, nil, "", nil)
		if code != 200 {
			t.Fatalf("%s: %d %s", path, code, raw)
		}
		return []byte(raw)
	}
	csv := string(file(base + "/export/csv?jenis=kemampuan"))
	head, _, _ := strings.Cut(csv, "\n")
	if strings.Contains(head, "NILAI") || strings.Contains(head, "KKM") || !strings.Contains(head, "HASIL") || !strings.Contains(csv, titles["C-300"]) || !strings.Contains(csv, "8 dari 8 benar") {
		t.Fatal(csv)
	}
	if csv := string(file(base + "/export/csv")); strings.Contains(csv, "C-300") {
		t.Fatal("the recap of scores has levels")
	}
	book, err := excelize.OpenReader(bytes.NewReader(file(base + "/export/xlsx?session_id=70")))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := book.GetCellValue("Hasil Tes Kemampuan", "H2"); got != titles["C-300"] {
		t.Fatalf("%q", got)
	}
	for _, path := range []string{"/export/pdf?jenis=kemampuan", "/export/lembar?session_id=70", fmt.Sprintf("/export/lembar?hasil_tes_id=%d", rows[0].ID)} {
		if raw := file(base + path); !bytes.HasPrefix(raw, []byte("%PDF")) {
			t.Fatal(path)
		}
	}
	e.want(400)(e.call(e.bu, "GET", base+"/export/lembar", nil, nil, "", nil))

	live, err := fetchSessionStatus(1, 70)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, s := range live {
		if s.Status != "submitted" {
			continue
		}
		seen++
		if s.Ability == nil || s.Ability.Title != titles[s.NoID] || s.Nilai != nil || s.Skor != nil {
			t.Fatalf("%+v", s)
		}
	}
	if seen != 4 {
		t.Fatalf("%d of 4 shown while it runs", seen)
	}
}

// A corrected key changes the level, and only questions of Part 1 say how hard they are.
func TestAbilityCorrectionAndAnalysis(t *testing.T) {
	e := newCrafterExam(t, "kemampuan")
	for n := 300; n < 324; n++ {
		two := (n - 300) % 6
		if n%7 == 0 {
			two = -1
		}
		e.sitAbility(n, (n-300)%10, two)
	}
	e.gradeCrafter()
	e.exec(`UPDATE hasil_tes SET analysis_class_id=2`)
	var out struct {
		Items []responseItem `json:"items"`
	}
	path := fmt.Sprintf("/teacher/teaching/item-analysis?view=responses&package_id=%d", e.pkg)
	e.want(200)(e.call(e.bu, "GET", path, nil, nil, "", &out))
	sets, first := 0, 0
	for _, q := range out.Items {
		of := 0
		for _, g := range e.key.Groups {
			for _, id := range g.QuestionIDs {
				if id == q.QuestionID {
					of = g.Set
				}
			}
		}
		if q.NotDrawn == nil {
			t.Fatalf("%s: who did not get it is unknown", q.QuestionID)
		}
		if of == 0 {
			if first++; q.Total != 24 || q.NoClass == "routed" {
				t.Fatalf("%+v", q)
			}
			continue
		}
		sets++
		if q.NoClass != "routed" || q.Power != nil || q.Suggestion != "" || q.Overall != nil && q.Overall.Band != "" || *q.NotDrawn == 0 {
			t.Fatalf("%+v", q)
		}
	}
	// The draw can leave a question of a set to nobody; then there is nothing to tell about it.
	given := int(e.count(`SELECT count(DISTINCT d.question_id) FROM hasil_tes_detail d JOIN hasil_tes h ON h.id=d.hasil_tes_id WHERE h.exam_session_id=70 AND d.max_points>0`))
	if first != 9 || sets != given-9 {
		t.Fatalf("%d and %d questions", first, sets)
	}

	// Give everybody the first question that a student at the edge had wrong.
	var question string
	var student int
	for n := 300; n < 324 && question == ""; n++ {
		id, _, _ := e.result(n)
		before, err := readAbilities(t.Context(), e.d, []int{int(id)})
		if err != nil {
			t.Fatal(err)
		}
		if v := before[int(id)]; v.Known && n%10 == 2 {
			student = n
			if err := e.d.QueryRow(`SELECT question_id FROM hasil_tes_detail WHERE hasil_tes_id=? AND status<>'correct' AND max_points>0 ORDER BY id LIMIT 1`, id).Scan(&question); err != nil {
				t.Fatal(err)
			}
		}
	}
	id, _, _ := e.result(student)
	before, _ := readAbilities(t.Context(), e.d, []int{int(id)})
	var effect itemCorrectionEffect
	e.want(200)(e.call(e.bu, "POST", fmt.Sprintf("/teacher/teaching/packages/%d/corrections/%s", e.pkg, question), map[string]any{"version": 0, "mode": "all", "correct": []string{}, "reason": "Soal keliru"}, nil, "", &effect))
	after, _ := readAbilities(t.Context(), e.d, []int{int(id)})
	sum := func(v *abilityView) (n int) {
		for _, l := range v.Levels {
			n += l.Right
		}
		return
	}
	if !effect.Ability || sum(after[int(id)]) != sum(before[int(id)])+1 {
		t.Fatalf("%+v %+v %+v", effect, before[int(id)], after[int(id)])
	}
}

// A test of ability as a quiz of a teacher: no passing grade, no remedial, but a makeup.
func TestAbilityQuiz(t *testing.T) {
	e := newCrafterExam(t, "kemampuan")
	RegisterQuizRoutes(e.bu)
	s := &quizSchool{sharedSchool: e.sharedSchool, pkg: e.pkg}
	id, code, raw := s.create(s.bu, nil)
	if code != 200 {
		t.Fatal(raw)
	}
	if q := s.view(id).Quiz; !q.Ability || q.KKM != 0 {
		t.Fatalf("%+v", q)
	}
	s.want(200)(s.call(s.bu, "PUT", fmt.Sprintf("/teacher/quizzes/%d", id), map[string]any{"name": "Tes awal", "kkm": 80}, nil, "", nil))
	if q := s.view(id).Quiz; q.KKM != 0 || q.Name != "Tes awal" {
		t.Fatalf("%+v", q)
	}
	e.session = id
	e.sitAbility(300, 9, 5)
	e.sitAbility(301, 2, 1)
	e.gradeCrafter()
	s.finish(id)
	v := s.view(id)
	if got := v.student(300); got.State != "scored" || got.Ability == nil || got.Original != nil || got.Final != nil || got.Passed != nil {
		t.Fatalf("%+v", got)
	}
	follow := func(kind string, pkg int) int {
		code, _ := s.call(s.bu, "POST", fmt.Sprintf("/teacher/quizzes/%d/follow-ups", id), map[string]any{"kind": kind, "minutes": 40, "package_id": pkg}, nil, "", nil)
		return code
	}
	if code := follow(quizRemedial, 0); code == 200 {
		t.Fatal("a remedial without scores")
	}
	other := s.upload(s.bu, "/teacher", map[string]string{"assignment_ids": "[1,2]"})
	if code := follow(quizMakeup, other); code == 200 {
		t.Fatal("a makeup with scores for a test without")
	}
	if code := follow(quizMakeup, 0); code != 200 {
		t.Fatalf("makeup: %d", code)
	}
	for _, query := range []string{"", "?student=300"} {
		code, sheet := s.call(s.bu, "GET", fmt.Sprintf("/teacher/quizzes/%d/scores/lembar%s", id, query), nil, nil, "", nil)
		if code != 200 || !strings.HasPrefix(sheet, "%PDF") {
			t.Fatal(code, sheet[:min(300, len(sheet))])
		}
	}
	s.want(422)(s.call(s.bu, "GET", fmt.Sprintf("/teacher/quizzes/%d/scores/lembar?student=302", id), nil, nil, "", nil))
	code, file := s.call(s.bu, "GET", fmt.Sprintf("/teacher/quizzes/%d/scores/xlsx", id), nil, nil, "", nil)
	book, err := excelize.OpenReader(strings.NewReader(file))
	if code != 200 || err != nil {
		t.Fatal(code, err)
	}
	cells, _ := book.GetRows("Hasil tes kemampuan")
	if all := fmt.Sprint(cells); strings.Contains(all, "NILAI") || strings.Contains(all, "KKM") || !strings.Contains(all, "Mampu sampai tingkat") {
		t.Fatal(all)
	}
}

func TestAbilityIsNoTryoutAndHasNoPassingGrade(t *testing.T) {
	e := newCrafterExam(t, "kemampuan")
	exams := repository.NewExamRepository(e.d)
	in := repository.ExamInput{MapelID: 2, SoalPackageID: &e.pkg, DurasiMenit: 60, KKM: 75, Jenis: models.ExamKindTryout}
	if _, err := exams.Create(1, in); !errors.Is(err, repository.ErrAbilityTryout) {
		t.Fatal(err)
	}
	in.Jenis = models.ExamKindSemester
	exam, err := exams.Create(1, in)
	if err != nil || exam.KKM != 0 {
		t.Fatalf("%+v %v", exam, err)
	}
	if exam, err = exams.Update(1, exam.ID, in); err != nil || exam.KKM != 0 {
		t.Fatalf("%+v %v", exam, err)
	}
	p := tryoutPartInput{SubjectID: 2, PackageID: e.pkg, subject: "Matematika"}
	if _, _, err := p.packageFit(t.Context(), e.d, 1, []int{2}); err == nil || !strings.Contains(err.Error(), "tes kemampuan") {
		t.Fatal(err)
	}
}
