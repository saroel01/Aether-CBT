package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/xuri/excelize/v2"
	_ "modernc.org/sqlite"
	"pgregory.net/rapid"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/utils"
)

const webhookFixtureID = "fixture-webhook-subject"
const webhookFixtureLabel = "FIXTURE-WEBHOOK-ENTITY"

const defaultTestMockXML = `<?xml version="1.0" encoding="UTF-8"?>
<quizReport version="1">
	<questions>
		<multipleChoiceQuestion id="q1" evaluationEnabled="true" maxPoints="10" awardedPoints="10" status="correct">
			<direction><text>FIXTURE-CHOICE-PROMPT</text></direction>
			<answers correctAnswerIndex="1" userAnswerIndex="1">
				<answer><text>FIXTURE-OPTION-A</text></answer>
				<answer><text>FIXTURE-OPTION-B</text></answer>
				<answer><text>FIXTURE-OPTION-C</text></answer>
			</answers>
		</multipleChoiceQuestion>
		<essayQuestion id="q2" evaluationEnabled="false" maxPoints="20" awardedPoints="0" status="answered">
			<direction><text>FIXTURE-ESSAY-PROMPT</text></direction>
			<userAnswer>FIXTURE-ESSAY-WEBHOOK-VALUE</userAnswer>
		</essayQuestion>
	</questions>
</quizReport>`

// setupTestDB initializes an in-memory SQLite database and creates the necessary schemas.
// Returns a cleanup function that closes the DB.
func setupTestDB(t *testing.T) func() {
	t.Helper()
	var err error
	db.DB, err = sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("Failed to open in-memory SQLite: %v", err)
	}

	schemas := []string{
		`CREATE TABLE IF NOT EXISTS tenants (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			slug TEXT UNIQUE NOT NULL,
			name TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS peserta (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			tenant_id INTEGER NOT NULL,
			no_id TEXT NOT NULL,
			password TEXT NOT NULL,
			nama_peserta TEXT NOT NULL,
			kelas_id INTEGER NOT NULL,
			ruang_id INTEGER NOT NULL,
			UNIQUE(tenant_id, no_id)
		);`,
		`CREATE TABLE IF NOT EXISTS cek_login (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			tenant_id INTEGER NOT NULL,
			peserta_id INTEGER NOT NULL,
			mapel_id INTEGER NOT NULL,
			session_id INTEGER,
			analysis_class_id INTEGER, ruang_id INTEGER,
			attempt_token TEXT,
			login_time DATETIME DEFAULT CURRENT_TIMESTAMP,
			locked INTEGER NOT NULL DEFAULT 0,
			UNIQUE(tenant_id, peserta_id, mapel_id)
		);`,
		`CREATE TABLE IF NOT EXISTS hasil_tes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			tenant_id INTEGER NOT NULL,
			peserta_id INTEGER NOT NULL,
			mapel_id INTEGER NOT NULL,
			exam_session_id INTEGER,
			skor REAL,
			skor_maks REAL,
			analysis_package_id INTEGER, analysis_class_id INTEGER, analysis_room_id INTEGER, analysis_key_hash TEXT, score_source TEXT NOT NULL DEFAULT 'client',
			detail_xml TEXT,
			status TEXT,
			validasi TEXT NOT NULL,
			waktu_selesai DATETIME,
			UNIQUE(tenant_id, validasi)
		);`,
		// Minimal tables for the processor's answer-key lookup (audit C1); session 7 has no
		// row, so these tests keep the client-score path.
		`CREATE TABLE IF NOT EXISTS exam_session (id INTEGER PRIMARY KEY, tenant_id INTEGER NOT NULL, exam_id INTEGER NOT NULL, durasi_menit INTEGER);`,
		`CREATE TABLE IF NOT EXISTS exam (id INTEGER PRIMARY KEY, tenant_id INTEGER NOT NULL, durasi_menit INTEGER, soal_package_id INTEGER);`,
		`CREATE TABLE IF NOT EXISTS soal_package (id INTEGER PRIMARY KEY, tenant_id INTEGER NOT NULL, answer_key TEXT);`,
		"CREATE TABLE IF NOT EXISTS item_correction (package_id INTEGER, question_id TEXT, version INTEGER, mode TEXT, correct TEXT)",
		"CREATE TABLE IF NOT EXISTS item_correction_result (result_id INTEGER PRIMARY KEY, base_score REAL)",
		"CREATE TABLE IF NOT EXISTS item_correction_detail (detail_id INTEGER PRIMARY KEY, result_id INTEGER, points REAL, status TEXT, correct_answer TEXT)",
		`CREATE TABLE IF NOT EXISTS hasil_tes_detail (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			hasil_tes_id INTEGER NOT NULL,
			question_id TEXT NOT NULL,
			question_text TEXT,
			question_type TEXT,
			status TEXT,
			awarded_points REAL,
			max_points REAL,
			user_answer TEXT,
			correct_answer TEXT, answer_state TEXT DEFAULT 'unknown', response_json TEXT
		);`,
		`CREATE TABLE IF NOT EXISTS kelas (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			nama_kelas TEXT UNIQUE NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS mapel (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			tenant_id INTEGER NOT NULL DEFAULT 1,
			nama_mapel TEXT UNIQUE NOT NULL,
			durasi_menit INTEGER DEFAULT 90
		);`,
	}

	for _, s := range schemas {
		_, err = db.DB.Exec(s)
		if err != nil {
			t.Fatalf("Failed to execute schema setup: %v\nSQL: %s", err, s)
		}
	}

	// Seed basic test data. The peserta password is a bcrypt hash of "fixture-only-authentication-input" so
	// any login-based test in this package authenticates (Task 6 removed plaintext fallback).
	hashedSeedPW, _ := utils.HashPassword("fixture-only-authentication-input")
	_, _ = db.DB.Exec("INSERT INTO tenants (id, slug, name) VALUES (1, 'default', 'FIXTURE-WEBHOOK-INSTITUTION')")
	_, _ = db.DB.Exec("INSERT INTO kelas (id, nama_kelas) VALUES (10, 'FIXTURE-WEBHOOK-CLASS')")
	_, _ = db.DB.Exec("INSERT INTO mapel (id, tenant_id, nama_mapel, durasi_menit) VALUES (5, 1, 'FIXTURE-WEBHOOK-MODULE', 90)")
	_, _ = db.DB.Exec("INSERT INTO peserta (id, tenant_id, no_id, password, nama_peserta, kelas_id, ruang_id) VALUES (42, 1, ?, ?, ?, 10, 1)", webhookFixtureID, hashedSeedPW, webhookFixtureLabel)
	_, _ = db.DB.Exec("INSERT INTO cek_login (tenant_id, peserta_id, mapel_id, session_id, attempt_token) VALUES (1, 42, 5, 7, 'attempt-secret')") // Active Exam Session

	return func() {
		if db.DB != nil {
			db.DB.Close()
		}
	}
}

// setupISpringTestApp creates a fresh in-memory SQLite DB, a FilesystemQueue in t.TempDir(),
// wires them together, and returns the Fiber app, the queue, and a cleanup function.
// Each call produces an independent test environment (fresh dir, fresh db).
// Requirement 15.1.
func setupISpringTestApp(t *testing.T) (app *fiber.App, fsQueue *submission.FilesystemQueue, cleanup func()) {
	t.Helper()

	// Fresh in-memory DB
	dbCleanup := setupTestDB(t)

	// Fresh FilesystemQueue in a temp directory
	queueDir := t.TempDir()
	var err error
	fsQueue, err = submission.NewFilesystemQueue(queueDir)
	if err != nil {
		t.Fatalf("Failed to create FilesystemQueue: %v", err)
	}

	// Wire the queue into the handler
	SetSubmissionQueue(fsQueue)

	// Build Fiber app with tenant middleware
	app = fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("tenant_id", 1)
		return c.Next()
	})
	app.Post("/webhook", ISpringWebhook)

	cleanup = func() {
		dbCleanup()
		// Reset global queue to avoid leaking state between tests
		SetSubmissionQueue(nil)
	}

	return app, fsQueue, cleanup
}

// SetupTestDB is kept for backward compatibility with other tests in this package.
func SetupTestDB(t *testing.T) {
	setupTestDB(t)
}

func TeardownTestDB() {
	if db.DB != nil {
		db.DB.Close()
	}
}

// TestISpringWebhookSuccess verifies the full happy path:
// POST → HTTP 200 → file in pending/ → processor runs → hasil_tes in DB.
// Requirement 15.2.
func TestISpringWebhookSuccess(t *testing.T) {
	app, fsQueue, cleanup := setupISpringTestApp(t)
	defer cleanup()

	// Mock iSpring XML Detailed Results (dr) containing a multipleChoiceQuestion and an essayQuestion
	mockXML := `<?xml version="1.0" encoding="UTF-8"?>
	<quizReport version="1">
		<questions>
			<multipleChoiceQuestion id="q1" evaluationEnabled="true" maxPoints="10" awardedPoints="10" status="correct">
				<direction><text>FIXTURE-CHOICE-PROMPT</text></direction>
				<answers correctAnswerIndex="1" userAnswerIndex="1">
					<answer><text>FIXTURE-OPTION-A</text></answer>
					<answer><text>FIXTURE-OPTION-B</text></answer>
					<answer><text>FIXTURE-OPTION-C</text></answer>
				</answers>
			</multipleChoiceQuestion>
			<essayQuestion id="q2" evaluationEnabled="false" maxPoints="20" awardedPoints="0" status="answered">
				<direction><text>FIXTURE-ESSAY-PROMPT</text></direction>
				<userAnswer>FIXTURE-ESSAY-WEBHOOK-VALUE</userAnswer>
			</essayQuestion>
		</questions>
	</quizReport>`

	form := url.Values{}
	form.Add("sid", webhookFixtureID)
	form.Add("sp", "10")
	form.Add("tp", "30")
	form.Add("dr", mockXML)
	form.Add("attempt_token", "attempt-secret")

	req := httptest.NewRequest("POST", "/webhook", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("Failed to test request: %v", err)
	}

	// Step 1: verify HTTP 200
	if resp.StatusCode != http.StatusOK {
		t.Errorf("Expected status code 200, got %d", resp.StatusCode)
		bodyBytes, _ := io.ReadAll(resp.Body)
		t.Logf("Response body: %s", string(bodyBytes))
	}

	// Step 2: verify a file exists in pending/
	stats, err := fsQueue.GetStats(context.Background())
	if err != nil {
		t.Fatalf("Failed to get queue stats: %v", err)
	}
	if stats.PendingCount != 1 {
		t.Errorf("Expected 1 file in pending/, got %d", stats.PendingCount)
	}

	// Step 3: run processor directly to process the queued job
	processor := submission.NewProcessor(db.DB)
	job, err := fsQueue.Dequeue(context.Background())
	if err != nil {
		t.Fatalf("Failed to dequeue job: %v", err)
	}
	if job == nil {
		t.Fatal("Expected a job in the queue, got nil")
	}

	processErr := processor.Process(context.Background(), job)
	if processErr != nil {
		t.Fatalf("Process failed: %v", processErr)
	}

	// Mark job completed
	if err := fsQueue.MarkCompleted(context.Background(), job.ID); err != nil {
		t.Fatalf("MarkCompleted failed: %v", err)
	}

	// Step 4: verify DB results

	// 4a. Verify hasil_tes was created
	var score, maxScore float64
	var status string
	err = db.DB.QueryRow("SELECT skor, skor_maks, status FROM hasil_tes WHERE peserta_id = 42").Scan(&score, &maxScore, &status)
	if err != nil {
		t.Fatalf("Failed to query hasil_tes: %v", err)
	}
	if score != 10 || maxScore != 30 || status != "submitted" {
		t.Errorf("hasil_tes mismatch: score=%f, maxScore=%f, status=%s", score, maxScore, status)
	}

	// 4b. Verify hasil_tes_detail rows were created and index-based answers parsed correctly
	// q1: Multiple Choice
	var qText1, qType1, userAns1, correctAns1, status1 string
	var awPoints1, maxPoints1 float64
	err = db.DB.QueryRow("SELECT question_text, question_type, user_answer, correct_answer, status, awarded_points, max_points FROM hasil_tes_detail WHERE question_id = 'q1'").
		Scan(&qText1, &qType1, &userAns1, &correctAns1, &status1, &awPoints1, &maxPoints1)
	if err != nil {
		t.Fatalf("Failed to query details for q1: %v", err)
	}
	if qText1 != "FIXTURE-CHOICE-PROMPT" || qType1 != "multipleChoiceQuestion" ||
		userAns1 != "FIXTURE-OPTION-B" || correctAns1 != "FIXTURE-OPTION-B" || status1 != "correct" ||
		awPoints1 != 10 || maxPoints1 != 10 {
		t.Errorf("q1 details mismatch! userAns1=%s, correctAns1=%s, qText1=%s", userAns1, correctAns1, qText1)
	}

	// q2: Essay
	var qText2, qType2, userAns2, correctAns2, status2 string
	var awPoints2, maxPoints2 float64
	err = db.DB.QueryRow("SELECT question_text, question_type, user_answer, correct_answer, status, awarded_points, max_points FROM hasil_tes_detail WHERE question_id = 'q2'").
		Scan(&qText2, &qType2, &userAns2, &correctAns2, &status2, &awPoints2, &maxPoints2)
	if err != nil {
		t.Fatalf("Failed to query details for q2: %v", err)
	}
	if qText2 != "FIXTURE-ESSAY-PROMPT" || qType2 != "essayQuestion" ||
		!strings.Contains(userAns2, "FIXTURE-ESSAY-WEBHOOK-VALUE") || correctAns2 != "Perlu Penilaian Manual" || status2 != "answered" ||
		awPoints2 != 0 || maxPoints2 != 20 {
		t.Errorf("q2 essay details mismatch! userAns2=%s, correctAns2=%s, qText2=%s", userAns2, correctAns2, qText2)
	}

	// 4c. Verify cek_login record was deleted (processor clears it)
	var count int
	db.DB.QueryRow("SELECT COUNT(*) FROM cek_login WHERE peserta_id = 42").Scan(&count)
	if count != 0 {
		t.Errorf("cek_login session was not cleared after successful completion! count=%d", count)
	}
}

// TestISpringWebhookForbidden verifies that direct postings without active cek_login session fail.
// Requirement 15.3.
func TestISpringWebhookForbidden(t *testing.T) {
	app, fsQueue, cleanup := setupISpringTestApp(t)
	defer cleanup()

	// Clear the active login session to simulate unauthorized submit (cheating attempt)
	_, _ = db.DB.Exec("DELETE FROM cek_login")

	form := url.Values{}
	form.Add("sid", webhookFixtureID)
	form.Add("sp", "10")
	form.Add("tp", "30")

	req := httptest.NewRequest("POST", "/webhook", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("Failed to test: %v", err)
	}

	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("Expected status 403 Forbidden for unauthorized cheat attempt, got %d", resp.StatusCode)
	}

	// Verify pending/ is empty — no job should have been enqueued
	stats, err := fsQueue.GetStats(context.Background())
	if err != nil {
		t.Fatalf("Failed to get queue stats: %v", err)
	}
	if stats.PendingCount != 0 {
		t.Errorf("Expected pending/ to be empty after 403, got %d files", stats.PendingCount)
	}
}

// TestISpringWebhookRejectsMissingAttemptToken verifies that missing or wrong attempt_token returns 403.
// Requirement 15.4.
func TestISpringWebhookRejectsMissingAttemptToken(t *testing.T) {
	app, fsQueue, cleanup := setupISpringTestApp(t)
	defer cleanup()

	form := url.Values{}
	form.Add("sid", webhookFixtureID)
	form.Add("sp", "10")
	form.Add("tp", "30")
	// No attempt_token field — should be rejected

	req := httptest.NewRequest("POST", "/webhook", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("Failed to test request: %v", err)
	}
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("Expected status 403 for missing attempt_token, got %d", resp.StatusCode)
	}

	// Verify pending/ is empty — no job should have been enqueued
	stats, err := fsQueue.GetStats(context.Background())
	if err != nil {
		t.Fatalf("Failed to get queue stats: %v", err)
	}
	if stats.PendingCount != 0 {
		t.Errorf("Expected pending/ to be empty after 403, got %d files", stats.PendingCount)
	}
}

func TestPropertyISpringWebhookHappyPathEnqueuesMatchingJob(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		app, fsQueue, cleanup := setupISpringTestApp(t)
		defer cleanup()

		noID := rapid.StringMatching(`[A-Za-z0-9_-]{1,16}`).Draw(rt, "no_id")
		token := rapid.StringMatching(`[0-9a-f]{32}`).Draw(rt, "attempt_token")
		score := rapid.StringMatching(`[0-9]{1,3}`).Draw(rt, "score")
		maxScoreInt := rapid.IntRange(1, 999).Draw(rt, "max_score")
		maxScore := fmt.Sprintf("%d", maxScoreInt)

		if _, err := db.DB.Exec("UPDATE peserta SET no_id = ? WHERE id = 42", noID); err != nil {
			rt.Fatalf("update peserta no_id: %v", err)
		}
		if _, err := db.DB.Exec("UPDATE cek_login SET attempt_token = ? WHERE peserta_id = 42", token); err != nil {
			rt.Fatalf("update attempt_token: %v", err)
		}

		form := url.Values{}
		form.Add("sid", noID)
		form.Add("sp", score)
		form.Add("tp", maxScore)
		form.Add("dr", defaultTestMockXML)
		form.Add("attempt_token", token)

		req := httptest.NewRequest("POST", "/webhook", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		// The request durably enqueues a job; filesystem sync can be slow in Windows CI.
		resp, err := app.Test(req, 10_000)
		if err != nil {
			rt.Fatalf("app.Test: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			rt.Fatalf("status = %d body = %q, want 200", resp.StatusCode, string(body))
		}

		job, err := fsQueue.Dequeue(context.Background())
		if err != nil {
			rt.Fatalf("Dequeue: %v", err)
		}
		if job == nil {
			rt.Fatal("expected queued job")
		}
		if job.NoID != noID || job.Score != score || job.MaxScore != maxScore || job.AttemptToken != token {
			rt.Fatalf("job mismatch: %+v", job)
		}
		// validasi is session-based: tenant_noID_sessionID (Requirement 14.2). The seeded
		// cek_login has session_id = 7.
		if job.Validasi != "1_"+noID+"_7" {
			rt.Fatalf("validasi = %q, want %q", job.Validasi, "1_"+noID+"_7")
		}
	})
}

// TestExportEssayResults verifies exporting to CSV, XLSX, and PDF
func TestExportEssayResults(t *testing.T) {
	d := seedScopeFixture(t)
	if _, err := d.Exec(`DELETE FROM hasil_tes WHERE id IN (1,2)`); err != nil {
		t.Fatal(err)
	}

	// Insert mock essay answers
	_, _ = db.DB.Exec(`
		INSERT INTO hasil_tes (id, tenant_id, peserta_id, mapel_id, skor, skor_maks, status, validasi)
		VALUES (100, 1, 1, 1, 0, 20, 'submitted', 'fixture-essay-export-key')
	`)
	_, _ = db.DB.Exec(`
		INSERT INTO hasil_tes_detail (hasil_tes_id, question_id, question_text, question_type, status, awarded_points, max_points,user_answer,correct_answer,answer_state)
		VALUES (100, 'q2', 'FIXTURE-ESSAY-EXPORT-PROMPT', 'essayQuestion', 'answered', 0, 20, 'FIXTURE-ESSAY-EXPORT-VALUE', 'Perlu Penilaian Manual','answered')
	`)

	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("tenant_id", 1)
		c.Locals("role", "admin")
		return c.Next()
	})
	app.Get("/export/:format", ExportEssayResults)

	// 1. Test CSV format
	reqCSV := httptest.NewRequest("GET", "/export/csv", nil)
	respCSV, _ := app.Test(reqCSV)
	if respCSV.StatusCode != http.StatusOK {
		t.Errorf("CSV Export failed: status=%d", respCSV.StatusCode)
	}
	if respCSV.Header.Get("Content-Type") != "text/csv" {
		t.Errorf("Expected Content-Type text/csv, got %s", respCSV.Header.Get("Content-Type"))
	}
	bodyCSV, _ := io.ReadAll(respCSV.Body)
	if !strings.Contains(string(bodyCSV), "FIXTURE-ESSAY-EXPORT-VALUE,Perlu dikoreksi,20") {
		t.Fatalf("pending answer mislabeled: %s", bodyCSV)
	}

	// 2. Test XLSX format (Excelize)
	reqXLSX := httptest.NewRequest("GET", "/export/xlsx", nil)
	respXLSX, _ := app.Test(reqXLSX)
	if respXLSX.StatusCode != http.StatusOK {
		t.Errorf("XLSX Export failed: status=%d", respXLSX.StatusCode)
	}
	if !strings.Contains(respXLSX.Header.Get("Content-Type"), "sheet") {
		t.Errorf("Expected spreadsheet Content-Type, got %s", respXLSX.Header.Get("Content-Type"))
	}
	bodyXLSX, _ := io.ReadAll(respXLSX.Body)
	w, err := excelize.OpenReader(bytes.NewReader(bodyXLSX))
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if value, err := w.GetCellValue("Rekap Esai Siswa", "H2"); err != nil || value != "Perlu dikoreksi" {
		t.Fatalf("XLSX pending score: %q %v", value, err)
	}

	// 3. Test PDF format (Gofpdf)
	reqPDF := httptest.NewRequest("GET", "/export/pdf", nil)
	respPDF, _ := app.Test(reqPDF)
	if respPDF.StatusCode != http.StatusOK {
		t.Errorf("PDF Export failed: status=%d", respPDF.StatusCode)
	}
	if respPDF.Header.Get("Content-Type") != "application/pdf" {
		t.Errorf("Expected Content-Type application/pdf, got %s", respPDF.Header.Get("Content-Type"))
	}
	bodyPDF, _ := io.ReadAll(respPDF.Body)
	if len(bodyPDF) < 100 { // PDF header is usually around a few hundred bytes minimum
		t.Errorf("PDF output body is empty or too short!")
	}

	if !testPDFContains(t, bodyPDF, "Penilaian: Perlu dikoreksi") {
		t.Fatal("PDF doesn't identify pending essay")
	}
	// Verify PDF Header signature (%PDF-1.3)
	if len(bodyPDF) >= 4 {
		sig := string(bodyPDF[:4])
		if sig != "%PDF" {
			t.Errorf("Exported PDF does not feature valid PDF signature header! sig=%s", sig)
		}
	}
}

// TestWebhookResolvesTenantFromToken verifies that the webhook derives the tenant
// from the attempt_token (crypto-random, globally unique) rather than trusting the
// client-controlled X-Tenant-ID header / c.Locals("tenant_id"). The webhook is public
// and unauthenticated, so only the token is the authoritative tenant key
// (review finding H6 / iSpring F3, Task 4).
func TestWebhookResolvesTenantFromToken(t *testing.T) {
	app, fsQueue, cleanup := setupISpringTestApp(t)
	defer cleanup()

	// Seed a SECOND tenant with a peserta whose no_id collides with the first tenant fixture ID.
	// (The unique index is (tenant_id, no_id), so the same no_id is allowed across tenants.)
	// The session uses a distinct attempt_token that belongs to tenant 2.
	if _, err := db.DB.Exec(`INSERT INTO tenants (id, slug, name) VALUES (2, 't2', 'FIXTURE-SECOND-INSTITUTION')`); err != nil {
		t.Fatalf("seed tenant 2: %v", err)
	}
	if _, err := db.DB.Exec(`INSERT INTO peserta (id, tenant_id, no_id, password, nama_peserta, kelas_id, ruang_id) VALUES (90, 2, ?, ?, ?, 10, 1)`, webhookFixtureID, "unused-test-value", "FIXTURE-OTHER-TENANT-ENTITY"); err != nil {
		t.Fatalf("seed peserta tenant 2: %v", err)
	}
	if _, err := db.DB.Exec(`INSERT INTO cek_login (tenant_id, peserta_id, mapel_id, session_id, attempt_token) VALUES (2, 90, 5, 7, 'token-belongs-to-tenant-2')`); err != nil {
		t.Fatalf("seed cek_login tenant 2: %v", err)
	}

	// Submit using the tenant-2 token. The test app's middleware hardcodes
	// c.Locals("tenant_id") = 1 (tenant 1). The webhook MUST resolve tenant 2 from the
	// token, not trust the header-derived 1.
	form := url.Values{}
	form.Add("sid", webhookFixtureID)
	form.Add("sp", "10")
	form.Add("tp", "30")
	form.Add("dr", defaultTestMockXML)
	form.Add("attempt_token", "token-belongs-to-tenant-2")

	req := httptest.NewRequest("POST", "/webhook", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("token-resolved webhook: status=%d, want 200", resp.StatusCode)
	}

	// The enqueued job MUST carry tenant_id = 2 (resolved from the token), not 1.
	job, err := fsQueue.Dequeue(context.Background())
	if err != nil {
		t.Fatalf("Dequeue: %v", err)
	}
	if job == nil {
		t.Fatal("expected a job, got nil")
	}
	if job.TenantID != 2 {
		t.Fatalf("job.TenantID = %d, want 2 (tenant resolved from token, not header)", job.TenantID)
	}
	if !strings.HasPrefix(job.Validasi, "2_") {
		t.Fatalf("job.Validasi = %q, want it to start with '2_' (tenant from token)", job.Validasi)
	}
}

// TestWebhookRejectsLockedSession verifies that a submission against a session the
// supervisor has locked is rejected with 403, so a locked student cannot submit
// results via the public unauthenticated webhook (review Critical #3, Task 3).
func TestWebhookRejectsLockedSession(t *testing.T) {
	app, fsQueue, cleanup := setupISpringTestApp(t)
	defer cleanup()

	// Lock the active session directly.
	if _, err := db.DB.Exec(`UPDATE cek_login SET locked = 1 WHERE attempt_token = 'attempt-secret'`); err != nil {
		t.Fatalf("lock session: %v", err)
	}

	form := url.Values{}
	form.Add("sid", webhookFixtureID)
	form.Add("sp", "10")
	form.Add("tp", "30")
	form.Add("dr", defaultTestMockXML)
	form.Add("attempt_token", "attempt-secret")

	req := httptest.NewRequest("POST", "/webhook", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("locked session: status=%d, want 403", resp.StatusCode)
	}

	// No job should have been enqueued.
	stats, err := fsQueue.GetStats(context.Background())
	if err != nil {
		t.Fatalf("queue stats: %v", err)
	}
	if stats.PendingCount != 0 {
		t.Fatalf("locked session enqueued %d job(s), want 0", stats.PendingCount)
	}
}

// TestWebhookWithoutTenantContextInLocals verifies that ISpringWebhook succeeds without
// panic even when c.Locals("tenant_id") is nil (which happens when TenantMiddleware
// exempts /api/ispring/webhook).
func TestWebhookWithoutTenantContextInLocals(t *testing.T) {
	_, fsQueue, cleanup := setupISpringTestApp(t)
	defer cleanup()

	// Register on a fresh app with NO tenant middleware at all
	noTenantApp := fiber.New()
	noTenantApp.Post("/api/ispring/webhook", ISpringWebhook)

	form := url.Values{}
	form.Add("sid", webhookFixtureID)
	form.Add("sp", "10")
	form.Add("tp", "30")
	form.Add("dr", defaultTestMockXML)
	form.Add("attempt_token", "attempt-secret")

	req := httptest.NewRequest("POST", "/api/ispring/webhook", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := noTenantApp.Test(req)
	if err != nil {
		t.Fatalf("noTenantApp.Test: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("webhook without tenant in locals: status=%d, want 200", resp.StatusCode)
	}

	job, err := fsQueue.Dequeue(context.Background())
	if err != nil {
		t.Fatalf("Dequeue: %v", err)
	}
	if job == nil {
		t.Fatal("expected a job, got nil")
	}
	if job.TenantID != 1 {
		t.Fatalf("job.TenantID = %d, want 1 (resolved from attempt_token)", job.TenantID)
	}
}

// TestISpringWebhookRejectsMissingDR (P0-1 regression test)
func TestISpringWebhookRejectsMissingDR(t *testing.T) {
	app, fsQueue, cleanup := setupISpringTestApp(t)
	defer cleanup()

	for _, emptyDR := range []string{"", "   "} {
		form := url.Values{}
		form.Add("sid", webhookFixtureID)
		form.Add("sp", "10")
		form.Add("tp", "30")
		form.Add("dr", emptyDR)
		form.Add("attempt_token", "attempt-secret")

		req := httptest.NewRequest("POST", "/webhook", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("app.Test: %v", err)
		}
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("dr %q: status=%d, want 400", emptyDR, resp.StatusCode)
		}
	}

	stats, _ := fsQueue.GetStats(context.Background())
	if stats.PendingCount != 0 {
		t.Fatalf("pending queue count = %d, want 0 after 400", stats.PendingCount)
	}
}

// TestISpringWebhookRejectsInvalidNumericScores (P0-1 regression test)
func TestISpringWebhookRejectsInvalidNumericScores(t *testing.T) {
	app, _, cleanup := setupISpringTestApp(t)
	defer cleanup()

	cases := []struct {
		sp, tp string
	}{
		{"abc", "10"},
		{"10", "xyz"},
		{"-5", "10"},
		{"10", "-10"},
		{"10", "0"},
	}

	for _, tc := range cases {
		form := url.Values{}
		form.Add("sid", webhookFixtureID)
		form.Add("sp", tc.sp)
		form.Add("tp", tc.tp)
		form.Add("dr", defaultTestMockXML)
		form.Add("attempt_token", "attempt-secret")

		req := httptest.NewRequest("POST", "/webhook", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("app.Test: %v", err)
		}
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("sp=%q tp=%q: status=%d, want 400", tc.sp, tc.tp, resp.StatusCode)
		}
	}
}

// TestISpringWebhookIdempotentIfAlreadySubmitted (P0-2 regression test)
func TestISpringWebhookIdempotentIfAlreadySubmitted(t *testing.T) {
	app, fsQueue, cleanup := setupISpringTestApp(t)
	defer cleanup()

	// Seed existing submitted hasil_tes
	_, err := db.DB.Exec(`
		INSERT INTO hasil_tes (tenant_id, peserta_id, mapel_id, exam_session_id, skor, skor_maks, detail_xml, status, validasi)
		VALUES (1, 42, 5, 7, 10.0, 30.0, ?, 'submitted', ?)
	`, defaultTestMockXML, "1_"+webhookFixtureID+"_7")
	if err != nil {
		t.Fatalf("seed hasil_tes: %v", err)
	}

	form := url.Values{}
	form.Add("sid", webhookFixtureID)
	form.Add("sp", "10")
	form.Add("tp", "30")
	form.Add("dr", defaultTestMockXML)
	form.Add("attempt_token", "attempt-secret")

	req := httptest.NewRequest("POST", "/webhook", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("already submitted status=%d, want 200 (idempotent)", resp.StatusCode)
	}

	// Must NOT enqueue duplicate job
	stats, _ := fsQueue.GetStats(context.Background())
	if stats.PendingCount != 0 {
		t.Fatalf("pending queue count = %d, want 0 (no duplicate enqueue for submitted)", stats.PendingCount)
	}
}

// TestMain allows manual testing run via go command
func TestMain(m *testing.M) {
	os.Exit(m.Run())
}
