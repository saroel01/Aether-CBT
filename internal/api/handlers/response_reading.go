package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/blueprint"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/itemstats"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// answerRow is one stored answer.
type answerRow struct {
	person                 int // the student
	state, status, payload string
	awarded, max           float64
}

// firstTry returns what the first try earned. ok is false when that says nothing about the
// question: nobody graded it yet, the student never reached it, or everybody got the points.
func (r *responseItem) firstTry(a answerRow) (cell itemstats.Cell, ok bool) {
	if r.Correction == submission.CorrectionAll || a.max <= 0 {
		return cell, false
	}
	var evidence submission.ResponseEvidence
	if a.payload != "" && json.Unmarshal([]byte(a.payload), &evidence) != nil {
		return cell, false
	}
	switch {
	case evidence.Unreached:
		return cell, false
	case evidence.Tries > 0:
		// The first try was judged with the key of that day.
		if evidence.First == nil || r.Correction != "" {
			return cell, false
		}
		cell.Share = *evidence.First
		return cell, true
	case a.state == ispring.AnswerStateEmpty:
		return cell, true
	case a.state != ispring.AnswerStateAnswered || !slices.Contains([]string{"correct", "partial", "partially", "incorrect"}, a.status):
		return cell, false
	}
	cell.Share = min(1, max(0, a.awarded/a.max))
	if len(evidence.Choices) == 1 && r.QuestionType != "multipleResponseQuestion" {
		if at, known := r.choiceMap[ispring.NormalizeText(evidence.Choices[0])]; known {
			cell.Choice = at + 1
		}
	}
	return cell, true
}

// read leaves only the numbers where a class would mislead.
func (r *responseItem) read(t itemstats.Tally) *itemstats.Reading {
	out := t.Read()
	if out != nil && r.NoClass != "" {
		out.Band, out.Rough = "", false
	}
	return out
}

// readOverall adds what all classes together say about the questions: the figures of every
// edition of the same quiz, how well a question separates, and whether its label fits. It
// returns numbers only, so that a teacher sees nothing of a class that is not theirs. Exams
// that still run are left out.
func readOverall(ctx context.Context, tx *sql.Tx, tenantID int, items []*responseItem, shown map[int]*responseBank) error {
	if len(shown) == 0 {
		return nil
	}
	quizzes, ids := map[string]bool{}, []int{}
	for id, b := range shown {
		ids = append(ids, id)
		if b.quiz != "" {
			quizzes[b.quiz] = true
		}
	}
	names := make([]string, 0, len(quizzes))
	for q := range quizzes {
		names = append(names, q)
	}
	rawIDs, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	rawNames, err := json.Marshal(names)
	if err != nil {
		return err
	}
	const scope = ` WHERE h.status='submitted' AND h.tenant_id=? AND (es.id IS NULL OR ` + sessionOver + `) AND sp.id IN (
 SELECT value FROM json_each(?) UNION SELECT p.id FROM soal_package p JOIN json_each(?) q ON q.value=json_extract(NULLIF(p.grading_summary_json,''),'$.quiz') WHERE p.tenant_id=?)`
	args := []any{tenantID, string(rawIDs), string(rawNames), tenantID}
	banks, err := readBanks(ctx, tx, tenantID, scope, args)
	if err != nil {
		return err
	}
	// Questions of one quiz are compared with each other, in whatever edition they were given.
	type quizResults struct {
		matrix itemstats.Matrix
		at     map[string]int
		tally  []itemstats.Tally
		powers []*itemstats.Power
		taken  map[int][]bool // by student and question: only the first time counts
	}
	power := func(r *quizResults, at int) *itemstats.Power {
		if at >= len(r.powers) { // no question after it is compared
			return nil
		}
		return r.powers[at]
	}
	quizOf := func(id int, b *responseBank) any {
		if b.quiz != "" {
			return b.quiz
		}
		return id
	}
	all := map[any]*quizResults{}
	rows, err := tx.QueryContext(ctx, `SELECT h.id,h.peserta_id,sp.id,COALESCE(k.id,0)||':'||COALESCE(es.id,0),COALESCE(hd.question_id,''),COALESCE(hd.question_type,''),
 COALESCE(hd.answer_state,''),COALESCE(hd.status,''),COALESCE(hd.response_json,''),COALESCE(hd.awarded_points,0),COALESCE(hd.max_points,0)`+
		analysisJoins+` JOIN hasil_tes_detail hd ON hd.hasil_tes_id=h.id`+scope+` ORDER BY h.id LIMIT ?`, append(args, maxAnalysisRows+1)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var student int
	var group string
	var results *quizResults
	var cells []itemstats.Cell
	finish := func() {
		if results != nil && len(cells) > 0 {
			results.matrix.Add(group, cells)
		}
		results, cells = nil, nil
	}
	for count := 1; rows.Next(); count++ {
		if count > maxAnalysisRows {
			return errAnalysisLimit
		}
		var id, person, pkg int
		var part, question, kind string
		var a answerRow
		if err := rows.Scan(&id, &person, &pkg, &part, &question, &kind, &a.state, &a.status, &a.payload, &a.awarded, &a.max); err != nil {
			return err
		}
		if id != student {
			finish()
			student, group = id, part
		}
		b := banks[pkg]
		if b == nil {
			continue
		}
		item := b.items[question]
		if item == nil || item.QuestionType != kind {
			continue
		}
		if results == nil {
			key := quizOf(pkg, b)
			if results = all[key]; results == nil {
				results = &quizResults{at: map[string]int{}, taken: map[int][]bool{}}
				all[key] = results
			}
		}
		cell, ok := item.firstTry(a)
		if !ok {
			continue
		}
		at, known := results.at[item.identity]
		if !known {
			at = len(results.tally)
			results.at[item.identity] = at
			results.tally = append(results.tally, itemstats.Tally{})
		}
		taken := results.taken[person]
		if at < len(taken) && taken[at] {
			continue
		}
		if at >= len(taken) {
			taken = append(taken, make([]bool, max(at+1, len(b.items))-len(taken))...)
			results.taken[person] = taken
		}
		taken[at] = true
		cell.Question = at
		results.tally[at].Add(cell.Share)
		if item.apart {
			continue // its mean is that of chosen students and would skew the others
		}
		cells = append(cells, cell)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	finish()
	for _, r := range all {
		r.powers = r.matrix.Powers()
	}
	for _, item := range items {
		b := shown[item.PackageID]
		if b == nil || b.items[item.QuestionID] != item || item.NoClass == "given" {
			continue
		}
		r := all[quizOf(item.PackageID, b)]
		if r == nil {
			continue
		}
		at, known := r.at[item.identity]
		if !known {
			continue
		}
		tally := r.tally[at]
		item.Overall = item.read(tally)
		if item.NoClass == "" {
			decided := 0
			if item.Decision != nil {
				decided = item.Decision.Students
			}
			item.Suggestion = tally.Suggest(item.Difficulty, decided)
		}
		if p := power(r, at); p != nil && item.NoClass != "routed" {
			item.Power = p
			if p.Rival > 0 && p.Rival <= len(item.Choices) {
				item.Rival = item.Choices[p.Rival-1].Text
			}
			if p.Check {
				item.Suggestion = "" // with a wrong key, the figures say nothing about the question
			}
		}
	}
	return nil
}

// readPackageOverall reads the same figures for one package.
func readPackageOverall(ctx context.Context, tx *sql.Tx, tenantID, id int) (*responseBank, error) {
	banks, err := readBanks(ctx, tx, tenantID, ` WHERE h.status='submitted' AND h.tenant_id=? AND sp.id=?`, []any{tenantID, id})
	if err != nil || banks[id] == nil {
		return nil, errors.Join(err, errNoResults)
	}
	items := make([]*responseItem, 0, len(banks[id].items))
	for _, item := range banks[id].items {
		items = append(items, item)
	}
	return banks[id], readOverall(ctx, tx, tenantID, items, banks)
}

// decideLabel stores the answer to a suggestion: change the label, keep it, or take the last
// answer back. The figures are worked out again here; the page only says which one it showed.
func decideLabel(c *fiber.Ctx) error {
	tenant, actor, role := teachingActor(c)
	id, _ := c.ParamsInt("id")
	var in struct {
		Question string `json:"question_id"`
		Action   string `json:"action"` // change, keep or undo
		To       string `json:"to"`
	}
	dec := json.NewDecoder(bytes.NewReader(c.Body()))
	dec.DisallowUnknownFields()
	if id <= 0 || dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || !slices.Contains([]string{"change", "keep", "undo"}, in.Action) {
		return utils.ErrorResponse(c, 400, "Pilihan untuk label ini tidak dikenal.")
	}
	ctx := c.UserContext()
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return blueprintFailure(c, err)
	}
	defer tx.Rollback()
	d, err := readBlueprint(c, tx)
	if err != nil {
		return blueprintFailure(c, err)
	}
	owner, err := teachingBlueprintCheck(c, tx, id, true)
	if err != nil {
		return blueprintFailure(c, err)
	}
	at, known := d.byID[in.Question]
	if !known {
		return utils.ErrorResponse(c, 404, "Soal ini tidak ditemukan.")
	}
	q := &d.Questions[at]
	stale := func() error {
		return utils.ErrorResponse(c, 409, "Hasil atau label soal ini sudah berubah. Muat ulang halaman ini.")
	}
	if in.Action == "undo" {
		if q.Decision == nil {
			return stale()
		}
		if !q.Decision.Kept {
			q.Difficulty = q.Decision.From
		}
		q.Decision = nil
	} else {
		bank, err := readPackageOverall(ctx, tx, tenant, id)
		if errors.Is(err, errNoResults) || errors.Is(err, errAnalysisLimit) {
			return stale()
		}
		if err != nil {
			return blueprintFailure(c, err)
		}
		item := bank.items[in.Question]
		if item == nil || item.Suggestion == "" || item.Suggestion != in.To {
			return stale()
		}
		name, err := teachingActorName(ctx, tx, tenant, actor, role)
		if err != nil {
			return blueprintFailure(c, err)
		}
		q.Decision = &blueprint.Decision{Kept: in.Action == "keep", From: q.Difficulty, To: in.To, Students: item.Overall.Students, Share: item.Overall.Share,
			By: strings.TrimSpace(name), At: time.Now().UTC().Format(time.RFC3339)}
		if !q.Decision.Kept {
			q.Difficulty = in.To
		}
	}
	if err := d.store(c, tx, owner); errors.Is(err, errBlueprintChanged) {
		return stale()
	} else if err != nil {
		return blueprintFailure(c, err)
	}
	if err := tx.Commit(); err != nil {
		return blueprintFailure(c, err)
	}
	return utils.SuccessResponse(c, fiber.Map{"question_id": q.ID, "difficulty": q.Difficulty, "decision": q.Decision}, "Label tersimpan.")
}
