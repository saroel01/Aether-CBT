package handlers

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/api/middleware"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

func registerProctorAttendance(api fiber.Router, admin fiber.Handler) {
	const teacherPath = "/supervisor/proctor-attendance"
	const adminPath = "/admin/proctor-attendance"
	teacher := middleware.RequireRoles("teacher")
	// We cannot upgrade the read lock in StaffingAccess. The attendance handler
	// resolves the teacher against the published pair inside its own transaction.
	api.Get(teacherPath, teacher, proctorAttendance)
	api.Put(teacherPath, teacher, proctorAttendance)
	api.Get(adminPath, admin, schoolAccess, proctorAttendance)
	api.Put(adminPath, admin, schoolAccess, proctorAttendance)
	api.Get(adminPath+"/report", admin, schoolAccess, proctorAttendanceReport)
	api.Get(adminPath+"/report.pdf", admin, schoolAccess, proctorAttendanceReport)
}

type ProctorRow struct {
	TeacherID    int    `json:"teacher_id"`
	Name         string `json:"name"`
	Code         string `json:"code"`
	Status       string `json:"status"`
	Historical   bool   `json:"historical,omitempty"`
	RecordedRoom string `json:"recorded_room,omitempty"`
	eventID      int64
}

type ProctorSlot struct {
	SessionID          int          `json:"session_id"`
	RoomID             int          `json:"room_id"`
	Room               string       `json:"room"`
	Role               string       `json:"role"`
	Wave               string       `json:"wave"`
	Subject            string       `json:"subject"`
	Exam               string       `json:"exam"`
	Start              time.Time    `json:"start"`
	End                time.Time    `json:"end"`
	Editable           bool         `json:"editable"`
	Remote             bool         `json:"remote,omitempty"`
	Revision           string       `json:"revision"`
	Rows               []ProctorRow `json:"rows"`
	assignment, examID int
}

type ProctorTotal struct {
	TeacherID int    `json:"teacher_id"`
	Name      string `json:"name"`
	Code      string `json:"code"`
	Total     int    `json:"total"`
	Present   int    `json:"present"`
	Absent    int    `json:"absent"`
	Unfilled  int    `json:"unfilled"`
}

type ProctorAttendanceReport struct {
	StartDate string         `json:"start_date"`
	EndDate   string         `json:"end_date"`
	Timezone  string         `json:"timezone"`
	Room      []ProctorTotal `json:"room"`
	Piket     []ProctorTotal `json:"piket"`
	Slots     []ProctorSlot  `json:"slots"`
}

type proctorSelection struct {
	SessionID int    `json:"session_id"`
	RoomID    int    `json:"room_id"`
	Role      string `json:"role"`
}

type proctorUpdate struct {
	proctorSelection
	Revision string `json:"revision"`
	Changes  []struct {
		TeacherID int    `json:"teacher_id"`
		Status    string `json:"status"`
	} `json:"changes"`
}

func proctorAttendance(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	tenant, _ := c.Locals("tenant_id").(int)
	actor, _ := c.Locals("user_id").(int)
	role, _ := c.Locals("role").(string)
	denied := func() error { return utils.ErrorResponse(c, 403, "Ruang tidak tersedia. Periksa kembali jadwal Anda.") }
	invalid := func() error { return utils.ErrorResponse(c, 400, "Periksa kembali tugas dan pilihan kehadiran.") }
	changed := func() error {
		return utils.ErrorResponse(c, 409, "Kehadiran atau jadwal berubah. Muat ulang sebelum menyimpan.")
	}
	if tenant < 1 || actor < 1 || (role != "teacher" && role != "admin" && role != "superadmin") {
		return denied()
	}
	write := c.Method() == "PUT"
	var in proctorUpdate
	if write && (len(c.Body()) > 2048 || c.BodyParser(&in) != nil || len(in.Changes) < 1 || len(in.Changes) > 2 || in.Revision == "") {
		return invalid()
	}
	session, err := strconv.Atoi(c.Query("session_id", strconv.Itoa(in.SessionID)))
	if err != nil || session < 1 {
		return invalid()
	}
	room, err := strconv.Atoi(c.Query("room_id", strconv.Itoa(in.RoomID)))
	if err != nil || room < 0 {
		return invalid()
	}
	kind := c.Query("role", in.Role)
	teacher, assignment := 0, 0
	if role == "teacher" {
		teacher = actor
		assignment, err = strconv.Atoi(c.Get("X-Staffing-ID"))
		if err != nil || assignment < 1 || (kind != "" && kind != "room") {
			return denied()
		}
		kind = "room"
	} else if !((kind == "piket" && room == 0) || (kind == "room" && room > 0)) {
		return invalid()
	}
	if write && in.proctorSelection != (proctorSelection{session, room, kind}) {
		return invalid()
	}

	if write {
		staffLock.Lock()
		defer staffLock.Unlock()
	} else {
		staffLock.RLock()
		defer staffLock.RUnlock()
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return staffError(c)
	}
	defer tx.Rollback()
	if write {
		// Acquire SQLite's writer lock before reading assignment, authority and marks.
		if _, err = tx.Exec("UPDATE invigilation SET state=state WHERE id=-1"); err != nil {
			return changed()
		}
	}
	var zone string
	if err = tx.QueryRow("SELECT COALESCE((SELECT timezone FROM school_profiles WHERE tenant_id=?),'')", tenant).Scan(&zone); err != nil {
		return staffError(c)
	}
	loc, _, _ := schoolLocation(zone)
	slots, err := readProctorSlots(tx, tenant, session, teacher, loc, nil)
	if err != nil {
		return staffError(c)
	}
	for _, s := range slots {
		// A teacher GET may omit room_id: it is inferred only from the
		// assignment. Never infer a PUT destination from a missing field.
		inferRoom := teacher > 0 && room == 0 && !write
		if kind != s.Role || (!inferRoom && room != s.RoomID) || (teacher > 0 && assignment != s.assignment) {
			continue
		}
		if !write {
			return utils.SuccessResponse(c, s, "")
		}
		if !s.Editable || (teacher != 0 && !time.Now().Before(s.End)) {
			return utils.ErrorResponse(c, 409, "Kehadiran belum atau tidak lagi dapat diubah di sini.")
		}
		seen := map[int]bool{}
		for _, change := range in.Changes {
			if seen[change.TeacherID] || (change.Status != "present" && change.Status != "absent") {
				return invalid()
			}
			seen[change.TeacherID] = true
			var r *ProctorRow
			for i := range s.Rows {
				if s.Rows[i].TeacherID == change.TeacherID {
					r = &s.Rows[i]
					break
				}
			}
			if r == nil {
				return invalid()
			}
			// A retransmission must not create another event.
			if r.Status == change.Status && r.RecordedRoom == "" {
				continue
			}
			if in.Revision != s.Revision {
				return changed()
			}
			res, err := tx.Exec(`INSERT INTO proctor_attendance_event
   (tenant_id,session_id,exam_id,start_at,role,room_id,room_name,assignment_id,teacher_id,teacher_name,teacher_code,status,recorded_by,recorded_role)
    VALUES(?,?,?,?,?,?,?,NULLIF(?,0),?,?,?,?,?,?)`,
				tenant, session, s.examID, s.Start.UTC().Format(time.RFC3339Nano), kind, s.RoomID, s.Room, s.assignment, r.TeacherID, r.Name, r.Code, change.Status, actor, role)
			if err != nil {
				return staffError(c)
			}
			if r.eventID, err = res.LastInsertId(); err != nil {
				return staffError(c)
			}
			r.Status, r.RecordedRoom = change.Status, ""
		}
		s.setRevision(tenant)
		if err := tx.Commit(); err != nil {
			return staffError(c)
		}
		return utils.SuccessResponse(c, s, "Kehadiran tersimpan.")
	}
	if teacher > 0 {
		return denied()
	}
	return utils.ErrorResponse(c, 404, "Penugasan tidak ditemukan.")
}

func (s *ProctorSlot) setRevision(tenant int) {
	h := sha256.New()
	fmt.Fprintf(h, "%d:%d:%d:%s:%d:%d:%d:%d", tenant, s.SessionID, s.examID, s.Role, s.RoomID, s.assignment, s.Start.UnixNano(), s.End.UnixNano())
	for _, r := range s.Rows {
		if !r.Historical {
			fmt.Fprintf(h, ":%d:%d", r.TeacherID, r.eventID)
		}
	}
	s.Revision = fmt.Sprintf("%x", h.Sum(nil))
}

type proctorFilter struct {
	from, to string
	sessions map[int]bool
}

// A wave, role and teacher identify one duty. Retain its original assignment
// on each event, but never count a teacher twice when a room pair is reissued.
type proctorKey struct {
	session, teacher int
	role             string
}

type proctorMark struct {
	ProctorRow
	roomID int
	room   string
}

func proctorMarks(tx *sql.Tx, tenant, session int, waves map[int]ProctorSlot) (map[proctorKey]proctorMark, error) {
	rows, err := tx.Query(`SELECT id,session_id,exam_id,start_at,role,room_id,room_name,teacher_id,teacher_name,teacher_code,status
 FROM proctor_attendance_event WHERE tenant_id=? AND (?=0 OR session_id=?)
 AND id IN (SELECT max(id) FROM proctor_attendance_event WHERE tenant_id=? AND (?=0 OR session_id=?)
 GROUP BY session_id,exam_id,start_at,role,teacher_id)`, tenant, session, session, tenant, session, session)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	marks := map[proctorKey]proctorMark{}
	for rows.Next() {
		var m proctorMark
		var sid, exam int
		var start, role string
		if err = rows.Scan(&m.eventID, &sid, &exam, &start, &role, &m.roomID, &m.room, &m.TeacherID, &m.Name, &m.Code, &m.Status); err != nil {
			return nil, err
		}
		s, ok := waves[sid]
		if ok && s.examID == exam && s.Start.UTC().Format(time.RFC3339Nano) == start {
			marks[proctorKey{sid, m.TeacherID, role}] = m
		}
	}
	return marks, rows.Err()
}

func proctorHandoffs(tx *sql.Tx, tenant, session int) (map[int]string, error) {
	rows, err := tx.Query(`SELECT session_id,state FROM exam_handoff WHERE tenant_id=? AND (?=0 OR session_id=?) AND state<>'abandoned'`, tenant, session, session)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[int]string{}
	for rows.Next() {
		var sid int
		var state string
		if err = rows.Scan(&sid, &state); err != nil {
			return nil, err
		}
		result[sid] = state
	}
	return result, rows.Err()
}

func readProctorSlots(tx *sql.Tx, tenant, session, teacher int, loc *time.Location, filter *proctorFilter) ([]ProctorSlot, error) {
	rooms, err := readStaffing(tx, tenant, session, teacher)
	if err != nil {
		return nil, err
	}
	handoffs, err := proctorHandoffs(tx, tenant, session)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	slots := []ProctorSlot{}
	waves := map[int]ProctorSlot{}
	var duties []schoolDuty
	for _, r := range rooms {
		if r.State != "published" || r.Stale || !r.Start.Before(r.End) {
			continue
		}
		started := !now.Before(r.Start)
		closed := r.Status == "selesai" || !now.Before(r.End)
		if filter != nil {
			day := r.Start.In(loc).Format(time.DateOnly)
			if !started || !closed || day < filter.from || filter.to != "" && day > filter.to || len(filter.sessions) > 0 && !filter.sessions[r.Session] {
				continue
			}
		}
		// Current portable result/document packages do not include attendance.
		// Never create a second independent record on the source server.
		state := handoffs[r.Session]
		remote := state != "" && state != "active" && state != "sealed"
		s := ProctorSlot{
			SessionID: r.Session, RoomID: r.Room, Room: r.RoomName, Role: "room",
			Wave: r.Wave, Subject: r.Subject, Exam: r.Exam,
			Start: r.Start.In(loc), End: r.End.In(loc),
			Editable: started && (teacher == 0 || !closed) && !remote && state != "sealed",
			Remote:   remote, assignment: r.ID, examID: r.examID,
			Rows: []ProctorRow{
				{TeacherID: r.First, Name: r.Name1, Code: r.Code1, Status: "unfilled"},
			},
		}
		if r.Second > 0 {
			s.Rows = append(s.Rows, ProctorRow{TeacherID: r.Second, Name: r.Name2, Code: r.Code2, Status: "unfilled"})
		}
		slots = append(slots, s)
		if _, ok := waves[r.Session]; !ok {
			waves[r.Session] = s
			duties = append(duties, schoolDuty{Session: r.Session, End: r.End})
		}
	}
	if len(slots) == 0 {
		return slots, nil
	}
	if teacher == 0 {
		piket, err := piketForSessions(tx, tenant, duties)
		if err != nil {
			return nil, err
		}
		for sid, pk := range piket {
			s := waves[sid]
			s.Role, s.Room, s.RoomID, s.assignment, s.Rows = "piket", "", 0, 0, nil
			if pk.Teacher1ID > 0 {
				s.Rows = append(s.Rows, ProctorRow{TeacherID: pk.Teacher1ID, Name: pk.First, Code: pk.FirstCode, Status: "unfilled"})
			}
			if pk.Teacher2ID > 0 {
				s.Rows = append(s.Rows, ProctorRow{TeacherID: pk.Teacher2ID, Name: pk.Second, Code: pk.SecondCode, Status: "unfilled"})
			}
			if len(s.Rows) > 0 {
				slots = append(slots, s)
			}
		}
	}
	marks, err := proctorMarks(tx, tenant, session, waves)
	if err != nil {
		return nil, err
	}
	for i := range slots {
		s := &slots[i]
		for j := range s.Rows {
			r := &s.Rows[j]
			key := proctorKey{s.SessionID, r.TeacherID, s.Role}
			if m, ok := marks[key]; ok {
				r.Status, r.eventID = m.Status, m.eventID
				if m.roomID != s.RoomID {
					r.RecordedRoom = m.room
				}
				delete(marks, key)
			}
		}
		s.setRevision(tenant)
	}
	if filter != nil {
		attachFormerProctors(&slots, waves, marks)
		sort.SliceStable(slots, func(i, j int) bool {
			a, b := slots[i], slots[j]
			if !a.Start.Equal(b.Start) {
				return a.Start.Before(b.Start)
			}
			if a.SessionID != b.SessionID {
				return a.SessionID < b.SessionID
			}
			if a.Role != b.Role {
				return a.Role == "room"
			}
			return schoolRoomLess(a.Room, b.Room)
		})
	}
	return slots, nil
}

// Preserve actual marks for an outgoing teacher without giving them access
// to the current room or adding a mandatory administrator review step.
func attachFormerProctors(slots *[]ProctorSlot, waves map[int]ProctorSlot, marks map[proctorKey]proctorMark) {
	index := map[proctorSelection]int{}
	for i, s := range *slots {
		index[proctorSelection{s.SessionID, s.RoomID, s.Role}] = i
	}
	for key, m := range marks {
		id := proctorSelection{key.session, m.roomID, key.role}
		i, ok := index[id]
		if !ok {
			prior := waves[key.session]
			prior.Role, prior.Room, prior.RoomID, prior.assignment, prior.Rows, prior.Editable = key.role, m.room, m.roomID, 0, nil, false
			i = len(*slots)
			*slots = append(*slots, prior)
			index[id] = i
		}
		m.Historical = true
		s := &(*slots)[i]
		s.Rows = append(s.Rows, m.ProctorRow)
	}
	for _, s := range *slots {
		sort.SliceStable(s.Rows, func(i, j int) bool {
			a, b := s.Rows[i], s.Rows[j]
			return b.Historical && (!a.Historical || a.TeacherID < b.TeacherID)
		})
	}
}
