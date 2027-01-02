package handlers

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/soal"
	"github.com/saroel01/aether-cbt/internal/submission"
)

type shownPackage struct {
	Title     string
	ShowKey   bool `json:"show_key"`
	CanEdit   bool `json:"can_edit"`
	Questions []struct {
		ID          string `json:"question_id"`
		Type        string
		HTML        string
		Points      float64
		Number      int  `json:"bank_position"`
		NeedsPoints bool `json:"needs_points"`
		OwnPoints   bool `json:"own_points"`
		Media       []struct{ File int }
		Kind        string `json:"question_type"`
		Explanation *soal.Passage
		Rubric      string
		Solution    *map[string]any
	}
}

// The real export has every question type, so this shows that teachers can see each of them
// with its key.
func TestTeacherSeesEveryQuestionType(t *testing.T) {
	s := newSharedSchool(t)
	zip, err := os.ReadFile("../../../docs/bahan-uji/kisi-kisi-ispring/soal-awal-siap-uji.zip")
	if err != nil {
		t.Fatal(err)
	}
	var pkg struct{ ID int }
	s.want(200)(s.call(s.bu, "POST", "/teacher/teaching/packages", map[string]string{"assignment_ids": "[1,3]"}, zip, "Semua jenis.zip", &pkg))
	base := fmt.Sprintf("/teacher/teaching/packages/%d", pkg.ID)
	var shown shownPackage
	s.want(200)(s.call(s.bu, "GET", base+"/questions", nil, nil, "", &shown))
	if len(shown.Questions) != 13 || !shown.ShowKey || !shown.CanEdit {
		t.Fatalf("%+v", shown)
	}
	types := map[string]bool{}
	for i, q := range shown.Questions {
		types[q.Type] = true
		if q.HTML == "" || (q.Type != "essay" && (q.Points <= 0 || q.Number != i+1 || q.Solution == nil)) {
			t.Errorf("question %d: %+v", i+1, q)
		}
		for _, m := range q.Media {
			s.want(200)(s.call(s.pak, "GET", fmt.Sprintf("%s/files/%d", base, m.File), nil, nil, "", nil))
		}
	}
	for _, kind := range []string{"single", "trueFalse", "multiple", "text", "number", "order", "match", "blanks", "select", "words", "place", "hotspot", "essay"} {
		if !types[kind] {
			t.Errorf("no %s question", kind)
		}
	}
	s.want(404)(s.call(s.bu, "GET", base+"/files/999", nil, nil, "", nil))
	s.want(404)(s.call(teachingTestApp("teacher", 3), "GET", base+"/files/0", nil, nil, "", nil))
	// Its essay was exported without a maximum, as iSpring does by default.
	if last := shown.Questions[12]; last.Type != "essay" || !last.NeedsPoints {
		t.Fatalf("essay = %+v", last)
	}
}

func TestEssayPointsAndKeyRefresh(t *testing.T) {
	s := newSharedSchool(t)
	// iSpring exports essays as surveys unless the teacher changes a setting.
	data := `{"d":{"sl":{"g":[{"T":"","s":{"st":"allQuestions"},"S":[
 {"i":"q1","tp":"MultipleChoice","D":{"d":["Pilih"]},"s":{"e":{"t":"byQuestion","pt":5}},"C":{"chs":[{"c":true,"t":{"d":["Ya"]}},{"c":false,"t":{"d":["Bukan"]}}]}},
 {"i":"q2","tp":"Essay","D":{"d":["Jelaskan."]},"s":{"ee":false}}]}]}}}`
	index := `<html><script>var data = "` + base64.StdEncoding.EncodeToString([]byte(data)) + `";</script></html>`
	var pkg struct{ ID int }
	if body := s.want(200)(s.call(s.bu, "POST", "/teacher/teaching/packages", map[string]string{"assignment_ids": "[1,3]"}, buildZipBytes(t, map[string]string{"index.html": index}), "Esai.zip", &pkg)); !strings.Contains(body, `"check_warnings":1`) {
		t.Fatalf("no notice about the essay: %s", body)
	}
	base := fmt.Sprintf("/teacher/teaching/packages/%d", pkg.ID)
	var plan blueprintDocument
	s.want(200)(s.call(s.bu, "GET", base+"/blueprint", nil, nil, "", &plan))
	s.want(200)(s.call(s.bu, "PUT", base+"/blueprint", map[string]any{"version": plan.Version, "revision": plan.Revision,
		"changes": []map[string]string{{"question_id": "q1", "material": "Bab 1", "tp": "", "indicator": "Memilih"}}}, nil, "", nil))

	var shown shownPackage
	s.want(200)(s.call(s.bu, "GET", base+"/questions", nil, nil, "", &shown))
	if q := shown.Questions[1]; !q.NeedsPoints || q.Number != 0 {
		t.Fatalf("essay = %+v", q)
	}
	points := func(v float64) map[string]any { return map[string]any{"points": map[string]float64{"q2": v}} }
	s.want(400)(s.call(s.bu, "PUT", base+"/essay-points", points(0), nil, "", nil))
	s.want(400)(s.call(s.bu, "PUT", base+"/essay-points", points(1.234), nil, "", nil))
	s.want(400)(s.call(s.bu, "PUT", base+"/essay-points", map[string]any{"points": map[string]float64{"q1": 3}}, nil, "", nil))
	s.want(403)(s.call(s.pak, "PUT", base+"/essay-points", points(10), nil, "", nil))
	s.want(200)(s.call(s.bu, "PUT", base+"/essay-points", points(10), nil, "", nil))
	if n := s.count(`SELECT check_warnings FROM soal_package WHERE id=?`, pkg.ID); n != 0 {
		t.Fatalf("%d notes left", n)
	}
	shown = shownPackage{}
	s.want(200)(s.call(s.bu, "GET", base+"/questions", nil, nil, "", &shown))
	if q := shown.Questions[1]; q.NeedsPoints || !q.OwnPoints || q.Points != 10 || q.Number != 2 {
		t.Fatalf("essay = %+v", q)
	}
	blueprint := func() blueprintDocument {
		var plan blueprintDocument
		s.want(200)(s.call(s.bu, "GET", base+"/blueprint", nil, nil, "", &plan))
		if len(plan.Questions) != 2 || plan.Questions[0].Material != "Bab 1" {
			t.Fatalf("blueprint lost its content: %+v", plan)
		}
		return plan
	}
	blueprint()

	// A key read by an older version is read again once, with the points teachers entered,
	// and results that name the old key keep their link.
	var current string
	if err := s.d.QueryRow(`SELECT answer_key FROM soal_package WHERE id=?`, pkg.ID).Scan(&current); err != nil {
		t.Fatal(err)
	}
	older := " " + current
	s.exec(`UPDATE soal_package SET answer_key=?,client_key_exposure='embedded_in_package' WHERE id=?`, older, pkg.ID)
	var checksum, uuid string
	if err := s.d.QueryRow(`SELECT package_uuid,COALESCE(checksum,'') FROM soal_package WHERE id=?`, pkg.ID).Scan(&uuid, &checksum); err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE question_blueprint SET revision=? WHERE package_id=?`, blueprintRevision(1, pkg.ID, uuid, checksum, submission.PayloadHash(older)), pkg.ID)
	for want := 1; want >= 0; want-- {
		if n, err := service.RefreshPackageKeys(context.Background(), s.d, soalStorageDir); err != nil || n != want {
			t.Fatalf("refreshed %d, want %d: %v", n, want, err)
		}
	}
	var after, exposure string
	if err := s.d.QueryRow(`SELECT answer_key,client_key_exposure FROM soal_package WHERE id=?`, pkg.ID).Scan(&after, &exposure); err != nil {
		t.Fatal(err)
	}
	if after != current || exposure != "server_only" {
		t.Fatalf("exposure %s\n%s\n%s", exposure, current, after)
	}
	blueprint()
	// So is a package stored before the summary told how many questions a student gets.
	s.exec(`UPDATE soal_package SET grading_summary_json='{"total_questions":2}' WHERE id=?`, pkg.ID)
	if n, err := service.RefreshPackageKeys(context.Background(), s.d, soalStorageDir); err != nil || n != 1 {
		t.Fatalf("refreshed %d summaries: %v", n, err)
	}
	var perStudent int
	if err := s.d.QueryRow(`SELECT json_extract(grading_summary_json,'$.questions_per_student') FROM soal_package WHERE id=?`, pkg.ID).Scan(&perStudent); err != nil || perStudent != 2 {
		t.Fatalf("questions per student = %d, %v", perStudent, err)
	}
	blueprint()

	// Once a student has started, the maximum stays.
	id := pkg.ID
	s.exec(`INSERT INTO exam(id,tenant_id,mapel_id,soal_package_id) VALUES(7,1,2,?)`, id)
	s.exec(`INSERT INTO exam_session(id,tenant_id,exam_id,waktu_mulai,waktu_selesai,token,status) VALUES(7,1,7,'2020-01-01 01:00:00','2099-01-01 02:00:00','SEVEN7','aktif')`)
	s.exec(`INSERT INTO cek_login(tenant_id,peserta_id,mapel_id,session_id,attempt_token,login_time) VALUES(1,12,2,7,'t',CURRENT_TIMESTAMP)`)
	s.want(409)(s.call(s.bu, "PUT", base+"/essay-points", points(20), nil, "", nil))
	if key, err := storedKey(context.Background(), s.d, id); err != nil || len(key.Questions) != 2 || key.EssayPoints()["q2"] != 10 {
		t.Fatalf("key = %+v, %v", key, err)
	}
}
