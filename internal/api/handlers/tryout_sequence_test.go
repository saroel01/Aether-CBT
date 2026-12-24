package handlers

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func section(name string, pkg, minutes int) map[string]any {
	return map[string]any{"subject_name": name, "package_id": pkg, "minutes": minutes}
}

func (s *tryoutSchool) sequence(start time.Time, gap int, parts ...map[string]any) map[string]any {
	return map[string]any{"name": "Tryout UTBK", "class_ids": []int{2}, "sequential": true, "start_at": start.Format(time.RFC3339), "gap_minutes": gap, "parts": parts}
}

// open lets a student into a part, as if they pressed start when it began.
func (s *tryoutSchool) open(session, student int) {
	s.Helper()
	s.exec(`INSERT INTO cek_login_history(tenant_id,peserta_id,session_id,login_time,attempt_status) SELECT tenant_id,peserta_id,session_id,login_time,'submitted' FROM cek_login WHERE peserta_id=?`, student)
	s.exec(`DELETE FROM cek_login WHERE peserta_id=?`, student)
	s.exec(`INSERT INTO cek_login(tenant_id,peserta_id,mapel_id,session_id,login_time,attempt_token)
 SELECT 1,?,e.mapel_id,s.id,s.waktu_mulai,'t'||s.id||'-'||? FROM exam_session s JOIN exam e ON e.id=s.exam_id WHERE s.id=?`, student, student, session)
}

// pass moves the clock of the whole tryout ahead.
func (s *tryoutSchool) pass(id int, d time.Duration) {
	s.Helper()
	back := fmt.Sprintf("-%d seconds", int(d.Seconds()))
	s.exec(`UPDATE cek_login SET login_time=datetime(login_time,?) WHERE session_id IN (SELECT id FROM exam_session WHERE tryout_id=?)`, back, id)
	s.exec(`UPDATE exam_session SET waktu_mulai=datetime(waktu_mulai,?),waktu_selesai=datetime(waktu_selesai,?) WHERE tryout_id=?`, back, back, id)
}

func near(a, b time.Time) bool { return a.Sub(b).Abs() < 5*time.Second }

func TestSequenceRunsOnOneClock(t *testing.T) {
	s := newTryoutSchool(t)
	now := time.Now()
	s.exec(`INSERT INTO mapel(tenant_id,nama_mapel,deleted_at) VALUES(1,'Penalaran Umum',CURRENT_TIMESTAMP)`)
	var made struct{ ID int }
	s.want(200)(s.call(s.admin, "POST", "/admin/tryouts", s.sequence(now, 1,
		section("Penalaran Umum", 103, 30), section("Pemahaman Bacaan", 104, 15), section("fisika", 105, 20)), nil, "", &made))
	id := made.ID
	parts := func() []tryoutPart { t.Helper(); return s.book(s.admin, "/admin", id).Tryout.Parts }
	act := func(want int, part tryoutPart, what string, minutes int) string {
		t.Helper()
		return s.want(want)(s.call(s.admin, "POST", fmt.Sprintf("/admin/tryouts/%d/parts/%d/%s", id, part.SessionID, what), map[string]int{"minutes": minutes}, nil, "", nil))
	}

	p := parts()
	if len(p) != 3 || p[0].Subject != "Penalaran Umum" || p[2].SubjectID != physics || p[0].Expected != 3 {
		t.Fatalf("parts = %+v", p)
	}
	if n := s.count(`SELECT count(*) FROM mapel WHERE nama_mapel='Penalaran Umum'`); n != 1 {
		t.Errorf("%d subjects of the same name", n)
	}
	for i := range p {
		if !p[i].EndAt.Equal(p[i].StartAt.Add(time.Duration(p[i].Minutes) * time.Minute)) {
			t.Errorf("part %d stays open after its time: %+v", i, p[i])
		}
		if i > 0 && !p[i].StartAt.Equal(p[i-1].EndAt.Add(time.Minute)) {
			t.Errorf("part %d starts at %v after %v", i, p[i].StartAt, p[i-1].EndAt)
		}
	}
	if !p[0].Startable || p[0].Extendable || p[1].Startable {
		t.Errorf("before anybody came in: %+v", p)
	}

	// The class is not ready: the first part and all others wait.
	act(200, p[0], "start", 5)
	p = parts()
	if p[0].State != "upcoming" || !near(p[0].StartAt, now.Add(5*time.Minute)) || !p[1].StartAt.Equal(p[0].EndAt.Add(time.Minute)) {
		t.Errorf("after the delay: %+v", p)
	}
	// Students can already sign in and wait, but not start.
	token := s.book(s.admin, "/admin", id).Tryout.Token
	if r := resolveSessionForToken(1, token); r.session == nil || r.session.ID != p[0].SessionID {
		t.Errorf("signing in early leads to %+v", r)
	} else if reason := newSchedulingService().NotEnterableReason(r.session); reason == "" {
		t.Error("the part can be started early")
	}
	act(409, p[1], "start", 0)
	act(200, p[0], "start", 0)
	p = parts()

	// Under way, extra time pushes the rest back.
	s.pass(id, 10*time.Minute)
	s.open(p[0].SessionID, 12)
	s.open(p[0].SessionID, 21)
	p = parts()
	act(409, p[1], "extend", 5)
	act(200, p[0], "extend", 5)
	q := parts()
	if q[0].Minutes != 35 || !q[0].EndAt.Equal(p[0].EndAt.Add(5*time.Minute)) || !q[2].StartAt.Equal(p[2].StartAt.Add(5*time.Minute)) {
		t.Errorf("after extra time: %+v", q)
	}

	// The power fails for an hour, over the end of this part and the start of the next.
	s.pass(id, time.Hour)
	p = parts()
	if p[0].State != "over" || p[1].State != "over" || !p[0].Extendable || !p[1].Startable || p[2].Startable {
		t.Fatalf("after the power cut: %+v", p)
	}
	act(200, p[0], "extend", 10)
	q = parts()
	if q[0].State != "running" || !near(q[0].EndAt, time.Now().Add(10*time.Minute)) || q[1].State != "upcoming" || !q[1].StartAt.Equal(q[0].EndAt.Add(time.Minute)) {
		t.Errorf("after the part was reopened: %+v", q)
	}
	var login time.Time
	if err := s.d.QueryRow(`SELECT login_time FROM cek_login WHERE session_id=? AND peserta_id=12`, q[0].SessionID).Scan(&login); err != nil {
		t.Fatal(err)
	}
	if left := time.Until(login.Add(time.Duration(q[0].Minutes) * time.Minute)); left < 9*time.Minute {
		t.Errorf("who was in the middle of it has only %v left", left)
	}

	// Once somebody has moved on, the part before cannot come back.
	s.pass(id, 12*time.Minute)
	if next, err := runningPart(t.Context(), q[0].SessionID); err != nil || next == nil || next.ID != q[1].SessionID || next.Name != "Pemahaman Bacaan" {
		t.Errorf("whoever watches the first part goes on to %+v, %v", next, err)
	}
	if next, err := runningPart(t.Context(), q[1].SessionID); err != nil || next != nil {
		t.Errorf("the part under way leads away to %+v, %v", next, err)
	}
	s.open(q[1].SessionID, 12)
	act(409, q[0], "extend", 5)
	act(409, q[1], "start", 5)

	// Parts under way keep their place in the form, the others can change.
	edit := s.sequence(now, 3, section("Fisika", 105, 45), section("Penalaran Umum", 103, 30), section("Pemahaman Bacaan", 104, 15))
	for i, session := range []int{q[2].SessionID, q[0].SessionID, q[1].SessionID} {
		edit["parts"].([]map[string]any)[i]["session_id"] = session
	}
	path := fmt.Sprintf("/admin/tryouts/%d", id)
	if body := s.want(422)(s.call(s.admin, "PUT", path, edit, nil, "", nil)); !strings.Contains(body, "urutannya") {
		t.Error(body)
	}
	list := edit["parts"].([]map[string]any)
	edit["parts"] = []map[string]any{list[1], list[2], list[0]}
	s.want(200)(s.call(s.admin, "PUT", path, edit, nil, "", nil))
	p = parts()
	if p[2].Minutes != 45 || !p[2].StartAt.Equal(p[1].EndAt.Add(3*time.Minute)) || !near(p[1].EndAt, q[1].EndAt.Add(-12*time.Minute)) {
		t.Errorf("after the edit: %+v", p)
	}
	edit["sequential"] = false
	s.want(409)(s.call(s.admin, "PUT", path, edit, nil, "", nil))

}
