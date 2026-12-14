package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestListExamResultsAndExportFormats(t *testing.T) {
	app, _ := newGoldenApp(t, "admin")
	app.Get("/api/admin/results", ListExamResults)
	app.Get("/api/admin/results/export/:format", ExportResultsByFormat)

	// 1. Unfiltered list returns seeded rows with has_essays computed.
	raw := getOK(t, app, "/api/admin/results")
	var payload struct {
		Status string          `json:"status"`
		Data   []ExamResultRow `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("unmarshal results: %v", err)
	}
	if len(payload.Data) == 0 {
		t.Fatal("expected non-empty exam results from golden seed")
	}
	foundEssay := false
	for _, r := range payload.Data {
		if r.HasEssays {
			foundEssay = true
			break
		}
	}
	if !foundEssay {
		t.Errorf("expected at least one result row with has_essays=true")
	}

	// 2. Search filter narrows to matching student.
	firstNoID := payload.Data[0].NoID
	filteredRaw := getOK(t, app, "/api/admin/results?q="+firstNoID)
	var filtered struct {
		Data []ExamResultRow `json:"data"`
	}
	if err := json.Unmarshal(filteredRaw, &filtered); err != nil {
		t.Fatalf("unmarshal filtered results: %v", err)
	}
	if len(filtered.Data) == 0 {
		t.Fatalf("expected results when filtering by no_id=%s", firstNoID)
	}
	for _, r := range filtered.Data {
		if !strings.Contains(strings.ToLower(r.NoID), strings.ToLower(firstNoID)) &&
			!strings.Contains(strings.ToLower(r.NamaPeserta), strings.ToLower(firstNoID)) {
			t.Errorf("unexpected row %q for query %q", r.NoID, firstNoID)
		}
	}

	// 3. Export CSV
	csvBytes := getOK(t, app, "/api/admin/results/export/csv")
	if !strings.Contains(string(csvBytes), "NO_ID,NAMA_PESERTA") {
		t.Errorf("unexpected CSV header: %s", string(csvBytes[:min(80, len(csvBytes))]))
	}

	// 4. Export XLSX
	xlsxBytes := getOK(t, app, "/api/admin/results/export/xlsx")
	wb, err := excelize.OpenReader(bytes.NewReader(xlsxBytes))
	if err != nil {
		t.Fatalf("open exported xlsx: %v", err)
	}
	defer wb.Close() //nolint:errcheck
	rows, err := wb.GetRows("Rekap Nilai Ujian")
	if err != nil || len(rows) < 2 {
		t.Fatalf("expected header + data rows in xlsx, got %d (err=%v)", len(rows), err)
	}

	// 5. Export PDF
	pdfBytes := getOK(t, app, "/api/admin/results/export/pdf")
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		t.Fatalf("expected PDF bytes, got %q", string(pdfBytes[:min(16, len(pdfBytes))]))
	}

	// 6. Invalid format -> 400
	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/api/admin/results/export/docx", nil), -1)
	if err != nil {
		t.Fatalf("app.Test invalid format: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid format status = %d, want 400", resp.StatusCode)
	}
}

func TestResultSelectionSurvivesEssayDownloads(t *testing.T) {
	database := seedScopeFixture(t)
	database.SetMaxOpenConns(1)
	if _, err := database.Exec(`
		INSERT INTO hasil_tes (id, tenant_id, peserta_id, mapel_id, exam_session_id, skor, skor_maks, status, validasi)
		VALUES (3,1,1,1,2,7,10,'submitted','vc');
		INSERT INTO hasil_tes_detail (hasil_tes_id, question_id, question_type, user_answer, awarded_points, max_points)
		VALUES (3,'q2','essayQuestion','Gelombang kedua',7,10)`); err != nil {
		t.Fatal(err)
	}
	admin := scopeApp("admin", 1)
	admin.Get("/results", ListExamResults)
	admin.Get("/export/:format", ExportResultsByFormat)
	sup := scopeApp("supervisor", 1)
	for _, path := range []string{"/results", "/export/csv", "/export-csv", "/essays", "/export-essay/csv"} {
		for _, sel := range []string{"no_id=NIS-A", "hasil_tes_id=3"} {
			got := string(getOK(t, admin, path+"?"+sel))
			if !strings.Contains(got, "NIS-A") || strings.Contains(got, "NIS-B") {
				t.Errorf("%s?%s: wrong participant: %s", path, sel, got)
			}
		}
		for _, sel := range []string{"no_id=NIS", "hasil_tes_id=bad", "hasil_tes_id=3&no_id=NIS-B", "hasil_tes_id=3&session_id=1"} {
			got := string(getOK(t, admin, path+"?"+sel))
			if strings.Contains(got, "NIS-A") || strings.Contains(got, "NIS-B") {
				t.Errorf("%s?%s: expected empty selection: %s", path, sel, got)
			}
		}
	}
	for _, path := range []string{"/export-csv", "/essays", "/export-essay/csv"} {
		got := string(getOK(t, sup, path+"?no_id=NIS-B&hasil_tes_id=2"))
		if strings.Contains(got, "NIS-") {
			t.Errorf("%s: expected empty room selection: %s", path, got)
		}
	}
	for _, format := range []string{"csv", "pdf", "xlsx"} {
		raw := getOK(t, admin, "/export-essay/"+format+"?no_id=NIS-A&hasil_tes_id=3")
		var err error
		switch format {
		case "xlsx":
			raw, err = json.Marshal(extractXLSX(t, raw))
		case "pdf":
			raw, err = json.Marshal(extractPDF(t, raw))
		}
		if err != nil || !bytes.Contains(raw, []byte("Gelombang kedua")) || bytes.Contains(raw, []byte("jawab ")) {
			t.Errorf("unexpected %s selection: %s err=%v", format, raw, err)
		}
	}
}

func TestEssayGradesAreScopedAndAtomic(t *testing.T) {
	database := seedScopeFixture(t)
	app := scopeApp("admin", 1)
	app.Post("/grade", GradeEssayAnswer)
	if _, err := database.Exec(`
		INSERT INTO hasil_tes_detail (id, hasil_tes_id, question_id, question_type, awarded_points, max_points)
		VALUES (91,1,'q2','multipleChoiceQuestion',0,10);
		CREATE TRIGGER pause_score_updates BEFORE UPDATE OF skor ON hasil_tes
		BEGIN SELECT RAISE(ABORT, 'score update paused'); END`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"detail_id":91,"awarded_points":5}`, http.StatusNotFound},
		{`{"detail_id":1,"awarded_points":5}`, http.StatusInternalServerError},
	} {
		resp := doJSON(t, app, "POST", "/grade", strings.NewReader(tc.body))
		resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Errorf("grade %s status %d, want %d", tc.body, resp.StatusCode, tc.want)
		}
	}
	var score, essay float64
	if err := database.QueryRow(`SELECT ht.skor, d.awarded_points FROM hasil_tes ht JOIN hasil_tes_detail d ON d.hasil_tes_id=ht.id WHERE d.id=1`).Scan(&score, &essay); err != nil || score != 10 || essay != 10 {
		t.Fatalf("partial change: score=%v essay=%v err=%v", score, essay, err)
	}
}
