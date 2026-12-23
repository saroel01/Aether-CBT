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
	"github.com/google/uuid"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

// The report follows the exam: it opens halfway, takes attendance from the logins, and lets
// the second supervisor sign later from their own account.
func TestExamReportFollowsTheExam(t *testing.T) {
	app, _, db, cleanup := newAdminTestApp(t, "teacher")
	defer cleanup()
	sid := seedContentGraph(t, db, defaultTenant1Seed("report"))
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sid)
	exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,1)", sid)
	exec("UPDATE exam_session SET waktu_mulai=?,waktu_selesai=?,durasi_menit=60,status='aktif' WHERE id=?", now.Add(-time.Hour), now.Add(3*time.Hour), sid)
	exec("DELETE FROM cek_login")
	testutil.SeedPeserta(t, db, 2, 1, 1, 1, "002", "Dewi")
	publishTestDuty(t, db, sid)
	user, role := 7, "teacher"
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("user_id", user)
		c.Locals("role", role)
		c.Locals("tenant_id", 1)
		c.Locals("room_id", 1)
		c.Locals("session_id", sid)
		c.Locals("staffing_id", 77)
		return c.Next()
	})
	app.Post("/preview", PreviewExamDocument)
	app.Post("/sign", SignExamDocument)
	app.Get("/list", ListExamDocuments)
	app.Get("/roster", ExamDocumentRoster)
	app.Get("/pdf/:id", DownloadExamDocument)
	get := func(path string) []byte {
		t.Helper()
		resp, err := app.Test(httptest.NewRequest("GET", path, nil), -1)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d %.200s", path, resp.StatusCode, b)
		}
		return b
	}
	post := func(path string, body fiber.Map, code int) fiber.Map {
		t.Helper()
		b, _ := json.Marshal(body)
		resp := doJSON(t, app, "POST", path, bytes.NewReader(b))
		defer resp.Body.Close()
		var out struct {
			Data  fiber.Map
			Error string
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		if resp.StatusCode != code {
			t.Fatalf("%s: %d want %d: %s", path, resp.StatusCode, code, out.Error)
		}
		return out.Data
	}
	list := func() documentGroup {
		t.Helper()
		var out struct{ Data []documentGroup }
		if err := json.Unmarshal(get("/list"), &out); err != nil || len(out.Data) != 1 || out.Data[0].Report == nil {
			t.Fatalf("list %+v %v", out, err)
		}
		return out.Data[0]
	}
	login := func(student int, at time.Time) {
		t.Helper()
		exec("DELETE FROM cek_login WHERE peserta_id=?", student)
		exec(`INSERT INTO cek_login(tenant_id,peserta_id,ruang_id,mapel_id,session_id,attempt_token,login_time)
 SELECT 1,?,1,mapel_id,?,?,? FROM exam WHERE id=(SELECT exam_id FROM exam_session WHERE id=?)`, student, sid, uuid.NewString(), at, sid)
	}
	ink := [][][]int{{{25, 40}, {300, 210}, {900, 55}}}
	report := func(mode string, base int) fiber.Map {
		return fiber.Map{"session_id": sid, "room_id": 1, "kind": "report", "mode": mode, "staffing_hash": list().StaffingHash, "base_version": base}
	}
	sign := func(in fiber.Map, mark string, value any) fiber.Map {
		t.Helper()
		in["preview_hash"] = post("/preview", in, 200)["preview_hash"]
		in["request_id"] = uuid.NewString()
		in[mark] = value
		return post("/sign", in, 200)
	}

	first := report("single", 0)
	first["no_incident"] = true
	if g := list(); g.Report.Open || g.Report.OpensAt != nil || g.Report.Registered != 2 || g.Report.Present != 0 {
		t.Fatalf("nobody started: %+v", g.Report)
	}
	post("/preview", first, 409)
	login(1, now.Add(-20*time.Minute))
	if g := list(); g.Report.Open || g.Report.OpensAt == nil || g.Report.OpensAt.Sub(now).Round(time.Minute) != 10*time.Minute || g.Report.Present != 1 {
		t.Fatalf("a third of the time: %+v", g.Report)
	}
	post("/preview", first, 409)
	// Everybody handed in: no need to wait for half the time.
	a := documentScope{tenant: 1, room: 1}
	waves, _ := a.waves(db, sid)
	early := roomAttendance{Students: []documentStudent{{ID: 1}}}
	early.opening(waves[0], waveActivity{first: map[int]time.Time{1: now.Add(-time.Minute)}, finished: map[int]bool{1: true}, minutes: 60}, now)
	if !early.Open {
		t.Fatal("all finished must open the report")
	}

	login(1, now.Add(-31*time.Minute))
	if !list().Report.Open {
		t.Fatal("half the time must open the report")
	}
	typed := func(text string, style int) fiber.Map { return fiber.Map{"text": text, "style": style} }
	bad := report("single", 0)
	bad["no_incident"] = true
	bad["preview_hash"] = post("/preview", bad, 200)["preview_hash"]
	bad["request_id"] = uuid.NewString()
	for _, v := range []fiber.Map{typed("A", 1), typed("Teacher A", 9), typed("漢字漢字", 1), typed(" Teacher A", 1)} {
		bad["typed"] = v
		post("/sign", bad, 400)
	}
	bad["typed"], bad["strokes"] = typed("Teacher A", 1), ink
	post("/sign", bad, 400) // one signature, not two
	receipt := sign(first, "typed", typed("Teacher A", 2))
	if receipt["signer"] != "Teacher A" || receipt["attendance_version"] != float64(0) {
		t.Fatalf("receipt %+v", receipt)
	}
	signedPDF := get(fmt.Sprintf("/pdf/%.0f", receipt["id"]))
	emptyPDF := get(fmt.Sprintf("/pdf/%.0f?signature=none", receipt["id"]))
	if !bytes.HasPrefix(emptyPDF, []byte("%PDF-")) || len(emptyPDF) >= len(signedPDF) {
		t.Fatalf("the print without signature must not carry the mark (%d, %d)", len(emptyPDF), len(signedPDF))
	}
	var raw []byte
	if err := db.QueryRow("SELECT snapshot FROM signed_exam_documents WHERE id=?", receipt["id"]).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var d documentSnapshot
	if err := json.Unmarshal(raw, &d); err != nil || d.Present != 1 || len(d.Students) != 2 {
		t.Fatalf("attendance must come from the exam: %+v %v", d, err)
	}
	if g := list(); g.ReportStale || g.Report.CanCosign || len(g.Report.Unsigned) != 1 || !g.Report.NoIncident {
		t.Fatalf("first supervisor: %+v", g)
	}

	post("/preview", report("cosign", 1), 409) // the one who signed already
	user = 8
	if !list().Report.CanCosign {
		t.Fatal("the second supervisor may sign later")
	}
	receipt = sign(report("cosign", 1), "strokes", ink)
	if receipt["signer"] != "Teacher A dan Teacher B" || receipt["version"] != float64(2) {
		t.Fatalf("cosigned %+v", receipt)
	}
	var marks, accounts int
	if err := db.QueryRow("SELECT count(*),count(DISTINCT account_id) FROM signed_document_ink WHERE document_id=?", receipt["id"]).Scan(&marks, &accounts); err != nil || marks != 2 || accounts != 2 {
		t.Fatalf("marks %d by %d accounts: %v", marks, accounts, err)
	}
	if g := list(); g.ReportStale || g.Report.CanCosign || len(g.Report.Unsigned) != 0 || len(g.History) != 2 {
		t.Fatalf("both signed: %+v", g)
	}

	// A late student makes the report out of date, and nobody can add a name to the old one.
	login(2, time.Now().UTC())
	if g := list(); !g.ReportStale || g.Report.Present != 2 {
		t.Fatalf("late student: %+v", g)
	}
	second := report("single", 2)
	second["notes"] = "Dewi datang terlambat."
	sign(second, "strokes", ink)
	user = 7
	if g := list(); g.ReportStale || !g.Report.CanCosign || g.Report.Notes != "Dewi datang terlambat." {
		t.Fatalf("updated report: %+v", g)
	}
	// Cleaning up login records later says nothing about who attended.
	exec("DELETE FROM cek_login WHERE session_id=?", sid)
	if list().ReportStale {
		t.Fatal("missing login records must not question a signed report")
	}
	role = "admin"
	get(fmt.Sprintf("/pdf/%.0f?signature=none", receipt["id"]))
}
