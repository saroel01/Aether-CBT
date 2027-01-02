package handlers

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestEssaySelectionUsesHistoricalPackage(t *testing.T) {
	d := seedScopeFixture(t)
	mustExec(t, d, `
		UPDATE exam SET nama=CASE id WHEN 1 THEN 'Ujian A' ELSE 'Ujian B' END;
		UPDATE exam_session SET nama=CASE id WHEN 1 THEN 'Gelombang A' ELSE 'Gelombang B' END;
		UPDATE hasil_tes SET peserta_id=1,analysis_class_id=1,analysis_package_id=CASE id WHEN 1 THEN 10 ELSE 20 END;
		INSERT INTO teacher_account(id,tenant_id,username,name,password_hash) VALUES (1,1,'teacher','Guru Uji','unused');
		INSERT INTO kelas_mapel(tenant_id,kelas_id,mapel_id,is_active) VALUES (1,1,1,1);
		INSERT INTO teaching_assignment(id,tenant_id,teacher_id,class_id,subject_id,academic_year,semester)
		 VALUES (1,1,1,1,1,'2026/2027',1);
		INSERT INTO teaching_package(package_id,tenant_id,teacher_id,subject_id,academic_year,semester)
		 VALUES (10,1,1,1,'2026/2027',1),(20,1,1,1,'2026/2027',1);
		INSERT INTO teaching_package_class VALUES (10,1,1),(20,1,1);
	`)
	app := scopeApp("teacher", 1)
	var body struct{ Data []EssayAnswerResponse }
	if err := json.Unmarshal(getOK(t, app, "/essays?package_id=10&kelas_id=1"), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data) != 1 || body.Data[0].HasilTesID != 1 || body.Data[0].ExamName != "Ujian A" || body.Data[0].SessionName != "Gelombang A" {
		t.Fatalf("missing historical package scope or exam context %+v", body.Data)
	}
	if err := json.Unmarshal(getOK(t, app, "/essays?package_id=bad"), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data) != 0 {
		t.Fatal("invalid package expanded to other results")
	}
	csv := string(getOK(t, scopeApp("admin", 1), "/export-essay/csv?package_id=20"))
	if !strings.Contains(csv, "jawab B") || strings.Contains(csv, "jawab A") {
		t.Fatal("export ignored historical package scope")
	}
}

func TestEssayFilterMatchesAllExportFormats(t *testing.T) {
	d := seedScopeFixture(t)
	mustExec(t, d, `
		UPDATE hasil_tes_detail SET awarded_points=0,answer_state='answered',status='pending',user_answer='UJIPENDING' WHERE hasil_tes_id=1;
		UPDATE hasil_tes_detail SET answer_state='answered',status='correct',awarded_points=10,user_answer='UJIPOSITIF' WHERE hasil_tes_id=2;
		INSERT INTO hasil_tes_detail(hasil_tes_id, question_id, question_type, answer_state, status, user_answer, awarded_points, max_points)
		 VALUES (1,'qb','essayQuestion','empty','skipped','',0,10),(2,'qz','essayQuestion','answered','incorrect','UJINOL',0,10);
		UPDATE hasil_tes_detail SET question_text='UJIKOSONG' WHERE question_id='qb';
		INSERT INTO essay_grade_result_baseline VALUES(2,1,10);
		INSERT INTO essay_grade_baseline SELECT id,hasil_tes_id,question_id,awarded_points,max_points,status FROM hasil_tes_detail WHERE hasil_tes_id=2;
		INSERT INTO essay_grade_revision SELECT id,1,awarded_points,'','admin','admin:1','Petugas Uji',printf('%064d',0),'2026-01-01' FROM hasil_tes_detail WHERE hasil_tes_id=2;
	`)
	app := scopeApp("admin", 1)
	for _, path := range []string{"/essays", "/export-essay/csv", "/export-essay/xlsx", "/export-essay/pdf"} {
		raw := getOK(t, app, path+"?grading_state=pending")
		switch {
		case strings.HasSuffix(path, "/xlsx"):
			raw, _ = json.Marshal(extractXLSX(t, raw))
		case strings.HasSuffix(path, "/pdf"):
			raw, _ = json.Marshal(extractPDF(t, raw))
		}
		got := string(raw)
		if strings.Count(got, "UJIPENDING") != 1 || strings.Contains(got, "UJINOL") || strings.Contains(got, "UJIKOSONG") || strings.Contains(got, "UJIPOSITIF") {
			t.Errorf("%s did not export exactly the pending selection", path)
		}
		if status, _ := getRaw(t, app, path+"?grading_state=bad"); status.StatusCode != 400 {
			t.Errorf("%s did not reject an invalid grading state", path)
		}
	}
}

func TestResultsAndEssaysPageBeyondLegacyCap(t *testing.T) {
	d := seedScopeFixture(t)
	mustExec(t, d, `
		WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i<2100)
		INSERT INTO hasil_tes(id,tenant_id,peserta_id,mapel_id,exam_session_id,status,validasi,analysis_class_id)
		SELECT 100+i,1,1,1,1,'submitted','PAGE-'||i,1 FROM n;
		INSERT INTO hasil_tes_detail(hasil_tes_id,question_id,question_type,answer_state,status,user_answer,max_points)
		SELECT id,'qp','essayQuestion','answered','pending','SYN-PAGE',1 FROM hasil_tes WHERE id>100;
	`)
	app := scopeApp("admin", 1)
	app.Get("/results", ListExamResults)
	for _, path := range []string{"/results?session_id=1&kelas_id=1", "/essays?session_id=1&kelas_id=1&grading_state=pending"} {
		seen := map[int]bool{}
		const size = 100
		for page := 1; page <= 21; page++ {
			var got struct {
				Data []struct {
					ID       int `json:"id"`
					DetailID int `json:"detail_id"`
				}
				Pagination resultPage
			}
			if err := json.Unmarshal(getOK(t, app, path+fmt.Sprintf("&page=%d&page_size=%d", page, size)), &got); err != nil {
				t.Fatal(err)
			}
			if got.Pagination.Total != 2100 || got.Pagination.Page != page || got.Pagination.Size != size || len(got.Data) != size {
				t.Fatalf("%s page %d incorrect count", path, page)
			}
			if strings.HasPrefix(path, "/essays") && (got.Pagination.Pending == nil || *got.Pagination.Pending != 2100) {
				t.Fatal("pending count limited to one page")
			}
			for _, row := range got.Data {
				id := max(row.ID, row.DetailID)
				if id == 0 || seen[id] {
					t.Fatal("missing or duplicate row across pages")
				}
				seen[id] = true
			}
		}
		if len(seen) != 2100 {
			t.Fatalf("%s omitted rows", path)
		}
	}
	if r, _ := getRaw(t, app, "/essays?page_size=101"); r.StatusCode != 400 {
		t.Fatal("unbounded page size accepted")
	}
}

func TestCompleteExportRejectsAboveActualCap(t *testing.T) {
	d := seedScopeFixture(t)
	mustExec(t, d, `
		WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i<20001)
		INSERT INTO hasil_tes(id,tenant_id,peserta_id,mapel_id,exam_session_id,status,validasi)
		SELECT 100+i,1,1,1,1,'submitted','CAP-'||i FROM n;
		INSERT INTO hasil_tes_detail(hasil_tes_id,question_id,question_type,answer_state,status,user_answer,max_points)
		SELECT id,'qp','essayQuestion','answered','pending','SYN-CAP',1 FROM hasil_tes WHERE id>100;
	`)
	app := scopeApp("admin", 1)
	app.Get("/export/:format", ExportResultsByFormat)
	for _, path := range []string{"/export/csv", "/export-essay/csv"} {
		res, _ := getRaw(t, app, path+"?complete_only=1")
		if res.StatusCode != 422 || res.Header.Get("Content-Disposition") != "" {
			t.Fatalf("%s returned a partial download as complete", path)
		}
		res, _ = getRaw(t, app, path+"?complete_only=1&hasil_tes_id=101")
		if res.StatusCode != 200 || res.Header.Get("Content-Disposition") == "" {
			t.Fatalf("%s did not allow a narrowed complete download", path)
		}
	}
}

func TestEssayPDFRetainsScientificUnicode(t *testing.T) {
	d := seedScopeFixture(t)
	const question = "Setarakan: 2H₂ + O₂ → 2H₂O"
	const response = "2H₂O; ΔH ≤ 0 kJ mol⁻¹"
	mustExec(t, d, "UPDATE hasil_tes_detail SET question_text=?,user_answer=? WHERE hasil_tes_id=1", question, response)
	raw := getOK(t, scopeApp("admin", 1), "/export-essay/pdf?hasil_tes_id=1")
	if !strings.Contains(string(raw), "/FontFile2") {
		t.Fatal("PDF font is not embedded")
	}
	runs := extractPDF(t, raw).Pages[0].TextRuns
	rendered := strings.Join(runs, "\n")
	for _, want := range []string{question, response} {
		if !strings.Contains(rendered, want) {
			t.Errorf("missing %q in PDF", want)
		}
	}

}

func TestLegacyAnalyticsUsesHistoricalPackageWithoutGuessing(t *testing.T) {
	d := seedScopeFixture(t)
	mustExec(t, d, `
		UPDATE hasil_tes SET analysis_package_id=10 WHERE id=1;
		UPDATE exam SET soal_package_id=20 WHERE id=1;
	`)
	app := scopeApp("admin", 1)
	var got struct {
		Data []struct {
			Package int `json:"soal_package_id"`
			Subject int `json:"mapel_id"`
		}
	}
	if err := json.Unmarshal(getOK(t, app, "/analysis"), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Data) != 2 || got.Data[0].Package != 0 || got.Data[0].Subject != 1 || got.Data[1].Package != 10 {
		t.Error("replaced recorded or unknown history with current package")
	}
	if err := json.Unmarshal(getOK(t, app, "/analysis?package_id=20"), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Data) != 0 {
		t.Error("showed attempts in a package they did not take")
	}
	var report struct{ Data responseAnalysis }
	if err := json.Unmarshal(getOK(t, app, "/item-analysis?package_id=20"), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Data.Items) != 0 {
		t.Error("the report showed attempts in a package they did not take")
	}
}
