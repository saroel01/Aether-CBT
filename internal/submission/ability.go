package submission

import (
	"context"
	"database/sql"

	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/soal"
)

type rowsQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// AbilityOf says how far a student got in a test of ability, from the questions of a result as
// they are scored now. It is never stored: corrections of the key count by themselves. Nil for
// any other exam.
func AbilityOf(ctx context.Context, q rowsQuerier, key *ispring.AnswerKey, resultID int64, detail string) (*quiz.AbilityResult, error) {
	how := soal.ReadAbility(detail)
	if how == nil || key == nil || key.Ability == nil {
		return nil, nil
	}
	rows, err := q.QueryContext(ctx, `SELECT question_id,COALESCE(status,''),COALESCE(answer_state,'') FROM hasil_tes_detail WHERE hasil_tes_id=? ORDER BY id`, resultID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	marks := []quiz.Mark{}
	for rows.Next() {
		var id, status, state string
		if err := rows.Scan(&id, &status, &state); err != nil {
			return nil, err
		}
		marks = append(marks, AbilityMark(id, status, state))
	}
	return key.Outcome(marks, how), rows.Err()
}

// AbilityMark is what one scored question says in a test of ability.
func AbilityMark(id, status, state string) quiz.Mark {
	return quiz.Mark{ID: id, Right: status == "correct", Blank: status != "correct" && state == ispring.AnswerStateEmpty}
}
