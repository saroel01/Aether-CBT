package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

// roomStatusOf fetches /api/supervisor/room-status and returns the per-student statuses keyed
// by participant ID. Administrators explicitly request room 1.
func roomStatusOf(t *testing.T, app *fiber.App) map[int]LiveStudentStatus {
	t.Helper()
	resp, err := app.Test(httptest.NewRequest("GET", "/api/supervisor/room-status?room_id=1", nil), -1)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out struct {
		Success bool                `json:"success"`
		Data    []LiveStudentStatus `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	m := make(map[int]LiveStudentStatus, len(out.Data))
	for _, s := range out.Data {
		m[s.ID] = s
	}
	return m
}

// TestGetRoomStatus_StudentRoleForbidden: only supervisor/admin may view room status
// (Requirement 11.4).
func TestGetRoomStatus_StudentRoleForbidden(t *testing.T) {
	app, _, _, cleanup := newAdminTestApp(t, "student")
	defer cleanup()
	app.Get("/api/supervisor/room-status", GetRoomStatus)

	resp, err := app.Test(httptest.NewRequest("GET", "/api/supervisor/room-status?room_id=1", nil), -1)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (student forbidden)", resp.StatusCode)
	}
}

// TestGetRoomStatus_ComputesSessionStatus: the room overview reports a per-student status —
// "locked" for a server-locked session, "not_logged_in" for a student with no active session
// (Requirement 11.1, 11.2).
func TestGetRoomStatus_ComputesSessionStatus(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "admin")
	defer cleanup()
	app.Get("/api/supervisor/room-status", GetRoomStatus)

	sid := seedContentGraph(t, database, defaultTenant1Seed("ct-locked"))
	// peserta 1 is locked on session sid.
	if err := repository.NewCekLoginRepository(database).Lock(1, 1, sid); err != nil {
		t.Fatalf("lock: %v", err)
	}
	// peserta 2 is in the same room (kelas 1, ruang 1) but has NOT started: no cek_login.
	testutil.SeedPeserta(t, database, 2, 1, 1, 1, "p2", "Siswa2")

	statuses := roomStatusOf(t, app)
	if s, ok := statuses[1]; !ok {
		t.Fatalf("peserta 1 missing from room status; got %v", statuses)
	} else if s.Status != "locked" {
		t.Errorf("peserta 1 status = %q, want locked", s.Status)
	}
	if s, ok := statuses[2]; !ok {
		t.Fatalf("peserta 2 missing from room status; got %v", statuses)
	} else if s.Status != "not_logged_in" {
		t.Errorf("peserta 2 status = %q, want not_logged_in", s.Status)
	}
}

// TestResetStudentSession_TargetsSpecificSession: resetting clears the named session's
// cek_login row (lock cleared by row removal). Task 14 enforces one active session per
// peserta via a partial unique index, so the previous "second concurrent session survives"
// scenario can no longer be seeded; the reset's targeted-removal property is still asserted.
func TestResetStudentSession_TargetsSpecificSession(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "teacher")
	defer cleanup()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("user_id", 7)
		c.Request().Header.Set("X-Staffing-ID", "77")
		return c.Next()
	}, StaffingAccess(false))
	app.Post("/api/supervisor/reset", ResetStudentSession)

	sid := seedContentGraph(t, database, defaultTenant1Seed("ct-reset"))
	if _, err := database.Exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sid); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,1)", sid); err != nil {
		t.Fatal(err)
	}
	publishTestDuty(t, database, sid)
	cekRepo := repository.NewCekLoginRepository(database)
	if err := cekRepo.Lock(1, 1, sid); err != nil {
		t.Fatalf("lock: %v", err)
	}

	body := strings.NewReader(fmt.Sprintf(`{"peserta_id":1,"session_id":%d}`, sid))
	resp := doJSON(t, app, "POST", "/api/supervisor/reset", body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	// The targeted session's cek_login is gone (lock cleared by row removal).
	if _, err := cekRepo.GetBySession(1, 1, sid); !errors.Is(err, repository.ErrNotFound) {
		t.Errorf("targeted session still present: %v (want ErrNotFound)", err)
	}
}

func TestRecordInfraction_RetiredRoomRoleDenied(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "supervisor")
	defer cleanup()
	app.Post("/api/student/infraction", RecordInfraction)

	testutil.SeedTenant(t, database, 1, "default", "Default School")
	testutil.SeedKelas(t, database, 1, 1, "XII IPA 1")
	testutil.SeedRuang(t, database, 1, 1, "Ruang A")
	testutil.SeedRuang(t, database, 2, 1, "Ruang B") // a DIFFERENT room
	// Peserta in room 2 — NOT the supervisor's room 1.
	testutil.SeedPeserta(t, database, 1, 1, 1, 2, "2026001", "Other Room Siswa")
	testutil.SeedMapel(t, database, 1, 1, "Kimia", "KIM")
	cekRepo := repository.NewCekLoginRepository(database)
	if err := cekRepo.Start(1, 1, 1, "tok-other-room"); err != nil {
		t.Fatalf("seed cek_login: %v", err)
	}

	// Supervisor (room 1) records an infraction on a peserta in room 2.
	resp := doJSON(t, app, "POST", "/api/student/infraction", strings.NewReader(`{"peserta_id":1,"session_id":1}`))
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("supervisor infraction on other room: status = %d, want 403", resp.StatusCode)
	}
}

// An administrator can report an infraction.
func TestRecordInfraction_AdminAllowed(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "admin")
	defer cleanup()
	app.Post("/api/student/infraction", RecordInfraction)

	testutil.SeedTenant(t, database, 1, "default", "Default School")
	testutil.SeedKelas(t, database, 1, 1, "XII IPA 1")
	testutil.SeedRuang(t, database, 1, 1, "Ruang A")
	testutil.SeedPeserta(t, database, 1, 1, 1, 1, "2026001", "Room 1 Siswa")
	testutil.SeedMapel(t, database, 1, 1, "Kimia", "KIM")
	cekRepo := repository.NewCekLoginRepository(database)
	if err := cekRepo.Start(1, 1, 1, "tok-own-room"); err != nil {
		t.Fatalf("seed cek_login: %v", err)
	}

	resp := doJSON(t, app, "POST", "/api/student/infraction", strings.NewReader(`{"peserta_id":1,"session_id":1}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin infraction: status = %d, want 200", resp.StatusCode)
	}
}

// TestResetStudentSession_StudentRoleForbidden (Requirement 11.4).
func TestResetStudentSession_StudentRoleForbidden(t *testing.T) {
	app, _, _, cleanup := newAdminTestApp(t, "student")
	defer cleanup()
	app.Post("/api/supervisor/reset", ResetStudentSession)

	body := strings.NewReader(`{"peserta_id":1,"session_id":1}`)
	resp := doJSON(t, app, "POST", "/api/supervisor/reset", body)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (student forbidden)", resp.StatusCode)
	}
}

// TestResetStudentSession_SupervisorScopedToOwnRoom (P1-6 regression test)
// Supervisor in room 1 cannot reset a student in room 2.
// Assert: 403 Forbidden and the cek_login row for room 2 student remains intact.
func TestResetStudentSession_SupervisorScopedToOwnRoom(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "teacher")
	defer cleanup()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("user_id", 7)
		c.Request().Header.Set("X-Staffing-ID", "77")
		return c.Next()
	}, StaffingAccess(false))
	app.Post("/api/supervisor/reset", ResetStudentSession)

	// Seed room 1 first (supervisor's room)
	testutil.SeedRuang(t, database, 1, 1, "Ruang A")

	// Seed student in room 2 via seedContentGraph
	s := defaultTenant1Seed("tok-room-b")
	s.pesertaID = 2
	s.ruangID = 2
	s.noID = "2026002"
	s.nama = "Room B Student"
	sid := seedContentGraph(t, database, s)
	if _, err := database.Exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sid); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,1)", sid); err != nil {
		t.Fatal(err)
	}
	publishTestDuty(t, database, sid)

	cekRepo := repository.NewCekLoginRepository(database)

	// Supervisor from Room 1 tries to reset student in Room 2
	body := strings.NewReader(fmt.Sprintf(`{"peserta_id":2,"session_id":%d}`, sid))
	resp := doJSON(t, app, "POST", "/api/supervisor/reset", body)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 Forbidden (supervisor cannot reset other room)", resp.StatusCode)
	}

	// Verify cek_login was NOT deleted
	active, err := cekRepo.GetBySession(1, 2, sid)
	if err != nil {
		t.Fatalf("expected student session in room 2 to still exist, got err: %v", err)
	}
	if active.PesertaID != 2 {
		t.Errorf("peserta_id = %d, want 2", active.PesertaID)
	}
}

// TestResetStudentSession_AdminCanResetAnyRoom verifies admins are not restricted by room.
func TestResetStudentSession_AdminCanResetAnyRoom(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "admin")
	defer cleanup()
	app.Post("/api/supervisor/reset", ResetStudentSession)

	s := defaultTenant1Seed("tok-admin-reset")
	s.pesertaID = 2
	s.ruangID = 2
	s.noID = "2026002"
	s.nama = "Room B Student"
	sid := seedContentGraph(t, database, s)

	cekRepo := repository.NewCekLoginRepository(database)

	body := strings.NewReader(fmt.Sprintf(`{"peserta_id":2,"session_id":%d}`, sid))
	resp := doJSON(t, app, "POST", "/api/supervisor/reset", body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200 OK (admin can reset any room)", resp.StatusCode)
	}

	// Verify cek_login was deleted
	if _, err := cekRepo.GetBySession(1, 2, sid); !errors.Is(err, repository.ErrNotFound) {
		t.Errorf("expected session to be deleted, got err: %v", err)
	}
}

// TestResetStudentSession_SessionRoomRestriction (P1-6) verifies that even if student's default ruang_id
// matches supervisor's room, if the specific session is restricted to another room via exam_session_ruang,
// the supervisor cannot manage or reset that session (returns 403 Forbidden).
func TestResetStudentSession_SessionRoomRestriction(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "teacher")
	defer cleanup()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("user_id", 7)
		c.Request().Header.Set("X-Staffing-ID", "77")
		return c.Next()
	}, StaffingAccess(false))
	app.Post("/api/supervisor/reset", ResetStudentSession)

	// Seed student in room 1 (seedContentGraph seeds room 1)
	s := defaultTenant1Seed("tok-session-room-test")
	s.pesertaID = 1
	s.ruangID = 1
	sid := seedContentGraph(t, database, s)

	if _, err := database.Exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sid); err != nil {
		t.Fatal(err)
	}
	publishTestDuty(t, database, sid)
	// Seed room 2
	testutil.SeedRuang(t, database, 2, 1, "Ruang B")

	// Explicitly restrict this exam session to room 2 ONLY
	_, err := database.Exec(`INSERT INTO exam_session_ruang (session_id, ruang_id) VALUES (?, 2)`, sid)
	if err != nil {
		t.Fatalf("link session to room 2: %v", err)
	}

	// Supervisor from Room 1 tries to reset the session restricted to Room 2
	body := strings.NewReader(fmt.Sprintf(`{"peserta_id":1,"session_id":%d}`, sid))
	resp := doJSON(t, app, "POST", "/api/supervisor/reset", body)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for supervisor whose room is not linked to session, got: %d", resp.StatusCode)
	}
}

func TestGetSupervisorCockpit_UnlinkedVsLinkedRoom(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "admin")
	defer cleanup()
	app.Get("/api/supervisor/cockpit", GetSupervisorCockpit)

	now := time.Now()
	testutil.SeedTenant(t, database, 1, "default", "Default School")
	testutil.SeedKelas(t, database, 1, 1, "XII IPA 1")
	testutil.SeedKelas(t, database, 2, 1, "XI IPA 1")
	testutil.SeedRuang(t, database, 1, 1, "Ruang A")
	testutil.SeedPeserta(t, database, 1, 1, 1, 1, "2026001", "Siswa XII")
	testutil.SeedPeserta(t, database, 2, 1, 2, 1, "2026002", "Siswa XI")
	testutil.SeedMapel(t, database, 1, 1, "Matematika", "MTK")
	testutil.SeedSoalPackage(t, database, 10, 1, "Pkg MTK", "u10")
	useExamPackage(t, "u10")
	testutil.SeedExam(t, database, 1, 1, 1, intPtr(10))
	testutil.SeedExamSession(t, database, 1, 1, 1, fmtTime(now.Add(-time.Hour)), fmtTime(now.Add(time.Hour)), "MTK789", "aktif")

	// Unlinked session -> has_linked_session must be false, students empty
	respUnlinked := doJSON(t, app, "GET", "/api/supervisor/cockpit?room_id=1", nil)
	if respUnlinked.StatusCode != http.StatusOK {
		t.Fatalf("unlinked cockpit status = %d, want 200", respUnlinked.StatusCode)
	}
	unlinkedData, _ := decodeJSON(t, respUnlinked)["data"].(map[string]interface{})
	if linked, _ := unlinkedData["has_linked_session"].(bool); linked {
		t.Fatalf("has_linked_session = true, want false before linking classes")
	}
	if students, _ := unlinkedData["students"].([]interface{}); len(students) != 0 {
		t.Fatalf("unlinked room students = %d, want 0", len(students))
	}

	// Link class 1 (XII IPA 1) -> Ruang A now sees MTK789 and ONLY Siswa XII (not Siswa XI)
	_, _ = database.Exec(`INSERT INTO exam_session_kelas (session_id, kelas_id) VALUES (1, 1)`)
	respLinked := doJSON(t, app, "GET", "/api/supervisor/cockpit?room_id=1", nil)
	if respLinked.StatusCode != http.StatusOK {
		t.Fatalf("linked cockpit status = %d, want 200", respLinked.StatusCode)
	}
	linkedData, _ := decodeJSON(t, respLinked)["data"].(map[string]interface{})
	if linked, _ := linkedData["has_linked_session"].(bool); !linked {
		t.Fatalf("has_linked_session = false, want true")
	}
	students, _ := linkedData["students"].([]interface{})
	if len(students) != 1 {
		t.Fatalf("eligible room students = %d, want 1 (only XII IPA 1)", len(students))
	}
	sessions, _ := linkedData["active_sessions"].([]interface{})
	if len(sessions) != 1 {
		t.Fatalf("active_sessions = %d, want 1", len(sessions))
	}
	firstSess, _ := sessions[0].(map[string]interface{})
	if firstSess["token"] != "MTK789" {
		t.Errorf("cockpit token = %v, want MTK789", firstSess["token"])
	}
}

func TestForceSubmitStudentSession_TriggerAndClose(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "teacher")
	defer cleanup()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("user_id", 7)
		c.Request().Header.Set("X-Staffing-ID", "77")
		return c.Next()
	}, StaffingAccess(false))
	app.Post("/api/supervisor/force-submit", ForceSubmitStudentSession)
	app.Get("/api/supervisor/cockpit", GetSupervisorCockpit)
	app.Get("/api/student/remaining-time", GetRemainingTime)

	s := defaultTenant1Seed("tok-force-submit")
	s.pesertaID = 1
	s.ruangID = 1
	sid := seedContentGraph(t, database, s)
	if _, err := database.Exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sid); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,1)", sid); err != nil {
		t.Fatal(err)
	}
	publishTestDuty(t, database, sid)

	// Trigger mode flags force_submit=1 and GetRemainingTime surfaces force_submit: true
	respTrigger := doJSON(t, app, "POST", "/api/supervisor/force-submit", strings.NewReader(fmt.Sprintf(`{"peserta_id":1,"session_id":%d,"mode":"trigger"}`, sid)))
	if respTrigger.StatusCode != http.StatusOK {
		t.Fatalf("trigger force-submit status = %d, want 200", respTrigger.StatusCode)
	}
	respRem := doJSON(t, app, "GET", fmt.Sprintf("/api/student/remaining-time?peserta_id=1&session_id=%d", sid), nil)
	if respRem.StatusCode != http.StatusOK {
		t.Fatalf("remaining-time status = %d, want 200", respRem.StatusCode)
	}
	remData, _ := decodeJSON(t, respRem)["data"].(map[string]interface{})
	if fs, _ := remData["force_submit"].(bool); !fs {
		t.Fatalf("remaining-time force_submit = false, want true after supervisor trigger")
	}

	// Close mode removes cek_login row
	respClose := doJSON(t, app, "POST", "/api/supervisor/force-submit", strings.NewReader(fmt.Sprintf(`{"peserta_id":1,"session_id":%d,"mode":"close"}`, sid)))
	if respClose.StatusCode != http.StatusOK {
		t.Fatalf("close force-submit status = %d, want 200", respClose.StatusCode)
	}
	if _, err := repository.NewCekLoginRepository(database).GetBySession(1, 1, sid); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("expected cek_login deleted after close mode, got err=%v", err)
	}
	testutil.SeedPeserta(t, database, 2, 1, 1, 1, "p2", "Siswa 2")
	cockpit := func() map[int]string {
		t.Helper()
		resp := doJSON(t, app, "GET", fmt.Sprintf("/api/supervisor/cockpit?session_id=%d", sid), nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("cockpit status = %d", resp.StatusCode)
		}
		data, _ := decodeJSON(t, resp)["data"].(map[string]interface{})
		states := make(map[int]string)
		for _, entry := range data["students"].([]interface{}) {
			student := entry.(map[string]interface{})
			states[int(student["id"].(float64))] = student["status"].(string)
		}
		return states
	}
	for i := 0; i < 2; i++ {
		if states := cockpit(); states[1] != "closed_no_submission" || states[2] != "not_logged_in" {
			t.Fatalf("cockpit after closing without an answer: got %+v", states)
		}
	}
	if _, err := database.Exec("INSERT INTO cek_login(tenant_id,peserta_id,session_id,mapel_id,ruang_id,login_time) VALUES(1,1,?,1,1,CURRENT_TIMESTAMP)", sid); err != nil {
		t.Fatal(err)
	}
	if states := cockpit(); states[1] != "in_progress" {
		t.Fatalf("a new live attempt must take precedence: %+v", states)
	}

}

// The supervisor keeps seeing how often a student left, after an unlock, a device transfer
// and after the student finished.
func TestRoomStatusKeepsExits(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "admin")
	defer cleanup()
	app.Get("/api/supervisor/room-status", GetRoomStatus)
	sid := seedContentGraph(t, database, defaultTenant1Seed("ct-exits"))
	repo := repository.NewCekLoginRepository(database)
	leave := func(times int) {
		t.Helper()
		for range times {
			if _, err := repo.IncrementInfraction(1, 1, sid); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := func(when string, n int) {
		t.Helper()
		if got := roomStatusOf(t, app)[1].TabSwitches; got != n {
			t.Fatalf("%s: %d exits, want %d", when, got, n)
		}
	}
	leave(3)
	if err := repo.Unlock(1, 1, sid); err != nil {
		t.Fatal(err)
	}
	want("after unlock", 3)
	leave(1)
	if _, err := database.Exec(`INSERT INTO cek_login_history(tenant_id,peserta_id,session_id,attempt_status,exit_total) VALUES(1,1,?,'transferred',4)`, sid); err != nil {
		t.Fatal(err)
	}
	want("after device transfer", 4)
	if _, err := database.Exec(`INSERT INTO cek_login_history(tenant_id,peserta_id,session_id,attempt_status,exit_total) SELECT tenant_id,peserta_id,session_id,'submitted',exit_total FROM cek_login;
		DELETE FROM cek_login`); err != nil {
		t.Fatal(err)
	}
	want("after finishing", 4)
}
