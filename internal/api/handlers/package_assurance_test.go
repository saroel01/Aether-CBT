package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/models"
	"github.com/saroel01/aether-cbt/internal/submission"
)

const assuranceFixtureID = "fixture-assurance-subject"
const assuranceFixtureEntity = 101

func setupPackageAssuranceEnv(t *testing.T) (*fiber.App, *submission.IntakeService, func()) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "package_assurance.db")
	if err := db.Connect(dbPath, db.DefaultPoolConfig()); err != nil {
		t.Fatalf("db.Connect: %v", err)
	}
	if err := db.RunMigrations(db.DB, ""); err != nil {
		_ = db.Close()
		t.Fatalf("db.RunMigrations: %v", err)
	}

	intakeSvc := submission.NewIntakeService(db.DB)
	SetSubmissionIntake(intakeSvc, nil)

	app := fiber.New()
	app.Post("/api/admin/exam-sessions", func(c *fiber.Ctx) error {
		c.Locals("tenant_id", 1)
		c.Locals("role", "admin")
		c.Locals("user_id", 1)
		return CreateExamSession(c)
	})
	app.Get("/api/admin/exam-sessions", func(c *fiber.Ctx) error {
		c.Locals("tenant_id", 1)
		c.Locals("role", "admin")
		c.Locals("user_id", 1)
		return ListExamSessions(c)
	})
	app.Post("/api/admin/results/essays/grade", func(c *fiber.Ctx) error {
		c.Locals("tenant_id", 1)
		c.Locals("role", "admin")
		c.Locals("user_id", 1)
		return GradeEssayAnswer(c)
	})

	stmts := []string{
		`INSERT OR IGNORE INTO tenants (id, slug, name) VALUES (1, 'default', 'FIXTURE-ASSURANCE-INSTITUTION')`,
		`INSERT OR IGNORE INTO kelas (id, tenant_id, nama_kelas) VALUES (1, 1, 'FIXTURE-ASSURANCE-CLASS')`,
		`INSERT OR IGNORE INTO ruang (id, tenant_id, nama_ruang, username, password_hash) VALUES (1, 1, 'FIXTURE-ASSURANCE-ROOM', 'fixture-assurance-room-login', 'h')`,
		`INSERT OR IGNORE INTO mapel (id, tenant_id, nama_mapel, kode_mapel, durasi_menit) VALUES (1, 1, 'FIXTURE-ASSURANCE-MODULE', 'FIXTURE-MODULE-CODE', 60)`,
	}
	for _, s := range stmts {
		if _, err := db.DB.Exec(s); err != nil {
			_ = db.Close()
			t.Fatalf("seed %q: %v", s, err)
		}
	}

	if _, err := db.DB.Exec(`INSERT OR IGNORE INTO peserta(id,tenant_id,no_id,password,nama_peserta,kelas_id,ruang_id)
 VALUES(?,1,?,?,?,1,1)`, assuranceFixtureEntity, assuranceFixtureID, "unused-test-value", "FIXTURE-ASSURANCE-ENTITY"); err != nil {
		_ = db.Close()
		t.Fatalf("cannot seed the assurance fixture: %v", err)
	}
	cleanup := func() {
		SetSubmissionIntake(nil, nil)
		_ = db.Close()
	}
	return app, intakeSvc, cleanup
}

func TestPackageAssurance_FullPartialNoneUnmatchedEssayAndPolicyEnforcement(t *testing.T) {
	app, intakeSvc, cleanup := setupPackageAssuranceEnv(t)
	defer cleanup()

	// Build 3 answer keys: full, partial (MCQ + Essay/TypeIn), and none.
	fullKeyJSON, _ := json.Marshal(ispring.AnswerKey{
		Version:       1,
		Status:        ispring.AnswerKeyFull,
		MaxScore:      10,
		MaxScoreKnown: true,
		Questions: []ispring.KeyQuestion{
			{ID: "q1", Type: ispring.KeyTypeMultipleChoice, Text: "2 + 2 = ?", Points: 10, Correct: []string{"4"}, Choices: []string{"4", "5"}, Gradable: true},
		},
	})
	partialKeyJSON, _ := json.Marshal(ispring.AnswerKey{
		Version:       1,
		Status:        ispring.AnswerKeyPartial,
		MaxScore:      30,
		MaxScoreKnown: true,
		Questions: []ispring.KeyQuestion{
			{ID: "q1", Type: ispring.KeyTypeMultipleChoice, Text: "2 + 2 = ?", Points: 10, Correct: []string{"4"}, Choices: []string{"4", "5"}, Gradable: true},
			{ID: "q2", Type: "Essay", Text: "FIXTURE-ESSAY-PROMPT", Points: 20, Gradable: false},
		},
	})

	// Seed packages: all iSpring HTML5 packages have client_key_exposure = 'embedded_in_package'.
	if _, err := db.DB.Exec(`
		INSERT INTO soal_package (id, tenant_id, nama, package_uuid, entry_path, total_size, answer_key, answer_key_status, client_key_exposure)
		VALUES
			(1, 1, 'Paket Full Legacy', 'uuid-full', 'index.html', 100, ?, 'full', 'embedded_in_package'),
			(2, 1, 'Paket Partial + Esai', 'uuid-part', 'index.html', 100, ?, 'partial', 'embedded_in_package'),
			(3, 1, 'Paket Tanpa Kunci', 'uuid-none', 'index.html', 100, NULL, 'none', 'embedded_in_package')
	`, string(fullKeyJSON), string(partialKeyJSON)); err != nil {
		t.Fatalf("seed soal_package: %v", err)
	}
	if _, err := db.DB.Exec(`
		INSERT INTO exam (id, tenant_id, mapel_id, soal_package_id, nama, durasi_menit)
		VALUES
			(1, 1, 1, 1, 'Ujian Full', 60),
			(2, 1, 1, 2, 'Ujian Partial Esai', 60),
			(3, 1, 1, 3, 'Ujian Tanpa Kunci', 60)
	`); err != nil {
		t.Fatalf("seed exam: %v", err)
	}

	now := time.Now().UTC()
	startISO := now.Add(-5 * time.Minute).Format(time.RFC3339)
	endISO := now.Add(60 * time.Minute).Format(time.RFC3339)

	// 1. answer_key_status=full is NOT proof of secret keys: forbid_client_key MUST reject legacy iSpring!
	forbidBody := `{"exam_id":1,"nama":"Sesi Ketat","waktu_mulai":"` + startISO + `","waktu_selesai":"` + endISO + `","token":"STRCT1","status":"aktif","key_exposure_policy":"forbid_client_key","kelas_ids":[1]}`
	reqForbid := httptest.NewRequest(http.MethodPost, "/api/admin/exam-sessions", strings.NewReader(forbidBody))
	reqForbid.Header.Set("Content-Type", "application/json")
	respForbid, err := app.Test(reqForbid, -1)
	if err != nil {
		t.Fatalf("create forbid_client_key: %v", err)
	}
	if respForbid.StatusCode != http.StatusBadRequest {
		b, _ := io.ReadAll(respForbid.Body)
		t.Fatalf("forbid_client_key with legacy full package status=%d body=%s, want 400 rejection", respForbid.StatusCode, string(b))
	}

	// 2. Session without explicit policy defaults to 'unspecified' (does NOT break legacy) AND exposes warnings before activation.
	createSess := func(examID int, token string, policy string) int {
		polField := ""
		if policy != "" {
			polField = `,"key_exposure_policy":"` + policy + `"`
		}
		body := `{"exam_id":` + jsonInt(examID) + `,"nama":"Gel ` + token + `","waktu_mulai":"` + startISO + `","waktu_selesai":"` + endISO + `","token":"` + token + `","status":"aktif"` + polField + `,"kelas_ids":[1]}`
		req := httptest.NewRequest(http.MethodPost, "/api/admin/exam-sessions", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req, -1)
		if err != nil || resp.StatusCode != http.StatusOK {
			b, _ := io.ReadAll(resp.Body)
			t.Fatalf("create session exam=%d token=%s status=%d body=%s err=%v", examID, token, resp.StatusCode, string(b), err)
		}
		raw, _ := io.ReadAll(resp.Body)
		var parsed struct {
			Data struct {
				ID int `json:"id"`
			} `json:"data"`
		}
		_ = json.Unmarshal(raw, &parsed)
		return parsed.Data.ID
	}

	sessFull := createSess(1, "FULL26", "")
	sessPartial := createSess(2, "PART26", models.KeyExposurePolicyAllowLegacy)
	sessNone := createSess(3, "NONE26", models.KeyExposurePolicyAllowLegacy)

	// Verify ListExamSessions exposes separate answer_key_status, client_key_exposure, policy_unspecified, and package_warnings.
	listResp, _ := app.Test(httptest.NewRequest(http.MethodGet, "/api/admin/exam-sessions", nil), -1)
	listRaw, _ := io.ReadAll(listResp.Body)
	if !strings.Contains(string(listRaw), `"client_key_exposure":"embedded_in_package"`) ||
		!strings.Contains(string(listRaw), `"policy_unspecified":true`) ||
		!strings.Contains(string(listRaw), `"package_warnings"`) {
		t.Fatalf("expected explicit client_key_exposure, policy_unspecified, and package_warnings in session list: %s", string(listRaw))
	}

	// Helper to submit and grade one XML through durable intake and return score_source + score + detail_id of essay.
	submitAndGrade := func(sessionID int, validasi, xml string, sp, tp string) (string, float64, int) {
		res, err := intakeSvc.RecordFinalSubmission(context.Background(), submission.IntakeRequest{
			TenantID:     1,
			PesertaID:    assuranceFixtureEntity,
			NoID:         assuranceFixtureID,
			SessionID:    sql.NullInt64{Int64: int64(sessionID), Valid: true},
			MapelID:      sql.NullInt64{Int64: 1, Valid: true},
			AttemptToken: "tok-" + validasi,
			Validasi:     validasi,
			ScoreRaw:     sp,
			MaxScoreRaw:  tp,
			DetailXML:    xml,
			SubmittedAt:  now,
		})
		if err != nil {
			t.Fatalf("intake %s: %v", validasi, err)
		}
		batch, err := intakeSvc.ClaimBatch(context.Background(), 10)
		if err != nil || len(batch) == 0 {
			t.Fatalf("claim %s: len=%d err=%v", validasi, len(batch), err)
		}
		if err := intakeSvc.ProcessClaimedBatch(context.Background(), batch); err != nil {
			t.Fatalf("grade %s: %v", validasi, err)
		}
		var source string
		var score float64
		var htID int
		if err := db.DB.QueryRow(`SELECT id, score_source, skor FROM hasil_tes WHERE tenant_id=1 AND validasi=? AND receipt_id=?`, validasi, res.ReceiptID).
			Scan(&htID, &source, &score); err != nil {
			t.Fatalf("read hasil_tes %s: %v", validasi, err)
		}
		var essayDetailID int
		_ = db.DB.QueryRow(`SELECT id FROM hasil_tes_detail WHERE hasil_tes_id=? AND question_type='essayQuestion' LIMIT 1`, htID).Scan(&essayDetailID)
		return source, score, essayDetailID
	}

	mcqOnlyXML := `<?xml version="1.0"?><quizReport version="1"><questions><multipleChoiceQuestion id="q1" evaluationEnabled="true" maxPoints="10" awardedPoints="0" status="incorrect"><direction><text>2 + 2 = ?</text></direction><answers correctAnswerIndex="0" userAnswerIndex="0"><answer><text>4</text></answer><answer><text>5</text></answer></answers></multipleChoiceQuestion></questions></quizReport>`
	mixedEssayXML := `<?xml version="1.0"?><quizReport version="1"><questions><multipleChoiceQuestion id="q1" evaluationEnabled="true" maxPoints="10" awardedPoints="10" status="correct"><direction><text>2 + 2 = ?</text></direction><answers correctAnswerIndex="0" userAnswerIndex="0"><answer><text>4</text></answer><answer><text>5</text></answer></answers></multipleChoiceQuestion><essayQuestion id="q2" evaluationEnabled="false" maxPoints="20" awardedPoints="0" status="answered"><direction><text>FIXTURE-ESSAY-PROMPT</text></direction><userAnswer>FIXTURE-ESSAY-VALUE</userAnswer></essayQuestion></questions></quizReport>`
	unmatchedXML := `<?xml version="1.0"?><quizReport version="1"><questions><multipleChoiceQuestion id="q999" evaluationEnabled="true" maxPoints="10" awardedPoints="10" status="correct"><direction><text>Soal asing tidak ada di kunci</text></direction><answers correctAnswerIndex="0" userAnswerIndex="0"><answer><text>Ya</text></answer></answers></multipleChoiceQuestion></questions></quizReport>`

	// 3. Full server-graded (even when client lied sp=0): score_source="server", score=10.
	srcFull, scFull, _ := submitAndGrade(sessFull, "1_fixture-assurance-subject_full", mcqOnlyXML, "0", "10")
	if srcFull != ispring.ScoreSourceServer || scFull != 10 {
		t.Fatalf("full package got source=%s score=%.2f, want server/10", srcFull, scFull)
	}

	// 4. Partial + Essay: score_source="mixed" (distinct from server) AND teacher essay grading still works!
	srcMix, scMix, essayDetailID := submitAndGrade(sessPartial, "1_fixture-assurance-subject_partial", mixedEssayXML, "10", "30")
	if srcMix != ispring.ScoreSourceMixed || scMix != 10 || essayDetailID == 0 {
		t.Fatalf("partial+essay got source=%s score=%.2f essayDetailID=%d, want mixed/10/>0", srcMix, scMix, essayDetailID)
	}
	if _, err := db.DB.Exec(`INSERT INTO users(id,tenant_id,username,password_hash,role,full_name)
 VALUES (1,1,'essay-admin','unused','admin','FIXTURE-STAFF-ROLE')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB.Exec(`UPDATE exam_session SET status='selesai' WHERE id=?`, sessPartial); err != nil {
		t.Fatal(err)
	}
	gradeEssayReq := httptest.NewRequest(
		http.MethodPost,
		"/api/admin/results/essays/grade",
		bytes.NewBufferString(`{"detail_id":`+jsonInt(essayDetailID)+`,"awarded_points":18,"version":0}`),
	)
	gradeEssayReq.Header.Set("Content-Type", "application/json")
	gradeEssayResp, err := app.Test(gradeEssayReq, -1)
	if err != nil || gradeEssayResp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(gradeEssayResp.Body)
		t.Fatalf("teacher essay grading failed: status=%d body=%s err=%v", gradeEssayResp.StatusCode, string(b), err)
	}
	var updatedTotal float64
	_ = db.DB.QueryRow(`SELECT skor FROM hasil_tes WHERE tenant_id=1 AND validasi='1_fixture-assurance-subject_partial'`).Scan(&updatedTotal)
	if updatedTotal != 28 {
		t.Fatalf("after teacher essay grade expected skor=28, got %.2f", updatedTotal)
	}

	// 5. No key package: score_source="client" (never equated with server).
	srcClient, scClient, _ := submitAndGrade(sessNone, "1_fixture-assurance-subject_none", mixedEssayXML, "10", "30")
	if srcClient != ispring.ScoreSourceClient || scClient != 10 {
		t.Fatalf("none key package got source=%s score=%.2f, want client/10", srcClient, scClient)
	}

	// 6. Unmatched questions against full key: score_source="unmatched", score=0.
	srcUnm, scUnm, _ := submitAndGrade(sessFull, "1_fixture-assurance-subject_unmatched", unmatchedXML, "10", "10")
	if srcUnm != ispring.ScoreSourceUnmatched || scUnm != 0 {
		t.Fatalf("unmatched report got source=%s score=%.2f, want unmatched/0", srcUnm, scUnm)
	}
}

func jsonInt(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
