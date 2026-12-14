package handlers

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

type documentSupervisor struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Signed bool   `json:"signed"`
}

// The assignment identity, not a typed name, is authoritative. Verify it
// again during the final transaction; substitutions create a new row even
// when an earlier pairing is subsequently restored.
func (s documentScope) validAssignment(q documentDB) bool {
	var id int
	err := q.QueryRow(`SELECT i.id FROM published_staffing i
 JOIN teacher_account a ON a.tenant_id=i.tenant_id AND a.id=? AND a.active=1 AND a.deleted_at IS NULL
 WHERE i.tenant_id=? AND i.id=? AND i.session_id=? AND i.room_id=?
 AND i.state='published' AND a.id IN(i.teacher1_id,i.teacher2_id)`, s.teacher, s.tenant, s.staffing, s.session, s.room).Scan(&id)
	return err == nil
}

var errDocDenied = errors.New("not assigned to this wave")

func (s documentScope) checkWave(q documentDB, session int) error {
	if s.teacher != 0 {
		if session != s.session || !s.validAssignment(q) {
			return errDocDenied
		}
		return nil
	}
	if s.room > 0 {
		var staffed bool
		if err := q.QueryRow(`SELECT EXISTS(SELECT 1 FROM invigilation WHERE tenant_id=? AND session_id=? AND room_id=? AND state IN ('published','replaced'))`, s.tenant, session, s.room).Scan(&staffed); err != nil {
			return err
		}
		if staffed {
			return errDocDenied
		}
	}
	return nil
}

func (s documentScope) loadProfile(q documentDB, d *documentSnapshot) error {
	err := q.QueryRow(`SELECT COALESCE(address,''),COALESCE(NULLIF(timezone,''),'Asia/Jakarta'),logo_png FROM school_profiles WHERE tenant_id=?`, s.tenant).Scan(&d.Address, &d.Timezone, &d.logo)
	if errors.Is(err, sql.ErrNoRows) {
		d.Address = ""
		d.Timezone = "Asia/Jakarta"
		d.LogoHash = ""
		return nil
	}
	if err != nil {
		return err
	}
	_, d.Timezone, _ = schoolLocation(d.Timezone)
	d.LogoHash = ""
	if len(d.logo) > 0 {
		d.LogoHash = fmt.Sprintf("%x", sha256.Sum256(d.logo))
	}
	return nil
}

func (d *documentSnapshot) selectSigners(w documentWave, in documentInput) error {
	d.SubmitterID = w.SubmitterID
	d.StaffingHash = w.StaffingHash
	d.Supervisors = w.Supervisors
	d.Signer = in.Signer
	if d.SubmitterID == 0 {
		return nil
	}
	if d.StaffingHash != in.StaffingHash || len(d.Supervisors) != 2 {
		return errDocChanged
	}
	names := []string{}
	for i, p := range d.Supervisors {
		if p.ID == d.SubmitterID || in.Mode == "both" {
			d.Supervisors[i].Signed = true
			names = append(names, p.Name)
		}
	}
	if len(names) == 0 {
		return errDocDenied
	}
	d.Signer = strings.Join(names, " dan ")
	return nil
}

// This is an unmarked roll call, not a submission. It may be prepared
// before the scheduled start and never creates a version in the archive.
func ExamDocumentAttendanceForm(c *fiber.Ctx) error {
	return servePaperForm(c, "attendance", "daftar-hadir")
}

func ExamDocumentReportForm(c *fiber.Ctx) error {
	return servePaperForm(c, "report", "berita-acara")
}

func servePaperForm(c *fiber.Ctx, kind, filename string) error {
	s, ok := examDocumentAccess(c, false)
	room, session := c.QueryInt("room_id"), c.QueryInt("session_id")
	if !ok || room <= 0 || session <= 0 || s.room != 0 && room != s.room {
		return docDenied(c)
	}
	if err := s.checkWave(db.DB, session); err != nil {
		return snapshotError(c, err)
	}
	s.room = room
	waves, err := s.availableWaves(db.DB, session, true)
	if err != nil {
		return docFailure(c)
	}
	if len(waves) != 1 {
		return docMissing(c)
	}
	var d documentSnapshot
	if kind == "report" {
		d, err = s.paperReport(db.DB, waves[0])
	} else {
		d, err = s.paperBase(db.DB, waves[0], kind)
	}
	if err != nil {
		return docFailure(c)
	}
	if kind == "attendance" && len(d.Students) == 0 {
		return docMissing(c)
	}
	if err = s.loadProfile(db.DB, &d); err != nil {
		return utils.ErrorResponse(c, 500, "Profil sekolah gagal dimuat. Coba lagi sebelum mencetak.")
	}
	d.Schedule = documentScheduleIn(d.Start, d.End, d.Timezone)
	if !printableDocument(d) {
		return snapshotError(c, errDocumentText)
	}
	if c.Query("preview") == "1" {
		// Same resolver and permissions as the PDF; disclose only facts that
		// the paper form shows, never assignment metadata or stored artwork.
		names := []string{}
		for _, supervisor := range d.Supervisors {
			names = append(names, supervisor.Name)
		}
		preview := fiber.Map{
			"room": d.Room, "school": d.School, "address": d.Address, "title": d.Title, "exam": d.Exam,
			"subject": d.Subject, "wave": d.Wave, "schedule": d.Schedule,
			"registered": len(d.Students), "supervisors": names,
		}
		if kind == "attendance" {
			preview["students"] = d.Students
		}
		if kind == "report" && d.attendanceKnown {
			absences := []documentStudent{}
			for _, s := range d.Students {
				if s.Present != nil && !*s.Present {
					absences = append(absences, s)
				}
			}
			preview["present"] = d.Present
			preview["absences"] = absences
		}
		return utils.SuccessResponse(c, preview, "")
	}
	pdf, err := renderExamDocument(d, time.Now(), nil, nil)
	if err != nil {
		return docFailure(c)
	}
	c.Set("Content-Type", "application/pdf")
	disposition := "attachment"
	if c.Query("inline") == "1" {
		disposition = "inline"
	}
	c.Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s-manual-ruang-%d-sesi-%d.pdf"`, disposition, filename, room, session))
	return c.Send(pdf)
}

func (s documentScope) paperBase(q documentDB, w documentWave, kind string) (documentSnapshot, error) {
	d := documentSnapshot{documentWave: w, Kind: kind, paper: true}
	roster, err := s.roster(q, w.SessionID)
	d.Students = roster
	return d, err
}

// Use actual signed attendance only when it still applies to this completed
// sitting. Otherwise every actual figure is left for the invigilators to enter.
func (s documentScope) paperReport(q documentDB, w documentWave) (documentSnapshot, error) {
	d, err := s.paperBase(q, w, "report")
	if err != nil || !w.Ended || len(d.Students) == 0 {
		return d, err
	}
	var raw []byte
	err = q.QueryRow(`SELECT snapshot FROM signed_exam_documents
  WHERE tenant_id=? AND room_id=? AND session_id=? AND kind='attendance'
  ORDER BY version DESC LIMIT 1`, s.tenant, s.room, w.SessionID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	var previous documentSnapshot
	if err = json.Unmarshal(raw, &previous); err != nil {
		return d, err
	}
	if !previous.Start.Equal(w.Start) || !previous.End.Equal(w.End) ||
		previous.Exam != w.Exam || previous.Subject != w.Subject || previous.Wave != w.Wave || previous.Room != w.Room ||
		len(previous.Students) != len(d.Students) {
		return d, nil
	}
	present := 0
	for i, a := range previous.Students {
		b := d.Students[i]
		if a.ID != b.ID || a.Name != b.Name || a.Number != b.Number || a.Class != b.Class || a.Present == nil {
			return d, nil
		}
		if *a.Present {
			present++
		}
	}
	d.Students = previous.Students
	d.Present = present
	d.attendanceKnown = true
	return d, nil
}
