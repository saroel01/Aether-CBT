package handlers

import (
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

func parseProctorFilter(c *fiber.Ctx) (proctorFilter, bool) {
	f := proctorFilter{from: c.Query("start_date"), to: c.Query("end_date"), sessions: map[int]bool{}}
	for _, s := range []string{f.from, f.to} {
		if s != "" {
			if _, err := time.Parse(time.DateOnly, s); err != nil {
				return f, false
			}
		}
	}
	if sessionIDs := c.Query("session_ids"); sessionIDs != "" {
		for _, v := range strings.Split(sessionIDs, ",") {
			id, err := strconv.Atoi(v)
			if err != nil || id < 1 {
				return f, false
			}
			f.sessions[id] = true
		}
	}
	return f, f.to == "" || f.from <= f.to
}

func proctorTotals(slots []ProctorSlot, role string) []ProctorTotal {
	byTeacher := map[int]ProctorTotal{}
	for _, s := range slots {
		if s.Role != role {
			continue
		}
		for _, r := range s.Rows {
			v := byTeacher[r.TeacherID]
			v.TeacherID, v.Name, v.Code = r.TeacherID, r.Name, r.Code
			v.Total++
			switch r.Status {
			case "present":
				v.Present++
			case "absent":
				v.Absent++
			default:
				v.Unfilled++
			}
			byTeacher[r.TeacherID] = v
		}
	}
	out := make([]ProctorTotal, 0, len(byTeacher))
	for _, v := range byTeacher {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if a != b {
			return a < b
		}
		return out[i].TeacherID < out[j].TeacherID
	})
	return out
}

func readProctorReport(tx *sql.Tx, tenant int, f proctorFilter) (ProctorAttendanceReport, schoolProfile, error) {
	p, err := readSchool(tx, tenant, false)
	if err != nil {
		return ProctorAttendanceReport{}, p, err
	}
	loc, zone, _ := schoolLocation(p.Timezone)
	slots, err := readProctorSlots(tx, tenant, 0, 0, loc, &f)
	if err != nil {
		return ProctorAttendanceReport{}, p, err
	}
	return ProctorAttendanceReport{StartDate: f.from, EndDate: f.to, Timezone: zone, Room: proctorTotals(slots, "room"), Piket: proctorTotals(slots, "piket"), Slots: slots}, p, nil
}

func proctorAttendanceReport(c *fiber.Ctx) error {
	f, ok := parseProctorFilter(c)
	if !ok {
		return utils.ErrorResponse(c, 400, "Periksa tanggal dan gelombang ujian.")
	}
	tenant := c.Locals("tenant_id").(int)
	tx, err := db.DB.Begin()
	if err != nil {
		return staffError(c)
	}
	defer tx.Rollback()
	report, school, err := readProctorReport(tx, tenant, f)
	if err != nil || tx.Commit() != nil {
		return staffError(c)
	}
	if !strings.HasSuffix(c.Route().Path, ".pdf") {
		return utils.SuccessResponse(c, report, "")
	}
	if len(report.Slots) == 0 {
		return utils.ErrorResponse(c, 422, "Belum ada jadwal pengawas untuk gelombang yang sudah selesai.")
	}
	if len(report.Slots) > 2000 {
		return utils.ErrorResponse(c, 422, "Pilih rentang tanggal yang lebih pendek.")
	}
	out, err := renderProctorAttendancePDF(report, school)
	if err == errDocumentText {
		return utils.ErrorResponse(c, 422, "Periksa teks profil sekolah dan jadwal pengawas.")
	}
	if err != nil {
		return staffError(c)
	}
	c.Set("Content-Type", "application/pdf")
	c.Set("Content-Disposition", fmt.Sprintf(`inline; filename="kehadiran-pengawas-%s.pdf"`, report.Slots[0].Start.Format(time.DateOnly)))
	return c.Send(out)
}
