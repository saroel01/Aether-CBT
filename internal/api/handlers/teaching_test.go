package handlers

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/testutil"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/api/middleware"
	"github.com/saroel01/aether-cbt/internal/db"
)

func teachingTestApp(role string, id int) *fiber.App {
	app := scopeApp(role, id)
	app.Post("/admin/exams", middleware.RequireRoles("admin", "superadmin"), CreateExam)
	app.Put("/admin/exams/:id", middleware.RequireRoles("admin", "superadmin"), UpdateExam)
	app.Post("/admin/exam-sessions/:id/classes", middleware.RequireRoles("admin", "superadmin"), LinkSessionClasses)
	RegisterTeachingRoutes(app, middleware.RequireRoles("admin", "superadmin"))
	return app
}

func TestTeachingAssignmentLifecycle(t *testing.T) {
	seedScopeFixture(t)
	for _, stmt := range []string{
		`INSERT INTO teacher_account(id,tenant_id,username,name,password_hash) VALUES (1,1,'guru','Guru Satu','unused'),(2,1,'lain','Guru Dua','unused')`,
		`INSERT INTO kelas_mapel (tenant_id,kelas_id,mapel_id,is_active) VALUES (1,1,1,1)`,
	} {
		if _, err := db.DB.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	admin := teachingTestApp("admin", 1)
	teacher := teachingTestApp("teacher", 1)
	const path = "/admin/teaching/assignments"
	const data = `{"teacher_id":1,"class_id":1,"subject_id":1,"academic_year":"2026/2027","semester":1}`
	r := doJSON(t, teacher, "POST", path, strings.NewReader(data))
	if r.StatusCode != 403 {
		t.Fatalf("teacher writes assignment: %d", r.StatusCode)
	}
	if r := doJSON(t, admin, "POST", path, strings.NewReader(data)); r.StatusCode != 200 {
		t.Fatalf("valid assignment: %d", r.StatusCode)
	}
	if r := doJSON(t, admin, "POST", path, strings.NewReader(data)); r.StatusCode != 409 {
		t.Fatalf("duplicate assignment: %d", r.StatusCode)
	}
	if r, body := getRaw(t, teacher, "/teacher/teaching/assignments"); r.StatusCode != 200 || !strings.Contains(body, "Informatika") {
		t.Fatal(body)
	}
	if _, body := getRaw(t, teachingTestApp("teacher", 2), "/teacher/teaching/assignments"); strings.Contains(body, "Informatika") {
		t.Fatal(body)
	}
	if r := doJSON(t, admin, "DELETE", path+"/1", nil); r.StatusCode != 200 {
		t.Fatalf("revoke assignment: %d", r.StatusCode)
	}
	if _, body := getRaw(t, teacher, "/teacher/teaching/assignments"); strings.Contains(body, "Informatika") {
		t.Fatal(body)
	}
}

func postTeachingUpload(t *testing.T, app *fiber.App, prefix, ids string) *http.Response {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	if err := w.WriteField("assignment_ids", ids); err != nil {
		t.Fatal(err)
	}
	fw, err := w.CreateFormFile("file", "Kimia.zip")
	if err != nil {
		t.Fatal(err)
	}
	data := `{"d":{"sl":{"g":[{"s":{"st":"allQuestions"},"S":[{"i":"q1","tp":"MultipleChoice","D":{"d":["Q"]},"s":{"e":{"t":"byQuestion","pt":5}},"C":{"chs":[{"c":true,"t":{"d":["RahasiaBenar"]}},{"c":false,"t":{"d":["Salah"]}}]}}]}]}}}`
	index := `<html><script>var data = "` + base64.StdEncoding.EncodeToString([]byte(data)) + `";</script></html>`
	if _, err = fw.Write(buildZipBytes(t, map[string]string{"index.html": index})); err != nil {
		t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", prefix+"/teaching/packages", &b)
	req.Header.Set("Content-Type", w.FormDataContentType())
	r, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestTeachingPackagesAndAnalysisScopes(t *testing.T) {
	d := seedScopeFixture(t)
	lastDir := soalStorageDir
	SetSoalStorageDir(t.TempDir())
	t.Cleanup(func() { SetSoalStorageDir(lastDir) })
	testutil.SeedTenant(t, d, 2, "other", "Other School")
	testutil.SeedKelas(t, d, 2, 1, "XI-2")
	testutil.SeedKelas(t, d, 3, 1, "XI-3")
	testutil.SeedKelas(t, d, 4, 2, "XI-4")
	testutil.SeedMapel(t, d, 2, 2, "Informatika", "INF")
	testutil.SeedMapel(t, d, 3, 1, "Kimia", "KIM")
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := d.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO teacher_account(id,tenant_id,username,name,password_hash) VALUES
   (1,1,'guru','Guru Satu','unused'),(2,1,'lain','Guru Dua','unused'),(3,2,'luar','Guru Luar','unused')`)
	exec(`INSERT INTO kelas_mapel (tenant_id,kelas_id,mapel_id,is_active) VALUES (1,1,1,1),(1,2,1,1),(1,3,1,1),(2,4,2,1)`)
	exec(`INSERT INTO teaching_assignment(id,tenant_id,teacher_id,class_id,subject_id,academic_year,semester)
 VALUES (1,1,1,1,1,'2026/2027',1),(2,1,1,2,1,'2026/2027',1),(3,1,2,2,1,'2026/2027',1),
 (4,1,1,3,1,'2026/2027',2),(5,2,3,4,2,'2026/2027',1)`)
	admin := teachingTestApp("admin", 99)
	teacher := teachingTestApp("teacher", 1)
	otherTeacher := teachingTestApp("teacher", 2)
	supervisor := teachingTestApp("supervisor", 1)
	const path = "/teacher/teaching/packages"
	for _, tc := range []struct {
		app       *fiber.App
		path, ids string
		status    int
	}{
		{teacher, "/teacher", "[]", 400}, {teacher, "/teacher", "[3]", 403}, {teacher, "/teacher", "[1,4]", 403},
		{teacher, "/teacher", "[5]", 403}, {admin, "/admin", "[5]", 403}, {admin, "/admin", "[1,3]", 403},
		{teacher, "/teacher", "[1,1]", 403}, {supervisor, "/teacher", "[1]", 403},
	} {
		r := postTeachingUpload(t, tc.app, tc.path, tc.ids)
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != tc.status {
			t.Fatalf("%s %s: %d vs %d: %s", tc.path, tc.ids, r.StatusCode, tc.status, b)
		}
	}
	if files, _ := filepath.Glob(filepath.Join(soalStorageDir, "default", "*")); len(files) != 0 {
		t.Fatalf("rejected uploads left files: %v", files)
	}

	r := postTeachingUpload(t, admin, "/admin", "[1,2]")
	var result struct{ Data teachingPackage }
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 200 || json.Unmarshal(b, &result) != nil || result.Data.ID < 1 || result.Data.Nama != "Informatika" || // named after the assignment, not the file
		result.Data.TeacherID != 1 || strings.Contains(string(b), "RahasiaBenar") {
		t.Fatalf("admin upload: %d %s", r.StatusCode, b)
	}
	p := result.Data
	if _, err := os.Stat(filepath.Join(soalStorageDir, "default", p.PackageUUID, p.EntryPath)); err != nil {
		t.Fatal(err)
	}
	r = postTeachingUpload(t, teacher, "/teacher", "[1]")
	if r.StatusCode != 200 {
		t.Fatalf("teacher upload: %d", r.StatusCode)
	}
	r.Body.Close()
	if _, body := getRaw(t, teacher, path); !strings.Contains(body, `"nama":"Informatika"`) || strings.Contains(body, "RahasiaBenar") {
		t.Fatal(body)
	}
	// Another teacher of XI-2 may read what their class will get, but not change it.
	if _, body := getRaw(t, otherTeacher, path); strings.Count(body, `"nama":"Informatika"`) != 1 || !strings.Contains(body, `"viewer":true`) || strings.Contains(body, "RahasiaBenar") {
		t.Fatal(body)
	}
	if r, _ := getRaw(t, otherTeacher, fmt.Sprintf("%s/%d/blueprint", path, p.ID+1)); r.StatusCode != 404 {
		t.Fatalf("package of another class: %d", r.StatusCode)
	}
	if r, _ := getRaw(t, supervisor, fmt.Sprintf("%s/%d/blueprint", path, p.ID)); r.StatusCode != 403 {
		t.Fatalf("supervisor blueprint: %d", r.StatusCode)
	}
	blueprintPath := fmt.Sprintf("%s/%d/blueprint", path, p.ID)
	resp, body := getRaw(t, teacher, blueprintPath)
	var plan struct{ Data blueprintDocument }
	if resp.StatusCode != 200 || json.Unmarshal([]byte(body), &plan) != nil || len(plan.Data.Questions) != 1 || plan.Data.BlueprintLocked {
		t.Fatal(body)
	}
	edit := fmt.Sprintf(`{"version":0,"revision":%q,"changes":[{"question_id":"q1","material":"Larutan","tp":"","indicator":""}]}`, plan.Data.Revision)
	if r := doJSON(t, teacher, "PUT", blueprintPath, strings.NewReader(edit)); r.StatusCode != 200 {
		t.Fatalf("save blueprint: %d", r.StatusCode)
	}
	if r := doJSON(t, otherTeacher, "PUT", blueprintPath, strings.NewReader(strings.Replace(edit, `"version":0`, `"version":1`, 1))); r.StatusCode != 403 {
		t.Fatalf("colleague changes blueprint: %d", r.StatusCode)
	}
	var owner, actor int
	var role string
	if err := d.QueryRow(`SELECT teacher_id,actor_id,actor_role FROM teaching_event WHERE action='upload' AND package_id=?`, p.ID).Scan(&owner, &actor, &role); err != nil || owner != 1 || actor != 99 || role != "admin" {
		t.Fatalf("audit: %d %d %s %v", owner, actor, role, err)
	}
	var key string
	if err := d.QueryRow(`SELECT answer_key FROM soal_package WHERE id=?`, p.ID).Scan(&key); err != nil {
		t.Fatal(err)
	}
	wrongExam := fmt.Sprintf(`{"mapel_id":3,"soal_package_id":%d}`, p.ID)
	if r := doJSON(t, admin, "POST", "/admin/exams", strings.NewReader(wrongExam)); r.StatusCode != 422 {
		t.Fatalf("wrong subject accepts teaching package: %d", r.StatusCode)
	}
	exec(`UPDATE exam_session SET status='draft' WHERE id=1`)
	exec(`UPDATE exam SET soal_package_id=? WHERE id=1`, p.ID)
	if r := doJSON(t, admin, "POST", "/admin/exam-sessions/1/classes", strings.NewReader(`{"kelas_ids":[3]}`)); r.StatusCode != 422 {
		t.Fatalf("wrong class linked to teaching package: %d", r.StatusCode)
	}
	if r := doJSON(t, admin, "POST", "/admin/exam-sessions/1/classes", strings.NewReader(`{"kelas_ids":[1]}`)); r.StatusCode != 200 {
		t.Fatalf("valid class link: %d", r.StatusCode)
	}
	if r := doJSON(t, admin, "POST", "/admin/exam-sessions/1/classes", strings.NewReader(`{"kelas_ids":[2,3]}`)); r.StatusCode != 422 {
		t.Fatalf("mixed class link: %d", r.StatusCode)
	}
	var links int
	if err := d.QueryRow(`SELECT COUNT(*) FROM exam_session_kelas WHERE session_id=1 AND kelas_id<>1`).Scan(&links); err != nil || links != 0 {
		t.Fatalf("mixed link partially mutated session: %d %v", links, err)
	}
	exec(`UPDATE exam_session SET status='aktif',waktu_selesai=datetime('now','+1 hour') WHERE id=1`)
	wrongPackage := `{"mapel_id":1,"soal_package_id":20}`
	if r := doJSON(t, admin, "PUT", "/admin/exams/1", strings.NewReader(wrongPackage)); r.StatusCode != 409 {
		t.Fatalf("active package changed: %d", r.StatusCode)
	}
	exec(`UPDATE hasil_tes SET analysis_package_id=?,analysis_class_id=1,analysis_key_hash=? WHERE id=1`, p.ID, submission.PayloadHash(key))
	exec(`UPDATE hasil_tes SET analysis_package_id=?,analysis_class_id=2,analysis_key_hash=? WHERE id=2`, p.ID, submission.PayloadHash(key))
	exec(`UPDATE hasil_tes_detail SET question_type='multipleChoiceQuestion' WHERE hasil_tes_id IN (1,2)`)
	updatedEdit := strings.Replace(strings.Replace(edit, `"version":0`, `"version":1`, 1), "Larutan", "Asam", 1)
	if r := doJSON(t, teacher, "PUT", blueprintPath, strings.NewReader(updatedEdit)); r.StatusCode != 409 {
		t.Fatalf("active blueprint: %d", r.StatusCode)
	}
	if _, body := getRaw(t, teacher, blueprintPath); !strings.Contains(body, `"blueprint_locked":true`) {
		t.Fatal(body)
	}
	// Nobody has to close the schedule before the kisi-kisi can be finished.
	exec(`UPDATE exam_session SET waktu_selesai=datetime('now','-10 minutes') WHERE id=1`)
	if _, body := getRaw(t, teacher, blueprintPath); strings.Contains(body, `"blueprint_locked":true`) {
		t.Fatalf("still locked after the exam: %s", body)
	}
	// Move the current student; the class where they sat the exam remains historical.
	exec(`UPDATE peserta SET kelas_id=2 WHERE id=1`)
	const analysis = "/teacher/teaching/item-analysis"
	const scoresPath = "/teacher/teaching/results"
	exec(`UPDATE exam_session SET waktu_selesai=datetime('now','+1 hour') WHERE id=1`)
	if _, body := getRaw(t, teacher, analysis+"?session_id=1"); strings.Contains(body, `"name":"X"`) {
		t.Fatalf("active wave revealed in options: %s", body)
	}
	// Scores do not wait for the other students, unlike the analysis.
	if _, body := getRaw(t, teacher, scoresPath); strings.Count(body, `"nama_kelas":"X"`) != 1 {
		t.Fatalf("scores while the exam runs: %s", body)
	}
	if _, body := getRaw(t, teacher, "/teacher/teaching/analysis-filters?for=scores"); !strings.Contains(body, `"name":"X"`) {
		t.Fatalf("score filters while the exam runs: %s", body)
	}
	if _, body := getRaw(t, teacher, scoresPath+"/progress?session_id=1"); !strings.Contains(body, `"submitted":1,"expected":`) {
		t.Fatalf("progress of own class: %s", body)
	}
	if _, body := getRaw(t, otherTeacher, scoresPath+"/progress?session_id=1"); !strings.Contains(body, `"submitted":0,"expected":0`) {
		t.Fatalf("progress of a class someone else teaches: %s", body)
	}
	// The analysis opens when the time is up, before an admin closes the exam.
	exec(`UPDATE exam_session SET waktu_selesai=datetime('now','-1 minute') WHERE id=1`)
	if _, body := getRaw(t, teacher, analysis+"?session_id=1"); !strings.Contains(body, "Larutan") {
		t.Fatalf("analysis after the time is up: %s", body)
	}
	exec(`UPDATE exam_session SET status='dibatalkan' WHERE id=1`)
	if _, body := getRaw(t, teacher, scoresPath); strings.Contains(body, `"nama_kelas":"X"`) {
		t.Fatalf("scores of a cancelled exam: %s", body)
	}
	exec(`UPDATE exam_session SET status='selesai' WHERE id=1`)
	if _, body := getRaw(t, teacher, analysis+"?session_id=1"); !strings.Contains(body, "Larutan") || !strings.Contains(body, `"name":"X"`) {
		t.Fatalf("finalized scope: %s", body)
	}
	if _, body := getRaw(t, otherTeacher, analysis+"?class_id=1"); strings.Contains(body, `"name":"X"`) {
		t.Fatalf("foreign options: %s", body)
	}
	if _, body := getRaw(t, otherTeacher, analysis+"?class_id=2"); !strings.Contains(body, "Larutan") || strings.Contains(body, `"name":"X"`) {
		t.Fatalf("shared scope: %s", body)
	}
	peer := strings.Repeat("a", 64)
	digest := strings.Repeat("b", 64)
	exec(`INSERT INTO exam_handoff_peer(tenant_id,id,name,public_key,paired_by) VALUES(1,?,'LAN','fake',99)`, peer)
	exec(`INSERT INTO exam_handoff(id,tenant_id,session_id,peer_id,direction,state,snapshot_digest) VALUES('transfer',1,1,?,'source','prepared',?)`, peer, digest)
	if r := doJSON(t, teacher, "PUT", blueprintPath, strings.NewReader(updatedEdit)); r.StatusCode != 409 {
		t.Fatalf("pending transfer must lock: %d", r.StatusCode)
	}
	exec(`UPDATE exam_handoff SET state='abandoned' WHERE id='transfer'`)
	if r := doJSON(t, teacher, "PUT", blueprintPath, strings.NewReader(updatedEdit)); r.StatusCode != 200 {
		t.Fatalf("closed source blueprint must allow annotation: %d", r.StatusCode)
	}
	if _, body := getRaw(t, teacher, analysis+"?session_id=1"); !strings.Contains(body, "Asam") {
		t.Fatal(body)
	}
	var score float64
	if err := d.QueryRow(`SELECT skor FROM hasil_tes WHERE id=1`).Scan(&score); err != nil || score != 10 {
		t.Fatalf("annotation changed score: %v %v", score, err)
	}
	if r := doJSON(t, admin, "DELETE", "/admin/teaching/assignments/1", nil); r.StatusCode != 200 {
		t.Fatalf("revoke: %d", r.StatusCode)
	}
	if _, body := getRaw(t, teacher, analysis+"?class_id=1"); strings.Contains(body, `"name":"X"`) {
		t.Fatalf("revoked options: %s", body)
	}
	if r := doJSON(t, admin, "DELETE", "/admin/teaching/assignments/2", nil); r.StatusCode != 200 {
		t.Fatalf("revoke all: %d", r.StatusCode)
	}
	if r, _ := getRaw(t, teacher, blueprintPath); r.StatusCode != 404 {
		t.Fatalf("revoked blueprint: %d", r.StatusCode)
	}
	adminBlueprint := fmt.Sprintf("/admin/teaching/packages/%d/blueprint", p.ID)
	newEdit := strings.Replace(strings.Replace(updatedEdit, `"version":1`, `"version":2`, 1), "Asam", "Basa", 1)
	if r := doJSON(t, admin, "PUT", adminBlueprint, strings.NewReader(newEdit)); r.StatusCode != 200 {
		t.Fatalf("admin cannot assist after teacher reassignment: %d", r.StatusCode)
	}
	if _, body := getRaw(t, otherTeacher, analysis+"?class_id=2"); !strings.Contains(body, "Basa") {
		t.Fatal(body)
	}
	const filtersPath = "/teacher/teaching/analysis-filters"
	if r, body := getRaw(t, otherTeacher, filtersPath); r.StatusCode != 200 ||
		!strings.Contains(body, fmt.Sprintf(`"id":%d,"name":"Informatika"`, p.ID)) ||
		!strings.Contains(body, `"name":"XI-2"`) || strings.Contains(body, `"name":"X"`) ||
		strings.Contains(body, `"items"`) {
		t.Fatalf("assigned teacher should see matching filters only: %d %s", r.StatusCode, body)
	}
	if r, body := getRaw(t, teacher, filtersPath); r.StatusCode != 200 || strings.Contains(body, `"name":"Kimia"`) {
		t.Fatalf("revoked teacher should lose the filters: %d %s", r.StatusCode, body)
	}

	if err := d.QueryRow(`SELECT actor_id,teacher_id FROM teaching_event WHERE action='blueprint' AND package_id=? ORDER BY version DESC LIMIT 1`, p.ID).Scan(&actor, &owner); err != nil || actor != 99 || owner != 1 {
		t.Fatalf("admin annotation audit: %d %d %v", actor, owner, err)
	}

}
