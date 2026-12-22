package handlers

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

var makeupNow = time.Date(2026, 6, 10, 3, 0, 0, 0, time.UTC)

// Yesterday: Kimia (exam 1) and Geografi (exam 2) for one class of four.
// Ani sat both. Budi missed both. Citra opened Kimia but nothing arrived.
// Doni sat Kimia and his Geografi answers await a decision.
func seedMakeup(t *testing.T) (*sql.DB, *service.MakeupService) {
	t.Helper()
	database, cleanup := testutil.NewMigratedDB(t)
	t.Cleanup(cleanup)
	previous := db.DB
	db.DB = database
	t.Cleanup(func() { db.DB = previous })

	testutil.SeedTenant(t, database, 1, "default", "Default")
	testutil.SeedKelas(t, database, 1, 1, "XII 1")
	testutil.SeedRuang(t, database, 1, 1, "Ruang 1")
	testutil.SeedRuang(t, database, 2, 1, "Ruang 2")
	for id, name := range map[int]string{1: "Ani", 2: "Budi", 3: "Citra", 4: "Doni"} {
		testutil.SeedPeserta(t, database, id, 1, 1, 1, "00"+string(rune('0'+id)), name)
	}
	testutil.SeedMapel(t, database, 1, 1, "Kimia", "KIM")
	testutil.SeedMapel(t, database, 2, 1, "Geografi", "GEO")
	testutil.SeedSoalPackage(t, database, 1, 1, "Kimia", "uk")
	testutil.SeedSoalPackage(t, database, 2, 1, "Geografi", "ug")
	testutil.SeedExam(t, database, 1, 1, 1, intPtr(1))
	testutil.SeedExam(t, database, 2, 1, 2, intPtr(2))
	testutil.SeedExamSession(t, database, 1, 1, 1, "2026-06-09 01:00:00", "2026-06-09 02:30:00", "AAAAAA", "terjadwal")
	testutil.SeedExamSession(t, database, 2, 1, 2, "2026-06-09 03:00:00", "2026-06-09 04:30:00", "BBBBBB", "selesai")
	makeupExec(t, database,
		`INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(1,1),(2,1)`,
		`INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(1,1),(2,1)`,
		`INSERT INTO hasil_tes(tenant_id,peserta_id,mapel_id,exam_session_id,skor,skor_maks,status,validasi)
		 VALUES(1,1,1,1,8,10,'submitted','a1'),(1,1,2,2,8,10,'submitted','a2'),(1,4,1,1,8,10,'submitted','d1'),(1,3,2,2,8,10,'submitted','c2')`,
		`INSERT INTO cek_login(tenant_id,peserta_id,mapel_id,session_id,attempt_token,login_time) VALUES(1,3,1,1,'tc','2026-06-09 01:05:00')`,
		`INSERT INTO submission_intake(receipt_id,tenant_id,peserta_id,no_id,session_id,attempt_token,validasi,payload_sha256,detail_xml,status,submitted_at)
		 VALUES('r4',1,4,'004',2,'td','d2','x','','pending_review','2026-06-09 04:50:00')`,
	)
	svc := service.NewMakeupService(database)
	svc.Now = func() time.Time { return makeupNow }
	return database, svc
}

func makeupExec(t *testing.T, database *sql.DB, statements ...string) {
	t.Helper()
	for _, statement := range statements {
		if _, err := database.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
}

func createMakeup(t *testing.T, svc *service.MakeupService, rooms ...int) []service.MakeupSitting {
	t.Helper()
	in := service.MakeupRequest{Start: makeupNow.Add(24 * time.Hour), BreakMinutes: 30, RoomIDs: rooms, ExamIDs: []int{1, 2}}
	plan, err := svc.Plan(context.Background(), 1, in)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	in.Digest = plan.Digest
	if err := svc.Create(context.Background(), 1, 9, in); err != nil {
		t.Fatalf("create: %v", err)
	}
	sittings, err := svc.Sittings(context.Background(), 1)
	if err != nil {
		t.Fatalf("sittings: %v", err)
	}
	return sittings
}

func TestMakeupFindsStudentsWhoStillOweAnExam(t *testing.T) {
	_, svc := seedMakeup(t)
	missing, err := svc.Missing(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 2 || missing[0].Subject != "Geografi" || missing[1].Subject != "Kimia" {
		t.Fatalf("exams = %+v", missing)
	}
	geografi, kimia := missing[0], missing[1]
	if len(geografi.Students) != 1 || geografi.Students[0].Name != "Budi" || geografi.Waiting != 1 {
		t.Errorf("Geografi = %+v", geografi)
	}
	if len(kimia.Students) != 2 ||
		kimia.Students[0].Name != "Budi" || kimia.Students[0].Reason != service.MakeupAbsent ||
		kimia.Students[1].Name != "Citra" || kimia.Students[1].Reason != service.MakeupNoScore {
		t.Errorf("Kimia = %+v", kimia)
	}
}

func TestMakeupIgnoresExamsThatAreNotFinishedHere(t *testing.T) {
	for name, change := range map[string]string{
		"running or later":   `UPDATE exam_session SET waktu_selesai='2026-06-10 02:58:00', status='aktif' WHERE id=1`,
		"cancelled":          `UPDATE exam_session SET status='dibatalkan' WHERE id=1`,
		"another later wave": `INSERT INTO exam_session(id,tenant_id,exam_id,waktu_mulai,waktu_selesai,token,status) VALUES(7,1,1,'2026-06-12 01:00:00','2026-06-12 02:00:00','CCCCCC','terjadwal'); INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(7,1)`,
		"on another server": `INSERT INTO exam_handoff_peer(tenant_id,id,name,public_key,paired_by) VALUES(1,'` + sixtyFour + `','B','k',1);
		 INSERT INTO exam_handoff(id,tenant_id,session_id,peer_id,direction,state,snapshot_digest) VALUES('h',1,1,'` + sixtyFour + `','source','assigned','` + sixtyFour + `')`,
	} {
		t.Run(name, func(t *testing.T) {
			database, svc := seedMakeup(t)
			makeupExec(t, database, change)
			missing, err := svc.Missing(context.Background(), 1)
			if err != nil {
				t.Fatal(err)
			}
			if len(missing) != 1 || missing[0].Subject != "Geografi" {
				t.Errorf("exams = %+v", missing)
			}
		})
	}
}

const sixtyFour = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestMakeupLinksOnlyItsStudents(t *testing.T) {
	database, svc := seedMakeup(t)
	sittings := createMakeup(t, svc, 2)
	// Budi owes both exams, so they cannot run together.
	if len(sittings) != 2 {
		t.Fatalf("sittings = %+v", sittings)
	}
	if gap := sittings[1].Start.Sub(sittings[0].End); gap != 30*time.Minute {
		t.Errorf("gap = %v", gap)
	}
	if missing, err := svc.Missing(context.Background(), 1); err != nil || len(missing) != 1 || len(missing[0].Students) != 0 {
		t.Errorf("only Doni's undecided answers should remain: %+v, %v", missing, err)
	}

	repo := repository.NewExamSessionRepository(database)
	for _, sitting := range sittings {
		allowed := map[string]bool{}
		for _, seat := range sitting.Students {
			allowed[seat.Name] = true
		}
		for id, name := range map[int]string{1: "Ani", 2: "Budi", 3: "Citra", 4: "Doni"} {
			got, err := repo.ParticipantEligible(1, id, sitting.ID)
			if err != nil || got != allowed[name] {
				t.Errorf("%s in %s: eligible = %v, %v", name, sitting.Name, got, err)
			}
		}
	}

	// Citra's forgotten attempt was archived, so she can start in the makeup room.
	kimia := sittings[0]
	start, err := repository.NewCekLoginRepository(database).StartWithContent(1, 3, kimia.ID, "pc", "att", "tok", "content")
	if err != nil || start.Resumed {
		t.Fatalf("start = %+v, %v", start, err)
	}
	var room int
	if err := database.QueryRow(`SELECT ruang_id FROM cek_login WHERE peserta_id=3`).Scan(&room); err != nil || room != 2 {
		t.Errorf("attempt room = %d, %v", room, err)
	}
	if err := svc.Cancel(context.Background(), 1, kimia.ID); err == nil {
		t.Error("a sitting in use must not be cancelled")
	}
	if err := svc.Cancel(context.Background(), 1, sittings[1].ID); err != nil {
		t.Errorf("cancel unused sitting: %v", err)
	}
	if missing, err := svc.Missing(context.Background(), 1); err != nil || len(missing[0].Students) != 1 {
		t.Errorf("Budi should be missing again: %+v, %v", missing, err)
	}
}

func TestMakeupRefusesStalePlanAndClashes(t *testing.T) {
	database, svc := seedMakeup(t)
	in := service.MakeupRequest{Start: makeupNow.Add(time.Hour), RoomIDs: []int{2}, ExamIDs: []int{1}, Digest: "lama"}
	if refusal, ok := service.IsMakeupError(svc.Create(context.Background(), 1, 9, in)); !ok || !refusal.Changed {
		t.Errorf("stale digest accepted: %+v", refusal)
	}
	testutil.SeedExamSession(t, database, 8, 1, 2, "2026-06-10 04:10:00", "2026-06-10 05:00:00", "DDDDDD", "terjadwal")
	makeupExec(t, database, `INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(8,1)`, `INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(8,1)`)
	if _, err := svc.Plan(context.Background(), 1, in); err == nil {
		t.Error("students with another exam at that time were accepted")
	}
	in.RoomIDs = []int{1}
	if _, err := svc.Plan(context.Background(), 1, in); err == nil {
		t.Error("a room in use was accepted")
	}
	in.Start = makeupNow.Add(-time.Hour)
	if _, err := svc.Plan(context.Background(), 1, in); err == nil {
		t.Error("a past start was accepted")
	}
	in.Start, in.RoomIDs = makeupNow.Add(5*time.Hour), []int{99}
	if _, err := svc.Plan(context.Background(), 1, in); err == nil {
		t.Error("an unknown room was accepted")
	}
}

// Two exams without a shared student run in one room, under one token.
func TestMakeupMixedRoomIsOneDuty(t *testing.T) {
	database, svc := seedMakeup(t)
	makeupExec(t, database, `INSERT INTO hasil_tes(tenant_id,peserta_id,mapel_id,exam_session_id,skor,skor_maks,status,validasi)
	 VALUES(1,2,1,1,8,10,'submitted','b1')`) // now Budi owes Geografi only, Citra owes Kimia only
	sittings := createMakeup(t, svc, 1)
	if len(sittings) != 1 || len(sittings[0].Students) != 2 {
		t.Fatalf("sittings = %+v", sittings)
	}
	lead := sittings[0].ID

	var duties int
	var subject string
	if err := database.QueryRow(`SELECT COUNT(*), MAX(subject) FROM staffing_wave WHERE session_id NOT IN (1,2)`).Scan(&duties, &subject); err != nil ||
		duties != 1 || subject != "Geografi, Kimia" {
		t.Errorf("duties = %d %q, %v", duties, subject, err)
	}

	students, err := fetchScopedRoomStatus(1, 1, lead, true)
	if err != nil || len(students) != 2 {
		t.Fatalf("room = %+v, %v", students, err)
	}
	subjects := map[string]string{}
	sessions := map[int]bool{}
	for _, s := range students {
		subjects[s.NamaPeserta] = *s.NamaMapel
		sessions[*s.SessionID] = true
	}
	if subjects["Budi"] != "Geografi" || subjects["Citra"] != "Kimia" || len(sessions) != 2 {
		t.Errorf("subjects = %v, sessions = %v", subjects, sessions)
	}
	if other, err := fetchScopedRoomStatus(1, 2, lead, true); err != nil || len(other) != 0 {
		t.Errorf("other room = %+v, %v", other, err)
	}

	scope := documentScope{tenant: 1, room: 1}
	roster, err := scope.roster(database, lead)
	if err != nil || len(roster) != 2 || roster[0].Class != "XII 1 · Geografi" {
		t.Errorf("attendance = %+v, %v", roster, err)
	}
	waves, err := scope.availableWaves(database, lead, true)
	if err != nil || len(waves) != 1 || waves[0].Empty || waves[0].Subject != "Geografi, Kimia" {
		t.Errorf("document = %+v, %v", waves, err)
	}

	// One token leads each student to the right exam.
	repo := repository.NewExamSessionRepository(database)
	sharing, err := repo.FindByToken(1, sittings[0].Token)
	if err != nil || len(sharing) != 2 {
		t.Fatalf("sessions for token = %+v, %v", sharing, err)
	}
	resolved := resolvedSession{session: &sharing[0], alternatives: sharing}
	if resolved.sessionFor(1, 2).ExamID != 2 || resolved.sessionFor(1, 3).ExamID != 1 {
		t.Error("a student was led to someone else's exam")
	}
	if _, err := repo.RotateToken(1, lead, "ZZZZZZ"); err != nil {
		t.Fatal(err)
	}
	if sharing, err := repo.FindByToken(1, "ZZZZZZ"); err != nil || len(sharing) != 2 {
		t.Errorf("the new token must cover the whole sitting: %+v, %v", sharing, err)
	}
}
