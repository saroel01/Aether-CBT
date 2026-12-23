package handlers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// waveActivity is what the exam itself recorded: who opened the questions and when. It is
// the attendance of the berita acara, so that nobody has to count students twice.
type waveActivity struct {
	first    map[int]time.Time // student → first start; the zero time when only a result exists
	finished map[int]bool
	minutes  int // the longest working time in this wave
}

func parseStoredTime(raw string) (time.Time, bool) {
	raw, _, _ = strings.Cut(raw, " m=") // the driver stores time.Time.String()
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999 -0700 MST", "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// activity covers every exam of a makeup sitting.
func (s documentScope) activity(q documentDB, session int) (waveActivity, error) {
	a := waveActivity{first: map[int]time.Time{}, finished: map[int]bool{}}
	const waves = `(SELECT id FROM exam_session WHERE tenant_id=?1 AND deleted_at IS NULL AND (id=?2 OR susulan_id=?2))`
	if err := q.QueryRow(`SELECT COALESCE(MAX(COALESCE(NULLIF(es.durasi_menit,0),e.durasi_menit,0)),0)
 FROM exam_session es JOIN exam e ON e.id=es.exam_id WHERE es.id IN `+waves, s.tenant, session).Scan(&a.minutes); err != nil {
		return a, err
	}
	rows, err := q.Query(`SELECT peserta_id,COALESCE(login_time,''),0 FROM cek_login WHERE tenant_id=?1 AND session_id IN `+waves+`
 UNION ALL SELECT peserta_id,COALESCE(login_time,''),0 FROM cek_login_history WHERE tenant_id=?1 AND session_id IN `+waves+`
 UNION ALL SELECT peserta_id,'',1 FROM hasil_tes WHERE tenant_id=?1 AND status='submitted' AND exam_session_id IN `+waves+`
 UNION ALL SELECT peserta_id,'',1 FROM submission_intake WHERE tenant_id=?1 AND peserta_id IS NOT NULL AND session_id IN `+waves, s.tenant, session)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var student int
		var raw string
		var done bool
		if err = rows.Scan(&student, &raw, &done); err != nil {
			return a, err
		}
		at, _ := parseStoredTime(raw)
		if old, seen := a.first[student]; !seen || old.IsZero() || (!at.IsZero() && at.Before(old)) {
			a.first[student] = at
		}
		a.finished[student] = a.finished[student] || done
	}
	return a, rows.Err()
}

// roomAttendance is the current attendance of one room, before it is signed.
type roomAttendance struct {
	Students []documentStudent
	Present  int
	Open     bool       // the report may be made
	OpensAt  *time.Time // unknown until the first student starts
	// Version is the signed roll call that says exactly the same, or 0.
	Version int
	decided map[int]bool // students on the signed roll call
}

// attendance combines what the exam recorded with the roll call of the invigilators. Their
// mark wins, except for a student who started after it was signed.
func (s documentScope) attendance(q documentDB, w documentWave, a waveActivity) (roomAttendance, error) {
	out := roomAttendance{decided: map[int]bool{}}
	roster, err := s.roster(q, w.SessionID)
	if err != nil {
		return out, err
	}
	var signedAt string
	var raw []byte
	var version int
	err = q.QueryRow(`SELECT version,signed_at,snapshot FROM signed_exam_documents
 WHERE tenant_id=? AND room_id=? AND session_id=? AND kind='attendance' ORDER BY version DESC LIMIT 1`, s.tenant, s.room, w.SessionID).Scan(&version, &signedAt, &raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	var signed documentSnapshot
	if version > 0 {
		if err = json.Unmarshal(raw, &signed); err != nil {
			return out, err
		}
	}
	rollCall, _ := parseStoredTime(signedAt)
	out.Version = version
	add := func(p documentStudent, mark *bool) {
		at, active := a.first[p.ID]
		present := active
		if mark != nil {
			present = *mark || (active && at.After(rollCall))
			if present != *mark {
				out.Version = 0
			}
		} else {
			out.Version = 0
		}
		p.Present = &present
		if present {
			out.Present++
		}
		out.Students = append(out.Students, p)
	}
	current := make(map[int]documentStudent, len(roster))
	for _, p := range roster {
		current[p.ID] = p
	}
	for _, p := range signed.Students {
		out.decided[p.ID] = true
		if c, listed := current[p.ID]; listed && (c.Name != p.Name || c.Number != p.Number || c.Class != p.Class) {
			// A corrected name belongs on the report; the mark still counts.
			c.Present = p.Present
			p, out.Version = c, 0
		}
		add(p, p.Present)
	}
	for _, p := range roster {
		if !out.decided[p.ID] {
			add(p, nil)
		}
	}
	out.opening(w, a, time.Now())
	return out, nil
}

// The report opens halfway through the working time, counted from the first student who
// started in this room, or as soon as everybody has handed in.
func (r *roomAttendance) opening(w documentWave, a waveActivity, now time.Time) {
	var first time.Time
	finished := len(r.Students) > 0
	for _, p := range r.Students {
		if at := a.first[p.ID]; !at.IsZero() && (first.IsZero() || at.Before(first)) {
			first = at
		}
		finished = finished && a.finished[p.ID]
	}
	if !first.IsZero() {
		half := time.Duration(a.minutes) * time.Minute / 2
		if half <= 0 {
			half = w.End.Sub(w.Start) / 2
		}
		at := first.Add(half).UTC().Truncate(time.Second)
		if at.After(w.End) {
			at = w.End
		}
		r.OpensAt = &at
	}
	r.Open = !w.Upcoming && (w.Ended || finished || (r.OpensAt != nil && !r.OpensAt.After(now)))
}

// changedSince tells whether a signed report no longer matches the attendance. Only facts
// that are certain count: login records may be cleaned up long after the exam.
func (r roomAttendance) changedSince(report []documentStudent) bool {
	was := make(map[int]bool, len(report))
	for _, p := range report {
		was[p.ID] = p.Present != nil && *p.Present
	}
	for _, p := range r.Students {
		if *p.Present != was[p.ID] && (*p.Present || r.decided[p.ID]) {
			return true
		}
	}
	return false
}
