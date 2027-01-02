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
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/api/middleware"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/soal"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

// Exercise the HTTP contract against two independently migrated installations.
// The admin principal is supplied by test middleware. The score and answer rows
// come from the real intake and grading pipeline, not prefilled result tables.
func TestHandoffRoundTripGradedAnswerHTTP(t *testing.T) {
	testHandoffRoundTrip(t, false, "", "")
}

func TestHandoffRoundTripDeviceTransferHTTP(t *testing.T) {
	testHandoffRoundTrip(t, true, "", "")
}

func TestHandoffRoundTripCrafterHTTP(t *testing.T) {
	testHandoffRoundTrip(t, false, "", "ujian-nilai")
}

func TestHandoffRoundTripOpinionsHTTP(t *testing.T) {
	testHandoffRoundTrip(t, false, "", "pendapat")
}

// Practice that is a score here is one there, and every try counts the same.
func TestHandoffRoundTripPracticeHTTP(t *testing.T) {
	testHandoffRoundTrip(t, false, "", "latihan")
}

// The other server gives one of the sets, and the level comes back with the answers.
func TestHandoffRoundTripAbilityHTTP(t *testing.T) {
	testHandoffRoundTrip(t, false, "", "kemampuan")
}

func TestHandoffRoundTripVPSProxy(t *testing.T) {
	nginx := os.Getenv("AETHER_TEST_NGINX")
	if nginx == "" {
		t.Skip("set AETHER_TEST_NGINX to the Nginx executable for the large loopback integration test")
	}
	testHandoffRoundTrip(t, false, nginx, "")
}

func testHandoffRoundTrip(t *testing.T, withTransfer bool, nginx, crafterSample string) {
	t.Helper()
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
		s := &site{db: conn, app: fiber.New(fiber.Config{BodyLimit: 4 << 20, StreamRequestBody: true, DisablePreParseMultipartForm: true}), root: t.TempDir()}
		queue := t.TempDir()
		for _, name := range []string{"pending", "processing", "failed"} {
			must(os.Mkdir(filepath.Join(queue, name), 0700))
		}
		exec(s, "INSERT INTO mapel(id,tenant_id,nama_mapel) VALUES(?,1,'Kimia')", base)
		exec(s, "INSERT INTO kelas(id,tenant_id,nama_kelas) VALUES(?,1,'XI')", base)
		exec(s, "INSERT INTO ruang(id,tenant_id,nama_ruang) VALUES(?,1,'A')", base)
		exec(s, "INSERT INTO peserta(id,tenant_id,no_id,password,nama_peserta,kelas_id,ruang_id) VALUES(?,1,'001','test','Siswa Contoh',?,?)", base, base, base)
		if withTransfer {
			exec(s, "INSERT INTO peserta(id,tenant_id,no_id,password,nama_peserta,kelas_id,ruang_id) VALUES(?,1,'002','test','Siswa Pembanding',?,?)", base+1, base, base)
		}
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
	zipLimit := int64(32 << 10)
	if nginx != "" {
		// Model a content package with legitimate media. The small ZIP expands
		// to 79 MiB; the encrypted JSON wire representation exceeds 100 MiB.
		media, err := z.Create("media.bin")
		must(err)
		block := make([]byte, 1<<20)
		for range 79 {
			_, err := media.Write(block)
			must(err)
		}
		zipLimit = 10 << 20
	}
	must(z.Close())
	content := b.Bytes()
	if crafterSample != "" {
		content, zipLimit = crafterZIP(t, crafterSample), 4<<20
	}
	pkg, err := soalpkg.Store(bytes.NewReader(content), src.root, soalpkg.StoreOptions{TenantSlug: "default", MaxFiles: 50, MaxBytes: zipLimit})
	must(err)
	src.sid = 10
	exec(src, "INSERT INTO soal_package(id,tenant_id,nama,package_uuid,entry_path,answer_key,answer_key_status,checksum) VALUES(10,1,'Test',?,?,?,?,?)", pkg.PackageUUID, pkg.EntryPath, pkg.AnswerKeyJSON, pkg.AnswerKeyStatus, pkg.Checksum)
	exec(src, "INSERT INTO exam(id,tenant_id,mapel_id,soal_package_id) VALUES(10,1,10,10)")
	if crafterSample != "" {
		exec(src, "UPDATE exam SET layar='crafter',layar_animasi=1,masuk_nilai=1")
	}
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
		if nginx != "" && kind == "exam" {
			if len(file) <= 100<<20 {
				t.Fatalf("expected archive above 100 MiB, got %d bytes", len(file))
			}
			db.DB = to.db
			host := startHandoffTestProxy(t, to.app, nginx)
			client := &http.Client{Timeout: time.Minute}
			postProxy := func(route string) (int, []byte) {
				t.Helper()
				req, err := http.NewRequest("POST", host+route, bytes.NewReader(buf.Bytes()))
				must(err)
				req.Header.Set("Content-Type", w.FormDataContentType())
				req.Header.Set("Expect", "100-continue")
				res, err := client.Do(req)
				must(err)
				defer res.Body.Close()
				payload, err := io.ReadAll(res.Body)
				must(err)
				return res.StatusCode, payload
			}
			if status, _ := postProxy("/api/admin/soal-packages/upload"); status != 413 {
				t.Fatalf("ordinary route must retain its lower limit, got HTTP %d", status)
			}
			status, raw := postProxy("/api/admin/handoff/import")
			if status != 200 {
				t.Fatalf("proxy refused valid %d-byte handoff: %d %s", len(file), status, raw)
			}
			t.Logf("Nginx accepted a legitimate %d-byte envelope on the handoff route only", len(file))
			must(json.Unmarshal(raw, &result))
			return result.Data
		}
		must(json.Unmarshal(call(to, "POST", "import", w.FormDataContentType(), &buf), &result))
		return result.Data
	}
	lan.sid = receive(lan, src, "exam", send(src, lan, "prepare")).SessionID
	if lan.sid == src.sid || lan.sid <= 0 {
		t.Fatal("new wave required")
	}
	if crafterSample != "" {
		var screen string
		must(lan.db.QueryRow("SELECT layar||layar_animasi FROM exam").Scan(&screen))
		if screen != "crafter1" {
			t.Fatalf("the other server shows %q", screen)
		}
		var counted, practice bool
		must(lan.db.QueryRow("SELECT e.masuk_nilai,"+practicePackage("p")+" FROM exam e JOIN soal_package p ON p.id=e.soal_package_id").Scan(&counted, &practice))
		if !counted || practice != (crafterSample == "latihan") {
			t.Fatalf("on the other server: counted %v, practice %v", counted, practice)
		}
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
	exec(lan, "INSERT INTO cek_login(tenant_id,peserta_id,mapel_id,session_id,attempt_id,attempt_token,device_id,login_time) VALUES(1,20,20,?,'attempt-001','test-attempt','device-original',CURRENT_TIMESTAMP)", lan.sid)
	token := "test-attempt"
	const reason = "Komputer ujian berhenti"
	if withTransfer {
		token = "test-attempt-replacement"
		_, err := repository.NewCekLoginRepository(lan.db).TransferDevice(1, 20, int(lan.sid), 1, "admin", reason, token, "content-replacement")
		must(err)
		// The normal continuation claims the rotated lease on a new device.
		lease, err := repository.NewCekLoginRepository(lan.db).StartOrResume(1, 20, int(lan.sid), "device-replacement", "unused-new-attempt", "unused-new-token")
		must(err)
		if lease.AttemptToken != token {
			t.Fatal("replacement device did not retain the rotated attempt")
		}
		exec(lan, "INSERT INTO cek_login(tenant_id,peserta_id,mapel_id,session_id,attempt_id,attempt_token,login_time) VALUES(1,21,20,?,'attempt-002','test-attempt-control',CURRENT_TIMESTAMP)", lan.sid)
		raw, err := json.Marshal(fiber.Map{"peer_id": src.card.ID})
		must(err)
		req := httptest.NewRequest("POST", fmt.Sprintf("/api/admin/handoff/sessions/%d/return", lan.sid), bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		db.DB = lan.db
		res, err := lan.app.Test(req, -1)
		must(err)
		res.Body.Close()
		if res.StatusCode != 409 {
			t.Fatalf("open attempts must still block export, got HTTP %d", res.StatusCode)
		}
		var state string
		must(lan.db.QueryRow("SELECT state FROM exam_handoff WHERE session_id=?", lan.sid).Scan(&state))
		if state != "active" {
			t.Fatalf("failed return must not seal the session, got %s", state)
		}
	}
	xml := `<quizReport version="1"><questions><multipleChoiceQuestion id="q1" evaluationEnabled="true" maxPoints="10" awardedPoints="10" status="correct"><direction><text>2 + 2 = ?</text></direction><answers correctAnswerIndex="0" userAnswerIndex="0"><answer><text>4</text></answer><answer><text>5</text></answer></answers></multipleChoiceQuestion></questions></quizReport>`
	points, response := 10.0, `{"choices":["4"]}`
	if crafterSample != "" {
		// The other server draws the paper and judges the answers from its own copy.
		var uuid, entry string
		must(lan.db.QueryRow("SELECT package_uuid,entry_path FROM soal_package").Scan(&uuid, &entry))
		if !soalpkg.MadeInCrafter(entry) {
			t.Fatalf("entry %q", entry)
		}
		doc, err := soalpkg.LoadDocument(filepath.Join(lan.root, "default", uuid))
		must(err)
		key, err := ispring.ReadKey(pkg.AnswerKeyJSON)
		must(err)
		paper, err := doc.Arrange(min(1, len(doc.Packs)), "0000002a")
		must(err)
		if crafterSample == "kemampuan" {
			paper.Close(3, nil)
		}
		answers := make([]soal.Answer, len(paper.Items))
		for i, item := range paper.Items {
			q := &doc.Questions[item.Question]
			k, _ := key.Question(q.ID)
			answers[i] = solved(q, k, item)
		}
		if crafterSample == "latihan" {
			// The second question was passed over, and the third took a second try.
			marks := soal.StepMarks{Exempt: []int{1}, Done: true, Tries: map[int]int{2: 1}}
			for i := range paper.Items {
				if i != 1 {
					marks.Open = append(marks.Open, i)
				}
			}
			paper.Steps = &marks
			answers[1] = soal.Answer{}
		}
		if paper.Stage != nil {
			paper.Stage.Answers = answers[:paper.Stage.First]
		}
		composed, refused, err := soal.Compose(doc, paper, answers)
		must(err)
		if len(refused) > 0 {
			t.Fatal(refused)
		}
		xml, points, response = composed, key.MaxScore, ""
		for _, q := range key.Questions {
			if q.Type == ispring.KeyTypeEssay {
				points -= q.Points
			}
		}
		if crafterSample == "latihan" {
			points -= 6 + 1
		}
		if crafterSample == "kemampuan" { // a student gets one set of three
			points = 0
			for _, item := range paper.Items {
				if k, ok := key.Question(doc.Questions[item.Question].ID); ok {
					points += k.Points
				}
			}
		}
	}
	svc := submission.NewIntakeService(lan.db)
	ctx := t.Context()
	_, err = svc.RecordFinalSubmission(ctx, submission.IntakeRequest{TenantID: 1, PesertaID: 20, NoID: "001", MapelID: sql.NullInt64{Valid: true, Int64: 20}, SessionID: sql.NullInt64{Valid: true, Int64: lan.sid}, AttemptID: "attempt-001", AttemptToken: token, Validasi: fmt.Sprintf("1_001_%d", lan.sid), ScoreRaw: "10", MaxScoreRaw: "10", DetailXML: xml, SubmittedAt: time.Now().UTC()})
	must(err)

	want := 1
	if withTransfer {
		want = 2
		_, err = svc.RecordFinalSubmission(ctx, submission.IntakeRequest{TenantID: 1, PesertaID: 21, NoID: "002", MapelID: sql.NullInt64{Valid: true, Int64: 20}, SessionID: sql.NullInt64{Valid: true, Int64: lan.sid}, AttemptID: "attempt-002", AttemptToken: "test-attempt-control", Validasi: fmt.Sprintf("1_002_%d", lan.sid), ScoreRaw: "10", MaxScoreRaw: "10", DetailXML: xml, SubmittedAt: time.Now().UTC()})
		must(err)
	}
	batch, err := svc.ClaimBatch(ctx, want)
	must(err)
	if len(batch) != want {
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
	  AND h.exam_session_id=10 AND h.skor=?1 AND d.answer_state='answered' AND ?2 IN ('',d.response_json) AND h.detail_xml=?3 AND i.status='graded'`, points, response, xml).Scan(&count))
	if count != 1 && (crafterSample == "" || count == 0) {
		t.Fatalf("expected one remapped, graded answer, got %d", count)
	}
	if crafterSample == "kemampuan" {
		exec(src, "UPDATE soal_package SET grading_summary_json=?", pkg.GradingSummaryJSON)
		for _, s := range []*site{src, lan} {
			var id int
			must(s.db.QueryRow("SELECT id FROM hasil_tes WHERE status='submitted'").Scan(&id))
			views, err := readAbilities(ctx, s.db, []int{id})
			must(err)
			if v := views[id]; v == nil || !strings.HasPrefix(v.Title, "Mampu sampai tingkat") || v.Second == "" {
				t.Fatalf("%+v", v)
			}
		}
	}
	if withTransfer {
		must(src.db.QueryRow("SELECT count(*) FROM hasil_tes WHERE exam_session_id=10 AND skor=10").Scan(&count))
		if count != 2 {
			t.Fatalf("want two intact scores after repeat import, got %d", count)
		}
		must(src.db.QueryRow("SELECT count(*) FROM submission_review_audit WHERE session_id=10 AND peserta_id=10 AND action='handoff_device_transfer' AND reason=?", reason).Scan(&count))
		if count != 1 {
			t.Fatalf("want one audit event attached to the transferred participant, got %d", count)
		}
		must(lan.db.QueryRow("SELECT count(*) FROM submission_review_audit WHERE session_id=? AND peserta_id=20 AND action='device_transfer' AND reason=?", lan.sid, reason).Scan(&count))
		if count != 1 {
			t.Fatalf("original audit evidence changed: got %d events", count)
		}
	}
}
