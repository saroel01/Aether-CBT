package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

func TestExamDocumentTeacherSigning(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "teacher")
	defer cleanup()
	sid := seedContentGraph(t, database, defaultTenant1Seed("doc-teacher"))
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := database.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sid)
	exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,1)", sid)
	exec("INSERT INTO teacher_account(id,tenant_id,username,password_hash,name,active) VALUES (7,1,'test-a','-', 'Guru Uji A',1),(8,1,'test-b','-','Guru Uji B',1)")
	assign := func(id int) {
		exec(`INSERT INTO invigilation(id,tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,teacher1_id,teacher2_id,teacher1_name,teacher2_name,state,created_by)
 SELECT ?,tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,7,8,'Guru Uji A','Guru Uji B','published',1 FROM staffing_wave WHERE session_id=?`, id, sid)
	}
	assign(77)
	role, staff, user := "teacher", 77, 8
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("role", role)
		c.Locals("user_id", user)
		c.Locals("room_id", 1)
		c.Locals("session_id", sid)
		c.Locals("staffing_id", staff)
		return c.Next()
	})
	app.Get("/list", ListExamDocuments)
	app.Get("/roster", ExamDocumentRoster)
	app.Get("/paper", ExamDocumentAttendanceForm)
	app.Post("/preview", PreviewExamDocument)
	app.Post("/sign", SignExamDocument)
	app.Get("/pdf/:id", DownloadExamDocument)
	get := func(path string, code int) []byte {
		t.Helper()
		resp, err := app.Test(httptest.NewRequest("GET", path, nil), -1)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != code {
			t.Fatalf("%s status=%d want=%d: %.100s", path, resp.StatusCode, code, b)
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
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != code {
			t.Fatalf("%s status=%d want=%d: %s", path, resp.StatusCode, code, out.Error)
		}
		return out.Data
	}
	group := func() string {
		t.Helper()
		var list struct{ Data []fiber.Map }
		if err := json.Unmarshal(get("/list", 200), &list); err != nil || len(list.Data) != 1 {
			t.Fatalf("list=%+v %v", list, err)
		}
		hash, _ := list.Data[0]["staffing_hash"].(string)
		if len(hash) != 64 {
			t.Fatalf("missing staffing hash: %+v", list)
		}
		return hash
	}
	paper := fmt.Sprintf("/paper?room_id=1&session_id=%d", sid)
	if !bytes.HasPrefix(get(paper, 200), []byte("%PDF-")) {
		t.Fatal("paper form")
	}
	input := fiber.Map{"session_id": sid, "room_id": 1, "kind": "attendance", "mode": "single", "staffing_hash": group(), "attendance": []fiber.Map{{"id": 1, "present": true}}}
	ink := [][][]int{{{25, 40}, {300, 210}, {900, 55}}}
	partner := [][][]int{{{50, 200}, {500, 20}, {770, 220}}}
	preview := func() {
		delete(input, "strokes")
		delete(input, "partner_strokes")
		delete(input, "preview_hash")
		delete(input, "request_id")
		input["preview_hash"] = post("/preview", input, 200)["preview_hash"]
		input["strokes"] = ink
		input["request_id"] = uuid.NewString()
	}
	input["signer"] = "Guru Uji A"
	post("/preview", input, 400)
	delete(input, "signer")
	preview()
	exec("UPDATE invigilation SET state='replaced' WHERE id=77")
	assign(78)
	staff = 78
	post("/sign", input, 409)
	input["staffing_hash"] = group()
	preview()
	input["strokes"] = nil
	post("/sign", input, 400)
	input["strokes"] = ink
	receipt := post("/sign", input, 200)
	if receipt["id"] != post("/sign", input, 200)["id"] || receipt["signer"] != "Guru Uji B" {
		t.Fatalf("wrong actor or duplicate: %+v", receipt)
	}
	path := fmt.Sprintf("/pdf/%.0f", receipt["id"])
	pdf := get(path, 200)
	role = "supervisor"
	user = 1
	post("/preview", fiber.Map{"session_id": sid, "room_id": 1, "kind": "attendance", "base_version": 1, "signer": "Other", "attendance": input["attendance"]}, 403)
	get(path, 403)
	role = "teacher"
	user = 7
	input = fiber.Map{"session_id": sid, "room_id": 1, "kind": "report", "mode": "both", "staffing_hash": group(), "no_incident": true}
	post("/preview", input, 409)
	exec("UPDATE exam_session SET status='selesai' WHERE id=?", sid)
	input["mode"] = "single"
	input["signer"] = "Guru Uji B"
	post("/preview", input, 400)
	delete(input, "signer")
	preview()
	input["signer"] = "Guru Uji B"
	post("/sign", input, 400)
	delete(input, "signer")
	input["mode"] = "both"
	preview()
	post("/sign", input, 400)
	input["partner_strokes"] = ink
	post("/sign", input, 400)
	input["partner_strokes"] = partner
	receipt = post("/sign", input, 200)
	if receipt["submitted_by"] != "Guru Uji A" || receipt["id"] != post("/sign", input, 200)["id"] {
		t.Fatal("duplicate")
	}
	var actor, assignment int
	var snap []byte
	if err := database.QueryRow("SELECT submitter_teacher_id,staffing_id,snapshot FROM signed_exam_documents WHERE id=?", receipt["id"]).Scan(&actor, &assignment, &snap); err != nil || actor != 7 || assignment != 78 || bytes.Count(snap, []byte(`"signed":true`)) != 2 || bytes.Contains(snap, []byte("strokes")) {
		t.Fatalf("snapshot %s %v", snap, err)
	}
	input["mode"] = "single"
	input["base_version"] = 1
	user = 8
	input["staffing_hash"] = group()
	preview()
	if post("/sign", input, 200)["signer"] != "Guru Uji B" {
		t.Fatal("slot 2 single signature")
	}
	exec("UPDATE exam_session SET waktu_mulai=datetime('now','+1 day'),waktu_selesai=datetime('now','+2 days'),status='terjadwal' WHERE id=?", sid)
	get(paper, 403)
	role = "supervisor"
	user = 1
	get(paper, 403)
	role = "teacher"
	user = 8
	exec("UPDATE invigilation SET state='replaced' WHERE id=78")
	assign(79)
	staff = 79
	get(paper, 200)
	get(fmt.Sprintf("/roster?room_id=1&session_id=%d", sid), 404)
	exec("UPDATE invigilation SET state='replaced' WHERE id=79")
	get(path, 403)
	role = "admin"
	if !bytes.Equal(pdf, get(path, 200)) {
		t.Fatal("archived PDF changed")
	}
}
