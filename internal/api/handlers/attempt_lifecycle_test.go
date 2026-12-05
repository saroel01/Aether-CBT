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
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/submission"
)

func setupAttemptLifecycleEnv(t *testing.T) (*fiber.App, *submission.IntakeService, func()) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "attempt_lifecycle.db")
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
	app.Post("/api/student/start", func(c *fiber.Ctx) error {
		c.Locals("tenant_id", 1)
		c.Locals("role", "student")
		c.Locals("user_id", 101)
		return StartExamSession(c)
	})
	app.Get("/api/student/remaining-time", func(c *fiber.Ctx) error {
		c.Locals("tenant_id", 1)
		c.Locals("role", "student")
		c.Locals("user_id", 101)
		return GetRemainingTime(c)
	})
	app.Post("/api/student/progress", func(c *fiber.Ctx) error {
		c.Locals("tenant_id", 1)
		c.Locals("role", "student")
		c.Locals("user_id", 101)
		return UpdateStudentProgress(c)
	})
	app.Post("/api/student/infraction", func(c *fiber.Ctx) error {
		c.Locals("tenant_id", 1)
		c.Locals("role", "student")
		c.Locals("user_id", 101)
		return RecordInfraction(c)
	})
	app.Post("/api/supervisor/transfer-device", func(c *fiber.Ctx) error {
		c.Locals("tenant_id", 1)
		c.Locals("role", "supervisor")
		c.Locals("user_id", 1)
		return TransferStudentDevice(c)
	})
	app.Post("/api/supervisor/reset", func(c *fiber.Ctx) error {
		c.Locals("tenant_id", 1)
		c.Locals("role", "supervisor")
		c.Locals("user_id", 1)
		return ResetStudentSession(c)
	})
	app.Post("/api/supervisor/force-submit", func(c *fiber.Ctx) error {
		c.Locals("tenant_id", 1)
		c.Locals("role", "supervisor")
		c.Locals("user_id", 1)
		return ForceSubmitStudentSession(c)
	})
	app.Post("/api/ispring/webhook", ISpringWebhook)

	now := time.Now().UTC()
	startWindow := now.Add(-15 * time.Minute).Format("2006-01-02 15:04:05")
	endWindow := now.Add(60 * time.Minute).Format("2006-01-02 15:04:05")
	stmts := []struct {
		sql  string
		args []any
	}{
		{`INSERT OR IGNORE INTO tenants (id, slug, name) VALUES (1, 'default', 'Sekolah Uji')`, nil},
		{`INSERT OR IGNORE INTO kelas (id, tenant_id, nama_kelas) VALUES (1, 1, 'XII IPA 1')`, nil},
		{`INSERT OR IGNORE INTO ruang (id, tenant_id, nama_ruang, username, password_hash) VALUES (1, 1, 'Ruang 1', 'ruang1', 'h')`, nil},
		{`INSERT OR IGNORE INTO mapel (id, tenant_id, nama_mapel, kode_mapel, durasi_menit) VALUES (1, 1, 'Kimia', 'KIM', 60)`, nil},
		{`INSERT OR IGNORE INTO soal_package (id, tenant_id, nama, package_uuid, entry_path, total_size, answer_key_status) VALUES (1, 1, 'Paket Kimia', 'pkg-kimia', 'index.html', 100, 'full')`, nil},
		{`INSERT OR IGNORE INTO exam (id, tenant_id, mapel_id, soal_package_id, nama, durasi_menit) VALUES (1, 1, 1, 1, 'UAS Kimia', 60)`, nil},
		{`INSERT OR IGNORE INTO exam_session (id, tenant_id, exam_id, nama, waktu_mulai, waktu_selesai, token, status) VALUES (1, 1, 1, 'Gelombang 1', ?, ?, 'KIM26A', 'aktif')`, []any{startWindow, endWindow}},
		{`INSERT OR IGNORE INTO exam_session_kelas (session_id, kelas_id) VALUES (1, 1)`, nil},
		{`INSERT OR IGNORE INTO exam_session_ruang (session_id, ruang_id) VALUES (1, 1)`, nil},
		{`INSERT OR IGNORE INTO peserta (id, tenant_id, no_id, password, nama_peserta, kelas_id, ruang_id) VALUES (101, 1, '2026101', 'h', 'Dewi', 1, 1)`, nil},
	}
	for _, s := range stmts {
		if _, err := db.DB.Exec(s.sql, s.args...); err != nil {
			_ = db.Close()
			t.Fatalf("seed %q: %v", s.sql, err)
		}
	}

	cleanup := func() {
		SetSubmissionIntake(nil, nil)
		_ = db.Close()
	}
	return app, intakeSvc, cleanup
}

func TestAttemptLifecycle_SameDeviceResume_SecondDeviceRejected_ExplicitTransferAndOldDeviceBlocked(t *testing.T) {
	app, _, cleanup := setupAttemptLifecycleEnv(t)
	defer cleanup()

	startReq := func(deviceID string) (int, map[string]any) {
		body := `{"peserta_id":101,"session_id":1,"token":"KIM26A","device_id":"` + deviceID + `"}`
		req := httptest.NewRequest(http.MethodPost, "/api/student/start", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatalf("start request: %v", err)
		}
		raw, _ := io.ReadAll(resp.Body)
		var parsed struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(raw, &parsed)
		return resp.StatusCode, parsed.Data
	}

	// 1. Device A starts session.
	code1, data1 := startReq("dev-A")
	if code1 != http.StatusOK {
		t.Fatalf("dev-A start status=%d, want 200", code1)
	}
	tokA, _ := data1["attempt_token"].(string)
	attID, _ := data1["attempt_id"].(string)
	if tokA == "" || attID == "" {
		t.Fatalf("missing attempt_token or attempt_id: %+v", data1)
	}

	// 2. Same device A logs in again -> resumes cleanly with IDENTICAL attempt_token & attempt_id.
	code2, data2 := startReq("dev-A")
	if code2 != http.StatusOK {
		t.Fatalf("dev-A resume status=%d, want 200", code2)
	}
	if data2["attempt_token"] != tokA || data2["attempt_id"] != attID || data2["resumed"] != true {
		t.Fatalf("dev-A resume mismatch: got %+v want token=%s id=%s", data2, tokA, attID)
	}

	// 3. Second device B tries to enter concurrently -> 409 conflict, token A untouched!
	codeB, _ := startReq("dev-B")
	if codeB != http.StatusConflict {
		t.Fatalf("dev-B concurrent start status=%d, want 409", codeB)
	}
	var dbTok string
	_ = db.DB.QueryRow(`SELECT attempt_token FROM cek_login WHERE tenant_id=1 AND peserta_id=101 AND session_id=1`).Scan(&dbTok)
	if dbTok != tokA {
		t.Fatalf("dev-B mutated attempt_token to %q, want %q", dbTok, tokA)
	}

	// 4. Explicit supervisor transfer with audit reason.
	tReq := httptest.NewRequest(http.MethodPost, "/api/supervisor/transfer-device",
		bytes.NewBufferString(`{"peserta_id":101,"session_id":1,"reason":"Baterai HP pertama habis"}`))
	tReq.Header.Set("Content-Type", "application/json")
	tResp, err := app.Test(tReq, -1)
	if err != nil || tResp.StatusCode != http.StatusOK {
		t.Fatalf("transfer-device err=%v status=%v", err, tResp)
	}

	// 5. Device B claims transferred attempt -> gets new attempt_token, keeps same attempt_id, epoch=2.
	codeBClaim, dataB := startReq("dev-B")
	if codeBClaim != http.StatusOK {
		t.Fatalf("dev-B claim transfer status=%d, want 200", codeBClaim)
	}
	tokB, _ := dataB["attempt_token"].(string)
	if tokB == "" || tokB == tokA || dataB["attempt_id"] != attID || dataB["claimed_transfer"] != true {
		t.Fatalf("dev-B transfer claim unexpected: %+v (tokA=%s attID=%s)", dataB, tokA, attID)
	}

	// 6. Old device A requests MUST be rejected (progress, remaining-time, webhook).
	pReq := httptest.NewRequest(http.MethodPost, "/api/student/progress",
		bytes.NewBufferString(`{"peserta_id":101,"session_id":1,"attempt_token":"`+tokA+`","device_id":"dev-A","answered_count":5,"total_questions":10}`))
	pReq.Header.Set("Content-Type", "application/json")
	pResp, _ := app.Test(pReq, -1)
	if pResp.StatusCode != http.StatusConflict {
		t.Fatalf("old device progress status=%d, want 409", pResp.StatusCode)
	}

	rtReq := httptest.NewRequest(http.MethodGet, "/api/student/remaining-time?peserta_id=101&session_id=1&attempt_token="+tokA, nil)
	rtReq.Header.Set("X-Aether-Device-Id", "dev-A")
	rtResp, _ := app.Test(rtReq, -1)
	if rtResp.StatusCode != http.StatusConflict {
		t.Fatalf("old device remaining-time status=%d, want 409", rtResp.StatusCode)
	}

	form := url.Values{}
	form.Set("sid", "2026101")
	form.Set("sp", "10")
	form.Set("tp", "30")
	form.Set("dr", defaultTestMockXML)
	form.Set("attempt_token", tokA)
	wReq := httptest.NewRequest(http.MethodPost, "/api/ispring/webhook", strings.NewReader(form.Encode()))
	wReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	wResp, _ := app.Test(wReq, -1)
	if wResp.StatusCode != http.StatusForbidden {
		t.Fatalf("old device webhook status=%d, want 403", wResp.StatusCode)
	}

	// 7. Reset archives active attempt to cek_login_history and lets student start fresh attempt_id.
	rReq := httptest.NewRequest(http.MethodPost, "/api/supervisor/reset",
		bytes.NewBufferString(`{"peserta_id":101,"session_id":1,"reason":"Ulang sesi karena kendala perangkat"}`))
	rReq.Header.Set("Content-Type", "application/json")
	rResp, _ := app.Test(rReq, -1)
	if rResp.StatusCode != http.StatusOK {
		t.Fatalf("reset status=%d, want 200", rResp.StatusCode)
	}
	var histCount int
	_ = db.DB.QueryRow(`SELECT COUNT(*) FROM cek_login_history WHERE tenant_id=1 AND peserta_id=101`).Scan(&histCount)
	if histCount < 2 {
		t.Fatalf("expected >=2 archived history rows (transferred + archived_reset), got %d", histCount)
	}
	codeNew, dataNew := startReq("dev-C")
	if codeNew != http.StatusOK || dataNew["attempt_id"] == attID {
		t.Fatalf("fresh start after reset failed or reused old attempt_id: code=%d data=%+v", codeNew, dataNew)
	}
}

func TestAttemptLifecycle_ForceCloseHonestAndConcurrentWithFinalSubmit(t *testing.T) {
	// Case A: Force-close when NO answer has arrived -> honest response, no fabricated score,
	// and a late submission afterwards routes to quarantine (202) without reopening attempt.
	t.Run("force close without submission routes late submit to review", func(t *testing.T) {
		app, _, cleanup := setupAttemptLifecycleEnv(t)
		defer cleanup()

		sReq := httptest.NewRequest(http.MethodPost, "/api/student/start",
			strings.NewReader(`{"peserta_id":101,"session_id":1,"token":"KIM26A","device_id":"dev-1"}`))
		sReq.Header.Set("Content-Type", "application/json")
		sResp, _ := app.Test(sReq, -1)
		rawS, _ := io.ReadAll(sResp.Body)
		var startParsed struct {
			Data struct {
				AttemptToken string `json:"attempt_token"`
			} `json:"data"`
		}
		_ = json.Unmarshal(rawS, &startParsed)

		fcReq := httptest.NewRequest(http.MethodPost, "/api/supervisor/force-submit",
			strings.NewReader(`{"peserta_id":101,"session_id":1,"mode":"close","reason":"Laptop mati total"}`))
		fcReq.Header.Set("Content-Type", "application/json")
		fcResp, _ := app.Test(fcReq, -1)
		if fcResp.StatusCode != http.StatusOK {
			t.Fatalf("force-close status=%d, want 200", fcResp.StatusCode)
		}
		rawFC, _ := io.ReadAll(fcResp.Body)
		if !strings.Contains(string(rawFC), `"has_server_submission":false`) {
			t.Fatalf("expected honest has_server_submission=false, got %s", string(rawFC))
		}

		// No fabricated hasil_tes row.
		var htCount int
		_ = db.DB.QueryRow(`SELECT COUNT(*) FROM hasil_tes WHERE tenant_id=1 AND peserta_id=101`).Scan(&htCount)
		if htCount != 0 {
			t.Fatalf("force-close must not fabricate hasil_tes, got %d rows", htCount)
		}

		// Submission arriving AFTER force-close must NOT reopen cek_login and must route to quarantine (202 for v2).
		form := url.Values{}
		form.Set("sid", "2026101")
		form.Set("sp", "10")
		form.Set("tp", "30")
		form.Set("dr", defaultTestMockXML)
		form.Set("attempt_token", startParsed.Data.AttemptToken)
		wReq := httptest.NewRequest(http.MethodPost, "/api/ispring/webhook", strings.NewReader(form.Encode()))
		wReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		wReq.Header.Set("X-Aether-Client-Protocol", "2")
		wResp, _ := app.Test(wReq, -1)
		if wResp.StatusCode != http.StatusAccepted {
			b, _ := io.ReadAll(wResp.Body)
			t.Fatalf("post-close late submission status=%d body=%s, want 202 quarantine", wResp.StatusCode, string(b))
		}
		var activeCount int
		_ = db.DB.QueryRow(`SELECT COUNT(*) FROM cek_login WHERE tenant_id=1 AND peserta_id=101`).Scan(&activeCount)
		if activeCount != 0 {
			t.Fatalf("post-close submission must not reopen active attempt, got %d rows", activeCount)
		}
	})

	// Case B: Force-close racing concurrently with final submit -> zero data loss, zero duplicate rows.
	t.Run("force close concurrent with final submit preserves answer cleanly", func(t *testing.T) {
		app, intakeSvc, cleanup := setupAttemptLifecycleEnv(t)
		defer cleanup()

		sReq := httptest.NewRequest(http.MethodPost, "/api/student/start",
			strings.NewReader(`{"peserta_id":101,"session_id":1,"token":"KIM26A","device_id":"dev-race"}`))
		sReq.Header.Set("Content-Type", "application/json")
		sResp, _ := app.Test(sReq, -1)
		rawS, _ := io.ReadAll(sResp.Body)
		var startParsed struct {
			Data struct {
				AttemptToken string `json:"attempt_token"`
			} `json:"data"`
		}
		_ = json.Unmarshal(rawS, &startParsed)

		var wg sync.WaitGroup
		var webhookCode, closeCode int
		wg.Add(2)
		go func() {
			defer wg.Done()
			form := url.Values{}
			form.Set("sid", "2026101")
			form.Set("sp", "10")
			form.Set("tp", "30")
			form.Set("dr", defaultTestMockXML)
			form.Set("attempt_token", startParsed.Data.AttemptToken)
			wReq := httptest.NewRequest(http.MethodPost, "/api/ispring/webhook", strings.NewReader(form.Encode()))
			wReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			wReq.Header.Set("X-Aether-Client-Protocol", "2")
			wResp, err := app.Test(wReq, -1)
			if err == nil {
				webhookCode = wResp.StatusCode
			}
		}()
		go func() {
			defer wg.Done()
			fcReq := httptest.NewRequest(http.MethodPost, "/api/supervisor/force-submit",
				strings.NewReader(`{"peserta_id":101,"session_id":1,"mode":"close","reason":"Waktu habis"}`))
			fcReq.Header.Set("Content-Type", "application/json")
			fcResp, err := app.Test(fcReq, -1)
			if err == nil {
				closeCode = fcResp.StatusCode
			}
		}()
		wg.Wait()

		if webhookCode != http.StatusOK && webhookCode != http.StatusAccepted {
			t.Fatalf("concurrent webhook unexpected status=%d (want 200 accepted or 202 quarantined)", webhookCode)
		}
		if closeCode != http.StatusOK && closeCode != http.StatusNotFound {
			t.Fatalf("concurrent force-close unexpected status=%d", closeCode)
		}

		stats, err := intakeSvc.Stats(context.Background())
		if err != nil {
			t.Fatalf("intake stats: %v", err)
		}
		totalRecorded := stats.AcceptedCount + stats.GradedCount + stats.PendingReviewCount
		if totalRecorded != 1 {
			t.Fatalf("expected exactly 1 durable intake record (accepted or pending_review), got %+v", stats)
		}
	})
}
