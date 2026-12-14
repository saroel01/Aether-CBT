package handlers

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/db"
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
	err := q.QueryRow(`SELECT COALESCE(address,''),logo_png FROM school_profiles WHERE tenant_id=?`, s.tenant).Scan(&d.Address, &d.logo)
	if errors.Is(err, sql.ErrNoRows) {
		d.Address = ""
		d.LogoHash = ""
		return nil
	}
	if err != nil {
		return err
	}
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
	d := documentSnapshot{documentWave: waves[0], Kind: "attendance", paper: true}
	d.Schedule = documentSchedule(d.Start, d.End)
	if d.Students, err = s.roster(db.DB, session); err != nil {
		return docFailure(c)
	}
	if len(d.Students) == 0 {
		return docMissing(c)
	}
	if err = s.loadProfile(db.DB, &d); err != nil {
		return docFailure(c)
	}
	if !printableDocument(d) {
		return snapshotError(c, errDocumentText)
	}
	pdf, err := renderExamDocument(d, time.Now(), nil, nil)
	if err != nil {
		return docFailure(c)
	}
	c.Set("Content-Type", "application/pdf")
	c.Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"daftar-hadir-manual-ruang-%d-sesi-%d.pdf\"", room, session))
	return c.Send(pdf)
}
