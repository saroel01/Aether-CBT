package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

const teacherChanges = "/teacher/staffing-changes"
const adminChanges = "/admin/staffing-changes"

type changeFixture struct {
	t       *testing.T
	app     *fiber.App
	db      *sql.DB
	session int
}

func (f changeFixture) exec(q string, args ...any) {
	f.t.Helper()
	if _, err := f.db.Exec(q, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f changeFixture) call(actor int, path, body string, status int) any {
	f.t.Helper()
	method := "GET"
	if body != "" {
		method = "POST"
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Actor", fmt.Sprint(actor))
	req.Header.Set("X-Staffing-ID", req.URL.Query().Get("slot"))
	res, err := f.app.Test(req, -1)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	var out fiber.Map
	if err = json.NewDecoder(res.Body).Decode(&out); err != nil || res.StatusCode != status {
		f.t.Fatalf("actor=%d %s %q: want %d, got %d %v %v", actor, path, body, status, res.StatusCode, out, err)
	}
	return out["data"]
}

func newChangeFixture(t *testing.T) changeFixture {
	t.Helper()
	app, admin, d, done := newAdminTestApp(t, "admin")
	t.Cleanup(done)
	// Negative IDs mean an administrator, 8 and -8 belong to the second school.
	app.Use(func(c *fiber.Ctx) error {
		var actor int
		fmt.Sscan(c.Get("Actor"), &actor)
		if actor < 0 {
			actor = -actor
		} else {
			c.Locals("role", "teacher")
		}
		if actor == 8 {
			c.Locals("tenant_id", 2)
		}
		c.Locals("user_id", actor)
		return c.Next()
	})
	RegisterStaffingRoutes(app, admin)
	app.Get("/test-room", StaffingAccess(true), func(c *fiber.Ctx) error { return c.JSON(fiber.Map{"data": c.Locals("room_id")}) })
	seed := defaultTenant1Seed("staff-change")
	seed.status = "terjadwal"
	seed.mulai = time.Now().UTC().Add(24 * time.Hour)
	seed.selesai = seed.mulai.Add(time.Hour)
	f := changeFixture{t, app, d, seedContentGraph(t, d, seed)}
	f.exec("DELETE FROM cek_login")
	f.exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", f.session)
	testutil.SeedTenant(t, d, 2, "other", "Sekolah lain")
	for i := 1; i <= 8; i++ {
		tenant := 1
		if i == 8 {
			tenant = 2
		}
		f.exec("INSERT INTO teacher_account(id,tenant_id,name,username,password_hash,code,active) VALUES(?,?,?,?,?,?,?)", i, tenant, fmt.Sprintf("Guru %d", i), fmt.Sprintf("guru%d", i), "-", fmt.Sprintf("G%d", i), i != 7)
	}
	f.exec(`INSERT INTO invigilation(tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,teacher1_id,teacher2_id,teacher1_name,teacher2_name,teacher1_code,teacher2_code,state,created_by)
 SELECT tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,1,2,'Guru 1','Guru 2','G1','G2','published',9 FROM staffing_wave`)
	return f
}

func (f changeFixture) create(by, to, status int) int {
	f.t.Helper()
	data := f.call(by, teacherChanges, fmt.Sprintf(`{"assignment_id":1,"replacement_teacher_id":%d,"reason":" Ada keperluan "}`, to), status)
	if status != 200 {
		return 0
	}
	return int(data.(map[string]any)["id"].(float64))
}

func (f changeFixture) decide(by, id int, action string, status int) {
	f.t.Helper()
	path := teacherChanges
	if by < 0 {
		path = adminChanges
	}
	f.call(by, fmt.Sprintf("%s/%d/decision", path, id), fmt.Sprintf(`{"decision":"%s"}`, action), status)
}

func (f changeFixture) checkAssignment(id, a, b int) {
	f.t.Helper()
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM published_staffing WHERE id=? AND teacher1_id=? AND teacher2_id=?`, id, a, b).Scan(&count); err != nil || count != 1 {
		f.t.Fatalf("assignment expected: %d %d %d: %d %v", id, a, b, count, err)
	}
}

func TestStaffingChangeThreeStages(t *testing.T) {
	f := newChangeFixture(t)
	rooms := func(actor int) []any {
		return f.call(actor, "/teacher/schedule", "", 200).(map[string]any)["rooms"].([]any)
	}
	if rooms(2)[0].(map[string]any)["can_request_change"] != true {
		t.Fatal("future published assignment should permit change")
	}
	candidates := f.call(2, teacherChanges+"/candidates?assignment_id=1", "", 200).([]any)
	if len(candidates) != 4 || candidates[0].(map[string]any)["full_name"] != "Guru 3" {
		t.Fatal(candidates)
	}
	id := f.create(2, 3, 200)
	f.checkAssignment(1, 1, 2)
	if rooms(2)[0].(map[string]any)["can_request_change"] != false {
		t.Fatal("duplicate request offered")
	}
	f.create(1, 4, 409)
	f.decide(-9, id, "approve", 409)
	f.decide(3, id, "accept", 200)
	f.checkAssignment(1, 1, 2)
	adminRows := f.call(-9, adminChanges, "", 200).([]any)
	if len(adminRows) != 1 {
		t.Fatal(adminRows)
	}
	row := adminRows[0].(map[string]any)
	if row["status"] != "pending_admin" || row["reason"] != "Ada keperluan" || row["requester_name"] != "Guru 2" || row["replacement_name"] != "Guru 3" || fmt.Sprint(row["available_actions"]) != "[approve reject]" {
		t.Fatal(row)
	}
	f.exec("UPDATE teacher_account SET name='Nama Baru',code='NB' WHERE id=1")
	f.exec(`INSERT INTO signed_exam_documents(tenant_id,room_id,session_id,kind,version,attendance_version,signer,signed_at,request_id,request_hash,wave,snapshot,pdf,staffing_id,submitter_teacher_id)
 VALUES(1,1,1,'attendance',1,1,'Guru 2','date','request','hash','wave','original',X'0102',1,2)`)
	f.call(2, "/test-room?slot=1", "", 200)
	f.call(3, "/test-room?slot=1", "", 403)
	f.decide(-9, id, "approve", 200)
	f.checkAssignment(2, 1, 3)
	f.call(2, "/test-room?slot=1", "", 403)
	f.call(2, "/test-room?slot=2", "", 403)
	f.call(3, "/test-room?slot=2", "", 200)
	f.call(1, "/test-room?slot=2", "", 200)
	if len(rooms(2)) != 0 || len(rooms(3)) != 1 || len(rooms(1)) != 1 {
		t.Fatal("assignment not transferred")
	}
	f.decide(-9, id, "approve", 409)
	f.decide(2, id, "cancel", 409)
	var count int
	err := f.db.QueryRow(`SELECT COUNT(*) FROM staffing_change c JOIN invigilation old ON old.id=c.assignment_id JOIN invigilation n ON n.id=c.new_assignment_id
 WHERE c.status='approved' AND c.admin_id=9 AND c.teacher_decided_at IS NOT NULL AND c.resolved_at IS NOT NULL
 AND old.replaced_by=9 AND old.state='replaced' AND old.teacher2_id=2 AND n.created_by=9 AND n.teacher1_code='G1' AND n.teacher1_name='Guru 1' AND n.teacher2_code='G3'
 AND EXISTS (SELECT 1 FROM signed_exam_documents WHERE staffing_id=old.id AND submitter_teacher_id=2 AND snapshot='original' AND pdf=X'0102')`).Scan(&count)
	if err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestStaffingChangeActorsAndWithdrawal(t *testing.T) {
	f := newChangeFixture(t)
	f.call(1, adminChanges, "", 403)
	f.call(-9, teacherChanges, "", 403)
	f.call(3, teacherChanges+"/candidates?assignment_id=1", "", 409)
	f.call(1, teacherChanges, `{"assignment_id":1,"replacement_teacher_id":3,"reason":"`+strings.Repeat("x", 251)+`"}`, 400)
	for _, to := range []int{1, 2, 7, 8} {
		f.create(1, to, 409)
	}
	f.create(3, 4, 409)
	id := f.create(1, 3, 200)
	for _, actor := range []int{2, 4, 8, -8} {
		path := teacherChanges
		if actor < 0 {
			path = adminChanges
		}
		if got := f.call(actor, path, "", 200).([]any); len(got) != 0 {
			t.Fatal(got)
		}
		f.decide(actor, id, "accept", 404)
	}
	f.decide(1, id, "accept", 409)
	f.decide(3, id, "cancel", 409)
	f.decide(3, id, "decline", 200)
	f.decide(3, id, "accept", 409)
	id = f.create(1, 3, 200)
	f.decide(1, id, "cancel", 200)
	f.decide(3, id, "accept", 409)
	id = f.create(1, 3, 200)
	f.decide(3, id, "accept", 200)
	f.decide(1, id, "cancel", 200)
	f.decide(-9, id, "approve", 409)
	id = f.create(1, 3, 200)
	f.decide(3, id, "accept", 200)
	f.decide(-8, id, "approve", 404)
	f.decide(3, id, "approve", 409)
	f.decide(-9, id, "reject", 200)
	f.decide(-9, id, "approve", 409)
	rows := f.call(1, teacherChanges, "", 200).([]any)
	for i, want := range []string{"rejected", "cancelled", "cancelled", "declined"} {
		row := rows[i].(map[string]any)
		if row["status"] != want || len(row["available_actions"].([]any)) != 0 {
			t.Fatal(row)
		}
	}
	f.checkAssignment(1, 1, 2)
}

func TestStaffingChangeRevalidation(t *testing.T) {
	for _, tc := range []struct{ name, sql string }{
		{"rescheduled", "UPDATE exam_session SET waktu_mulai=datetime(waktu_mulai,'+1 minute')"},
		{"active", "UPDATE exam_session SET status='aktif'"},
		{"cancelled", "UPDATE exam_session SET status='dibatalkan'"},
		{"attempt", "INSERT INTO cek_login(tenant_id,peserta_id,session_id) VALUES(1,1,1)"},
		{"withdrawn assignment", "UPDATE invigilation SET state='replaced' WHERE id=1"},
		{"requester inactive", "UPDATE teacher_account SET active=0 WHERE id=1"},
		{"target inactive", "UPDATE teacher_account SET active=0 WHERE id=3"},
		{"partner inactive", "UPDATE teacher_account SET active=0 WHERE id=2"},
		{"piket", "INSERT INTO invigilation_piket(tenant_id,session_id,teacher1_id,updated_by) VALUES(1,1,3,9)"},
		{"overlap", `INSERT INTO invigilation(tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,teacher1_id,teacher2_id,state,created_by)
 SELECT 1,1,2,1,start_at,end_at,'1','2','B','Ujian','IPA','A',3,4,'published',9 FROM invigilation WHERE id=1`},
		{"prepared handoff", `INSERT INTO exam_handoff_peer(tenant_id,id,name,public_key,paired_by) VALUES(1,hex(zeroblob(32)),'LAN','peer',9);
 INSERT INTO exam_handoff(id,tenant_id,session_id,peer_id,direction,state,snapshot_digest) VALUES('trip',1,1,hex(zeroblob(32)),'source','prepared',hex(zeroblob(32)))`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChangeFixture(t)
			id := f.create(1, 3, 200)
			f.decide(3, id, "accept", 200)
			f.exec(tc.sql)
			f.decide(-9, id, "approve", 409)
			row := f.call(-9, adminChanges, "", 200).([]any)[0].(map[string]any)
			if row["status"] != "pending_admin" || row["unavailable_reason"] == nil || fmt.Sprint(row["available_actions"]) != "[reject]" {
				t.Fatal(row)
			}
			var count int
			if err := f.db.QueryRow("SELECT count(*) FROM invigilation WHERE id=1 AND teacher1_id=1 AND replaced_by IS NULL").Scan(&count); err != nil || count != 1 {
				t.Fatal(count, err)
			}
			f.decide(-9, id, "reject", 200)
		})
	}
}

func TestStaffingChangeConcurrentApproval(t *testing.T) {
	f := newChangeFixture(t)
	id := f.create(1, 3, 200)
	f.decide(3, id, "accept", 200)
	f.exec(`CREATE TRIGGER force_rollback BEFORE INSERT ON invigilation BEGIN SELECT RAISE(ABORT,'test'); END`)
	f.decide(-9, id, "approve", 500)
	f.checkAssignment(1, 1, 2)
	f.exec("DROP TRIGGER force_rollback")
	statuses := make(chan int, 2)
	for range 2 {
		go func() {
			req := httptest.NewRequest("POST", fmt.Sprintf("%s/%d/decision", adminChanges, id), strings.NewReader(`{"decision":"approve"}`))
			req.Header.Set("Actor", "-9")
			req.Header.Set("Content-Type", "application/json")
			res, err := f.app.Test(req, -1)
			if err != nil {
				statuses <- 0
				return
			}
			res.Body.Close()
			statuses <- res.StatusCode
		}()
	}
	a, b := <-statuses, <-statuses
	if !(a == 200 && b == 409 || a == 409 && b == 200) {
		t.Fatal(a, b)
	}
	f.checkAssignment(2, 3, 2)
}

func TestStaffingChangeAmbiguousTeachers(t *testing.T) {
	f := newChangeFixture(t)
	f.exec("UPDATE teacher_account SET name=' Budi  Arif ',code='' WHERE id=3")
	f.exec("UPDATE teacher_account SET name='budi arif',code='' WHERE id=4")
	if got := f.call(1, teacherChanges+"/candidates?assignment_id=1", "", 200).([]any); len(got) != 2 {
		t.Fatal(got)
	}
	f.create(1, 3, 409)
	f.exec("UPDATE teacher_account SET code='BA' WHERE id=3")
	f.create(1, 3, 200)
}

func TestStaffingChangeTargetIdentity(t *testing.T) {
	f := newChangeFixture(t)
	id := f.create(1, 3, 200)
	f.exec("UPDATE teacher_account SET name='Budi' WHERE id=3")
	f.decide(3, id, "accept", 409)
	row := f.call(3, teacherChanges, "", 200).([]any)[0].(map[string]any)
	if fmt.Sprint(row["available_actions"]) != "[decline]" || row["unavailable_reason"] == nil {
		t.Fatal(row)
	}
	f.decide(1, id, "cancel", 200)
	id = f.create(1, 3, 200)
	f.decide(3, id, "accept", 200)
	f.exec("UPDATE teacher_account SET code='BU' WHERE id=3")
	f.decide(-9, id, "approve", 409)
	row = f.call(-9, adminChanges, "", 200).([]any)[0].(map[string]any)
	if fmt.Sprint(row["available_actions"]) != "[reject]" || row["unavailable_reason"] == nil {
		t.Fatal(row)
	}
	f.checkAssignment(1, 1, 2)
}

func TestStaffingChangeRoomLabels(t *testing.T) {
	f := newChangeFixture(t)
	f.exec("UPDATE ruang SET nama_ruang='Laboratorium' WHERE id=1")
	f.exec("UPDATE exam_session SET nama='Gelombang baru' WHERE id=1")
	f.exec("UPDATE exam SET nama='Asesmen' WHERE id=1")
	f.exec("UPDATE mapel SET nama_mapel='Kimia' WHERE id=1")
	id := f.create(1, 3, 200)
	row := f.call(3, teacherChanges, "", 200).([]any)[0].(map[string]any)
	if row["room_name"] != "Laboratorium" || row["session_name"] != "Gelombang baru" || row["exam_name"] != "Asesmen" || row["subject"] != "Kimia" {
		t.Fatal(row)
	}
	f.decide(3, id, "accept", 200)
	f.exec("UPDATE ruang SET nama_ruang='Lab 1' WHERE id=1")
	f.decide(-9, id, "approve", 409)
	f.decide(-9, id, "reject", 200)
	id = f.create(1, 3, 200)
	f.decide(3, id, "accept", 200)
	f.decide(-9, id, "approve", 200)
	var room, old string
	if err := f.db.QueryRow("SELECT a.room_name,b.room_name FROM invigilation a JOIN invigilation b ON b.id=1 WHERE a.id=2").Scan(&room, &old); err != nil || room != "Lab 1" || old != "Ruang default" {
		t.Fatal(room, old, err)
	}
	rows := f.call(-9, adminChanges, "", 200).([]any)
	if rows[1].(map[string]any)["room_name"] != "Laboratorium" || rows[0].(map[string]any)["room_name"] != "Lab 1" {
		t.Fatal(rows)
	}
}

func (f changeFixture) addDuty(session, a, b int, start, end string) {
	f.t.Helper()
	f.exec(`INSERT INTO exam_session(id,tenant_id,exam_id,nama,waktu_mulai,waktu_selesai,token,status)
 SELECT ?,tenant_id,exam_id,'Gelombang berikut',datetime(waktu_mulai,?),datetime(waktu_mulai,?),'OTH','terjadwal' FROM exam_session WHERE id=1`, session, start, end)
	f.exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", session)
	f.exec(`INSERT INTO invigilation(tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,
 teacher1_id,teacher2_id,teacher1_name,teacher2_name,teacher1_code,teacher2_code,state,created_by)
 SELECT tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,
 ?,?,?,?,?,?,'published',9 FROM staffing_wave WHERE session_id=?`, a, b, fmt.Sprintf("Guru %d", a), fmt.Sprintf("Guru %d", b), fmt.Sprintf("G%d", a), fmt.Sprintf("G%d", b), session)
}

func (f changeFixture) exchange(original, actor, target, back, status int) int {
	f.t.Helper()
	got := f.call(actor, teacherChanges, fmt.Sprintf(`{"assignment_id":%d,"replacement_teacher_id":%d,"exchange_assignment_id":%d}`, original, target, back), status)
	if status != 200 {
		return 0
	}
	return int(got.(map[string]any)["id"].(float64))
}

func TestStaffingChangeReciprocal(t *testing.T) {
	f := newChangeFixture(t)
	f.addDuty(2, 3, 4, "+24 hours", "+25 hours")
	candidates := f.call(1, teacherChanges+"/candidates?assignment_id=1&kind=exchange", "", 200).([]any)
	if len(candidates) != 2 || int(candidates[0].(map[string]any)["exchange_options"].([]any)[0].(map[string]any)["assignment_id"].(float64)) != 2 {
		t.Fatal(candidates)
	}
	id := f.exchange(1, 1, 3, 2, 200)
	f.checkAssignment(1, 1, 2)
	f.checkAssignment(2, 3, 4)
	f.decide(-9, id, "approve", 409)
	f.decide(4, id, "accept", 404)
	row := f.call(3, teacherChanges, "", 200).([]any)[0].(map[string]any)
	back := row["exchange"].(map[string]any)
	if int(back["assignment_id"].(float64)) != 2 || back["session_name"] != "Gelombang berikut" {
		t.Fatal(row)
	}
	if got := f.call(4, "/teacher/schedule", "", 200).(map[string]any)["rooms"].([]any)[0].(map[string]any)["can_request_change"]; got != false {
		t.Fatal(got)
	}
	f.call(4, teacherChanges, `{"assignment_id":2,"replacement_teacher_id":5}`, 409)
	f.exchange(2, 3, 1, 1, 409)
	f.decide(3, id, "accept", 200)
	f.checkAssignment(1, 1, 2)
	f.checkAssignment(2, 3, 4)
	f.exec(`INSERT INTO signed_exam_documents(tenant_id,room_id,session_id,kind,version,attendance_version,signer,signed_at,request_id,request_hash,wave,snapshot,pdf,staffing_id,submitter_teacher_id)
 VALUES(1,1,2,'attendance',1,1,'Guru 3','date','request','hash','wave','original',X'0102',2,3)`)
	f.exec(`CREATE TRIGGER force_back_rollback BEFORE INSERT ON invigilation WHEN NEW.session_id=2 BEGIN SELECT RAISE(ABORT,'test'); END`)
	f.decide(-9, id, "approve", 500)
	f.checkAssignment(1, 1, 2)
	f.checkAssignment(2, 3, 4)
	f.exec("DROP TRIGGER force_back_rollback")
	f.decide(-9, id, "approve", 200)
	f.checkAssignment(3, 3, 2)
	f.checkAssignment(4, 1, 4)
	var count int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM staffing_change c JOIN staffing_change_exchange e ON e.change_id=c.id
 JOIN signed_exam_documents d ON d.staffing_id=e.assignment_id
 WHERE c.status='approved' AND c.assignment_id=1 AND c.new_assignment_id=3 AND e.assignment_id=2 AND e.new_assignment_id=4
 AND c.admin_id=9 AND c.teacher_decided_at IS NOT NULL AND c.resolved_at IS NOT NULL AND d.pdf=X'0102' AND d.snapshot='original'`).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	f.decide(-9, id, "approve", 409)

}

func TestStaffingChangeReciprocalOverlapAndReverse(t *testing.T) {
	for _, tc := range []struct {
		name, start, end                      string
		original, actor, target, back, status int
	}{
		{"same time", "+0 hour", "+1 hour", 1, 1, 3, 2, 409},
		{"partially overlapping", "+30 minutes", "+90 minutes", 1, 1, 3, 2, 409},
		{"earlier return", "-1 hour", "+0 hour", 1, 1, 3, 2, 200},
		{"adjacent later return", "+1 hour", "+2 hours", 1, 1, 3, 2, 200},
		{"same assignment", "+1 hour", "+2 hours", 1, 1, 2, 1, 409},
		{"return belongs to another teacher", "+1 hour", "+2 hours", 1, 1, 5, 2, 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChangeFixture(t)
			f.addDuty(2, 3, 4, tc.start, tc.end)
			id := f.exchange(tc.original, tc.actor, tc.target, tc.back, tc.status)
			if tc.status == 200 {
				f.decide(tc.target, id, "accept", 200)
				f.decide(-9, id, "approve", 200)
				f.checkAssignment(3, 3, 2)
				f.checkAssignment(4, 1, 4)
			}
		})
	}
}

func TestStaffingChangeReciprocalRevalidatesBothLegs(t *testing.T) {
	cases := []struct{ name, query string }{
		{"requester assigned as piket at return time", "INSERT INTO invigilation_piket(tenant_id,session_id,teacher1_id,updated_by) VALUES(1,2,1,9)"},
		{"recipient assigned as piket at outbound time", "INSERT INTO invigilation_piket(tenant_id,session_id,teacher1_id,updated_by) VALUES(1,1,3,9)"},
		{"return session starts", "UPDATE exam_session SET status='aktif' WHERE id=2"},
		{"return session renamed", "UPDATE exam_session SET nama='Ujian lain' WHERE id=2"},
		{"return package changed", "UPDATE exam SET soal_package_id=NULL"},
		{"requester identity changes", "UPDATE teacher_account SET code='BB' WHERE id=1"},
		{"return proctor withdraws", "UPDATE teacher_account SET active=0 WHERE id=4"},
		{"return handoff lock", `INSERT INTO exam_handoff_peer(tenant_id,id,name,public_key,paired_by) VALUES(1,hex(zeroblob(32)),'LAN','test-peer',9);
   INSERT INTO exam_handoff(id,tenant_id,session_id,peer_id,direction,state,snapshot_digest) VALUES('swap-test',1,2,hex(zeroblob(32)),'source','prepared',hex(zeroblob(32)))`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newChangeFixture(t)
			f.addDuty(2, 3, 4, "+24 hours", "+25 hours")
			id := f.exchange(1, 1, 3, 2, 200)
			f.decide(3, id, "accept", 200)
			f.exec(tc.query)
			f.decide(-9, id, "approve", 409)
			row := f.call(-9, adminChanges, "", 200).([]any)[0].(map[string]any)
			if fmt.Sprint(row["available_actions"]) != "[reject]" || row["unavailable_reason"] == nil {
				t.Fatal(row)
			}
			var n int
			if err := f.db.QueryRow("SELECT count(*) FROM invigilation WHERE state='published' AND id IN (1,2)").Scan(&n); err != nil || n != 2 {
				t.Fatal(n, err)
			}
			f.decide(-9, id, "reject", 200)
			if err := f.db.QueryRow("SELECT count(*) FROM staffing_change_reservation").Scan(&n); err != nil || n != 0 {
				t.Fatal(n, err)
			}
		})
	}
}

func TestStaffingChangeReciprocalUpgrade061(t *testing.T) {
	f := newChangeFixture(t)
	f.addDuty(2, 3, 4, "+24 hours", "+25 hours")
	id := f.create(1, 5, 200)
	f.decide(5, id, "accept", 200)
	f.exec("DROP TABLE staffing_change_reservation; DROP TABLE staffing_change_exchange; DELETE FROM schema_migrations WHERE version='062_staffing_exchange.sql'")
	if err := db.RunMigrations(f.db, ""); err != nil {
		t.Fatal(err)
	}
	f.exchange(2, 3, 1, 1, 409)
	f.decide(-9, id, "approve", 200)
	f.checkAssignment(2, 3, 4)
	f.checkAssignment(3, 5, 2)
}
