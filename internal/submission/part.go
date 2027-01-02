package submission

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/soal"
)

// ClosePart hands in Part 1 of a test of ability and decides which set follows. That happens
// once: whoever asks again, from this device or another, finds the same decision, so the page
// only has to ask for its questions afterwards. The answers are kept as they are now.
func (s *IntakeService) ClosePart(ctx context.Context, attemptToken string, doc *soal.Document, c AnswerCopy, now time.Time) error {
	if attemptToken == "" {
		return ErrAttemptNotFound
	}
	if _, err := findCopyOwner(ctx, s.db, attemptToken, now); err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("close part: %w", err)
	}
	defer tx.Rollback()
	owner, err := findCopyOwner(ctx, tx, attemptToken, now)
	if err != nil {
		return err
	}
	var held int
	var session sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(locked,0)+COALESCE(transfer_pending,0),session_id FROM cek_login WHERE id=?`, owner.loginID).Scan(&held, &session); err != nil {
		return fmt.Errorf("close part: %w", err)
	}
	if held > 0 {
		return ErrAttemptHeld
	}
	paper, _, err := readPaper(ctx, tx, owner.key)
	if err != nil {
		return err
	}
	switch paper.Part() {
	case 0:
		return ErrPart
	case 2:
		return nil
	}
	// With the time over there is no second part to go to: the page hands in what it has.
	if err := CheckOver(ctx, tx, owner.tenantID, attemptToken, now); err != nil {
		return err
	}
	key, snapshot, err := loadAnswerKey(ctx, tx, owner.tenantID, session)
	if err != nil {
		return err
	}
	if key == nil || key.Ability == nil || len(key.Ability.Sets) == 0 {
		return errors.New("close part: the key does not say what follows")
	}
	// A page that is behind must not decide with older answers than the server already has.
	if saved, err := readCopy(ctx, tx, owner.key); err != nil && !errors.Is(err, ErrNoCopy) {
		return err
	} else if err == nil && saved.Epoch == owner.epoch && saved.Rev >= c.Rev && !reflect.DeepEqual(saved.Answers, paper.Settled(c.Answers)) {
		return ErrPart
	}
	right, err := rightAnswers(ctx, tx, doc, paper, c.Answers, key, snapshot.packageID)
	if err != nil {
		return err
	}
	paper.Close(key.Ability.Route(right), c.Answers)
	sheet, err := json.Marshal(paper)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE exam_paper SET paper=? WHERE attempt_id=?`, string(sheet), owner.key); err != nil {
		return fmt.Errorf("close part: %w", err)
	}
	// The copy of the old part must not come back to the student, so the new one is made here.
	unsure := make([]bool, len(paper.Items))
	copy(unsure, c.Unsure)
	answers, err := json.Marshal(paper.Settled(nil))
	if err != nil {
		return err
	}
	marks, err := json.Marshal(unsure)
	if err != nil {
		return err
	}
	var rev int64
	var raw string
	plays := map[string]Played{}
	err = tx.QueryRowContext(ctx, `SELECT rev,plays FROM exam_answer_copy WHERE attempt_id=?`, owner.key).Scan(&rev, &raw)
	if err == nil {
		err = json.Unmarshal([]byte(raw), &plays)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("close part: %w", err)
	}
	merged, err := json.Marshal(mergePlays(plays, c.Plays))
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO exam_answer_copy(attempt_id,tenant_id,peserta_id,epoch,rev,answers,unsure,position,answered,saved_at,plays)
 VALUES(?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(attempt_id) DO UPDATE SET epoch=excluded.epoch,rev=excluded.rev,answers=excluded.answers,unsure=excluded.unsure,
  position=excluded.position,answered=excluded.answered,saved_at=excluded.saved_at,plays=excluded.plays`,
		owner.key, owner.tenantID, owner.student, owner.epoch, max(rev, c.Rev)+1, string(answers), string(marks), paper.Stage.First, c.Answered, now.UTC(), string(merged)); err != nil {
		return fmt.Errorf("close part: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE cek_login SET answered_count=?,total_questions=?,last_activity=CURRENT_TIMESTAMP WHERE id=?`, c.Answered, paper.Count(doc), owner.loginID); err != nil {
		return fmt.Errorf("close part: %w", err)
	}
	return tx.Commit()
}

// rightAnswers counts the questions of a paper that are wholly right, with the corrections of
// the key that are in force.
func rightAnswers(ctx context.Context, tx *sql.Tx, doc *soal.Document, paper *soal.Paper, answers []soal.Answer, key *ispring.AnswerKey, packageID sql.NullInt64) (int, error) {
	detail, _, err := soal.Compose(doc, paper, answers)
	if err != nil {
		return 0, err
	}
	report, err := ispring.ParseDetailedResults(detail)
	if err != nil {
		return 0, err
	}
	corrections, err := ItemCorrections(ctx, tx, packageID.Int64)
	if err != nil {
		return 0, err
	}
	right := 0
	for _, q := range ispring.Grade(key, report).Questions {
		if c, ok := corrections[q.ID]; ok {
			kq, known := key.Question(q.ID)
			switch {
			case c.Mode == CorrectionAll:
				q.Status = "correct"
			case c.Mode == CorrectionKey && known && q.AnswerState == ispring.AnswerStateAnswered:
				kq.Correct = c.Correct
				_, q.Status, _ = ispring.GradeWithKey(kq, ispring.Question{UserChoices: q.UserChoices, Tries: q.Tries})
			}
		}
		if q.Status == "correct" && q.MaxPoints > 0 {
			right++
		}
	}
	return right, nil
}
