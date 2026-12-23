package handlers

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

// Publish real teacher assignments; account and room IDs intentionally differ.
func publishTestDuty(t *testing.T, d *sql.DB, sid int) string {
	t.Helper()
	for _, q := range []string{
		"INSERT INTO teacher_account(id,tenant_id,username,password_hash,name) VALUES(7,1,'test-a','-','Teacher A'),(8,1,'test-b','-','Teacher B')",
		`INSERT INTO invigilation(id,tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,teacher1_id,teacher2_id,teacher1_name,teacher2_name,state,created_by)
 SELECT 77,tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,7,8,'Teacher A','Teacher B','published',1 FROM staffing_wave WHERE room_id=1`,
	} {
		if _, err := d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	scope := documentScope{tenant: 1, room: 1, session: sid, teacher: 7, staffing: 77}
	waves, err := scope.waves(d, sid)
	if err != nil || len(waves) != 1 {
		t.Fatalf("duty: %v / %v", waves, err)
	}
	return waves[0].StaffingHash
}

func TestExamDocuments(t *testing.T) {
	app, _, db, cleanup := newAdminTestApp(t, "teacher")
	defer cleanup()
	sid := seedContentGraph(t, db, defaultTenant1Seed("doc-seed"))
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sid)
	exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,1)", sid)
	testutil.SeedRuang(t, db, 2, 1, "B")
	testutil.SeedPeserta(t, db, 2, 1, 1, 2, "002", "Other room")
	testutil.SeedKelas(t, db, 2, 1, "X")
	testutil.SeedPeserta(t, db, 3, 1, 2, 1, "003", "Other class")
	testutil.SeedPeserta(t, db, 4, 1, 1, 1, "004", "Dewi")
	hash := publishTestDuty(t, db, sid)
	role, room, tenant := "teacher", 1, 1
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("role", role)
		c.Locals("user_id", 7)
		c.Locals("room_id", room)
		c.Locals("session_id", sid)
		c.Locals("staffing_id", 77)
		c.Locals("tenant_id", tenant)
		return c.Next()
	})
	app.Post("/preview", PreviewExamDocument)
	app.Post("/sign", SignExamDocument)
	app.Get("/pdf/:id", DownloadExamDocument)
	app.Get("/list", ListExamDocuments)
	app.Get("/roster", ExamDocumentRoster)
	get := func(path string, status int) []byte {
		t.Helper()
		resp, err := app.Test(httptest.NewRequest("GET", path, nil), -1)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != status {
			t.Fatalf("%s got %d, want %d: %.150s", path, resp.StatusCode, status, b)
		}
		return b
	}
	post := func(path string, body fiber.Map, status int) fiber.Map {
		t.Helper()
		b, _ := json.Marshal(body)
		r := doJSON(t, app, "POST", path, bytes.NewReader(b))
		defer r.Body.Close()
		var out struct {
			Data  fiber.Map
			Error string
		}
		if err := json.NewDecoder(r.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		if r.StatusCode != status {
			t.Fatalf("%s got %d want %d: %s", path, r.StatusCode, status, out.Error)
		}
		return out.Data
	}
	rosterPath := fmt.Sprintf("/roster?session_id=%d&room_id=1", sid)
	roster := string(get(rosterPath, 200))
	if !strings.Contains(roster, "Dewi") || strings.Contains(roster, "Other") {
		t.Fatal(roster)
	}
	a := fiber.Map{"session_id": sid, "room_id": 1, "kind": "attendance", "mode": "single", "staffing_hash": hash, "base_version": 0}
	post("/preview", a, 400)
	a["attendance"] = []fiber.Map{{"id": 1, "present": true}, {"id": 4, "present": false}}
	sign := func(q fiber.Map) {
		t.Helper()
		delete(q, "request_id")
		delete(q, "strokes")
		delete(q, "preview_hash")
		q["preview_hash"] = post("/preview", q, 200)["preview_hash"]
		q["request_id"] = uuid.NewString()
		q["strokes"] = [][][]int{{{100, 100}, {350, 200}, {200, 100}, {490, 230}}}
	}
	sign(a)
	exec("UPDATE peserta SET nama_peserta='Dewi Sari' WHERE id=4")
	post("/sign", a, 409)
	sign(a)
	strokes := a["strokes"]
	a["strokes"] = nil
	post("/sign", a, 400)
	a["strokes"] = strokes
	role = "admin"
	post("/sign", a, 403)
	role = "teacher"
	room = 2
	post("/sign", a, 403)
	room = 1
	receipt := post("/sign", a, 200)
	if receipt["id"] != post("/sign", a, 200)["id"] {
		t.Fatal("duplicate delivery")
	}
	readCorrection := func(version int) (students []documentStudent, added, removed int) {
		t.Helper()
		body := get(fmt.Sprintf("%s&base_version=%d", rosterPath, version), 200)
		var out struct {
			Data struct {
				Students    []documentStudent `json:"students"`
				NeedsReview int               `json:"needs_review"`
				Removed     int               `json:"removed"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatal(err)
		}
		return out.Data.Students, out.Data.NeedsReview, out.Data.Removed
	}
	students, added, removed := readCorrection(1)
	marked := map[int]bool{}
	for _, s := range students {
		if s.Present != nil {
			marked[s.ID] = *s.Present
		}
	}
	if len(marked) != 2 || !marked[1] || marked[4] || added != 0 || removed != 0 {
		t.Fatalf("previous decisions were not carried forward: %+v", marked)
	}
	exec("UPDATE peserta SET nama_peserta='Nama berubah' WHERE id=4")
	students, added, removed = readCorrection(1)
	for _, s := range students {
		if s.ID == 4 && s.Present != nil && *s.Present {
			t.Fatal("changed identity must be reviewed")
		}
	}
	if added != 1 || removed != 0 {
		t.Fatalf("changed roster counts: %d, %d", added, removed)
	}
	exec("UPDATE peserta SET nama_peserta='Dewi Sari' WHERE id=4")
	get(rosterPath+"&base_version=0", 409)
	path := fmt.Sprintf("/pdf/%.0f", receipt["id"])
	pdf := get(path, 200)
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatal("missing PDF")
	}
	a["request_id"] = uuid.NewString()
	post("/sign", a, 409)
	room = 2
	get(path, 403)
	room = 1
	tenant = 2
	get(path, 403)
	tenant = 1
	role = "student"
	get(path, 403)
	get("/list", 403)
	role = "teacher"
	post("/preview", fiber.Map{"session_id": sid, "room_id": 1, "kind": "report", "mode": "single", "staffing_hash": hash, "no_incident": true}, 409)
	exec("UPDATE exam_session SET status='selesai' WHERE id=?", sid)
	r := fiber.Map{"session_id": sid, "room_id": 1, "kind": "report", "mode": "single", "staffing_hash": hash, "base_version": 0}
	post("/preview", r, 400)
	r["notes"] = "Peserta tidak hadir karena sakit."
	sign(r)
	post("/sign", r, 200)
	r["base_version"] = 1
	sign(r)
	a["base_version"] = 1
	a["attendance"] = []fiber.Map{{"id": 1, "present": false}, {"id": 4, "present": false}}
	sign(a)
	post("/sign", a, 200)
	post("/sign", r, 409)
	if !bytes.Contains(get("/list", 200), []byte(`"report_stale":true`)) {
		t.Fatal("report needs review")
	}
	exec("UPDATE exam_session SET status='dibatalkan' WHERE id=?", sid)
	get(rosterPath, 403)
	role = "admin"
	if !bytes.Equal(get(path, 200), pdf) || !bytes.Contains(get("/list", 200), []byte(`"archived":true`)) {
		t.Fatal("archive lost")
	}
}

// Simulate two tabs on one assigned teacher account. Both saw the same base version; only a
// request with the same delivery key may obtain an existing acknowledgement.
func TestExamDocumentConcurrentDelivery(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "teacher")
	defer cleanup()
	sid := seedContentGraph(t, database, defaultTenant1Seed("doc-concurrent"))
	if _, err := database.Exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sid); err != nil {
		t.Fatal(err)
	}
	hash := publishTestDuty(t, database, sid)
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("user_id", 7)
		c.Locals("room_id", 1)
		c.Locals("session_id", sid)
		c.Locals("staffing_id", 77)
		return c.Next()
	})
	app.Post("/sign", SignExamDocument)
	app.Post("/preview", PreviewExamDocument)
	makeBody := func(base int, key string) []byte {
		t.Helper()
		q := fiber.Map{"session_id": sid, "room_id": 1, "kind": "attendance", "mode": "single", "staffing_hash": hash, "base_version": base, "attendance": []fiber.Map{{"id": 1, "present": true}}}
		b, _ := json.Marshal(q)
		resp := doJSON(t, app, "POST", "/preview", bytes.NewReader(b))
		defer resp.Body.Close()
		var out struct {
			Data struct {
				Hash string `json:"preview_hash"`
			}
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Data.Hash == "" {
			t.Fatalf("preview status %d: %v", resp.StatusCode, err)
		}
		q["preview_hash"] = out.Data.Hash
		q["request_id"] = key
		q["strokes"] = [][][]int{{{102, 45}, {163, 238}, {200, 133}}}
		b, _ = json.Marshal(q)
		return b
	}
	race := func(a, b []byte) map[int]int {
		t.Helper()
		start := make(chan struct{})
		results := make(chan int, 2)
		for _, body := range [][]byte{a, b} {
			go func() {
				req := httptest.NewRequest("POST", "/sign", bytes.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				<-start
				r, err := app.Test(req, -1)
				if err != nil {
					results <- 0
					return
				}
				r.Body.Close()
				results <- r.StatusCode
			}()
		}
		close(start)
		responses := map[int]int{}
		responses[<-results]++
		responses[<-results]++
		return responses
	}
	first := makeBody(0, uuid.NewString())
	if got := race(first, first); got[200] != 2 {
		t.Fatalf("same request: %v", got)
	}
	if got := race(makeBody(1, uuid.NewString()), makeBody(1, uuid.NewString())); got[200] != 1 || got[409] != 1 {
		t.Fatalf("competing corrections: %v", got)
	}
	var n int
	if err := database.QueryRow("SELECT COUNT(*) FROM signed_exam_documents").Scan(&n); err != nil || n != 2 {
		t.Fatalf("rows=%d: %v", n, err)
	}
}

func TestExamDocumentWaveAndUnassigned(t *testing.T) {
	_, _, database, cleanup := newAdminTestApp(t, "teacher")
	defer cleanup()
	sid := seedContentGraph(t, database, defaultTenant1Seed("doc-scope"))
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := database.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sid)
	exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,1)", sid)
	exec("UPDATE peserta SET ruang_id=NULL WHERE id=1")
	scope := documentScope{tenant: 1, room: 1}
	if roster, err := scope.roster(database, sid); err != nil || len(roster) != 1 {
		t.Fatalf("single room: %v %v", roster, err)
	}
	testutil.SeedRuang(t, database, 2, 1, "Second")
	exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,2)", sid)
	if roster, err := scope.roster(database, sid); err != nil || len(roster) != 0 {
		t.Fatalf("ambiguous room: %v %v", roster, err)
	}
	if waves, err := scope.waves(database, sid); err != nil || len(waves) != 1 || !waves[0].Empty || waves[0].Unassigned != 1 {
		t.Fatalf("empty room: %v %v", waves, err)
	}
	exec("UPDATE exam_session SET waktu_mulai=datetime('now','+1 day'),waktu_selesai=datetime('now','+2 day') WHERE id=?", sid)
	if waves, err := scope.waves(database, sid); err != nil || len(waves) != 0 {
		t.Fatalf("future wave: %v %v", waves, err)
	}
	exec("UPDATE exam_session SET status='terjadwal', waktu_mulai=datetime('now','-2 day'),waktu_selesai=datetime('now','-1 day') WHERE id=?", sid)
	if waves, err := scope.waves(database, sid); err != nil || len(waves) != 1 || !waves[0].Ended {
		t.Fatalf("elapsed wave: %v %v", waves, err)
	}
}
