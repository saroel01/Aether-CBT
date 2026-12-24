package handlers

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/xuri/excelize/v2"

	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

const (
	physics   = 3
	biology   = 4
	geography = 5
)

type tryoutSchool struct {
	*sharedSchool
	packages map[int]int // subject to package
}

// Students 12, 21 and 22 are in XI-1 (class 2), 13 in XI-2 (class 3).
func newTryoutSchool(t *testing.T) *tryoutSchool {
	s := &tryoutSchool{sharedSchool: newSharedSchool(t), packages: map[int]int{}}
	for _, app := range []*fiber.App{s.admin, s.bu, s.pak} {
		RegisterTryoutRoutes(app)
	}
	for id := 21; id < 23; id++ {
		testutil.SeedPeserta(t, s.d, id, 1, 2, 1, fmt.Sprintf("S-%d", id), fmt.Sprintf("Siswa %d", id))
	}
	for id, name := range map[int]string{physics: "Fisika", biology: "Biologi", geography: "Geografi"} {
		testutil.SeedMapel(t, s.d, id, 1, name, name[:3])
	}
	for _, subject := range []int{2, physics, biology, geography} {
		s.packages[subject] = 100 + subject
		s.exec(`INSERT INTO soal_package(id,tenant_id,nama,package_uuid,entry_path,answer_key_status) VALUES(?,1,?,?,'index.html','full')`,
			100+subject, fmt.Sprintf("Soal %d", subject), fmt.Sprintf("tryout-%d", subject))
	}
	return s
}

func (s *tryoutSchool) part(subject int, start time.Time, minutes int, elective bool) map[string]any {
	return map[string]any{"subject_id": subject, "package_id": s.packages[subject], "start_at": start.Format(time.RFC3339), "minutes": minutes, "elective": elective}
}

func (s *tryoutSchool) create(name string, classes []int, parts ...map[string]any) (int, int, string) {
	s.Helper()
	var out struct{ ID int }
	status, raw := s.call(s.admin, "POST", "/admin/tryouts", map[string]any{"name": name, "class_ids": classes, "parts": parts}, nil, "", &out)
	return out.ID, status, raw
}

func (s *tryoutSchool) book(app *fiber.App, prefix string, id int) (b tryoutBook) {
	s.Helper()
	s.want(200)(s.call(app, "GET", fmt.Sprintf("%s/tryouts/%d", prefix, id), nil, nil, "", &b))
	return
}

func (s *tryoutSchool) choose(student int, subjects ...int) (int, string) {
	s.Helper()
	return s.call(s.admin, "PUT", "/admin/electives", map[string]any{"changes": []any{map[string]any{"student_id": student, "subject_ids": subjects}}}, nil, "", nil)
}

func (s *tryoutSchool) result(session, student int, score float64) {
	s.Helper()
	s.exec(`INSERT INTO hasil_tes(tenant_id,peserta_id,mapel_id,exam_session_id,skor,skor_maks,status,validasi,analysis_class_id)
 SELECT 1,?,e.mapel_id,s.id,?,100,'submitted',?,(SELECT kelas_id FROM peserta WHERE id=?) FROM exam_session s JOIN exam e ON e.id=s.exam_id WHERE s.id=?`,
		student, score, fmt.Sprintf("v%d-%d", session, student), student, session)
}

func (b tryoutBook) student(id int) tryoutStudent {
	i := slices.IndexFunc(b.Students, func(s tryoutStudent) bool { return s.ID == id })
	if i < 0 {
		return tryoutStudent{}
	}
	return b.Students[i]
}

func TestTryoutFromScheduleToRanking(t *testing.T) {
	s := newTryoutSchool(t)
	s.want(200)(s.choose(12, physics))
	s.want(200)(s.choose(21, biology))
	s.want(200)(s.choose(13, physics))
	now := time.Now()
	id, status, body := s.create("Tryout 1", []int{2, 3},
		s.part(2, now, 60, false),
		s.part(physics, now.Add(3*time.Hour), 60, true),
		s.part(biology, now.Add(3*time.Hour), 60, true)) // The same hour is fine: nobody takes both.
	if status != 200 {
		t.Fatalf("create: %d %s", status, body)
	}
	b := s.book(s.admin, "/admin", id)
	if len(b.Tryout.Parts) != 3 || b.Tryout.State != "running" || len(b.Tryout.Token) != 6 {
		t.Fatalf("tryout = %+v", b.Tryout)
	}
	math, phys, bio := b.Tryout.Parts[0], b.Tryout.Parts[1], b.Tryout.Parts[2]
	if math.Expected != 4 || phys.Expected != 2 || bio.Expected != 1 {
		t.Errorf("expected = %d, %d, %d", math.Expected, phys.Expected, bio.Expected)
	}
	if n := s.count(`SELECT count(DISTINCT token) FROM exam_session WHERE tryout_id=?`, id); n != 1 {
		t.Errorf("%d tokens", n)
	}

	repo := repository.NewExamSessionRepository(s.d)
	for _, c := range []struct {
		student, session int
		want             bool
	}{{12, math.SessionID, true}, {22, math.SessionID, true}, {12, phys.SessionID, true}, {21, phys.SessionID, false}, {22, phys.SessionID, false}, {21, bio.SessionID, true}, {14, math.SessionID, false}} {
		if ok, err := repo.ParticipantEligible(1, c.student, c.session); err != nil || ok != c.want {
			t.Errorf("student %d in session %d = %v, %v", c.student, c.session, ok, err)
		}
	}
	// Whoever helps in the room sees only who takes the elective.
	if list, err := fetchScopedRoomStatus(1, 1, phys.SessionID, true); err != nil || len(list) != 2 {
		t.Errorf("room list of the elective: %d students, %v", len(list), err)
	}

	// A student in the middle of nothing due is still led into the tryout.
	resolved := resolveSessionForToken(1, b.Tryout.Token)
	if got := resolved.sessionFor(1, 21); got == nil || got.ID != math.SessionID {
		t.Errorf("student 21 enters %+v", got)
	}

	for student, score := range map[int]float64{12: 80, 21: 80, 13: 60, 22: 50} {
		s.result(math.SessionID, student, score)
	}
	s.result(phys.SessionID, 12, 70)
	s.result(phys.SessionID, 13, 90)
	s.exec(`UPDATE exam_session SET waktu_mulai=datetime('now','-3 hours'),waktu_selesai=datetime('now','-2 hours') WHERE tryout_id=?`, id)
	b = s.book(s.admin, "/admin", id)
	a, m, c, d := b.student(12), b.student(21), b.student(13), b.student(22)
	if a.Rank != 1 || c.Rank != 1 || a.ClassRank != 1 || c.ClassRank != 1 || *a.Average != 75 {
		t.Errorf("equal averages share a rank: %+v %+v", a, c)
	}
	if m.Average != nil || m.Rank != 0 || m.Taken != 1 || m.Scores[1].State != "absent" {
		t.Errorf("a missing part is not a zero: %+v", m)
	}
	if d.Rank != 3 || d.ClassRank != 2 || !b.MixedElectives || b.Ranked != 3 {
		t.Errorf("student without electives: %+v, mixed %v, ranked %d", d, b.MixedElectives, b.Ranked)
	}

	// A later change of electives leaves an old tryout alone.
	s.want(200)(s.choose(12, biology))
	if got := s.book(s.admin, "/admin", id).student(12); len(got.Scores) != 2 || got.Rank != 1 {
		t.Errorf("history changed: %+v", got)
	}

	// Teachers see their own classes with the same ranks, and no token.
	mine := s.book(s.bu, "/teacher", id)
	if len(mine.Students) != 4 || mine.Tryout.Token != "" || mine.student(22).Rank != 3 {
		t.Errorf("teacher sees %d students, token %q", len(mine.Students), mine.Tryout.Token)
	}
	if status, _ := s.call(s.pak, "GET", fmt.Sprintf("/teacher/tryouts/%d", id), nil, nil, "", nil); status != 404 {
		t.Errorf("a teacher of other classes gets %d", status)
	}

	raw := s.want(200)(s.call(s.admin, "GET", fmt.Sprintf("/admin/tryouts/%d/scores/xlsx", id), nil, nil, "", nil))
	book, err := excelize.OpenReader(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	rows, _ := book.GetRows("Rekap tryout")
	if len(rows) != 8 || !slices.Contains(rows[3], "Fisika") || !strings.Contains(strings.Join(rows[7], "|"), "Belum lengkap, 1 dari 2 mapel") {
		t.Errorf("sheet = %v", rows)
	}

	// Nobody owes a tryout, so it never turns up as a missed exam.
	if missing, err := service.NewMakeupService(s.d).Missing(t.Context(), 1); err != nil || len(missing) != 0 {
		t.Errorf("missing = %+v, %v", missing, err)
	}
	if status, _ := s.call(s.admin, "DELETE", fmt.Sprintf("/admin/tryouts/%d", id), nil, nil, "", nil); status != 409 {
		t.Errorf("deleting a tryout with results = %d", status)
	}
}

func TestTryoutChecksItsSchedule(t *testing.T) {
	s := newTryoutSchool(t)
	now := time.Now().Add(time.Hour)
	refuse := func(want string, classes []int, parts ...map[string]any) {
		t.Helper()
		if _, status, body := s.create("Tryout", classes, parts...); status != 422 || !strings.Contains(body, want) {
			t.Errorf("want %q, got %d %s", want, status, body)
		}
	}
	refuse("berimpit", []int{2}, s.part(2, now, 60, false), s.part(physics, now.Add(65*time.Minute), 60, true))
	refuse("dua kali", []int{2}, s.part(2, now, 60, false), s.part(2, now.Add(3*time.Hour), 60, false))
	refuse("sudah lewat", []int{2}, s.part(2, now.Add(-3*time.Hour), 60, false))
	refuse("minimal satu kelas", nil, s.part(2, now, 60, false))
	wrong := s.part(physics, now, 60, false)
	wrong["package_id"] = 9999
	refuse("Pilih soal", []int{2}, wrong)
	if n := s.count(`SELECT count(*) FROM exam_session WHERE tryout_id IS NOT NULL`); n != 0 {
		t.Fatalf("%d parts left behind", n)
	}

	// Two electives in one hour, then a student who wants both.
	s.want(200)(s.choose(12, physics))
	id, status, body := s.create("Tryout", []int{2}, s.part(physics, now, 60, true), s.part(biology, now, 60, true))
	if status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	if status, body := s.choose(12, physics, biology); status != 422 || !strings.Contains(body, "Siswa XI-1") {
		t.Errorf("clashing electives: %d %s", status, body)
	}
	if n := s.count(`SELECT count(*) FROM peserta_mapel_pilihan WHERE peserta_id=12`); n != 1 {
		t.Errorf("a refused choice was stored: %d", n)
	}
	// Until the parts are over the list follows the choices.
	s.want(200)(s.choose(12, biology))
	if b := s.book(s.admin, "/admin", id); b.Tryout.Parts[0].Expected != 0 || b.Tryout.Parts[1].Expected != 1 {
		t.Errorf("parts = %+v", b.Tryout.Parts)
	}
}

func TestTryoutChangesAfterItStarted(t *testing.T) {
	s := newTryoutSchool(t)
	now := time.Now()
	var options struct {
		Classes, Subjects []tryoutClass
		Packages          []tryoutPackage
	}
	s.want(200)(s.call(s.admin, "GET", "/admin/tryouts/options", nil, nil, "", &options))
	if len(options.Packages) != 6 || !options.Packages[0].Scored || !slices.ContainsFunc(options.Subjects, func(m tryoutClass) bool { return m.Name == "Fisika" }) {
		t.Errorf("options = %+v", options)
	}
	id, status, body := s.create("Tryout", []int{2}, s.part(2, now, 60, false), s.part(physics, now.Add(3*time.Hour), 60, false))
	if status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	path := fmt.Sprintf("/admin/tryouts/%d", id)
	before := s.book(s.admin, "/admin", id).Tryout
	first := s.part(2, now.Add(24*time.Hour), 10, false) // ignored: this part is running
	first["session_id"] = before.Parts[0].SessionID
	second := s.part(physics, now.Add(5*time.Hour), 90, false)
	second["session_id"] = before.Parts[1].SessionID
	change := func(classes []int, parts ...map[string]any) (int, string) {
		return s.call(s.admin, "PUT", path, map[string]any{"name": "Tryout A", "class_ids": classes, "parts": parts}, nil, "", nil)
	}
	s.want(200)(change([]int{2, 3}, first, second, s.part(geography, now.Add(8*time.Hour), 30, false)))
	after := s.book(s.admin, "/admin", id).Tryout
	if after.Name != "Tryout A" || len(after.Parts) != 3 || len(after.Classes) != 2 || after.Parts[0].Minutes != 60 || !after.Parts[0].StartAt.Equal(before.Parts[0].StartAt) ||
		after.Parts[1].SessionID != before.Parts[1].SessionID || after.Parts[1].Minutes != 90 || after.Parts[2].Expected != 4 {
		t.Errorf("after = %+v", after)
	}
	if status, body := change([]int{2, 3}, second); status != 422 || !strings.Contains(body, "tidak bisa dihapus") {
		t.Errorf("removing a running part: %d %s", status, body)
	}
	if status, _ := change([]int{3}, first, second); status != 422 {
		t.Errorf("removing a class of a running part: %d", status)
	}
	s.want(200)(change([]int{2, 3}, first, second)) // drops geography, not begun

	extend := func(minutes int) (int, string) {
		return s.call(s.admin, "POST", fmt.Sprintf("%s/parts/%d/extend", path, before.Parts[0].SessionID), map[string]int{"minutes": minutes}, nil, "", nil)
	}
	s.want(200)(extend(10))
	if p := s.book(s.admin, "/admin", id).Tryout.Parts[0]; p.Minutes != 70 || p.EndAt.Sub(before.Parts[0].EndAt) != 10*time.Minute {
		t.Errorf("extended = %+v", p)
	}

	// One new token for every part, whichever page asks for it.
	s.want(200)(s.call(s.admin, "POST", path+"/token", nil, nil, "", nil))
	rotated := s.book(s.admin, "/admin", id).Tryout.Token
	if rotated == before.Token || s.count(`SELECT count(*) FROM exam_session WHERE tryout_id=? AND deleted_at IS NULL AND token<>?`, id, rotated) != 0 {
		t.Errorf("token %q after %q", rotated, before.Token)
	}
	// The ordinary schedule page leaves the parts alone.
	s.admin.Delete("/sessions/:id", RegularSessionOnly, DeleteExamSession)
	if status, body := s.call(s.admin, "DELETE", fmt.Sprintf("/sessions/%d", before.Parts[1].SessionID), nil, nil, "", nil); status != 409 || !strings.Contains(body, "Tryout") {
		t.Errorf("schedule page: %d %s", status, body)
	}
	s.want(200)(s.call(s.admin, "DELETE", path, nil, nil, "", nil)) // Nobody opened it yet.
	if n := s.count(`SELECT count(*) FROM exam_session WHERE tryout_id=? AND deleted_at IS NULL`, id); n != 0 {
		t.Errorf("%d parts remain", n)
	}
}

func TestElectivesTravelThroughExcel(t *testing.T) {
	s := newTryoutSchool(t)
	s.want(200)(s.choose(12, physics))
	raw := s.want(200)(s.call(s.admin, "GET", "/admin/electives/xlsx", nil, nil, "", nil))
	book, err := excelize.OpenReader(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	rows, _ := book.GetRows(electiveSheet)
	row := slices.IndexFunc(rows, func(r []string) bool { return r[0] == "S-21" }) + 1
	if row < 2 || !strings.Contains(raw, "PK") {
		t.Fatalf("rows = %v", rows)
	}
	send := func() (int, string) {
		var b bytes.Buffer
		if err := book.Write(&b); err != nil {
			t.Fatal(err)
		}
		return s.call(s.admin, "POST", "/admin/electives/xlsx", nil, b.Bytes(), "pilihan.xlsx", nil)
	}
	_ = book.SetCellStr(electiveSheet, fmt.Sprintf("D%d", row), " biologi ")
	_ = book.SetCellStr(electiveSheet, fmt.Sprintf("E%d", row), "Geografi")
	s.want(200)(send())
	if n := s.count(`SELECT count(*) FROM peserta_mapel_pilihan WHERE (peserta_id=21 AND mapel_id IN (4,5)) OR (peserta_id=12 AND mapel_id=3)`); n != 3 {
		t.Errorf("%d choices stored", n)
	}
	_ = book.SetCellStr(electiveSheet, fmt.Sprintf("D%d", row), "Biolgi")
	if status, body := send(); status != 422 || !strings.Contains(body, fmt.Sprintf("baris %d", row)) || !strings.Contains(body, "Biolgi") {
		t.Errorf("typo: %d %s", status, body)
	}
}
