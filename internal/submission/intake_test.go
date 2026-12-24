package submission

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/saroel01/aether-cbt/internal/db"
)

const testQuizXMLValidA = `<?xml version="1.0" encoding="UTF-8"?>
<quizReport version="1">
  <questions>
    <multipleChoiceQuestion id="q1" evaluationEnabled="true" maxPoints="10" awardedPoints="10" status="correct">
      <direction><text>2 + 2 = ?</text></direction>
      <answers correctAnswerIndex="0" userAnswerIndex="0">
        <answer><text>4</text></answer>
        <answer><text>5</text></answer>
      </answers>
    </multipleChoiceQuestion>
    <essayQuestion id="q2" evaluationEnabled="false" maxPoints="20" awardedPoints="0" status="answered">
      <direction><text>Jelaskan fotosintesis.</text></direction>
      <userAnswer>Proses tumbuhan membuat makanan.</userAnswer>
    </essayQuestion>
  </questions>
</quizReport>`

const testQuizXMLValidB = `<?xml version="1.0" encoding="UTF-8"?>
<quizReport version="1">
  <questions>
    <multipleChoiceQuestion id="q1" evaluationEnabled="true" maxPoints="10" awardedPoints="0" status="incorrect">
      <direction><text>2 + 2 = ?</text></direction>
      <answers correctAnswerIndex="0" userAnswerIndex="1">
        <answer><text>4</text></answer>
        <answer><text>5</text></answer>
      </answers>
    </multipleChoiceQuestion>
    <essayQuestion id="q2" evaluationEnabled="false" maxPoints="20" awardedPoints="0" status="answered">
      <direction><text>Jelaskan fotosintesis.</text></direction>
      <userAnswer>Jawaban berbeda.</userAnswer>
    </essayQuestion>
  </questions>
</quizReport>`

func openMigratedIntakeDB(t *testing.T, dbPath string) *sql.DB {
	t.Helper()
	database, err := sql.Open("sqlite", db.DSN(dbPath))
	if err != nil {
		t.Fatalf("open sqlite %s: %v", dbPath, err)
	}
	database.SetMaxOpenConns(10)
	if err := db.VerifyPragmas(database); err != nil {
		database.Close()
		t.Fatalf("verify pragmas: %v", err)
	}
	if err := db.RunMigrations(database, ""); err != nil {
		database.Close()
		t.Fatalf("run migrations: %v", err)
	}
	return database
}

func seedBasicIntakeFixture(t *testing.T, database *sql.DB) {
	t.Helper()
	stmts := []string{
		`INSERT OR IGNORE INTO tenants (id, slug, name) VALUES (1, 'default', 'Sekolah Uji')`,
		`INSERT OR IGNORE INTO kelas (id, tenant_id, nama_kelas) VALUES (1, 1, 'XII IPA 1')`,
		`INSERT OR IGNORE INTO ruang (id, tenant_id, nama_ruang) VALUES (1, 1, 'Ruang 1')`,
		`INSERT OR IGNORE INTO mapel (id, tenant_id, nama_mapel, kode_mapel, durasi_menit) VALUES (1, 1, 'Biologi', 'BIO', 60)`,
		`INSERT OR IGNORE INTO exam (id, tenant_id, mapel_id, nama, durasi_menit) VALUES (1, 1, 1, 'UAS Biologi', 60)`,
		`INSERT OR IGNORE INTO exam_session (id, tenant_id, exam_id, nama, waktu_mulai, waktu_selesai, token, status) VALUES (7, 1, 1, 'Gelombang 1', datetime('now', '-10 minutes'), datetime('now', '+60 minutes'), 'ABCDEF', 'aktif')`,
		`INSERT OR IGNORE INTO peserta (id, tenant_id, no_id, password, nama_peserta, kelas_id, ruang_id) VALUES (10, 1, '2026010', 'hash', 'Siti Aminah', 1, 1)`,
		`INSERT OR IGNORE INTO cek_login (tenant_id, peserta_id, mapel_id, session_id, attempt_token, login_time) VALUES (1, 10, 1, 7, 'tok-intake-1', CURRENT_TIMESTAMP)`,
	}
	for _, s := range stmts {
		if _, err := database.Exec(s); err != nil {
			t.Fatalf("seed stmt %q: %v", s, err)
		}
	}
}

func TestIntake_IdempotentRetryAndConcurrentFinalSubmissions(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "intake_idempotent.db")
	database := openMigratedIntakeDB(t, dbPath)
	defer database.Close()
	seedBasicIntakeFixture(t, database)

	svc := NewIntakeService(database)
	req := IntakeRequest{
		TenantID:     1,
		PesertaID:    10,
		NoID:         "2026010",
		SessionID:    sql.NullInt64{Int64: 7, Valid: true},
		MapelID:      sql.NullInt64{Int64: 1, Valid: true},
		AttemptToken: "tok-intake-1",
		Validasi:     "1_2026010_7",
		ScoreRaw:     "10",
		MaxScoreRaw:  "30",
		DetailXML:    testQuizXMLValidA,
		SubmittedAt:  time.Now().UTC(),
	}

	// Simulate two concurrent final submissions arriving simultaneously.
	const workers = 6
	results := make([]*IntakeResult, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = svc.RecordFinalSubmission(context.Background(), req)
		}(i)
	}
	wg.Wait()

	firstReceipt := ""
	firstHash := PayloadHash(testQuizXMLValidA)
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d failed: %v", i, errs[i])
		}
		if results[i].PayloadSHA256 != firstHash {
			t.Fatalf("worker %d hash=%q want %q", i, results[i].PayloadSHA256, firstHash)
		}
		if firstReceipt == "" {
			firstReceipt = results[i].ReceiptID
		} else if results[i].ReceiptID != firstReceipt {
			t.Fatalf("worker %d receipt=%q want identical %q", i, results[i].ReceiptID, firstReceipt)
		}
	}

	// Drain worker to grade into hasil_tes.
	batch, err := svc.ClaimBatch(context.Background(), 10)
	if err != nil || len(batch) != 1 {
		t.Fatalf("ClaimBatch len=%d err=%v, want 1", len(batch), err)
	}
	if err := svc.ProcessClaimedBatch(context.Background(), batch); err != nil {
		t.Fatalf("ProcessClaimedBatch: %v", err)
	}

	// Simulate manual teacher essay grade stored in hasil_tes_detail and hasil_tes.
	if _, err := database.Exec(`UPDATE hasil_tes SET skor = 28.0 WHERE tenant_id = 1 AND validasi = '1_2026010_7'`); err != nil {
		t.Fatalf("simulate teacher essay grade: %v", err)
	}

	// Lost response retry with IDENTICAL payload must return the exact same receipt and graded status.
	replayRes, err := svc.RecordFinalSubmission(context.Background(), req)
	if err != nil {
		t.Fatalf("identical replay failed: %v", err)
	}
	if replayRes.ReceiptID != firstReceipt || !replayRes.Deduplicated || replayRes.Status != IntakeStatusGraded {
		t.Fatalf("replay got %+v, want receipt=%s deduplicated=true status=graded", replayRes, firstReceipt)
	}

	// Conflicting DIFFERENT payload after finalization MUST be rejected and preserve essay score.
	conflictReq := req
	conflictReq.DetailXML = testQuizXMLValidB
	conflictReq.ScoreRaw = "0"
	_, err = svc.RecordFinalSubmission(context.Background(), conflictReq)
	if !errors.Is(err, ErrOverwriteRejected) {
		t.Fatalf("conflicting payload err=%v, want ErrOverwriteRejected", err)
	}

	var score float64
	var storedReceipt, storedHash string
	if err := database.QueryRow(`SELECT skor, receipt_id, payload_sha256 FROM hasil_tes WHERE tenant_id = 1 AND validasi = '1_2026010_7'`).
		Scan(&score, &storedReceipt, &storedHash); err != nil {
		t.Fatalf("query hasil_tes: %v", err)
	}
	if score != 28.0 {
		t.Fatalf("teacher essay grade overwritten: skor=%.2f want 28.00", score)
	}
	if storedReceipt != firstReceipt || storedHash != firstHash {
		t.Fatalf("stored receipt/hash=(%s,%s) want (%s,%s)", storedReceipt, storedHash, firstReceipt, firstHash)
	}
}

func TestIntake_ProcessCrashAfterACKAndReopenRecovery(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "intake_crash.db")
	db1 := openMigratedIntakeDB(t, dbPath)
	seedBasicIntakeFixture(t, db1)

	svc1 := NewIntakeService(db1)
	ack, err := svc1.RecordFinalSubmission(context.Background(), IntakeRequest{
		TenantID:     1,
		PesertaID:    10,
		NoID:         "2026010",
		SessionID:    sql.NullInt64{Int64: 7, Valid: true},
		MapelID:      sql.NullInt64{Int64: 1, Valid: true},
		AttemptToken: "tok-intake-1",
		Validasi:     "1_2026010_7",
		ScoreRaw:     "10",
		MaxScoreRaw:  "30",
		DetailXML:    testQuizXMLValidA,
		SubmittedAt:  time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("RecordFinalSubmission: %v", err)
	}

	// Simulate worker claiming the row into 'grading' and then the server process dying before commit.
	claimed, err := svc1.ClaimBatch(context.Background(), 5)
	if err != nil || len(claimed) != 1 || claimed[0].Status != IntakeStatusGrading {
		t.Fatalf("ClaimBatch: len=%d err=%v", len(claimed), err)
	}
	_ = db1.Close()

	// Reopen DB on disk as a fresh server process: RecoverStartup must promote 'grading' -> 'accepted'.
	db2 := openMigratedIntakeDB(t, dbPath)
	defer db2.Close()

	svc2 := NewIntakeService(db2)
	recovered, err := svc2.RecoverStartup(context.Background())
	if err != nil || recovered != 1 {
		t.Fatalf("RecoverStartup recovered=%d err=%v, want 1", recovered, err)
	}

	batch, err := svc2.ClaimBatch(context.Background(), 5)
	if err != nil || len(batch) != 1 {
		t.Fatalf("ClaimBatch after restart: len=%d err=%v", len(batch), err)
	}
	if err := svc2.ProcessClaimedBatch(context.Background(), batch); err != nil {
		t.Fatalf("ProcessClaimedBatch after restart: %v", err)
	}

	var status, receipt, hash string
	var score float64
	if err := db2.QueryRow(`SELECT status, receipt_id, payload_sha256, skor FROM hasil_tes WHERE tenant_id = 1 AND validasi = '1_2026010_7'`).
		Scan(&status, &receipt, &hash, &score); err != nil {
		t.Fatalf("query hasil_tes after restart: %v", err)
	}
	if status != "submitted" || receipt != ack.ReceiptID || hash != ack.PayloadSHA256 || score != 10.0 {
		t.Fatalf("post-recovery hasil_tes = (status=%s receipt=%s hash=%s score=%.2f), want submitted/%s/%s/10.00",
			status, receipt, hash, score, ack.ReceiptID, ack.PayloadSHA256)
	}
}

func TestIntake_WorkerFailurePreservesPayloadAndQuarantineApprovalAudit(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "intake_fail_quarantine.db")
	database := openMigratedIntakeDB(t, dbPath)
	defer database.Close()
	seedBasicIntakeFixture(t, database)

	svc := NewIntakeService(database)

	// 1. Corrupt XML in intake fails grading permanently without deleting detail_xml.
	badRes, err := svc.RecordFinalSubmission(context.Background(), IntakeRequest{
		TenantID:     1,
		PesertaID:    10,
		NoID:         "2026010",
		SessionID:    sql.NullInt64{Int64: 99, Valid: true},
		MapelID:      sql.NullInt64{Int64: 1, Valid: true},
		AttemptToken: "tok-bad",
		Validasi:     "1_2026010_99",
		ScoreRaw:     "10",
		MaxScoreRaw:  "10",
		DetailXML:    "<not-valid-quizReport>",
		SubmittedAt:  time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("RecordFinalSubmission bad xml: %v", err)
	}
	batch, err := svc.ClaimBatch(context.Background(), 5)
	if err != nil || len(batch) != 1 {
		t.Fatalf("ClaimBatch: %d %v", len(batch), err)
	}
	if err := svc.ProcessClaimedBatch(context.Background(), batch); err != nil {
		t.Fatalf("ProcessClaimedBatch should isolate job error: %v", err)
	}
	failedRec, err := svc.GetByReceipt(context.Background(), 1, badRes.ReceiptID)
	if err != nil {
		t.Fatalf("GetByReceipt failed: %v", err)
	}
	if failedRec.Status != IntakeStatusFailed || failedRec.DetailXML != "<not-valid-quizReport>" {
		t.Fatalf("expected status=failed with detail_xml preserved, got status=%s len(xml)=%d", failedRec.Status, len(failedRec.DetailXML))
	}

	// 2. Quarantined late submission -> must NOT appear in hasil_tes until approved with audit reason.
	qRes, err := svc.RecordFinalSubmission(context.Background(), IntakeRequest{
		TenantID:         1,
		PesertaID:        10,
		NoID:             "2026010",
		SessionID:        sql.NullInt64{Int64: 7, Valid: true},
		MapelID:          sql.NullInt64{Int64: 1, Valid: true},
		AttemptToken:     "tok-intake-1",
		Validasi:         "1_2026010_7",
		ScoreRaw:         "10",
		MaxScoreRaw:      "30",
		DetailXML:        testQuizXMLValidA,
		Quarantine:       true,
		QuarantineReason: "grace period exceeded",
		SubmittedAt:      time.Now().UTC(),
	})
	if err != nil || !qRes.Quarantined || qRes.Status != IntakeStatusPendingReview {
		t.Fatalf("quarantine intake got %+v err=%v", qRes, err)
	}

	var hasilCount int
	_ = database.QueryRow(`SELECT COUNT(*) FROM hasil_tes WHERE tenant_id = 1 AND validasi = '1_2026010_7'`).Scan(&hasilCount)
	if hasilCount != 0 {
		t.Fatalf("quarantined submission must not become final score before review, got %d rows", hasilCount)
	}

	// Missing reason must be refused.
	if _, err := svc.DecideQuarantined(context.Background(), 1, qRes.ReceiptID, "approve", 5, "supervisor", "   "); !errors.Is(err, ErrReviewReasonRequired) {
		t.Fatalf("empty reason err=%v, want ErrReviewReasonRequired", err)
	}

	// Approve with valid reason grades into hasil_tes and writes submission_review_audit.
	approved, err := svc.DecideQuarantined(context.Background(), 1, qRes.ReceiptID, "approve", 5, "supervisor", "Wi-Fi ruang 1 terputus 6 menit, dikonfirmasi pengawas")
	if err != nil || approved.Status != IntakeStatusApproved {
		t.Fatalf("DecideQuarantined approve got %+v err=%v", approved, err)
	}

	_ = database.QueryRow(`SELECT COUNT(*) FROM hasil_tes WHERE tenant_id = 1 AND validasi = '1_2026010_7' AND receipt_id = ?`, qRes.ReceiptID).Scan(&hasilCount)
	if hasilCount != 1 {
		t.Fatalf("approved quarantine must create 1 hasil_tes row with matching receipt_id, got %d", hasilCount)
	}

	var auditCount int
	_ = database.QueryRow(`SELECT COUNT(*) FROM submission_review_audit WHERE tenant_id = 1 AND entity_id = ? AND action = 'quarantine_approve'`, qRes.ReceiptID).Scan(&auditCount)
	if auditCount != 1 {
		t.Fatalf("expected 1 audit row for quarantine_approve, got %d", auditCount)
	}
}

func TestIntake_RecordWebhookSubmission_AttemptStatesAndFailClosed(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "intake_webhook_states.db")
	database := openMigratedIntakeDB(t, dbPath)
	defer database.Close()
	seedBasicIntakeFixture(t, database)

	svc := NewIntakeService(database)
	now := time.Now().UTC()

	// 1. Locked active attempt -> ErrAttemptLocked.
	if _, err := database.Exec(`UPDATE cek_login SET locked = 1 WHERE attempt_token = 'tok-intake-1'`); err != nil {
		t.Fatalf("lock attempt: %v", err)
	}
	if _, err := svc.RecordWebhookSubmission(context.Background(), WebhookIntakeRequest{
		AttemptToken:  "tok-intake-1",
		NoID:          "2026010",
		SanitizedNoID: "2026010",
		ScoreRaw:      "10",
		MaxScoreRaw:   "30",
		DetailXML:     testQuizXMLValidA,
		SubmittedAt:   now,
	}); !errors.Is(err, ErrAttemptLocked) {
		t.Fatalf("locked attempt err=%v, want ErrAttemptLocked", err)
	}

	// 2. Transferred attempt in history -> ErrAttemptSuperseded.
	if _, err := database.Exec(`DELETE FROM cek_login WHERE attempt_token = 'tok-intake-1'`); err != nil {
		t.Fatalf("delete cek_login: %v", err)
	}
	if _, err := database.Exec(`
		INSERT INTO cek_login_history (
			attempt_id, tenant_id, peserta_id, mapel_id, session_id,
			attempt_token, device_id, lease_epoch, attempt_status, login_time
		) VALUES ('att-1', 1, 10, 1, 7, 'tok-transferred', 'dev-1', 1, 'transferred', CURRENT_TIMESTAMP)
	`); err != nil {
		t.Fatalf("seed transferred history: %v", err)
	}
	if _, err := svc.RecordWebhookSubmission(context.Background(), WebhookIntakeRequest{
		AttemptToken:  "tok-transferred",
		NoID:          "2026010",
		SanitizedNoID: "2026010",
		ScoreRaw:      "10",
		MaxScoreRaw:   "30",
		DetailXML:     testQuizXMLValidA,
		SubmittedAt:   now,
	}); !errors.Is(err, ErrAttemptSuperseded) {
		t.Fatalf("transferred attempt err=%v, want ErrAttemptSuperseded", err)
	}

	// 3. History marked 'submitted' WITHOUT any canonical submission_intake/hasil_tes -> fail-closed ErrAttemptNotFound.
	if _, err := database.Exec(`
		INSERT INTO cek_login_history (
			attempt_id, tenant_id, peserta_id, mapel_id, session_id,
			attempt_token, device_id, lease_epoch, attempt_status, login_time
		) VALUES ('att-2', 1, 10, 1, 7, 'tok-orphan-submitted', 'dev-1', 1, 'submitted', CURRENT_TIMESTAMP)
	`); err != nil {
		t.Fatalf("seed orphan submitted history: %v", err)
	}
	if _, err := svc.RecordWebhookSubmission(context.Background(), WebhookIntakeRequest{
		AttemptToken:  "tok-orphan-submitted",
		NoID:          "2026010",
		SanitizedNoID: "2026010",
		ScoreRaw:      "10",
		MaxScoreRaw:   "30",
		DetailXML:     testQuizXMLValidA,
		SubmittedAt:   now,
	}); !errors.Is(err, ErrAttemptNotFound) {
		t.Fatalf("orphan submitted history err=%v, want ErrAttemptNotFound", err)
	}

	// 4. Closed without submission -> routes to quarantine (pending_review) without creating accepted row.
	if _, err := database.Exec(`
		INSERT INTO cek_login_history (
			attempt_id, tenant_id, peserta_id, mapel_id, session_id,
			attempt_token, device_id, lease_epoch, attempt_status, login_time
		) VALUES ('att-3', 1, 10, 1, 7, 'tok-closed', 'dev-1', 1, 'closed_no_submission', CURRENT_TIMESTAMP)
	`); err != nil {
		t.Fatalf("seed closed history: %v", err)
	}
	res, err := svc.RecordWebhookSubmission(context.Background(), WebhookIntakeRequest{
		AttemptToken:  "tok-closed",
		NoID:          "2026010",
		SanitizedNoID: "2026010",
		ScoreRaw:      "10",
		MaxScoreRaw:   "30",
		DetailXML:     testQuizXMLValidA,
		SubmittedAt:   now,
	})
	if err != nil || !res.Quarantined || res.Status != IntakeStatusPendingReview {
		t.Fatalf("closed_no_submission webhook got res=%+v err=%v, want quarantined pending_review", res, err)
	}
}

func TestIntakeArchiveFailureRetainsReceiptAndAttemptForRetry(t *testing.T) {
	database := openMigratedIntakeDB(t, filepath.Join(t.TempDir(), "recover-archive.db"))
	defer database.Close()
	seedBasicIntakeFixture(t, database)
	now := time.Now().UTC()
	svc := NewIntakeService(database, IntakeConfig{Now: func() time.Time { return now }})
	ctx := t.Context()
	ack, err := svc.RecordWebhookSubmission(ctx, WebhookIntakeRequest{
		AttemptToken: "tok-intake-1", NoID: "2026010", ScoreRaw: "10", MaxScoreRaw: "30", DetailXML: testQuizXMLValidA,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`CREATE TRIGGER pause_history BEFORE INSERT ON cek_login_history BEGIN SELECT RAISE(ABORT, 'paused'); END`); err != nil {
		t.Fatal(err)
	}
	worker := NewIntakeWorker(svc, 1, time.Second)
	if got := worker.drainOnce(ctx); got != 1 {
		t.Fatalf("claimed %d, want 1", got)
	}
	rec, err := svc.GetByReceipt(ctx, 1, ack.ReceiptID)
	if err != nil || rec.Status != IntakeStatusAccepted || rec.RetryCount != 1 || rec.DetailXML != testQuizXMLValidA {
		t.Fatalf("expected preserved answer and retry, record=%+v err=%v", rec, err)
	}
	var active, history, results, detail int
	check := func(wantActive, wantHistory, wantResults, wantDetail int) {
		t.Helper()
		err := database.QueryRow(`SELECT (SELECT COUNT(*) FROM cek_login), (SELECT COUNT(*) FROM cek_login_history), (SELECT COUNT(*) FROM hasil_tes WHERE receipt_id=?), (SELECT COUNT(*) FROM hasil_tes_detail)`, ack.ReceiptID).Scan(&active, &history, &results, &detail)
		if err != nil || active != wantActive || history != wantHistory || results != wantResults || detail != wantDetail {
			t.Fatalf("active=%d history=%d scores=%d details=%d err=%v", active, history, results, detail, err)
		}
	}
	check(1, 0, 0, 0)
	if _, err := database.Exec("DROP TRIGGER pause_history"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Second)
	if got := worker.drainOnce(ctx); got != 1 {
		t.Fatalf("reclaimed %d, want 1", got)
	}
	check(0, 1, 1, 2)
	status, err := svc.GetStatusByAttemptToken(ctx, 1, 10, "tok-intake-1")
	if err != nil || status.ReceiptID != ack.ReceiptID || status.Status != IntakeStatusGraded || status.DetailXML != "" {
		t.Fatalf("expected lightweight status for same receipt: %+v, err=%v", status, err)
	}
}

func TestIntakeInterruptedWorkerOnlyReleasesOwnBatch(t *testing.T) {
	for _, mode := range []string{"cancel", "panic"} {
		t.Run(mode, func(t *testing.T) {
			database := openMigratedIntakeDB(t, filepath.Join(t.TempDir(), "interrupt.db"))
			defer database.Close()
			seedBasicIntakeFixture(t, database)
			ctx := t.Context()
			svc := NewIntakeService(database)
			req := IntakeRequest{
				TenantID: 1, PesertaID: 10, NoID: "2026010", SessionID: sql.NullInt64{Int64: 7, Valid: true},
				MapelID: sql.NullInt64{Int64: 1, Valid: true}, AttemptToken: "tok-intake-1", Validasi: "1_2026010_7",
				ScoreRaw: "10", MaxScoreRaw: "30", DetailXML: testQuizXMLValidA,
			}
			foreign, err := svc.RecordFinalSubmission(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			held, err := svc.ClaimBatch(ctx, 1)
			if err != nil || len(held) != 1 {
				t.Fatalf("other worker claim: %v err=%v", held, err)
			}
			if _, err := database.Exec(`INSERT INTO peserta (id,tenant_id,no_id,password,nama_peserta,kelas_id,ruang_id) VALUES (11,1,'2026011','hash','Tono',1,1)`); err != nil {
				t.Fatal(err)
			}
			req.PesertaID, req.NoID, req.AttemptToken, req.Validasi = 11, "2026011", "tok-intake-2", "1_2026011_7"
			own, err := svc.RecordFinalSubmission(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			interrupted, cancel := context.WithCancel(ctx)
			defer cancel()
			calls := 0
			worker := NewIntakeWorker(NewIntakeService(database, IntakeConfig{Now: func() time.Time {
				calls++
				if calls == 2 { // Once the claim committed but before grading starts.
					if mode == "panic" {
						panic("simulated worker interruption")
					}
					cancel()
				}
				return time.Now().UTC()
			}}), 1, time.Second)
			if got := worker.drainOnce(interrupted); got != 0 {
				t.Fatalf("interrupted process counted %d completed", got)
			}
			for id, want := range map[string]string{foreign.ReceiptID: IntakeStatusGrading, own.ReceiptID: IntakeStatusAccepted} {
				rec, err := svc.GetByReceipt(ctx, 1, id)
				if err != nil || rec.Status != want {
					t.Fatalf("wanted %s for %s; got %+v err=%v", want, id, rec, err)
				}
			}
			if got := worker.drainOnce(ctx); got != 1 {
				t.Fatalf("expected immediate recovery without server restart; drained %d", got)
			}
			rec, err := svc.GetByReceipt(ctx, 1, own.ReceiptID)
			if err != nil || rec.Status != IntakeStatusGraded {
				t.Fatalf("failed to recover receipt: %+v err=%v", rec, err)
			}
		})
	}
}

// A schedule longer than the exam's own duration must not refuse answers sent in time.
func TestCheckGraceUsesSessionDuration(t *testing.T) {
	database := openMigratedIntakeDB(t, filepath.Join(t.TempDir(), "grace.db"))
	defer database.Close()
	seedBasicIntakeFixture(t, database)
	ctx, late := context.Background(), time.Now().Add(100*time.Minute)
	if err := CheckGrace(ctx, database, 1, "tok-intake-1", late); !errors.Is(err, ErrGraceExceeded) {
		t.Fatalf("60-minute exam: %v", err)
	}
	if _, err := database.Exec(`UPDATE exam_session SET durasi_menit = 120, waktu_selesai = datetime('now', '+3 hours') WHERE id = 7`); err != nil {
		t.Fatal(err)
	}
	if err := CheckGrace(ctx, database, 1, "tok-intake-1", late); err != nil {
		t.Fatalf("120-minute schedule: %v", err)
	}
}
