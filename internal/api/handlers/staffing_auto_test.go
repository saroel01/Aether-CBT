package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

func TestSuggestStaffingConstraintsAndDraftOnly(t *testing.T) {
	app, admin, database, done := newAdminTestApp(t, "admin")
	defer done()
	RegisterStaffingRoutes(app, admin)
	RegisterSchoolRoutes(app, admin)

	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := database.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}

	seed := defaultTenant1Seed("auto-suggest")
	baseStart := time.Now().Add(24 * time.Hour).Truncate(time.Minute)
	seed.mulai = baseStart
	seed.selesai = baseStart.Add(90 * time.Minute)
	seed.status = "terjadwal"
	s1 := seedContentGraph(t, database, seed)
	exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", s1)
	testutil.SeedRuang(t, database, 2, 1, "Ruang 2", "ruang2")
	testutil.SeedRuang(t, database, 3, 1, "Ruang 3", "ruang3")
	exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,1),(?,2),(?,3)", s1, s1, s1)

	// Overlapping session (starts 30 min after s1 starts).
	repo := repository.NewExamSessionRepository(database)
	sOverlap, err := repo.Create(1, repository.SessionInput{
		ExamID: 1, WaktuMulai: baseStart.Add(30 * time.Minute), WaktuSelesai: baseStart.Add(120 * time.Minute),
		Token: "OVL", Status: "terjadwal",
	})
	if err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sOverlap.ID)
	exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,1)", sOverlap.ID)

	// Touching session (starts exactly when s1 ends -> NOT an overlap).
	sTouch, err := repo.Create(1, repository.SessionInput{
		ExamID: 1, WaktuMulai: baseStart.Add(90 * time.Minute), WaktuSelesai: baseStart.Add(180 * time.Minute),
		Token: "TCH", Status: "terjadwal",
	})
	if err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sTouch.ID)
	exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,1)", sTouch.ID)

	// Create 10 active teachers with explicit codes.
	for i := 1; i <= 10; i++ {
		exec("INSERT INTO teacher_account(id,tenant_id,username,name,code,password_hash,active) VALUES(?,1,?,?,?,'-',1)",
			i, fmt.Sprintf("guru%d", i), fmt.Sprintf("Guru Simulasi %02d", i), fmt.Sprintf("G%02d", i))
	}

	postSuggest := func(payload any, wantStatus int) suggestStaffingResponse {
		t.Helper()
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest("POST", "/admin/staffing/suggest", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		res, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var env struct {
			Data  suggestStaffingResponse `json:"data"`
			Error string                  `json:"error"`
		}
		if err := json.NewDecoder(res.Body).Decode(&env); err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != wantStatus {
			t.Fatalf("status=%d want=%d err=%s", res.StatusCode, wantStatus, env.Error)
		}
		return env.Data
	}

	// Publish teacher 1 & 2 on overlapping session -> must be excluded from s1.
	pubBody, _ := json.Marshal(fiber.Map{"session_id": sOverlap.ID, "publish": true, "rooms": []fiber.Map{{"room_id": 1, "teacher1_id": 1, "teacher2_id": 2}}})
	pubRes := doJSON(t, app, "PUT", "/admin/staffing", bytes.NewReader(pubBody))
	pubRes.Body.Close()
	if pubRes.StatusCode != 200 {
		t.Fatalf("publish overlap failed: %d", pubRes.StatusCode)
	}

	// Publish teacher 3 & 4 on touching session -> STILL eligible for s1 (touching is NOT overlap).
	touchBody, _ := json.Marshal(fiber.Map{"session_id": sTouch.ID, "publish": true, "rooms": []fiber.Map{{"room_id": 1, "teacher1_id": 3, "teacher2_id": 4}}})
	touchRes := doJSON(t, app, "PUT", "/admin/staffing", bytes.NewReader(touchBody))
	touchRes.Body.Close()
	if touchRes.StatusCode != 200 {
		t.Fatalf("publish touch failed: %d", touchRes.StatusCode)
	}

	// Assign teacher 5 as piket on s1 -> must be excluded from room invigilation on s1.
	piketRes := doJSON(t, app, "PUT", "/admin/supervisor-schedule/piket", bytes.NewReader([]byte(fmt.Sprintf(`{"session_id":%d,"teacher1_id":5}`, s1))))
	piketRes.Body.Close()
	if piketRes.StatusCode != 200 {
		t.Fatalf("piket failed: %d", piketRes.StatusCode)
	}

	// Case 1: Feasible with manual lock on Room 1 (teacher 6 locked as Pengawas 1), teacher 7 marked unavailable.
	// Remaining pool: teachers {3, 4, 8, 9, 10} = 5 teachers for 5 open slots (Room 1 slot 2, Room 2 x2, Room 3 x2).
	sug := postSuggest(suggestStaffingRequest{
		SessionID:             s1,
		UnavailableTeacherIDs: []int{7},
		LockedRooms:           []staffChoice{{Room: 1, First: 6, Second: 0}},
	}, 200)
	if !sug.Feasible || sug.Summary.RoomsUnfilled != 0 {
		t.Fatalf("expected feasible suggestion, got %+v", sug)
	}
	if sug.Summary.TeachersBusyOverlap != 2 || sug.Summary.TeachersBusyPiket != 1 || sug.Summary.TeachersUnavailable != 1 {
		t.Fatalf("unexpected exclusion counts: %+v", sug.Summary)
	}
	// Verify Room 1 kept locked teacher 6, and NO teacher is 1, 2 (overlap), 5 (piket), or 7 (unavailable), and touching 3 & 4 WERE allowed.
	used := map[int]bool{}
	for _, r := range sug.Rooms {
		if r.RoomID == 1 && (!r.Locked1 || r.Teacher1ID != 6) {
			t.Fatalf("locked manual draft teacher 6 was overwritten: %+v", r)
		}
		if r.Teacher1ID == 0 || r.Teacher2ID == 0 || r.Teacher1ID == r.Teacher2ID {
			t.Fatalf("invalid room pair: %+v", r)
		}
		for _, who := range []int{r.Teacher1ID, r.Teacher2ID} {
			if who == 1 || who == 2 || who == 5 || who == 7 {
				t.Fatalf("excluded teacher %d was assigned in %+v", who, r)
			}
			if used[who] {
				t.Fatalf("duplicate teacher %d in wave", who)
			}
			used[who] = true
		}
	}
	if !used[3] || !used[4] {
		t.Fatalf("touching-session teachers 3 & 4 should be allowed when needed, got used=%v", used)
	}

	// Verify read-only: invigilation table must still have 0 rows for s1.
	var s1Rows int
	if err := database.QueryRow("SELECT count(*) FROM invigilation WHERE session_id=?", s1).Scan(&s1Rows); err != nil || s1Rows != 0 {
		t.Fatalf("suggest must never write to DB, found %d rows (err=%v)", s1Rows, err)
	}

	// Case 2: Shortage — mark teachers 7 & 8 unavailable (only 4 free teachers for 5 slots -> 1 room must stay unfilled with reason).
	shortSug := postSuggest(suggestStaffingRequest{
		SessionID:             s1,
		UnavailableTeacherIDs: []int{7, 8},
		LockedRooms:           []staffChoice{{Room: 1, First: 6, Second: 0}},
	}, 200)
	if shortSug.Feasible || shortSug.Summary.RoomsUnfilled != 1 {
		t.Fatalf("expected infeasible shortage with 1 unfilled room, got %+v", shortSug)
	}
	unfilled := 0
	for _, r := range shortSug.Rooms {
		if r.Teacher1ID == 0 && r.Teacher2ID == 0 && r.Reason != "" {
			unfilled++
		}
	}
	if unfilled != 1 {
		t.Fatalf("expected exactly 1 unfilled room with explicit reason, got %+v", shortSug.Rooms)
	}

	// Case 3: Applying the feasible suggestion through PUT /admin/staffing (draft then publish) succeeds with identical validation.
	applyRooms := make([]staffChoice, 0, len(sug.Rooms))
	for _, r := range sug.Rooms {
		applyRooms = append(applyRooms, staffChoice{Room: r.RoomID, First: r.Teacher1ID, Second: r.Teacher2ID})
	}
	draftBody, _ := json.Marshal(fiber.Map{"session_id": s1, "publish": false, "rooms": applyRooms})
	draftRes := doJSON(t, app, "PUT", "/admin/staffing", bytes.NewReader(draftBody))
	draftRes.Body.Close()
	if draftRes.StatusCode != 200 {
		t.Fatalf("saving proposed draft failed: %d", draftRes.StatusCode)
	}
}

func TestSuggestStaffingLockedConflictsAndPartialContention(t *testing.T) {
	app, admin, database, done := newAdminTestApp(t, "admin")
	defer done()
	RegisterStaffingRoutes(app, admin)
	RegisterSchoolRoutes(app, admin)

	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := database.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}

	seed := defaultTenant1Seed("auto-conflicts")
	baseStart := time.Now().Add(24 * time.Hour).Truncate(time.Minute)
	seed.mulai = baseStart
	seed.selesai = baseStart.Add(90 * time.Minute)
	seed.status = "terjadwal"
	s1 := seedContentGraph(t, database, seed)
	exec("UPDATE ruang SET nama_ruang='Ruang 1' WHERE id=1")
	exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", s1)
	testutil.SeedRuang(t, database, 2, 1, "Ruang 2", "ruang2")
	exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,1),(?,2)", s1, s1)

	repo := repository.NewExamSessionRepository(database)
	sOverlap, err := repo.Create(1, repository.SessionInput{
		ExamID: 1, WaktuMulai: baseStart.Add(15 * time.Minute), WaktuSelesai: baseStart.Add(105 * time.Minute),
		Token: "OV2", Status: "terjadwal",
	})
	if err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sOverlap.ID)
	exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,1)", sOverlap.ID)

	// 8 active teachers + 1 inactive teacher (id=9).
	for i := 1; i <= 8; i++ {
		exec("INSERT INTO teacher_account(id,tenant_id,username,name,code,password_hash,active) VALUES(?,1,?,?,?,'-',1)",
			i, fmt.Sprintf("g%d", i), fmt.Sprintf("Guru %02d", i), fmt.Sprintf("C%02d", i))
	}
	exec("INSERT INTO teacher_account(id,tenant_id,username,name,code,password_hash,active) VALUES(9,1,'g9','Guru Nonaktif','C09','-',0)")

	// Publish teachers 1 & 2 on overlapping session; assign teacher 3 as piket on s1.
	pubBody, _ := json.Marshal(fiber.Map{"session_id": sOverlap.ID, "publish": true, "rooms": []fiber.Map{{"room_id": 1, "teacher1_id": 1, "teacher2_id": 2}}})
	pubRes := doJSON(t, app, "PUT", "/admin/staffing", bytes.NewReader(pubBody))
	pubRes.Body.Close()
	if pubRes.StatusCode != 200 {
		t.Fatalf("publish overlap failed: %d", pubRes.StatusCode)
	}
	pkRes := doJSON(t, app, "PUT", "/admin/supervisor-schedule/piket", bytes.NewReader([]byte(fmt.Sprintf(`{"session_id":%d,"teacher1_id":3}`, s1))))
	pkRes.Body.Close()
	if pkRes.StatusCode != 200 {
		t.Fatalf("piket failed: %d", pkRes.StatusCode)
	}

	suggest := func(req suggestStaffingRequest) suggestStaffingResponse {
		t.Helper()
		raw, _ := json.Marshal(req)
		q := httptest.NewRequest("POST", "/admin/staffing/suggest", bytes.NewReader(raw))
		q.Header.Set("Content-Type", "application/json")
		res, err := app.Test(q, -1)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var env struct {
			Data suggestStaffingResponse `json:"data"`
		}
		if err := json.NewDecoder(res.Body).Decode(&env); err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != 200 {
			t.Fatalf("suggest status=%d", res.StatusCode)
		}
		return env.Data
	}

	// Case A: Plenty of active teachers in tenant (8), but 2 busy overlap (1,2), 1 piket (3),
	// 2 unavailable (7,8), 2 locked in partial rooms (4 in R1, 5 in R2) -> ONLY 1 truly free teacher (6)
	// for 2 partial rooms contending for it!
	contend := suggest(suggestStaffingRequest{
		SessionID:             s1,
		UnavailableTeacherIDs: []int{7, 8},
		LockedRooms: []staffChoice{
			{Room: 1, First: 4, Second: 0},
			{Room: 2, First: 5, Second: 0},
		},
	})
	if contend.Feasible || contend.Summary.RoomsProposed != 1 || contend.Summary.RoomsUnfilled != 1 || contend.Summary.RoomsWithConflict != 0 {
		t.Fatalf("partial contention mismatch: %+v", contend)
	}
	if contend.Rooms[0].Teacher2ID != 6 || contend.Rooms[1].Teacher2ID != 0 || contend.Rooms[1].Reason == "" {
		t.Fatalf("free teacher 6 must fill only one partial room and leave the other with explicit reason: %+v", contend.Rooms)
	}

	// Case B: Locked manual draft with ALL conflict classes (overlap, piket, inactive, unavailable, duplicate across rooms, same teacher twice in one room).
	// Even when both rooms are fully locked (0 empty slots), feasible MUST be false and manual entries MUST be preserved!
	conflicting := suggest(suggestStaffingRequest{
		SessionID:             s1,
		UnavailableTeacherIDs: []int{6},
		LockedRooms: []staffChoice{
			{Room: 1, First: 1, Second: 3}, // 1=overlap, 3=piket
			{Room: 2, First: 9, Second: 6}, // 9=inactive, 6=unavailable
		},
	})
	if conflicting.Feasible || conflicting.Summary.RoomsWithConflict != 2 || len(conflicting.Conflicts) < 4 {
		t.Fatalf("locked conflicts must mark feasible=false and pinpoint all conflicts: %+v", conflicting)
	}
	if conflicting.Rooms[0].Teacher1ID != 1 || conflicting.Rooms[0].Teacher2ID != 3 || conflicting.Rooms[1].Teacher1ID != 9 || conflicting.Rooms[1].Teacher2ID != 6 {
		t.Fatalf("manual entries must be preserved verbatim, got %+v", conflicting.Rooms)
	}

	// Case C: Duplicate teacher locked across Room 1 & Room 2 AND same teacher in slot 1 & 2.
	dup := suggest(suggestStaffingRequest{
		SessionID: s1,
		LockedRooms: []staffChoice{
			{Room: 1, First: 4, Second: 4},
			{Room: 2, First: 4, Second: 5},
		},
	})
	if dup.Feasible || dup.Summary.RoomsWithConflict != 2 {
		t.Fatalf("duplicate locked teacher must be rejected as infeasible on both rooms: %+v", dup)
	}
}
