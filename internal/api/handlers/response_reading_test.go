package handlers

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/itemstats"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

// Two classes took two editions of the same quiz, 20 students each. right tells for every
// question how many of each class were right; the strongest students are right first.
func seedEditions(t *testing.T) (exec func(string, ...any)) {
	d := seedScopeFixture(t)
	exec = func(q string, args ...any) {
		t.Helper()
		if _, err := d.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	testutil.SeedKelas(t, d, 2, 1, "XI-2")
	exec(`INSERT INTO teacher_account(id,tenant_id,username,name,password_hash) VALUES (1,1,'guru','Guru Satu','unused'),(2,1,'lain','Guru Dua','unused')`)
	exec(`INSERT INTO kelas_mapel (tenant_id,kelas_id,mapel_id,is_active) VALUES (1,1,1,1),(1,2,1,1)`)
	exec(`INSERT INTO teaching_assignment(id,tenant_id,teacher_id,class_id,subject_id,academic_year,semester) VALUES (1,1,1,1,1,'2026/2027',1),(2,1,2,2,1,'2026/2027',1)`)
	exec(`DELETE FROM hasil_tes_detail`)
	exec(`DELETE FROM hasil_tes`)
	type question struct {
		right   [2]int
		kind    string
		payload string // instead of the chosen option
	}
	questions := map[string]question{
		"q01": {right: [2]int{6, 6}}, "q02": {right: [2]int{7, 7}}, "q03": {right: [2]int{14, 14}}, "q04": {right: [2]int{15, 15}},
		"edited": {right: [2]int{10, 20}}, "guess": {right: [2]int{2, 2}, kind: "TrueFalse"}, "routed": {right: [2]int{2, 2}},
		"retry": {right: [2]int{20, 20}, payload: `{"tries":1,"first":0}`}, "unreached": {right: [2]int{0, 20}}, "label": {right: [2]int{3, 2}},
		"given": {right: [2]int{20, 2}}, "swapped": {right: [2]int{-8, -8}},
	}
	ids := []string{"q01", "q02", "q03", "q04", "edited", "guess", "routed", "retry", "unreached", "label", "given", "swapped", "q13", "q14", "q15"}
	for i, id := range ids[12:] {
		questions[id] = question{right: [2]int{8 + i, 9 + i}}
	}
	for class, pkg := range []int{10, 20} {
		key := ispring.AnswerKey{Version: 1, Quiz: "quiz-1"}
		for _, id := range ids {
			q := ispring.KeyQuestion{ID: id, Type: "MultipleChoice", Text: "Soal " + id, Points: 2, Choices: []string{"A", "B", "C", "D"}, Correct: []string{"A"}, Gradable: true, Print: "p-" + id, Routed: id == "routed"}
			if id == "edited" {
				q.Print += fmt.Sprint(pkg)
			}
			if kind := questions[id].kind; kind != "" {
				q.Type = kind
			}
			key.Questions = append(key.Questions, q)
		}
		raw, _ := json.Marshal(key)
		exec(`UPDATE soal_package SET answer_key=?,checksum=?,grading_summary_json='{"quiz":"quiz-1"}' WHERE id=?`, string(raw), fmt.Sprint("sum", pkg), pkg)
		exec(`INSERT INTO teaching_package(package_id,tenant_id,teacher_id,subject_id,academic_year,semester) VALUES(?,1,?,1,'2026/2027',1)`, pkg, class+1)
		exec(`INSERT INTO teaching_package_class(package_id,class_id,assignment_id) VALUES(?,?,?)`, pkg, class+1, class+1)
		for n := range 20 {
			student := 1000*(class+1) + n
			testutil.SeedPeserta(t, d, student, 1, class+1, 1, fmt.Sprint("N", student), "Siswa")
			exec(`INSERT INTO hasil_tes(id,tenant_id,peserta_id,mapel_id,exam_session_id,skor,skor_maks,status,validasi,analysis_package_id,analysis_class_id,analysis_key_hash) VALUES(?,1,?,1,?,0,30,'submitted',?,?,?,?)`,
				student, student, class+1, fmt.Sprint("v", student), pkg, class+1, submission.PayloadHash(string(raw)))
			for _, id := range ids {
				q, state, payload := questions[id], "answered", `{"choices":["A"]}`
				right := n < q.right[class]
				if count := q.right[class]; count < 0 { // a wrong key: the strongest chose B
					right = n >= -count
				}
				if !right {
					payload = `{"choices":["B"]}`
				}
				if q.payload != "" {
					payload = q.payload
				}
				if id == "unreached" && class == 0 {
					state, payload = "empty", `{"unreached":true}`
				}
				status, points := "incorrect", 0
				if right {
					status, points = "correct", 2
				}
				exec(`INSERT INTO hasil_tes_detail(hasil_tes_id,question_id,question_text,question_type,status,awarded_points,max_points,answer_state,response_json) VALUES(?,?,?,?,?,?,2,?,?)`,
					student, id, "Soal "+id, ispring.ResultType(func() string {
						if q.kind != "" {
							return q.kind
						}
						return "MultipleChoice"
					}()), status, points, state, payload)
			}
		}
	}
	exec(`INSERT INTO item_correction(tenant_id,package_id,question_id,version,mode,reason,actor_role,actor_id,actor_name) VALUES(1,10,'given',1,'all','salah','admin',99,'Panitia')`)
	return exec
}

func TestReadingsOfOneClassAndOfAll(t *testing.T) {
	exec := seedEditions(t)
	read := func(teacher int) map[string]responseItem {
		t.Helper()
		r, body := getRaw(t, teachingTestApp("teacher", teacher), "/teacher/teaching/item-analysis")
		var got struct{ Data responseAnalysis }
		if r.StatusCode != 200 || json.Unmarshal([]byte(body), &got) != nil {
			t.Fatal(body)
		}
		if teacher == 1 && strings.Contains(body, "XI-2") {
			t.Fatal("the name of a class of somebody else")
		}
		out := map[string]responseItem{}
		for _, item := range got.Data.Items {
			out[item.QuestionID] = *item
		}
		return out
	}
	items := read(1)
	for id, want := range map[string]struct {
		share, all float64
		students   int
		band       string
		suggestion string
	}{
		"q01": {30, 30, 40, itemstats.Hard, itemstats.Hard}, "q02": {35, 35, 40, itemstats.Medium, itemstats.Medium},
		"q03": {70, 70, 40, itemstats.Medium, itemstats.Medium}, "q04": {75, 75, 40, itemstats.Easy, itemstats.Easy},
		"edited": {50, 50, 20, itemstats.Medium, itemstats.Medium}, "guess": {10, 10, 40, "", ""}, "routed": {10, 10, 40, "", ""},
		"retry": {0, 0, 40, itemstats.Hard, itemstats.Hard}, "label": {15, 12.5, 40, itemstats.Hard, itemstats.Hard},
	} {
		got := items[id]
		if got.Reading == nil || got.Overall == nil || got.Reading.Share != want.share || got.Reading.Students != 20 || got.Reading.Band != want.band ||
			got.Overall.Share != want.all || got.Overall.Students != want.students || got.Overall.Band != want.band || got.Suggestion != want.suggestion || !got.CanLabel {
			t.Errorf("%s: %+v %+v, suggestion %q", id, got.Reading, got.Overall, got.Suggestion)
		}
	}
	if q := items["unreached"]; q.Reading != nil || q.Overall == nil || q.Overall.Students != 20 || q.Overall.Extreme != "right" {
		t.Errorf("unreached: %+v %+v", q.Reading, q.Overall)
	}
	if q := items["given"]; q.Reading != nil || q.Overall != nil || q.Suggestion != "" || q.NoClass != "given" {
		t.Errorf("points for everybody: %+v", q)
	}
	if q := items["swapped"]; q.Power == nil || !q.Power.Check || q.Rival != "B" || q.Suggestion != "" || q.Power.Students != 40 {
		t.Errorf("swapped key: %+v rival %q", q.Power, q.Rival)
	}
	if q := items["q03"]; q.Power == nil || q.Power.Check || q.Power.Label != "good" {
		t.Errorf("good question: %+v", q.Power)
	}
	// A package without any summary, a student who takes the quiz again, and a key that was
	// corrected in one of the editions.
	exec(`INSERT INTO soal_package(id,tenant_id,package_uuid,nama,grading_summary_json) VALUES(90,1,'u90','Lama','')`)
	exec(`INSERT INTO hasil_tes(id,tenant_id,peserta_id,mapel_id,exam_session_id,skor,skor_maks,status,validasi,analysis_package_id,analysis_class_id,analysis_key_hash)
 SELECT h.id+4000,1,h.peserta_id,1,2,0,30,'submitted','again'||h.id,20,1,(SELECT analysis_key_hash FROM hasil_tes WHERE id=2000) FROM hasil_tes h WHERE h.id<2000`)
	exec(`INSERT INTO hasil_tes_detail(hasil_tes_id,question_id,question_text,question_type,status,awarded_points,max_points,answer_state,response_json)
 SELECT hasil_tes_id+4000,question_id,question_text,question_type,'correct',2,2,'answered','{"choices":["A"]}' FROM hasil_tes_detail WHERE hasil_tes_id<2000`)
	exec(`INSERT INTO item_correction(tenant_id,package_id,question_id,version,mode,correct,reason,actor_role,actor_id,actor_name) VALUES(1,10,'swapped',1,'key','["B"]','salah','admin',99,'Panitia')`)
	items = read(1)
	if q := items["q01"]; q.Overall.Students != 40 || q.Overall.Share != 30 {
		t.Errorf("a second time counts: %+v", q.Overall)
	}
	if q := items["unreached"]; q.Overall.Students != 40 {
		t.Errorf("reached the second time: %+v", q.Overall)
	}
	if q := items["swapped"]; q.Overall.Students != 20 {
		t.Errorf("answers judged by two keys are mixed: %+v", q.Overall)
	}
	exec(`DELETE FROM hasil_tes_detail WHERE hasil_tes_id>4999`)
	exec(`DELETE FROM hasil_tes WHERE id>4999`)
	// What a running exam says stays out until it is over.
	exec(`UPDATE exam_session SET status='aktif',waktu_selesai=datetime('now','+1 hour') WHERE id=2`)
	if q := read(1)["q01"]; q.Overall == nil || q.Overall.Students != 20 {
		t.Errorf("while the other class works: %+v", q.Overall)
	}
}

func TestLabelDecision(t *testing.T) {
	exec := seedEditions(t)
	teacher := teachingTestApp("teacher", 1)
	const plan = "/teacher/teaching/packages/10/blueprint"
	question := func() (q blueprintQuestion, version int, revision string) {
		t.Helper()
		_, body := getRaw(t, teacher, plan)
		var got struct{ Data blueprintDocument }
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatal(err)
		}
		for _, q := range got.Data.Questions {
			if q.ID == "label" {
				return q, got.Data.Version, got.Data.Revision
			}
		}
		t.Fatal(body)
		return
	}
	decide := func(user, want int, action, to string) {
		t.Helper()
		r := doJSON(t, teachingTestApp("teacher", user), "POST", "/teacher/teaching/packages/10/label-decision", strings.NewReader(fmt.Sprintf(`{"question_id":"label","action":%q,"to":%q}`, action, to)))
		if r.StatusCode != want {
			body, _ := io.ReadAll(r.Body)
			t.Fatalf("%s %s by %d: %d, want %d: %s", action, to, user, r.StatusCode, want, body)
		}
	}
	suggestion := func() string {
		t.Helper()
		_, body := getRaw(t, teacher, "/teacher/teaching/item-analysis?package_id=10")
		var got struct{ Data responseAnalysis }
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatal(err)
		}
		for _, item := range got.Data.Items {
			if item.QuestionID == "label" {
				return item.Suggestion
			}
		}
		return "missing"
	}
	edit := func(difficulty string) {
		t.Helper()
		_, version, revision := question()
		r := doJSON(t, teacher, "PUT", plan, strings.NewReader(fmt.Sprintf(`{"revision":%q,"version":%d,"changes":[{"question_id":"label","material":"Gaya","tp":"","indicator":"","difficulty":%q}]}`, revision, version, difficulty)))
		if r.StatusCode != 200 {
			t.Fatal(r.StatusCode)
		}
	}
	edit("easy")
	if got := suggestion(); got != itemstats.Hard {
		t.Fatalf("suggestion = %q", got)
	}
	decide(2, 404, "change", itemstats.Hard)
	decide(1, 409, "change", itemstats.Medium)
	decide(1, 400, "erase", itemstats.Hard)
	decide(1, 409, "undo", "")

	decide(1, 200, "keep", itemstats.Hard)
	if q, _, _ := question(); q.Difficulty != "easy" || q.Decision == nil || !q.Decision.Kept || q.Decision.Students != 40 || q.Decision.Share != 12.5 || q.Decision.By != "Guru Satu" || suggestion() != "" {
		t.Errorf("kept: %+v %+v", q, q.Decision)
	}
	decide(1, 200, "undo", "")
	if suggestion() != itemstats.Hard {
		t.Error("the suggestion does not come back")
	}
	decide(1, 200, "change", itemstats.Hard)
	if q, _, _ := question(); q.Difficulty != "hard" || q.Material != "Gaya" || q.Decision == nil || q.Decision.From != "easy" || suggestion() != "" {
		t.Errorf("changed: %+v %+v", q, q.Decision)
	}
	decide(1, 200, "undo", "")
	if q, _, _ := question(); q.Difficulty != "easy" || q.Decision != nil {
		t.Errorf("undone: %+v %+v", q, q.Decision)
	}
	decide(1, 200, "keep", itemstats.Hard)
	edit("medium") // another label: the answer no longer fits
	if q, _, _ := question(); q.Decision != nil || suggestion() != itemstats.Hard {
		t.Errorf("after an edit: %+v", q.Decision)
	}
	exec(`UPDATE exam_session SET status='aktif',waktu_selesai=datetime('now','+1 hour') WHERE id=1`)
	decide(1, 409, "change", itemstats.Hard)
}
