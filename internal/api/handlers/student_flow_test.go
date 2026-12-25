package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/saroel01/aether-cbt/internal/testutil"
)

// fmtTime formats a time as the canonical SQLite datetime string (UTC), matching how the
// repository stores exam_session timestamps so comparisons against the real clock hold.
func fmtTime(t time.Time) string { return t.UTC().Format("2006-01-02 15:04:05") }

func decodeJSON(t *testing.T, resp *http.Response) map[string]interface{} {
	t.Helper()
	body, _ := io.ReadAll(resp.Body)
	var m map[string]interface{}
	_ = json.Unmarshal(body, &m)
	return m
}

func TestStudentLogin_EffectiveSessionToken(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "student")
	defer cleanup()
	app.Post("/api/auth/student-login", StudentLogin)

	now := time.Now()
	testutil.SeedTenant(t, database, 1, "default", "Default School")
	testutil.SeedKelas(t, database, 1, 1, "XII IPA 1")
	testutil.SeedRuang(t, database, 1, 1, "Ruang A")
	testutil.SeedPeserta(t, database, 1, 1, 1, 1, "2026001", "Siswa")
	testutil.SeedMapel(t, database, 1, 1, "Kimia", "KIM")
	testutil.SeedExam(t, database, 1, 1, 1, nil)
	testutil.SeedExamSession(t, database, 1, 1, 1, fmtTime(now.Add(-time.Hour)), fmtTime(now.Add(time.Hour)), "EFFECTIVE", "terjadwal")

	resp := doJSON(t, app, "POST", "/api/auth/student-login", strings.NewReader(`{"no_id":"2026001","password":"siswa123","token":"EFFECTIVE"}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body := decodeJSON(t, resp)
	data, _ := body["data"].(map[string]interface{})
	if data["session_id"] == nil {
		t.Errorf("expected session_id in response data, got %v", body)
	}
}

func TestStudentLogin_SessionNotStartedYet(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "student")
	defer cleanup()
	app.Post("/api/auth/student-login", StudentLogin)

	now := time.Now()
	testutil.SeedTenant(t, database, 1, "default", "Default School")
	testutil.SeedKelas(t, database, 1, 1, "XII IPA 1")
	testutil.SeedRuang(t, database, 1, 1, "Ruang A")
	testutil.SeedPeserta(t, database, 1, 1, 1, 1, "2026001", "Siswa")
	testutil.SeedMapel(t, database, 1, 1, "Kimia", "KIM")
	testutil.SeedExam(t, database, 1, 1, 1, nil)
	testutil.SeedExamSession(t, database, 1, 1, 1, fmtTime(now.Add(time.Hour)), fmtTime(now.Add(2*time.Hour)), "FUTURE", "terjadwal")

	resp := doJSON(t, app, "POST", "/api/auth/student-login", strings.NewReader(`{"no_id":"2026001","password":"siswa123","token":"FUTURE"}`))
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (not started)", resp.StatusCode)
	}
	if msg, _ := decodeJSON(t, resp)["error"].(string); !strings.Contains(strings.ToLower(msg), "start") {
		t.Errorf("error message %q should indicate not started", msg)
	}
}

func TestStudentLogin_RejectsSettingsTokenFallback(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "student")
	defer cleanup()
	app.Post("/api/auth/student-login", StudentLogin)

	testutil.SeedTenant(t, database, 1, "default", "Default School")
	testutil.SeedKelas(t, database, 1, 1, "XII IPA 1")
	testutil.SeedRuang(t, database, 1, 1, "Ruang A")
	testutil.SeedPeserta(t, database, 1, 1, 1, 1, "2026001", "Ahmad Fauzi")
	if _, err := database.Exec(`INSERT INTO settings (tenant_id, exam_title, token, is_exam_active) VALUES (1, 'T', 'LEGACY', 1) ON CONFLICT(tenant_id) DO UPDATE SET token = 'LEGACY'`); err != nil {
		t.Fatal(err)
	}

	resp := doJSON(t, app, "POST", "/api/auth/student-login", strings.NewReader(`{"no_id":"2026001","password":"siswa123","token":"LEGACY"}`))
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("settings.token fallback status = %d, want 401", resp.StatusCode)
	}
}

func TestStudentLogin_PortalClosedAndCredentialErrors(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "student")
	defer cleanup()
	app.Post("/api/auth/student-login", StudentLogin)

	now := time.Now()
	testutil.SeedTenant(t, database, 1, "default", "Default School")
	testutil.SeedKelas(t, database, 1, 1, "XII IPA 1")
	testutil.SeedRuang(t, database, 1, 1, "Ruang A")
	testutil.SeedPeserta(t, database, 1, 1, 1, 1, "2026001", "Ahmad Fauzi")
	testutil.SeedMapel(t, database, 1, 1, "Kimia", "KIM")
	testutil.SeedExam(t, database, 1, 1, 1, nil)
	testutil.SeedExamSession(t, database, 1, 1, 1, fmtTime(now.Add(-time.Hour)), fmtTime(now.Add(time.Hour)), "AKTIF1", "aktif")

	// Portal closed -> 403
	if _, err := database.Exec(
		`INSERT INTO settings (tenant_id, exam_title, token, is_exam_active) VALUES (1, 'T', 'OLD', 0)
		 ON CONFLICT(tenant_id) DO UPDATE SET is_exam_active = 0`,
	); err != nil {
		t.Fatal(err)
	}
	respClosed := doJSON(t, app, "POST", "/api/auth/student-login", strings.NewReader(`{"no_id":"2026001","password":"siswa123","token":"AKTIF1"}`))
	if respClosed.StatusCode != http.StatusForbidden {
		t.Fatalf("portal closed status = %d, want 403", respClosed.StatusCode)
	}

	// Reopen portal and verify distinct error messages & nama_peserta
	if _, err := database.Exec(`UPDATE settings SET is_exam_active = 1 WHERE tenant_id = 1`); err != nil {
		t.Fatal(err)
	}

	respBadID := doJSON(t, app, "POST", "/api/auth/student-login", strings.NewReader(`{"no_id":"9999999","password":"siswa123","token":"AKTIF1"}`))
	if respBadID.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad id status = %d, want 401", respBadID.StatusCode)
	}
	if errMsg, _ := decodeJSON(t, respBadID)["error"].(string); errMsg != "Student ID not found" {
		t.Errorf("bad id error = %q, want Student ID not found", errMsg)
	}

	respBadPW := doJSON(t, app, "POST", "/api/auth/student-login", strings.NewReader(`{"no_id":"2026001","password":"wrong","token":"AKTIF1"}`))
	if respBadPW.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad password status = %d, want 401", respBadPW.StatusCode)
	}
	if errMsg, _ := decodeJSON(t, respBadPW)["error"].(string); errMsg != "Incorrect student password" {
		t.Errorf("bad password error = %q, want Incorrect student password", errMsg)
	}

	respOK := doJSON(t, app, "POST", "/api/auth/student-login", strings.NewReader(`{"no_id":"2026001","password":"siswa123","token":"AKTIF1"}`))
	if respOK.StatusCode != http.StatusOK {
		t.Fatalf("valid login status = %d, want 200", respOK.StatusCode)
	}
	body := decodeJSON(t, respOK)
	data, _ := body["data"].(map[string]interface{})
	if data["nama_peserta"] != "Ahmad Fauzi" {
		t.Errorf("nama_peserta = %v, want Ahmad Fauzi", data["nama_peserta"])
	}
}

func TestStartExamSession_RejectsMissingPackage(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "student")
	defer cleanup()
	app.Post("/api/student/start", StartExamSession)

	now := time.Now()
	testutil.SeedTenant(t, database, 1, "default", "Default School")
	testutil.SeedKelas(t, database, 1, 1, "XII IPA 1")
	testutil.SeedRuang(t, database, 1, 1, "Ruang A")
	testutil.SeedPeserta(t, database, 1, 1, 1, 1, "2026001", "Siswa")
	testutil.SeedMapel(t, database, 1, 1, "Kimia", "KIM")
	testutil.SeedExam(t, database, 1, 1, 1, nil) // no soal package
	testutil.SeedExamSession(t, database, 1, 1, 1, fmtTime(now.Add(-time.Hour)), fmtTime(now.Add(time.Hour)), "TOK", "aktif")
	_, _ = database.Exec(`INSERT INTO exam_session_kelas (session_id, kelas_id) VALUES (1, 1)`)

	resp := doJSON(t, app, "POST", "/api/student/start", strings.NewReader(`{"peserta_id":1,"session_id":1,"token":"TOK"}`))
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("missing package status = %d, want 422", resp.StatusCode)
	}
	var started int
	_ = database.QueryRow(`SELECT COUNT(*) FROM cek_login`).Scan(&started)
	if started != 0 {
		t.Fatalf("cek_login count = %d, want 0 when package is missing", started)
	}
}

func TestMySessions(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "student")
	defer cleanup()
	app.Get("/api/student/my-sessions", MySessions)

	now := time.Now()
	testutil.SeedTenant(t, database, 1, "default", "Default School")
	testutil.SeedKelas(t, database, 1, 1, "XII IPA 1")
	testutil.SeedRuang(t, database, 1, 1, "Ruang A")
	testutil.SeedPeserta(t, database, 1, 1, 1, 1, "2026001", "Siswa")
	testutil.SeedMapel(t, database, 1, 1, "Kimia", "KIM")
	testutil.SeedSoalPackage(t, database, 10, 1, "Pkg", "u10")
	if _, err := database.Exec(`UPDATE soal_package SET grading_summary_json='{"total_questions":80,"questions_per_student":45}' WHERE id=10`); err != nil {
		t.Fatal(err)
	}
	testutil.SeedExam(t, database, 1, 1, 1, intPtr(10))
	testutil.SeedExamSession(t, database, 1, 1, 1, fmtTime(now.Add(-time.Hour)), fmtTime(now.Add(time.Hour)), "TOK", "terjadwal")
	if _, err := database.Exec(`INSERT INTO exam_session_kelas (session_id, kelas_id) VALUES (1, 1)`); err != nil {
		t.Fatal(err)
	}

	resp := doJSON(t, app, "GET", "/api/student/my-sessions", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body := decodeJSON(t, resp)
	data, _ := body["data"].([]interface{})
	if len(data) != 1 {
		t.Fatalf("expected 1 session in data, got %d (%v)", len(data), body)
	}
	if got := data[0].(map[string]interface{})["durasi_menit"]; got != float64(90) {
		t.Errorf("durasi_menit = %v, want the exam's 90", got)
	}
	if got := data[0].(map[string]interface{})["question_count"]; got != float64(45) {
		t.Errorf("question_count = %v, want the 45 one student gets", got)
	}
}

func TestStartExamSession_EligibleSetsAttemptTokenAndCookie(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "student")
	defer cleanup()
	app.Post("/api/student/start", StartExamSession)

	now := time.Now()
	testutil.SeedTenant(t, database, 1, "default", "Default School")
	testutil.SeedKelas(t, database, 1, 1, "XII IPA 1")
	testutil.SeedRuang(t, database, 1, 1, "Ruang A")
	testutil.SeedPeserta(t, database, 1, 1, 1, 1, "2026001", "Siswa")
	testutil.SeedMapel(t, database, 1, 1, "Kimia", "KIM")
	testutil.SeedSoalPackage(t, database, 10, 1, "Pkg", "u10")
	useExamPackage(t, "u10")
	testutil.SeedExam(t, database, 1, 1, 1, intPtr(10))
	testutil.SeedExamSession(t, database, 1, 1, 1, fmtTime(now.Add(-time.Hour)), fmtTime(now.Add(time.Hour)), "TOK", "aktif")
	if _, err := database.Exec(`INSERT INTO exam_session_kelas (session_id, kelas_id) VALUES (1, 1)`); err != nil {
		t.Fatal(err)
	}

	resp := doJSON(t, app, "POST", "/api/student/start", strings.NewReader(`{"peserta_id":1,"session_id":1,"token":"TOK"}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body := decodeJSON(t, resp)
	data, _ := body["data"].(map[string]interface{})
	if data["attempt_token"] == nil {
		t.Errorf("expected attempt_token in response data, got %v", body)
	}
	// Content cookie issued (AD-2).
	if c := resp.Header.Get("Set-Cookie"); !strings.Contains(c, "aether_exam=") {
		t.Errorf("expected aether_exam cookie, got %q", c)
	}
}

func TestStartExamSession_NotEligibleForbidden(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "student")
	defer cleanup()
	app.Post("/api/student/start", StartExamSession)

	now := time.Now()
	testutil.SeedTenant(t, database, 1, "default", "Default School")
	testutil.SeedKelas(t, database, 1, 1, "XII IPA 1")
	testutil.SeedKelas(t, database, 2, 1, "XII IPA 2") // a class the student is NOT in
	testutil.SeedRuang(t, database, 1, 1, "Ruang A")
	testutil.SeedPeserta(t, database, 1, 1, 1, 1, "2026001", "Siswa")
	testutil.SeedMapel(t, database, 1, 1, "Kimia", "KIM")
	testutil.SeedExam(t, database, 1, 1, 1, nil)
	testutil.SeedExamSession(t, database, 1, 1, 1, fmtTime(now.Add(-time.Hour)), fmtTime(now.Add(time.Hour)), "TOK", "aktif")
	if _, err := database.Exec(`INSERT INTO exam_session_kelas (session_id, kelas_id) VALUES (1, 2)`); err != nil { // linked to kelas 2, not the student's kelas 1
		t.Fatal(err)
	}

	resp := doJSON(t, app, "POST", "/api/student/start", strings.NewReader(`{"peserta_id":1,"session_id":1,"token":"TOK"}`))
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (not eligible)", resp.StatusCode)
	}
}

func TestUpdateStudentProgress_SessionBased(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "student")
	defer cleanup()
	app.Post("/api/student/start", StartExamSession)
	app.Post("/api/student/progress", UpdateStudentProgress)

	now := time.Now()
	testutil.SeedTenant(t, database, 1, "default", "Default School")
	testutil.SeedKelas(t, database, 1, 1, "XII IPA 1")
	testutil.SeedRuang(t, database, 1, 1, "Ruang A")
	testutil.SeedPeserta(t, database, 1, 1, 1, 1, "2026001", "Siswa")
	testutil.SeedMapel(t, database, 1, 1, "Kimia", "KIM")
	testutil.SeedSoalPackage(t, database, 10, 1, "Pkg", "u10")
	useExamPackage(t, "u10")
	testutil.SeedExam(t, database, 1, 1, 1, intPtr(10))
	testutil.SeedExamSession(t, database, 1, 1, 1, fmtTime(now.Add(-time.Hour)), fmtTime(now.Add(time.Hour)), "TOK", "aktif")
	if _, err := database.Exec(`INSERT INTO exam_session_kelas (session_id, kelas_id) VALUES (1, 1)`); err != nil {
		t.Fatal(err)
	}
	// Start the session first so a progress row exists to update.
	startResp := doJSON(t, app, "POST", "/api/student/start", strings.NewReader(`{"peserta_id":1,"session_id":1,"token":"TOK"}`))
	if startResp.StatusCode != http.StatusOK {
		t.Fatalf("start status = %d, want 200 (body=%v)", startResp.StatusCode, decodeJSON(t, startResp))
	}

	resp := doJSON(t, app, "POST", "/api/student/progress", strings.NewReader(`{"peserta_id":1,"session_id":1,"answered_count":5,"total_questions":10}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("progress status = %d, want 200", resp.StatusCode)
	}
}

func TestGetRemainingTime_SessionBasedClamp(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "student")
	defer cleanup()
	app.Post("/api/student/start", StartExamSession)
	app.Get("/api/student/remaining-time", GetRemainingTime)

	now := time.Now()
	testutil.SeedTenant(t, database, 1, "default", "Default School")
	testutil.SeedKelas(t, database, 1, 1, "XII IPA 1")
	testutil.SeedRuang(t, database, 1, 1, "Ruang A")
	testutil.SeedPeserta(t, database, 1, 1, 1, 1, "2026001", "Siswa")
	testutil.SeedMapel(t, database, 1, 1, "Kimia", "KIM")
	testutil.SeedSoalPackage(t, database, 10, 1, "Pkg", "u10")
	useExamPackage(t, "u10")
	testutil.SeedExam(t, database, 1, 1, 1, intPtr(10))
	// 30-minute window remaining; exam duration 90 min -> remaining must clamp to ~30 min.
	testutil.SeedExamSession(t, database, 1, 1, 1, fmtTime(now.Add(-time.Hour)), fmtTime(now.Add(30*time.Minute)), "TOK", "aktif")
	if _, err := database.Exec(`INSERT INTO exam_session_kelas (session_id, kelas_id) VALUES (1, 1)`); err != nil {
		t.Fatal(err)
	}
	doJSON(t, app, "POST", "/api/student/start", strings.NewReader(`{"peserta_id":1,"session_id":1,"token":"TOK"}`))

	resp := doJSON(t, app, "GET", "/api/student/remaining-time?session_id=1", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body := decodeJSON(t, resp)
	data, _ := body["data"].(map[string]interface{})
	remaining, _ := data["remaining_seconds"].(float64)
	// Duration is 90 min (5400s) but only ~30 min remains in the window -> clamp to window.
	if remaining <= 0 || remaining > 35*60 {
		t.Errorf("remaining_seconds = %v, expected clamped to ~30 min (<= 2100)", remaining)
	}
}
