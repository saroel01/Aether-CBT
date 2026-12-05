package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/submission"
)

func setupDurableIntakeHandlerEnv(t *testing.T) (*fiber.App, *submission.IntakeService, func()) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "handler_intake.db")
	if err := db.Connect(dbPath, db.DefaultPoolConfig()); err != nil {
		t.Fatalf("db.Connect: %v", err)
	}
	if err := db.RunMigrations(db.DB, ""); err != nil {
		_ = db.Close()
		t.Fatalf("db.RunMigrations: %v", err)
	}

	intakeSvc := submission.NewIntakeService(db.DB)
	SetSubmissionIntake(intakeSvc, nil)

	app := fiber.New()
	app.Post("/api/ispring/webhook", ISpringWebhook)
	app.Get("/api/student/submission-status", func(c *fiber.Ctx) error {
		c.Locals("tenant_id", 1)
		c.Locals("role", "student")
		c.Locals("user_id", 101)
		return GetStudentSubmissionStatus(c)
	})
	app.Get("/api/supervisor/submission-reviews", func(c *fiber.Ctx) error {
		c.Locals("tenant_id", 1)
		c.Locals("role", c.Get("X-Test-Role", "supervisor"))
		c.Locals("user_id", c.QueryInt("actor_id", 1))
		return ListSubmissionReviews(c)
	})
	app.Post("/api/supervisor/submission-reviews/:receipt_id/decision", func(c *fiber.Ctx) error {
		c.Locals("tenant_id", 1)
		c.Locals("role", c.Get("X-Test-Role", "supervisor"))
		c.Locals("user_id", c.QueryInt("actor_id", 1))
		return DecideSubmissionReview(c)
	})

	// Seed tenant 1, room 1 (authorized) & room 2 (unauthorized), student 101 in room 1.
	stmts := []string{
		`INSERT OR IGNORE INTO tenants (id, slug, name) VALUES (1, 'default', 'Sekolah Uji')`,
		`INSERT OR IGNORE INTO kelas (id, tenant_id, nama_kelas) VALUES (1, 1, 'XII IPA 1')`,
		`INSERT OR IGNORE INTO ruang (id, tenant_id, nama_ruang, username, password_hash) VALUES (1, 1, 'Ruang 1', 'ruang1', 'h')`,
		`INSERT OR IGNORE INTO ruang (id, tenant_id, nama_ruang, username, password_hash) VALUES (2, 1, 'Ruang 2', 'ruang2', 'h')`,
		`INSERT OR IGNORE INTO mapel (id, tenant_id, nama_mapel, kode_mapel, durasi_menit) VALUES (1, 1, 'Fisika', 'FIS', 30)`,
		`INSERT OR IGNORE INTO peserta (id, tenant_id, no_id, password, nama_peserta, kelas_id, ruang_id) VALUES (101, 1, '2026101', 'h', 'Budi', 1, 1)`,
	}
	for _, s := range stmts {
		if _, err := db.DB.Exec(s); err != nil {
			_ = db.Close()
			t.Fatalf("seed: %v", err)
		}
	}

	cleanup := func() {
		SetSubmissionIntake(nil, nil)
		_ = db.Close()
	}
	return app, intakeSvc, cleanup
}

func TestISpringWebhook_QuarantineProtocolV2vsLegacyAndReviewAuth(t *testing.T) {
	app, intakeSvc, cleanup := setupDurableIntakeHandlerEnv(t)
	defer cleanup()

	// Seed an attempt that started 45 minutes ago for a 30-minute mapel (past +5m grace period).
	past := time.Now().UTC().Add(-45 * time.Minute)
	if _, err := db.DB.Exec(`
		INSERT INTO cek_login (tenant_id, peserta_id, mapel_id, session_id, attempt_token, login_time)
		VALUES (1, 101, 1, NULL, 'tok-late-101', ?)
	`, past); err != nil {
		t.Fatalf("seed late cek_login: %v", err)
	}

	form := url.Values{}
	form.Set("sid", "2026101")
	form.Set("sp", "10")
	form.Set("tp", "30")
	form.Set("dr", defaultTestMockXML)
	form.Set("attempt_token", "tok-late-101")

	// 1. Legacy client (NO X-Aether-Client-Protocol: 2) MUST get 409 (never 202) while payload is quarantined!
	reqLegacy := httptest.NewRequest(http.MethodPost, "/api/ispring/webhook", strings.NewReader(form.Encode()))
	reqLegacy.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	respLegacy, err := app.Test(reqLegacy, -1)
	if err != nil {
		t.Fatalf("legacy request: %v", err)
	}
	if respLegacy.StatusCode != http.StatusConflict {
		t.Fatalf("legacy client late status=%d, want 409", respLegacy.StatusCode)
	}
	receiptFromLegacy := respLegacy.Header.Get("X-Aether-Receipt-Id")
	if receiptFromLegacy == "" {
		t.Fatal("expected X-Aether-Receipt-Id header on quarantined response")
	}

	// 2. V2 client (X-Aether-Client-Protocol: 2) receives 202 Accepted with identical deduplicated receipt_id!
	reqV2 := httptest.NewRequest(http.MethodPost, "/api/ispring/webhook", strings.NewReader(form.Encode()))
	reqV2.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqV2.Header.Set("X-Aether-Client-Protocol", "2")
	respV2, err := app.Test(reqV2, -1)
	if err != nil {
		t.Fatalf("v2 request: %v", err)
	}
	if respV2.StatusCode != http.StatusAccepted {
		t.Fatalf("v2 client late status=%d, want 202", respV2.StatusCode)
	}
	bodyBytes, _ := io.ReadAll(respV2.Body)
	var v2JSON struct {
		Data struct {
			ReceiptID        string `json:"receipt_id"`
			SubmissionStatus string `json:"submission_status"`
			Deduplicated     bool   `json:"deduplicated"`
		} `json:"data"`
	}
	if err := json.Unmarshal(bodyBytes, &v2JSON); err != nil {
		t.Fatalf("parse v2 json: %v (%s)", err, string(bodyBytes))
	}
	if v2JSON.Data.ReceiptID != receiptFromLegacy || v2JSON.Data.SubmissionStatus != "pending_review" || !v2JSON.Data.Deduplicated {
		t.Fatalf("v2 quarantine payload mismatch: %+v want receipt=%s", v2JSON.Data, receiptFromLegacy)
	}

	// 3. Unauthorized supervisor (room 2, student is in room 1) MUST be rejected with 403.
	reqUnauth := httptest.NewRequest(
		http.MethodPost,
		"/api/supervisor/submission-reviews/"+receiptFromLegacy+"/decision?actor_id=2",
		bytes.NewBufferString(`{"action":"approve","reason":"Bukan ruang saya"}`),
	)
	reqUnauth.Header.Set("Content-Type", "application/json")
	reqUnauth.Header.Set("X-Test-Role", "supervisor")
	respUnauth, err := app.Test(reqUnauth, -1)
	if err != nil {
		t.Fatalf("unauth decision: %v", err)
	}
	if respUnauth.StatusCode != http.StatusForbidden {
		t.Fatalf("room 2 supervisor decision status=%d, want 403", respUnauth.StatusCode)
	}

	// 4. Authorized supervisor (room 1) approves with reason -> 200 and student status becomes graded.
	reqAuth := httptest.NewRequest(
		http.MethodPost,
		"/api/supervisor/submission-reviews/"+receiptFromLegacy+"/decision?actor_id=1",
		bytes.NewBufferString(`{"action":"approve","reason":"Jaringan ruangan terputus saat kirim"}`),
	)
	reqAuth.Header.Set("Content-Type", "application/json")
	reqAuth.Header.Set("X-Test-Role", "supervisor")
	respAuth, err := app.Test(reqAuth, -1)
	if err != nil {
		t.Fatalf("auth decision: %v", err)
	}
	if respAuth.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(respAuth.Body)
		t.Fatalf("room 1 supervisor approve status=%d body=%s, want 200", respAuth.StatusCode, string(b))
	}

	// Verify intake status & student status endpoint.
	rec, err := intakeSvc.GetByReceipt(context.Background(), 1, receiptFromLegacy)
	if err != nil || rec.Status != submission.IntakeStatusApproved {
		t.Fatalf("expected approved intake record, got %+v err=%v", rec, err)
	}

	reqStatus := httptest.NewRequest(http.MethodGet, "/api/student/submission-status?attempt_token=tok-late-101", nil)
	respStatus, err := app.Test(reqStatus, -1)
	if err != nil || respStatus.StatusCode != http.StatusOK {
		t.Fatalf("student submission-status err=%v status=%v", err, respStatus)
	}
	stBytes, _ := io.ReadAll(respStatus.Body)
	if !strings.Contains(string(stBytes), `"submission_status":"graded"`) {
		t.Fatalf("expected graded submission_status, got %s", string(stBytes))
	}
}
