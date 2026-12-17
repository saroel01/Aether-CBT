package handlers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/api/middleware"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/handoff"
	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

func TestHandoffIdentityPairing(t *testing.T) {
	before := db.DB
	conn, cleanup := testutil.NewMigratedDB(t)
	db.DB = conn
	t.Cleanup(func() { db.DB = before; cleanup() })
	if _, err := conn.Exec("INSERT INTO tenants(id,name,slug) VALUES(2,'Lain','lain')"); err != nil {
		t.Fatal(err)
	}
	call := func(ready bool, tenant int, role, payload string, expected int) string {
		t.Helper()
		app := fiber.New()
		app.Use(func(c *fiber.Ctx) error {
			c.Locals("tenant_id", tenant)
			c.Locals("role", role)
			c.Locals("user_id", 7)
			return c.Next()
		})
		RegisterHandoffRoutes(app, middleware.RequireRoles("admin", "superadmin"), ready, service.HandoffCoordinator{DB: conn})
		method, path := "GET", "/admin/handoff/identity"
		if payload != "" {
			method, path = "POST", "/admin/handoff/peers"
		}
		req := httptest.NewRequest(method, path, strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != expected {
			t.Fatalf("%s expected %d, got %d: %s, err %v", path, expected, resp.StatusCode, body, err)
		}
		if expected == 200 && !strings.Contains(resp.Header.Get("Cache-Control"), "no-store") {
			t.Fatal("cacheable identity")
		}
		return string(body)
	}
	for _, role := range []string{"teacher", "supervisor", "student"} {
		call(true, 1, role, "", 403)
		call(true, 1, role, "{}", 403)
	}
	if !strings.Contains(call(false, 1, "admin", "", 200), `"ready":false`) {
		t.Fatal("inactive capability")
	}
	call(false, 1, "admin", "{}", 503)
	var count int
	if err := conn.QueryRow("SELECT COUNT(*) FROM exam_handoff_identity").Scan(&count); err != nil || count != 0 {
		t.Fatal("disabled flow persisted private keys")
	}
	get := func(tenant int) handoffCard {
		t.Helper()
		raw := call(true, tenant, "admin", "", 200)
		var response struct {
			Data struct{ Identity handoffCard }
		}
		if err := json.Unmarshal([]byte(raw), &response); err != nil {
			t.Fatal(err)
		}
		card := response.Data.Identity
		id, err := handoff.Fingerprint(card.Identity)
		if err != nil || id != card.ID {
			t.Fatal("invalid public key")
		}
		var secret []byte
		if err := conn.QueryRow("SELECT secret FROM exam_handoff_identity WHERE tenant_id=?", tenant).Scan(&secret); err != nil || len(secret) == 0 || strings.Contains(raw, base64.StdEncoding.EncodeToString(secret)) {
			t.Fatal("missing or leaked server key")
		}
		return card
	}
	here, peer := get(1), get(2)
	if here.ID == peer.ID || get(1) != here {
		t.Fatal("tenant or persistence mismatch")
	}
	pair := func(card handoffCard) string {
		b, err := json.Marshal(card)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	here.Name = "VPS"
	peer.Name = "Lab A"
	for _, bad := range []string{pair(here), strings.Replace(pair(peer), peer.ID, here.ID, 1), strings.Replace(pair(peer), peer.Identity, "broken", 1), strings.Replace(pair(peer), "Lab A", " ", 1)} {
		call(true, 1, "admin", bad, 400)
	}
	call(true, 1, "superadmin", pair(peer), 200)
	call(true, 1, "admin", pair(peer), 200)
	if !strings.Contains(call(true, 1, "admin", "", 200), "Lab A") || strings.Contains(call(true, 2, "admin", "", 200), "Lab A") {
		t.Fatal("peer scope")
	}
	if _, pub, err := service.HandoffKeys(context.Background(), conn, 1, peer.ID); err != nil || pub != peer.Identity {
		t.Fatal("pinned peer not found")
	}
	if _, _, err := service.HandoffKeys(context.Background(), conn, 2, here.ID); err == nil {
		t.Fatal("untrusted reciprocal peer")
	}
	peer.Name = "Lab B"
	call(true, 1, "admin", pair(peer), 409)
	if _, err := conn.Exec("UPDATE exam_handoff_peer SET public_key=? WHERE tenant_id=1", here.Identity); err != nil {
		t.Fatal(err)
	}
	if _, _, err := service.HandoffKeys(context.Background(), conn, 1, peer.ID); err == nil {
		t.Fatal("corrupt peer pin accepted")
	}
	if _, err := conn.Exec("DELETE FROM exam_handoff_identity WHERE tenant_id=1"); err != nil {
		t.Fatal(err)
	}
	call(true, 1, "admin", "", 500)
}
