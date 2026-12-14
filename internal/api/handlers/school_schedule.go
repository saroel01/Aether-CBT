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
	First            string    `json:"first"`
	Second           string    `json:"second"`
}

type schoolPeriod struct {
	from, to string
	location *time.Location
}

func parseSchoolPeriod(c *fiber.Ctx) (schoolPeriod, bool) {
	v := schoolPeriod{c.Query("from"), c.Query("to"), time.Local}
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

// Read exactly the same set as Jadwal Saya. Never resolve the two display
// names independently from the frozen published assignment.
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
			First: r.Name1, Second: r.Name2,
			NeedsReplacement: r.Inactive && r.Status != "selesai" && now.Before(r.End),
		})
	}
	return list, nil
}

// A current export, not an archival signature. The admin must explicitly
// approve the same school, officer identities, asset revision and assignments
// displayed on screen. The downloaded PDF is the exact preview binary.
func schoolSchedule(c *fiber.Ctx) error {
	period, ok := parseSchoolPeriod(c)
	if !ok {
		return utils.ErrorResponse(c, 400, "Periksa rentang tanggal dan zona waktu.")
	}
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
	duties, err := dutiesForSchool(tx, tenant, period)
	if err != nil || tx.Commit() != nil {
		return schoolFailure(c)
	}
	snapshot, err := json.Marshal([]any{tenant, p, duties})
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
	if !strings.HasSuffix(c.Route().Path, "/pdf") {
		return utils.SuccessResponse(c, fiber.Map{"school": p, "duties": duties, "blocks": schoolScheduleBlocks(duties), "revision": rev, "can_sign": p.ready() && !replacement && len(duties) > 0}, "")
	}
	if len(duties) == 0 {
		return utils.ErrorResponse(c, 422, "Belum ada jadwal yang diterbitkan untuk tanggal ini.")
	}
	if replacement {
		return utils.ErrorResponse(c, 422, "Ganti pengawas yang tidak aktif sebelum mencetak jadwal.")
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
	out, err := renderSchoolSchedule(p, duties, signed)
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
