package submission

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"reflect"
	"slices"
	"time"

	"github.com/saroel01/aether-cbt/internal/soal"
)

// ErrAttemptHeld means that the student may not go on now: a supervisor has to open the lock
// first, or the attempt is on its way to another device.
var ErrAttemptHeld = errors.New("submission: attempt is held")

// ErrBadStep means that an event is not one a student page sends.
var ErrBadStep = errors.New("submission: unknown step")

// StepEvent is one thing a student did in a quiz that is given question by question. N counts
// them on the device, so that an event that is sent twice happens once.
type StepEvent struct {
	N     int64
	Event json.RawMessage
}

// StepAnswer is what the page learns. Next is the number of its next event. Stale means that
// the page is behind, for example an old tab, and has to start from the reply.
type StepAnswer struct {
	Next  int64 `json:"next"`
	Stale bool  `json:"stale,omitempty"`
	Reply any   `json:"reply"`
}

type loggedStep struct {
	seq, n, at int64
	saved      bool
	event      []byte
}

// shifted is the event the server adds when a student could not go on for a while.
type shifted struct {
	Shift int64 `json:"shift"` // milliseconds
}

// Step lets a running attempt go on. Everything that changed is stored before the page learns
// of it, and an attempt can always be played again from what is stored, so a server that stops
// at any moment goes on from the same place. Without an event it only tells where the student is.
// An event without a number comes after all others: the last answer, sent with the hand-in.
func (s *IntakeService) Step(ctx context.Context, attemptToken string, doc *soal.Document, in *StepEvent, now time.Time) (*StepAnswer, error) {
	if attemptToken == "" {
		return nil, ErrAttemptNotFound
	}
	// Refuse strangers before asking for the one writer SQLite has.
	if _, err := findCopyOwner(ctx, s.db, attemptToken, now); err != nil {
		return nil, err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("step: %w", err)
	}
	defer tx.Rollback()
	owner, err := findCopyOwner(ctx, tx, attemptToken, now)
	if err != nil {
		return nil, err
	}
	var held int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(locked,0)+COALESCE(transfer_pending,0) FROM cek_login WHERE id=?`, owner.loginID).Scan(&held); err != nil {
		return nil, fmt.Errorf("step: %w", err)
	}
	if held > 0 {
		return nil, ErrAttemptHeld
	}
	over := CheckOver(ctx, tx, owner.tenantID, attemptToken, now)
	if over != nil && !errors.Is(over, ErrGraceExceeded) {
		return nil, over
	}
	p, err := s.openPlay(ctx, tx, owner.key, doc)
	if err != nil {
		return nil, err
	}
	delete(s.plays, owner.key)            // kept again only when it is the same as what is stored
	at := max(now.UnixMilli(), p.last.at) // the clock of a server can be put back
	answer := func(all bool) (*StepAnswer, error) {
		reply, err := p.run.Reply(time.UnixMilli(at), all)
		return &StepAnswer{Next: p.newest.n + 1, Reply: reply}, err
	}
	if in != nil && in.N == 0 {
		in = &StepEvent{N: p.newest.n + 1, Event: in.Event}
	}
	if in != nil && in.N <= p.newest.n {
		// Sent again because the reply was lost, or by a page that is behind.
		again := in.N == p.newest.n && p.last.seq == p.newest.seq && bytes.Equal(in.Event, p.newest.event)
		p.run.Again()
		out, err := answer(!again)
		if err == nil {
			out.Stale = !again
			s.keepPlay(owner.key, p)
		}
		return out, err
	}
	changed := false
	store := func(e loggedStep) error {
		changed = true
		_, err := tx.ExecContext(ctx, `INSERT INTO exam_step(attempt_id,seq,peserta_id,n,saved,at_ms,event) VALUES(?,?,?,?,?,?,?)
 ON CONFLICT(attempt_id,seq) DO UPDATE SET n=excluded.n,at_ms=excluded.at_ms,event=excluded.event`, owner.key, e.seq, owner.student, e.n, e.saved, e.at, string(e.event))
		if err != nil {
			return fmt.Errorf("store step: %w", err)
		}
		p.note(e)
		return nil
	}
	lost, err := takePauses(ctx, tx, owner.key, p.last.at, at)
	if err != nil {
		return nil, err
	}
	if lost > 0 {
		event, _ := json.Marshal(shifted{lost})
		e := loggedStep{seq: p.last.seq + 1, at: at, event: event}
		if err := errors.Join(playStep(p.run, e), store(e)); err != nil {
			return nil, err
		}
	}
	event := StepEvent{Event: json.RawMessage(`{"action":"poll"}`)} // the time may be over
	if in != nil {
		event = *in
	}
	refused := false
	if over != nil {
		// What was written counts, but nothing new is opened any more.
		event.Event, refused = lastWords(event.Event)
		if event.Event == nil && in != nil {
			return nil, over
		}
	}
	kept, opened := soal.KeptNot, len(p.run.State().Steps.Open)
	if event.Event != nil {
		if kept, err = p.run.Do(event.Event, time.UnixMilli(at)); err != nil {
			return nil, errors.Join(ErrBadStep, err)
		}
	} else {
		p.run.Again()
	}
	if over != nil && len(p.run.State().Steps.Open) > opened {
		return nil, over
	}
	if kept != soal.KeptNot {
		e := loggedStep{seq: p.last.seq + 1, n: event.N, at: at, saved: kept == soal.KeptSave, event: event.Event}
		if e.saved && p.last.saved {
			e.seq = p.last.seq
		}
		if e.seq > maxSteps {
			return nil, ErrBadStep
		}
		if err := store(e); err != nil {
			return nil, err
		}
	}
	if changed {
		if err := keepState(ctx, tx, owner, p.paper, p.run.State(), time.UnixMilli(at)); err != nil {
			return nil, err
		}
	}
	out, err := answer(in == nil)
	if err != nil {
		return nil, err
	}
	if in != nil { // also counts what was refused, so that numbers never repeat
		out.Next = max(out.Next, in.N+1)
	}
	if changed || lost > 0 {
		if err := tx.Commit(); err != nil {
			return nil, fmt.Errorf("store step: %w", err)
		}
	}
	s.keepPlay(owner.key, p)
	if refused {
		return nil, over
	}
	return out, nil
}

// maxSteps is far more than any attempt takes, also with tries without a limit.
const maxSteps = 5000

// lastWords is what still counts of an event after the end: the answer to the question that is
// open. refused tells that the student did not go on with it.
func lastWords(event json.RawMessage) (out json.RawMessage, refused bool) {
	var in map[string]json.RawMessage
	if json.Unmarshal(event, &in) != nil {
		return nil, true
	}
	switch string(in["action"]) {
	case `"save"`:
		return event, false
	case `"next"`:
		if len(in["answers"]) > 0 {
			in["action"] = json.RawMessage(`"save"`)
			out, _ = json.Marshal(in)
		}
	}
	return out, true
}

// play is an attempt as far as it is stored. It is kept between two steps, so that the events
// are only played again after the server was off.
type play struct {
	doc          *soal.Document
	paper        *soal.Paper
	run          soal.Steps
	last, newest loggedStep // newest is of the page, last can be of the server
}

func (p *play) note(e loggedStep) {
	if p.last = e; e.n > 0 {
		p.newest = e
	}
}

func (s *IntakeService) keepPlay(key string, p *play) {
	if s.plays == nil || len(s.plays) >= 2000 {
		s.plays = map[string]*play{} // those who still work are played again once
	}
	s.plays[key] = p
}

func (s *IntakeService) openPlay(ctx context.Context, tx *sql.Tx, key string, doc *soal.Document) (*play, error) {
	if p := s.plays[key]; p != nil && p.doc == doc {
		// Others write here as well, for example when an exam is opened again.
		last, err := readSteps(ctx, tx, `SELECT seq,n,saved,at_ms,event FROM exam_step WHERE attempt_id=? ORDER BY seq DESC LIMIT 1`, key)
		if err != nil {
			return nil, err
		}
		if len(last) == 0 {
			last = []loggedStep{{}}
		}
		if reflect.DeepEqual(last[0], p.last) {
			return p, nil
		}
	}
	var raw string
	if err := tx.QueryRowContext(ctx, `SELECT paper FROM exam_paper WHERE attempt_id=?`, key).Scan(&raw); errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoPaper
	} else if err != nil {
		return nil, fmt.Errorf("step: read paper: %w", err)
	}
	p := &play{doc: doc, paper: &soal.Paper{}}
	if err := json.Unmarshal([]byte(raw), p.paper); err != nil {
		return nil, fmt.Errorf("step: read paper: %w", err)
	}
	var err error
	if p.run, err = doc.Steps(p.paper); err != nil {
		return nil, err
	}
	steps, err := readSteps(ctx, tx, `SELECT seq,n,saved,at_ms,event FROM exam_step WHERE attempt_id=? ORDER BY seq`, key)
	if err != nil {
		return nil, err
	}
	for _, e := range steps {
		if err := playStep(p.run, e); err != nil {
			return nil, fmt.Errorf("step %d: %w", e.seq, err)
		}
		p.note(e)
	}
	return p, nil
}

// LateAnswer returns what an attempt would hold with an answer that only the device has and
// that came too late to be taken. Nothing is stored: a person decides about it. Without paper
// the answer changes nothing.
func LateAnswer(ctx context.Context, database *sql.DB, attemptID string, doc *soal.Document, event json.RawMessage) (*soal.Paper, []soal.Answer, error) {
	event, _ = lastWords(event)
	if event == nil {
		return nil, nil, nil
	}
	tx, err := database.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	p, err := (&IntakeService{}).openPlay(ctx, tx, attemptID, doc)
	if errors.Is(err, ErrNoPaper) || err == nil && p.last.seq == 0 {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	// Nobody knows when it was written, so the time of the question is not held against it.
	kept, err := p.run.Do(event, time.UnixMilli(p.last.at))
	if err != nil || kept != soal.KeptSave {
		return nil, nil, nil
	}
	state := p.run.State()
	p.paper.Steps = &state.Steps
	return p.paper, state.Answers, nil
}

func playStep(run soal.Steps, e loggedStep) error {
	if e.n == 0 {
		var s shifted
		if json.Unmarshal(e.event, &s) == nil && s.Shift > 0 {
			run.Shift(time.Duration(s.Shift) * time.Millisecond)
			return nil
		}
	}
	_, err := run.Do(e.event, time.UnixMilli(e.at))
	return err
}

func readSteps(ctx context.Context, tx *sql.Tx, query, attemptID string) ([]loggedStep, error) {
	rows, err := tx.QueryContext(ctx, query, attemptID)
	if err != nil {
		return nil, fmt.Errorf("read steps: %w", err)
	}
	defer rows.Close()
	var out []loggedStep
	for rows.Next() {
		var e loggedStep
		if err := rows.Scan(&e.seq, &e.n, &e.saved, &e.at, &e.event); err != nil {
			return nil, fmt.Errorf("read steps: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// takePauses returns for how long the student was kept from going on since the last event, in
// milliseconds. Times that overlap count once, and every one of them is given back once.
func takePauses(ctx context.Context, tx *sql.Tx, attemptID string, since, now int64) (int64, error) {
	rows, err := tx.QueryContext(ctx, `UPDATE exam_step_pause SET used=1 WHERE attempt_id=? AND used=0 AND to_ms IS NOT NULL RETURNING from_ms,to_ms`, attemptID)
	if err != nil {
		return 0, fmt.Errorf("read pauses: %w", err)
	}
	defer rows.Close()
	var list [][2]int64
	for rows.Next() {
		var p [2]int64
		if err := rows.Scan(&p[0], &p[1]); err != nil {
			return 0, fmt.Errorf("read pauses: %w", err)
		}
		list = append(list, p)
	}
	slices.SortFunc(list, func(a, b [2]int64) int { return int(a[0] - b[0]) })
	total := int64(0)
	for _, p := range list {
		from, to := max(p[0], since), min(p[1], now)
		if to > from {
			total, since = total+to-from, to
		}
	}
	return total, rows.Err()
}

// keepState writes what the rest of the application reads: the answers so far, as a device
// saves them in other exams, and which questions of the paper were reached.
func keepState(ctx context.Context, tx *sql.Tx, owner copyOwner, paper *soal.Paper, state soal.StepState, now time.Time) error {
	paper.Steps = &state.Steps
	sheet, err := json.Marshal(paper)
	if err != nil {
		return err
	}
	answers, err := json.Marshal(state.Answers)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE exam_paper SET paper=?1 WHERE attempt_id=?2 AND paper<>?1`, string(sheet), owner.key); err != nil {
		return fmt.Errorf("store paper: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO exam_answer_copy(attempt_id,tenant_id,peserta_id,epoch,rev,answers,unsure,position,answered,saved_at)
 VALUES(?,?,?,?,1,?,'[]',?,?,?)
 ON CONFLICT(attempt_id) DO UPDATE SET epoch=excluded.epoch,rev=rev+1,answers=excluded.answers,position=excluded.position,answered=excluded.answered,saved_at=excluded.saved_at`,
		owner.key, owner.tenantID, owner.student, owner.epoch, string(answers), state.Index, state.Answered, now.UTC()); err != nil {
		return fmt.Errorf("store answers: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE cek_login SET answered_count=?,total_questions=?,last_activity=CURRENT_TIMESTAMP WHERE id=?`, state.Answered, state.Total, owner.loginID); err != nil {
		return fmt.Errorf("store progress: %w", err)
	}
	return nil
}

// SavePlays keeps how often recordings were played in a quiz that is given question by
// question. Its answers never come from the device this way.
func (s *IntakeService) SavePlays(ctx context.Context, attemptToken string, plays map[string]Played, now time.Time) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("save plays: %w", err)
	}
	defer tx.Rollback()
	owner, err := findCopyOwner(ctx, tx, attemptToken, now)
	if err != nil {
		return err
	}
	var held string
	if err := tx.QueryRowContext(ctx, `SELECT plays FROM exam_answer_copy WHERE attempt_id=?`, owner.key).Scan(&held); errors.Is(err, sql.ErrNoRows) {
		return nil // nothing was opened yet, so nothing was played
	} else if err != nil {
		return fmt.Errorf("save plays: %w", err)
	}
	before := map[string]Played{}
	if err := json.Unmarshal([]byte(held), &before); err != nil {
		return fmt.Errorf("save plays: %w", err)
	}
	raw, err := json.Marshal(mergePlays(before, plays))
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE exam_answer_copy SET plays=? WHERE attempt_id=?`, string(raw), owner.key); err != nil {
		return fmt.Errorf("save plays: %w", err)
	}
	return tx.Commit()
}

// StepAnswers returns the answers of a quiz that is given question by question, which only the
// server knows. handed is the record that was made of them, when the attempt was handed in
// before and the answers themselves are gone.
func StepAnswers(ctx context.Context, database *sql.DB, attemptID string) (answers []soal.Answer, handed string, err error) {
	c, err := ReadCopy(ctx, database, attemptID)
	if err == nil {
		return c.Answers, "", nil
	}
	if !errors.Is(err, ErrNoCopy) {
		return nil, "", err
	}
	err = database.QueryRowContext(ctx, `SELECT detail_xml FROM submission_intake WHERE attempt_id=? ORDER BY id DESC LIMIT 1`, attemptID).Scan(&handed)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return nil, handed, err
}

// dropSteps forgets the steps of a finished attempt, unless it may be opened again.
func dropSteps(ctx context.Context, tx *sql.Tx, attemptID string) error {
	for _, q := range []string{
		`DELETE FROM exam_step_pause WHERE attempt_id=?1 AND NOT EXISTS(SELECT 1 FROM exam_answer_copy WHERE attempt_id=?1)`,
		`DELETE FROM exam_step WHERE attempt_id=?1 AND NOT EXISTS(SELECT 1 FROM exam_answer_copy WHERE attempt_id=?1)`,
	} {
		if _, err := tx.ExecContext(ctx, q, attemptID); err != nil {
			return fmt.Errorf("drop steps: %w", err)
		}
	}
	return nil
}

// Beat notes that the server is running.
func Beat(ctx context.Context, database *sql.DB, now time.Time) error {
	_, err := database.ExecContext(ctx, `INSERT INTO server_beat(id,at_ms) VALUES(1,?) ON CONFLICT(id) DO UPDATE SET at_ms=excluded.at_ms`, now.UnixMilli())
	return err
}

// RunBeat notes it every few seconds until ctx is done.
func RunBeat(ctx context.Context, database *sql.DB) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := Beat(ctx, database, time.Now()); err != nil && ctx.Err() == nil {
				log.Printf("[EXAM] note that the server runs: %v", err)
			}
		}
	}
}

// Resume gives back the time in which the server was off to everybody who was in the middle of
// a quiz that is given question by question. It runs before the first request.
func Resume(ctx context.Context, database *sql.DB, now time.Time) error {
	if _, err := database.ExecContext(ctx, `INSERT INTO exam_step_pause(attempt_id,peserta_id,from_ms,to_ms)
 SELECT cl.attempt_id,cl.peserta_id,b.at_ms,?1 FROM cek_login cl JOIN server_beat b ON b.id=1
 WHERE b.at_ms<?1 AND EXISTS(SELECT 1 FROM exam_step s WHERE s.attempt_id=cl.attempt_id)`, now.UnixMilli()); err != nil {
		return fmt.Errorf("give back the time the server was off: %w", err)
	}
	return Beat(ctx, database, now)
}
