package handlers

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

type staffRoom struct {
	ID               int       `json:"id"`
	Session          int       `json:"session_id"`
	Room             int       `json:"room_id"`
	RoomName         string    `json:"room_name"`
	Exam             string    `json:"exam_name"`
	Wave             string    `json:"wave"`
	Subject          string    `json:"subject"`
	Start            time.Time `json:"start_at"`
	End              time.Time `json:"end_at"`
	Status           string    `json:"status"`
	First            int       `json:"teacher1_id"`
	Second           int       `json:"teacher2_id"`
	Name1            string    `json:"teacher1_name"`
	Name2            string    `json:"teacher2_name"`
	Code1            string    `json:"teacher1_code"`
	Code2            string    `json:"teacher2_code"`
	State            string    `json:"state"`
	Stale            bool      `json:"stale"`
	Inactive         bool      `json:"inactive"`
	Reason           string    `json:"reason,omitempty"`
	CanRequestChange bool      `json:"can_request_change"`
	PublishedBefore  bool      `json:"published_before,omitempty"`
	Scope            string    `json:"scope,omitempty"`
	examID           int
	classes, rooms   string
}

type staffDB interface {
	Query(string, ...any) (*sql.Rows, error)
}

// A teacher never receives the other rooms, draft names, or substitution reasons.
func readStaffing(q staffDB, tenant, session, teacher int) ([]staffRoom, error) {
	sqlText := `SELECT coalesce(i.id,0),w.session_id,w.room_id,w.room_name,w.exam_name,w.wave,w.subject,w.start_at,w.end_at,w.status,
 coalesce(i.teacher1_id,0),coalesce(i.teacher2_id,0),coalesce(i.teacher1_name,''),coalesce(i.teacher2_name,''),
 coalesce(i.teacher1_code,''),coalesce(i.teacher2_code,''),
 coalesce(i.state,''), i.id IS NOT NULL AND (i.class_ids<>w.class_ids OR i.room_ids<>w.room_ids OR i.start_at<>w.start_at
 OR i.end_at<>w.end_at OR i.exam_id<>w.exam_id OR w.status='draft' AND i.state='published'),
 (i.teacher1_id IS NOT NULL AND t1.id IS NULL) OR (i.teacher2_id IS NOT NULL AND t2.id IS NULL),
 coalesce(i.reason,''),w.exam_id,w.class_ids,w.room_ids,
 EXISTS(SELECT 1 FROM invigilation old WHERE old.tenant_id=w.tenant_id AND old.session_id=w.session_id AND old.state='published')
 FROM staffing_wave w LEFT JOIN invigilation i ON i.session_id=w.session_id AND i.room_id=w.room_id AND i.tenant_id=w.tenant_id AND i.state<>'replaced'
 LEFT JOIN teacher_account t1 ON t1.id=i.teacher1_id AND t1.tenant_id=w.tenant_id AND t1.active=1 AND t1.deleted_at IS NULL
 LEFT JOIN teacher_account t2 ON t2.id=i.teacher2_id AND t2.tenant_id=w.tenant_id AND t2.active=1 AND t2.deleted_at IS NULL
 WHERE w.tenant_id=? AND (?=0 OR w.session_id=?)`
	args := []any{tenant, session, session}
	if teacher != 0 {
		sqlText += " AND i.state='published' AND ? IN (t1.id,t2.id)"
		args = append(args, teacher)
	}
	rows, err := q.Query(sqlText+" ORDER BY julianday(w.start_at), w.session_id, w.room_name COLLATE NOCASE, w.room_id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []staffRoom{}
	for rows.Next() {
		var r staffRoom
		if err = rows.Scan(&r.ID, &r.Session, &r.Room, &r.RoomName, &r.Exam, &r.Wave, &r.Subject, &r.Start, &r.End, &r.Status, &r.First, &r.Second, &r.Name1, &r.Name2, &r.Code1, &r.Code2, &r.State, &r.Stale, &r.Inactive, &r.Reason, &r.examID, &r.classes, &r.rooms, &r.PublishedBefore); err != nil {
			return nil, err
		}
		if teacher != 0 {
			if r.Stale {
				continue
			}
			r.Reason = ""
			r.PublishedBefore = false
		} else {
			key := fmt.Sprintf("%d:%d:%d:%d:%s:%s:%s:%s", tenant, r.Session, r.examID, r.Room, r.classes, r.rooms, r.Start.UTC().Format(time.RFC3339Nano), r.End.UTC().Format(time.RFC3339Nano))
			r.Scope = fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
		}
		list = append(list, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Keep room order naturally sorted (1, 2, ..., 10) across staffing forms,
	// Jadwal Saya, and printed schedule PDFs.
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if !a.Start.Equal(b.Start) {
			return a.Start.Before(b.Start)
		}
		if a.Session != b.Session {
			return a.Session < b.Session
		}
		if schoolRoomLess(a.RoomName, b.RoomName) {
			return true
		}
		if schoolRoomLess(b.RoomName, a.RoomName) {
			return false
		}
		return a.Room < b.Room
	})
	return list, nil
}

type personalPiket struct {
	Session  int       `json:"session_id"`
	Exam     string    `json:"exam_name"`
	Wave     string    `json:"wave"`
	Subject  string    `json:"subject"`
	Start    time.Time `json:"start_at"`
	End      time.Time `json:"end_at"`
	Status   string    `json:"status"`
	First    int       `json:"teacher1_id"`
	Second   int       `json:"teacher2_id"`
	Name1    string    `json:"teacher1_name"`
	Name2    string    `json:"teacher2_name"`
	Inactive bool      `json:"inactive"`
}

func readPersonalPiket(q staffDB, tenant, teacher int) ([]personalPiket, error) {
	// Choose one representative slot for metadata. Piket stays one entry per
	// session, and deliberately has no room or invigilation credential.
	rows, err := q.Query(`SELECT p.session_id,w.exam_name,w.wave,w.subject,w.start_at,w.end_at,w.status,
 COALESCE(p.teacher1_id,0),COALESCE(p.teacher2_id,0),p.teacher1_name,p.teacher2_name,
 (p.teacher1_id IS NOT NULL AND t1.id IS NULL) OR (p.teacher2_id IS NOT NULL AND t2.id IS NULL)
 FROM invigilation_piket p
 JOIN staffing_wave w ON w.tenant_id=p.tenant_id AND w.session_id=p.session_id
   AND w.room_id=(SELECT MIN(v.room_id) FROM published_staffing v
                  WHERE v.tenant_id=p.tenant_id AND v.session_id=p.session_id)
 LEFT JOIN teacher_account t1 ON t1.id=p.teacher1_id AND t1.tenant_id=p.tenant_id AND t1.active=1 AND t1.deleted_at IS NULL
 LEFT JOIN teacher_account t2 ON t2.id=p.teacher2_id AND t2.tenant_id=p.tenant_id AND t2.active=1 AND t2.deleted_at IS NULL
 WHERE p.tenant_id=? AND ? IN(t1.id,t2.id)
 ORDER BY julianday(w.start_at), w.session_id`, tenant, teacher)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []personalPiket{}
	for rows.Next() {
		var p personalPiket
		if err := rows.Scan(&p.Session, &p.Exam, &p.Wave, &p.Subject, &p.Start, &p.End, &p.Status, &p.First, &p.Second, &p.Name1, &p.Name2, &p.Inactive); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func MySchedule(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	tenant, user := c.Locals("tenant_id").(int), c.Locals("user_id").(int)
	if user < 1 {
		return utils.ErrorResponse(c, 403, "Akun guru tidak tersedia.")
	}
	rs, err := readStaffing(db.DB, tenant, 0, user)
	if err != nil {
		return staffError(c)
	}
	if len(rs) > 0 {
		slots, err := changeSlots(db.DB, tenant, user, 0)
		if err != nil {
			return staffError(c)
		}
		for i := range rs {
			slot, ok := slots[rs[i].ID]
			rs[i].CanRequestChange = ok && slot.Open == 0
		}
	}
	piket, err := readPersonalPiket(db.DB, tenant, user)
	if err != nil {
		return staffError(c)
	}
	return utils.SuccessResponse(c, fiber.Map{"rooms": rs, "piket": piket, "now": time.Now()}, "OK")
}

func AdminStaffing(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	rs, err := readStaffing(db.DB, c.Locals("tenant_id").(int), 0, 0)
	if err != nil {
		return staffError(c)
	}
	return utils.SuccessResponse(c, fiber.Map{"rooms": rs, "now": time.Now()}, "OK")
}

type staffChoice struct {
	Scope  string `json:"scope"`
	ID     int    `json:"id"`
	Room   int    `json:"room_id"`
	First  int    `json:"teacher1_id"`
	Second int    `json:"teacher2_id"`
}

// seated moves a lone supervisor to the first seat, where every reader expects one.
func (c staffChoice) seated() staffChoice {
	if c.First <= 0 {
		c.First, c.Second = c.Second, 0
	}
	return c
}

func SaveStaffing(c *fiber.Ctx) error {
	var in struct {
		Session int           `json:"session_id"`
		Publish bool          `json:"publish"`
		Reason  string        `json:"reason"`
		Rooms   []staffChoice `json:"rooms"`
	}
	bad := func(s string) error { return utils.ErrorResponse(c, 400, s) }
	conflict := func(s string) error { return utils.ErrorResponse(c, 409, s) }
	if c.BodyParser(&in) != nil || in.Session <= 0 || len(in.Rooms) == 0 {
		return bad("Pilih gelombang dan ruang ujian.")
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if utf8.RuneCountInString(in.Reason) > 250 {
		return bad("Batasi alasan perubahan hingga 250 karakter.")
	}
	tenant, actor := c.Locals("tenant_id").(int), c.Locals("user_id").(int)
	staffLock.Lock()
	defer staffLock.Unlock()
	tx, err := db.DB.Begin()
	if err != nil {
		return staffError(c)
	}
	defer tx.Rollback()
	// Acquire SQLite's writer lock before reading effective rooms or conflicts.
	if _, err = tx.Exec("UPDATE invigilation SET state=state WHERE id=-1"); err != nil {
		return conflict("Jadwal sedang diperbarui. Coba lagi.")
	}
	rooms, err := readStaffing(tx, tenant, in.Session, 0)
	if err != nil {
		return staffError(c)
	}
	if len(rooms) == 0 || len(rooms) != len(in.Rooms) {
		return bad("Sertakan semua ruang yang digunakan gelombang ini.")
	}
	w := rooms[0]
	if !w.Start.Before(w.End) || !time.Now().Before(w.End) || w.Status == "selesai" {
		return conflict("Gelombang sudah berakhir. Jadwal tidak bisa diubah.")
	}
	if in.Publish && w.Status == "draft" {
		return bad("Jadwalkan gelombang ujian sebelum menerbitkan jadwal pengawas.")
	}
	choices := map[int]staffChoice{}
	for _, r := range in.Rooms {
		if _, ok := choices[r.Room]; ok {
			return bad("Setiap ruang hanya boleh muncul satu kali.")
		}
		choices[r.Room] = r.seated()
	}
	var published int
	if tx.QueryRow("SELECT count(*) FROM invigilation WHERE tenant_id=? AND session_id=? AND state='published'", tenant, in.Session).Scan(&published) != nil {
		return staffError(c)
	}
	if published != 0 && !in.Publish {
		return conflict("Jadwal sudah terbit. Simpan sebagai perubahan jadwal.")
	}
	names := map[int]string{}
	codes := map[int]string{}
	keep := map[int]bool{}
	for _, r := range rooms {
		pair, ok := choices[r.Room]
		if !ok || r.ID != pair.ID || (pair.Scope != "" && pair.Scope != r.Scope) {
			return conflict("Penugasan telah berubah. Muat ulang jadwal.")
		}
		if r.State == "published" && !r.Stale && pair.First == r.First && pair.Second == r.Second {
			keep[r.ID] = true
		}
		if in.Publish && pair.First <= 0 {
			return bad("Pilih pengawas untuk " + r.RoomName + ".")
		}
		for _, who := range []int{pair.First, pair.Second} {
			if who == 0 {
				continue
			}
			if n, used := names[who]; used {
				return conflict(n + " sudah bertugas di gelombang ini.")
			}
			var name, code string
			if err := tx.QueryRow("SELECT name,coalesce(code,'') FROM teacher_account WHERE tenant_id=? AND id=? AND active=1 AND deleted_at IS NULL", tenant, who).Scan(&name, &code); err != nil {
				if err == sql.ErrNoRows {
					return bad("Pilih guru yang aktif di sekolah ini.")
				}
				return staffError(c)
			}
			names[who] = name
			codes[who] = code
		}
	}
	if published > len(keep) && in.Reason == "" {
		return bad("Tuliskan alasan perubahan jadwal.")
	}
	if in.Publish {
		// Decode datetimes before comparison: RFC3339 offsets and SQLite UTC strings
		// can sort differently in SQL. Touching half-open intervals do not collide.
		conflicts, err := tx.Query(`SELECT teacher1_id,coalesce(teacher2_id,0),room_name,start_at,end_at FROM invigilation i
   WHERE i.tenant_id=? AND i.session_id<>? AND i.state='published'
   AND EXISTS(SELECT 1 FROM exam_session s WHERE s.tenant_id=i.tenant_id AND s.id=i.session_id AND s.deleted_at IS NULL AND s.status<>'selesai')`, tenant, in.Session)
		if err != nil {
			return staffError(c)
		}
		defer conflicts.Close()
		for conflicts.Next() {
			var a, b int
			var label string
			var start, end time.Time
			if conflicts.Scan(&a, &b, &label, &start, &end) != nil {
				return staffError(c)
			}
			if start.Before(w.End) && w.Start.Before(end) {
				for _, who := range []int{a, b} {
					if n, ok := names[who]; ok {
						return conflict(fmt.Sprintf("%s sudah bertugas di %s pada jam yang sama.", n, label))
					}
				}
			}
		}
		if conflicts.Err() != nil {
			return staffError(c)
		}
		conflicts.Close()
		piketConflicts, err := tx.Query(`SELECT coalesce(p.teacher1_id,0),coalesce(p.teacher2_id,0),s.waktu_mulai,s.waktu_selesai
   FROM invigilation_piket p JOIN exam_session s ON s.id=p.session_id AND s.tenant_id=p.tenant_id
   WHERE p.tenant_id=? AND s.deleted_at IS NULL AND s.status<>'selesai'`, tenant)
		if err != nil {
			return staffError(c)
		}
		defer piketConflicts.Close()
		for piketConflicts.Next() {
			var a, b int
			var start, end time.Time
			if piketConflicts.Scan(&a, &b, &start, &end) != nil {
				return staffError(c)
			}
			if start.Before(w.End) && w.Start.Before(end) {
				for _, who := range []int{a, b} {
					if n, ok := names[who]; ok {
						return conflict(fmt.Sprintf("%s sudah bertugas piket pada jam yang sama.", n))
					}
				}
			}
		}
		if piketConflicts.Err() != nil {
			return staffError(c)
		}
		piketConflicts.Close()
	}
	// Retain unchanged published room IDs so a substitution in one room never
	// revokes another room's document or open browser tab.
	current, err := tx.Query("SELECT id FROM invigilation WHERE tenant_id=? AND session_id=? AND state<>'replaced'", tenant, in.Session)
	if err != nil {
		return staffError(c)
	}
	defer current.Close()
	var retire []int
	for current.Next() {
		var id int
		if current.Scan(&id) != nil {
			return staffError(c)
		}
		if !keep[id] {
			retire = append(retire, id)
		}
	}
	if current.Err() != nil {
		return staffError(c)
	}
	current.Close()
	for _, id := range retire {
		if _, err := tx.Exec("UPDATE invigilation SET state='replaced', replaced_by=?, replaced_at=CURRENT_TIMESTAMP WHERE id=?", actor, id); err != nil {
			return staffError(c)
		}
	}
	state := "draft"
	if in.Publish {
		state = "published"
	}
	for _, r := range rooms {
		if keep[r.ID] {
			// Allow filling a previously missing code snapshot without revoking the
			// active assignment ID or mutating an already-snapshotted non-empty code.
			if r.Code1 == "" && codes[r.First] != "" {
				if _, err := tx.Exec("UPDATE invigilation SET teacher1_code=? WHERE id=? AND teacher1_code=''", codes[r.First], r.ID); err != nil {
					return staffError(c)
				}
			}
			if r.Code2 == "" && codes[r.Second] != "" {
				if _, err := tx.Exec("UPDATE invigilation SET teacher2_code=? WHERE id=? AND teacher2_code=''", codes[r.Second], r.ID); err != nil {
					return staffError(c)
				}
			}
			continue
		}
		pair := choices[r.Room]
		// Copy the stored times verbatim. Drivers can change offsets on a time.Time round-trip.
		res, err := tx.Exec(`INSERT INTO invigilation(tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,
  room_name,exam_name,subject,wave,teacher1_id,teacher2_id,teacher1_name,teacher2_name,teacher1_code,teacher2_code,state,reason,created_by)
  SELECT tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,
  NULLIF(?,0),NULLIF(?,0),?,?,?,?,?,?,? FROM staffing_wave WHERE tenant_id=? AND session_id=? AND room_id=?`,
			pair.First, pair.Second, names[pair.First], names[pair.Second], codes[pair.First], codes[pair.Second], state, in.Reason, actor, tenant, in.Session, r.Room)
		if err != nil {
			return staffError(c)
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return conflict("Daftar ruang berubah. Muat ulang jadwal.")
		}
	}
	if err := tx.Commit(); err != nil {
		return staffError(c)
	}
	return utils.SuccessResponse(c, fiber.Map{"state": state}, "Jadwal pengawas tersimpan.")
}
