package handlers

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// Teachers confirm the labels visible on their current schedules, even if a
// school renamed a room after publication. Preserve those labels for history.
type changeLabels struct {
	Exam    string `json:"exam_name"`
	Subject string `json:"subject"`
	Wave    string `json:"session_name"`
	Room    string `json:"room_name"`
}

type staffingChange struct {
	ID         int `json:"id"`
	Assignment int `json:"assignment_id"`
	Session    int `json:"session_id"`
	changeLabels
	Start                time.Time `json:"start_time"`
	End                  time.Time `json:"end_time"`
	Requester            int       `json:"requester_teacher_id"`
	RequesterName        string    `json:"requester_name"`
	RequesterCode        string    `json:"requester_code"`
	Replacement          int       `json:"replacement_teacher_id"`
	ReplacementName      string    `json:"replacement_name"`
	ReplacementCode      string    `json:"replacement_code"`
	Reason               string    `json:"reason"`
	Status               string    `json:"status"`
	Actions              []string  `json:"available_actions"`
	Unavailable          string    `json:"unavailable_reason,omitempty"`
	Created              time.Time `json:"created_at"`
	packageID, subjectID int
}

type changeSlot struct {
	First, Second, Package, SubjectID, Open int
	changeLabels
	Start, End time.Time
}

// Shared eligibility for personal schedules, the candidate picker and both
// confirmations. Only published assignments with no exam activity qualify.
func changeSlots(q staffDB, tenant, teacher, assignment int) (map[int]changeSlot, error) {
	rows, err := q.Query(`SELECT id,teacher1_id,teacher2_id,start_at,end_at,soal_package_id,mapel_id,coalesce(open_request_id,0),room_name,exam_name,subject,wave
 FROM staffing_change_slots WHERE tenant_id=? AND (?=0 OR ? IN(teacher1_id,teacher2_id)) AND (?=0 OR id=?)`, tenant, teacher, teacher, assignment, assignment)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	slots := map[int]changeSlot{}
	now := time.Now()
	for rows.Next() {
		var id int
		var r changeSlot
		if err := rows.Scan(&id, &r.First, &r.Second, &r.Start, &r.End, &r.Package, &r.SubjectID, &r.Open, &r.Room, &r.Exam, &r.Subject, &r.Wave); err != nil {
			return nil, err
		}
		if now.Before(r.Start) && r.Start.Before(r.End) {
			slots[id] = r
		}
	}
	return slots, rows.Err()
}

type changeCandidate struct {
	ID   int    `json:"id"`
	Name string `json:"full_name"`
	Code string `json:"code"`
}
type dutyPeriod struct{ start, end time.Time }
type changeRoster struct {
	active []schoolPiketTeacher
	busy   map[int][]dutyPeriod
}

// Compare instants in Go, not timestamp strings with different UTC offsets.
// The source assignment excludes both its teachers from the picker.
func readChangeRoster(tx *sql.Tx, tenant int) (changeRoster, error) {
	var r changeRoster
	var err error
	r.active, err = activeTeachersForSchedule(tx, tenant)
	if err != nil {
		return r, err
	}
	// Names are the only visible identifier when a teacher has no code.
	// Do not offer indistinguishable accounts, even if only one is free.
	key := func(t schoolPiketTeacher) string { return strings.ToLower(strings.Join(strings.Fields(t.Name), " ")) }
	names := make(map[string]int)
	for _, t := range r.active {
		names[key(t)]++
	}
	r.active = slices.DeleteFunc(r.active, func(t schoolPiketTeacher) bool { return t.Code == "" && names[key(t)] > 1 })
	rows, err := tx.Query(`SELECT i.teacher1_id,i.teacher2_id,i.start_at,i.end_at FROM invigilation i
 JOIN exam_session s ON s.id=i.session_id AND s.tenant_id=i.tenant_id
 WHERE i.tenant_id=? AND i.state='published' AND s.deleted_at IS NULL AND s.status NOT IN ('selesai','dibatalkan')
 UNION ALL
 SELECT coalesce(p.teacher1_id,0),coalesce(p.teacher2_id,0),s.waktu_mulai,s.waktu_selesai FROM invigilation_piket p
 JOIN exam_session s ON s.id=p.session_id AND s.tenant_id=p.tenant_id
 WHERE p.tenant_id=? AND s.deleted_at IS NULL AND s.status NOT IN ('selesai','dibatalkan')`, tenant, tenant)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	r.busy = map[int][]dutyPeriod{}
	for rows.Next() {
		var a, b int
		var period dutyPeriod
		if err := rows.Scan(&a, &b, &period.start, &period.end); err != nil {
			return r, err
		}
		for _, who := range []int{a, b} {
			if who > 0 {
				r.busy[who] = append(r.busy[who], period)
			}
		}
	}
	return r, rows.Err()
}

func (r changeRoster) free(slot changeSlot, id int) bool {
	if id == slot.First || id == slot.Second {
		return false
	}
	for _, p := range r.busy[id] {
		if p.start.Before(slot.End) && slot.Start.Before(p.end) {
			return false
		}
	}
	return true
}

func (r changeRoster) replacement(slot changeSlot, id int) (schoolPiketTeacher, string) {
	for _, t := range r.active {
		if t.ID == id {
			if !r.free(slot, id) {
				return t, "Guru pengganti sudah bertugas pada jam ini."
			}
			return t, ""
		}
	}
	return schoolPiketTeacher{}, "Guru pengganti tidak tersedia."
}

const staleChange = "Jadwal sudah berubah, terkunci, atau ujian sudah dimulai."

func staffingChangeCandidates(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	id := c.QueryInt("assignment_id")
	if id <= 0 {
		return utils.ErrorResponse(c, 400, "Pilih jadwal mengawas.")
	}
	tenant, actor := c.Locals("tenant_id").(int), c.Locals("user_id").(int)
	tx, err := db.DB.Begin()
	if err != nil {
		return staffError(c)
	}
	defer tx.Rollback()
	slots, err := changeSlots(tx, tenant, actor, id)
	if err != nil {
		return staffError(c)
	}
	slot, ok := slots[id]
	if !ok {
		return utils.ErrorResponse(c, 409, staleChange)
	}
	if slot.Open != 0 {
		return utils.ErrorResponse(c, 409, "Sudah ada permintaan untuk jadwal ini.")
	}
	roster, err := readChangeRoster(tx, tenant)
	if err != nil {
		return staffError(c)
	}
	candidates := []changeCandidate{}
	for _, t := range roster.active {
		if roster.free(slot, t.ID) {
			candidates = append(candidates, changeCandidate(t))
		}
	}
	return utils.SuccessResponse(c, candidates, "OK")
}

func (ch *staffingChange) actions(admin bool, actor int) {
	ch.Actions = []string{}
	switch ch.Status {
	case "pending_teacher", "pending_admin":
		if admin {
			if ch.Status == "pending_admin" {
				ch.Actions = []string{"approve", "reject"}
			}
		} else if actor == ch.Requester {
			ch.Actions = []string{"cancel"}
		} else if actor == ch.Replacement && ch.Status == "pending_teacher" {
			ch.Actions = []string{"accept", "decline"}
		}
	}
	if ch.Unavailable != "" {
		ch.Actions = slices.DeleteFunc(ch.Actions, func(a string) bool { return a == "accept" || a == "approve" })
	}
}

func listStaffingChanges(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	tenant, actor := c.Locals("tenant_id").(int), c.Locals("user_id").(int)
	admin := c.Locals("role") == "admin" || c.Locals("role") == "superadmin"
	tx, err := db.DB.Begin()
	if err != nil {
		return staffError(c)
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT c.id,i.id,i.session_id,c.exam_name,c.subject,c.wave,c.room_name,i.start_at,i.end_at,
 c.requester_teacher_id,CASE WHEN i.teacher1_id=c.requester_teacher_id THEN i.teacher1_name ELSE i.teacher2_name END,
 CASE WHEN i.teacher1_id=c.requester_teacher_id THEN i.teacher1_code ELSE i.teacher2_code END,
 c.replacement_teacher_id,c.replacement_name,c.replacement_code,c.reason,c.status,c.created_at,c.package_id,c.mapel_id
 FROM staffing_change c JOIN invigilation i ON i.id=c.assignment_id AND i.tenant_id=c.tenant_id
 WHERE c.tenant_id=? AND (? OR ? IN(c.requester_teacher_id,c.replacement_teacher_id))
 ORDER BY c.status IN ('pending_admin','pending_teacher') DESC,c.id DESC`, tenant, admin, actor)
	if err != nil {
		return staffError(c)
	}
	defer rows.Close()
	list := []staffingChange{}
	for rows.Next() {
		var ch staffingChange
		if rows.Scan(&ch.ID, &ch.Assignment, &ch.Session, &ch.Exam, &ch.Subject, &ch.Wave, &ch.Room, &ch.Start, &ch.End, &ch.Requester, &ch.RequesterName, &ch.RequesterCode, &ch.Replacement, &ch.ReplacementName, &ch.ReplacementCode, &ch.Reason, &ch.Status, &ch.Created, &ch.packageID, &ch.subjectID) != nil {
			return staffError(c)
		}
		list = append(list, ch)
	}
	if rows.Err() != nil {
		return staffError(c)
	}
	var slots map[int]changeSlot
	var roster changeRoster
	for i := range list {
		ch := &list[i]
		if ch.Status == "pending_teacher" || ch.Status == "pending_admin" {
			if slots == nil {
				slots, err = changeSlots(tx, tenant, 0, 0)
				if err != nil {
					return staffError(c)
				}
				roster, err = readChangeRoster(tx, tenant)
				if err != nil {
					return staffError(c)
				}
			}
			_, ch.Unavailable = ch.validate(slots[ch.Assignment], roster)
		}
		ch.actions(admin, actor)
	}
	return utils.SuccessResponse(c, list, "OK")
}

func (ch staffingChange) validate(slot changeSlot, roster changeRoster) (schoolPiketTeacher, string) {
	if slot.Open != ch.ID || (slot.First != ch.Requester && slot.Second != ch.Requester) || !time.Now().Before(slot.Start) || slot.Package != ch.packageID || slot.SubjectID != ch.subjectID ||
		slot.changeLabels != ch.changeLabels {
		return schoolPiketTeacher{}, staleChange
	}
	target, msg := roster.replacement(slot, ch.Replacement)
	if msg == "" && (target.Name != ch.ReplacementName || target.Code != ch.ReplacementCode) {
		return schoolPiketTeacher{}, "Nama atau kode guru pengganti berubah. Ajukan permintaan baru."
	}
	return target, msg
}

// Serialize with SaveStaffing and delegated classroom operations. Lock SQLite
// before reading the slot so other server processes cannot race a decision.
func lockChange() (*sql.Tx, error) {
	tx, err := db.DB.Begin()
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec("UPDATE invigilation SET state=state WHERE id=-1"); err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func createStaffingChange(c *fiber.Ctx) error {
	var in struct {
		Assignment  int    `json:"assignment_id"`
		Replacement int    `json:"replacement_teacher_id"`
		Reason      string `json:"reason"`
	}
	if len(c.Body()) > 4096 || c.BodyParser(&in) != nil || in.Assignment <= 0 || in.Replacement <= 0 {
		return utils.ErrorResponse(c, 400, "Pilih jadwal dan guru pengganti.")
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if utf8.RuneCountInString(in.Reason) > 250 {
		return utils.ErrorResponse(c, 400, "Batasi alasan hingga 250 karakter.")
	}
	tenant, actor := c.Locals("tenant_id").(int), c.Locals("user_id").(int)
	staffLock.Lock()
	defer staffLock.Unlock()
	tx, err := lockChange()
	if err != nil {
		return staffError(c)
	}
	defer tx.Rollback()
	slots, err := changeSlots(tx, tenant, actor, in.Assignment)
	if err != nil {
		return staffError(c)
	}
	slot, ok := slots[in.Assignment]
	if !ok {
		return utils.ErrorResponse(c, 409, staleChange)
	}
	if slot.Open != 0 {
		return utils.ErrorResponse(c, 409, "Sudah ada permintaan untuk jadwal ini.")
	}
	roster, err := readChangeRoster(tx, tenant)
	if err != nil {
		return staffError(c)
	}
	target, msg := roster.replacement(slot, in.Replacement)
	if msg != "" {
		return utils.ErrorResponse(c, 409, msg)
	}
	res, err := tx.Exec(`INSERT INTO staffing_change(tenant_id,assignment_id,requester_teacher_id,replacement_teacher_id,package_id,mapel_id,replacement_name,replacement_code,reason,room_name,exam_name,subject,wave)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, tenant, in.Assignment, actor, target.ID, slot.Package, slot.SubjectID, target.Name, target.Code, in.Reason, slot.Room, slot.Exam, slot.Subject, slot.Wave)
	if err != nil {
		return staffError(c)
	}
	id, err := res.LastInsertId()
	if err != nil || tx.Commit() != nil {
		return staffError(c)
	}
	return utils.SuccessResponse(c, fiber.Map{"id": id, "status": "pending_teacher"}, "Permintaan dikirim.")
}

func decideStaffingChange(c *fiber.Ctx) error {
	var in struct {
		Decision string `json:"decision"`
	}
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 || len(c.Body()) > 512 || c.BodyParser(&in) != nil {
		return utils.ErrorResponse(c, 400, "Periksa pilihan Anda.")
	}
	tenant, actor := c.Locals("tenant_id").(int), c.Locals("user_id").(int)
	admin := c.Locals("role") == "admin" || c.Locals("role") == "superadmin"
	staffLock.Lock()
	defer staffLock.Unlock()
	tx, err := lockChange()
	if err != nil {
		return staffError(c)
	}
	defer tx.Rollback()
	ch := staffingChange{ID: id}
	err = tx.QueryRow(`SELECT assignment_id,requester_teacher_id,replacement_teacher_id,status,package_id,mapel_id,replacement_name,replacement_code,room_name,exam_name,subject,wave
 FROM staffing_change WHERE tenant_id=? AND id=? AND (? OR ? IN(requester_teacher_id,replacement_teacher_id))`, tenant, id, admin, actor).Scan(&ch.Assignment, &ch.Requester, &ch.Replacement, &ch.Status, &ch.packageID, &ch.subjectID, &ch.ReplacementName, &ch.ReplacementCode, &ch.Room, &ch.Exam, &ch.Subject, &ch.Wave)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 404, "Permintaan tidak ditemukan.")
	}
	if err != nil {
		return staffError(c)
	}
	ch.actions(admin, actor)
	if !slices.Contains(ch.Actions, in.Decision) {
		return utils.ErrorResponse(c, 409, "Keputusan ini tidak tersedia. Muat ulang daftar.")
	}
	var newAssignment *int64
	var adminID *int
	if in.Decision == "approve" || in.Decision == "accept" {
		slots, err := changeSlots(tx, tenant, 0, ch.Assignment)
		if err != nil {
			return staffError(c)
		}
		roster, err := readChangeRoster(tx, tenant)
		if err != nil {
			return staffError(c)
		}
		target, msg := ch.validate(slots[ch.Assignment], roster)
		if msg != "" {
			return utils.ErrorResponse(c, 409, msg)
		}
		if in.Decision == "approve" {
			newID, err := ch.publish(tx, tenant, actor, target)
			newAssignment = &newID
			if err != nil {
				return staffError(c)
			}
		}
	}
	if admin {
		adminID = &actor
	}
	status := map[string]string{"accept": "pending_admin", "decline": "declined", "cancel": "cancelled", "approve": "approved", "reject": "rejected"}[in.Decision]
	res, err := tx.Exec(`UPDATE staffing_change SET status=?,admin_id=?,new_assignment_id=?,
 teacher_decided_at=CASE WHEN ? IN ('pending_admin','declined') THEN CURRENT_TIMESTAMP ELSE teacher_decided_at END,
 resolved_at=CASE WHEN ?<>'pending_admin' THEN CURRENT_TIMESTAMP END
 WHERE tenant_id=? AND id=? AND status=?`, status, adminID, newAssignment, status, status, tenant, id, ch.Status)
	if err != nil {
		return staffError(c)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return utils.ErrorResponse(c, 409, "Permintaan sudah diproses.")
	}
	if tx.Commit() != nil {
		return staffError(c)
	}
	return utils.SuccessResponse(c, fiber.Map{"id": id, "status": status}, "Keputusan tersimpan.")
}

func (ch staffingChange) publish(tx *sql.Tx, tenant, actor int, target schoolPiketTeacher) (int64, error) {
	res, err := tx.Exec(`UPDATE invigilation SET state='replaced',replaced_by=?,replaced_at=CURRENT_TIMESTAMP
 WHERE tenant_id=? AND id=? AND state='published' AND ? IN(teacher1_id,teacher2_id)`, actor, tenant, ch.Assignment, ch.Requester)
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return 0, fmt.Errorf("expected one assignment to retire")
	}
	// Copy the partner's published identity and timestamps verbatim, preserving
	// signed document references and all unrelated room IDs.
	res, err = tx.Exec(`INSERT INTO invigilation(tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,
 room_name,exam_name,subject,wave,teacher1_id,teacher2_id,teacher1_name,teacher2_name,teacher1_code,teacher2_code,state,reason,created_by)
 SELECT tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,?,?,?,?,
 CASE WHEN teacher1_id=? THEN ? ELSE teacher1_id END,CASE WHEN teacher2_id=? THEN ? ELSE teacher2_id END,
 CASE WHEN teacher1_id=? THEN ? ELSE teacher1_name END,CASE WHEN teacher2_id=? THEN ? ELSE teacher2_name END,
 CASE WHEN teacher1_id=? THEN ? ELSE teacher1_code END,CASE WHEN teacher2_id=? THEN ? ELSE teacher2_code END,
 'published','Pergantian atas permintaan pengawas',? FROM invigilation WHERE tenant_id=? AND id=?`,
		ch.Room, ch.Exam, ch.Subject, ch.Wave,
		ch.Requester, target.ID, ch.Requester, target.ID, ch.Requester, target.Name, ch.Requester, target.Name,
		ch.Requester, target.Code, ch.Requester, target.Code, actor, tenant, ch.Assignment)
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return 0, fmt.Errorf("expected one published assignment")
	}
	return res.LastInsertId()
}
