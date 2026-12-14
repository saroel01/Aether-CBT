package handlers

import (
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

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
		if !documents && (status == "selesai" || now.Before(start) || !now.Before(end)) {
			return denied()
		}
		c.Locals("staffing_id", id)
		c.Locals("room_id", room)
		c.Locals("session_id", session)
		return c.Next()
	}
}

// A participant without a room is assignable only when the wave has one explicit
// venue. Keep this predicate identical for monitoring, intervention, and reviews.
const teacherMembership = ` AND EXISTS(SELECT 1 FROM exam_session_kelas sk JOIN kelas k ON k.id=sk.kelas_id
 WHERE sk.session_id=? AND k.id=p.kelas_id AND k.tenant_id=p.tenant_id AND k.deleted_at IS NULL)
 AND (p.ruang_id=? OR (coalesce(p.ruang_id,0)=0 AND
 (SELECT count(*) FROM exam_session_ruang WHERE session_id=?)=1))`

func teacherRoom(c *fiber.Ctx) (int, int) {
	room, _ := c.Locals("room_id").(int)
	session, _ := c.Locals("session_id").(int)
	return room, session
}

func checkTeacherStudent(c *fiber.Ctx, student, session int) error {
	room, sid := teacherRoom(c)
	var one int
	if room <= 0 || sid <= 0 || sid != session || db.DB.QueryRow("SELECT 1 FROM peserta p WHERE p.tenant_id=? AND p.id=? AND p.deleted_at IS NULL"+teacherMembership, c.Locals("tenant_id"), student, sid, room, sid).Scan(&one) != nil {
		return fiber.NewError(403, "Peserta tidak terdaftar di ruang ini.")
	}
	return nil
}
