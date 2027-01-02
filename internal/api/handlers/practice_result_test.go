package handlers

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

// newPracticeSchool has practice that teacher Bu uploaded and holds for XI-1.
func newPracticeSchool(t *testing.T) (s *quizSchool, pkg, quiz int) {
	s, _ = newScreenSchool(t)
	s.admin.Get("/results", ListExamResults)
	s.admin.Get("/results/export/:format", ExportResultsByFormat)
	var up struct{ ID int }
	s.want(200)(s.call(s.bu, "POST", "/teacher/teaching/packages", map[string]string{"assignment_ids": "[1,2]"}, crafterZIP(t, "latihan"), "Latihan.zip", &up))
	quiz, status, raw := s.create(s.bu, map[string]any{"package_id": up.ID, "name": "Latihan Bab 1"})
	s.want(200)(status, raw)
	return s, up.ID, quiz
}

// Results of practice stay out of the scores until the teacher asks for them, at any time.
func TestPracticeStaysOutOfScores(t *testing.T) {
	s, pkg, quiz := newPracticeSchool(t)
	if q := s.view(quiz).Quiz; !q.Practice || q.Counted || q.Screen != "crafter" {
		t.Fatalf("%+v", q)
	}
	s.exec(`DELETE FROM hasil_tes`)
	s.exec(`INSERT INTO hasil_tes(tenant_id,peserta_id,mapel_id,exam_session_id,skor,skor_maks,status,analysis_class_id,analysis_package_id) VALUES(1,12,1,?,8,10,'submitted',1,?)`, quiz, pkg)
	rows := func(query string) (kinds []string) {
		t.Helper()
		var out []ExamResultRow
		s.want(200)(s.call(s.admin, "GET", "/results"+query, nil, nil, "", &out))
		for _, r := range out {
			kinds = append(kinds, r.Jenis)
		}
		return kinds
	}
	recap := func() bool {
		t.Helper()
		status, raw := s.call(s.admin, "GET", "/results/export/csv", nil, nil, "", nil)
		s.want(200)(status, raw)
		return strings.Contains(raw, "Latihan Bab 1")
	}
	check := func(all, daily, practice, one string, inRecap bool) {
		t.Helper()
		for query, want := range map[string]string{"": all, "?jenis=ulangan": daily, "?jenis=latihan": practice, fmt.Sprintf("?session_id=%d", quiz): one} {
			if got := fmt.Sprint(rows(query)); got != want {
				t.Errorf("results%s: %s, want %s", query, got, want)
			}
		}
		if got := recap(); got != inRecap {
			t.Errorf("recap has it: %v", got)
		}
	}
	check("[]", "[]", "[latihan]", "[latihan]", false)
	rename := func(body map[string]any) {
		t.Helper()
		body["name"], body["kkm"] = "Latihan Bab 1", 75
		s.want(200)(s.call(s.bu, "PUT", fmt.Sprintf("/teacher/quizzes/%d", quiz), body, nil, "", nil))
	}
	rename(map[string]any{"counted": true})
	check("[ulangan]", "[ulangan]", "[]", "[ulangan]", true)
	rename(map[string]any{}) // says nothing about it
	check("[ulangan]", "[ulangan]", "[]", "[ulangan]", true)
	rename(map[string]any{"counted": false})
	check("[]", "[]", "[latihan]", "[latihan]", false)
	// What was answered decides, also when the exam has other questions by now.
	s.exec(`INSERT INTO soal_package(id,tenant_id,package_uuid,nama,entry_path,checksum) VALUES(900,1,'lain','Lain','index.html','x')`)
	s.exec(`UPDATE hasil_tes SET analysis_package_id=900`)
	check("[ulangan]", "[ulangan]", "[]", "[ulangan]", true)
}

// Practice and other questions never take each other's place in an exam that was planned.
func TestPracticeIsNotSwapped(t *testing.T) {
	s, pkg, quiz := newPracticeSchool(t)
	s.exec(`UPDATE exam_session SET waktu_mulai='2099-01-01 01:00:00',waktu_selesai='2099-01-01 02:00:00',status='terjadwal' WHERE id=?`, quiz)
	replace := fmt.Sprintf("/teacher/teaching/packages/%d/replace", pkg)
	status, raw := s.call(s.bu, "POST", replace, nil, crafterZIP(t, "ujian"), "Ujian.zip", nil)
	if s.want(409)(status, raw); !strings.Contains(raw, "tidak bisa saling menggantikan") {
		t.Fatal(raw)
	}
	var staged packageReplacement
	s.want(200)(s.call(s.bu, "POST", replace, nil, crafterZIP(t, "latihan"), "Latihan.zip", &staged))
	s.exec(`UPDATE exam SET deleted_at=CURRENT_TIMESTAMP WHERE id=(SELECT exam_id FROM exam_session WHERE id=?)`, quiz)
	s.want(200)(s.call(s.bu, "POST", replace, nil, crafterZIP(t, "ujian"), "Ujian.zip", &staged))

	var subject int
	if err := s.d.QueryRow(`SELECT subject_id FROM teaching_package WHERE package_id=?`, pkg).Scan(&subject); err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"nama": "Latihan", "mapel_id": subject, "soal_package_id": pkg, "durasi_menit": 40, "jenis": "tryout"}
	s.want(409)(s.call(s.admin, "POST", "/exams", body, nil, "", nil))
}

// Only the page of Quiz Crafter shows practice, and a tryout refuses it.
func TestPracticeScreenAndTryout(t *testing.T) {
	s, pkg, _ := newPracticeSchool(t)
	var subject int
	if err := s.d.QueryRow(`SELECT subject_id FROM teaching_package WHERE package_id=?`, pkg).Scan(&subject); err != nil {
		t.Fatal(err)
	}
	var exam struct {
		ID         int
		Layar      string `json:"layar"`
		MasukNilai bool   `json:"masuk_nilai"`
	}
	body := map[string]any{"nama": "Latihan", "mapel_id": subject, "soal_package_id": pkg, "durasi_menit": 40, "layar": "cbt"}
	s.want(200)(s.call(s.admin, "POST", "/exams", body, nil, "", &exam))
	if exam.MasukNilai {
		t.Errorf("new exam: %+v", exam)
	}
	var layar string
	if err := s.d.QueryRow(`SELECT layar FROM exam WHERE id=?`, exam.ID).Scan(&layar); err != nil || layar != "crafter" {
		t.Fatal(layar, err)
	}
	body["masuk_nilai"] = true
	s.want(200)(s.call(s.admin, "PUT", fmt.Sprintf("/exams/%d", exam.ID), body, nil, "", &exam))
	delete(body, "masuk_nilai")
	s.want(200)(s.call(s.admin, "PUT", fmt.Sprintf("/exams/%d", exam.ID), body, nil, "", &exam))
	if !exam.MasukNilai {
		t.Error("the choice was lost")
	}

	part := tryoutPartInput{SubjectID: subject, PackageID: pkg, subject: "Matematika"}
	tx, err := s.d.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := part.checkPackage(t.Context(), tx, 1, []int{1}); err == nil || !strings.Contains(err.Error(), "latihan") {
		t.Error("tryout:", err)
	}
}

// A sample of practice can be played to the end without storing anything.
func TestPracticeSample(t *testing.T) {
	s, pkg, _ := newPracticeSchool(t)
	path := fmt.Sprintf("/teacher/teaching/packages/%d/sample", pkg)
	var sample struct{ Steps string }
	s.want(200)(s.call(s.bu, "GET", path, nil, nil, "", &sample))
	type event = map[string]any
	play := func(app *fiber.App, events ...event) (int, stepSeen, int) {
		t.Helper()
		if events == nil {
			events = []event{}
		}
		var out struct {
			Kept  int
			Reply json.RawMessage
		}
		status, _ := s.call(app, "POST", path+"/steps", map[string]any{"code": sample.Steps, "events": events}, nil, "", &out)
		var seen stepSeen
		if out.Reply != nil {
			if err := json.Unmarshal(out.Reply, &seen.Reply); err != nil {
				t.Fatal(err)
			}
		}
		return status, seen, out.Kept
	}
	status, first, _ := play(s.bu)
	if status != 200 || first.Reply.All == nil || first.Reply.All.Started || len(first.Reply.Items) != 0 {
		t.Fatalf("%d %+v", status, first)
	}
	begin := event{"at": 1000, "event": event{"action": "begin"}}
	_, seen, kept := play(s.bu, begin)
	if kept != 2 || len(seen.Reply.Items) != 1 || seen.Reply.All != nil {
		t.Fatalf("%d %+v", kept, seen)
	}
	// The first question has 60 seconds.
	_, seen, kept = play(s.bu, begin, event{"at": 90_000, "event": event{"action": "poll"}})
	if kept != 2 || seen.Reply.Progress.Issue != nil {
		t.Fatalf("time over: %d %+v", kept, seen)
	}
	if status, _, _ := play(s.bu, event{"at": 0, "event": event{"action": "cheat"}}); status != 400 {
		t.Error("unknown step:", status)
	}
	if status, _, _ := play(teachingTestApp("teacher", 3), begin); status != 404 {
		t.Error("another school year's teacher:", status)
	}
	var stored int
	if err := s.d.QueryRow(`SELECT (SELECT count(*) FROM exam_step)+(SELECT count(*) FROM exam_paper)`).Scan(&stored); err != nil || stored != 0 {
		t.Error("stored:", stored, err)
	}
}

// The scores of a quiz and the results of practice never mix through a makeup.
func TestPracticeIsNoMakeupOfAQuiz(t *testing.T) {
	s, practice, quiz := newPracticeSchool(t)
	scored, status, raw := s.create(s.bu, nil)
	s.want(200)(status, raw)
	for id, pkg := range map[int]int{quiz: s.pkg, scored: practice} {
		s.finish(id)
		status, raw := s.call(s.bu, "POST", fmt.Sprintf("/teacher/quizzes/%d/follow-ups", id), map[string]any{"kind": quizMakeup, "minutes": 40, "package_id": pkg}, nil, "", nil)
		if status != 422 || !strings.Contains(raw, "soal latihan") {
			t.Fatalf("%d %s", status, raw)
		}
	}
}
