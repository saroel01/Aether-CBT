package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/api/middleware"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

func TestHandoffCancelOnlyUnassignedPreparation(t *testing.T) {
	before := db.DB
	conn, cleanup := testutil.NewMigratedDB(t)
	db.DB = conn
	t.Cleanup(func() { db.DB = before; cleanup() })
	peer, id := strings.Repeat("f", 64), strings.Repeat("1", 32)
	for _, q := range []string{
		"INSERT INTO exam_handoff_peer(tenant_id,id,name,public_key,paired_by) VALUES(1,'" + peer + "','Lab','test',1)",
		"INSERT INTO mapel(id,tenant_id,nama_mapel) VALUES(1,1,'Kimia')",
		"INSERT INTO exam(id,tenant_id,mapel_id) VALUES(1,1,1)",
		"INSERT INTO exam_session(id,tenant_id,exam_id,nama,waktu_mulai,waktu_selesai,token,status) VALUES(1,1,1,'Pagi','2030-01-01T01:00:00Z','2030-01-01T03:00:00Z','ABCDEF','terjadwal')",
		"INSERT INTO exam_handoff(id,tenant_id,session_id,peer_id,direction,state,snapshot_digest) VALUES('" + id + "',1,1,'" + peer + "','source','prepared','" + peer + "')",
	} {
		if _, err := conn.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	post := func(role string, tenant int, key string, expected int) {
		t.Helper()
		app := fiber.New()
		app.Use(func(c *fiber.Ctx) error {
			c.Locals("role", role)
			c.Locals("user_id", 1)
			c.Locals("tenant_id", tenant)
			return c.Next()
		})
		RegisterHandoffRoutes(app, middleware.RequireRoles("admin", "superadmin"), true, service.HandoffCoordinator{DB: conn})
		body, _ := json.Marshal(fiber.Map{"peer_id": peer, "transfer_id": key})
		req := httptest.NewRequest("POST", "/admin/handoff/sessions/1/abandon", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != expected {
			t.Fatalf("expected %d got %d", expected, res.StatusCode)
		}
	}
	post("teacher", 1, id, 403)
	post("admin", 2, id, 409)
	post("admin", 1, strings.Repeat("2", 32), 409)
	post("admin", 1, id, 200)
	var state string
	if err := conn.QueryRow("SELECT state FROM exam_handoff WHERE id=?", id).Scan(&state); err != nil || state != "abandoned" {
		t.Fatal("preparation did not release")
	}
	if _, err := conn.Exec("UPDATE exam_handoff SET state='assigned' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	post("admin", 1, id, 409)
	if err := conn.QueryRow("SELECT state FROM exam_handoff WHERE id=?", id).Scan(&state); err != nil || state != "assigned" {
		t.Fatal("authority was reclaimed")
	}
}

func TestHandoffMultipartScope(t *testing.T) {
	for _, tc := range []struct {
		kind, sid string
		duplicate bool
		want      int
	}{
		{"exam", "", false, 200}, {"activation", "12", false, 200}, {"results", "12", false, 200}, {"acknowledgement", "12", false, 200},
		{"exam", "12", false, 400}, {"activation", "", false, 400}, {"results", "1", true, 400}, {"bad", "1", false, 400},
	} {
		app := fiber.New(fiber.Config{StreamRequestBody: true, DisablePreParseMultipartForm: true, BodyLimit: 4 << 20})
		app.Post("/", func(c *fiber.Ctx) error {
			upload, err := readHandoffUpload(c)
			if err != nil {
				return c.SendStatus(400)
			}
			if len(upload.wire) != (5<<20) || upload.kind != tc.kind {
				t.Error("payload mismatch")
			}
			return c.SendStatus(200)
		})
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		_ = w.WriteField("peer_id", strings.Repeat("a", 64))
		_ = w.WriteField("kind", tc.kind)
		if tc.sid != "" {
			_ = w.WriteField("session_id", tc.sid)
		}
		if tc.duplicate {
			_ = w.WriteField("peer_id", strings.Repeat("b", 64))
		}
		f, _ := w.CreateFormFile("file", "test.aether")
		_, _ = io.Copy(f, bytes.NewReader(make([]byte, 5<<20)))
		_ = w.Close()
		req := httptest.NewRequest("POST", "/", &body)
		req.Header.Set("Content-Type", w.FormDataContentType())
		res, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tc.want {
			t.Errorf("kind %s session %s: expected %d got %d", tc.kind, tc.sid, tc.want, res.StatusCode)
		}
	}
}
