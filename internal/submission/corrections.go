package submission

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/saroel01/aether-cbt/internal/ispring"
)

// Item correction modes. The latest version per question applies.
const (
	CorrectionKey  = "key"  // grade again with another correct answer
	CorrectionAll  = "all"  // full points for every student who received the question
	CorrectionNone = "none" // withdraw the correction
)

// ItemCorrection changes how one question of a package is scored after the exam.
type ItemCorrection struct {
	QuestionID string
	Mode       string
	Correct    []string
}

// ErrCorrectionEvidence means that an answer was recorded without its chosen options, so
// another key cannot be applied to it.
var ErrCorrectionEvidence = errors.New("answer has no recorded choice")

// CanCorrectKey reports whether another key can be applied to a question by the server.
func CanCorrectKey(q ispring.KeyQuestion) bool {
	switch q.Type {
	case ispring.KeyTypeMultipleChoice, ispring.KeyTypeTrueFalse, ispring.KeyTypeMultipleResponse:
		return q.Gradable
	}
	return false
}

// ItemCorrections returns the corrections in force for a package, by question ID.
func ItemCorrections(ctx context.Context, tx *sql.Tx, packageID int64) (map[string]ItemCorrection, error) {
	rows, err := tx.QueryContext(ctx, `SELECT question_id,mode,correct FROM item_correction c WHERE package_id=?
 AND version=(SELECT max(version) FROM item_correction x WHERE x.package_id=c.package_id AND x.question_id=c.question_id)`, packageID)
	if err != nil {
		return nil, fmt.Errorf("read item corrections: %w", err)
	}
	defer rows.Close()
	out := map[string]ItemCorrection{}
	for rows.Next() {
		var c ItemCorrection
		var raw string
		if err := rows.Scan(&c.QuestionID, &c.Mode, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &c.Correct); err != nil {
			return nil, err
		}
		if c.Mode != CorrectionNone {
			out[c.QuestionID] = c
		}
	}
	return out, rows.Err()
}

// ApplyItemCorrections brings one stored result in line with the corrections of its
// package. It always starts from the answer as first graded, so applying it twice or
// withdrawing a correction is safe. It returns the change in the total score.
func ApplyItemCorrections(ctx context.Context, tx *sql.Tx, resultID int64) (float64, error) {
	var packageID sql.NullInt64
	var before, maxScore float64
	if err := tx.QueryRowContext(ctx, `SELECT analysis_package_id,COALESCE(skor,0),COALESCE(skor_maks,0) FROM hasil_tes WHERE id=?`, resultID).
		Scan(&packageID, &before, &maxScore); err != nil {
		return 0, fmt.Errorf("read result: %w", err)
	}
	if !packageID.Valid {
		return 0, nil
	}
	corrections, err := ItemCorrections(ctx, tx, packageID.Int64)
	if err != nil {
		return 0, err
	}
	type detail struct {
		id                      int64
		question, state, status string
		response, correct       string
		points, max             float64
		saved                   bool
	}
	rows, err := tx.QueryContext(ctx, `SELECT d.id,COALESCE(d.question_id,''),COALESCE(d.answer_state,'unknown'),COALESCE(d.response_json,''),COALESCE(d.max_points,0),
 COALESCE(b.points,d.awarded_points,0),COALESCE(b.status,d.status,''),COALESCE(b.correct_answer,d.correct_answer,''),b.detail_id IS NOT NULL
 FROM hasil_tes_detail d LEFT JOIN item_correction_detail b ON b.detail_id=d.id
 WHERE d.hasil_tes_id=? AND d.question_type<>'essayQuestion' ORDER BY d.id`, resultID)
	if err != nil {
		return 0, fmt.Errorf("read answers: %w", err)
	}
	var details []detail
	for rows.Next() {
		var d detail
		if err := rows.Scan(&d.id, &d.question, &d.state, &d.response, &d.max, &d.points, &d.status, &d.correct, &d.saved); err != nil {
			rows.Close()
			return 0, err
		}
		if _, ok := corrections[d.question]; ok || d.saved {
			details = append(details, d)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return 0, err
	}
	if len(details) == 0 {
		return 0, nil
	}
	var key map[string]ispring.KeyQuestion
	for _, d := range details {
		points, status, correct := d.points, d.status, d.correct
		switch c := corrections[d.question]; c.Mode {
		case CorrectionAll:
			points, status = d.max, "correct"
		case CorrectionKey:
			if key == nil {
				if key, err = resultKey(ctx, tx, resultID); err != nil {
					return 0, err
				}
			}
			kq, ok := key[d.question]
			if !ok || !CanCorrectKey(kq) {
				return 0, ErrCorrectionEvidence
			}
			kq.Correct = c.Correct
			switch d.state {
			case ispring.AnswerStateAnswered:
				var evidence ResponseEvidence
				if json.Unmarshal([]byte(d.response), &evidence) != nil || len(evidence.Choices) == 0 {
					return 0, ErrCorrectionEvidence
				}
				points, status, correct = ispring.GradeWithKey(kq, ispring.Question{UserChoices: evidence.Choices, Tries: evidence.Tries})
			case ispring.AnswerStateEmpty:
				correct = strings.Join(c.Correct, "; ")
			default:
				return 0, ErrCorrectionEvidence
			}
		}
		if !d.saved {
			// The first correction of this result keeps the score as it was. Essay grading
			// has its own starting score, which stays the reference when it exists.
			automatic, err := AutomaticTotal(ctx, tx, resultID, before)
			if err != nil {
				return 0, err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO item_correction_result(result_id,base_score)
 VALUES(?1,COALESCE((SELECT automatic_score FROM essay_grade_result_baseline WHERE result_id=?1),?2)) ON CONFLICT(result_id) DO NOTHING`, resultID, automatic); err != nil {
				return 0, fmt.Errorf("keep original score: %w", err)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO item_correction_detail(detail_id,result_id,points,status,correct_answer) VALUES(?,?,?,?,?)`,
				d.id, resultID, d.points, d.status, d.correct); err != nil {
				return 0, fmt.Errorf("keep original answer: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE hasil_tes_detail SET awarded_points=?,status=?,correct_answer=? WHERE id=?`, points, status, correct, d.id); err != nil {
			return 0, fmt.Errorf("correct answer: %w", err)
		}
	}
	var after float64
	if err := tx.QueryRowContext(ctx, `SELECT r.base_score+COALESCE((SELECT sum(d.awarded_points-b.points) FROM essay_grade_baseline b
 JOIN hasil_tes_detail d ON d.id=b.detail_id WHERE b.result_id=r.result_id),0) FROM item_correction_result r WHERE r.result_id=?`, resultID).Scan(&after); err != nil {
		return 0, fmt.Errorf("read original score: %w", err)
	}
	change, err := ItemCorrectionPoints(ctx, tx, resultID)
	if err != nil {
		return 0, err
	}
	after = ClampScore(after+change, maxScore)
	if _, err := tx.ExecContext(ctx, `UPDATE hasil_tes SET skor=?,updated_at=CURRENT_TIMESTAMP WHERE id=?`, after, resultID); err != nil {
		return 0, fmt.Errorf("correct score: %w", err)
	}
	return after - before, nil
}

// ItemCorrectionPoints is what the corrections add to a result's original score.
func ItemCorrectionPoints(ctx context.Context, tx *sql.Tx, resultID int64) (float64, error) {
	var points float64
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(sum(d.awarded_points-b.points),0) FROM item_correction_detail b
 JOIN hasil_tes_detail d ON d.id=b.detail_id WHERE b.result_id=?`, resultID).Scan(&points)
	return points, err
}

// AutomaticTotal is the score of a result as first graded, before an essay or a correction
// changed it. Wrong answers can cost more than the right ones earned. The result then shows 0,
// but what is added later starts from the real total.
func AutomaticTotal(ctx context.Context, tx *sql.Tx, resultID int64, score float64) (float64, error) {
	if score > 0 {
		return score, nil
	}
	var total float64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(sum(awarded_points),0) FROM hasil_tes_detail WHERE hasil_tes_id=?`, resultID).Scan(&total); err != nil {
		return 0, fmt.Errorf("sum points: %w", err)
	}
	return math.Min(score, math.Round(total*100)/100), nil
}

// ClampScore keeps a corrected score within the exam's range and drops binary rounding noise.
func ClampScore(score, max float64) float64 {
	return math.Min(max, math.Max(0, math.Round(score*1e9)/1e9))
}

// resultKey reads the key a result was graded with. A changed key proves nothing.
func resultKey(ctx context.Context, tx *sql.Tx, resultID int64) (map[string]ispring.KeyQuestion, error) {
	var raw, hash string
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(p.answer_key,''),COALESCE(h.analysis_key_hash,'') FROM hasil_tes h
 JOIN soal_package p ON p.id=h.analysis_package_id AND p.tenant_id=h.tenant_id WHERE h.id=?`, resultID).Scan(&raw, &hash); err != nil {
		return nil, err
	}
	key, err := ispring.ReadKey(raw)
	if err != nil || key == nil || hash == "" || hash != PayloadHash(raw) {
		return nil, ErrCorrectionEvidence
	}
	out := make(map[string]ispring.KeyQuestion, len(key.Questions))
	for _, q := range key.Questions {
		out[q.ID] = q
	}
	return out, nil
}

// CorrectNewResult applies corrections made before this result arrived, such as a makeup
// exam taken after the class. Missing evidence never costs a student the submission.
func CorrectNewResult(ctx context.Context, tx *sql.Tx, resultID int64) error {
	if _, err := tx.ExecContext(ctx, "SAVEPOINT item_correction"); err != nil {
		return err
	}
	_, err := ApplyItemCorrections(ctx, tx, resultID)
	if errors.Is(err, ErrCorrectionEvidence) {
		if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT item_correction"); err != nil {
			return err
		}
		err = nil
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "RELEASE SAVEPOINT item_correction")
	return err
}
