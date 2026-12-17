package handlers

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestResultContextAfterRosterMove(t *testing.T) {
	app, d := newGoldenApp(t, "admin")
	app.Get("/results", ListExamResults)
	app.Get("/essays", GetEssayAnswers)
	app.Get("/legacy", ExportResultsCSV)
	app.Get("/results/export/:format", ExportResultsByFormat)
	app.Get("/essays/export/:format", ExportEssayResults)

	// Use short, unmistakable markers that survive all print formats.
	mustExec(t, d, `UPDATE kelas SET nama_kelas='CLASS-THEN' WHERE id=11;
		UPDATE kelas SET nama_kelas='CLASS-NOW' WHERE id=10;
		UPDATE ruang SET nama_ruang='ROOM-THEN' WHERE id=10;
		UPDATE ruang SET nama_ruang='ROOM-NOW' WHERE id=11;
		UPDATE hasil_tes SET analysis_class_id=11,analysis_room_id=10 WHERE id=1000;
		UPDATE mapel SET nama_mapel='UNPLACED' WHERE id=11;
		UPDATE hasil_tes SET analysis_class_id=NULL,analysis_room_id=NULL,mapel_id=11 WHERE id=1001;
		UPDATE peserta SET kelas_id=10,ruang_id=11 WHERE id IN (100,101)`)

	paths := []string{"/results", "/essays", "/legacy"}
	for _, ext := range []string{"csv", "xlsx", "pdf"} {
		paths = append(paths, "/results/export/"+ext, "/essays/export/"+ext)
	}
	read := func(path, query string) string {
		t.Helper()
		raw := getOK(t, app, path+"?"+query)
		var err error
		switch {
		case strings.HasSuffix(path, "/pdf"):
			raw, err = json.Marshal(extractPDF(t, raw))
		case strings.HasSuffix(path, "/xlsx"):
			raw, err = json.Marshal(extractXLSX(t, raw))
		}
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte("CLASS-NOW")) || bytes.Contains(raw, []byte("ROOM-NOW")) {
			t.Fatalf("%s: historical placement replaced by current roster", path)
		}
		return string(raw)
	}
	for _, path := range paths {
		got := read(path, "hasil_tes_id=1000&kelas_id=11&ruang_id=10")
		if !strings.Contains(got, "CLASS-THEN") || strings.HasPrefix(path, "/results") && !strings.Contains(got, "ROOM-THEN") {
			t.Errorf("%s: historical assignment missing", path)
		}
		for _, wrong := range []string{"kelas_id=10", "ruang_id=11"} {
			if strings.Contains(read(path, "hasil_tes_id=1000&"+wrong), "CLASS-THEN") {
				t.Errorf("%s: included row outside historical filter %s", path, wrong)
			}
			if strings.Contains(read(path, "hasil_tes_id=1001&"+wrong), "UNPLACED") {
				t.Errorf("%s: attributed unknown result to %s", path, wrong)
			}
		}
		if !strings.Contains(read(path, "hasil_tes_id=1001"), "UNPLACED") {
			t.Errorf("%s: omitted legacy result without context", path)
		}
	}
	var payload struct{ Data []ExamResultRow }
	if err := json.Unmarshal([]byte(read("/results", "hasil_tes_id=1001")), &payload); err != nil || len(payload.Data) != 1 {
		t.Fatal("a legacy result without context must still be available")
	}
	if r := payload.Data[0]; r.KelasID != 0 || r.RuangID != 0 || r.NamaKelas != "—" || r.NamaRuang != "—" {
		t.Fatal("missing assignment falsely attributed")
	}
}
