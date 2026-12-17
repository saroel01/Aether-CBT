package handlers

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/api/middleware"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

// Exercise the HTTP contract against two independently migrated installations.
// The admin principal is supplied by test middleware. The score and answer rows
// come from the real intake and grading pipeline, not prefilled result tables.
func TestHandoffRoundTripGradedAnswerHTTP(t *testing.T) {
	original := db.DB
	defer func() { db.DB = original }()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	type site struct {
		db   *sql.DB
		app  *fiber.App
		root string
		card handoffCard
		sid  int64
	}
	exec := func(s *site, q string, args ...any) {
		t.Helper()
		_, err := s.db.Exec(q, args...)
		must(err)
	}
	call := func(s *site, method, path, ct string, body io.Reader) []byte {
		t.Helper()
		db.DB = s.db
		prefix := "/api/admin/handoff/"
		if method == "PUT" {
			prefix = "/api/admin/exam-sessions/"
		}
		req := httptest.NewRequest(method, prefix+path, body)
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		res, err := s.app.Test(req, -1)
		must(err)
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		must(err)
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d %s", path, res.StatusCode, raw)
		}
		if method == "POST" && ct == "application/json" && path != "peers" && res.Header.Get("Content-Type") != "application/octet-stream" {
			t.Fatal("expected binary file")
		}
		return raw
	}
	post := func(s *site, path string, x any) []byte {
		t.Helper()
		b, err := json.Marshal(x)
		must(err)
		return call(s, "POST", path, "application/json", bytes.NewReader(b))
	}
	setup := func(base int64) *site {
		t.Helper()
		conn, cleanup := testutil.NewMigratedDB(t)
		t.Cleanup(cleanup)
		s := &site{db: conn, app: fiber.New(), root: t.TempDir()}
		queue := t.TempDir()
		for _, name := range []string{"pending", "processing", "failed"} {
			must(os.Mkdir(filepath.Join(queue, name), 0700))
		}
		exec(s, "INSERT INTO mapel(id,tenant_id,nama_mapel) VALUES(?,1,'Kimia')", base)
		exec(s, "INSERT INTO kelas(id,tenant_id,nama_kelas) VALUES(?,1,'XI')", base)
		exec(s, "INSERT INTO ruang(id,tenant_id,nama_ruang,username,password_hash) VALUES(?,1,'A','demo','sample')", base)
		exec(s, "INSERT INTO peserta(id,tenant_id,no_id,password,nama_peserta,kelas_id,ruang_id) VALUES(?,1,'001','test','Siswa Contoh',?,?)", base, base, base)
		api := s.app.Group("/api", func(c *fiber.Ctx) error {
			c.Locals("tenant_id", 1)
			c.Locals("user_id", 1)
			c.Locals("role", "admin")
			return c.Next()
		})
		api.Put("/admin/exam-sessions/:id", middleware.RequireRoles("admin"), UpdateExamSession)
		RegisterHandoffRoutes(api, middleware.RequireRoles("admin"), true, service.HandoffCoordinator{DB: conn, PackageRoot: s.root, QueueRoot: queue})
		var result struct {
			Data struct{ Identity handoffCard }
		}
		must(json.Unmarshal(call(s, "GET", "identity", "", nil), &result))
		s.card = result.Data.Identity
		return s
	}
	src, lan := setup(10), setup(20)
	src.card.Name, lan.card.Name = "VPS", "LAN"
	post(src, "peers", lan.card)
	post(lan, "peers", src.card)
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	entry, err := z.Create("index.html")
	must(err)
	const sample = `{"d":{"sl":{"g":[{"T":"G","s":{"st":"allQuestions"},"S":[{"i":"q1","tp":"MultipleChoice","D":{"d":["2 + 2 = ?"]},"s":{"e":{"t":"byQuestion","pt":10}},"C":{"chs":[{"c":true,"t":{"d":["4"]}},{"c":false,"t":{"d":["5"]}}]}}]}]}}}`
	_, err = entry.Write([]byte(`<script>var data = "` + base64.StdEncoding.EncodeToString([]byte(sample)) + `";</script>`))
	must(err)
	must(z.Close())
	pkg, err := soalpkg.Store(bytes.NewReader(b.Bytes()), src.root, soalpkg.StoreOptions{TenantSlug: "default", MaxFiles: 4, MaxBytes: 32 << 10})
	must(err)
	src.sid = 10
	exec(src, "INSERT INTO soal_package(id,tenant_id,nama,package_uuid,answer_key,answer_key_status,checksum) VALUES(10,1,'Test',?,?,?,?)", pkg.PackageUUID, pkg.AnswerKeyJSON, pkg.AnswerKeyStatus, pkg.Checksum)
	exec(src, "INSERT INTO exam(id,tenant_id,mapel_id,soal_package_id) VALUES(10,1,10,10)")
	exec(src, `INSERT INTO exam_session(id,tenant_id,exam_id,nama,waktu_mulai,waktu_selesai,token,status) VALUES(10,1,10,'Pagi',datetime('now','+1 hour'),datetime('now','+3 hours'),'ABC123','terjadwal')`)
	exec(src, "INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(10,10)")
	exec(src, "INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(10,10)")
	send := func(from, to *site, action string) []byte {
		t.Helper()
		return post(from, fmt.Sprintf("sessions/%d/%s", from.sid, action), fiber.Map{"peer_id": to.card.ID})
	}
	receive := func(to, from *site, kind string, file []byte) service.HandoffImportResult {
		t.Helper()
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		must(w.WriteField("kind", kind))
		must(w.WriteField("peer_id", from.card.ID))
		if to.sid > 0 {
			must(w.WriteField("session_id", strconv.FormatInt(to.sid, 10)))
		}
		part, err := w.CreateFormFile("file", "Gelombang.aether")
		must(err)
		_, err = part.Write(file)
		must(err)
		must(w.Close())
		var result struct{ Data service.HandoffImportResult }
		must(json.Unmarshal(call(to, "POST", "import", w.FormDataContentType(), &buf), &result))
		return result.Data
	}
	lan.sid = receive(lan, src, "exam", send(src, lan, "prepare")).SessionID
	if lan.sid == src.sid || lan.sid <= 0 {
		t.Fatal("new wave required")
	}
	receive(src, lan, "acknowledgement", send(lan, src, "receipt"))
	receive(lan, src, "activation", send(src, lan, "activate"))
	setStatus := func(status string) {
		t.Helper()
		var exam int
		var token, policy, name string
		var start, end time.Time
		must(lan.db.QueryRow("SELECT exam_id,token,key_exposure_policy,nama,waktu_mulai,waktu_selesai FROM exam_session WHERE id=?", lan.sid).Scan(&exam, &token, &policy, &name, &start, &end))
		payload, err := json.Marshal(fiber.Map{"exam_id": exam, "nama": name, "token": token, "key_exposure_policy": policy, "waktu_mulai": start, "waktu_selesai": end, "status": status})
		must(err)
		call(lan, "PUT", strconv.FormatInt(lan.sid, 10), "application/json", bytes.NewReader(payload))
	}
	setStatus("aktif")
	exec(lan, "INSERT INTO cek_login(tenant_id,peserta_id,mapel_id,session_id,attempt_token,login_time) VALUES(1,20,20,?,'test-attempt',CURRENT_TIMESTAMP)", lan.sid)
	const xml = `<quizReport version="1"><questions><multipleChoiceQuestion id="q1" evaluationEnabled="true" maxPoints="10" awardedPoints="10" status="correct"><direction><text>2 + 2 = ?</text></direction><answers correctAnswerIndex="0" userAnswerIndex="0"><answer><text>4</text></answer><answer><text>5</text></answer></answers></multipleChoiceQuestion></questions></quizReport>`
	svc := submission.NewIntakeService(lan.db)
	ctx := t.Context()
	_, err = svc.RecordFinalSubmission(ctx, submission.IntakeRequest{TenantID: 1, PesertaID: 20, NoID: "001", MapelID: sql.NullInt64{Valid: true, Int64: 20}, SessionID: sql.NullInt64{Valid: true, Int64: lan.sid}, AttemptToken: "test-attempt", Validasi: fmt.Sprintf("1_001_%d", lan.sid), ScoreRaw: "10", MaxScoreRaw: "10", DetailXML: xml, SubmittedAt: time.Now().UTC()})
	must(err)
	batch, err := svc.ClaimBatch(ctx, 1)
	must(err)
	if len(batch) != 1 {
		t.Fatal("answer not queued")
	}
	must(svc.ProcessClaimedBatch(ctx, batch))
	setStatus("selesai")
	receipt := send(lan, src, "return")
	if result := receive(src, lan, "results", receipt); result.Deduplicated || result.Status != "returned" {
		t.Fatal(result)
	}
	if result := receive(src, lan, "results", receipt); !result.Deduplicated || result.Status != "returned" {
		t.Fatal(result)
	}
	var count int
	must(src.db.QueryRow(`SELECT count(*) FROM hasil_tes h
	  JOIN hasil_tes_detail d ON d.hasil_tes_id=h.id
	  JOIN submission_intake i ON i.receipt_id=h.receipt_id
	  JOIN exam_session s ON s.id=h.exam_session_id
	  WHERE s.status='selesai' AND h.tenant_id=1 AND h.peserta_id=10 AND h.mapel_id=10
	  AND h.exam_session_id=10 AND h.skor=10 AND d.answer_state='answered' AND d.response_json='{"choices":["4"]}' AND h.detail_xml=? AND i.status='graded'`, xml).Scan(&count))
	if count != 1 {
		t.Fatalf("expected one remapped, graded answer, got %d", count)
	}
}
