package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

func TestTeachingUploadLostResponseReconcilesWithoutDuplicate(t *testing.T) {
	d := seedScopeFixture(t)
	lastDir := soalStorageDir
	SetSoalStorageDir(t.TempDir())
	t.Cleanup(func() { SetSoalStorageDir(lastDir) })
	for _, q := range []string{
		`INSERT INTO teacher_account(id,tenant_id,username,name,password_hash) VALUES (1,1,'guru','Guru Satu','unused'), (2,1,'lain','Guru Dua','unused')`,
		`INSERT INTO kelas_mapel (tenant_id,kelas_id,mapel_id,is_active) VALUES (1,1,1,1)`,
		`INSERT INTO teaching_assignment(id,tenant_id,teacher_id,class_id,subject_id,academic_year,semester) VALUES (1,1,1,1,1,'2026/2027',1)`,
	} {
		if _, err := d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	key := strings.Repeat("a", 32)
	data := buildZipBytes(t, testutil.ExamFiles("Latihan"))
	const path = "/teacher/teaching/packages"
	type result struct {
		Data struct {
			ID   int
			Nama string
		}
	}
	upload := func(app *fiber.App, path, key, name string) (int, result) {
		t.Helper()
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		if err := w.WriteField("assignment_ids", "[1]"); err != nil {
			t.Fatal(err)
		}
		if err := w.WriteField("attempt", key); err != nil {
			t.Fatal(err)
		}
		if err := w.WriteField("nama", name); err != nil {
			t.Fatal(err)
		}
		f, err := w.CreateFormFile("file", "Soal.zip")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(data); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", path, &b)
		req.Header.Set("Content-Type", w.FormDataContentType())
		r, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		raw, _ := io.ReadAll(r.Body)
		var res result
		if err := json.Unmarshal(raw, &res); err != nil {
			t.Fatal(err)
		}
		return r.StatusCode, res
	}
	teacher := teachingTestApp("teacher", 1)
	recoveryPath := path + "/_attempt/" + key
	if r, body := getRaw(t, teacher, recoveryPath); r.StatusCode != 200 || !strings.Contains(body, `"data":{"stored":false}`) {
		t.Fatalf("missing attempt has to return explicit status: %d %s", r.StatusCode, body)
	}
	if status, _ := upload(teacher, path, key, "Ujian A"); status != 200 {
		t.Fatalf("initial upload: %d", status)
	}
	// Ignore the original output (client disconnected after sending all bytes).
	r, body := getRaw(t, teacher, recoveryPath)
	var recovered result
	if r.StatusCode != 200 || !strings.Contains(body, `"stored":true`) || json.Unmarshal([]byte(body), &recovered) != nil || recovered.Data.ID < 1 || recovered.Data.Nama != "Ujian A" {
		t.Fatalf("cannot reconcile committed upload: %d %s", r.StatusCode, body)
	}
	if status, replayed := upload(teacher, path, key, "Ujian A"); status != 200 || replayed.Data.ID != recovered.Data.ID {
		t.Fatalf("replay: %d, %+v", status, replayed)
	}
	if status, _ := upload(teacher, path, key, "Ujian B"); status != 409 {
		t.Fatalf("different intent reused key: %d", status)
	}
	if status, repeat := upload(teacher, path, strings.Repeat("b", 32), "Ujian A"); status != 200 || repeat.Data.ID == recovered.Data.ID {
		t.Fatalf("new intentional upload blocked: %d, %+v", status, repeat)
	}
	for _, other := range []struct {
		role  string
		actor int
		path  string
	}{
		{"teacher", 2, recoveryPath},
		{"admin", 1, strings.Replace(recoveryPath, "/teacher", "/admin", 1)},
	} {
		if _, body := getRaw(t, teachingTestApp(other.role, other.actor), other.path); strings.Contains(body, "Ujian A") {
			t.Fatal("unexpected result visibility")
		}
	}
	dirs, err := os.ReadDir(soalStorageDir + "/default")
	if err != nil || len(dirs) != 2 {
		t.Fatalf("expected exactly two stored archives, got %v %v", dirs, err)
	}
	var count int
	if err := d.QueryRow("SELECT COUNT(*) FROM teaching_package").Scan(&count); err != nil || count != 2 {
		t.Fatalf("expected two records, got %d %v", count, err)
	}
}
