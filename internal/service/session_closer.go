package service

import (
	"context"
	"database/sql"
	"log"
	"time"
)

// SessionGrace is how long an exam stays open for the committee after its end: they can
// still give a disturbed room more time. After that the schedule closes itself.
const SessionGrace = 2 * time.Hour

// CloseEndedSessions marks every exam that ended more than SessionGrace ago as finished.
// An exam that another server holds is left alone until its results are back.
func CloseEndedSessions(ctx context.Context, conn *sql.DB, now time.Time) (int, error) {
	const ended = `status IN ('terjadwal','aktif') AND deleted_at IS NULL AND unixepoch(waktu_selesai)<=?
 AND NOT EXISTS(SELECT 1 FROM exam_handoff h WHERE h.session_id=exam_session.id AND h.state NOT IN ('returned','abandoned'))`
	limit := now.Add(-SessionGrace).Unix()
	rows, err := conn.QueryContext(ctx, `SELECT id FROM exam_session WHERE `+ended, limit)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	closed := 0
	for _, id := range ids {
		// One at a time, so that a schedule which may not change does not hold up the others.
		res, err := conn.ExecContext(ctx, `UPDATE exam_session SET status='selesai',updated_at=CURRENT_TIMESTAMP WHERE id=? AND `+ended, id, limit)
		if err != nil {
			if ctx.Err() != nil {
				return closed, ctx.Err()
			}
			log.Printf("[Sessions] close session %d: %v", id, err)
			continue
		}
		if n, _ := res.RowsAffected(); n > 0 {
			closed++
		}
	}
	return closed, nil
}

// RunSessionCloser closes ended exams now and then every minute until ctx is done.
func RunSessionCloser(ctx context.Context, conn *sql.DB) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		if _, err := CloseEndedSessions(ctx, conn, time.Now()); err != nil && ctx.Err() == nil {
			log.Printf("[Sessions] close ended sessions: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
