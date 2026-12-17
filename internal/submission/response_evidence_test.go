package submission

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// The same payload through both producers must preserve slot positions and
// nonresponse independently from grading. This fixture contains no answer key.
func TestAnswerEvidenceSurvivesBothSubmissionPaths(t *testing.T) {
	const raw = `<quizReport version="1"><questions>
 <wordBankQuestion id="w" status="incorrect" maxPoints="10" awardedPoints="0"><details><blank correct="false"/><blank userAnswer="tiga" correct="false"/></details></wordBankQuestion>
 <multipleChoiceQuestion id="m" status="incorrect" maxPoints="5" awardedPoints="0"><answers><answer><text>lima</text></answer></answers></multipleChoiceQuestion>
 </questions></quizReport>`
	for _, path := range []string{"intake", "processor"} {
		t.Run(path, func(t *testing.T) {
			ctx := context.Background()
			db := openMigratedIntakeDB(t, filepath.Join(t.TempDir(), "test.db"))
			defer db.Close()
			seedBasicIntakeFixture(t, db)
			if _, err := db.Exec(`INSERT INTO soal_package(id,tenant_id,nama,package_uuid) VALUES(11,1,'Uji','uji');UPDATE exam SET soal_package_id=11 WHERE id=1`); err != nil {
				t.Fatal(err)
			}
			// A roster move between starting the attempt and grading must not
			// change the class/room used by either submission path.
			if _, err := db.Exec("UPDATE peserta SET kelas_id=NULL, ruang_id=NULL"); err != nil {
				t.Fatal(err)
			}
			if path == "intake" {
				svc := NewIntakeService(db)
				req := IntakeRequest{TenantID: 1, PesertaID: 10, NoID: "2026010", SessionID: sql.NullInt64{Int64: 7, Valid: true}, MapelID: sql.NullInt64{Int64: 1, Valid: true}, AttemptToken: "tok-intake-1", Validasi: "1_2026010_7", ScoreRaw: "0", MaxScoreRaw: "15", DetailXML: raw, SubmittedAt: time.Now().UTC()}
				if _, err := svc.RecordFinalSubmission(ctx, req); err != nil {
					t.Fatal(err)
				}
				batch, err := svc.ClaimBatch(ctx, 1)
				if err != nil || len(batch) != 1 {
					t.Fatalf("claim %d: %v", len(batch), err)
				}
				if err := svc.ProcessClaimedBatch(ctx, batch); err != nil {
					t.Fatal(err)
				}
			} else {
				job := &SubmissionJob{TenantID: 1, NoID: "2026010", AttemptToken: "tok-intake-1", Score: "0", MaxScore: "15", Validasi: "1_2026010_7", DetailXML: raw}
				if err := NewProcessor(db).Process(ctx, job); err != nil {
					t.Fatal(err)
				}
			}
			var room int
			if err := db.QueryRow("SELECT analysis_room_id FROM hasil_tes").Scan(&room); err != nil || room != 1 {
				t.Fatalf("missing attempt room: %v", err)
			}
			var status, answer, empty, xml string
			var class, pkg int
			if err := db.QueryRow(`SELECT hd.answer_state,hd.response_json,h.analysis_class_id,h.analysis_package_id,h.detail_xml FROM hasil_tes h JOIN hasil_tes_detail hd ON h.id=hd.hasil_tes_id WHERE hd.question_id='w'`).Scan(&status, &answer, &class, &pkg, &xml); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT answer_state FROM hasil_tes_detail WHERE question_id='m'`).Scan(&empty); err != nil {
				t.Fatal(err)
			}
			if status != "answered" || answer != `{"blanks":["","tiga"]}` || empty != "empty" || class != 1 || pkg != 11 || xml != raw {
				t.Fatalf("wrong evidence: %s %s %s %d %d raw retained=%v", status, answer, empty, class, pkg, xml == raw)
			}
		})
	}
}

func TestArchivedPlacementSurvivesReviewAndReplay(t *testing.T) {
	db := openMigratedIntakeDB(t, filepath.Join(t.TempDir(), "test.db"))
	defer db.Close()
	seedBasicIntakeFixture(t, db)
	ctx := t.Context()
	var req IntakeRequest
	if err := db.QueryRow(`SELECT p.tenant_id,p.id,p.no_id,c.session_id,c.mapel_id,c.attempt_token
		FROM peserta p JOIN cek_login c ON c.peserta_id=p.id AND c.tenant_id=p.tenant_id`).
		Scan(&req.TenantID, &req.PesertaID, &req.NoID, &req.SessionID, &req.MapelID, &req.AttemptToken); err != nil {
		t.Fatal(err)
	}
	req.ScoreRaw, req.MaxScoreRaw, req.DetailXML = "10", "30", testQuizXMLValidA
	req.Validasi, req.Quarantine, req.QuarantineReason, req.SubmittedAt = "fixture-review", true, "late", time.Now().UTC()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := archiveAndDeleteActiveCekLoginTx(ctx, tx, req.TenantID, req.PesertaID, req.AttemptToken, "closed_no_submission", 1, "fixture", req.SubmittedAt); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE peserta SET kelas_id=NULL,ruang_id=NULL"); err != nil {
		t.Fatal(err)
	}
	svc := NewIntakeService(db)
	receipt, err := svc.RecordFinalSubmission(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.DecideQuarantined(ctx, 1, receipt.ReceiptID, "approve", 1, "admin", "fixture"); err != nil {
		t.Fatal(err)
	}
	req.Quarantine = false
	if _, err = svc.RecordFinalSubmission(ctx, req); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if err := db.QueryRow(`SELECT count(*)=1 AND analysis_class_id=1 AND analysis_room_id=1 AND detail_xml=? AND skor=10 FROM hasil_tes`, req.DetailXML).Scan(&ok); err != nil || !ok {
		t.Fatalf("archive or replay changed result evidence: %v", err)
	}
}
