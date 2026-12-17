package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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
		c.Locals("role", "teacher")
		c.Locals("room_id", 1)
		c.Locals("session_id", 1)
		c.Locals("user_id", 7)
		return TransferStudentDevice(c)
	})
	app.Post("/api/supervisor/reset", func(c *fiber.Ctx) error {
		c.Locals("tenant_id", 1)
		c.Locals("role", "teacher")
		c.Locals("room_id", 1)
		c.Locals("session_id", 1)
		c.Locals("user_id", 7)
		return ResetStudentSession(c)
	})
	app.Post("/api/supervisor/force-submit", func(c *fiber.Ctx) error {
		c.Locals("tenant_id", 1)
		c.Locals("role", "teacher")
		c.Locals("room_id", 1)
		c.Locals("session_id", 1)
		c.Locals("user_id", 7)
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
		{`INSERT OR IGNORE INTO ruang (id, tenant_id, nama_ruang) VALUES (1, 1, 'Ruang 1')`, nil},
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

	// Case C (R0-01): Deterministic Order A — final submit commits BEFORE force-close.
	t.Run("R0-01 order A submit before force-close reports submission and grades cleanly", func(t *testing.T) {
		app, intakeSvc, cleanup := setupAttemptLifecycleEnv(t)
		defer cleanup()

		sReq := httptest.NewRequest(http.MethodPost, "/api/student/start",
			strings.NewReader(`{"peserta_id":101,"session_id":1,"token":"KIM26A","device_id":"dev-order-a"}`))
		sReq.Header.Set("Content-Type", "application/json")
		sResp, _ := app.Test(sReq, -1)
		rawS, _ := io.ReadAll(sResp.Body)
		var startParsed struct {
			Data struct {
				AttemptToken string `json:"attempt_token"`
			} `json:"data"`
		}
		_ = json.Unmarshal(rawS, &startParsed)

		// 1. Student submits on time -> 200 OK (accepted), receipt R.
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
		if err != nil || wResp.StatusCode != http.StatusOK {
			t.Fatalf("submit status=%d err=%v, want 200", wResp.StatusCode, err)
		}
		receiptID := wResp.Header.Get("X-Aether-Receipt-Id")
		if receiptID == "" {
			t.Fatal("expected non-empty receipt_id on 200 submit")
		}

		// 2. Supervisor force-closes BEFORE worker runs -> MUST report has_server_submission=true + receipt R.
		fcReq := httptest.NewRequest(http.MethodPost, "/api/supervisor/force-submit",
			strings.NewReader(`{"peserta_id":101,"session_id":1,"mode":"close","reason":"Waktu berakhir"}`))
		fcReq.Header.Set("Content-Type", "application/json")
		fcResp, err := app.Test(fcReq, -1)
		if err != nil || fcResp.StatusCode != http.StatusOK {
			t.Fatalf("force-close status=%d err=%v, want 200", fcResp.StatusCode, err)
		}
		rawFC, _ := io.ReadAll(fcResp.Body)
		var fcParsed struct {
			Data struct {
				HasServerSubmission bool   `json:"has_server_submission"`
				ReceiptID           string `json:"receipt_id"`
				SubmissionStatus    string `json:"submission_status"`
				ClosedStatus        string `json:"closed_status"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rawFC, &fcParsed); err != nil {
			t.Fatalf("decode force-close response: %v (%s)", err, string(rawFC))
		}
		if !fcParsed.Data.HasServerSubmission || fcParsed.Data.ReceiptID != receiptID || fcParsed.Data.ClosedStatus != "submitted" {
			t.Fatalf("force-close mismatch after accepted submit: got %+v, want has_server_submission=true receipt=%s closed_status=submitted", fcParsed.Data, receiptID)
		}

		// 3. Worker grades accepted intake -> 1 hasil_tes, 1 cek_login_history(submitted), 0 cek_login.
		batch, err := intakeSvc.ClaimBatch(context.Background(), 10)
		if err != nil || len(batch) != 1 {
			t.Fatalf("ClaimBatch len=%d err=%v, want 1", len(batch), err)
		}
		if err := intakeSvc.ProcessClaimedBatch(context.Background(), batch); err != nil {
			t.Fatalf("ProcessClaimedBatch: %v", err)
		}

		var activeCnt, histCnt, hasilCnt int
		var histStatus, intakeStatus, hasilReceipt string
		_ = db.DB.QueryRow(`SELECT COUNT(*) FROM cek_login WHERE tenant_id=1 AND peserta_id=101`).Scan(&activeCnt)
		_ = db.DB.QueryRow(`SELECT COUNT(*), COALESCE(MAX(attempt_status), '') FROM cek_login_history WHERE tenant_id=1 AND peserta_id=101`).Scan(&histCnt, &histStatus)
		_ = db.DB.QueryRow(`SELECT status FROM submission_intake WHERE tenant_id=1 AND receipt_id=?`, receiptID).Scan(&intakeStatus)
		_ = db.DB.QueryRow(`SELECT COUNT(*), COALESCE(MAX(receipt_id), '') FROM hasil_tes WHERE tenant_id=1 AND peserta_id=101`).Scan(&hasilCnt, &hasilReceipt)

		if activeCnt != 0 || histCnt != 1 || histStatus != "submitted" || intakeStatus != "graded" || hasilCnt != 1 || hasilReceipt != receiptID {
			t.Fatalf("order A state mismatch: active=%d hist=(%d,%s) intake=%s hasil=(%d,%s) want receipt=%s",
				activeCnt, histCnt, histStatus, intakeStatus, hasilCnt, hasilReceipt, receiptID)
		}

		// 4. Identical retry after force-close + grading returns exact same receipt (200); different payload returns 409.
		retryReq := httptest.NewRequest(http.MethodPost, "/api/ispring/webhook", strings.NewReader(form.Encode()))
		retryReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		retryReq.Header.Set("X-Aether-Client-Protocol", "2")
		retryResp, _ := app.Test(retryReq, -1)
		if retryResp.StatusCode != http.StatusOK || retryResp.Header.Get("X-Aether-Receipt-Id") != receiptID {
			t.Fatalf("identical retry got status=%d receipt=%s, want 200/%s", retryResp.StatusCode, retryResp.Header.Get("X-Aether-Receipt-Id"), receiptID)
		}

		conflictForm := url.Values{}
		conflictForm.Set("sid", "2026101")
		conflictForm.Set("sp", "0")
		conflictForm.Set("tp", "30")
		conflictForm.Set("dr", strings.Replace(defaultTestMockXML, `awardedPoints="10"`, `awardedPoints="0"`, 1))
		conflictForm.Set("attempt_token", startParsed.Data.AttemptToken)
		conflictReq := httptest.NewRequest(http.MethodPost, "/api/ispring/webhook", strings.NewReader(conflictForm.Encode()))
		conflictReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		conflictReq.Header.Set("X-Aether-Client-Protocol", "2")
		conflictResp, _ := app.Test(conflictReq, -1)
		if conflictResp.StatusCode != http.StatusConflict {
			t.Fatalf("conflicting post-close replay status=%d, want 409", conflictResp.StatusCode)
		}
	})

	// Case D (R0-01): Deterministic Order B — force-close commits BEFORE submit (both legacy 409 and v2 202).
	t.Run("R0-01 order B force-close before submit quarantines legacy 409 and v2 202 without auto-grading", func(t *testing.T) {
		app, intakeSvc, cleanup := setupAttemptLifecycleEnv(t)
		defer cleanup()

		sReq := httptest.NewRequest(http.MethodPost, "/api/student/start",
			strings.NewReader(`{"peserta_id":101,"session_id":1,"token":"KIM26A","device_id":"dev-order-b"}`))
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
			strings.NewReader(`{"peserta_id":101,"session_id":1,"mode":"close","reason":"Perangkat mati"}`))
		fcReq.Header.Set("Content-Type", "application/json")
		fcResp, _ := app.Test(fcReq, -1)
		rawFC, _ := io.ReadAll(fcResp.Body)
		if fcResp.StatusCode != http.StatusOK || !strings.Contains(string(rawFC), `"has_server_submission":false`) || !strings.Contains(string(rawFC), `"closed_status":"closed_no_submission"`) {
			t.Fatalf("unexpected force-close response: status=%d body=%s", fcResp.StatusCode, string(rawFC))
		}

		form := url.Values{}
		form.Set("sid", "2026101")
		form.Set("sp", "10")
		form.Set("tp", "30")
		form.Set("dr", defaultTestMockXML)
		form.Set("attempt_token", startParsed.Data.AttemptToken)

		// Legacy client (no v2 header) gets 409 while payload is quarantined.
		legacyReq := httptest.NewRequest(http.MethodPost, "/api/ispring/webhook", strings.NewReader(form.Encode()))
		legacyReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		legacyResp, _ := app.Test(legacyReq, -1)
		if legacyResp.StatusCode != http.StatusConflict {
			t.Fatalf("legacy post-close submit status=%d, want 409", legacyResp.StatusCode)
		}
		qReceipt := legacyResp.Header.Get("X-Aether-Receipt-Id")
		if qReceipt == "" {
			t.Fatal("expected quarantine receipt header on legacy 409 response")
		}

		// V2 client retry gets 202 Accepted with the exact same quarantine receipt.
		v2Req := httptest.NewRequest(http.MethodPost, "/api/ispring/webhook", strings.NewReader(form.Encode()))
		v2Req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		v2Req.Header.Set("X-Aether-Client-Protocol", "2")
		v2Resp, _ := app.Test(v2Req, -1)
		if v2Resp.StatusCode != http.StatusAccepted || v2Resp.Header.Get("X-Aether-Receipt-Id") != qReceipt {
			t.Fatalf("v2 post-close retry status=%d receipt=%s, want 202/%s", v2Resp.StatusCode, v2Resp.Header.Get("X-Aether-Receipt-Id"), qReceipt)
		}

		// Worker MUST NOT auto-grade quarantined post-close submission; attempt stays closed; 0 hasil_tes.
		batch, err := intakeSvc.ClaimBatch(context.Background(), 10)
		if err != nil || len(batch) != 0 {
			t.Fatalf("ClaimBatch should return 0 for quarantined post-close submission, got len=%d err=%v", len(batch), err)
		}
		var activeCnt, hasilCnt int
		var histStatus, intakeStatus string
		_ = db.DB.QueryRow(`SELECT COUNT(*) FROM cek_login WHERE tenant_id=1 AND peserta_id=101`).Scan(&activeCnt)
		_ = db.DB.QueryRow(`SELECT attempt_status FROM cek_login_history WHERE tenant_id=1 AND peserta_id=101`).Scan(&histStatus)
		_ = db.DB.QueryRow(`SELECT status FROM submission_intake WHERE tenant_id=1 AND receipt_id=?`, qReceipt).Scan(&intakeStatus)
		_ = db.DB.QueryRow(`SELECT COUNT(*) FROM hasil_tes WHERE tenant_id=1 AND peserta_id=101`).Scan(&hasilCnt)
		if activeCnt != 0 || histStatus != "closed_no_submission" || intakeStatus != "pending_review" || hasilCnt != 0 {
			t.Fatalf("order B state mismatch: active=%d hist=%s intake=%s hasil=%d", activeCnt, histStatus, intakeStatus, hasilCnt)
		}
	})

	// Case E (R0-01): Multi-iteration concurrent race asserting strict cross-table consistency on EVERY run.
	t.Run("R0-01 concurrent race never produces inconsistent force-close vs submit state", func(t *testing.T) {
		app, intakeSvc, cleanup := setupAttemptLifecycleEnv(t)
		defer cleanup()

		const iterations = 30
		seenSubmitFirst := 0
		seenCloseFirst := 0

		for i := 0; i < iterations; i++ {
			pesertaID := 200 + i
			noID := fmt.Sprintf("2026%03d", pesertaID)
			if _, err := db.DB.Exec(`
				INSERT INTO peserta (id, tenant_id, no_id, password, nama_peserta, kelas_id, ruang_id)
				VALUES (?, 1, ?, 'h', ?, 1, 1)
			`, pesertaID, noID, fmt.Sprintf("Peserta Race %d", i)); err != nil {
				t.Fatalf("seed peserta %d: %v", pesertaID, err)
			}

			// Start attempt using direct repo-aligned endpoint (student route uses user_id=101 in fixture,
			// so insert active cek_login row with deterministic unique attempt_token for pesertaID).
			attemptToken := fmt.Sprintf("tok-race-%03d", i)
			attemptID := fmt.Sprintf("att-race-%03d", i)
			if _, err := db.DB.Exec(`
				INSERT INTO cek_login (
					tenant_id, peserta_id, mapel_id, session_id, attempt_id, attempt_token,
					device_id, lease_epoch, attempt_status, transfer_pending, login_time, last_activity
				) VALUES (1, ?, 1, 1, ?, ?, ?, 1, 'active', 0, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			`, pesertaID, attemptID, attemptToken, fmt.Sprintf("dev-race-%03d", i)); err != nil {
				t.Fatalf("seed cek_login %d: %v", i, err)
			}

			startBarrier := make(chan struct{})
			var wg sync.WaitGroup
			var webhookCode int
			var webhookReceipt string
			var closeCode int
			var fcRespData struct {
				Data struct {
					HasServerSubmission bool   `json:"has_server_submission"`
					ReceiptID           string `json:"receipt_id"`
					ClosedStatus        string `json:"closed_status"`
				} `json:"data"`
			}

			wg.Add(2)
			go func() {
				defer wg.Done()
				<-startBarrier
				form := url.Values{}
				form.Set("sid", noID)
				form.Set("sp", "10")
				form.Set("tp", "30")
				form.Set("dr", defaultTestMockXML)
				form.Set("attempt_token", attemptToken)
				wReq := httptest.NewRequest(http.MethodPost, "/api/ispring/webhook", strings.NewReader(form.Encode()))
				wReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				wReq.Header.Set("X-Aether-Client-Protocol", "2")
				wResp, err := app.Test(wReq, -1)
				if err == nil {
					webhookCode = wResp.StatusCode
					webhookReceipt = wResp.Header.Get("X-Aether-Receipt-Id")
				}
			}()
			go func() {
				defer wg.Done()
				<-startBarrier
				body := fmt.Sprintf(`{"peserta_id":%d,"session_id":1,"mode":"close","reason":"Race %d"}`, pesertaID, i)
				fcReq := httptest.NewRequest(http.MethodPost, "/api/supervisor/force-submit", strings.NewReader(body))
				fcReq.Header.Set("Content-Type", "application/json")
				fcResp, err := app.Test(fcReq, -1)
				if err == nil {
					closeCode = fcResp.StatusCode
					raw, _ := io.ReadAll(fcResp.Body)
					_ = json.Unmarshal(raw, &fcRespData)
				}
			}()
			close(startBarrier)
			wg.Wait()

			if closeCode != http.StatusOK {
				t.Fatalf("iter %d: unexpected force-close status=%d, want 200", i, closeCode)
			}
			if webhookCode != http.StatusOK && webhookCode != http.StatusAccepted {
				t.Fatalf("iter %d: unexpected webhook status=%d (want 200 or 202)", i, webhookCode)
			}
			if webhookReceipt == "" {
				t.Fatalf("iter %d: webhook missing receipt_id", i)
			}

			// Drain any accepted intake rows into hasil_tes.
			if batch, err := intakeSvc.ClaimBatch(context.Background(), 20); err != nil {
				t.Fatalf("iter %d: ClaimBatch: %v", i, err)
			} else if len(batch) > 0 {
				if err := intakeSvc.ProcessClaimedBatch(context.Background(), batch); err != nil {
					t.Fatalf("iter %d: ProcessClaimedBatch: %v", i, err)
				}
			}

			var activeCnt, histCnt, intakeCnt, hasilCnt int
			var histStatus, intakeStatus, intakeReceipt string
			_ = db.DB.QueryRow(`SELECT COUNT(*) FROM cek_login WHERE tenant_id=1 AND peserta_id=?`, pesertaID).Scan(&activeCnt)
			_ = db.DB.QueryRow(`SELECT COUNT(*), COALESCE(MAX(attempt_status), '') FROM cek_login_history WHERE tenant_id=1 AND peserta_id=?`, pesertaID).Scan(&histCnt, &histStatus)
			_ = db.DB.QueryRow(`SELECT COUNT(*), COALESCE(MAX(status), ''), COALESCE(MAX(receipt_id), '') FROM submission_intake WHERE tenant_id=1 AND peserta_id=?`, pesertaID).Scan(&intakeCnt, &intakeStatus, &intakeReceipt)
			_ = db.DB.QueryRow(`SELECT COUNT(*) FROM hasil_tes WHERE tenant_id=1 AND peserta_id=?`, pesertaID).Scan(&hasilCnt)

			if activeCnt != 0 || histCnt != 1 || intakeCnt != 1 || intakeReceipt != webhookReceipt {
				t.Fatalf("iter %d: base invariants broken: active=%d hist=%d intake=(%d,%s) webhookReceipt=%s",
					i, activeCnt, histCnt, intakeCnt, intakeReceipt, webhookReceipt)
			}

			if webhookCode == http.StatusOK {
				seenSubmitFirst++
				if !fcRespData.Data.HasServerSubmission || fcRespData.Data.ClosedStatus != "submitted" || fcRespData.Data.ReceiptID != webhookReceipt {
					t.Fatalf("iter %d: R0-01 VIOLATION — webhook returned 200 accepted (%s) but force-close reported %+v",
						i, webhookReceipt, fcRespData.Data)
				}
				if histStatus != "submitted" || intakeStatus != "graded" || hasilCnt != 1 {
					t.Fatalf("iter %d: submit-first state mismatch: hist=%s intake=%s hasil=%d", i, histStatus, intakeStatus, hasilCnt)
				}
			} else {
				seenCloseFirst++
				if fcRespData.Data.HasServerSubmission || fcRespData.Data.ClosedStatus != "closed_no_submission" || fcRespData.Data.ReceiptID != "" {
					t.Fatalf("iter %d: R0-01 VIOLATION — webhook returned 202 quarantine (%s) but force-close reported %+v",
						i, webhookReceipt, fcRespData.Data)
				}
				if histStatus != "closed_no_submission" || intakeStatus != "pending_review" || hasilCnt != 0 {
					t.Fatalf("iter %d: close-first state mismatch: hist=%s intake=%s hasil=%d", i, histStatus, intakeStatus, hasilCnt)
				}
			}
		}
		t.Logf("R0-01 concurrent race summary: submit_first=%d close_first=%d (total=%d)", seenSubmitFirst, seenCloseFirst, iterations)
	})
}

func TestReceiptProtectsAttemptUntilGradingCompletes(t *testing.T) {
	app, svc, cleanup := setupAttemptLifecycleEnv(t)
	defer cleanup()
	app.Get("/api/student/my-sessions", func(c *fiber.Ctx) error {
		c.Locals("tenant_id", 1)
		c.Locals("user_id", 101)
		return MySessions(c)
	})
	const start = `{"peserta_id":101,"session_id":1,"token":"KIM26A","device_id":"dev-A"}`
	const action = `{"peserta_id":101,"session_id":1,"reason":"Cek pengiriman"}`
	resp := doJSON(t, app, "POST", "/api/student/start", strings.NewReader(start))
	data := decodeJSON(t, resp)["data"].(map[string]any)
	token := data["attempt_token"].(string)
	submit := func() string {
		form := url.Values{"sid": {"2026101"}, "sp": {"10"}, "tp": {"30"}, "dr": {defaultTestMockXML}, "attempt_token": {token}}
		req := httptest.NewRequest("POST", "/api/ispring/webhook", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		got, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		defer got.Body.Close()
		if got.StatusCode != http.StatusOK || got.Header.Get("X-Aether-Receipt-Id") == "" {
			t.Fatalf("missing receipt on submit: %v", got)
		}
		return got.Header.Get("X-Aether-Receipt-Id")
	}
	receipt := submit()
	check := func() {
		t.Helper()
		for _, tc := range []struct {
			path, body string
			want       int
		}{
			{"/api/student/start", start, http.StatusForbidden},
			{"/api/supervisor/transfer-device", action, http.StatusConflict},
			{"/api/supervisor/reset", action, http.StatusConflict},
		} {
			res := doJSON(t, app, "POST", tc.path, strings.NewReader(tc.body))
			res.Body.Close()
			if res.StatusCode != tc.want || res.Header.Get("Set-Cookie") != "" {
				t.Fatalf("%s status %d, want %d and no new cookie", tc.path, res.StatusCode, tc.want)
			}
		}
		if got := submit(); got != receipt {
			t.Fatalf("retry changed receipt: %s != %s", got, receipt)
		}
		roster, err := fetchRoomStatus(1, 1, 1)
		if err != nil || len(roster) != 1 || roster[0].Status != "submitted" || roster[0].Skor != nil {
			t.Fatalf("expected submitted with no provisional grade: %+v err=%v", roster, err)
		}
		body := getOK(t, app, "/api/student/my-sessions")
		if !bytes.Contains(body, []byte(`"submitted":true`)) || !bytes.Contains(body, []byte(`"enterable":false`)) {
			t.Fatalf("receipt not reflected in sessions: %s", body)
		}
	}
	check()
	batch, err := svc.ClaimBatch(t.Context(), 1)
	if err != nil || len(batch) != 1 {
		t.Fatalf("claim: %v rows, err=%v", len(batch), err)
	}
	check()
	if err := svc.ProcessClaimedBatch(t.Context(), batch); err != nil {
		t.Fatal(err)
	}
	if got := submit(); got != receipt {
		t.Fatalf("graded retry changed receipt: %s != %s", got, receipt)
	}
	var active, history, scores int
	err = db.DB.QueryRow(`SELECT (SELECT COUNT(*) FROM cek_login), (SELECT COUNT(*) FROM cek_login_history WHERE attempt_status='submitted'), (SELECT COUNT(*) FROM hasil_tes WHERE receipt_id=?)`, receipt).Scan(&active, &history, &scores)
	if err != nil || active != 0 || history != 1 || scores != 1 {
		t.Fatalf("active=%d history=%d scores=%d err=%v", active, history, scores, err)
	}
}

func TestFailedCookieAndAuditWritesRollbackAttemptChanges(t *testing.T) {
	app, _, cleanup := setupAttemptLifecycleEnv(t)
	defer cleanup()
	const start = `{"peserta_id":101,"session_id":1,"token":"KIM26A","device_id":"dev-A"}`
	const action = `{"peserta_id":101,"session_id":1,"mode":"close","reason":"Gangguan jaringan"}`
	if _, err := db.DB.Exec(`CREATE TRIGGER pause_cookie BEFORE INSERT ON cek_login WHEN NEW.content_token IS NOT NULL BEGIN SELECT RAISE(ABORT, 'paused'); END`); err != nil {
		t.Fatal(err)
	}
	resp := doJSON(t, app, "POST", "/api/student/start", strings.NewReader(start))
	resp.Body.Close()
	var count int
	err := db.DB.QueryRow("SELECT COUNT(*) FROM cek_login").Scan(&count)
	if err != nil || count != 0 || resp.StatusCode != 500 || resp.Header.Get("Set-Cookie") != "" {
		t.Fatalf("cookie failure: status=%d rows=%d err=%v", resp.StatusCode, count, err)
	}
	if _, err := db.DB.Exec(`DROP TRIGGER pause_cookie; CREATE TRIGGER pause_audit BEFORE INSERT ON submission_review_audit BEGIN SELECT RAISE(ABORT, 'paused'); END`); err != nil {
		t.Fatal(err)
	}
	resp = doJSON(t, app, "POST", "/api/student/start", strings.NewReader(start))
	if resp.StatusCode != 200 {
		t.Fatalf("retry status=%d", resp.StatusCode)
	}
	token := decodeJSON(t, resp)["data"].(map[string]any)["attempt_token"].(string)
	for _, operation := range []string{"transfer-device", "reset", "force-submit"} {
		resp = doJSON(t, app, "POST", "/api/supervisor/"+operation, strings.NewReader(action))
		resp.Body.Close()
		var active, history int
		err = db.DB.QueryRow(`SELECT (SELECT COUNT(*) FROM cek_login WHERE attempt_token=?),(SELECT COUNT(*) FROM cek_login_history)`, token).Scan(&active, &history)
		if err != nil || resp.StatusCode != 500 || active != 1 || history != 0 {
			t.Fatalf("%s: status=%d active=%d history=%d err=%v", operation, resp.StatusCode, active, history, err)
		}
	}
}
