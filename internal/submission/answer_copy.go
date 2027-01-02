package submission

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"time"

	"github.com/saroel01/aether-cbt/internal/soal"
)

// ServerCopyReason marks saved answers that a supervisor hands in, or that wait for a
// decision because the exam of the student was ended without answers.
const ServerCopyReason = "answers saved on the server"

// LaterAnswersReason marks what a device sends after its saved answers were handed in. The
// server cannot tell when they were written, so a person decides whether they count instead.
const LaterAnswersReason = "sent after the saved answers were handed in"

// collectedAuto marks a submission made from the saved answers when the time was over.
const collectedAuto = "auto"

// collectedTime marks one that the screen of the student made because the time was over.
const collectedTime = "time"

// fromCopy tells whether the submission s was made from saved answers.
const fromCopy = `(collected='` + collectedAuto + `' OR (quarantine_reason='` + ServerCopyReason + `' AND status='approved'))`

// ErrNoCopy means that the server holds no answers of an attempt.
var ErrNoCopy = errors.New("submission: no answers saved for this attempt")

// ErrCopyMoved means that the student changed an answer after the copy was read.
var ErrCopyMoved = errors.New("submission: newer answers were saved meanwhile")

// ErrReviewWaiting means that the device handed in after all and that a person has yet to
// decide about it.
var ErrReviewWaiting = errors.New("submission: a submission of this attempt awaits review")

// AnswerCopy is the state of the answer sheet on the student's device.
type AnswerCopy struct {
	Epoch    int           `json:"epoch"`
	Rev      int64         `json:"rev"`
	Answers  []soal.Answer `json:"answers"`
	Unsure   []bool        `json:"unsure"`
	Index    int           `json:"index"`
	Answered int           `json:"answered"`
	Total    int           `json:"total,omitempty"`
	SavedAt  time.Time     `json:"saved_at"`
	// Plays counts the recordings that may be played a limited number of times.
	Plays map[string]Played `json:"plays,omitempty"`
	// Part is the part of a test in two parts that the page shows, otherwise 0.
	Part int `json:"part,omitempty"`
}

// Played is how often a recording was started, and where it stands in seconds. 0 is not running.
type Played struct {
	Times int     `json:"times"`
	At    float64 `json:"at"`
}

// mergePlays keeps the higher count of every recording: a play is never given back. With the
// same count the newer state holds.
func mergePlays(held, sent map[string]Played) map[string]Played {
	out := make(map[string]Played, len(held)+len(sent))
	maps.Copy(out, held)
	for key, p := range sent {
		if p.Times >= out[key].Times {
			out[key] = p
		}
	}
	return out
}

// copyKey is the attempt behind a copy. Attempts from before attempt IDs go by their token.
const copyKey = `COALESCE(NULLIF(cl.attempt_id,''),cl.attempt_token)`

type copyOwner struct {
	key               string
	loginID           int64
	tenantID, student int
	epoch             int
}

func findCopyOwner(ctx context.Context, q rowQuerier, token string, at time.Time) (copyOwner, error) {
	var o copyOwner
	err := q.QueryRowContext(ctx, `SELECT `+copyKey+`,cl.id,cl.tenant_id,cl.peserta_id,COALESCE(cl.lease_epoch,1) FROM cek_login cl
 WHERE cl.attempt_token=? AND COALESCE(cl.attempt_status,'active') IN ('','active')`, token).
		Scan(&o.key, &o.loginID, &o.tenantID, &o.student, &o.epoch)
	if errors.Is(err, sql.ErrNoRows) {
		return o, ErrAttemptNotFound
	}
	if err != nil {
		return o, fmt.Errorf("find attempt: %w", err)
	}
	return o, CheckGrace(ctx, q, o.tenantID, token, at)
}

// SaveCopy keeps the newest answers of a running attempt and returns the revision the server
// holds afterwards. Only the device that holds the attempt may save: a transfer gives out a
// new token. A copy that arrives late never replaces a newer one.
func (s *IntakeService) SaveCopy(ctx context.Context, attemptToken string, c AnswerCopy, now time.Time) (int64, error) {
	if attemptToken == "" {
		return 0, ErrAttemptNotFound
	}
	unsure, err := json.Marshal(c.Unsure)
	if err != nil {
		return 0, err
	}
	// Refuse strangers before asking for the one writer SQLite has.
	if _, err := findCopyOwner(ctx, s.db, attemptToken, now); err != nil {
		return 0, err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("save answers: %w", err)
	}
	defer tx.Rollback()
	owner, err := findCopyOwner(ctx, tx, attemptToken, now)
	if err != nil {
		return 0, err
	}
	paper, err := inPart(ctx, tx, owner.key, c.Part)
	if err != nil {
		return 0, err
	}
	if paper != nil {
		if paper.Steps != nil { // given question by question: only its steps say what was answered
			return 0, ErrAttemptNotFound
		}
		c.Answers = paper.Settled(c.Answers)
	}
	answers, err := json.Marshal(c.Answers)
	if err != nil {
		return 0, err
	}
	var held string
	if err := tx.QueryRowContext(ctx, `SELECT plays FROM exam_answer_copy WHERE attempt_id=?`, owner.key).Scan(&held); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("read plays: %w", err)
	}
	before := map[string]Played{}
	if held != "" {
		if err := json.Unmarshal([]byte(held), &before); err != nil {
			return 0, fmt.Errorf("read plays: %w", err)
		}
	}
	plays, err := json.Marshal(mergePlays(before, c.Plays))
	if err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO exam_answer_copy(attempt_id,tenant_id,peserta_id,epoch,rev,answers,unsure,position,answered,saved_at,plays)
 VALUES(?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(attempt_id) DO UPDATE SET epoch=excluded.epoch,rev=excluded.rev,answers=excluded.answers,unsure=excluded.unsure,
  position=excluded.position,answered=excluded.answered,saved_at=excluded.saved_at,plays=excluded.plays
 WHERE excluded.epoch>epoch OR (excluded.epoch=epoch AND excluded.rev>rev)`,
		owner.key, owner.tenantID, owner.student, owner.epoch, c.Rev, string(answers), string(unsure), c.Index, c.Answered, now.UTC(), string(plays))
	if err != nil {
		return 0, fmt.Errorf("save answers: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var held int64
		err := tx.QueryRowContext(ctx, `SELECT rev FROM exam_answer_copy WHERE attempt_id=?`, owner.key).Scan(&held)
		return held, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE cek_login SET answered_count=?,total_questions=?,last_activity=CURRENT_TIMESTAMP WHERE id=?`,
		c.Answered, c.Total, owner.loginID); err != nil {
		return 0, fmt.Errorf("save progress: %w", err)
	}
	return c.Rev, tx.Commit()
}

// ReadCopy returns the answers the server holds of an attempt.
func ReadCopy(ctx context.Context, database *sql.DB, attemptID string) (*AnswerCopy, error) {
	return readCopy(ctx, database, attemptID)
}

func readCopy(ctx context.Context, database rowQuerier, attemptID string) (*AnswerCopy, error) {
	var c AnswerCopy
	var answers, unsure, plays string
	err := database.QueryRowContext(ctx, `SELECT epoch,rev,answers,unsure,position,answered,saved_at,plays FROM exam_answer_copy WHERE attempt_id=?`, attemptID).
		Scan(&c.Epoch, &c.Rev, &answers, &unsure, &c.Index, &c.Answered, &c.SavedAt, &plays)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoCopy
	}
	if err != nil {
		return nil, fmt.Errorf("read saved answers: %w", err)
	}
	if err := errors.Join(json.Unmarshal([]byte(answers), &c.Answers), json.Unmarshal([]byte(unsure), &c.Unsure), json.Unmarshal([]byte(plays), &c.Plays)); err != nil {
		return nil, fmt.Errorf("read saved answers: %w", err)
	}
	return &c, nil
}

// UnsentCopy is an open attempt whose device has not handed in, with the answers it saved.
type UnsentCopy struct {
	AttemptToken string
	Copy         *AnswerCopy
}

// CopyByToken returns the saved answers of an attempt that is open.
func CopyByToken(ctx context.Context, database *sql.DB, attemptToken string) (*AnswerCopy, error) {
	var key string
	err := database.QueryRowContext(ctx, `SELECT `+copyKey+` FROM cek_login cl WHERE cl.attempt_token=?`, attemptToken).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAttemptNotFound
	}
	if err != nil {
		return nil, err
	}
	return ReadCopy(ctx, database, key)
}

// OpenCopy returns the saved answers of a student's open attempt.
func OpenCopy(ctx context.Context, database *sql.DB, tenantID, pesertaID, sessionID int) (*UnsentCopy, error) {
	var out UnsentCopy
	var key string
	err := database.QueryRowContext(ctx, `SELECT `+copyKey+`,cl.attempt_token FROM cek_login cl
 WHERE cl.tenant_id=? AND cl.peserta_id=? AND cl.session_id=?`, tenantID, pesertaID, sessionID).Scan(&key, &out.AttemptToken)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoCopy
	}
	if err != nil {
		return nil, err
	}
	if out.Copy, err = ReadCopy(ctx, database, key); err != nil {
		return nil, err
	}
	if out.Copy.Answered == 0 {
		return nil, ErrNoCopy
	}
	return &out, nil
}

// ExpiredCopy returns the saved answers of one attempt if its time and grace are over.
func ExpiredCopy(ctx context.Context, database *sql.DB, attemptToken string, now time.Time) (*UnsentCopy, error) {
	owner, err := findCopyOwner(ctx, database, attemptToken, now)
	if !errors.Is(err, ErrGraceExceeded) {
		return nil, errors.Join(ErrNoCopy, err)
	}
	saved, err := ReadCopy(ctx, database, owner.key)
	if err != nil {
		return nil, err
	}
	if saved.Answered == 0 {
		return nil, ErrNoCopy
	}
	return &UnsentCopy{AttemptToken: attemptToken, Copy: saved}, nil
}

// ExpiredCopies lists open attempts whose time and grace are over, that have saved answers
// and of which nothing counts yet. A late submission of the device that waits for a decision
// does not hold them up: until somebody decides, the answers from before the end count.
func ExpiredCopies(ctx context.Context, database *sql.DB, now time.Time) ([]UnsentCopy, error) {
	rows, err := database.QueryContext(ctx, `SELECT cl.tenant_id,cl.attempt_token,c.attempt_id
 FROM exam_answer_copy c JOIN cek_login cl ON cl.peserta_id=c.peserta_id AND `+copyKey+`=c.attempt_id
 WHERE c.answered>0 AND COALESCE(cl.attempt_status,'active') IN ('','active')
  AND NOT EXISTS(SELECT 1 FROM submission_intake si WHERE si.attempt_id=c.attempt_id
   AND si.status IN ('accepted','grading','graded','approved','failed'))`)
	if err != nil {
		return nil, err
	}
	type open struct {
		tenantID   int
		token, key string
	}
	var list []open
	for rows.Next() {
		var o open
		if err := rows.Scan(&o.tenantID, &o.token, &o.key); err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, o)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	var out []UnsentCopy
	for _, o := range list {
		err := CheckGrace(ctx, database, o.tenantID, o.token, now)
		if err == nil || errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if !errors.Is(err, ErrGraceExceeded) {
			return nil, err
		}
		saved, err := ReadCopy(ctx, database, o.key)
		if errors.Is(err, ErrNoCopy) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, UnsentCopy{AttemptToken: o.token, Copy: saved})
	}
	return out, nil
}

// FileCopy hands in the saved answers of an open attempt; detail is the answer record made
// from them. With auto they count at once, otherwise they wait for a decision, and filing
// again replaces the earlier copy. detail must be of the newest answers, or ErrCopyMoved is returned.
func (s *IntakeService) FileCopy(ctx context.Context, attemptToken, detail string, c *AnswerCopy, auto bool) (*IntakeResult, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("file saved answers: %w", err)
	}
	defer tx.Rollback()
	req := IntakeRequest{AttemptToken: attemptToken, ScoreRaw: "0", MaxScoreRaw: "0", DetailXML: detail,
		SubmittedAt: c.SavedAt.UTC()}
	if auto {
		req.Collected = collectedAuto
	} else {
		req.Quarantine, req.QuarantineReason = true, ServerCopyReason
	}
	err = tx.QueryRowContext(ctx, `SELECT cl.tenant_id,cl.peserta_id,p.no_id,cl.session_id,cl.mapel_id,`+copyKey+`
 FROM cek_login cl JOIN peserta p ON p.id=cl.peserta_id AND p.tenant_id=cl.tenant_id WHERE cl.attempt_token=?`, attemptToken).
		Scan(&req.TenantID, &req.PesertaID, &req.NoID, &req.SessionID, &req.MapelID, &req.AttemptID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAttemptNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("file saved answers: %w", err)
	}
	var rev int64
	if err := tx.QueryRowContext(ctx, `SELECT rev FROM exam_answer_copy WHERE attempt_id=?`, req.AttemptID).Scan(&rev); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("file saved answers: %w", err)
	} else if err == nil && rev != c.Rev {
		return nil, ErrCopyMoved
	}
	req.Validasi = fmt.Sprintf("%d_%s_%d", req.TenantID, req.NoID, req.MapelID.Int64)
	if req.SessionID.Valid {
		req.Validasi = fmt.Sprintf("%d_%s_%d", req.TenantID, req.NoID, req.SessionID.Int64)
	}
	if auto {
		// The device came back late with these very answers. Its receipt is the one it asks for.
		res, err := acceptSameAnswers(ctx, tx, req)
		if err != nil {
			return nil, err
		}
		if res != nil {
			return res, tx.Commit()
		}
	} else {
		var waiting int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM submission_intake WHERE attempt_id=? AND status='pending_review' AND quarantine_reason<>?`,
			req.AttemptID, ServerCopyReason).Scan(&waiting); err != nil {
			return nil, err
		}
		if waiting > 0 {
			return nil, ErrReviewWaiting
		}
	}
	if err := dropCopies(ctx, tx, req.TenantID, req.Validasi, 0); err != nil {
		return nil, err
	}
	res, err := s.recordFinalSubmissionTx(ctx, tx, req, req.SubmittedAt, false)
	if err != nil {
		return nil, err
	}
	return res, tx.Commit()
}

// keepLaterAnswers puts what a device sent after its copy was handed in into that copy, where
// the student finds it if there is more time after all. The graded result is not touched.
func keepLaterAnswers(ctx context.Context, tx *sql.Tx, attemptID string, answers []soal.Answer, now time.Time) error {
	if len(answers) == 0 {
		return nil
	}
	raw, err := json.Marshal(answers)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE exam_answer_copy SET answers=?,rev=rev+1,saved_at=?,answered=max(answered,1) WHERE attempt_id=?`, string(raw), now.UTC(), attemptID)
	return err
}

// keepLastAnswers keeps what was handed in when the time was over, for a student who gets more
// time after all. Practice goes on from its steps.
func keepLastAnswers(ctx context.Context, tx *sql.Tx, req IntakeRequest, now time.Time) error {
	if req.AttemptID == "" || len(req.Answers) == 0 {
		return nil
	}
	raw, err := json.Marshal(req.Answers)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO exam_answer_copy(attempt_id,tenant_id,peserta_id,epoch,rev,answers,unsure,position,answered,saved_at)
 SELECT ?1,?2,?3,COALESCE((SELECT lease_epoch FROM cek_login WHERE attempt_token=?4),1),1,?5,'[]',0,1,?6 WHERE true
 ON CONFLICT(attempt_id) DO UPDATE SET answers=excluded.answers,rev=rev+1,saved_at=excluded.saved_at,answered=max(answered,1)`,
		req.AttemptID, req.TenantID, req.PesertaID, req.AttemptToken, string(raw), now.UTC())
	if err != nil {
		return fmt.Errorf("keep last answers: %w", err)
	}
	return nil
}

// DropOldCopies deletes what was kept for students who might get more time, once their exam is
// two days over.
func (s *IntakeService) DropOldCopies(ctx context.Context, now time.Time) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range []string{"exam_answer_copy", "exam_step_pause", "exam_step"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE attempt_id IN (SELECT i.attempt_id FROM submission_intake i JOIN exam_session s ON s.id=i.session_id AND s.tenant_id=i.tenant_id
 WHERE i.collected<>'' AND i.status='graded' AND i.attempt_id<>'' AND unixepoch(s.waktu_selesai)<?)
 AND NOT EXISTS(SELECT 1 FROM cek_login cl WHERE `+copyKey+`=`+table+`.attempt_id)`, now.Add(-48*time.Hour).Unix()); err != nil {
			return fmt.Errorf("drop old answers from %s: %w", table, err)
		}
	}
	return tx.Commit()
}

func acceptSameAnswers(ctx context.Context, tx *sql.Tx, req IntakeRequest) (*IntakeResult, error) {
	res := IntakeResult{TenantID: req.TenantID, PayloadSHA256: PayloadHash(req.DetailXML), Status: IntakeStatusAccepted, SubmittedAt: req.SubmittedAt}
	err := tx.QueryRowContext(ctx, `UPDATE submission_intake SET status='accepted',quarantine_reason='',retention_until=NULL,collected=?,updated_at=CURRENT_TIMESTAMP
 WHERE id=(SELECT id FROM submission_intake i WHERE i.tenant_id=?2 AND i.validasi=?3 AND i.payload_sha256=?4 AND i.status='pending_review' AND i.attempt_id=?5
  AND NOT EXISTS(SELECT 1 FROM submission_intake f WHERE f.tenant_id=i.tenant_id AND f.validasi=i.validasi AND f.status IN ('accepted','grading','graded','approved')) LIMIT 1)
 RETURNING receipt_id`, collectedAuto, req.TenantID, req.Validasi, res.PayloadSHA256, req.AttemptID).Scan(&res.ReceiptID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("accept the same answers: %w", err)
	}
	return &res, nil
}

// ReopenExtended opens exams again that were handed in by themselves, when their students got
// more time afterwards, for example after a power cut. They continue from the newest answers
// the server has seen. A result that somebody already worked on stays.
func (s *IntakeService) ReopenExtended(ctx context.Context, now time.Time) (int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT i.id,h.id FROM submission_intake i
 JOIN cek_login_history h ON h.tenant_id=i.tenant_id AND h.attempt_token=i.attempt_token AND h.attempt_status='submitted'
 JOIN exam_session s ON s.id=i.session_id AND s.tenant_id=i.tenant_id JOIN exam e ON e.id=s.exam_id
 WHERE i.collected IN ('auto','time') AND i.status='graded' AND s.deleted_at IS NULL AND s.status IN ('terjadwal','aktif')
  AND unixepoch(s.waktu_selesai)>?1 AND unixepoch(h.login_time)+60*COALESCE(s.durasi_menit,e.durasi_menit)>?1
  -- A device whose clock is a little fast is no reason to open an exam again.
  AND (i.collected='auto' OR min(unixepoch(s.waktu_selesai),unixepoch(h.login_time)+60*COALESCE(s.durasi_menit,e.durasi_menit))>unixepoch(i.created_at)+120)
  AND EXISTS(SELECT 1 FROM exam_answer_copy c WHERE c.attempt_id=i.attempt_id)
  AND NOT EXISTS(SELECT 1 FROM cek_login l WHERE l.tenant_id=i.tenant_id AND l.peserta_id=i.peserta_id AND l.session_id IS NOT NULL)
  AND NOT EXISTS(SELECT 1 FROM submission_intake o WHERE o.tenant_id=i.tenant_id AND o.validasi=i.validasi AND o.id<>i.id
   AND NOT (o.status='pending_review' AND o.quarantine_reason=?2 AND o.attempt_id=i.attempt_id))`, now.Unix(), LaterAnswersReason)
	if err != nil {
		return 0, fmt.Errorf("find extended exams: %w", err)
	}
	var list [][2]int64
	for rows.Next() {
		var one [2]int64
		if err := rows.Scan(&one[0], &one[1]); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, one)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return 0, err
	}
	opened := 0
	for _, one := range list {
		if err := s.reopen(ctx, one[0], one[1]); err != nil {
			if ctx.Err() != nil {
				return opened, ctx.Err()
			}
			log.Printf("[INTAKE] submission %d stays although there is more time: %v", one[0], err)
			continue
		}
		opened++
	}
	return opened, nil
}

func (s *IntakeService) reopen(ctx context.Context, intakeID, historyID int64) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// The details go first: they refuse once a teacher has graded an essay.
	for _, q := range []string{
		`DELETE FROM hasil_tes_detail WHERE hasil_tes_id IN (SELECT h.id FROM hasil_tes h JOIN submission_intake i ON i.receipt_id=h.receipt_id AND i.tenant_id=h.tenant_id WHERE i.id=?1)`,
		`DELETE FROM hasil_tes WHERE id IN (SELECT h.id FROM hasil_tes h JOIN submission_intake i ON i.receipt_id=h.receipt_id AND i.tenant_id=h.tenant_id WHERE i.id=?1)`,
		// Later answers that wait for a decision are in the copy as well.
		`DELETE FROM submission_intake WHERE id<>?1 AND status='pending_review' AND quarantine_reason='` + LaterAnswersReason + `'
  AND (tenant_id,validasi,attempt_id) IN (SELECT tenant_id,validasi,attempt_id FROM submission_intake WHERE id=?1)`,
		// An attempt that was locked when it was handed in is free again.
		`UPDATE exam_step_pause SET to_ms=1000*unixepoch('now') WHERE to_ms IS NULL AND attempt_id=(SELECT attempt_id FROM submission_intake WHERE id=?1)`,
		// The question that was open gets back the time between the collection and now.
		`INSERT INTO exam_step_pause(attempt_id,peserta_id,from_ms,to_ms) SELECT i.attempt_id,i.peserta_id,1000*unixepoch(i.created_at),1000*unixepoch('now') FROM submission_intake i
  WHERE i.id=?1 AND EXISTS(SELECT 1 FROM exam_step s WHERE s.attempt_id=i.attempt_id)`,
		`DELETE FROM submission_intake WHERE id=?1`,
		`INSERT INTO cek_login(tenant_id,peserta_id,ruang_id,mapel_id,session_id,attempt_id,attempt_token,device_id,lease_epoch,attempt_status,
  tab_switch_count,exit_total,answered_count,total_questions,login_time,last_activity)
 SELECT tenant_id,peserta_id,ruang_id,mapel_id,session_id,attempt_id,attempt_token,device_id,lease_epoch,'active',
  tab_switch_count,exit_total,answered_count,total_questions,login_time,CURRENT_TIMESTAMP FROM cek_login_history WHERE id=?2`,
		`DELETE FROM cek_login_history WHERE id=?2`,
	} {
		if _, err := tx.ExecContext(ctx, q, intakeID, historyID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// dropCopies removes copies that wait for a decision, because something better was handed in
// or another one was chosen.
func dropCopies(ctx context.Context, tx *sql.Tx, tenantID int, validasi string, except int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM submission_intake
 WHERE tenant_id=? AND validasi=? AND status='pending_review' AND quarantine_reason=? AND id<>?`, tenantID, validasi, ServerCopyReason, except); err != nil {
		return fmt.Errorf("drop saved answers: %w", err)
	}
	return nil
}
