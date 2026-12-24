package handlers

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

// Students outside every room of the exam are invisible to supervisors, so the whole-exam
// view must name them and tell whether they can enter.
func TestSessionLiveNamesStudentsOutsideTheRooms(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "admin")
	defer cleanup()
	app.Get("/live/:id", GetSessionLive)
	sid := seedContentGraph(t, database, defaultTenant1Seed("live"))
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := database.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	testutil.SeedRuang(t, database, 2, 1, "Ruang lain")
	testutil.SeedKelas(t, database, 2, 1, "Kelas lain")
	testutil.SeedPeserta(t, database, 2, 1, 1, 1, "p2", "Tanpa Ruang")
	testutil.SeedPeserta(t, database, 3, 1, 1, 2, "p3", "Ruang Lain")
	testutil.SeedPeserta(t, database, 4, 1, 2, 1, "p4", "Bukan Peserta")
	exec("UPDATE peserta SET ruang_id=NULL WHERE id=2")
	exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sid)

	repo := repository.NewExamSessionRepository(database)
	check := func(name string, want map[int]string, enters map[int]bool) {
		t.Helper()
		resp := doJSON(t, app, "GET", fmt.Sprintf("/live/%d", sid), nil)
		defer resp.Body.Close()
		var out struct {
			Data struct{ Students []LiveStudentStatus }
		}
		if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&out) != nil || len(out.Data.Students) != len(want) {
			t.Fatalf("%s: %d %+v", name, resp.StatusCode, out)
		}
		for _, s := range out.Data.Students {
			if s.Placement != want[s.ID] {
				t.Errorf("%s: student %d placement %q, want %q", name, s.ID, s.Placement, want[s.ID])
			}
			if ok, err := repo.ParticipantEligible(1, s.ID, sid); err != nil || ok != enters[s.ID] {
				t.Errorf("%s: student %d enters=%v err=%v", name, s.ID, ok, err)
			}
		}
	}
	all := map[int]bool{1: true, 2: true, 3: true}
	check("no rooms", map[int]string{1: "", 2: placementNoRoom, 3: ""}, all)
	exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,1)", sid)
	// A single room also takes in the student without one.
	check("one room", map[int]string{1: "", 2: "", 3: placementOtherRoom}, map[int]bool{1: true, 2: true})
	testutil.SeedRuang(t, database, 3, 1, "Ruang C")
	exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,3)", sid)
	check("two rooms", map[int]string{1: "", 2: placementNoRoom, 3: placementOtherRoom}, map[int]bool{1: true})

	exec("UPDATE exam_session SET tenant_id=(SELECT id FROM tenants WHERE id<>1 LIMIT 1) WHERE id=? AND EXISTS(SELECT 1 FROM tenants WHERE id<>1)", sid)
	exec("UPDATE exam_session SET status='draft' WHERE id=?", sid)
	if r := doJSON(t, app, "GET", fmt.Sprintf("/live/%d", sid), nil); r.StatusCode != 404 {
		t.Fatalf("draft: %d", r.StatusCode)
	}
}

// The kind follows the exam to the student's list, the recap and its files.
func TestExamKindReachesStudentAndRecap(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "admin")
	defer cleanup()
	app.Post("/exams", CreateExam)
	app.Put("/exams/:id", UpdateExam)
	app.Get("/results", ListExamResults)
	app.Get("/export/:format", ExportResultsByFormat)
	sid := seedContentGraph(t, database, defaultTenant1Seed("kind"))
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := database.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	read := func(method, path, body string, status int) string {
		t.Helper()
		resp := doJSON(t, app, method, path, strings.NewReader(body))
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != status {
			t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, b)
		}
		return string(b)
	}
	if body := read("POST", "/exams", `{"mapel_id":1,"nama":"Biasa"}`, 200); !strings.Contains(body, `"jenis":"semester"`) {
		t.Fatal(body)
	}
	read("POST", "/exams", `{"mapel_id":1,"jenis":"kuis"}`, 400)
	if body := read("PUT", "/exams/1", `{"mapel_id":1,"soal_package_id":10,"nama":"=Bab 1","jenis":"ulangan"}`, 200); !strings.Contains(body, `"jenis":"ulangan"`) {
		t.Fatal(body)
	}
	// A client that does not know the kinds must not turn a quiz back into a semester exam.
	if body := read("PUT", "/exams/1", `{"mapel_id":1,"soal_package_id":10,"nama":"=Bab 1"}`, 200); !strings.Contains(body, `"jenis":"ulangan"`) {
		t.Fatal(body)
	}
	exec(`INSERT INTO hasil_tes(tenant_id,peserta_id,mapel_id,exam_session_id,skor,skor_maks,status) VALUES(1,1,1,?,8,10,'submitted')`, sid)
	if body := read("GET", "/results?jenis=ulangan", "", 200); !strings.Contains(body, `"jenis":"ulangan"`) || !strings.Contains(body, `=Bab 1`) {
		t.Fatal(body)
	}
	if body := read("GET", "/results?jenis=tryout", "", 200); strings.Contains(body, `"no_id"`) {
		t.Fatal(body)
	}
	csv := read("GET", "/export/csv?jenis=ulangan", "", 200)
	if !strings.Contains(csv, "RUANG,JENIS,NAMA_UJIAN,GELOMBANG") || !strings.Contains(csv, "Ulangan harian,'=Bab 1,") {
		t.Fatal(csv)
	}
	for _, format := range []string{"xlsx", "pdf"} {
		if len(read("GET", "/export/"+format, "", 200)) < 500 {
			t.Fatal(format)
		}
	}
}
