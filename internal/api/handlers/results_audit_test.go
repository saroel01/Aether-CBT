package handlers

import (
	"encoding/json"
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
