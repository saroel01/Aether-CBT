package handlers

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/ispring"
)

func checkTestIndex(correct bool) string {
	flag := "false"
	if correct {
		flag = "true"
	}
	data := `{"d":{"sl":{"g":[{"T":"PG","s":{"st":"allQuestions"},"S":[{"i":"q1","tp":"MultipleChoice","D":{"d":["Q"]},"s":{"e":{"t":"byQuestion","pt":5}},"C":{"chs":[{"c":` + flag + `,"t":{"d":["A"]}},{"c":false,"t":{"d":["B"]}}]}}]}]}}}`
	return `<html><script>var data = "` + base64.StdEncoding.EncodeToString([]byte(data)) + `";</script></html>`
}

func uploadForCheck(t *testing.T, app *fiber.App, path, index string) (int, ispring.CheckReport) {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	if err := w.WriteField("assignment_ids", "[1]"); err != nil {
		t.Fatal(err)
	}
	f, err := w.CreateFormFile("file", "Paket.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(buildZipBytes(t, map[string]string{"index.html": index})); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", path, &b)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct{ Data ispring.CheckReport }
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, out.Data
}

func TestPackageCheckForAdminAndTeacher(t *testing.T) {
	d := seedScopeFixture(t)
	dir := t.TempDir()
	lastDir := soalStorageDir
	SetSoalStorageDir(dir)
	t.Cleanup(func() { SetSoalStorageDir(lastDir) })
	for _, q := range []string{
		`INSERT INTO teacher_account(id,tenant_id,username,name,password_hash) VALUES (1,1,'guru','Guru Satu','unused'),(2,1,'lain','Guru Dua','unused')`,
		`INSERT INTO kelas_mapel (tenant_id,kelas_id,mapel_id,is_active) VALUES (1,1,1,1)`,
		`INSERT INTO teaching_assignment(id,tenant_id,teacher_id,class_id,subject_id,academic_year,semester) VALUES (1,1,1,1,1,'2026/2027',1)`,
	} {
		if _, err := d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	admin := teachingTestApp("admin", 99)
	admin.Post("/admin/soal-packages/upload", UploadSoalPackage)
	admin.Post("/admin/soal-packages/:id/check", CheckSoalPackage)
	teacher := teachingTestApp("teacher", 1)
	count := func() (n int) {
		t.Helper()
		if err := d.QueryRow(`SELECT COUNT(*) FROM soal_package`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := count()

	uploads := []struct {
		app  *fiber.App
		path string
	}{{teacher, "/teacher/teaching/packages"}, {admin, "/admin/teaching/packages"}, {admin, "/admin/soal-packages/upload"}}
	for _, u := range uploads {
		status, report := uploadForCheck(t, u.app, u.path, checkTestIndex(false))
		if status != 422 || report.ErrorCount != 1 || report.Findings[0].Code != "no_key" || report.Findings[0].Question != 1 {
			t.Fatalf("%s: %d %+v", u.path, status, report)
		}
	}
	if n := count(); n != before {
		t.Fatalf("refused packages were recorded: %d", n-before)
	}
	left, err := filepath.Glob(filepath.Join(dir, "*", "*"))
	if err != nil || len(left) != 0 {
		t.Fatalf("refused packages left on disk: %v %v", left, err)
	}

	for _, u := range uploads {
		if status, _ := uploadForCheck(t, u.app, u.path, checkTestIndex(true)); status != 200 {
			t.Fatalf("%s: clean package = %d", u.path, status)
		}
	}
	var id int
	var uuid, slug string
	var errorsFound sql.NullInt64
	if err := d.QueryRow(`SELECT p.id,p.package_uuid,p.check_errors,t.slug FROM soal_package p JOIN teaching_package tp ON tp.package_id=p.id JOIN tenants t ON t.id=p.tenant_id ORDER BY p.id DESC LIMIT 1`).
		Scan(&id, &uuid, &errorsFound, &slug); err != nil {
		t.Fatal(err)
	}
	if !errorsFound.Valid || errorsFound.Int64 != 0 {
		t.Fatalf("check_errors = %+v", errorsFound)
	}

	// A stored package that breaks later is reported and kept.
	if err := os.WriteFile(filepath.Join(dir, slug, uuid, "index.html"), []byte(checkTestIndex(false)), 0o644); err != nil {
		t.Fatal(err)
	}
	suffix := "/" + strconv.Itoa(id) + "/check"
	for _, tt := range []struct {
		app    *fiber.App
		path   string
		status int
	}{
		{teacher, "/teacher/teaching/packages", 200},
		{admin, "/admin/teaching/packages", 200},
		{admin, "/admin/soal-packages", 200},
		{teachingTestApp("teacher", 2), "/teacher/teaching/packages", 404},
		{teachingTestApp("supervisor", 1), "/teacher/teaching/packages", 403},
	} {
		if r := doJSON(t, tt.app, "POST", tt.path+suffix, nil); r.StatusCode != tt.status {
			t.Fatalf("%s: %d, want %d", tt.path, r.StatusCode, tt.status)
		}
	}
	if err := d.QueryRow(`SELECT check_errors FROM soal_package WHERE id=? AND deleted_at IS NULL`, id).Scan(&errorsFound); err != nil || errorsFound.Int64 != 1 {
		t.Fatalf("recorded errors = %+v, %v", errorsFound, err)
	}
}
