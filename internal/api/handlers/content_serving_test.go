package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/models"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

// enterableWindow returns a real-clock window that spans now (Requirement: content is
// enterable only while the server clock is inside [mulai, selesai]).
func enterableWindow() (time.Time, time.Time) {
	now := time.Now()
	return now.Add(-1 * time.Hour), now.Add(2 * time.Hour)
}

// contentSeed describes the tenant-scoped graph a content-serving test needs.
type contentSeed struct {
	tenantID, kelasID, ruangID, pesertaID, mapelID, packageID, examID        int
	slug, noID, nama, packageUUID, attemptToken, contentToken, token, status string
	mulai, selesai                                                           time.Time
}

// seedContentGraph inserts the full graph and an active cek_login bound to contentToken,
// returning the created session id. It bypasses service-level validation so tests can
// construct otherwise-rejected states (e.g. an active session on a package-less exam).
func seedContentGraph(t *testing.T, database *sql.DB, s contentSeed) int {
	t.Helper()
	testutil.SeedTenant(t, database, s.tenantID, s.slug, s.slug+" School")
	testutil.SeedKelas(t, database, s.kelasID, s.tenantID, "Kelas "+s.slug)
	testutil.SeedRuang(t, database, s.ruangID, s.tenantID, "Ruang "+s.slug)
	testutil.SeedPeserta(t, database, s.pesertaID, s.tenantID, s.kelasID, s.ruangID, s.noID, s.nama)
	testutil.SeedMapel(t, database, s.mapelID, s.tenantID, "Mapel "+s.slug, strings.ToUpper(s.slug))
	testutil.SeedSoalPackage(t, database, s.packageID, s.tenantID, "Pkg "+s.slug, s.packageUUID)
	testutil.SeedExam(t, database, s.examID, s.tenantID, s.mapelID, &s.packageID)
	sess, err := repository.NewExamSessionRepository(database).Create(s.tenantID, repository.SessionInput{
		ExamID: s.examID, WaktuMulai: s.mulai, WaktuSelesai: s.selesai,
		Token: s.token, Status: s.status,
	})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	cek := repository.NewCekLoginRepository(database)
	if err := cek.Start(s.tenantID, s.pesertaID, sess.ID, s.attemptToken); err != nil {
		t.Fatalf("start cek_login: %v", err)
	}
	if err := cek.SetContentToken(s.tenantID, s.pesertaID, sess.ID, s.contentToken); err != nil {
		t.Fatalf("set content token: %v", err)
	}
	return sess.ID
}

// writePackage stores a readable package whose first question is marker.
func writePackage(t *testing.T, storageDir, slug, uuid, marker string) {
	t.Helper()
	testutil.WriteExamPackage(t, storageDir, slug, uuid, marker)
}

// useExamPackage stores the contents of packages of the default school for this test.
func useExamPackage(t *testing.T, uuids ...string) {
	t.Helper()
	last := soalStorageDir
	SetSoalStorageDir(t.TempDir())
	t.Cleanup(func() { SetSoalStorageDir(last) })
	for _, uuid := range uuids {
		writePackage(t, soalStorageDir, "default", uuid, "Ibu kota Indonesia?")
	}
}

// answersRequest submits a finished exam whose first question is answered with option.
func answersRequest(t *testing.T, noID, attemptToken, option string) *http.Request {
	t.Helper()
	picks := 0
	if found, err := submission.PaperByToken(context.Background(), db.DB, attemptToken); err == nil {
		doc, err := soalpkg.LoadDocument(filepath.Join(soalStorageDir, found.TenantSlug, found.PackageUUID))
		if err != nil {
			t.Fatal(err)
		}
		sheet, _ := found.Paper.Sheet(doc)
		for i, o := range sheet.Questions[0].Options {
			if strings.Contains(o.HTML, option) {
				picks = i
			}
		}
	}
	body := fmt.Sprintf(`{"attempt_token":%q,"no_id":%q,"answers":[{"picks":[%d]},{}]}`, attemptToken, noID, picks)
	req := httptest.NewRequest(http.MethodPost, "/api/exam/submit", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req
}

// getContent requests one of the exam content routes with a content cookie.
func getContent(t *testing.T, app *fiber.App, path, token string, header ...string) (*http.Response, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/exam/content/"+path, nil)
	if token != "" {
		req.Header.Set("Cookie", "aether_exam="+token)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, string(body)
}

// newContentTestAppReal wires the content route over a migrated DB and a temp storage dir,
// restoring the global storage dir on cleanup. The tenant is derived from the cookie token,
// so the test middleware's tenant_id is irrelevant (and no role guard is applied).
func newContentTestAppReal(t *testing.T) (*fiber.App, *sql.DB, string, func()) {
	t.Helper()
	app, _, database, cleanup := newAdminTestApp(t, "student")
	dir := t.TempDir()
	SetSoalStorageDir(dir)
	app.Get("/api/exam/content/questions", GetExamQuestions)
	app.Get("/api/exam/content/files/:file", GetExamFile)
	return app, database, dir, func() { SetSoalStorageDir("data/soal"); cleanup() }
}

func defaultTenant1Seed(token string) contentSeed {
	mulai, selesai := enterableWindow()
	return contentSeed{
		tenantID: 1, kelasID: 1, ruangID: 1, pesertaID: 1, mapelID: 1, packageID: 10, examID: 1,
		slug: "default", noID: "2026001", nama: "Siswa", packageUUID: "uuid-10",
		attemptToken: "att-1", contentToken: token, token: "TOK", status: models.SessionStatusAktif,
		mulai: mulai, selesai: selesai,
	}
}

func TestGetExamQuestions(t *testing.T) {
	app, database, dir, cleanup := newContentTestAppReal(t)
	defer cleanup()
	seedContentGraph(t, database, defaultTenant1Seed("ct-1"))
	writePackage(t, dir, "default", "uuid-10", "Ibu kota Indonesia?")

	resp, body := getContent(t, app, "questions", "ct-1")
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("status = %d, cache = %q: %s", resp.StatusCode, resp.Header.Get("Cache-Control"), body)
	}
	var out struct {
		Data struct {
			AttemptKey string `json:"attempt_key"`
			Sheet      struct {
				Questions []struct {
					Type    string           `json:"type"`
					HTML    string           `json:"html"`
					Options []map[string]any `json:"options"`
				} `json:"questions"`
				Files []int `json:"files"`
			} `json:"sheet"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	questions := out.Data.Sheet.Questions
	if len(questions) != 2 || !strings.Contains(questions[0].HTML, "Ibu kota Indonesia?") || len(questions[0].Options) != 2 || len(out.Data.Sheet.Files) != 1 || out.Data.AttemptKey == "" {
		t.Fatalf("questions = %s", body)
	}
	// The answer key and the names iSpring gives to things stay on the server.
	for _, secret := range []string{`"q1"`, `"key"`, "correct", "accepted", `"c":`, "listening.mp3", "att-1"} {
		if strings.Contains(body, secret) {
			t.Errorf("student receives %q: %s", secret, body)
		}
	}
	// Reloading shows the same order, whatever the exam settings become.
	if _, err := database.Exec("UPDATE exam SET shuffle_questions=TRUE,shuffle_answers=TRUE WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if _, again := getContent(t, app, "questions", "ct-1"); again != body {
			t.Fatalf("paper changed on reload:\n%s\n%s", body, again)
		}
	}
	// Nothing else of the package can be reached.
	for _, path := range []string{"index.html", "data/player.js", "files/index.html", "files/1", "files/-1", "files/%2e%2e", "%2e%2e/secret.txt"} {
		if resp, body := getContent(t, app, path, "ct-1"); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: status = %d: %s", path, resp.StatusCode, body)
		}
	}
}

func TestExamContentRefusals(t *testing.T) {
	past := func(s *contentSeed) {
		s.mulai, s.selesai = time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour)
	}
	for _, tt := range []struct {
		name, token string
		edit        func(*contentSeed)
		after       string // run once the attempt exists
		noFiles     bool
		want        int
	}{
		{name: "missing cookie", want: http.StatusUnauthorized},
		{name: "unknown token", token: "not-a-real-token", want: http.StatusUnauthorized},
		{name: "locked", token: "ct-1", after: "UPDATE cek_login SET locked=1", want: http.StatusForbidden},
		{name: "window ended", token: "ct-1", edit: past, want: http.StatusForbidden},
		{name: "exam without package", token: "ct-1", after: "UPDATE exam SET soal_package_id=NULL", want: http.StatusNotFound},
		{name: "package files gone", token: "ct-1", noFiles: true, want: http.StatusNotFound},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app, database, dir, cleanup := newContentTestAppReal(t)
			defer cleanup()
			seed := defaultTenant1Seed("ct-1")
			if tt.edit != nil {
				tt.edit(&seed)
			}
			seedContentGraph(t, database, seed)
			if !tt.noFiles {
				writePackage(t, dir, "default", "uuid-10", "Soal")
			}
			if tt.after != "" {
				if _, err := database.Exec(tt.after); err != nil {
					t.Fatal(err)
				}
			}
			for _, path := range []string{"questions", "files/0"} {
				if resp, body := getContent(t, app, path, tt.token, "Range", "bytes=0-9"); resp.StatusCode != tt.want {
					t.Errorf("%s: status = %d, want %d: %s", path, resp.StatusCode, tt.want, body)
				}
			}
		})
	}
}

// TestMapServeError_TraversalMapsTo400 covers the handler's defense-in-depth traversal
// mapping directly: if ResolvePath ever returns ErrPathTraversal inside the handler, it must
// surface as 400 (the URL layer normally rejects ".." first, so this is belt-and-suspenders).
func TestMapServeError_TraversalMapsTo400(t *testing.T) {
	app := fiber.New()
	app.Get("/t", func(c *fiber.Ctx) error { return mapServeError(c, soalpkg.ErrPathTraversal) })
	req := httptest.NewRequest("GET", "/t", nil)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (ErrPathTraversal)", resp.StatusCode)
	}
}

// TestMapServeError_NotExistMapsTo404 covers the missing-file mapping.
func TestMapServeError_NotExistMapsTo404(t *testing.T) {
	app := fiber.New()
	app.Get("/t", func(c *fiber.Ctx) error {
		return mapServeError(c, &fs.PathError{Op: "open", Path: "x", Err: fs.ErrNotExist})
	})
	req := httptest.NewRequest("GET", "/t", nil)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (not exist)", resp.StatusCode)
	}
}

func TestExamContentCrossTenantIsolation(t *testing.T) {
	app, database, dir, cleanup := newContentTestAppReal(t)
	defer cleanup()
	seedContentGraph(t, database, defaultTenant1Seed("ct-1"))
	mulai, selesai := enterableWindow()
	seedContentGraph(t, database, contentSeed{
		tenantID: 2, kelasID: 2, ruangID: 2, pesertaID: 2, mapelID: 2, packageID: 20, examID: 2,
		slug: "tenant2", noID: "2026002", nama: "Siswa2", packageUUID: "uuid-20",
		attemptToken: "att-2", contentToken: "ct-2", token: "TOK2", status: models.SessionStatusAktif,
		mulai: mulai, selesai: selesai,
	})
	writePackage(t, dir, "default", "uuid-10", "TENANT1-MARKER")
	writePackage(t, dir, "tenant2", "uuid-20", "TENANT2-MARKER")
	resp, body := getContent(t, app, "questions", "ct-1")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "TENANT1-MARKER") || strings.Contains(body, "TENANT2-MARKER") {
		t.Fatalf("tenant 1 receives %d: %s", resp.StatusCode, body)
	}
}

func TestExamFileRanges(t *testing.T) {
	app, database, dir, cleanup := newContentTestAppReal(t)
	defer cleanup()
	seedContentGraph(t, database, defaultTenant1Seed("ct-1"))
	writePackage(t, dir, "default", "uuid-10", "Soal")
	const media = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	for _, tt := range []struct {
		name, rangeHeader, contentRange, body string
		code                                  int
	}{
		{"whole file", "", "", media, http.StatusOK},
		{"bounded prefix", "bytes=0-9", "bytes 0-9/36", "0123456789", http.StatusPartialContent},
		{"open-ended tail", "bytes=30-", "bytes 30-35/36", "UVWXYZ", http.StatusPartialContent},
		{"suffix range", "bytes=-6", "bytes 30-35/36", "UVWXYZ", http.StatusPartialContent},
		{"clamped end past EOF", "bytes=32-999", "bytes 32-35/36", "WXYZ", http.StatusPartialContent},
		{"start past EOF", "bytes=36-40", "bytes */36", "", http.StatusRequestedRangeNotSatisfiable},
		{"inverted", "bytes=20-10", "bytes */36", "", http.StatusRequestedRangeNotSatisfiable},
		{"malformed", "bytes=abc-def", "bytes */36", "", http.StatusRequestedRangeNotSatisfiable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resp, body := getContent(t, app, "files/0", "ct-1", "Range", tt.rangeHeader)
			if resp.StatusCode != tt.code || resp.Header.Get("Content-Range") != tt.contentRange || resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Accept-Ranges") != "bytes" {
				t.Fatalf("status = %d, headers = %v", resp.StatusCode, resp.Header)
			}
			if tt.code < 400 && body != tt.body {
				t.Fatalf("body = %q", body)
			}
		})
	}
	if err := os.WriteFile(filepath.Join(dir, "default", "uuid-10", "data", "listening.mp3"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if resp, _ := getContent(t, app, "files/0", "ct-1", "Range", "bytes=0-0"); resp.StatusCode != http.StatusRequestedRangeNotSatisfiable || resp.Header.Get("Content-Range") != "bytes */0" {
		t.Fatalf("empty media: %d %q", resp.StatusCode, resp.Header.Get("Content-Range"))
	}
}

func TestExamFileStreamsExactBytes(t *testing.T) {
	app, database, dir, cleanup := newContentTestAppReal(t)
	defer cleanup()
	seedContentGraph(t, database, defaultTenant1Seed("ct-stream"))
	writePackage(t, dir, "default", "uuid-10", "STREAM")
	content := strings.Repeat("0123456789", (1<<20)/10)
	if err := os.WriteFile(filepath.Join(dir, "default", "uuid-10", "data", "listening.mp3"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	// Check the response before the transport consumes it: io.Copy to Fiber's
	// BodyWriter would buffer every file per client prior to sending it.
	observedStream := make(chan bool, 1)
	app.Use("/stream-check", func(c *fiber.Ctx) error {
		err := c.Next()
		observedStream <- c.Response().IsBodyStream()
		return err
	})
	app.Get("/stream-check/:file", GetExamFile)
	for _, tc := range []struct {
		rangeHeader, want string
		code              int
	}{{"", content, http.StatusOK}, {"bytes=12-14", content[12:15], http.StatusPartialContent}} {
		req := httptest.NewRequest("GET", "/stream-check/0", nil)
		req.Header.Set("Cookie", "aether_exam=ct-stream")
		req.Header.Set("Range", tc.rangeHeader)
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != tc.code || string(body) != tc.want || err != nil || resp.ContentLength != int64(len(tc.want)) {
			t.Fatalf("%q: status=%d bytes=%d content-length=%d err=%v", tc.rangeHeader, resp.StatusCode, len(body), resp.ContentLength, err)
		}
		if !<-observedStream {
			t.Errorf("%q: file was buffered before transmission", tc.rangeHeader)
		}
	}
}
