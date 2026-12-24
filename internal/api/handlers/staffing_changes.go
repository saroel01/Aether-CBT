package handlers

import (
	"cmp"
	"database/sql"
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
	Start                time.Time  `json:"start_time"`
	End                  time.Time  `json:"end_time"`
	Requester            int        `json:"requester_teacher_id"`
	RequesterName        string     `json:"requester_name"`
	RequesterCode        string     `json:"requester_code"`
	Replacement          int        `json:"replacement_teacher_id"`
	ReplacementName      string     `json:"replacement_name"`
	ReplacementCode      string     `json:"replacement_code"`
	Reason               string     `json:"reason"`
	Status               string     `json:"status"`
	Actions              []string   `json:"available_actions"`
	Unavailable          string     `json:"unavailable_reason,omitempty"`
	Created              time.Time  `json:"created_at"`
	Exchange             *changeLeg `json:"exchange,omitempty"`
	packageID, subjectID int
}

type changeLeg struct {
	Assignment int `json:"assignment_id"`
	Session    int `json:"session_id"`
	changeLabels
	Start                        time.Time `json:"start_time"`
	End                          time.Time `json:"end_time"`
	packageID, subjectID         int
	requesterName, requesterCode string
}
type changeSlot struct {
	ID, Session                             int
	First, Second, Package, SubjectID, Open int
	changeLabels
	Start, End time.Time
}

// Shared eligibility for personal schedules, the candidate picker and both
// confirmations. Only published assignments with no exam activity qualify.
func changeSlots(q staffDB, tenant, teacher, assignment int) (map[int]changeSlot, error) {
	rows, err := q.Query(`SELECT s.id,i.session_id,s.teacher1_id,s.teacher2_id,s.start_at,s.end_at,s.soal_package_id,s.mapel_id,coalesce(r.change_id,0),s.room_name,s.exam_name,s.subject,s.wave
 FROM staffing_change_slots s JOIN invigilation i ON i.id=s.id
 LEFT JOIN staffing_change_reservation r ON r.tenant_id=s.tenant_id AND r.assignment_id=s.id
 WHERE s.tenant_id=? AND (?=0 OR ? IN(s.teacher1_id,s.teacher2_id)) AND (?=0 OR s.id=?)`, tenant, teacher, teacher, assignment, assignment)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	slots := map[int]changeSlot{}
	now := time.Now()
	for rows.Next() {
		var r changeSlot
		if err := rows.Scan(&r.ID, &r.Session, &r.First, &r.Second, &r.Start, &r.End, &r.Package, &r.SubjectID, &r.Open, &r.Room, &r.Exam, &r.Subject, &r.Wave); err != nil {
			return nil, err
		}
		if now.Before(r.Start) && r.Start.Before(r.End) {
			slots[r.ID] = r
		}
	}
	return slots, rows.Err()
}

type changeCandidate struct {
	ID              int         `json:"id"`
	Name            string      `json:"full_name"`
	Code            string      `json:"code"`
	ExchangeOptions []changeLeg `json:"exchange_options,omitempty"`
}
type dutyPeriod struct {
	assignment int
	start, end time.Time
}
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
	rows, err := tx.Query(`SELECT i.id,i.teacher1_id,coalesce(i.teacher2_id,0),i.start_at,i.end_at FROM invigilation i
 JOIN exam_session s ON s.id=i.session_id AND s.tenant_id=i.tenant_id
 WHERE i.tenant_id=? AND i.state='published' AND s.deleted_at IS NULL AND s.status NOT IN ('selesai','dibatalkan')
 UNION ALL
 SELECT 0,coalesce(p.teacher1_id,0),coalesce(p.teacher2_id,0),s.waktu_mulai,s.waktu_selesai FROM invigilation_piket p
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
		if err := rows.Scan(&period.assignment, &a, &b, &period.start, &period.end); err != nil {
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

func (r changeRoster) free(slot changeSlot, id int, remove ...int) bool {
	if id == slot.First || id == slot.Second {
		return false
	}
	for _, p := range r.busy[id] {
		if !slices.Contains(remove, p.assignment) && p.start.Before(slot.End) && slot.Start.Before(p.end) {
			return false
		}
	}
	return true
}

func (r changeRoster) teacher(id int) (schoolPiketTeacher, bool) {
	for _, t := range r.active {
		if t.ID == id {
			return t, true
		}
	}
	return schoolPiketTeacher{}, false
}

func (r changeRoster) replacement(slot changeSlot, id int, removed ...int) (schoolPiketTeacher, string) {
	t, ok := r.teacher(id)
	if !ok {
		return t, "Guru pengganti tidak tersedia."
	}
	if !r.free(slot, id, removed...) {
		return t, "Guru pengganti sudah bertugas pada jam ini."
	}
	return t, ""
}

func (s changeSlot) has(teacher int) bool {
	return teacher > 0 && (s.First == teacher || s.Second == teacher)
}

func (s changeSlot) leg() changeLeg {
	return changeLeg{Assignment: s.ID, Session: s.Session, changeLabels: s.changeLabels, Start: s.Start, End: s.End, packageID: s.Package, subjectID: s.SubjectID}
}

func (r changeRoster) validatePair(original, back changeSlot, a, b int) string {
	if original.ID == 0 || back.ID == 0 || original.ID == back.ID || a == b || !original.has(a) || !back.has(b) || !time.Now().Before(original.Start) || !time.Now().Before(back.Start) {
		return staleChange
	}
	if original.Start.Before(back.End) && back.Start.Before(original.End) {
		return "Pilih dua jadwal yang tidak bertumpang tindih."
	}
	if _, ok := r.teacher(a); !ok {
		return "Akun guru yang mengajukan tidak tersedia untuk pertukaran."
	}
	if !r.free(original, b, original.ID, back.ID) || !r.free(back, a, original.ID, back.ID) {
		return "Salah satu guru sudah bertugas pada jam tersebut."
	}
	return ""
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
	kind := c.Query("kind")
	if kind != "" && kind != "exchange" {
		return utils.ErrorResponse(c, 400, "Jenis permintaan tidak dikenal.")
	}
	slotTeacher, slotID := actor, id
	if kind == "exchange" {
		slotTeacher, slotID = 0, 0
	}
	slots, err := changeSlots(tx, tenant, slotTeacher, slotID)
	if err != nil {
		return staffError(c)
	}
	slot, ok := slots[id]
	if !ok || !slot.has(actor) {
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
	if kind == "exchange" {
		options := make(map[int][]changeLeg)
		for _, back := range slots {
			if back.Open != 0 {
				continue
			}
			for _, b := range []int{back.First, back.Second} {
				if b > 0 && roster.validatePair(slot, back, actor, b) == "" {
					options[b] = append(options[b], back.leg())
				}
			}
		}
		for _, t := range roster.active {
			legs := options[t.ID]
			if len(legs) == 0 {
				continue
			}
			slices.SortFunc(legs, func(a, b changeLeg) int {
				if r := a.Start.Compare(b.Start); r != 0 {
					return r
				}
				return cmp.Compare(a.Assignment, b.Assignment)
			})
			candidates = append(candidates, changeCandidate{ID: t.ID, Name: t.Name, Code: t.Code, ExchangeOptions: legs})
		}
	} else {
		for _, t := range roster.active {
			if roster.free(slot, t.ID) {
				candidates = append(candidates, changeCandidate{ID: t.ID, Name: t.Name, Code: t.Code})
			}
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
	list, err := readStaffingChangeRows(tx, tenant, admin, actor, 0)
	if err != nil {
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
			_, ch.Unavailable = ch.validate(slots, roster)
		}
		ch.actions(admin, actor)
	}
	return utils.SuccessResponse(c, list, "OK")
}

func readStaffingChangeRows(tx *sql.Tx, tenant int, admin bool, actor, id int) ([]staffingChange, error) {
	rows, err := tx.Query(`SELECT c.id,i.id,i.session_id,c.exam_name,c.subject,c.wave,c.room_name,i.start_at,i.end_at,
 c.requester_teacher_id,CASE WHEN i.teacher1_id=c.requester_teacher_id THEN i.teacher1_name ELSE i.teacher2_name END,
 CASE WHEN i.teacher1_id=c.requester_teacher_id THEN i.teacher1_code ELSE i.teacher2_code END,
 c.replacement_teacher_id,c.replacement_name,c.replacement_code,c.reason,c.status,c.created_at,c.package_id,c.mapel_id,
 COALESCE(e.assignment_id,0),COALESCE(b.session_id,0),e.room_name,e.exam_name,e.subject,e.wave,b.start_at,b.end_at,e.package_id,e.mapel_id,e.requester_name,e.requester_code
 FROM staffing_change c JOIN invigilation i ON i.id=c.assignment_id AND i.tenant_id=c.tenant_id
 LEFT JOIN staffing_change_exchange e ON e.change_id=c.id
 LEFT JOIN invigilation b ON b.id=e.assignment_id AND b.tenant_id=c.tenant_id
 WHERE c.tenant_id=? AND (? OR ? IN(c.requester_teacher_id,c.replacement_teacher_id)) AND (?=0 OR c.id=?)
 ORDER BY c.status IN ('pending_admin','pending_teacher') DESC,c.id DESC`, tenant, admin, actor, id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []staffingChange{}
	for rows.Next() {
		var ch staffingChange
		var back changeLeg
		var room, exam, subject, wave, name, code sql.NullString
		var start, end sql.NullTime
		var pkg, mapel sql.NullInt64
		if err := rows.Scan(&ch.ID, &ch.Assignment, &ch.Session, &ch.Exam, &ch.Subject, &ch.Wave, &ch.Room, &ch.Start, &ch.End, &ch.Requester, &ch.RequesterName, &ch.RequesterCode, &ch.Replacement, &ch.ReplacementName, &ch.ReplacementCode, &ch.Reason, &ch.Status, &ch.Created, &ch.packageID, &ch.subjectID, &back.Assignment, &back.Session, &room, &exam, &subject, &wave, &start, &end, &pkg, &mapel, &name, &code); err != nil {
			return nil, err
		}
		if back.Assignment != 0 {
			if back.Session == 0 || !start.Valid || !end.Valid {
				return nil, fmt.Errorf("missing exchange assignment for request %d", ch.ID)
			}
			back.changeLabels = changeLabels{Room: room.String, Exam: exam.String, Subject: subject.String, Wave: wave.String}
			back.Start, back.End = start.Time, end.Time
			back.packageID, back.subjectID = int(pkg.Int64), int(mapel.Int64)
			back.requesterName, back.requesterCode = name.String, code.String
			ch.Exchange = &back
			ch.RequesterName, ch.RequesterCode = back.requesterName, back.requesterCode
		}
		list = append(list, ch)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return list, nil
}

func (ch staffingChange) validate(slots map[int]changeSlot, roster changeRoster) (schoolPiketTeacher, string) {
	slot := slots[ch.Assignment]
	if slot.Open != ch.ID || !slot.has(ch.Requester) || !time.Now().Before(slot.Start) || slot.Package != ch.packageID || slot.SubjectID != ch.subjectID ||
		slot.changeLabels != ch.changeLabels {
		return schoolPiketTeacher{}, staleChange
	}
	var removed []int
	if e := ch.Exchange; e != nil {
		back := slots[e.Assignment]
		if back.Open != ch.ID || back.Package != e.packageID || back.SubjectID != e.subjectID || back.changeLabels != e.changeLabels {
			return schoolPiketTeacher{}, staleChange
		}
		if msg := roster.validatePair(slot, back, ch.Requester, ch.Replacement); msg != "" {
			return schoolPiketTeacher{}, msg
		}
		requester, _ := roster.teacher(ch.Requester)
		if requester.Name != e.requesterName || requester.Code != e.requesterCode {
			return schoolPiketTeacher{}, "Nama atau kode guru yang mengajukan berubah. Ajukan permintaan baru."
		}
		removed = []int{slot.ID, back.ID}
	}
	target, msg := roster.replacement(slot, ch.Replacement, removed...)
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
		Assignment         int    `json:"assignment_id"`
		Replacement        int    `json:"replacement_teacher_id"`
		ExchangeAssignment *int   `json:"exchange_assignment_id"`
		Reason             string `json:"reason"`
	}
	if len(c.Body()) > 4096 || c.BodyParser(&in) != nil || in.Assignment <= 0 || in.Replacement <= 0 || (in.ExchangeAssignment != nil && *in.ExchangeAssignment <= 0) {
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
	slotTeacher, slotID := actor, in.Assignment
	if in.ExchangeAssignment != nil {
		slotTeacher, slotID = 0, 0
	}
	slots, err := changeSlots(tx, tenant, slotTeacher, slotID)
	if err != nil {
		return staffError(c)
	}
	slot, ok := slots[in.Assignment]
	if !ok || !slot.has(actor) {
		return utils.ErrorResponse(c, 409, staleChange)
	}
	if slot.Open != 0 {
		return utils.ErrorResponse(c, 409, "Sudah ada permintaan untuk jadwal ini.")
	}
	roster, err := readChangeRoster(tx, tenant)
	if err != nil {
		return staffError(c)
	}
	var removed []int
	var back changeSlot
	if in.ExchangeAssignment != nil {
		back = slots[*in.ExchangeAssignment]
		if back.Open != 0 {
			return utils.ErrorResponse(c, 409, "Sudah ada permintaan untuk salah satu jadwal.")
		}
		if msg := roster.validatePair(slot, back, actor, in.Replacement); msg != "" {
			return utils.ErrorResponse(c, 409, msg)
		}
		removed = []int{slot.ID, back.ID}
	}
	target, msg := roster.replacement(slot, in.Replacement, removed...)
	if msg != "" {
		return utils.ErrorResponse(c, 409, msg)
	}
	res, err := tx.Exec(`INSERT INTO staffing_change(tenant_id,assignment_id,requester_teacher_id,replacement_teacher_id,package_id,mapel_id,replacement_name,replacement_code,reason,room_name,exam_name,subject,wave)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, tenant, in.Assignment, actor, target.ID, slot.Package, slot.SubjectID, target.Name, target.Code, in.Reason, slot.Room, slot.Exam, slot.Subject, slot.Wave)
	if err != nil {
		return staffError(c)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return staffError(c)
	}
	if _, err = tx.Exec("INSERT INTO staffing_change_reservation(tenant_id,assignment_id,change_id) VALUES(?,?,?)", tenant, slot.ID, id); err != nil {
		return staffError(c)
	}
	if back.ID != 0 {
		requester, _ := roster.teacher(actor)
		if _, err = tx.Exec(`INSERT INTO staffing_change_exchange(change_id,assignment_id,package_id,mapel_id,room_name,exam_name,subject,wave,requester_name,requester_code)
  VALUES(?,?,?,?,?,?,?,?,?,?)`, id, back.ID, back.Package, back.SubjectID, back.Room, back.Exam, back.Subject, back.Wave, requester.Name, requester.Code); err != nil {
			return staffError(c)
		}
		if _, err = tx.Exec("INSERT INTO staffing_change_reservation(tenant_id,assignment_id,change_id) VALUES(?,?,?)", tenant, back.ID, id); err != nil {
			return staffError(c)
		}
	}
	if tx.Commit() != nil {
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
	list, err := readStaffingChangeRows(tx, tenant, admin, actor, id)
	if err != nil {
		return staffError(c)
	}
	if len(list) == 0 {
		return utils.ErrorResponse(c, 404, "Permintaan tidak ditemukan.")
	}
	ch := list[0]
	ch.actions(admin, actor)
	if !slices.Contains(ch.Actions, in.Decision) {
		return utils.ErrorResponse(c, 409, "Keputusan ini tidak tersedia. Muat ulang daftar.")
	}
	var newAssignment *int64
	var adminID *int
	if in.Decision == "approve" || in.Decision == "accept" {
		slotID := ch.Assignment
		if ch.Exchange != nil {
			slotID = 0
		}
		slots, err := changeSlots(tx, tenant, 0, slotID)
		if err != nil {
			return staffError(c)
		}
		roster, err := readChangeRoster(tx, tenant)
		if err != nil {
			return staffError(c)
		}
		target, msg := ch.validate(slots, roster)
		if msg != "" {
			return utils.ErrorResponse(c, 409, msg)
		}
		if in.Decision == "approve" {
			newID, err := publishChangeLeg(tx, tenant, actor, ch.Assignment, ch.Requester, ch.changeLabels, target)
			newAssignment = &newID
			if err != nil {
				return staffError(c)
			}
			if e := ch.Exchange; e != nil {
				originalTeacher, _ := roster.teacher(ch.Requester)
				otherID, err := publishChangeLeg(tx, tenant, actor, e.Assignment, ch.Replacement, e.changeLabels, originalTeacher)
				if err != nil {
					return staffError(c)
				}
				if _, err = tx.Exec("UPDATE staffing_change_exchange SET new_assignment_id=? WHERE change_id=?", otherID, ch.ID); err != nil {
					return staffError(c)
				}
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
	if status != "pending_admin" {
		if _, err = tx.Exec("DELETE FROM staffing_change_reservation WHERE tenant_id=? AND change_id=?", tenant, ch.ID); err != nil {
			return staffError(c)
		}
	}
	if tx.Commit() != nil {
		return staffError(c)
	}
	return utils.SuccessResponse(c, fiber.Map{"id": id, "status": status}, "Keputusan tersimpan.")
}

func publishChangeLeg(tx *sql.Tx, tenant, actor, assignment, requester int, labels changeLabels, target schoolPiketTeacher) (int64, error) {
	res, err := tx.Exec(`UPDATE invigilation SET state='replaced',replaced_by=?,replaced_at=CURRENT_TIMESTAMP
 WHERE tenant_id=? AND id=? AND state='published' AND ? IN(teacher1_id,teacher2_id)`, actor, tenant, assignment, requester)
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
		labels.Room, labels.Exam, labels.Subject, labels.Wave,
		requester, target.ID, requester, target.ID, requester, target.Name, requester, target.Name,
		requester, target.Code, requester, target.Code, actor, tenant, assignment)
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return 0, fmt.Errorf("expected one published assignment")
	}
	return res.LastInsertId()
}
