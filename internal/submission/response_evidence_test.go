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
