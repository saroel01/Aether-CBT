package handlers

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/soal"
)

// newScreenSchool has one package of Quiz Crafter and one of iSpring.
func newScreenSchool(t *testing.T) (s *quizSchool, crafter int) {
	s = newQuizSchool(t)
	for _, app := range []*fiber.App{s.admin, s.bu, s.pak} {
		RegisterTryoutRoutes(app)
	}
	s.admin.Post("/exams", CreateExam)
	s.admin.Put("/exams/:id", UpdateExam)
	var pkg struct{ ID int }
	s.want(200)(s.call(s.bu, "POST", "/teacher/teaching/packages", map[string]string{"assignment_ids": "[1,2]"}, crafterZIP(t, "slide"), "Slide.zip", &pkg))
	return s, pkg.ID
}

// open lets a student of XI-1 begin the session.
func (s *quizSchool) open(session, subject int) {
	s.Helper()
	s.exec(`INSERT INTO cek_login(tenant_id,peserta_id,mapel_id,session_id,attempt_id,attempt_token,login_time) VALUES(1,12,?,?,'a','a',CURRENT_TIMESTAMP)`, subject, session)
}

func (s *quizSchool) screen(session int) string {
	s.Helper()
	var layar string
	var animate bool
	if err := s.d.QueryRow(`SELECT e.layar,e.layar_animasi FROM exam e JOIN exam_session s ON s.exam_id=e.id WHERE s.id=?`, session).Scan(&layar, &animate); err != nil {
		s.Fatal(err)
	}
	return fmt.Sprint(layar, " ", animate)
}

func TestQuizScreen(t *testing.T) {
	s, crafter := newScreenSchool(t)
	id, status, raw := s.create(s.bu, map[string]any{"package_id": crafter, "screen": "crafter", "animate": true})
	s.want(200)(status, raw)
	if q := s.view(id).Quiz; q.Screen != "crafter" || !q.Animate || !q.Crafter || q.ScreenLocked {
		t.Fatalf("%+v", q)
	}
	// The questions of iSpring have no such page, whatever is asked.
	other, status, raw := s.create(s.bu, map[string]any{"screen": "crafter", "animate": true, "name": "Lain"})
	s.want(200)(status, raw)
	if q := s.view(other).Quiz; q.Crafter || s.screen(other) != "cbt false" {
		t.Fatalf("%+v", q)
	}
	rename := func(body map[string]any) {
		t.Helper()
		body["name"], body["kkm"] = "Ulangan Bab 1", 75
		s.want(200)(s.call(s.bu, "PUT", fmt.Sprintf("/teacher/quizzes/%d", id), body, nil, "", nil))
	}
	rename(map[string]any{"screen": "cbt"})
	if got := s.screen(id); got != "cbt false" {
		t.Fatal(got)
	}
	rename(map[string]any{"screen": "crafter", "animate": true})
	rename(map[string]any{}) // says nothing about the screen
	if got := s.screen(id); got != "crafter true" {
		t.Fatal(got)
	}
	s.open(id, 2)
	s.want(409)(s.call(s.bu, "PUT", fmt.Sprintf("/teacher/quizzes/%d", id), map[string]any{"name": "Nama lain", "kkm": 75, "screen": "cbt"}, nil, "", nil))
	if q := s.view(id).Quiz; q.Name != "Ulangan Bab 1" || !q.ScreenLocked || s.screen(id) != "crafter true" {
		t.Fatalf("%+v", q)
	}
	// Who was absent gets the same screen.
	s.finish(id)
	var makeup struct{ ID int }
	s.want(200)(s.call(s.bu, "POST", fmt.Sprintf("/teacher/quizzes/%d/follow-ups", id), map[string]any{"kind": "susulan", "package_id": crafter, "minutes": 40, "start_at": ""}, nil, "", &makeup))
	if got := s.screen(makeup.ID); got != "crafter true" {
		t.Fatal(got)
	}
}

func TestExamScreen(t *testing.T) {
	s, crafter := newScreenSchool(t)
	body := func(pkg int, more string) json.RawMessage {
		return json.RawMessage(fmt.Sprintf(`{"nama":"PAS","mapel_id":2,"soal_package_id":%d,"durasi_menit":90%s}`, pkg, more))
	}
	var exam struct {
		ID      int
		Layar   string
		Animasi bool `json:"layar_animasi"`
	}
	s.want(200)(s.call(s.admin, "POST", "/exams", body(crafter, `,"layar":"crafter","layar_animasi":true`), nil, "", &exam))
	if exam.Layar != "crafter" || !exam.Animasi {
		t.Fatalf("%+v", exam)
	}
	path := fmt.Sprintf("/exams/%d", exam.ID)
	s.want(400)(s.call(s.admin, "PUT", path, body(crafter, `,"layar":"lain"`), nil, "", nil))
	s.want(200)(s.call(s.admin, "PUT", path, body(s.pkg, ""), nil, "", &exam))
	if exam.Layar != "cbt" || exam.Animasi {
		t.Fatalf("questions of iSpring on %+v", exam)
	}
	s.want(200)(s.call(s.admin, "PUT", path, body(crafter, `,"layar":"crafter"`), nil, "", nil))
	s.exec(`INSERT INTO exam_session(id,tenant_id,exam_id,nama,waktu_mulai,waktu_selesai,token,status) VALUES(80,1,?,'Pagi',datetime('now','+1 day'),datetime('now','+2 day'),'LAYAR1','terjadwal')`, exam.ID)
	s.open(80, 2)
	s.want(409)(s.call(s.admin, "PUT", path, body(crafter, `,"layar":"cbt"`), nil, "", nil))
	s.want(200)(s.call(s.admin, "PUT", path, body(crafter, `,"layar":"crafter"`), nil, "", nil))
}

func TestTryoutScreen(t *testing.T) {
	s, crafter := newScreenSchool(t)
	var options struct{ Packages []tryoutPackage }
	s.want(200)(s.call(s.admin, "GET", "/admin/tryouts/options", nil, nil, "", &options))
	for _, p := range options.Packages {
		if p.Crafter != (p.ID == crafter) {
			t.Errorf("%+v", p)
		}
	}
	for _, sequential := range []bool{false, true} {
		start := time.Now().Add(24 * time.Hour).Format(time.RFC3339)
		in := map[string]any{"name": fmt.Sprint("Tryout ", sequential), "class_ids": []int{2}, "sequential": sequential, "start_at": start, "gap_minutes": 1,
			"parts": []map[string]any{{"subject_id": 2, "package_id": crafter, "start_at": start, "minutes": 60, "screen": "crafter", "animate": true}}}
		var out struct{ ID int }
		s.want(200)(s.call(s.admin, "POST", "/admin/tryouts", in, nil, "", &out))
		var book tryoutBook
		s.want(200)(s.call(s.admin, "GET", fmt.Sprintf("/admin/tryouts/%d", out.ID), nil, nil, "", &book))
		part := book.Tryout.Parts[0]
		if part.Screen != "crafter" || !part.Animate {
			t.Fatalf("%+v", part)
		}
		in["parts"].([]map[string]any)[0]["session_id"] = part.SessionID
		in["parts"].([]map[string]any)[0]["screen"] = "cbt"
		in["parts"].([]map[string]any)[0]["animate"] = false
		s.want(200)(s.call(s.admin, "PUT", fmt.Sprintf("/admin/tryouts/%d", out.ID), in, nil, "", nil))
		if got := s.screen(part.SessionID); got != "cbt false" {
			t.Fatal(got)
		}
		s.exec(`UPDATE exam_session SET deleted_at=CURRENT_TIMESTAMP WHERE id=?`, part.SessionID)
	}
}

// The sample is what a student would receive, so it has no key either.
func TestPackageSample(t *testing.T) {
	s, crafter := newScreenSchool(t)
	path := fmt.Sprintf("/teaching/packages/%d/sample", crafter)
	var sample struct {
		Sheet   soal.Sheet
		Crafter struct {
			Screen struct{ Files map[string]any }
			Files  []int
		}
	}
	_, raw := s.call(s.bu, "GET", "/teacher"+path, nil, nil, "", &sample)
	if len(sample.Sheet.Questions) == 0 || len(sample.Crafter.Screen.Files) == 0 || len(sample.Crafter.Files) == 0 {
		t.Fatal(raw)
	}
	for _, word := range []string{`"correct"`, `"solution"`, `"feedback"`, `"key"`} {
		if strings.Contains(raw, word) {
			t.Errorf("the sample has %s", word)
		}
	}
	for _, file := range sample.Crafter.Files {
		s.want(200)(s.call(s.bu, "GET", fmt.Sprintf("/teacher%s/files/%d", path, file), nil, nil, "", nil))
	}
	s.want(200)(s.call(s.admin, "GET", "/admin"+path, nil, nil, "", nil))
	s.want(404)(s.call(teachingTestApp("teacher", 3), "GET", "/teacher"+path, nil, nil, "", nil))
}
