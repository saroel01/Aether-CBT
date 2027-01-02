package handlers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/irt"
	"github.com/saroel01/aether-cbt/internal/itemstats"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// Why a part has no IRT score.
const (
	irtReady           = "ready"
	irtFewParticipants = "few_participants"
	irtFewQuestions    = "few_questions"
)

type tryoutCalculation struct {
	SessionID    int       `json:"session_id"`
	State        string    `json:"state"`
	Participants int       `json:"participants"`
	Questions    int       `json:"questions"`
	At           time.Time `json:"calculated_at"`
	// Stale means that answers or keys changed after the calculation.
	Stale bool `json:"stale"`
}

// tryoutResults is what the committee decides about after a tryout.
type tryoutResults struct {
	Calculations []tryoutCalculation `json:"calculations"`
	ShownAt      *time.Time          `json:"shown_at,omitempty"`
	Review       bool                `json:"review"`  // students also see questions and keys
	Visible      bool                `json:"visible"` // shown, and no part is open again
	// Waiting counts students who still work or whose answers are being graded.
	Waiting int `json:"waiting"`
}

func irtState(participants, questions int) string {
	switch {
	case participants < irt.MinParticipants:
		return irtFewParticipants
	case questions < irt.MinQuestions:
		return irtFewQuestions
	}
	return irtReady
}

// latestResult limits the results h to the last one of every student.
const latestResult = `h.status='submitted' AND h.id=(SELECT max(x.id) FROM hasil_tes x WHERE x.tenant_id=h.tenant_id
 AND x.exam_session_id=h.exam_session_id AND x.peserta_id=h.peserta_id AND x.status='submitted')`

// answersBasis changes whenever the calculation of a part could turn out differently.
func answersBasis(ctx context.Context, q queryer, session int) (basis string, err error) {
	// The leading number changes with the way of calculating.
	err = q.QueryRowContext(ctx, `SELECT '2:'||count(DISTINCT h.id)||':'||COALESCE(max(h.id),0)||':'||count(d.id)||':'||COALESCE(sum(d.status='correct'),0)
 ||':'||COALESCE((SELECT max(c.id) FROM item_correction c JOIN exam_session s ON s.id=?1 JOIN exam e ON e.id=s.exam_id WHERE c.package_id=e.soal_package_id),0)
 FROM hasil_tes h LEFT JOIN hasil_tes_detail d ON d.hasil_tes_id=h.id AND d.question_type<>'essayQuestion'
 WHERE h.exam_session_id=?1 AND `+latestResult, session).Scan(&basis)
	return
}

func readTryoutResults(ctx context.Context, q queryer, t *tryoutItem) (tryoutResults, error) {
	out := tryoutResults{Calculations: []tryoutCalculation{}}
	var shown sql.NullTime
	if err := q.QueryRowContext(ctx, `SELECT shown_at,show_review FROM tryout WHERE id=?`, t.ID).Scan(&shown, &out.Review); err != nil {
		return out, err
	}
	if shown.Valid {
		out.ShownAt, out.Visible = &shown.Time, t.State == "over"
	}
	rows, err := q.QueryContext(ctx, `SELECT c.session_id,c.participants,c.questions,c.basis,c.calculated_at FROM tryout_calculation c
 JOIN exam_session s ON s.id=c.session_id AND s.deleted_at IS NULL WHERE c.tryout_id=? ORDER BY s.waktu_mulai,s.id`, t.ID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var bases []string
	for rows.Next() {
		var c tryoutCalculation
		var basis string
		if err := rows.Scan(&c.SessionID, &c.Participants, &c.Questions, &basis, &c.At); err != nil {
			return out, err
		}
		c.State = irtState(c.Participants, c.Questions)
		out.Calculations, bases = append(out.Calculations, c), append(bases, basis)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	rows.Close()
	for i := range out.Calculations {
		now, err := answersBasis(ctx, q, out.Calculations[i].SessionID)
		if err != nil {
			return out, err
		}
		out.Calculations[i].Stale = now != bases[i]
	}
	return out, nil
}

// current tells whether every part has an up-to-date calculation.
func (r *tryoutResults) current(t *tryoutItem) bool {
	return len(r.Calculations) == len(t.Parts) && !slices.ContainsFunc(r.Calculations, func(c tryoutCalculation) bool { return c.Stale })
}

type partAnswers struct {
	session           int
	basis             string
	students          []int
	questions         []string
	received, correct []int // per question
	bands             []string
	responses         []irt.Response
	bonus             map[string]bool // full points for everybody: says nothing about ability
}

// readPartAnswers reads who was fully right on what. A half right answer is not right, an
// essay is left out, and a question the student never received is simply not there.
func readPartAnswers(ctx context.Context, tx *sql.Tx, session int) (*partAnswers, error) {
	a := &partAnswers{session: session, bonus: map[string]bool{}}
	var err error
	if a.basis, err = answersBasis(ctx, tx, session); err != nil {
		return nil, err
	}
	var packageID sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT e.soal_package_id FROM exam_session s JOIN exam e ON e.id=s.exam_id WHERE s.id=?`, session).Scan(&packageID); err != nil {
		return nil, err
	}
	corrections, err := submission.ItemCorrections(ctx, tx, packageID.Int64)
	if err != nil {
		return nil, err
	}
	for id, c := range corrections {
		a.bonus[id] = c.Mode == submission.CorrectionAll
	}
	// The class of a question follows the same rules as in the analysis for teachers.
	var bank *responseBank
	if key, err := storedKey(ctx, tx, int(packageID.Int64)); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	} else if key != nil {
		bank = newResponseBank(int(packageID.Int64), "", *key)
	}
	tallies := []itemstats.Tally{}
	rows, err := tx.QueryContext(ctx, `SELECT h.peserta_id,d.question_id,d.status='correct',COALESCE(d.answer_state,''),COALESCE(d.status,''),COALESCE(d.response_json,''),COALESCE(d.awarded_points,0),d.max_points FROM hasil_tes h JOIN hasil_tes_detail d ON d.hasil_tes_id=h.id
 WHERE h.exam_session_id=? AND `+latestResult+` AND d.question_type<>'essayQuestion' AND COALESCE(d.max_points,0)>0 ORDER BY h.peserta_id,d.question_id`, session)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	at := map[string]int{}
	for rows.Next() {
		var student int
		var question string
		var right bool
		var answer answerRow
		if err := rows.Scan(&student, &question, &right, &answer.state, &answer.status, &answer.payload, &answer.awarded, &answer.max); err != nil {
			return nil, err
		}
		if n := len(a.students); n == 0 || a.students[n-1] != student {
			a.students = append(a.students, student)
		}
		i, known := at[question]
		if !known {
			i = len(a.questions)
			at[question] = i
			a.questions, a.received, a.correct = append(a.questions, question), append(a.received, 0), append(a.correct, 0)
			tallies = append(tallies, itemstats.Tally{})
		}
		a.received[i]++
		if right {
			a.correct[i]++
		}
		if bank != nil && bank.items[question] != nil {
			if cell, ok := bank.items[question].firstTry(answer); ok {
				tallies[i].Add(cell.Share)
			}
		}
		a.responses = append(a.responses, irt.Response{Person: len(a.students) - 1, Question: i, Right: right})
	}
	for i, question := range a.questions {
		band := ""
		if r := tallies[i].Read(); r != nil && r.Band != "" && !a.bonus[question] {
			if band = r.Band; bank.items[question].NoClass == "routed" {
				band = ""
			} else if bank.items[question].NoClass != "" {
				band = bank.items[question].NoClass
			}
		}
		a.bands = append(a.bands, band)
	}
	return a, rows.Err()
}

// scores returns nothing when too few answers would make a number that means nothing.
func (a *partAnswers) scores() (scores []int, usable int) {
	index := make([]int, len(a.questions))
	for i, id := range a.questions {
		index[i] = -1
		if !a.bonus[id] {
			index[i] = usable
			usable++
		}
	}
	if irtState(len(a.students), usable) != irtReady {
		return nil, usable
	}
	kept := make([]irt.Response, 0, len(a.responses))
	for _, r := range a.responses {
		if r.Question = index[r.Question]; r.Question >= 0 {
			kept = append(kept, r)
		}
	}
	return irt.Scores(irt.Fit(len(a.students), usable, kept).Abilities), usable
}

func (a *partAnswers) store(ctx context.Context, tx *sql.Tx, tryout int) error {
	scores, usable := a.scores()
	if _, err := tx.ExecContext(ctx, `DELETE FROM tryout_irt_score WHERE session_id=?`, a.session); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM tryout_question WHERE session_id=?`, a.session); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO tryout_calculation(session_id,tryout_id,basis,participants,questions) VALUES(?,?,?,?,?)
 ON CONFLICT(session_id) DO UPDATE SET basis=excluded.basis,participants=excluded.participants,questions=excluded.questions,calculated_at=CURRENT_TIMESTAMP`,
		a.session, tryout, a.basis, len(a.students), usable); err != nil {
		return err
	}
	for i, score := range scores {
		if _, err := tx.ExecContext(ctx, `INSERT INTO tryout_irt_score(session_id,peserta_id,score) VALUES(?,?,?)`, a.session, a.students[i], score); err != nil {
			return err
		}
	}
	for i, id := range a.questions {
		if _, err := tx.ExecContext(ctx, `INSERT INTO tryout_question(session_id,question_id,received,correct,band) VALUES(?,?,?,?,?)`, a.session, id, a.received[i], a.correct[i], a.bands[i]); err != nil {
			return err
		}
	}
	return nil
}

// tryoutFinished refuses while anybody could still change the answers.
func tryoutFinished(book *tryoutBook) error {
	if book.Tryout.State != "over" {
		return &quizRefusal{fiber.StatusConflict, "Tryout belum selesai. Tunggu sampai semua mapel ditutup."}
	}
	if n := book.Results.Waiting; n > 0 {
		return &quizRefusal{fiber.StatusConflict, fmt.Sprintf("Jawaban %d siswa masih diproses. Coba lagi sebentar.", n)}
	}
	if !slices.ContainsFunc(book.Tryout.Parts, func(p tryoutPart) bool { return p.Submitted > 0 }) {
		return &quizRefusal{fiber.StatusConflict, "Belum ada siswa yang mengumpulkan jawaban."}
	}
	return nil
}

func calculate(ctx context.Context, tx *sql.Tx, t *tryoutItem) error {
	for _, p := range t.Parts {
		answers, err := readPartAnswers(ctx, tx, p.SessionID)
		if err != nil {
			return err
		}
		if err := answers.store(ctx, tx, t.ID); err != nil {
			return err
		}
	}
	return nil
}

func calculateTryout(c *fiber.Ctx) error {
	id, _ := c.ParamsInt("id")
	tenant, _, _ := teachingActor(c)
	ctx := c.UserContext()
	book, err := readTryoutBook(ctx, tenant, 0, id)
	if err == nil {
		err = tryoutFinished(book)
	}
	if err == nil {
		err = changeTryout(ctx, tenant, id, func(tx *sql.Tx, t tryoutItem) error { return calculate(ctx, tx, &t) })
	}
	if err != nil {
		return tryoutError(c, err)
	}
	return utils.SuccessResponse(c, nil, "Skor IRT selesai dihitung.")
}

// showTryoutResults opens or closes the result page of the students.
func showTryoutResults(c *fiber.Ctx) error {
	id, _ := c.ParamsInt("id")
	var in struct {
		Shown  bool `json:"shown"`
		Review bool `json:"review"`
	}
	if c.BodyParser(&in) != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Pilihan tidak dapat dibaca.")
	}
	tenant, _, _ := teachingActor(c)
	ctx := c.UserContext()
	var err error
	if in.Shown {
		var book *tryoutBook
		if book, err = readTryoutBook(ctx, tenant, 0, id); err == nil {
			err = tryoutFinished(book)
		}
	}
	if err == nil {
		err = changeTryout(ctx, tenant, id, func(tx *sql.Tx, t tryoutItem) error {
			if !in.Shown {
				_, err := tx.ExecContext(ctx, `UPDATE tryout SET shown_at=NULL,updated_at=CURRENT_TIMESTAMP WHERE id=?`, id)
				return err
			}
			results, err := readTryoutResults(ctx, tx, &t)
			if err != nil {
				return err
			}
			if !results.current(&t) {
				if err := calculate(ctx, tx, &t); err != nil {
					return err
				}
			}
			_, err = tx.ExecContext(ctx, `UPDATE tryout SET shown_at=COALESCE(shown_at,CURRENT_TIMESTAMP),show_review=?,updated_at=CURRENT_TIMESTAMP WHERE id=?`, in.Review, id)
			return err
		})
	}
	if err != nil {
		return tryoutError(c, err)
	}
	return utils.SuccessResponse(c, nil, "Tampilan hasil disimpan.")
}

// addResults completes a book with the IRT scores.
func (b *tryoutBook) addResults(ctx context.Context) error {
	var err error
	if b.Results, err = readTryoutResults(ctx, db.DB, &b.Tryout); err != nil {
		return err
	}
	rows, err := db.DB.QueryContext(ctx, `SELECT i.session_id,i.peserta_id,i.score FROM tryout_irt_score i JOIN tryout_calculation c ON c.session_id=i.session_id WHERE c.tryout_id=?`, b.Tryout.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	scores := map[[2]int]int{}
	for rows.Next() {
		var session, student, score int
		if err := rows.Scan(&session, &student, &score); err != nil {
			return err
		}
		scores[[2]int{session, student}] = score
	}
	for i := range b.Students {
		s := &b.Students[i]
		busy := false
		for j := range s.Scores {
			busy = busy || s.Scores[j].State == "working" || s.Scores[j].State == "grading"
			if score, ok := scores[[2]int{s.Scores[j].SessionID, s.ID}]; ok {
				s.Scores[j].IRT = &score
			}
		}
		if busy {
			b.Results.Waiting++
		}
		s.IRT = averageIRT(s.Scores)
	}
	return rows.Err()
}

// averageIRT is the mean over the parts, only when the student has a score in each of them.
func averageIRT(scores []tryoutScore) *int {
	sum := 0
	for _, s := range scores {
		if s.IRT == nil {
			return nil
		}
		sum += *s.IRT
	}
	if len(scores) == 0 {
		return nil
	}
	average := (2*sum + len(scores)) / (2 * len(scores))
	return &average
}
