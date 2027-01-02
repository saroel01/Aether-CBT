package submission

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/saroel01/aether-cbt/internal/ispring"
)

type analysisSnapshot struct {
	packageID       sql.NullInt64
	classID, roomID sql.NullInt64
	keyHash         string
}

// ResponseEvidence is the structured student response only. Never include correct
// answers here or split the old display string: an option can contain semicolons.
type ResponseEvidence struct {
	Choices []string    `json:"choices,omitempty"`
	Pairs   [][2]string `json:"pairs,omitempty"`
	Order   []string    `json:"order,omitempty"`
	Blanks  []string    `json:"blanks,omitempty"`
	Tries   int         `json:"tries,omitempty"` // after the first
	// See soal.DetailQuestion.
	First     *float64 `json:"first,omitempty"`
	Unreached bool     `json:"unreached,omitempty"`
}

// replaceDetails is shared by durable intake and the legacy queue worker.
// Snapshot and answers are in the same transaction as the unmodified final score.
func replaceDetails(ctx context.Context, tx *sql.Tx, resultID int, snapshot analysisSnapshot, originalCount int, questions []ispring.Question) error {
	// A duplicate or filtered-out item means the report isn't a reliable draw list.
	if originalCount != len(questions) {
		snapshot.keyHash = ""
	}
	if _, err := tx.ExecContext(ctx, `UPDATE hasil_tes SET analysis_package_id=?,analysis_key_hash=?,
 analysis_class_id=?,analysis_room_id=?
 WHERE id=?`, snapshot.packageID, snapshot.keyHash, snapshot.classID, snapshot.roomID, resultID); err != nil {
		return fmt.Errorf("capture result provenance: %w", err)
	}
	for _, q := range []string{"DELETE FROM item_correction_detail WHERE result_id=?", "DELETE FROM item_correction_result WHERE result_id=?"} {
		if _, err := tx.ExecContext(ctx, q, resultID); err != nil {
			return fmt.Errorf("reset item corrections: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM hasil_tes_detail WHERE hasil_tes_id = ?", resultID); err != nil {
		return fmt.Errorf("delete hasil_tes_detail: %w", err)
	}
	for _, q := range questions {
		row, err := CanonicalDetail(q)
		if err != nil {
			return err
		}
		if err = row.Insert(ctx, tx, int64(resultID)); err != nil {
			return err
		}
	}
	return CorrectNewResult(ctx, tx, int64(resultID))
}

// DetailRow is the exact stored projection of a graded item. Offline returns
// compare this same projection with the original records before copying them.
type DetailRow struct {
	ID, Text, Type, Status string
	Points, Max            float64
	Answer, Correct, State string
	Response               sql.NullString
}

func CanonicalDetail(q ispring.Question) (DetailRow, error) {
	row := DetailRow{ID: q.ID, Text: q.Text, Type: q.Type, Status: q.Status, Points: q.AwardedPoints, Max: q.MaxPoints, Answer: q.UserAnswer, Correct: q.CorrectAnswer, State: q.AnswerState}
	if row.Text == "" {
		row.Text = "Teks soal tidak tersedia"
	}
	if row.State == "" {
		row.State = ispring.AnswerStateUnknown
	}
	if row.State == ispring.AnswerStateAnswered || q.Unreached || q.First != nil {
		raw, err := json.Marshal(ResponseEvidence{Choices: q.UserChoices, Pairs: q.UserPairs, Order: q.UserOrder, Blanks: q.UserBlanks, Tries: q.Tries, First: q.First, Unreached: q.Unreached})
		if err != nil {
			return DetailRow{}, fmt.Errorf("encode response: %w", err)
		}
		if len(raw) > 2 {
			row.Response = sql.NullString{String: string(raw), Valid: true}
		}
	}
	return row, nil
}

func (r DetailRow) Insert(ctx context.Context, tx *sql.Tx, resultID int64) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO hasil_tes_detail (
   hasil_tes_id,question_id,question_text,question_type,status,awarded_points,max_points,
   user_answer,correct_answer,answer_state,response_json
 ) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		resultID, r.ID, r.Text, r.Type, r.Status, r.Points, r.Max, r.Answer, r.Correct, r.State, r.Response); err != nil {
		return fmt.Errorf("insert hasil_tes_detail (question_id=%s): %w", r.ID, err)
	}
	return nil
}
