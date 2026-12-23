package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/api/middleware"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/testutil"
	"github.com/xuri/excelize/v2"
)

// sharedQuiz is an export of 79 choice questions, of which each student draws two, and
// one essay. Every export gets fresh IDs, like a quiz that was rebuilt in iSpring.
func sharedQuiz(t *testing.T, prefix string, text func(n int) string) []byte {
	t.Helper()
	var questions []string
	for n := 1; n < 80; n++ {
		questions = append(questions, fmt.Sprintf(`{"i":"%s%d","tp":"MultipleChoice","D":{"d":[%q]},"s":{"e":{"t":"byQuestion","pt":5}},"C":{"chs":[{"c":true,"t":{"d":["Kunci %d"]}},{"c":false,"t":{"d":["Lain %d"]}}]}}`, prefix, n, text(n), n, n))
	}
	data := `{"d":{"sl":{"g":[{"T":"Pilihan","s":{"st":"randomSelection","rs":2},"S":[` + strings.Join(questions, ",") + `]},
 {"T":"Esai","s":{"st":"allQuestions"},"S":[{"i":"` + prefix + `80","tp":"Essay","v":true,"s":{"ee":true,"e":{"t":"byQuestion","pt":10}},"D":{"d":["Jelaskan."]}}]}]}}}`
	index := `<html><script>var data = "` + base64.StdEncoding.EncodeToString([]byte(data)) + `";</script></html>`
	return buildZipBytes(t, map[string]string{"index.html": index})
}

type sharedSchool struct {
	*testing.T
	d              *sql.DB
	admin, bu, pak *fiber.App
}

func newSharedSchool(t *testing.T) *sharedSchool {
	t.Helper()
	d := seedScopeFixture(t)
	lastDir := soalStorageDir
	SetSoalStorageDir(t.TempDir())
	t.Cleanup(func() { SetSoalStorageDir(lastDir) })
	s := &sharedSchool{T: t, d: d}
	for id, name := range map[int]string{2: "XI-1", 3: "XI-2", 4: "XI-3", 5: "XII-1"} {
		testutil.SeedKelas(t, d, id, 1, name)
		testutil.SeedPeserta(t, d, id+10, 1, id, 1, fmt.Sprintf("S-%d", id), "Siswa "+name)
	}
	s.exec(`UPDATE kelas SET tingkat=CASE WHEN id=5 THEN 'XII' ELSE 'XI' END WHERE id>1`)
	testutil.SeedMapel(t, d, 2, 1, "Matematika", "MTK")
	s.exec(`INSERT INTO kelas_mapel(tenant_id,kelas_id,mapel_id,is_active) SELECT 1,id,2,1 FROM kelas WHERE id>1`)
	s.exec(`INSERT INTO teacher_account(id,tenant_id,username,name,password_hash) VALUES(1,1,'a','Bu A','x'),(2,1,'b','Pak B','x'),(3,1,'c','Bu C','x')`)
	s.exec(`INSERT INTO teaching_assignment(id,tenant_id,teacher_id,class_id,subject_id,academic_year,semester) VALUES
 (1,1,1,2,2,'2026/2027',1),(2,1,1,3,2,'2026/2027',1),(3,1,2,4,2,'2026/2027',1),(4,1,3,5,2,'2026/2027',1)`)
	s.exec(`INSERT INTO users(id,tenant_id,username,password_hash,role,full_name) VALUES(99,1,'panitia','x','admin','Panitia')`)
	s.admin, s.bu, s.pak = teachingTestApp("admin", 99), teachingTestApp("teacher", 1), teachingTestApp("teacher", 2)
	for _, app := range []*fiber.App{s.admin, s.bu, s.pak} {
		app.Get("/exams", middleware.RequireRoles("admin", "superadmin"), ListExams)
	}
	return s
}

func (s *sharedSchool) exec(q string, args ...any) {
	s.Helper()
	if _, err := s.d.Exec(q, args...); err != nil {
		s.Fatalf("%s: %v", q, err)
	}
}

func (s *sharedSchool) count(q string, args ...any) (n int) {
	s.Helper()
	if err := s.d.QueryRow(q, args...).Scan(&n); err != nil {
		s.Fatalf("%s: %v", q, err)
	}
	return
}

// call sends JSON, or a form when file is given, and decodes the data of the answer.
func (s *sharedSchool) call(app *fiber.App, method, path string, body any, file []byte, name string, out any) (int, string) {
	s.Helper()
	var b bytes.Buffer
	kind := "application/json"
	if file != nil {
		w := multipart.NewWriter(&b)
		if fields, ok := body.(map[string]string); ok {
			for k, v := range fields {
				_ = w.WriteField(k, v)
			}
		}
		fw, err := w.CreateFormFile("file", name)
		if err != nil {
			s.Fatal(err)
		}
		_, _ = fw.Write(file)
		_ = w.Close()
		kind = w.FormDataContentType()
	} else if body != nil {
		if err := json.NewEncoder(&b).Encode(body); err != nil {
			s.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &b)
	req.Header.Set("Content-Type", kind)
	r, err := app.Test(req, -1)
	if err != nil {
		s.Fatal(err)
	}
	defer r.Body.Close()
	raw, _ := io.ReadAll(r.Body)
	if out != nil && r.StatusCode == 200 {
		if err := json.Unmarshal(raw, &struct{ Data any }{out}); err != nil {
			s.Fatalf("%s: %v: %s", path, err, raw)
		}
	}
	return r.StatusCode, string(raw)
}

func (s *sharedSchool) want(status int) func(int, string) string {
	return func(got int, body string) string {
		s.Helper()
		if got != status {
			s.Fatalf("status %d, want %d: %s", got, status, body)
		}
		return body
	}
}

func question(n int) string { return fmt.Sprintf("Pertanyaan nomor %d", n) }

func (s *sharedSchool) upload(app *fiber.App, prefix string, fields map[string]string) int {
	s.Helper()
	var pkg struct{ ID int }
	s.want(200)(s.call(app, "POST", prefix+"/teaching/packages", fields, sharedQuiz(s.T, "q", question), "MTK.zip", &pkg))
	return pkg.ID
}

func (s *sharedSchool) fillBlueprint(id int) {
	s.Helper()
	path := fmt.Sprintf("/teacher/teaching/packages/%d/blueprint", id)
	var plan blueprintDocument
	s.want(200)(s.call(s.bu, "GET", path, nil, nil, "", &plan))
	_, raw := s.call(s.bu, "GET", path+"/template", nil, nil, "", nil)
	f, err := excelize.OpenReader(strings.NewReader(raw))
	if err != nil {
		s.Fatal(err)
	}
	defer f.Close()
	for r := 6; r < 86; r++ {
		_ = f.SetCellStr("Kisi-kisi", fmt.Sprintf("D%d", r), "Materi")
		_ = f.SetCellStr("Kisi-kisi", fmt.Sprintf("F%d", r), "L2 Menerapkan")
		_ = f.SetCellStr("Kisi-kisi", fmt.Sprintf("G%d", r), fmt.Sprintf("Indikator %d", r-5))
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		s.Fatal(err)
	}
	var preview struct{ Rows []blueprintSuggestion }
	s.want(200)(s.call(s.bu, "POST", path+"/preview", nil, buf.Bytes(), "isi.xlsx", &preview))
	type change struct {
		ID string `json:"question_id"`
		blueprintLabels
	}
	var changes []change
	for _, r := range preview.Rows {
		if r.Status == "matched" {
			changes = append(changes, change{r.ID, r.blueprintLabels})
		}
	}
	if len(changes) != 80 {
		s.Fatalf("only %d of 80 rows matched: %+v", len(changes), preview.Rows[0])
	}
	s.want(200)(s.call(s.bu, "PUT", path, map[string]any{"version": plan.Version, "revision": plan.Revision, "changes": changes}, nil, "", nil))
}

func (s *sharedSchool) packages(app *fiber.App, prefix string) (out []teachingPackage) {
	s.Helper()
	s.want(200)(s.call(app, "GET", prefix+"/teaching/packages", nil, nil, "", &out))
	return
}

// sit sends the answers of one student: two drawn questions and the essay.
func (s *sharedSchool) sit(session, student int, prefix string, picks map[int]string) {
	s.Helper()
	class := 0
	if err := s.d.QueryRow(`SELECT kelas_id FROM peserta WHERE id=?`, student).Scan(&class); err != nil {
		s.Fatal(err)
	}
	token := fmt.Sprintf("t%d-%d", session, student)
	s.exec(`INSERT INTO cek_login(tenant_id,peserta_id,mapel_id,session_id,attempt_token,login_time,analysis_class_id) VALUES(1,?,2,?,?,CURRENT_TIMESTAMP,?)`, student, session, token, class)
	xml := `<quizReport version="1"><questions>`
	for n, pick := range picks {
		at := 0
		if pick == "Lain" {
			at = 1
		}
		xml += fmt.Sprintf(`<multipleChoiceQuestion id="%s%d" evaluationEnabled="true" maxPoints="5" awardedPoints="0" status="incorrect"><direction><text>%s</text></direction><answers correctAnswerIndex="0" userAnswerIndex="%d"><answer><text>Kunci %d</text></answer><answer><text>Lain %d</text></answer></answers></multipleChoiceQuestion>`,
			prefix, n, question(n), at, n, n)
	}
	xml += fmt.Sprintf(`<essayQuestion id="%s80" status="answered" awardedPoints="0" maxPoints="10"><direction><text>Jelaskan.</text></direction><userAnswer>Karena begitu</userAnswer></essayQuestion></questions></quizReport>`, prefix)
	job := &submission.SubmissionJob{TenantID: 1, NoID: fmt.Sprintf("S-%d", student-10), Score: "0", MaxScore: "20", AttemptToken: token, DetailXML: xml}
	if err := submission.NewProcessor(s.d).Process(context.Background(), job); err != nil {
		s.Fatal(err)
	}
}

func (s *sharedSchool) score(session, student int) (v float64) {
	s.Helper()
	if err := s.d.QueryRow(`SELECT skor FROM hasil_tes WHERE exam_session_id=? AND peserta_id=?`, session, student).Scan(&v); err != nil {
		s.Fatal(err)
	}
	return
}

func TestSharedPackageFromUploadToCorrection(t *testing.T) {
	s := newSharedSchool(t)

	// Pak B's class is offered to Bu A because it is the same subject, grade and term.
	if body := s.want(200)(s.call(s.bu, "GET", "/teacher/teaching/team", nil, nil, "", nil)); !strings.Contains(body, "Pak B") || strings.Contains(body, "Bu C") {
		t.Fatal(body)
	}
	s.want(403)(s.call(s.bu, "POST", "/teacher/teaching/packages", map[string]string{"assignment_ids": "[1,4]"}, sharedQuiz(t, "q", question), "MTK.zip", nil))
	// Admin helps Bu A.
	old := s.upload(s.admin, "/admin", map[string]string{"assignment_ids": "[1,2,3]", "teacher_id": "1"})
	mine, theirs := s.packages(s.bu, "/teacher"), s.packages(s.pak, "/teacher")
	if len(mine) != 1 || len(theirs) != 1 || mine[0].Viewer || !theirs[0].Viewer || theirs[0].TeacherName != "Bu A" || mine[0].UploadedBy != "admin" ||
		len(theirs[0].Classes) != 3 || mine[0].QuestionCount != 80 || mine[0].BlueprintCount != 0 || mine[0].Started {
		t.Fatalf("%+v\n%+v", mine, theirs)
	}
	base := fmt.Sprintf("/teacher/teaching/packages/%d", old)
	if body := s.want(200)(s.call(s.pak, "GET", base+"/questions", nil, nil, "", nil)); !strings.Contains(body, "Pertanyaan nomor 79") {
		t.Fatal(body)
	}
	s.want(404)(s.call(teachingTestApp("teacher", 3), "GET", base+"/questions", nil, nil, "", nil))
	s.fillBlueprint(old)
	if p := s.packages(s.pak, "/teacher")[0]; p.BlueprintCount != 80 {
		t.Fatal(p.BlueprintCount)
	}

	// One exam for all three classes, plus one for a single class.
	testutil.SeedExam(t, s.d, 7, 1, 2, &old)
	testutil.SeedExam(t, s.d, 8, 1, 2, &old)
	testutil.SeedExamSession(t, s.d, 7, 1, 7, "2099-01-01 01:00:00", "2099-01-01 02:00:00", "SEVEN7", "terjadwal")
	s.want(200)(s.call(s.admin, "POST", "/admin/exam-sessions/7/classes", map[string]any{"kelas_ids": []int{2, 3, 4}}, nil, "", nil))
	if body := s.want(200)(s.call(s.admin, "GET", "/exams", nil, nil, "", nil)); !strings.Contains(body, `"question_count":80,"blueprint_count":80`) {
		t.Fatal(body)
	}

	// Bu A fixes one question of eighty and rebuilds the quiz with other IDs.
	fixed := sharedQuiz(t, "z", func(n int) string {
		if n == 5 {
			return "Pertanyaan yang diperbaiki"
		}
		return question(n)
	})
	s.want(403)(s.call(s.pak, "POST", base+"/replace", nil, fixed, "MTK.zip", nil))
	var staged packageReplacement
	s.want(200)(s.call(s.bu, "POST", base+"/replace", nil, fixed, "MTK-perbaikan.zip", &staged))
	if staged.Name != "Matematika XI" { // the first upload was named after its classes
		t.Fatalf("renamed to %q", staged.Name)
	}
	if want := (replacementSummary{Same: 79, Changed: 1, Carried: 79, Suggested: 1, Exams: 2}); staged.Summary != want {
		t.Fatalf("%+v, want %+v", staged.Summary, want)
	}
	if n := s.count(`SELECT count(*) FROM exam WHERE soal_package_id=?`, old); n != 2 {
		t.Fatal("exams moved before the confirmation")
	}
	s.want(200)(s.call(s.bu, "DELETE", fmt.Sprintf("%s/replace/%d", base, staged.ID), nil, nil, "", nil))
	if files, _ := os.ReadDir(filepath.Join(soalStorageDir, "default")); len(files) != 1 {
		t.Fatalf("cancelled upload left files: %v", files)
	}
	s.want(409)(s.call(s.bu, "POST", fmt.Sprintf("%s/replace/%d/confirm", base, staged.ID), nil, nil, "", nil))
	s.want(200)(s.call(s.bu, "POST", base+"/replace", nil, fixed, "MTK.zip", &staged))
	var current struct{ ID int }
	s.want(200)(s.call(s.bu, "POST", fmt.Sprintf("%s/replace/%d/confirm", base, staged.ID), nil, nil, "", &current))
	if n := s.count(`SELECT count(*) FROM exam WHERE soal_package_id=?`, current.ID); n != 2 {
		t.Fatalf("%d of 2 exams use the new questions", n)
	}
	mine = s.packages(s.bu, "/teacher")
	if len(mine) != 1 || mine[0].ID != current.ID || mine[0].BlueprintCount != 79 || !mine[0].Replaced || mine[0].UploadedBy != "teacher" {
		t.Fatalf("%+v", mine)
	}
	if n := s.count(`SELECT count(*) FROM soal_package WHERE id=? AND deleted_at IS NULL`, old); n != 1 {
		t.Fatal("the old questions must be kept")
	}
	base = fmt.Sprintf("/teacher/teaching/packages/%d", current.ID)
	var plan blueprintDocument
	s.want(200)(s.call(s.bu, "GET", base+"/blueprint", nil, nil, "", &plan))
	if q := plan.Questions[4]; q.blueprintLabels != (blueprintLabels{}) || q.Suggestion == nil || q.Suggestion.Indicator != "Indikator 5" {
		t.Fatalf("edited question: %+v", q)
	}
	if q := plan.Questions[9]; q.Indicator != "Indikator 10" || q.Level != "L2" || q.Suggestion != nil {
		t.Fatalf("unchanged question: %+v", q)
	}
	if body := s.want(200)(s.call(s.pak, "GET", base+"/history", nil, nil, "", nil)); !strings.Contains(body, `"action":"replace"`) || !strings.Contains(body, "Panitia") {
		t.Fatal(body)
	}

	// The exam runs: questions are fixed from here on.
	s.exec(`UPDATE exam_session SET status='aktif' WHERE id=7`)
	s.want(409)(s.call(s.bu, "POST", base+"/replace", nil, fixed, "MTK.zip", nil))
	s.sit(7, 12, "z", map[int]string{1: "Kunci", 2: "Lain"}) // XI-1, Bu A
	s.sit(7, 13, "z", map[int]string{2: "Kunci", 3: "Lain"}) // XI-2, Bu A
	fix := map[string]any{"version": 0, "mode": "key", "correct": []string{"Lain 2"}, "reason": "Kunci tertukar"}
	s.want(409)(s.call(s.bu, "POST", base+"/corrections/z2", fix, nil, "", nil))
	s.exec(`UPDATE exam_session SET status='selesai',waktu_mulai='2026-01-01 01:00:00',waktu_selesai='2026-01-01 02:00:00' WHERE id=7`)
	s.want(409)(s.call(s.bu, "POST", base+"/replace", nil, fixed, "MTK.zip", nil))

	// Essays are graded by the teacher of the class.
	detail := s.count(`SELECT d.id FROM hasil_tes_detail d JOIN hasil_tes h ON h.id=d.hasil_tes_id WHERE h.peserta_id=12 AND h.exam_session_id=7 AND d.question_type='essayQuestion'`)
	grade := map[string]any{"detail_id": detail, "awarded_points": 8, "version": 0}
	if got, _ := s.call(s.pak, "POST", "/teacher/teaching/essays/grade", grade, nil, "", nil); got == 200 {
		t.Fatal("Pak B graded a student of Bu A")
	}
	s.want(200)(s.call(s.bu, "POST", "/teacher/teaching/essays/grade", grade, nil, "", nil))
	if a, b := s.score(7, 12), s.score(7, 13); a != 13 || b != 5 {
		t.Fatalf("before correction: %v %v", a, b)
	}

	// Scores out of 100 against the passing grade, for the teacher's own classes only.
	s.exec(`UPDATE exam SET kkm=3 WHERE id=7`)
	var recap []ExamResultRow
	s.want(200)(s.call(s.bu, "GET", "/teacher/teaching/results", nil, nil, "", &recap))
	if len(recap) != 2 {
		t.Fatalf("%+v", recap)
	}
	for _, r := range recap {
		switch r.PesertaID {
		case 12:
			if r.AwaitingCorrection || r.Nilai == nil || *r.Nilai != *finalScore(sql.NullFloat64{Float64: 13, Valid: true}, sql.NullFloat64{Float64: r.SkorMaks, Valid: true}, false) || r.Tuntas == nil || r.NilaiSementara != nil {
				t.Fatalf("%+v", r)
			}
		case 13:
			if !r.AwaitingCorrection || r.Nilai != nil || r.Tuntas != nil || r.NilaiSementara == nil {
				t.Fatalf("a score that is not final needs its own field: %+v", r)
			}
		}
	}
	s.want(200)(s.call(s.pak, "GET", "/teacher/teaching/results", nil, nil, "", &recap))
	if len(recap) != 0 {
		t.Fatalf("Pak B sees Bu A's classes: %+v", recap)
	}
	if body := s.want(200)(s.call(s.bu, "GET", "/teacher/teaching/results/export/csv", nil, nil, "", nil)); strings.Count(body, "Menunggu koreksi") != 1 || strings.Count(body, " (sementara)") != 1 {
		t.Fatal(body)
	}

	// The key of question 2 was wrong.
	s.want(403)(s.call(s.pak, "GET", base+"/corrections/z2", nil, nil, "", nil))
	s.want(404)(s.call(s.bu, "GET", base+"/corrections/z80", nil, nil, "", nil)) // essay
	var effect itemCorrectionEffect
	s.want(200)(s.call(s.bu, "POST", base+"/corrections/z2/preview", fix, nil, "", &effect))
	if effect != (itemCorrectionEffect{Version: 1, Students: 2, Raised: 1, Lowered: 1}) || s.score(7, 12) != 13 || s.count(`SELECT count(*) FROM item_correction`) != 0 {
		t.Fatalf("preview: %+v", effect)
	}
	s.want(400)(s.call(s.bu, "POST", base+"/corrections/z2", map[string]any{"version": 0, "mode": "key", "correct": []string{"Tidak ada"}, "reason": "x"}, nil, "", nil))
	s.want(400)(s.call(s.bu, "POST", base+"/corrections/z2", map[string]any{"version": 0, "mode": "all", "reason": " "}, nil, "", nil))
	s.want(200)(s.call(s.bu, "POST", base+"/corrections/z2", fix, nil, "", nil))
	if a, b := s.score(7, 12), s.score(7, 13); a != 18 || b != 0 {
		t.Fatalf("after correction: %v %v", a, b)
	}
	s.want(409)(s.call(s.admin, "POST", strings.Replace(base, "/teacher", "/admin", 1)+"/corrections/z2", fix, nil, "", nil)) // stale version

	// Pak B's student was ill and sits the makeup later, with the same questions and correction.
	testutil.SeedExamSession(t, s.d, 9, 1, 7, "2026-01-05 01:00:00", "2026-01-05 02:00:00", "NINE99", "aktif")
	s.sit(9, 14, "z", map[int]string{2: "Lain", 4: "Kunci"})
	s.exec(`UPDATE exam_session SET status='selesai' WHERE id=9`)
	if v := s.score(9, 14); v != 10 {
		t.Fatalf("makeup: %v", v)
	}

	// Every student who got the question keeps full points, then the correction is withdrawn.
	s.want(200)(s.call(s.bu, "POST", base+"/corrections/z2", map[string]any{"version": 1, "mode": "all", "reason": "Soal rancu"}, nil, "", nil))
	if got := []float64{s.score(7, 12), s.score(7, 13), s.score(9, 14)}; !slices.Equal(got, []float64{18, 5, 10}) {
		t.Fatal(got)
	}
	grade["awarded_points"], grade["version"], grade["reason"] = 4, 1, "Dibaca ulang"
	s.want(200)(s.call(s.bu, "POST", "/teacher/teaching/essays/grade", grade, nil, "", nil))
	if v := s.score(7, 12); v != 14 {
		t.Fatalf("essay after correction: %v", v)
	}
	s.want(200)(s.call(s.bu, "POST", base+"/corrections/z2", map[string]any{"version": 2, "mode": "none", "reason": "Ternyata benar"}, nil, "", nil))
	if got := []float64{s.score(7, 12), s.score(7, 13), s.score(9, 14)}; !slices.Equal(got, []float64{9, 5, 5}) {
		t.Fatal(got)
	}

	// Each teacher sees the results of their own class only.
	const analysis = "/teacher/teaching/item-analysis?view=responses"
	for app, want := range map[*fiber.App][]string{s.bu: {"XI-1", "XI-2"}, s.pak: {"XI-3"}} {
		var report responseAnalysis
		s.want(200)(s.call(app, "GET", analysis, nil, nil, "", &report))
		var names []string
		for _, k := range report.Classes {
			names = append(names, k.Name)
		}
		slices.Sort(names)
		if !slices.Equal(names, want) {
			t.Fatalf("classes %v, want %v", names, want)
		}
		if can := slices.ContainsFunc(report.Items, func(i *responseItem) bool { return i.CanCorrect }); can != (app == s.bu) {
			t.Fatalf("%v may correct: %v", want, can)
		}
	}

	// A provisional score becomes final by itself with the last essay, and follows later changes.
	student := func(id int) (row ExamResultRow, live LiveStudentStatus) {
		t.Helper()
		var rows []ExamResultRow
		s.want(200)(s.call(s.bu, "GET", "/teacher/teaching/results", nil, nil, "", &rows))
		i := slices.IndexFunc(rows, func(r ExamResultRow) bool {
			return r.PesertaID == id && r.ExamSessionID != nil && *r.ExamSessionID == 7
		})
		room, err := fetchRoomStatus(1, int(s.count(`SELECT COALESCE(ruang_id,0) FROM peserta WHERE id=`+strconv.Itoa(id))), 7)
		if err != nil {
			t.Fatal(err)
		}
		j := slices.IndexFunc(room, func(l LiveStudentStatus) bool { return l.ID == id })
		if i < 0 || j < 0 {
			t.Fatalf("student %d is missing: %d %d", id, i, j)
		}
		return rows[i], room[j]
	}
	valid := func(v float64) sql.NullFloat64 { return sql.NullFloat64{Float64: v, Valid: true} }
	row, live := student(13)
	if row.NilaiSementara == nil || live.NilaiSementara == nil || *live.NilaiSementara != *row.NilaiSementara || live.Nilai != nil || row.Tuntas != nil || live.PendingEssayCount != 1 || row.PendingEssayCount != 1 {
		t.Fatalf("before grading: %+v %+v", row, live)
	}
	essay := s.count(`SELECT d.id FROM hasil_tes_detail d JOIN hasil_tes h ON h.id=d.hasil_tes_id WHERE h.peserta_id=13 AND h.exam_session_id=7 AND d.question_type='essayQuestion'`)
	for version, points := range []float64{6, 2} {
		s.want(200)(s.call(s.bu, "POST", "/teacher/teaching/essays/grade", map[string]any{"detail_id": essay, "awarded_points": points, "version": version, "reason": "Dibaca"}, nil, "", nil))
		row, live = student(13)
		want := finalScore(valid(5+points), valid(row.SkorMaks), false)
		if row.NilaiSementara != nil || live.NilaiSementara != nil || row.Nilai == nil || *row.Nilai != *want || live.Nilai == nil || *live.Nilai != *want || row.Tuntas == nil || live.PendingEssayCount != 0 {
			t.Fatalf("after grading with %v: %+v %+v", points, row, live)
		}
	}
	if body := s.want(200)(s.call(s.bu, "GET", "/teacher/teaching/results/export/csv", nil, nil, "", nil)); strings.Contains(body, "sementara") || strings.Contains(body, "Menunggu") {
		t.Fatal(body)
	}
}

func TestSharedPackageAcceptsMoreClasses(t *testing.T) {
	s := newSharedSchool(t)
	id := s.upload(s.bu, "/teacher", map[string]string{"assignment_ids": "[1]"})
	path := fmt.Sprintf("/teacher/teaching/packages/%d/classes", id)
	if got := s.packages(s.pak, "/teacher"); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	s.want(403)(s.call(s.bu, "POST", path, map[string]any{"assignment_ids": []int{4}}, nil, "", nil))
	s.want(200)(s.call(s.bu, "POST", path, map[string]any{"assignment_ids": []int{3}}, nil, "", nil))
	if got := s.packages(s.pak, "/teacher"); len(got) != 1 || len(got[0].Classes) != 2 {
		t.Fatalf("%+v", got)
	}
	s.want(403)(s.call(s.pak, "POST", path, map[string]any{"assignment_ids": []int{2}}, nil, "", nil))
}

func TestReplacementWaitsForOfflineTransfer(t *testing.T) {
	s := newSharedSchool(t)
	id := s.upload(s.bu, "/teacher", map[string]string{"assignment_ids": "[1]"})
	testutil.SeedExam(t, s.d, 7, 1, 2, &id)
	testutil.SeedExamSession(t, s.d, 7, 1, 7, "2099-01-01 01:00:00", "2099-01-01 02:00:00", "SEVEN7", "terjadwal")
	path := fmt.Sprintf("/teacher/teaching/packages/%d/replace", id)
	var staged packageReplacement
	s.want(200)(s.call(s.bu, "POST", path, nil, sharedQuiz(t, "z", question), "MTK.zip", &staged))
	s.exec(`INSERT INTO exam_handoff_peer(tenant_id,id,name,public_key,paired_by) VALUES(1,?,'B','k',1)`, sixtyFour)
	s.exec(`INSERT INTO exam_handoff(id,tenant_id,session_id,peer_id,direction,state,snapshot_digest) VALUES('h',1,7,?,'source','prepared',?)`, sixtyFour, sixtyFour)
	s.want(409)(s.call(s.bu, "POST", fmt.Sprintf("%s/%d/confirm", path, staged.ID), nil, nil, "", nil))
	if n := s.count(`SELECT count(*) FROM exam WHERE soal_package_id=?`, id); n != 1 {
		t.Fatal("exam changed during a transfer")
	}
}
