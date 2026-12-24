package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/api/middleware"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/testutil"
	"github.com/saroel01/aether-cbt/internal/utils"
)

func TestTeacherStaffing(t *testing.T) {
	app, admin, db, done := newAdminTestApp(t, "admin")
	defer done()
	utils.SetJWTSecret("staff-test")
	seed := defaultTenant1Seed("staff-test")
	sid := seedContentGraph(t, db, seed)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sid)
	testutil.SeedRuang(t, db, 2, 1, "B")
	testutil.SeedPeserta(t, db, 2, 1, 1, 2, "2", "Student B")
	other, err := repository.NewExamSessionRepository(db).Create(1, repository.SessionInput{ExamID: 1, WaktuMulai: seed.mulai.Add(time.Minute), WaktuSelesai: seed.selesai, Token: "NEW", Status: seed.status})
	if err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", other.ID)
	exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,2)", other.ID)
	app.Post("/login", TeacherLogin)
	RegisterStaffingRoutes(app, admin)
	app.Get("/cockpit", middleware.AuthMiddleware(), StaffingAccess(false), GetSupervisorCockpit)
	call := func(method, path string, data any, token string, aid, status int) fiber.Map {
		t.Helper()
		b, _ := json.Marshal(data)
		q := httptest.NewRequest(method, path, bytes.NewReader(b))
		q.Header.Set("Content-Type", "application/json")
		if token != "" {
			q.Header.Set("Authorization", "Bearer "+token)
			q.Header.Set("X-Staffing-ID", fmt.Sprint(aid))
		}
		res, e := app.Test(q, -1)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		var out fiber.Map
		if e = json.NewDecoder(res.Body).Decode(&out); e != nil {
			t.Fatal(e)
		}
		if res.StatusCode != status {
			t.Fatalf("%s %d want %d, %v", path, res.StatusCode, status, out)
		}
		d, _ := out["data"].(map[string]any)
		return d
	}
	for i := 1; i <= 5; i++ {
		call("POST", "/admin/teachers", fiber.Map{"name": fmt.Sprintf("Nama %d", i), "username": fmt.Sprintf("guru%d", i), "password": "testpass"}, "", 0, 200)
	}
	s := call("GET", "/admin/staffing", nil, "", 0, 200)
	if len(s["rooms"].([]any)) != 3 {
		t.Fatal(s)
	}
	a, b := fiber.Map{"room_id": 1, "teacher1_id": 1, "teacher2_id": 2}, fiber.Map{"room_id": 2, "teacher1_id": 3, "teacher2_id": 4}
	save := func(session int, rs []fiber.Map, reason string, status int) {
		t.Helper()
		call("PUT", "/admin/staffing", fiber.Map{"session_id": session, "rooms": rs, "publish": true, "reason": reason}, "", 0, status)
	}
	save(sid, []fiber.Map{a}, "", 400)
	b["teacher2_id"] = 1
	save(sid, []fiber.Map{a, b}, "", 409)
	b["teacher2_id"] = 4
	save(sid, []fiber.Map{a, b}, "", 200)
	save(other.ID, []fiber.Map{b}, "", 409)
	var id int
	if e := db.QueryRow("SELECT id FROM invigilation WHERE room_id=1 AND state='published'").Scan(&id); e != nil {
		t.Fatal(e)
	}
	token := call("POST", "/login", fiber.Map{"username": "guru1", "password": "testpass"}, "", 0, 200)["token"].(string)
	cockpit := call("GET", "/cockpit", nil, token, id, 200)
	if len(cockpit["students"].([]any)) != 1 || len(cockpit["active_sessions"].([]any)) != 1 {
		t.Fatal(cockpit)
	}
	// After the end the supervisor still sees what was collected, but not for long.
	for _, ago := range []struct{ minutes, status int }{{14, 200}, {16, 403}} {
		for _, q := range []string{"UPDATE exam_session SET waktu_mulai=datetime('now','-3 hours'),waktu_selesai=datetime('now',?) WHERE id=?",
			"UPDATE invigilation SET start_at=(SELECT waktu_mulai FROM exam_session WHERE id=session_id),end_at=(SELECT waktu_selesai FROM exam_session WHERE id=session_id) WHERE ?<>'' AND session_id=?"} {
			exec(q, fmt.Sprintf("-%d minutes", ago.minutes), sid)
		}
		call("GET", "/cockpit", nil, token, id, ago.status)
	}
	for _, q := range []string{"UPDATE exam_session SET waktu_mulai=?,waktu_selesai=? WHERE id=?", "UPDATE invigilation SET start_at=?,end_at=? WHERE session_id=?"} {
		exec(q, seed.mulai, seed.selesai, sid)
	}
	a["id"] = id
	a["teacher1_id"] = 5
	var bid int
	if e := db.QueryRow("SELECT id FROM invigilation WHERE room_id=2 AND state='published'").Scan(&bid); e != nil {
		t.Fatal(e)
	}
	b["id"] = bid
	save(sid, []fiber.Map{a, b}, "", 400)
	save(sid, []fiber.Map{a, b}, "Guru berhalangan", 200)
	call("GET", "/cockpit", nil, token, id, 403)
	var reason string
	if e := db.QueryRow("SELECT reason FROM invigilation WHERE room_id=1 AND state='published'").Scan(&reason); e != nil || reason != "Guru berhalangan" {
		t.Fatal(e, reason)
	}
}

func TestStaffingAtomicPublication(t *testing.T) {
	app, admin, database, done := newAdminTestApp(t, "admin")
	defer done()
	seed := defaultTenant1Seed("staff-publish")
	first := seedContentGraph(t, database, seed)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := database.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	second, err := repository.NewExamSessionRepository(database).Create(1, repository.SessionInput{ExamID: 1, WaktuMulai: seed.mulai, WaktuSelesai: seed.selesai, Token: "OTHER", Status: seed.status})
	if err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1),(?,1)", first, second.ID)
	exec("INSERT INTO teacher_account(tenant_id,name,username,password_hash) VALUES(1,'Ayu','ayu','-'),(1,'Ana','ana','-')")
	RegisterStaffingRoutes(app, admin)
	publish := func(sid int, ch chan<- int) {
		body, _ := json.Marshal(fiber.Map{"session_id": sid, "publish": true, "rooms": []fiber.Map{{"room_id": 1, "teacher1_id": 1, "teacher2_id": 2}}})
		q := httptest.NewRequest("PUT", "/admin/staffing", bytes.NewReader(body))
		q.Header.Set("Content-Type", "application/json")
		res, e := app.Test(q, -1)
		if e != nil {
			ch <- 0
			return
		}
		defer res.Body.Close()
		ch <- res.StatusCode
	}
	responses := make(chan int, 2)
	go publish(first, responses)
	go publish(second.ID, responses)
	a, b := <-responses, <-responses
	if !(a == 409 && b == 200 || b == 409 && a == 200) {
		t.Fatalf("concurrent publication returned %d, %d", a, b)
	}
	var chosen int
	if err := database.QueryRow("SELECT session_id FROM published_staffing").Scan(&chosen); err != nil {
		t.Fatal(err)
	}
	exec("UPDATE exam_session SET waktu_selesai=datetime(waktu_selesai,'+1 minute') WHERE id=?", chosen)
	rooms, err := readStaffing(database, 1, chosen, 1)
	if err != nil || len(rooms) != 0 {
		t.Fatalf("changed wave must be re-issued: %v %v", rooms, err)
	}
	testutil.SeedRuang(t, database, 2, 1, "B")
	exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,2)", chosen)
	rooms, err = readStaffing(database, 1, chosen, 0)
	if err != nil || len(rooms) != 1 || !rooms[0].PublishedBefore || rooms[0].Room != 2 {
		t.Fatalf("substitution reason lost when every room changed: %v %v", rooms, err)
	}
}
