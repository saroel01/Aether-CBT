package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/saroel01/aether-cbt/internal/submission"
)

const testWaveXML = `<quizReport version="1"><questions><multipleChoiceQuestion id="q1" evaluationEnabled="true" maxPoints="10" awardedPoints="0" status="incorrect"><direction><text>2 + 2 = ?</text></direction><answers correctAnswerIndex="0" userAnswerIndex="0"><answer><text>4</text></answer><answer><text>5</text></answer></answers></multipleChoiceQuestion></questions></quizReport>`

func resultWave(t *testing.T, base int64) (*sql.DB, Handoff, SnapshotLocalIDs) {
	t.Helper()
	db, h := handoffFixture(t, base)
	key := `{"version":1,"status":"full","max_score":10,"max_score_known":true,"questions":[{"id":"q1","type":"MultipleChoice","text":"2 + 2 = ?","points":10,"gradable":true,"choices":["4","5"],"correct":["4"]}]}`
	handoffExec(t, db, `INSERT INTO soal_package(id,tenant_id,nama,package_uuid,answer_key,answer_key_status,checksum) VALUES(?,1,'Test','test',?,'full',?)`, base, key, strings.Repeat("c", 64))
	handoffExec(t, db, `UPDATE exam SET soal_package_id=? WHERE id=?`, base, base)
	handoffExec(t, db, `INSERT INTO kelas(id,tenant_id,nama_kelas) VALUES(?,1,'XII')`, base)
	handoffExec(t, db, `INSERT INTO ruang(id,tenant_id,nama_ruang) VALUES(?,1,'A')`, base)
	handoffExec(t, db, `INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,?)`, base, base)
	handoffExec(t, db, `INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,?)`, base, base)
	for i := range 2 {
		handoffExec(t, db, `INSERT INTO peserta(id,tenant_id,no_id,password,nama_peserta,kelas_id,ruang_id) VALUES(?,1,?,'test','Test',?,?)`, base+int64(i), fmt.Sprintf("00%d", i+1), base, base)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	wave, ids, err := ReadWaveSnapshot(t.Context(), tx, 1, base)
	if err != nil {
		t.Fatal(err)
	}
	h.SnapshotDigest, err = wave.Digest()
	if err != nil {
		t.Fatal(err)
	}
	return db, h, ids
}

func submitWave(t *testing.T, db *sql.DB, h Handoff) {
	t.Helper()
	submitWaveXML(t, db, h, testWaveXML)
}
func submitWaveXML(t *testing.T, db *sql.DB, h Handoff, xml string) {
	t.Helper()
	base := h.SessionID
	handoffExec(t, db, `UPDATE exam_session SET status='aktif' WHERE id=?`, base)
	handoffExec(t, db, `INSERT INTO cek_login(tenant_id,peserta_id,mapel_id,session_id,attempt_token,login_time) VALUES(1,?,?,?,'secret-attempt',CURRENT_TIMESTAMP)`, base, base, base)
	svc := submission.NewIntakeService(db)
	session := sql.NullInt64{Valid: true, Int64: base}
	req := submission.IntakeRequest{TenantID: 1, PesertaID: int(base), NoID: "001", MapelID: session, SessionID: session, AttemptToken: "secret-attempt", Validasi: fmt.Sprintf("1_001_%d", base), ScoreRaw: "0", MaxScoreRaw: "10", DetailXML: xml, SubmittedAt: time.Now().UTC()}
	if _, err := svc.RecordFinalSubmission(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	b, err := svc.ClaimBatch(t.Context(), 1)
	if err != nil || len(b) != 1 {
		t.Fatalf("claim: %v", err)
	}
	if err = svc.ProcessClaimedBatch(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	handoffExec(t, db, `UPDATE exam_session SET status='selesai' WHERE id=?`, base)
}

func TestWaveResultsPortability(t *testing.T) {
	src, hs, si := resultWave(t, 10)
	dst, hd, di := resultWave(t, 20)
	ctx := t.Context()
	s, d := HandoffLifecycle{src}, HandoffLifecycle{dst}
	noop := func(context.Context, *sql.Tx) error { return nil }
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Prepare(ctx, hs, nil))
	check(d.Stage(ctx, hd, nil))
	check(s.Assign(ctx, hs, noop))
	check(d.Activate(ctx, hd, noop))
	submitWave(t, dst, hd)
	get := func() (*WaveResults, error) {
		tx, err := dst.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		return ReadWaveResults(ctx, tx, hd, di)
	}
	r, err := get()
	check(err)
	if len(r.Entries) != 2 || r.Entries[1].State != "no_attempt" || r.Entries[0].State != "submitted" {
		t.Fatal("missing roster disposition")
	}
	raw, err := json.Marshal(r)
	check(err)
	if strings.Contains(string(raw), "secret-attempt") {
		t.Fatal("attempt leaked")
	}
	var received WaveResults
	check(json.Unmarshal(raw, &received))
	digest, err := received.Digest()
	check(err)
	check(d.Seal(ctx, hd, digest, noop))
	again, err := get()
	check(err)
	retry, err := again.Digest()
	if err != nil || digest != retry {
		t.Fatal("re-export changed result digest")
	}
	accept := func(x *WaveResults) error {
		digest, err := x.Digest()
		if err != nil {
			return err
		}
		return s.AcceptReturn(ctx, hs, digest, func(ctx context.Context, tx *sql.Tx) error { return AcceptWaveResults(ctx, tx, hs, si, x) })
	}
	for _, mutate := range []func(*WaveResults){
		func(x *WaveResults) { x.Entries = x.Entries[:1] },
		func(x *WaveResults) { x.Entries[0].Submission.Score = 0 },
		func(x *WaveResults) { x.Entries[0].Submission.DetailsDigest = strings.Repeat("a", 64) },
		func(x *WaveResults) { x.Entries[0].Submission.DetailXML += "changed" },
		func(x *WaveResults) { x.Entries[1].Number = "001" },
		func(x *WaveResults) { x.Entries[1].State = "timeout" },
		func(x *WaveResults) { x.Entries[0].Submission.ReceiptID = "invalid" },
	} {
		var altered WaveResults
		check(json.Unmarshal(raw, &altered))
		mutate(&altered)
		if err = accept(&altered); !errors.Is(err, ErrHandoffConflict) {
			t.Fatalf("bad result accepted: %v", err)
		}
	}
	check(accept(&received))
	check(accept(&received))
	var n int
	check(src.QueryRow(`SELECT count(*) FROM hasil_tes h JOIN hasil_tes_detail d ON d.hasil_tes_id=h.id JOIN submission_intake i ON i.receipt_id=h.receipt_id
    WHERE h.tenant_id=1 AND h.peserta_id=10 AND h.mapel_id=10 AND h.exam_session_id=10 AND h.analysis_package_id=10 AND h.analysis_class_id=10 AND h.analysis_room_id=10 AND h.skor=10 AND d.answer_state='answered' AND d.response_json='{"choices":["4"]}' AND h.detail_xml=? AND i.attempt_token='' AND i.status='graded'`, testWaveXML).Scan(&n))
	if n != 1 {
		t.Fatalf("expected one remapped result and its detail, got %d", n)
	}
	check(src.QueryRow(`SELECT count(*) FROM submission_review_audit
       WHERE (action='handoff_no_attempt' AND peserta_id=11) OR (action='handoff_import' AND peserta_id=10)`).Scan(&n))
	if n != 2 {
		t.Fatalf("audit must account for every student, got %d", n)
	}
}

func TestWaveResultsRejectsUnresolvedOrChangedEvidence(t *testing.T) {
	db, h, ids := resultWave(t, 12)
	submitWave(t, db, h)
	// Legacy records without session IDs must not block an unrelated class.
	handoffExec(t, db, `INSERT INTO failed_submissions(tenant_id,no_id,error_message) VALUES(1,'other','test')`)
	baseline, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	_, err = ReadWaveResults(t.Context(), baseline, h, ids)
	baseline.Rollback()
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`UPDATE hasil_tes_detail SET status='incorrect'`,
		`UPDATE hasil_tes SET score_source='mixed'`,
		`UPDATE hasil_tes SET analysis_class_id=99`,
		`UPDATE hasil_tes SET validasi='wrong';UPDATE submission_intake SET validasi='wrong'`,
		`UPDATE submission_intake SET attempt_token='questions';UPDATE cek_login_history SET attempt_token='questions'`,
		`DELETE FROM hasil_tes_detail`,
		`INSERT INTO signed_exam_documents(tenant_id,room_id,session_id,kind,version,attendance_version,signer,signed_at,request_id,request_hash,wave,snapshot,pdf) VALUES(1,12,12,'attendance',1,1,'P','2030-01-01','r','h','w','{}',X'00')`,
		`UPDATE submission_intake SET status='pending_review'`,
		`DELETE FROM submission_intake`,
		`UPDATE cek_login_history SET attempt_status='timeout'`,
		`INSERT INTO submission_queue(tenant_id,no_id,validasi) VALUES(1,'001','1_001_12')`,
		`INSERT INTO failed_submissions(tenant_id,no_id,error_message) VALUES(1,'001','test')`,
	} {
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(q); err != nil {
			t.Fatal(err)
		}
		_, err = ReadWaveResults(t.Context(), tx, h, ids)
		tx.Rollback()
		if !errors.Is(err, ErrHandoffConflict) {
			t.Fatalf("expected conflict on %s; got %v", q, err)
		}
	}
}

func TestWaveResultsPreservesMixedWordBank(t *testing.T) {
	src, hs, si := resultWave(t, 101)
	dst, hd, di := resultWave(t, 202)
	key := `{"version":1,"status":"partial","max_score":15,"max_score_known":true,"questions":[{"id":"q1","type":"MultipleChoice","text":"2 + 2 = ?","points":10,"gradable":true,"choices":["4","5"],"correct":["4"]},{"id":"w","type":"WordBank","text":"Lengkapi","points":5,"gradable":false}]}`
	for _, db := range []*sql.DB{src, dst} {
		handoffExec(t, db, `UPDATE soal_package SET answer_key=?,answer_key_status='partial'`, key)
	}
	xml := strings.Replace(testWaveXML, "</questions>", `<wordBankQuestion id="w" status="partial" maxPoints="5" awardedPoints="2"><details><blank correct="false"/><blank userAnswer="tiga" correct="false"/></details></wordBankQuestion></questions>`, 1)
	submitWaveXML(t, dst, hd, xml)
	tx, err := dst.Begin()
	if err != nil {
		t.Fatal(err)
	}
	r, err := ReadWaveResults(t.Context(), tx, hd, di)
	tx.Rollback()
	if err != nil {
		t.Fatal(err)
	}
	original := r.Entries[0].Submission
	if original.ScoreSource != "mixed" || original.Score != 12 {
		t.Fatal("lost mixed provenance")
	}
	accept := func() error {
		tx, err := src.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if err = AcceptWaveResults(t.Context(), tx, hs, si, r); err != nil {
			return err
		}
		return tx.Commit()
	}
	original.ScoreSource = "server"
	if !errors.Is(accept(), ErrHandoffConflict) {
		t.Fatal("overstated server provenance")
	}
	original.ScoreSource = "mixed"
	if err := accept(); err != nil {
		t.Fatal(err)
	}
	var source, answer string
	if err := src.QueryRow(`SELECT h.score_source,d.response_json FROM hasil_tes h JOIN hasil_tes_detail d ON d.hasil_tes_id=h.id WHERE d.question_id='w'`).Scan(&source, &answer); err != nil || source != "mixed" || answer != `{"blanks":["","tiga"]}` {
		t.Fatalf("lost original response/provenance: %v", err)
	}
	if !errors.Is(accept(), ErrHandoffConflict) {
		t.Fatal("overwrote existing results")
	}
}

func TestSnapshotSeatsStudentsWithoutRoomInTheOnlyRoom(t *testing.T) {
	db, h, _ := resultWave(t, 8)
	handoffExec(t, db, `UPDATE peserta SET ruang_id=NULL,nama_peserta='Rani' WHERE id=9`)
	read := func() (WaveSnapshot, error) {
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		wave, _, err := ReadWaveSnapshot(t.Context(), tx, 1, h.SessionID)
		return wave, err
	}
	wave, err := read()
	if err != nil || len(wave.Students) != 2 || wave.Students[1].Room != "A" {
		t.Fatalf("student without a room must sit in the only room: %+v %v", wave.Students, err)
	}
	handoffExec(t, db, `INSERT INTO ruang(id,tenant_id,nama_ruang) VALUES(99,1,'B')`)
	handoffExec(t, db, `INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(8,99)`)
	if _, err := read(); !errors.Is(err, ErrHandoffConflict) || !strings.Contains(err.Error(), "Rani belum punya ruang") {
		t.Fatalf("with two rooms the student must be named: %v", err)
	}
}
