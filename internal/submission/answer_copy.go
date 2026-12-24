package submission

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/saroel01/aether-cbt/internal/soal"
)

// ServerCopyReason marks a submission that the server made from the copy it kept, because
// the device never handed in. A person decides whether it counts.
const ServerCopyReason = "answers saved on the server"

// ErrNoCopy means that the server holds no answers of an attempt.
var ErrNoCopy = errors.New("submission: no answers saved for this attempt")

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
	answers, err := json.Marshal(c.Answers)
	if err != nil {
		return 0, err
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
	res, err := tx.ExecContext(ctx, `INSERT INTO exam_answer_copy(attempt_id,tenant_id,peserta_id,epoch,rev,answers,unsure,position,answered,saved_at)
 VALUES(?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(attempt_id) DO UPDATE SET epoch=excluded.epoch,rev=excluded.rev,answers=excluded.answers,unsure=excluded.unsure,
  position=excluded.position,answered=excluded.answered,saved_at=excluded.saved_at
 WHERE excluded.epoch>epoch OR (excluded.epoch=epoch AND excluded.rev>rev)`,
		owner.key, owner.tenantID, owner.student, owner.epoch, c.Rev, string(answers), string(unsure), c.Index, c.Answered, now.UTC())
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
	// With extra time the student goes on, so a copy that already waits for a decision is old.
	if _, err := tx.ExecContext(ctx, `DELETE FROM submission_intake WHERE attempt_id=? AND status='pending_review' AND quarantine_reason=?`,
		owner.key, ServerCopyReason); err != nil {
		return 0, fmt.Errorf("drop old copy: %w", err)
	}
	return c.Rev, tx.Commit()
}

// ReadCopy returns the answers the server holds of an attempt.
func ReadCopy(ctx context.Context, database *sql.DB, attemptID string) (*AnswerCopy, error) {
	var c AnswerCopy
	var answers, unsure string
	err := database.QueryRowContext(ctx, `SELECT epoch,rev,answers,unsure,position,answered,saved_at FROM exam_answer_copy WHERE attempt_id=?`, attemptID).
		Scan(&c.Epoch, &c.Rev, &answers, &unsure, &c.Index, &c.Answered, &c.SavedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoCopy
	}
	if err != nil {
		return nil, fmt.Errorf("read saved answers: %w", err)
	}
	if err := errors.Join(json.Unmarshal([]byte(answers), &c.Answers), json.Unmarshal([]byte(unsure), &c.Unsure)); err != nil {
		return nil, fmt.Errorf("read saved answers: %w", err)
	}
	return &c, nil
}

// UnsentCopy is an open attempt whose device has not handed in, with the answers it saved.
type UnsentCopy struct {
	AttemptToken string
	Copy         *AnswerCopy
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

// ExpiredCopies lists open attempts whose time and grace are over, that have saved answers
// and of which nothing was handed in or decided yet.
func ExpiredCopies(ctx context.Context, database *sql.DB, now time.Time) ([]UnsentCopy, error) {
	rows, err := database.QueryContext(ctx, `SELECT cl.tenant_id,cl.attempt_token,c.attempt_id
 FROM exam_answer_copy c JOIN cek_login cl ON cl.peserta_id=c.peserta_id AND `+copyKey+`=c.attempt_id
 WHERE c.answered>0 AND COALESCE(cl.attempt_status,'active') IN ('','active')
  AND NOT EXISTS(SELECT 1 FROM submission_intake si WHERE si.attempt_id=c.attempt_id)`)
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

// FileCopy puts the saved answers of an open attempt up for a decision. detail is the answer
// record made from them. Filing again replaces the earlier copy.
func (s *IntakeService) FileCopy(ctx context.Context, attemptToken, detail string, savedAt time.Time) (*IntakeResult, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("file saved answers: %w", err)
	}
	defer tx.Rollback()
	req := IntakeRequest{AttemptToken: attemptToken, ScoreRaw: "0", MaxScoreRaw: "0", DetailXML: detail,
		Quarantine: true, QuarantineReason: ServerCopyReason, SubmittedAt: savedAt.UTC()}
	err = tx.QueryRowContext(ctx, `SELECT cl.tenant_id,cl.peserta_id,p.no_id,cl.session_id,cl.mapel_id,`+copyKey+`
 FROM cek_login cl JOIN peserta p ON p.id=cl.peserta_id AND p.tenant_id=cl.tenant_id WHERE cl.attempt_token=?`, attemptToken).
		Scan(&req.TenantID, &req.PesertaID, &req.NoID, &req.SessionID, &req.MapelID, &req.AttemptID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAttemptNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("file saved answers: %w", err)
	}
	req.Validasi = fmt.Sprintf("%d_%s_%d", req.TenantID, req.NoID, req.MapelID.Int64)
	if req.SessionID.Valid {
		req.Validasi = fmt.Sprintf("%d_%s_%d", req.TenantID, req.NoID, req.SessionID.Int64)
	}
	var waiting int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM submission_intake WHERE attempt_id=? AND status='pending_review' AND quarantine_reason<>?`,
		req.AttemptID, ServerCopyReason).Scan(&waiting); err != nil {
		return nil, err
	}
	if waiting > 0 {
		return nil, ErrReviewWaiting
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

// dropCopies removes copies that wait for a decision, because something better was handed in
// or another one was chosen.
func dropCopies(ctx context.Context, tx *sql.Tx, tenantID int, validasi string, except int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM submission_intake
 WHERE tenant_id=? AND validasi=? AND status='pending_review' AND quarantine_reason=? AND id<>?`, tenantID, validasi, ServerCopyReason, except); err != nil {
		return fmt.Errorf("drop saved answers: %w", err)
	}
	return nil
}
