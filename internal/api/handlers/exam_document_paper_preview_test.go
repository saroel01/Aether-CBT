package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/saroel01/aether-cbt/internal/testutil"
)

func TestExamDocumentPaperPreviewUsesSessionRoster(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "admin")
	defer cleanup()
	sid := seedContentGraph(t, database, defaultTenant1Seed("preview-subset"))
	otherClass := 2
	testutil.SeedKelas(t, database, otherClass, 1, "XI Lain")
	testutil.SeedRuang(t, database, 2, 1, "Ruang Lain", "other")
	testutil.SeedPeserta(t, database, 2, 1, otherClass, 1, "L-002", "Bukan peserta sesi")
	testutil.SeedPeserta(t, database, 3, 1, 1, 2, "L-003", "Peserta ruang lain")
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := database.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sid)
	exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,1)", sid)
	exec("UPDATE exam_session SET waktu_mulai=datetime('now','+1 day'),waktu_selesai=datetime('now','+1 day','+1 hour'), status='terjadwal' WHERE id=?", sid)
	exec("INSERT INTO school_profiles(tenant_id,timezone) VALUES (1,'Asia/Makassar')")
	app.Get("/attendance", ExamDocumentAttendanceForm)
	app.Get("/report", ExamDocumentReportForm)
	call := func(url string, code int) []byte {
		t.Helper()
		resp, err := app.Test(httptest.NewRequest("GET", url, nil), -1)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != code {
			t.Fatalf("%s got %d want %d %s", url, resp.StatusCode, code, b)
		}
		if resp.Header.Get("Cache-Control") != "private, no-store" {
			t.Fatal("paper data cache headers")
		}
		return b
	}
	for _, zone := range []struct{ name, label string }{{"Asia/Jakarta", " WIB"}, {"Asia/Makassar", " WITA"}, {"Asia/Jayapura", " WIT"}} {
		exec("UPDATE school_profiles SET timezone=? WHERE tenant_id=1", zone.name)
		for _, kind := range []string{"attendance", "report"} {
			url := fmt.Sprintf("/%s?room_id=1&session_id=%d", kind, sid)
			var result struct {
				Data struct {
					Registered int
					Schedule   string
					Students   []documentStudent
					Present    *int
				}
			}
			b := call(url+"&preview=1", 200)
			if err := json.Unmarshal(b, &result); err != nil {
				t.Fatalf("pratinjau %s: %v", kind, err)
			}
			d := result.Data
			if d.Registered != 1 || !strings.HasSuffix(d.Schedule, zone.label) || d.Present != nil {
				t.Fatalf("wrong preview: %s", b)
			}
			if kind == "attendance" && (len(d.Students) != 1 || d.Students[0].ID != 1) {
				t.Fatalf("wrong student rows: %s", b)
			}
			if kind == "report" && len(d.Students) != 0 {
				t.Fatalf("report leaked roster rows: %s", b)
			}
			if !bytes.HasPrefix(call(url, 200), []byte("%PDF-")) {
				t.Fatal("paper PDF missing")
			}
		}
	}
	call(fmt.Sprintf("/report?room_id=2&session_id=%d&preview=1", sid), 404)
	call(fmt.Sprintf("/attendance?room_id=2&session_id=%d&preview=1", sid), 404)
	call(fmt.Sprintf("/report?session_id=%d&preview=1", sid), 403)
}

func TestSchoolProfileLegacyUpdatePreservesTimezone(t *testing.T) {
	app, admin, database, cleanup := newAdminTestApp(t, "admin")
	defer cleanup()
	testutil.SeedTenant(t, database, 1, "demo", "Sekolah Contoh")
	RegisterSchoolRoutes(app, admin)
	put := func(payload string, code int) []byte {
		t.Helper()
		r := doJSON(t, app, "PUT", "/admin/school-profile", strings.NewReader(payload))
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		if r.StatusCode != code {
			t.Fatalf("PUT status %d want %d: %s", r.StatusCode, code, b)
		}
		return b
	}
	put(`{"version":0,"name":"Sekolah Contoh","timezone":"Asia/Jayapura"}`, 200)
	put(`{"version":1,"name":"Sekolah Contoh","address":"Alamat lama diubah"}`, 200)
	var timezone string
	var version int
	if err := database.QueryRow("SELECT timezone,version FROM school_profiles WHERE tenant_id=1").Scan(&timezone, &version); err != nil || timezone != "Asia/Jayapura" || version != 2 {
		t.Fatalf("timezone=%s version=%d err=%v", timezone, version, err)
	}
	for _, value := range []string{`""`, `" "`, `null`, `"Asia/Singapore"`} {
		put(fmt.Sprintf(`{"version":2,"name":"Sekolah Contoh","timezone":%s}`, value), 422)
	}
	put(`{"version":2,"name":"Sekolah Contoh","timezone":"Asia/Jakarta"}`, 200)
}
