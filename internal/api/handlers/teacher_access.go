package handlers

import (
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// roomAfterEnd is how long a supervisor still sees the room after the exam ended: until the
// answers of devices that never handed in were collected, and late ones could be decided.
const roomAfterEnd = 15 * time.Minute

// The client only chooses an assignment, never the actor, tenant, venue, or wave.
// A teacher's user_id continues to identify the person in action/audit records.
func StaffingAccess(documents bool) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if c.Locals("role") != "teacher" {
			return c.Next()
		}
		staffLock.RLock()
		defer staffLock.RUnlock()
		c.Set("Cache-Control", "private, no-store")
		denied := func() error { return utils.ErrorResponse(c, 403, "Ruang tidak tersedia. Periksa kembali jadwal Anda.") }
		id, err := strconv.Atoi(c.Get("X-Staffing-ID"))
		if err != nil || id <= 0 {
			return denied()
		}
		var room, session int
		var status string
		var start, end time.Time
		err = db.DB.QueryRow(`SELECT i.room_id,i.session_id,i.status,i.start_at,i.end_at
  FROM published_staffing i JOIN teacher_account a ON a.tenant_id=i.tenant_id
   AND a.id IN (i.teacher1_id,i.teacher2_id) AND a.active=1 AND a.deleted_at IS NULL
  WHERE i.id=? AND i.tenant_id=? AND a.id=?`, id, c.Locals("tenant_id"), c.Locals("user_id")).Scan(&room, &session, &status, &start, &end)
		if err != nil || room <= 0 || session <= 0 {
			return denied()
		}
		if c.QueryInt("room_id", room) != room || c.QueryInt("session_id", session) != session {
			return denied()
		}
		now := time.Now()
		if !documents && (status == "selesai" || now.Before(start) || !now.Before(end.Add(roomAfterEnd))) {
			return denied()
		}
		c.Locals("staffing_id", id)
		c.Locals("room_id", room)
		c.Locals("session_id", session)
		return c.Next()
	}
}

// A participant without a room is assignable only when the wave has one explicit
// venue. In a makeup sitting the named list decides. Keep this predicate identical
// for monitoring, intervention, and reviews; pass membershipArgs with it.
const teacherMembership = ` AND (EXISTS(SELECT 1 FROM exam_session_peserta sp JOIN exam_session g ON g.id=sp.session_id
 WHERE g.susulan_id=? AND g.deleted_at IS NULL AND sp.peserta_id=p.id AND sp.ruang_id=?)
 OR (EXISTS(SELECT 1 FROM exam_session_kelas sk JOIN kelas k ON k.id=sk.kelas_id
 WHERE sk.session_id=? AND k.id=p.kelas_id AND k.tenant_id=p.tenant_id AND k.deleted_at IS NULL
 AND NOT EXISTS(SELECT 1 FROM exam_elective_out x WHERE x.session_id=sk.session_id AND x.peserta_id=p.id))
 AND (p.ruang_id=? OR (coalesce(p.ruang_id,0)=0 AND
 (SELECT count(*) FROM exam_session_ruang WHERE session_id=?)=1))))`

// sittingSessions selects the assigned session and, for a makeup sitting, its siblings.
const sittingSessions = `(SELECT id FROM exam_session WHERE id=? OR susulan_id=?)`

func membershipArgs(session, room int) []any {
	return []any{session, room, session, room, session}
}

func teacherRoom(c *fiber.Ctx) (int, int) {
	room, _ := c.Locals("room_id").(int)
	session, _ := c.Locals("session_id").(int)
	return room, session
}

// quizMembership is the same predicate for a quiz: every student of it, whatever the room.
const quizMembership = ` AND EXISTS(SELECT 1 FROM exam_session s WHERE s.id=? AND ` + quizRoster + `)`

// teacherStudents limits a query on students p to those the teacher watches now, in their
// assigned room or in their own quiz.
func teacherStudents(c *fiber.Ctx) (session int, where string, args []any, ok bool) {
	room, session := teacherRoom(c)
	if c.Locals("quiz") != nil {
		return session, quizMembership, []any{session}, session > 0
	}
	return session, teacherMembership, membershipArgs(session, room), session > 0 && room > 0
}

func checkTeacherStudent(c *fiber.Ctx, student, session int) error {
	room, sid := teacherRoom(c)
	quiz := c.Locals("quiz") != nil
	denied := (room <= 0 && !quiz) || sid <= 0 || session <= 0 || (quiz && session != sid)
	if !denied && sid == session {
		var one int
		_, where, members, ok := teacherStudents(c)
		args := append([]any{c.Locals("tenant_id"), student}, members...)
		denied = !ok || db.DB.QueryRow("SELECT 1 FROM peserta p WHERE p.tenant_id=? AND p.id=? AND p.deleted_at IS NULL"+where, args...).Scan(&one) != nil
	} else if !denied {
		var one int
		denied = db.DB.QueryRow(`SELECT 1 FROM exam_session_peserta sp
 JOIN exam_session g ON g.id=sp.session_id AND g.deleted_at IS NULL
 JOIN peserta p ON p.id=sp.peserta_id AND p.tenant_id=g.tenant_id AND p.deleted_at IS NULL
 WHERE g.tenant_id=? AND g.id=? AND g.susulan_id=? AND sp.peserta_id=? AND sp.ruang_id=?`,
			c.Locals("tenant_id"), session, sid, student, room).Scan(&one) != nil
	}
	if denied {
		return fiber.NewError(403, "Peserta tidak terdaftar di ruang ini.")
	}
	return nil
}
