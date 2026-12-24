package handlers

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

type schoolDuty struct {
	Assignment       int       `json:"assignment"`
	NeedsReplacement bool      `json:"needs_replacement"`
	Session          int       `json:"session"`
	Start            time.Time `json:"start"`
	End              time.Time `json:"end"`
	Wave             string    `json:"wave"`
	Exam             string    `json:"exam"`
	Subject          string    `json:"subject"`
	RoomID           int       `json:"room_id"`
	Room             string    `json:"room"`
	FirstID          int       `json:"first_id,omitempty"`
	First            string    `json:"first"`
	FirstCode        string    `json:"first_code"`
	SecondID         int       `json:"second_id,omitempty"`
	Second           string    `json:"second"`
	SecondCode       string    `json:"second_code"`
}

type schoolPeriod struct {
	from, to string
	location *time.Location
}

func parseSchoolPeriod(c *fiber.Ctx, defaultLoc *time.Location) (schoolPeriod, bool) {
	if defaultLoc == nil {
		defaultLoc, _, _ = schoolLocation("")
	}
	v := schoolPeriod{c.Query("from"), c.Query("to"), defaultLoc}
	if zone := c.Query("zone"); zone != "" {
		// Never use an arbitrary client-provided name as a zoneinfo file path.
		switch zone {
		case "Asia/Jakarta", "Asia/Pontianak", "Asia/Makassar", "Asia/Jayapura", "UTC":
			loc, err := time.LoadLocation(zone)
			if err != nil {
				return v, false
			}
			v.location = loc
		default:
			return v, false
		}
	}
	for _, day := range []string{v.from, v.to} {
		if day != "" {
			if _, err := time.Parse(time.DateOnly, day); err != nil {
				return v, false
			}
		}
	}
	return v, v.to == "" || v.from <= v.to
}

// Read exactly the same set as Jadwal Saya. Never resolve the display names
// or codes independently from the frozen published assignment.
func dutiesForSchool(tx *sql.Tx, tenant int, period schoolPeriod) ([]schoolDuty, error) {
	rooms, err := readStaffing(tx, tenant, 0, 0)
	if err != nil {
		return nil, err
	}
	list := []schoolDuty{}
	now := time.Now()
	for _, r := range rooms {
		if r.State != "published" || r.Stale {
			continue
		}
		start := r.Start.In(period.location)
		day := start.Format(time.DateOnly)
		if day < period.from || (period.to != "" && day > period.to) {
			continue
		}
		list = append(list, schoolDuty{
			Assignment: r.ID, Session: r.Session, Start: start, End: r.End.In(period.location),
			Wave: r.Wave, Exam: r.Exam, Subject: r.Subject, RoomID: r.Room, Room: r.RoomName,
			FirstID: r.First, First: r.Name1, FirstCode: r.Code1,
			SecondID: r.Second, Second: r.Name2, SecondCode: r.Code2,
			NeedsReplacement: r.Inactive && r.Status != "selesai" && now.Before(r.End),
		})
	}
	return list, nil
}

func piketForSessions(tx *sql.Tx, tenant int, duties []schoolDuty) (map[int]schoolPiket, error) {
	result := map[int]schoolPiket{}
	if len(duties) == 0 {
		return result, nil
	}
	sessionEnd := map[int]time.Time{}
	for _, d := range duties {
		sessionEnd[d.Session] = d.End
	}
	rows, err := tx.Query(`SELECT p.session_id, coalesce(p.teacher1_id,0), coalesce(p.teacher2_id,0),
 coalesce(p.teacher1_name,''), coalesce(p.teacher1_code,''),
 coalesce(p.teacher2_name,''), coalesce(p.teacher2_code,''),
 s.status,
 (p.teacher1_id IS NOT NULL AND t1.id IS NULL) OR (p.teacher2_id IS NOT NULL AND t2.id IS NULL)
 FROM invigilation_piket p
 JOIN exam_session s ON s.id=p.session_id AND s.tenant_id=p.tenant_id AND s.deleted_at IS NULL
 LEFT JOIN teacher_account t1 ON t1.id=p.teacher1_id AND t1.tenant_id=p.tenant_id AND t1.active=1 AND t1.deleted_at IS NULL
 LEFT JOIN teacher_account t2 ON t2.id=p.teacher2_id AND t2.tenant_id=p.tenant_id AND t2.active=1 AND t2.deleted_at IS NULL
 WHERE p.tenant_id=?`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := time.Now()
	for rows.Next() {
		var pk schoolPiket
		var status string
		var inactive bool
		if err = rows.Scan(&pk.Session, &pk.Teacher1ID, &pk.Teacher2ID, &pk.First, &pk.FirstCode, &pk.Second, &pk.SecondCode, &status, &inactive); err != nil {
			return nil, err
		}
		end, included := sessionEnd[pk.Session]
		if !included {
			continue
		}
		pk.NeedsReplacement = inactive && status != "selesai" && now.Before(end)
		result[pk.Session] = pk
	}
	return result, rows.Err()
}

type schoolPiketTeacher struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Code string `json:"code"`
}

func activeTeachersForSchedule(tx *sql.Tx, tenant int) ([]schoolPiketTeacher, error) {
	rows, err := tx.Query("SELECT id,name,coalesce(code,'') FROM teacher_account WHERE tenant_id=? AND active=1 AND deleted_at IS NULL ORDER BY name COLLATE NOCASE,id", tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []schoolPiketTeacher{}
	for rows.Next() {
		var t schoolPiketTeacher
		if err = rows.Scan(&t.ID, &t.Name, &t.Code); err != nil {
			return nil, err
		}
		list = append(list, t)
	}
	return list, rows.Err()
}

// Optional standalone piket assignment per exam session, strictly separate from
// room invigilation and tenant-scoped to admin users.
func saveSchoolPiket(c *fiber.Ctx) error {
	var in struct {
		SessionID  int `json:"session_id"`
		Teacher1ID int `json:"teacher1_id"`
		Teacher2ID int `json:"teacher2_id"`
	}
	if len(c.Body()) > 1024 || c.BodyParser(&in) != nil || in.SessionID <= 0 || in.Teacher1ID < 0 || in.Teacher2ID < 0 {
		return utils.ErrorResponse(c, 400, "Periksa pilihan gelombang dan petugas piket.")
	}
	if in.Teacher1ID == 0 && in.Teacher2ID > 0 {
		in.Teacher1ID, in.Teacher2ID = in.Teacher2ID, 0
	}
	if in.Teacher1ID > 0 && in.Teacher1ID == in.Teacher2ID {
		return utils.ErrorResponse(c, 400, "Pilih dua petugas piket yang berbeda.")
	}
	tenant := c.Locals("tenant_id").(int)
	actor := c.Locals("user_id").(int)
	staffLock.Lock()
	defer staffLock.Unlock()
	tx, err := db.DB.Begin()
	if err != nil {
		return schoolFailure(c)
	}
	defer tx.Rollback()
	var start, end time.Time
	var status string
	err = tx.QueryRow(`SELECT waktu_mulai,waktu_selesai,status FROM exam_session
 WHERE id=? AND tenant_id=? AND deleted_at IS NULL`, in.SessionID, tenant).Scan(&start, &end, &status)
	if err == sql.ErrNoRows {
		return utils.ErrorResponse(c, 404, "Gelombang ujian tidak ditemukan.")
	}
	if err != nil {
		return schoolFailure(c)
	}
	if !start.Before(end) || status == "selesai" || !time.Now().Before(end) {
		return utils.ErrorResponse(c, 409, "Gelombang sudah berakhir. Penugasan piket tidak dapat diubah.")
	}
	if in.Teacher1ID == 0 && in.Teacher2ID == 0 {
		if _, err = tx.Exec("DELETE FROM invigilation_piket WHERE tenant_id=? AND session_id=?", tenant, in.SessionID); err != nil {
			return schoolFailure(c)
		}
		if err = tx.Commit(); err != nil {
			return schoolFailure(c)
		}
		return utils.SuccessResponse(c, fiber.Map{"session_id": in.SessionID}, "Penugasan piket dikosongkan.")
	}

	names := map[int]string{}
	codes := map[int]string{}
	for _, who := range []int{in.Teacher1ID, in.Teacher2ID} {
		if who == 0 {
			continue
		}
		var name, code string
		if err = tx.QueryRow("SELECT name,coalesce(code,'') FROM teacher_account WHERE tenant_id=? AND id=? AND active=1 AND deleted_at IS NULL", tenant, who).Scan(&name, &code); err != nil {
			if err == sql.ErrNoRows {
				return utils.ErrorResponse(c, 422, "Pilih guru aktif di sekolah ini untuk tugas piket.")
			}
			return schoolFailure(c)
		}
		names[who] = name
		codes[who] = code
	}

	// Piket is a separate duty: forbid assigning a teacher who is already
	// supervising a room during an overlapping published wave.
	rows, err := tx.Query(`SELECT teacher1_id,coalesce(teacher2_id,0),room_name,start_at,end_at FROM invigilation i
 WHERE i.tenant_id=? AND i.state='published'
 AND EXISTS(SELECT 1 FROM exam_session s WHERE s.tenant_id=i.tenant_id AND s.id=i.session_id AND s.deleted_at IS NULL AND s.status<>'selesai')`, tenant)
	if err != nil {
		return schoolFailure(c)
	}
	defer rows.Close()
	for rows.Next() {
		var a, b int
		var room string
		var rStart, rEnd time.Time
		if err = rows.Scan(&a, &b, &room, &rStart, &rEnd); err != nil {
			return schoolFailure(c)
		}
		if rStart.Before(end) && start.Before(rEnd) {
			for _, who := range []int{a, b} {
				if n, ok := names[who]; ok {
					return utils.ErrorResponse(c, 409, fmt.Sprintf("%s sudah bertugas mengawas di %s pada jam yang sama.", n, room))
				}
			}
		}
	}
	if rows.Err() != nil {
		return schoolFailure(c)
	}
	rows.Close()

	_, err = tx.Exec(`INSERT INTO invigilation_piket(tenant_id,session_id,teacher1_id,teacher2_id,teacher1_name,teacher2_name,teacher1_code,teacher2_code,updated_by,updated_at)
 VALUES(?,?,NULLIF(?,0),NULLIF(?,0),?,?,?,?,?,CURRENT_TIMESTAMP)
 ON CONFLICT(tenant_id,session_id) DO UPDATE SET
 teacher1_id=excluded.teacher1_id,teacher2_id=excluded.teacher2_id,
 teacher1_name=excluded.teacher1_name,teacher2_name=excluded.teacher2_name,
 teacher1_code=excluded.teacher1_code,teacher2_code=excluded.teacher2_code,
 updated_by=excluded.updated_by,updated_at=CURRENT_TIMESTAMP`,
		tenant, in.SessionID, in.Teacher1ID, in.Teacher2ID,
		names[in.Teacher1ID], names[in.Teacher2ID], codes[in.Teacher1ID], codes[in.Teacher2ID], actor)
	if err != nil {
		return schoolFailure(c)
	}
	if err = tx.Commit(); err != nil {
		return schoolFailure(c)
	}
	return utils.SuccessResponse(c, fiber.Map{"session_id": in.SessionID}, "Petugas piket tersimpan.")
}

// A current export, not an archival signature. The admin must explicitly
// approve the same school, officer identities, asset revision, assignments
// and piket displayed on screen. The downloaded PDF is the exact preview binary.
func schoolSchedule(c *fiber.Ctx) error {
	tenant := c.Locals("tenant_id").(int)
	tx, err := db.DB.Begin()
	if err != nil {
		return schoolFailure(c)
	}
	defer tx.Rollback()
	p, err := readSchool(tx, tenant, false)
	if err != nil {
		return schoolFailure(c)
	}
	schoolLoc, _, _ := schoolLocation(p.Timezone)
	period, ok := parseSchoolPeriod(c, schoolLoc)
	if !ok {
		return utils.ErrorResponse(c, 400, "Periksa rentang tanggal dan zona waktu.")
	}
	duties, err := dutiesForSchool(tx, tenant, period)
	if err != nil {
		return schoolFailure(c)
	}
	piketMap, err := piketForSessions(tx, tenant, duties)
	if err != nil {
		return schoolFailure(c)
	}
	isPDF := strings.HasSuffix(c.Route().Path, "/pdf")
	var teachers []schoolPiketTeacher
	if !isPDF {
		teachers, err = activeTeachersForSchedule(tx, tenant)
		if err != nil {
			return schoolFailure(c)
		}
	}
	if tx.Commit() != nil {
		return schoolFailure(c)
	}
	matrix := buildSchoolScheduleMatrix(duties, piketMap)
	snapshot, err := json.Marshal([]any{tenant, p, duties, piketMap})
	if err != nil {
		return schoolFailure(c)
	}
	rev := fmt.Sprintf("%x", sha256.Sum256(snapshot))
	replacement := false
	for _, d := range duties {
		if d.NeedsReplacement {
			replacement = true
			break
		}
	}
	if !replacement {
		for _, pk := range piketMap {
			if pk.NeedsReplacement {
				replacement = true
				break
			}
		}
	}
	if !isPDF {
		return utils.SuccessResponse(c, fiber.Map{
			"school":        p,
			"teachers":      teachers,
			"duties":        duties,
			"piket":         piketMap,
			"matrix":        matrix,
			"missing_codes": matrix.MissingCodes,
			"revision":      rev,
			"can_sign":      p.ready() && !replacement && len(duties) > 0,
		}, "")
	}
	if len(duties) == 0 {
		return utils.ErrorResponse(c, 422, "Belum ada jadwal yang diterbitkan untuk tanggal ini.")
	}
	if replacement {
		return utils.ErrorResponse(c, 422, "Ganti pengawas atau petugas piket yang tidak aktif sebelum mencetak jadwal.")
	}
	if p.Name == "" || p.Outdated {
		return utils.ErrorResponse(c, 422, "Perbarui profil sekolah sebelum mencetak jadwal.")
	}
	signed := c.Method() == "POST"
	if signed {
		var in struct {
			Approval string `json:"approval"`
			Revision string `json:"revision"`
		}
		if len(c.Body()) > 1024 || c.BodyParser(&in) != nil || in.Approval != "sign" || !p.ready() {
			return utils.ErrorResponse(c, 422, "Konfirmasi penggunaan kedua tanda tangan dan stempel sekolah.")
		}
		if in.Revision != rev {
			return schoolChanged(c)
		}
	} else {
		if c.Query("signed") != "" {
			return utils.ErrorResponse(c, 400, "Konfirmasikan tanda tangan di halaman cetak.")
		}
		if expected := c.Query("revision"); expected != "" && expected != rev {
			return schoolChanged(c)
		}
	}
	if len(duties) > 2000 {
		return utils.ErrorResponse(c, 422, "Pilih rentang tanggal yang lebih pendek agar jadwal mudah dicetak.")
	}
	out, err := renderSchoolSchedule(p, duties, piketMap, signed)
	if err != nil {
		if err == errDocumentText {
			return utils.ErrorResponse(c, 422, "Periksa panjang teks dan karakter pada profil, jadwal, serta nama pengawas.")
		}
		return schoolFailure(c)
	}
	c.Set("Content-Type", "application/pdf")
	c.Set("Content-Disposition", fmt.Sprintf(`inline; filename="jadwal-pengawas-%s.pdf"`, duties[0].Start.Format(time.DateOnly)))
	return c.Send(out)
}
