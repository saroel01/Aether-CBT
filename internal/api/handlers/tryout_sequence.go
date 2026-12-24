package handlers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/models"
	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/utils"
)

const (
	sequenceMaxGap = 60
	// How long after its end a part can still be given time, when nobody has moved on.
	sequenceReopen = service.SessionGrace
	sequenceDelay  = 120 // minutes
	// How long before a part students can sign in and wait for it.
	sequenceEarly = time.Hour
)

// partWord is what the parts of a tryout are called.
func partWord(sequential bool) string {
	if sequential {
		return "bagian"
	}
	return "mapel"
}

// line gives the parts of a sequence their times, one after another from the start. Parts
// that have begun keep theirs, and the rest follow the last of them.
func (in *tryoutInput) line(now time.Time) error {
	if in.GapMinutes < 0 || in.GapMinutes > sequenceMaxGap {
		return quizRefuse(fmt.Sprintf("Jeda antarbagian diisi antara 0 dan %d menit.", sequenceMaxGap))
	}
	gap := time.Duration(in.GapMinutes) * time.Minute
	var next time.Time
	for i := range in.Parts {
		p := &in.Parts[i]
		p.Elective = false
		if p.fixed {
			if i > 0 && !in.Parts[i-1].fixed {
				return quizRefuse(p.subject + " sudah dimulai, jadi urutannya tidak bisa diubah.")
			}
			next = p.end.Add(gap)
			if next.Before(now) {
				next = now.Add(time.Minute)
			}
			continue
		}
		if i == 0 {
			start, err := time.Parse(time.RFC3339, in.StartAt)
			if err != nil {
				return quizRefuse("Isi tanggal dan jam mulai tryout.")
			}
			next = start
		}
		p.start = next.UTC().Truncate(time.Second)
		p.end = p.start.Add(time.Duration(p.Minutes) * time.Minute)
		next = p.end.Add(gap)
	}
	return nil
}

// createSubjects adds the subjects the form knows only by name, such as the sections of the UTBK.
func (in *tryoutInput) createSubjects(ctx context.Context, tx *sql.Tx, tenant int) error {
	for i := range in.Parts {
		p := &in.Parts[i]
		if p.SubjectID != 0 {
			continue
		}
		// A subject deleted before comes back, because its name stays taken.
		if err := tx.QueryRowContext(ctx, `INSERT INTO mapel(tenant_id,nama_mapel,durasi_menit) VALUES(?,?,?)
 ON CONFLICT(tenant_id,nama_mapel) DO UPDATE SET deleted_at=NULL,updated_at=CURRENT_TIMESTAMP RETURNING id`, tenant, p.subject, p.Minutes).Scan(&p.SubjectID); err != nil {
			return err
		}
	}
	return nil
}

// findSubject fills in the name of a chosen subject, or the id of one given by name.
func (p *tryoutPartInput) findSubject(ctx context.Context, q queryer, tenant, row int) error {
	if name := strings.Join(strings.Fields(p.SubjectName), " "); p.SubjectID == 0 && name != "" {
		if len([]rune(name)) > 80 {
			return quizRefuse(fmt.Sprintf("Nama bagian di baris %d paling panjang 80 huruf.", row))
		}
		err := q.QueryRowContext(ctx, `SELECT id,nama_mapel FROM mapel WHERE tenant_id=? AND deleted_at IS NULL AND lower(nama_mapel)=lower(?) ORDER BY id LIMIT 1`, tenant, name).
			Scan(&p.SubjectID, &p.subject)
		if errors.Is(err, sql.ErrNoRows) {
			p.subject = name
			return nil
		}
		return err
	}
	err := q.QueryRowContext(ctx, `SELECT nama_mapel FROM mapel WHERE id=? AND tenant_id=? AND deleted_at IS NULL`, p.SubjectID, tenant).Scan(&p.subject)
	if errors.Is(err, sql.ErrNoRows) {
		return quizRefuse(fmt.Sprintf("Pilih mapel di baris %d.", row))
	}
	return err
}

// mark tells for every part whether it can be given time or a new start now.
func (t *tryoutItem) mark(now time.Time) {
	later := false // Somebody has already opened a part after this one.
	for i := len(t.Parts) - 1; i >= 0; i-- {
		p := &t.Parts[i]
		p.Extendable = p.State == "running"
		if t.Sequential {
			p.Extendable = p.opened && !later && p.Submitted < p.Expected && now.Before(p.EndAt.Add(sequenceReopen))
			p.Startable = !p.opened && !later && (i == 0 || !now.Before(t.Parts[i-1].EndAt))
		}
		later = later || p.opened
	}
	if !t.Sequential {
		return
	}
	// Only the next part in line can start; the ones after it move along.
	first := slices.IndexFunc(t.Parts, func(p tryoutPart) bool { return !p.opened })
	for i := range t.Parts {
		t.Parts[i].Startable = t.Parts[i].Startable && i == first
	}
}

// waitingRoom finds the next part of a sequence, so that students can sign in shortly before
// it begins. Its clock waits for nobody, and signing in would cost them time. The start
// itself is still refused until then.
func waitingRoom(tenant int, sessions []models.ExamSession, now time.Time) *models.ExamSession {
	var next *models.ExamSession
	for i := range sessions {
		s := &sessions[i]
		if s.TryoutID == nil || s.Status != models.SessionStatusTerjadwal && s.Status != models.SessionStatusAktif ||
			!s.WaktuMulai.After(now) || s.WaktuMulai.Sub(now) > sequenceEarly || (next != nil && !s.WaktuMulai.Before(next.WaktuMulai)) {
			continue
		}
		next = s
	}
	if next == nil {
		return nil
	}
	var sequential bool
	if err := db.DB.QueryRow(`SELECT berurutan FROM tryout WHERE id=? AND tenant_id=? AND deleted_at IS NULL`, *next.TryoutID, tenant).Scan(&sequential); err != nil || !sequential {
		return nil
	}
	return next
}

// shiftParts moves parts of a sequence along with the one before them.
func shiftParts(ctx context.Context, tx *sql.Tx, parts []tryoutPart, by time.Duration) error {
	for _, p := range parts {
		if _, err := tx.ExecContext(ctx, `UPDATE exam_session SET waktu_mulai=?,waktu_selesai=?,updated_at=CURRENT_TIMESTAMP WHERE id=?`,
			p.StartAt.Add(by).UTC().Format(sqliteTime), p.EndAt.Add(by).UTC().Format(sqliteTime), p.SessionID); err != nil {
			return err
		}
	}
	return nil
}

func refuseTakenToken(ctx context.Context, tx *sql.Tx, tenant int, t tryoutItem, start, end time.Time) error {
	taken, err := tokenTaken(ctx, tx, tenant, t.ID, t.Token, start, end)
	if err != nil {
		return err
	}
	if taken {
		return &quizRefusal{fiber.StatusConflict, "Token tryout ini dipakai jadwal lain setelah waktu ini. Ganti tokennya lebih dulu."}
	}
	return nil
}

// extendSequence gives the part at hand more time, also after a power cut outlasted it, and
// moves the parts after it.
func extendSequence(ctx context.Context, tx *sql.Tx, tenant int, t tryoutItem, at, minutes int) error {
	part, now := t.Parts[at], time.Now()
	if !part.Extendable {
		return &quizRefusal{fiber.StatusConflict, "Waktu hanya bisa ditambah untuk bagian yang sedang dikerjakan."}
	}
	end := part.EndAt
	if end.Before(now) {
		end = now.Truncate(time.Second)
	}
	end = end.Add(time.Duration(minutes) * time.Minute)
	by := end.Sub(part.EndAt)
	if err := refuseTakenToken(ctx, tx, tenant, t, part.StartAt, t.Parts[len(t.Parts)-1].EndAt.Add(by)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE exam_session SET waktu_selesai=?,durasi_menit=min(1440,?),updated_at=CURRENT_TIMESTAMP WHERE id=?`,
		end.UTC().Format(sqliteTime), part.Minutes+int((by+time.Minute-1)/time.Minute), part.SessionID); err != nil {
		return err
	}
	return shiftParts(ctx, tx, t.Parts[at+1:], by)
}

// startTryoutPart sets when the next part of a sequence begins. The parts after it follow.
func startTryoutPart(c *fiber.Ctx) error {
	id, _ := c.ParamsInt("id")
	session, _ := c.ParamsInt("session")
	var in struct {
		Minutes int `json:"minutes"`
	}
	if c.BodyParser(&in) != nil || in.Minutes < 0 || in.Minutes > sequenceDelay {
		return tryoutError(c, quizRefuse(fmt.Sprintf("Jarak ke waktu mulai diisi antara 0 dan %d menit.", sequenceDelay)))
	}
	tenant, _, _ := teachingActor(c)
	ctx := c.UserContext()
	err := changeTryout(ctx, tenant, id, func(tx *sql.Tx, t tryoutItem) error {
		at := slices.IndexFunc(t.Parts, func(p tryoutPart) bool { return p.SessionID == session })
		if at < 0 {
			return sql.ErrNoRows
		}
		if !t.Parts[at].Startable {
			return &quizRefusal{fiber.StatusConflict, "Waktu mulai hanya bisa diatur untuk bagian berikutnya, setelah bagian sebelumnya selesai."}
		}
		start := time.Now().Truncate(time.Second).Add(time.Duration(in.Minutes) * time.Minute)
		by := start.Sub(t.Parts[at].StartAt)
		if err := refuseTakenToken(ctx, tx, tenant, t, start, t.Parts[len(t.Parts)-1].EndAt.Add(by)); err != nil {
			return err
		}
		return shiftParts(ctx, tx, t.Parts[at:], by)
	})
	if err != nil {
		return tryoutError(c, err)
	}
	return utils.SuccessResponse(c, nil, "Waktu mulai diatur.")
}
