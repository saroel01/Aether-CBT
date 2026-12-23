package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

func TestExamDocumentPrintFirst(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "admin")
	defer cleanup()
	sid := seedContentGraph(t, database, defaultTenant1Seed("paper-first"))
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := database.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sid)
	exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,1)", sid)
	exec("UPDATE exam_session SET waktu_mulai=datetime('now','+1 day'),waktu_selesai=datetime('now','+1 day','+1 hour'),status='terjadwal' WHERE id=?", sid)
	role, user, tenant, staff := "teacher", 31, 1, 7
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("role", role)
		c.Locals("user_id", user)
		c.Locals("tenant_id", tenant)
		c.Locals("room_id", 1)
		c.Locals("session_id", sid)
		c.Locals("staffing_id", staff)
		return c.Next()
	})
	exec("INSERT INTO teacher_account(id,tenant_id,username,password_hash,name,active) VALUES (31,1,'test-a','-', 'Guru Uji A',1),(32,1,'test-b','-','Guru Uji B',1)")
	exec(`INSERT INTO invigilation(id,tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,teacher1_id,teacher2_id,teacher1_name,teacher2_name,state,created_by)
 SELECT ?,tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,31,32,'Guru Uji A','Guru Uji B','published',1 FROM staffing_wave WHERE session_id=?`, staff, sid)
	app.Get("/paper", ExamDocumentReportForm)
	app.Get("/attendance", ExamDocumentAttendanceForm)
	app.Get("/list", ListExamDocuments)
	get := func(path string, code int) []byte {
		t.Helper()
		resp, err := app.Test(httptest.NewRequest("GET", path, nil), -1)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != code {
			t.Fatalf("%s status=%d want=%d: %.140s", path, resp.StatusCode, code, b)
		}
		return b
	}
	reportPath := fmt.Sprintf("/paper?room_id=1&session_id=%d", sid)
	for _, path := range []string{reportPath, fmt.Sprintf("/attendance?room_id=1&session_id=%d", sid)} {
		if !bytes.HasPrefix(get(path, 200), []byte("%PDF-")) {
			t.Fatal("expected PDF")
		}
	}
	if bytes.Contains(get("/list", 200), []byte(`"kind":"report"`)) {
		t.Fatal("print created receipt")
	}
	get(fmt.Sprintf("/paper?room_id=2&session_id=%d", sid), 403)
	user = 99
	get(reportPath, 403)
	role, tenant = "admin", 2
	get(reportPath, 404)
	tenant = 1
	get(reportPath, 200)
	// Signed source for the same wave is available once the wave ends,
	// provided the timetable and its participant list still match.
	exec("UPDATE exam_session SET status='selesai',waktu_mulai=datetime('now','-2 hours'),waktu_selesai=datetime('now','-1 hour') WHERE id=?", sid)
	s := documentScope{tenant: 1, room: 1}
	waves, err := s.waves(database, sid)
	if err != nil || len(waves) != 1 {
		t.Fatalf("wave %v, %v", waves, err)
	}
	roster, err := s.roster(database, sid)
	if err != nil || len(roster) != 1 {
		t.Fatalf("roster %v, %v", roster, err)
	}
	exec("DELETE FROM cek_login")
	present := false
	roster[0].Present = &present
	snap := documentSnapshot{documentWave: waves[0], Students: roster, AttendanceVersion: 1, Kind: "attendance", Version: 1}
	raw, _ := json.Marshal(snap)
	w, _ := json.Marshal(waves[0])
	exec("INSERT INTO signed_exam_documents(tenant_id,room_id,session_id,kind,version,attendance_version,signer,signed_at,request_id,request_hash,wave,snapshot,pdf) VALUES(1,1,?,'attendance',1,1,'Uji','2026-12-14T02:12:00Z','test','test',?,?,?)", sid, w, raw, []byte("%preserved"))
	d, err := s.paperReport(database, waves[0])
	if err != nil || !d.attendanceKnown || len(d.Students) != 1 || d.Present != 0 || d.Students[0].Present == nil || *d.Students[0].Present {
		t.Fatalf("known source should be used: %+v %v", d, err)
	}
	get(reportPath, 200)
	var original []byte
	var count int
	if err = database.QueryRow("SELECT count(*),min(pdf) FROM signed_exam_documents").Scan(&count, &original); err != nil || count != 1 || !bytes.Equal(original, []byte("%preserved")) {
		t.Fatalf("paper modified signed docs (%d) %v", count, err)
	}
	exec("UPDATE peserta SET nama_peserta='Peserta Baru' WHERE id=?", roster[0].ID)
	d, err = s.paperReport(database, waves[0])
	if err != nil || !d.attendanceKnown || d.Students[0].Name != "Peserta Baru" || *d.Students[0].Present {
		t.Fatal("a corrected name keeps the mark of the roll call")
	}
}

func TestExamDocumentAlternatingPaperColumns(t *testing.T) {
	for i := 1; i <= 53; i++ {
		got := paperSignatureColumn(i)
		if got != 4+(i-1)%2 {
			t.Fatalf("row %d in column %d", i, got)
		}
	}
	// Use the real layout with long wrapped names instead of only testing parity.
	now := time.Now()
	d := documentSnapshot{documentWave: documentWave{School: "Sekolah Contoh", Room: "Laboratorium 1", Wave: "Gelombang 1"}, paper: true, Kind: "attendance"}
	for i := 1; i <= 53; i++ {
		d.Students = append(d.Students, documentStudent{ID: i, Name: "Nama Panjang Siswa untuk Menguji Pembungkusan Dua Baris pada Kertas", Number: fmt.Sprintf("26-XI-%03d", i), Class: "XI-2"})
	}
	pdf, err := renderExamDocument(d, now, nil)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatalf("53-participant paper roster: %v", err)
	}
}
