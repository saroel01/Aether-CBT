package handlers

import (
	"database/sql"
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

	"github.com/saroel01/aether-cbt/internal/models"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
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
func seedContentGraph(t *testing.T, db *sql.DB, s contentSeed) int {
	t.Helper()
	testutil.SeedTenant(t, db, s.tenantID, s.slug, s.slug+" School")
	testutil.SeedKelas(t, db, s.kelasID, s.tenantID, "Kelas "+s.slug)
	testutil.SeedRuang(t, db, s.ruangID, s.tenantID, "Ruang "+s.slug)
	testutil.SeedPeserta(t, db, s.pesertaID, s.tenantID, s.kelasID, s.ruangID, s.noID, s.nama)
	testutil.SeedMapel(t, db, s.mapelID, s.tenantID, "Mapel "+s.slug, strings.ToUpper(s.slug))
	testutil.SeedSoalPackage(t, db, s.packageID, s.tenantID, "Pkg "+s.slug, s.packageUUID)
	testutil.SeedExam(t, db, s.examID, s.tenantID, s.mapelID, &s.packageID)
	sess, err := repository.NewExamSessionRepository(db).Create(s.tenantID, repository.SessionInput{
		ExamID: s.examID, WaktuMulai: s.mulai, WaktuSelesai: s.selesai,
		Token: s.token, Status: s.status,
	})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	cek := repository.NewCekLoginRepository(db)
	if err := cek.Start(s.tenantID, s.pesertaID, sess.ID, s.attemptToken); err != nil {
		t.Fatalf("start cek_login: %v", err)
	}
	if err := cek.SetContentToken(s.tenantID, s.pesertaID, sess.ID, s.contentToken); err != nil {
		t.Fatalf("set content token: %v", err)
	}
	return sess.ID
}

// writePackage writes an index.html (with the given visible marker) and a data/player.js
// asset under {storageDir}/{slug}/{uuid}/ so the handler has real files to serve.
func writePackage(t *testing.T, storageDir, slug, uuid, marker string) {
	t.Helper()
	pkgDir := filepath.Join(storageDir, slug, uuid)
	if err := os.MkdirAll(filepath.Join(pkgDir, "data"), 0o755); err != nil {
		t.Fatalf("mkdir pkg: %v", err)
	}
	indexHTML := "<html><head><title>x</title></head><body>" + marker + "</body></html>"
	if err := os.WriteFile(filepath.Join(pkgDir, "index.html"), []byte(indexHTML), 0o644); err != nil {
		t.Fatalf("write index: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "data", "player.js"), []byte("// player code "+marker), 0o644); err != nil {
		t.Fatalf("write asset: %v", err)
	}
}

// newContentTestAppReal wires the content route over a migrated DB and a temp storage dir,
// restoring the global storage dir on cleanup. The tenant is derived from the cookie token,
// so the test middleware's tenant_id is irrelevant (and no role guard is applied).
func newContentTestAppReal(t *testing.T) (*fiber.App, *sql.DB, string, func()) {
	t.Helper()
	app, _, database, cleanup := newAdminTestApp(t, "student")
	dir := t.TempDir()
	SetSoalStorageDir(dir)
	app.Get("/api/exam/content/*", ServeExamContent)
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

func TestServeExamContent_OwnerGetsIndexWithShim(t *testing.T) {
	app, database, dir, cleanup := newContentTestAppReal(t)
	defer cleanup()
	sid := seedContentGraph(t, database, defaultTenant1Seed("ct-1"))
	_ = sid
	writePackage(t, dir, "default", "uuid-10", "QUIZMARKER")

	req := httptest.NewRequest("GET", "/api/exam/content/index.html", nil)
	req.Header.Set("Cookie", "aether_exam=ct-1")
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	bs := string(body)
	if !strings.Contains(bs, "window.__AETHER__") {
		t.Errorf("shim not injected; body head: %q", snippet(bs))
	}
	if !strings.Contains(bs, `"attemptToken":"att-1"`) {
		t.Errorf("attempt token not embedded in shim context")
	}
	if !strings.Contains(bs, "QUIZMARKER") {
		t.Errorf("served body does not contain the package marker; got: %q", snippet(bs))
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("Content-Type = %q, want text/html", ct)
	}
}

func TestServeExamContent_AssetServedWithoutShim(t *testing.T) {
	app, database, dir, cleanup := newContentTestAppReal(t)
	defer cleanup()
	seedContentGraph(t, database, defaultTenant1Seed("ct-1"))
	writePackage(t, dir, "default", "uuid-10", "QUIZMARKER")

	req := httptest.NewRequest("GET", "/api/exam/content/data/player.js", nil)
	req.Header.Set("Cookie", "aether_exam=ct-1")
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	bs := string(body)
	if strings.Contains(bs, "window.__AETHER__") {
		t.Errorf("shim must NOT be injected on non-entry assets")
	}
	if !strings.Contains(bs, "player code") {
		t.Errorf("asset body mismatch; got: %q", snippet(bs))
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Errorf("Content-Type = %q, want javascript", ct)
	}
}

func TestServeExamContent_MissingCookie(t *testing.T) {
	app, database, _, cleanup := newContentTestAppReal(t)
	defer cleanup()
	seedContentGraph(t, database, defaultTenant1Seed("ct-1"))

	req := httptest.NewRequest("GET", "/api/exam/content/index.html", nil)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (missing cookie)", resp.StatusCode)
	}
}

func TestServeExamContent_BogusToken(t *testing.T) {
	app, database, _, cleanup := newContentTestAppReal(t)
	defer cleanup()
	seedContentGraph(t, database, defaultTenant1Seed("ct-1"))

	req := httptest.NewRequest("GET", "/api/exam/content/index.html", nil)
	req.Header.Set("Cookie", "aether_exam=not-a-real-token")
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (bogus token)", resp.StatusCode)
	}
}

func TestServeExamContent_Locked(t *testing.T) {
	app, database, dir, cleanup := newContentTestAppReal(t)
	defer cleanup()
	sid := seedContentGraph(t, database, defaultTenant1Seed("ct-lock"))
	writePackage(t, dir, "default", "uuid-10", "QUIZMARKER")
	if err := repository.NewCekLoginRepository(database).Lock(1, 1, sid); err != nil {
		t.Fatalf("lock: %v", err)
	}
	req := httptest.NewRequest("GET", "/api/exam/content/index.html", nil)
	req.Header.Set("Cookie", "aether_exam=ct-lock")
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (locked)", resp.StatusCode)
	}
}

func TestServeExamContent_WindowEnded(t *testing.T) {
	app, database, dir, cleanup := newContentTestAppReal(t)
	defer cleanup()
	now := time.Now()
	s := defaultTenant1Seed("ct-ended")
	s.mulai = now.Add(-2 * time.Hour)
	s.selesai = now.Add(-1 * time.Hour) // ended
	seedContentGraph(t, database, s)
	writePackage(t, dir, "default", "uuid-10", "QUIZMARKER")

	req := httptest.NewRequest("GET", "/api/exam/content/index.html", nil)
	req.Header.Set("Cookie", "aether_exam=ct-ended")
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (window ended)", resp.StatusCode)
	}
}

func TestServeExamContent_NoPackage(t *testing.T) {
	app, database, _, cleanup := newContentTestAppReal(t)
	defer cleanup()
	// Exam 1 with NO linked package, but an active session (bypasses service validation).
	testutil.SeedTenant(t, database, 1, "default", "Default School")
	testutil.SeedKelas(t, database, 1, 1, "XII IPA 1")
	testutil.SeedRuang(t, database, 1, 1, "Ruang A")
	testutil.SeedPeserta(t, database, 1, 1, 1, 1, "2026001", "Siswa")
	testutil.SeedMapel(t, database, 1, 1, "Kimia", "KIM")
	testutil.SeedExam(t, database, 1, 1, 1, nil)
	mulai, selesai := enterableWindow()
	sess, _ := repository.NewExamSessionRepository(database).Create(1, repository.SessionInput{
		ExamID: 1, WaktuMulai: mulai, WaktuSelesai: selesai, Token: "TOK", Status: models.SessionStatusAktif,
	})
	cek := repository.NewCekLoginRepository(database)
	_ = cek.Start(1, 1, sess.ID, "att-1")
	_ = cek.SetContentToken(1, 1, sess.ID, "ct-nopkg")

	req := httptest.NewRequest("GET", "/api/exam/content/index.html", nil)
	req.Header.Set("Cookie", "aether_exam=ct-nopkg")
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (no package)", resp.StatusCode)
	}
}

func TestServeExamContent_MissingAsset(t *testing.T) {
	app, database, dir, cleanup := newContentTestAppReal(t)
	defer cleanup()
	seedContentGraph(t, database, defaultTenant1Seed("ct-1"))
	writePackage(t, dir, "default", "uuid-10", "QUIZMARKER")

	req := httptest.NewRequest("GET", "/api/exam/content/data/does-not-exist.js", nil)
	req.Header.Set("Cookie", "aether_exam=ct-1")
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (missing asset)", resp.StatusCode)
	}
}

func TestServeExamContent_TraversalDoesNotLeak(t *testing.T) {
	app, database, dir, cleanup := newContentTestAppReal(t)
	defer cleanup()
	seedContentGraph(t, database, defaultTenant1Seed("ct-1"))
	writePackage(t, dir, "default", "uuid-10", "QUIZMARKER")
	// Plant a sensitive file outside the package dir to prove it is NOT served.
	if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("TOPSECRET"), 0o644); err != nil {
		t.Fatalf("write secret: %v", err)
	}

	// A traversal attempt must not leak the out-of-package file. Fasthttp normalizes ".."
	// (and "%2e%2e") in the URL before routing, so such requests are rejected at the
	// framework layer (404); the handler's ResolvePath is defense-in-depth (-> 400). The
	// spec accepts either status (HANDOFF 8.3); the hard property is "no leakage".
	for _, p := range []string{"/api/exam/content/%2e%2e/secret.txt", "/api/exam/content/../secret.txt"} {
		req := httptest.NewRequest("GET", p, nil)
		req.Header.Set("Cookie", "aether_exam=ct-1")
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatalf("app.Test %s: %v", p, err)
		}
		if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s: status = %d, want 400 or 404", p, resp.StatusCode)
		}
		body, _ := io.ReadAll(resp.Body)
		if strings.Contains(string(body), "TOPSECRET") {
			t.Errorf("%s: traversal leaked a file outside the package dir", p)
		}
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

func TestServeExamContent_CrossTenantIsolation(t *testing.T) {
	app, database, dir, cleanup := newContentTestAppReal(t)
	defer cleanup()
	// Tenant 1 (default) and tenant 2 (tenant2), each with their own package + content token.
	seedContentGraph(t, database, defaultTenant1Seed("ct-1"))
	t2Mulai, t2Selesai := enterableWindow()
	seedContentGraph(t, database, contentSeed{
		tenantID: 2, kelasID: 2, ruangID: 2, pesertaID: 2, mapelID: 2, packageID: 20, examID: 2,
		slug: "tenant2", noID: "2026002", nama: "Siswa2", packageUUID: "uuid-20",
		attemptToken: "att-2", contentToken: "ct-2", token: "TOK2", status: models.SessionStatusAktif,
		mulai: t2Mulai, selesai: t2Selesai,
	})
	writePackage(t, dir, "default", "uuid-10", "TENANT1-MARKER")
	writePackage(t, dir, "tenant2", "uuid-20", "TENANT2-MARKER")

	// Tenant 1's token must serve tenant 1's index, never tenant 2's.
	req := httptest.NewRequest("GET", "/api/exam/content/index.html", nil)
	req.Header.Set("Cookie", "aether_exam=ct-1")
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	bs := string(body)
	if !strings.Contains(bs, "TENANT1-MARKER") {
		t.Errorf("expected tenant-1 content; got: %q", snippet(bs))
	}
	if strings.Contains(bs, "TENANT2-MARKER") {
		t.Errorf("tenant-1 token leaked tenant-2 content (isolation broken)")
	}
}

func snippet(s string) string {
	if len(s) > 120 {
		return s[:120] + "..."
	}
	return s
}

func TestServeExamContent_MediaHTTPRange(t *testing.T) {
	app, database, dir, cleanup := newContentTestAppReal(t)
	defer cleanup()
	seedContentGraph(t, database, defaultTenant1Seed("ct-range"))
	writePackage(t, dir, "default", "uuid-10", "INDEX-HTML")

	mediaPayload := []byte("0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ") // 36 bytes
	mediaDir := filepath.Join(dir, "default", "uuid-10", "data")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mediaDir, "listening.mp3"), mediaPayload, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mediaDir, "empty.mp3"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mediaDir, "script.js"), []byte("console.log('hi');"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Normal 200 without Range header -> Accept-Ranges: bytes, Cache-Control: no-store, full body.
	req200 := httptest.NewRequest("GET", "/api/exam/content/data/listening.mp3", nil)
	req200.Header.Set("Cookie", "aether_exam=ct-range")
	resp200, err := app.Test(req200, -1)
	if err != nil {
		t.Fatalf("200 request: %v", err)
	}
	body200, _ := io.ReadAll(resp200.Body)
	if resp200.StatusCode != http.StatusOK || string(body200) != string(mediaPayload) {
		t.Fatalf("200 got status=%d body=%q", resp200.StatusCode, string(body200))
	}
	if resp200.Header.Get("Accept-Ranges") != "bytes" || resp200.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("expected Accept-Ranges=bytes and Cache-Control=no-store, got %q / %q",
			resp200.Header.Get("Accept-Ranges"), resp200.Header.Get("Cache-Control"))
	}

	// 2. 206 Partial Content for explicit, open-ended, and suffix byte ranges.
	rangeCases := []struct {
		name      string
		rangeHdr  string
		wantRange string
		wantBody  string
	}{
		{"bounded prefix", "bytes=0-9", "bytes 0-9/36", "0123456789"},
		{"open-ended tail", "bytes=30-", "bytes 30-35/36", "UVWXYZ"},
		{"suffix range", "bytes=-6", "bytes 30-35/36", "UVWXYZ"},
		{"clamped end past EOF", "bytes=32-999", "bytes 32-35/36", "WXYZ"},
	}
	for _, tc := range rangeCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/api/exam/content/data/listening.mp3", nil)
			req.Header.Set("Cookie", "aether_exam=ct-range")
			req.Header.Set("Range", tc.rangeHdr)
			resp, err := app.Test(req, -1)
			if err != nil {
				t.Fatalf("app.Test: %v", err)
			}
			gotBody, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != http.StatusPartialContent {
				t.Fatalf("status=%d, want 206", resp.StatusCode)
			}
			if got := resp.Header.Get("Content-Range"); got != tc.wantRange {
				t.Fatalf("Content-Range=%q, want %q", got, tc.wantRange)
			}
			if resp.Header.Get("Cache-Control") != "no-store" {
				t.Fatalf("Cache-Control=%q, want no-store", resp.Header.Get("Cache-Control"))
			}
			if string(gotBody) != tc.wantBody {
				t.Fatalf("body=%q, want %q", string(gotBody), tc.wantBody)
			}
		})
	}

	// 3. 416 Range Not Satisfiable for out-of-bounds, inverted, malformed, and empty file.
	badRanges := []struct {
		name      string
		path      string
		rangeHdr  string
		wantRange string
	}{
		{"start past EOF", "/api/exam/content/data/listening.mp3", "bytes=36-40", "bytes */36"},
		{"inverted", "/api/exam/content/data/listening.mp3", "bytes=20-10", "bytes */36"},
		{"malformed", "/api/exam/content/data/listening.mp3", "bytes=abc-def", "bytes */36"},
		{"empty media", "/api/exam/content/data/empty.mp3", "bytes=0-0", "bytes */0"},
	}
	for _, tc := range badRanges {
		t.Run("416_"+tc.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", tc.path, nil)
			req.Header.Set("Cookie", "aether_exam=ct-range")
			req.Header.Set("Range", tc.rangeHdr)
			resp, err := app.Test(req, -1)
			if err != nil {
				t.Fatalf("app.Test: %v", err)
			}
			if resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
				t.Fatalf("status=%d, want 416", resp.StatusCode)
			}
			if got := resp.Header.Get("Content-Range"); got != tc.wantRange {
				t.Fatalf("Content-Range=%q, want %q", got, tc.wantRange)
			}
		})
	}

	// 4. Unauthorized request with Range header MUST still be rejected with 401.
	reqUnauth := httptest.NewRequest("GET", "/api/exam/content/data/listening.mp3", nil)
	reqUnauth.Header.Set("Range", "bytes=0-9")
	respUnauth, _ := app.Test(reqUnauth, -1)
	if respUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized media range status=%d, want 401", respUnauth.StatusCode)
	}

	// 5. Non-media asset ignores Range (remains 200) and entry HTML still injects shim untouched.
	reqJS := httptest.NewRequest("GET", "/api/exam/content/data/script.js", nil)
	reqJS.Header.Set("Cookie", "aether_exam=ct-range")
	reqJS.Header.Set("Range", "bytes=0-5")
	respJS, _ := app.Test(reqJS, -1)
	if respJS.StatusCode != http.StatusOK {
		t.Fatalf("non-media asset with Range status=%d, want 200", respJS.StatusCode)
	}

	reqHTML := httptest.NewRequest("GET", "/api/exam/content/index.html", nil)
	reqHTML.Header.Set("Cookie", "aether_exam=ct-range")
	reqHTML.Header.Set("Range", "bytes=0-10")
	respHTML, _ := app.Test(reqHTML, -1)
	htmlBody, _ := io.ReadAll(respHTML.Body)
	if respHTML.StatusCode != http.StatusOK || !strings.Contains(string(htmlBody), "__AETHER__") {
		t.Fatalf("entry HTML with Range status=%d or missing shim", respHTML.StatusCode)
	}
}

func TestAuthorizedPackageAssetStreamsAndPreservesExactBytes(t *testing.T) {
	app, database, dir, cleanup := newContentTestAppReal(t)
	defer cleanup()
	seedContentGraph(t, database, defaultTenant1Seed("ct-stream"))
	writePackage(t, dir, "default", "uuid-10", "STREAM")
	content := strings.Repeat("0123456789", (1<<20)/10)
	for _, name := range []string{"data/audio.mp3", "data/player.wasm"} {
		if err := os.WriteFile(filepath.Join(dir, "default", "uuid-10", name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Check the response before the transport consumes it: io.Copy to Fiber's
	// BodyWriter would buffer every file per client prior to sending it.
	observedStream := make(chan bool, 1)
	app.Use("/stream-check", func(c *fiber.Ctx) error {
		err := c.Next()
		observedStream <- c.Response().IsBodyStream()
		return err
	})
	app.Get("/stream-check/*", ServeExamContent)
	for _, tc := range []struct {
		asset, rangeHeader, want string
		code                     int
	}{
		{"audio.mp3", "", content, http.StatusOK},
		{"audio.mp3", "bytes=12-14", content[12:15], http.StatusPartialContent},
		{"player.wasm", "", content, http.StatusOK},
	} {
		req := httptest.NewRequest("GET", "/stream-check/data/"+tc.asset, nil)
		req.Header.Set("Cookie", "aether_exam=ct-stream")
		req.Header.Set("Range", tc.rangeHeader)
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != tc.code || string(body) != tc.want || err != nil ||
			resp.ContentLength != int64(len(tc.want)) || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %q: status=%d bytes=%d content-length=%d cache=%q err=%v",
				tc.asset, tc.rangeHeader, resp.StatusCode, len(body), resp.ContentLength, resp.Header.Get("Cache-Control"), err)
		}
		if !<-observedStream {
			t.Errorf("%s %q: file was buffered before transmission", tc.asset, tc.rangeHeader)
		}
	}
}

func TestServeExamContent_PackageOwnsQuestionAndChoiceOrder(t *testing.T) {
	app, database, dir, cleanup := newContentTestAppReal(t)
	defer cleanup()
	fixture := defaultTenant1Seed("ordered-fixture")
	seedContentGraph(t, database, fixture)
	const ordered = `<ol><li>First question<ol><li>Choice Z</li><li>Choice A</li></ol></li><li>Second question</li></ol>`
	writePackage(t, dir, fixture.slug, fixture.packageUUID, ordered)
	get := func() string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/exam/content/index.html", nil)
		req.AddCookie(&http.Cookie{Name: "aether_exam", Value: fixture.contentToken})
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("reading package: %d, %v", resp.StatusCode, err)
		}
		return string(body)
	}
	before := get()
	if !strings.Contains(before, ordered) {
		t.Fatal("fixture order did not reach browser response")
	}
	if _, err := database.Exec("UPDATE exam SET shuffle_questions=TRUE,shuffle_answers=TRUE WHERE id=?", fixture.examID); err != nil {
		t.Fatal(err)
	}
	if after := get(); before != after {
		t.Fatal("legacy flags changed the published iSpring entry bytes")
	}
}
