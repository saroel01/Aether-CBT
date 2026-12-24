package handlers

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/xuri/excelize/v2"

	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

type quizSchool struct {
	*sharedSchool
	pkg int
}

type quizView struct {
	Quiz     quizItem
	Family   []quizItem
	Students []LiveStudentStatus
	Scores   []quizScore
	Makeup   int
	Remedial int
	Waiting  int
}

func newQuizSchool(t *testing.T) *quizSchool {
	s := &quizSchool{sharedSchool: newSharedSchool(t)}
	for _, app := range []*fiber.App{s.admin, s.bu, s.pak} {
		RegisterQuizRoutes(app)
	}
	for id := 21; id < 24; id++ { // Three more students in XI-1.
		testutil.SeedPeserta(t, s.d, id, 1, 2, 1, fmt.Sprintf("S-%d", id), fmt.Sprintf("Siswa %d", id))
	}
	s.pkg = s.upload(s.bu, "/teacher", map[string]string{"assignment_ids": "[1,2]"})
	return s
}

func (s *quizSchool) create(app *fiber.App, body map[string]any) (int, int, string) {
	s.Helper()
	in := map[string]any{"package_id": s.pkg, "class_ids": []int{2}, "minutes": 40, "name": "Ulangan Bab 1", "kkm": 75}
	for k, v := range body {
		in[k] = v
	}
	var out struct{ ID int }
	status, raw := s.call(app, "POST", "/teacher/quizzes", in, nil, "", &out)
	return out.ID, status, raw
}

func (s *quizSchool) view(id int) (v quizView) {
	s.Helper()
	s.want(200)(s.call(s.bu, "GET", fmt.Sprintf("/teacher/quizzes/%d", id), nil, nil, "", &v))
	return
}

func (s *quizSchool) result(session, student int, score float64) {
	s.Helper()
	s.exec(`INSERT INTO hasil_tes(tenant_id,peserta_id,mapel_id,exam_session_id,skor,skor_maks,status,validasi,analysis_class_id)
 VALUES(1,?,2,?,?,100,'submitted',?,(SELECT kelas_id FROM peserta WHERE id=?))`, student, session, score, fmt.Sprintf("v%d-%d", session, student), student)
}

// finish moves the end of a quiz well into the past.
func (s *quizSchool) finish(id int) {
	s.Helper()
	s.exec(`UPDATE exam_session SET waktu_mulai=datetime('now','-2 hours'),waktu_selesai=datetime('now','-1 hour') WHERE id=?`, id)
}

func (v quizView) student(id int) quizScore {
	i := slices.IndexFunc(v.Scores, func(q quizScore) bool { return q.ID == id })
	if i < 0 {
		return quizScore{State: "missing"}
	}
	return v.Scores[i]
}

func TestTeacherHoldsQuizFromStartToRemedial(t *testing.T) {
	s := newQuizSchool(t)
	id, status, body := s.create(s.bu, nil)
	if status != 200 {
		t.Fatalf("create: %d %s", status, body)
	}
	quiz := s.view(id).Quiz
	if quiz.State != "running" || len(quiz.Token) != 6 || quiz.Expected != 4 || quiz.Minutes != 40 || quiz.EndAt.Sub(quiz.StartAt) != 50*time.Minute {
		t.Fatalf("quiz = %+v", quiz)
	}

	// Entry follows the class and ignores rooms.
	repo := repository.NewExamSessionRepository(s.d)
	for student, want := range map[int]bool{12: true, 21: true, 13: false} {
		if ok, err := repo.ParticipantEligible(1, student, id); err != nil || ok != want {
			t.Errorf("student %d eligible = %v, %v", student, ok, err)
		}
	}
	// Nothing of it reaches the school's supervisors.
	if n := s.count(`SELECT count(*) FROM staffing_wave WHERE session_id=?`, id); n != 0 {
		t.Errorf("a quiz asks for %d supervisors", n)
	}
	if rooms, err := repo.ListActiveForRoom(1, 1); err != nil || len(rooms) != 0 {
		t.Errorf("a room supervisor sees the quiz: %+v, %v", rooms, err)
	}

	// More time, for the clock of the class and of each student.
	s.want(200)(s.call(s.bu, "POST", fmt.Sprintf("/teacher/quizzes/%d/extend", id), map[string]int{"minutes": 5}, nil, "", nil))
	if longer := s.view(id).Quiz; longer.Minutes != 45 || longer.EndAt.Sub(quiz.EndAt) != 5*time.Minute {
		t.Errorf("extended = %+v", longer)
	}

	s.result(id, 12, 80)
	s.result(id, 21, 40)
	s.result(id, 22, 60) // 23 stays away
	if v := s.view(id); v.Quiz.Submitted != 3 || v.Makeup != 0 || v.Remedial != 0 {
		t.Errorf("a running quiz owes nothing yet: %+v", v.Quiz)
	}
	s.want(200)(s.call(s.bu, "POST", fmt.Sprintf("/teacher/quizzes/%d/end", id), nil, nil, "", nil))
	if v := s.view(id); v.Quiz.State != "over" {
		t.Errorf("ended quiz is %s", v.Quiz.State)
	}
	s.finish(id)
	v := s.view(id)
	if v.Makeup != 1 || v.Remedial != 2 || v.student(23).State != "absent" {
		t.Fatalf("makeup %d, remedial %d, %+v", v.Makeup, v.Remedial, v.Scores)
	}
	if missing, err := service.NewMakeupService(s.d).Missing(t.Context(), 1); err != nil || len(missing) != 0 {
		t.Errorf("the admin's makeup list has the quiz: %+v, %v", missing, err)
	}

	follow := func(kind string) int {
		t.Helper()
		var out struct{ ID int }
		s.want(200)(s.call(s.bu, "POST", fmt.Sprintf("/teacher/quizzes/%d/follow-ups", id), map[string]any{"kind": kind, "minutes": 30}, nil, "", &out))
		return out.ID
	}
	makeup, remedial := follow(quizMakeup), follow(quizRemedial)
	for _, c := range []struct {
		session, student int
		want             bool
	}{{makeup, 23, true}, {makeup, 21, false}, {remedial, 21, true}, {remedial, 22, true}, {remedial, 12, false}} {
		if ok, err := repo.ParticipantEligible(1, c.student, c.session); err != nil || ok != c.want {
			t.Errorf("student %d in %d = %v, %v", c.student, c.session, ok, err)
		}
	}
	if status, _ := s.call(s.bu, "POST", fmt.Sprintf("/teacher/quizzes/%d/follow-ups", id), map[string]any{"kind": quizRemedial, "minutes": 30}, nil, "", nil); status != 422 {
		t.Errorf("scheduling the same remedial twice: %d", status)
	}
	if live := s.view(remedial).Students; len(live) != 2 {
		t.Errorf("remedial students = %+v", live)
	}

	s.result(makeup, 23, 90)
	s.result(remedial, 21, 95) // capped at the passing grade
	s.result(remedial, 22, 50) // worse than before
	s.finish(makeup)
	s.finish(remedial)
	v = s.view(remedial)
	if len(v.Family) != 3 || v.Family[0].ID != id {
		t.Errorf("family = %+v", v.Family)
	}
	for student, want := range map[int]float64{12: 80, 21: 75, 22: 60, 23: 90} {
		if got := v.student(student).Final; got == nil || *got != want {
			t.Errorf("final score of %d = %v, want %v", student, got, want)
		}
	}
	if one := v.student(21); *one.Original != 40 || *one.Remedial != 95 {
		t.Errorf("both scores must stay: %+v", one)
	}
	if v.Remedial != 1 || v.Makeup != 0 {
		t.Errorf("still due: makeup %d, remedial %d", v.Makeup, v.Remedial)
	}

	_, raw := s.call(s.bu, "GET", fmt.Sprintf("/teacher/quizzes/%d/scores/xlsx", id), nil, nil, "", nil)
	f, err := excelize.OpenReader(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := f.GetRows("Nilai ulangan")
	if err != nil || len(rows) != 8 {
		t.Fatalf("rows = %v, %v", rows, err)
	}
	if got := strings.Join(rows[5], "|"); got != "S-21|Siswa 21|XI-1|40.0|95.0|75.0|Tuntas, sudah remedial" {
		t.Errorf("row = %q", got)
	}
}

func TestQuizStaysWithItsTeacher(t *testing.T) {
	s := newQuizSchool(t)
	for name, body := range map[string]map[string]any{
		"someone else's class": {"class_ids": []int{4}},
		"no class":             {"class_ids": []int{}},
		"no name":              {"name": " "},
		"no time":              {"minutes": 0},
		"past":                 {"start_at": time.Now().Add(-time.Hour).Format(time.RFC3339)},
		"unknown questions":    {"package_id": 999},
	} {
		if _, status, raw := s.create(s.bu, body); status != 422 {
			t.Errorf("%s: %d %s", name, status, raw)
		}
	}
	if _, status, _ := s.create(s.pak, nil); status != 422 {
		t.Errorf("another teacher used the questions: %d", status)
	}
	if _, status, _ := s.create(s.admin, nil); status != 403 {
		t.Errorf("admin status %d", status)
	}
	id, status, raw := s.create(s.bu, map[string]any{"start_at": time.Now().Add(time.Hour).Format(time.RFC3339)})
	if status != 200 {
		t.Fatal(raw)
	}
	path := fmt.Sprintf("/teacher/quizzes/%d", id)
	for _, r := range []struct{ method, path string }{
		{http.MethodGet, path}, {http.MethodDelete, path}, {http.MethodPost, path + "/end"}, {http.MethodPost, path + "/supervision/unlock"}, {http.MethodGet, path + "/supervision/submission-reviews"},
	} {
		if status, _ := s.call(s.pak, r.method, r.path, nil, nil, "", nil); status != 404 {
			t.Errorf("another teacher %s %s: %d", r.method, r.path, status)
		}
	}
	// The admin still sees it, but does not edit it.
	s.admin.Get("/sessions", ListExamSessions)
	s.admin.Delete("/sessions/:id", RegularSessionOnly, DeleteExamSession)
	if body := s.want(200)(s.call(s.admin, "GET", "/sessions", nil, nil, "", nil)); !strings.Contains(body, `"guru_nama":"Bu A"`) {
		t.Error(body)
	}
	if status, _ := s.call(s.admin, "DELETE", fmt.Sprintf("/sessions/%d", id), nil, nil, "", nil); status != 409 {
		t.Errorf("admin deleted a quiz: %d", status)
	}

	var clashes []quizClash
	s.want(200)(s.call(s.bu, "POST", "/teacher/quizzes/clashes", map[string]any{"class_ids": []int{2, 3}, "minutes": 60}, nil, "", &clashes))
	if len(clashes) != 1 || !slices.Equal(clashes[0].Classes, []string{"XI-1"}) {
		t.Errorf("clashes = %+v", clashes)
	}
	s.want(200)(s.call(s.bu, "DELETE", path, nil, nil, "", nil))
	if status, _ := s.call(s.bu, "GET", path, nil, nil, "", nil); status != 404 {
		t.Errorf("deleted quiz: %d", status)
	}
}

func TestQuizTeacherHelpsOnlyItsStudents(t *testing.T) {
	s := newQuizSchool(t)
	id, _, _ := s.create(s.bu, nil)
	path := fmt.Sprintf("/teacher/quizzes/%d", id)
	for _, student := range []int{12, 13} {
		s.exec(`INSERT INTO cek_login(tenant_id,peserta_id,mapel_id,session_id,attempt_token,locked) VALUES(1,?,2,?,?,1)`, student, id, fmt.Sprintf("tok%d", student))
	}
	unlock := func(student, session int) int {
		status, _ := s.call(s.bu, "POST", path+"/supervision/unlock", map[string]int{"peserta_id": student, "session_id": session}, nil, "", nil)
		return status
	}
	if got := unlock(12, id); got != 200 {
		t.Errorf("own student: %d", got)
	}
	if got := unlock(13, id); got != 403 {
		t.Errorf("student of another class: %d", got)
	}
	if got := unlock(12, id+1); got != 403 {
		t.Errorf("another session: %d", got)
	}
	for _, list := range []string{"failures", "reviews"} {
		s.want(200)(s.call(s.bu, "GET", path+"/supervision/submission-"+list, nil, nil, "", nil))
	}
	if status, _ := s.call(s.bu, "DELETE", path, nil, nil, "", nil); status != 409 {
		t.Errorf("deleted a quiz in use: %d", status)
	}
}

func TestQuizEssayWaitsBeforeRemedial(t *testing.T) {
	s := newQuizSchool(t)
	id, _, _ := s.create(s.bu, nil)
	s.sit(id, 12, "q", map[int]string{1: "Lain", 2: "Lain"})
	s.finish(id)
	v := s.view(id)
	if v.Waiting != 1 || v.Remedial != 0 || v.student(12).State != "essay" || v.student(12).Final != nil {
		t.Fatalf("waiting %d, remedial %d, %+v", v.Waiting, v.Remedial, v.student(12))
	}
}

func TestEndedAttemptDoesNotBlockTheNextExam(t *testing.T) {
	s := newQuizSchool(t)
	old, _, _ := s.create(s.bu, nil)
	next, _, _ := s.create(s.bu, nil)
	s.exec(`INSERT INTO cek_login(tenant_id,peserta_id,mapel_id,session_id,attempt_token) VALUES(1,12,2,?,'lama')`, old)
	repo := repository.NewCekLoginRepository(s.d)
	if err := releaseEndedAttempt(t.Context(), 1, 12, next); err != nil {
		t.Fatal(err)
	}
	if err := repo.Start(1, 12, next, "baru"); err == nil {
		t.Fatal("a running exam must keep its attempt")
	}
	s.finish(old)
	if err := releaseEndedAttempt(t.Context(), 1, 12, next); err != nil {
		t.Fatal(err)
	}
	if err := repo.Start(1, 12, next, "baru"); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM cek_login_history WHERE peserta_id=12 AND session_id=? AND attempt_status='closed_no_submission'`, old); n != 1 {
		t.Errorf("the old attempt left %d traces", n)
	}
}

func TestRemedialScore(t *testing.T) {
	num := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		original, remedial *float64
		kkm                float64
		want               *float64
	}{
		{nil, num(90), 75, nil},
		{num(60), nil, 75, num(60)},
		{num(60), num(90), 75, num(75)},
		{num(60), num(70), 75, num(70)},
		{num(60), num(20), 75, num(60)},
		{num(80), num(90), 75, num(80)},
		{num(60), num(90), 0, num(60)},
	} {
		got := remedialScore(c.original, c.remedial, c.kkm)
		if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

func TestQuizNameAndReservedQuestions(t *testing.T) {
	s := newQuizSchool(t)
	reserved := func() (out []quizClash) {
		t.Helper()
		s.want(200)(s.call(s.bu, "GET", fmt.Sprintf("/teacher/quizzes/reserved?package_id=%d", s.pkg), nil, nil, "", &out))
		return
	}
	id, _, _ := s.create(s.bu, nil)
	if got := reserved(); len(got) != 0 {
		t.Errorf("a quiz of a teacher is no committee exam: %+v", got)
	}
	// The committee schedules the same file, uploaded a second time.
	s.exec(`INSERT INTO soal_package(id,tenant_id,nama,package_uuid,checksum) SELECT 900,1,'PAS','other',checksum FROM soal_package WHERE id=?`, s.pkg)
	s.exec(`INSERT INTO exam(id,tenant_id,mapel_id,soal_package_id,nama) VALUES(900,1,2,900,'PAS Matematika')`)
	s.exec(`INSERT INTO exam_session(id,tenant_id,exam_id,waktu_mulai,waktu_selesai,token,status) VALUES(900,1,900,datetime('now','+7 days'),datetime('now','+7 days','+2 hours'),'PAS900','terjadwal')`)
	s.exec(`INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(900,3)`)
	if got := reserved(); len(got) != 1 || got[0].Name != "PAS Matematika" || len(got[0].Classes) != 1 {
		t.Errorf("reserved = %+v", got)
	}
	s.exec(`UPDATE exam_session SET waktu_mulai=datetime('now','-3 hours'),waktu_selesai=datetime('now','-1 hour') WHERE id=900`)
	if got := reserved(); len(got) != 0 {
		t.Errorf("an exam that is over: %+v", got)
	}

	change := func(want int, app *fiber.App, name string, kkm any) string {
		t.Helper()
		return s.want(want)(s.call(app, "PUT", fmt.Sprintf("/teacher/quizzes/%d", id), map[string]any{"name": name, "kkm": kkm}, nil, "", nil))
	}
	change(422, s.bu, "  ", 70)
	change(422, s.bu, "Ulangan", 101)
	change(400, s.bu, "Ulangan", nil)
	change(404, s.pak, "Ulangan", 70)
	change(200, s.bu, " Ulangan  Bab 2 ", 70)
	if q := s.view(id).Quiz; q.Name != "Ulangan Bab 2" || q.KKM != 70 {
		t.Errorf("quiz = %+v", q)
	}
	s.finish(id)
	s.result(id, 12, 40)
	s.want(200)(s.call(s.bu, "POST", fmt.Sprintf("/teacher/quizzes/%d/follow-ups", id), map[string]any{"kind": "remedial", "package_id": s.pkg, "minutes": 30, "start_at": ""}, nil, "", nil))
	change(409, s.bu, "Ulangan Bab 2", 60)
	change(200, s.bu, "Ulangan Bab 3", 70)
	for _, q := range s.view(id).Family {
		if q.Name != "Ulangan Bab 3" {
			t.Errorf("family keeps the old name: %+v", q)
		}
	}
}
