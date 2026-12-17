package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"testing"
	"time"
)

const (
	teacherPresence = "/supervisor/proctor-attendance?session_id=1"
	roomPresence    = "/admin/proctor-attendance?session_id=1&room_id=1&role=room"
	piketPresence   = "/admin/proctor-attendance?session_id=1&role=piket"
	presenceReport  = "/admin/proctor-attendance/report"
)

func (f changeFixture) attendance(actor, assignment int, path string, body any, want int, target any) {
	f.t.Helper()
	method := "GET"
	if body != nil {
		method = "PUT"
	}
	b, err := json.Marshal(body)
	if err != nil {
		f.t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Actor", fmt.Sprint(actor))
	req.Header.Set("X-Staffing-ID", fmt.Sprint(assignment))
	res, err := f.app.Test(req, -1)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != want {
		f.t.Fatalf("actor=%d %s %s: got %d want %d %.300s (%v)", actor, method, path, res.StatusCode, want, data, err)
	}
	if target != nil {
		out := struct {
			Data any `json:"data"`
		}{target}
		if err = json.Unmarshal(data, &out); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f changeFixture) startDuty() {
	f.exec("UPDATE exam_session SET status='aktif', waktu_mulai=?, waktu_selesai=? WHERE id=1", time.Now().UTC().Add(-time.Hour), time.Now().UTC().Add(time.Hour))
	f.exec("UPDATE invigilation SET start_at=(SELECT waktu_mulai FROM exam_session WHERE id=1), end_at=(SELECT waktu_selesai FROM exam_session WHERE id=1) WHERE session_id=1")
}

func TestProctorAttendanceOpenRoom(t *testing.T) {
	f := newChangeFixture(t)
	f.startDuty()
	var slot struct {
		Revision string                    `json:"revision"`
		Editable bool                      `json:"editable"`
		Rows     []struct{ Status string } `json:"rows"`
	}
	f.attendance(1, 1, teacherPresence, nil, 200, &slot)
	if !slot.Editable || slot.Revision == "" || len(slot.Rows) != 2 || slot.Rows[0].Status != "unfilled" || slot.Rows[1].Status != "unfilled" {
		t.Fatal(slot)
	}
	change := map[string]any{"session_id": 1, "room_id": 1, "role": "room", "revision": slot.Revision, "changes": []map[string]any{{"teacher_id": 1, "status": "present"}, {"teacher_id": 2, "status": "absent"}}}
	f.attendance(1, 1, teacherPresence, change, 200, &slot)
	if slot.Rows[0].Status != "present" || slot.Rows[1].Status != "absent" || slot.Revision == change["revision"] {
		t.Fatal(slot)
	}
	f.attendance(1, 1, teacherPresence, change, 200, nil)
	change["changes"] = []map[string]any{{"teacher_id": 2, "status": "present"}}
	f.attendance(2, 1, teacherPresence, change, 409, nil)
	change["revision"] = slot.Revision
	f.attendance(2, 1, teacherPresence, change, 200, &slot)
	if slot.Rows[1].Status != "present" {
		t.Fatal(slot)
	}
	var n int
	if err := f.db.QueryRow("SELECT count(*) FROM proctor_attendance_event WHERE recorded_by=1 AND recorded_role='teacher'").Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}

func markProctor(s ProctorSlot, id int, status string) map[string]any {
	return map[string]any{"session_id": s.SessionID, "room_id": s.RoomID, "role": s.Role, "revision": s.Revision, "changes": []map[string]any{{"teacher_id": id, "status": status}}}
}

func TestProctorAttendanceTimingAndScope(t *testing.T) {
	f := newChangeFixture(t)
	var s ProctorSlot
	f.attendance(1, 1, teacherPresence, nil, 200, &s)
	if s.Editable {
		t.Fatal(s)
	}
	f.attendance(1, 1, teacherPresence, markProctor(s, 1, "present"), 409, nil)
	f.attendance(-9, 0, roomPresence, markProctor(s, 1, "present"), 409, nil)
	f.startDuty()
	f.attendance(1, 1, teacherPresence, nil, 200, &s)
	for _, n := range []int{3, 8, -9} {
		f.attendance(n, 1, teacherPresence, nil, 403, nil)
	}
	f.attendance(1, 2, teacherPresence, nil, 403, nil)
	f.attendance(1, 1, teacherPresence+"&room_id=2", nil, 403, nil)
	f.attendance(1, 1, teacherPresence+"&role=piket", nil, 403, nil)
	f.attendance(1, 1, roomPresence, nil, 403, nil)
	f.attendance(-8, 1, roomPresence, nil, 404, nil)
	f.attendance(1, 1, presenceReport, nil, 403, nil)
	f.attendance(1, 1, teacherPresence, markProctor(s, 1, "unfilled"), 400, nil)
	f.attendance(1, 1, teacherPresence, markProctor(s, 3, "present"), 400, nil)
	m := markProctor(s, 1, "present")
	m["changes"] = []map[string]any{{"teacher_id": 1, "status": "present"}, {"teacher_id": 1, "status": "absent"}}
	f.attendance(1, 1, teacherPresence, m, 400, nil)
	f.exec("UPDATE exam_session SET status='selesai'")
	f.attendance(1, 1, teacherPresence, markProctor(s, 1, "present"), 409, nil)
	f.attendance(-9, 0, roomPresence, nil, 200, &s)
	f.attendance(-9, 0, roomPresence, markProctor(s, 1, "present"), 200, &s)
	if s.Rows[1].Status != "unfilled" {
		t.Fatal(s)
	}
}

func TestProctorAttendanceReportCorrectionsAndPiket(t *testing.T) {
	f := newChangeFixture(t)
	f.startDuty()
	f.exec("INSERT INTO invigilation_piket(tenant_id,session_id,teacher1_id,teacher1_name,teacher1_code,updated_by) VALUES(1,1,3,'Guru 3','G3',9)")
	var s ProctorSlot
	f.attendance(2, 1, teacherPresence, nil, 200, &s)
	f.attendance(2, 1, teacherPresence, markProctor(s, 1, "present"), 200, &s)
	f.attendance(2, 1, teacherPresence, markProctor(s, 2, "absent"), 200, &s)
	f.attendance(-9, 0, piketPresence, nil, 200, &s)
	if s.RoomID != 0 || len(s.Rows) != 1 || s.Rows[0].Status != "unfilled" {
		t.Fatal(s)
	}
	f.attendance(-9, 0, piketPresence, markProctor(s, 3, "present"), 200, &s)
	var report ProctorAttendanceReport
	f.attendance(-9, 0, presenceReport, nil, 200, &report)
	if len(report.Slots) != 0 {
		t.Fatal(report)
	}
	// An emergency change during a wave keeps the unaffected teacher's mark,
	// retains the former teacher's history, and leaves the new one unmarked.
	f.exec("UPDATE invigilation SET state='replaced' WHERE id=1")
	f.exec(`INSERT INTO invigilation(tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,teacher1_id,teacher2_id,teacher1_name,teacher2_name,teacher1_code,teacher2_code,state,created_by)
 SELECT tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,1,4,'Guru 1','Guru 4','G1','G4','published',9 FROM staffing_wave`)
	f.attendance(2, 1, teacherPresence, nil, 403, nil)
	f.attendance(1, 1, teacherPresence, nil, 403, nil)
	f.attendance(4, 2, teacherPresence, nil, 200, &s)
	if len(s.Rows) != 2 || s.Rows[0].Status != "present" || s.Rows[1].Status != "unfilled" {
		t.Fatal(s)
	}
	f.exec("UPDATE exam_session SET status='selesai'")
	f.attendance(-9, 0, presenceReport+"?session_ids=1", nil, 200, &report)
	if report.Timezone != "Asia/Jakarta" || len(report.Room) != 3 || len(report.Piket) != 1 || report.Room[0].Present != 1 || report.Room[1].Absent != 1 || report.Room[2].Unfilled != 1 || report.Piket[0].Present != 1 || len(report.Slots) != 2 || !report.Slots[0].Rows[2].Historical {
		t.Fatal(report)
	}
	f.attendance(-9, 0, presenceReport+"?session_ids=2", nil, 200, &report)
	if len(report.Room) != 0 || len(report.Piket) != 0 || len(report.Slots) != 0 {
		t.Fatal(report)
	}
	f.attendance(-9, 0, presenceReport+"?end_date=2020-01-01", nil, 200, &report)
	if len(report.Slots) != 0 {
		t.Fatal(report)
	}
	f.attendance(-8, 0, presenceReport, nil, 200, &report)
	if len(report.Slots) != 0 {
		t.Fatal(report)
	}
	for _, q := range []string{"?start_date=bad", "?start_date=2026-01-03&end_date=2026-01-02", "?session_ids=1,,2", "?session_ids=-1"} {
		f.attendance(-9, 0, presenceReport+q, nil, 400, nil)
	}
}

func TestProctorAttendanceRoomTransfer(t *testing.T) {
	f := newChangeFixture(t)
	f.startDuty()
	f.exec("UPDATE ruang SET nama_ruang='Ruang 1' WHERE id=1")
	f.exec("INSERT INTO ruang(id,tenant_id,nama_ruang) VALUES(2,1,'Ruang 2')")
	f.exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(1,1),(1,2)")
	f.exec("UPDATE invigilation SET room_ids='1,2', room_name='Ruang 1'")
	f.exec(`INSERT INTO invigilation(tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,teacher1_id,teacher2_id,teacher1_name,teacher2_name,teacher1_code,teacher2_code,state,created_by)
 SELECT tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,3,4,'Guru 3','Guru 4','G3','G4','published',9 FROM staffing_wave WHERE room_id=2`)
	var s ProctorSlot
	f.attendance(2, 1, teacherPresence, nil, 200, &s)
	f.attendance(2, 1, teacherPresence, markProctor(s, 1, "present"), 200, &s)
	f.attendance(-9, 0, "/admin/staffing", map[string]any{"session_id": 1, "publish": true, "rooms": []map[string]int{
		{"id": 1, "room_id": 1, "teacher1_id": 3, "teacher2_id": 2},
		{"id": 2, "room_id": 2, "teacher1_id": 1, "teacher2_id": 4},
	}, "reason": "Rotasi"}, 200, nil)
	f.attendance(2, 1, teacherPresence, nil, 403, nil)
	f.exec("UPDATE exam_session SET status='selesai'")
	var report ProctorAttendanceReport
	f.attendance(-9, 0, presenceReport, nil, 200, &report)
	if len(report.Room) != 4 || report.Room[0].Total != 1 || report.Room[0].Present != 1 || report.Slots[1].Rows[0].RecordedRoom != "Ruang 1" {
		t.Fatal(report)
	}
	// Re-confirming the same status in the new room is a new event;
	// a replay of that PUT should not make another one.
	confirm := markProctor(report.Slots[1], 1, "present")
	f.attendance(-9, 0, "/admin/proctor-attendance", confirm, 200, &s)
	f.attendance(-9, 0, "/admin/proctor-attendance", confirm, 200, nil)
	var count int
	if err := f.db.QueryRow("SELECT COUNT(*) FROM proctor_attendance_event").Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
	if s.Rows[0].RecordedRoom != "" || s.Rows[0].Status != "present" {
		t.Fatal(s)
	}
}

func TestProctorAttendanceAuthority(t *testing.T) {
	f := newChangeFixture(t)
	f.startDuty()
	f.exec(`INSERT INTO exam_handoff_peer(tenant_id,id,name,public_key,paired_by) VALUES(1,hex(zeroblob(32)),'LAN','peer',9);
 INSERT INTO exam_handoff(id,tenant_id,session_id,peer_id,direction,state,snapshot_digest) VALUES('trip',1,1,hex(zeroblob(32)),'source','prepared',hex(zeroblob(32)))`)
	var s ProctorSlot
	f.attendance(1, 1, teacherPresence, nil, 200, &s)
	if !s.Remote || s.Editable {
		t.Fatal(s)
	}
	f.attendance(1, 1, teacherPresence, markProctor(s, 1, "present"), 409, nil)
	f.attendance(-9, 0, roomPresence, markProctor(s, 1, "present"), 409, nil)
	f.exec("UPDATE exam_handoff SET state='abandoned'")
	f.attendance(1, 1, teacherPresence, markProctor(s, 1, "present"), 200, nil)
	f.exec("UPDATE teacher_account SET active=0 WHERE id=1")
	f.attendance(1, 1, teacherPresence, nil, 403, nil)
	f.exec("UPDATE exam_session SET status='dibatalkan'")
	f.attendance(2, 1, teacherPresence, nil, 403, nil)
	f.attendance(-9, 0, roomPresence, nil, 404, nil)
}

func TestProctorAttendanceMultipleWavesAndDate(t *testing.T) {
	f := newChangeFixture(t)
	f.exec("INSERT INTO school_profiles(tenant_id,timezone) VALUES(1,'Asia/Jayapura')")
	f.exec("UPDATE tenants SET name='Sekolah Uji' WHERE id=1")
	start := time.Date(2020, 1, 1, 16, 30, 0, 0, time.UTC)
	f.exec("UPDATE exam_session SET waktu_mulai=?,waktu_selesai=?,status='selesai'", start, start.Add(time.Hour))
	f.exec("UPDATE invigilation SET start_at=?,end_at=?", start, start.Add(time.Hour))
	f.exec("INSERT INTO exam_session(tenant_id,exam_id,nama,waktu_mulai,waktu_selesai,token,status) VALUES(1,1,'Gelombang 2',?,?,'UJIAN2','selesai')", start.Add(2*time.Hour), start.Add(3*time.Hour))
	f.exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(2,1)")
	f.exec(`INSERT INTO invigilation(tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,teacher1_id,teacher2_id,teacher1_name,teacher2_name,teacher1_code,teacher2_code,state,created_by)
 SELECT tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,1,2,'Guru 1','Guru 2','G1','G2','published',9 FROM staffing_wave WHERE session_id=2`)
	var s ProctorSlot
	f.attendance(-9, 0, roomPresence, nil, 200, &s)
	f.attendance(-9, 0, roomPresence, markProctor(s, 1, "present"), 200, nil)
	var report ProctorAttendanceReport
	filter := "?start_date=2020-01-02&end_date=2020-01-02&session_ids=2,1"
	f.attendance(-9, 0, presenceReport+filter, nil, 200, &report)
	if report.Timezone != "Asia/Jayapura" || len(report.Slots) != 2 || len(report.Room) != 2 || report.Room[0].Total != 2 || report.Room[0].Present != 1 || report.Room[0].Unfilled != 1 || report.Room[1].Unfilled != 2 {
		t.Fatal(report)
	}
	f.attendance(-9, 0, presenceReport+"?end_date=2020-01-01", nil, 200, &report)
	if len(report.Slots) != 0 {
		t.Fatal(report)
	}
	f.attendance(-9, 0, presenceReport+".pdf?end_date=2020-01-01", nil, 422, nil)
	f.attendance(1, 1, presenceReport+".pdf"+filter, nil, 403, nil)
	f.attendance(-9, 0, presenceReport+".pdf"+filter, nil, 200, nil)
}
