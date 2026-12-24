package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// One supervisor is enough for a room, from the first proposal to the signed report.
func TestSingleSupervisorWholeProcedure(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "admin")
	defer cleanup()
	sid := seedContentGraph(t, database, defaultTenant1Seed("solo"))
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := database.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sid)
	exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,1)", sid)
	exec("INSERT INTO teacher_account(id,tenant_id,username,password_hash,name,code,active) VALUES (7,1,'solo','-','Guru Tunggal','GT',1)")

	role, user, assignment := "admin", 1, 0
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("role", role)
		c.Locals("user_id", user)
		if assignment > 0 {
			c.Locals("staffing_id", assignment)
			c.Locals("room_id", 1)
			c.Locals("session_id", sid)
		}
		return c.Next()
	})
	pass := func(c *fiber.Ctx) error { return c.Next() }
	RegisterStaffingRoutes(app, pass)
	RegisterSchoolRoutes(app, pass)
	app.Get("/roster", ExamDocumentRoster)
	app.Post("/preview", PreviewExamDocument)
	app.Post("/sign", SignExamDocument)
	app.Get("/documents", ListExamDocuments)
	call := func(method, path string, body any, status int) string {
		t.Helper()
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != status {
			t.Fatalf("%s %s: %d want %d: %.300s", method, path, resp.StatusCode, status, raw)
		}
		return string(raw)
	}

	var proposal struct{ Data suggestStaffingResponse }
	suggest := func(perRoom, status int) {
		t.Helper()
		raw := call("POST", "/admin/staffing/suggest", fiber.Map{"session_id": sid, "supervisors_per_room": perRoom}, status)
		proposal.Data = suggestStaffingResponse{}
		if status == 200 && json.Unmarshal([]byte(raw), &proposal) != nil {
			t.Fatal(raw)
		}
	}
	suggest(3, 400)
	if suggest(2, 200); proposal.Data.Summary.RoomsProposed != 0 {
		t.Fatalf("one teacher cannot fill two seats: %+v", proposal.Data)
	}
	if suggest(1, 200); proposal.Data.Summary.RoomsProposed != 1 || proposal.Data.Rooms[0].Teacher1ID != 7 || proposal.Data.Rooms[0].Teacher2ID != 0 {
		t.Fatalf("one seat: %+v", proposal.Data)
	}

	publish := func(first, second, status int) string {
		t.Helper()
		return call("PUT", "/admin/staffing", fiber.Map{"session_id": sid, "publish": true, "rooms": []fiber.Map{{"room_id": 1, "teacher1_id": first, "teacher2_id": second}}}, status)
	}
	if raw := publish(0, 0, 400); !strings.Contains(raw, "Pilih pengawas untuk") {
		t.Fatal(raw)
	}
	publish(0, 7, 200) // Chosen in the second box; the seat does not matter.
	var second any
	if err := database.QueryRow("SELECT id,teacher2_id FROM invigilation WHERE state='published' AND teacher1_id=7").Scan(&assignment, &second); err != nil || second != nil {
		t.Fatalf("lone supervisor: %v %v", second, err)
	}
	published := assignment
	assignment = 0
	if raw := call("GET", "/admin/supervisor-schedule", nil, 200); !strings.Contains(raw, "Guru Tunggal") {
		t.Fatal(raw)
	}

	role, user, assignment = "teacher", 7, published
	scope := documentScope{tenant: 1, room: 1, session: sid, teacher: 7, staffing: published}
	waves, err := scope.waves(database, sid)
	if err != nil || len(waves) != 1 || len(waves[0].Supervisors) != 1 {
		t.Fatalf("%v %+v", err, waves)
	}
	doc := fiber.Map{"session_id": sid, "room_id": 1, "kind": "attendance", "mode": "both", "staffing_hash": waves[0].StaffingHash,
		"base_version": 0, "attendance": []fiber.Map{{"id": 1, "present": true}}}
	call("POST", "/preview", doc, 400)
	doc["mode"] = "single"
	var preview struct {
		Data struct {
			Hash string `json:"preview_hash"`
		}
	}
	if raw := call("POST", "/preview", doc, 200); json.Unmarshal([]byte(raw), &preview) != nil || preview.Data.Hash == "" {
		t.Fatal(raw)
	}
	doc["preview_hash"], doc["request_id"] = preview.Data.Hash, uuid.NewString()
	doc["strokes"] = [][][]int{{{100, 100}, {350, 200}, {200, 100}, {490, 230}}}
	call("POST", "/sign", doc, 200)
	req := httptest.NewRequest("GET", fmt.Sprintf("/supervisor/proctor-attendance?session_id=%d", sid), nil)
	req.Header.Set("X-Staffing-ID", strconv.Itoa(published))
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var slot struct{ Data ProctorSlot }
	if json.NewDecoder(resp.Body).Decode(&slot) != nil || len(slot.Data.Rows) != 1 || slot.Data.Rows[0].Name != "Guru Tunggal" {
		t.Fatalf("attendance: %d %+v", resp.StatusCode, slot)
	}
	if raw := call("GET", "/documents", nil, 200); strings.Contains(raw, `"unsigned":[{`) || strings.Contains(raw, `"unsigned":["`) {
		t.Fatalf("nobody else has to sign: %s", raw)
	}
}

func TestScheduleFileWithSingleSupervisor(t *testing.T) {
	rows := scheduleFixture(3, 1, time.Date(2026, 12, 15, 8, 0, 0, 0, time.UTC))
	for i := range rows {
		rows[i].Second, rows[i].SecondCode, rows[i].SecondID = "", "", 0
	}
	p := schoolProfile{schoolIdentity: schoolIdentity{Name: "SMA Simulasi"}, Logo: schoolImage(t, 72)}
	file, err := renderSchoolSchedule(p, rows, map[int]schoolPiket{}, false)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(extractPDF(t, file))
	if err != nil {
		t.Fatal(err)
	}
	if text := string(raw); !strings.Contains(text, rows[0].FirstCode) || strings.Contains(text, "?") {
		t.Fatal(text)
	}
}
