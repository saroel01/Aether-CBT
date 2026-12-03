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
