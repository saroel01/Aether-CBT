package handlers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// A teacher login is scoped to exactly
// one active assignment. Admins may read and print but never sign.
type documentScope struct {
	tenant, room               int
	teacher, staffing, session int
}

func examDocumentAccess(c *fiber.Ctx, writing bool) (documentScope, bool) {
	c.Set("Cache-Control", "private, no-store")
	tenant, _ := c.Locals("tenant_id").(int)
	user, _ := c.Locals("user_id").(int)
	role, _ := c.Locals("role").(string)
	if tenant > 0 && user > 0 {
		if role == "teacher" {
			room, _ := c.Locals("room_id").(int)
			session, _ := c.Locals("session_id").(int)
			assignment, _ := c.Locals("staffing_id").(int)
			s := documentScope{tenant: tenant, room: room, teacher: user, session: session, staffing: assignment}
			return s, room > 0 && session > 0 && assignment > 0 && s.validAssignment(db.DB)
		}
		if !writing && (role == "admin" || role == "superadmin") {
			return documentScope{tenant: tenant}, true
		}
	}
	return documentScope{}, false
}
func docDenied(c *fiber.Ctx) error {
	return utils.ErrorResponse(c, 403, "Anda tidak memiliki akses ke dokumen ini.")
}
func docFailure(c *fiber.Ctx) error {
	return utils.ErrorResponse(c, 500, "Dokumen tidak dapat diproses. Silakan coba lagi.")
}
func docMissing(c *fiber.Ctx) error {
	return utils.ErrorResponse(c, 404, "Dokumen atau gelombang tidak tersedia.")
}
func docStale(c *fiber.Ctx) error {
	return utils.ErrorResponse(c, 409, "Data berubah. Muat ulang dokumen dan periksa kembali sebelum menandatangani.")
}

type documentWave struct {
	SubmitterID  int                  `json:"submitter_id,omitempty"`
	Supervisors  []documentSupervisor `json:"supervisors,omitempty"`
	StaffingHash string               `json:"staffing_hash,omitempty"`
	Upcoming     bool                 `json:"upcoming,omitempty"`
	SessionID    int                  `json:"session_id"`
	RoomID       int                  `json:"room_id"`
	School       string               `json:"school"`
	Title        string               `json:"title"`
	Room         string               `json:"room"`
	Exam         string               `json:"exam"`
	Subject      string               `json:"subject"`
	Wave         string               `json:"wave"`
	Start        time.Time            `json:"start"`
	End          time.Time            `json:"end"`
	Empty        bool                 `json:"empty"`
	Unassigned   int                  `json:"unassigned"`
	Ended        bool                 `json:"ended"`
}

func (w documentWave) submitterName() string {
	for _, teacher := range w.Supervisors {
		if w.SubmitterID == teacher.ID {
			return teacher.Name
		}
	}
	return ""
}

type documentReceipt struct {
	SubmitterID       int    `json:"submitter_id,omitempty"`
	SubmittedBy       string `json:"submitted_by,omitempty"`
	ID                int    `json:"id"`
	Kind              string `json:"kind"`
	Version           int    `json:"version"`
	AttendanceVersion int    `json:"attendance_version"`
	Signer            string `json:"signer"`
	SignedAt          string `json:"signed_at"`
}
type documentGroup struct {
	documentWave
	Archived    bool              `json:"archived"`
	ReportStale bool              `json:"report_stale"`
	History     []documentReceipt `json:"history"`
	// Report is the state of the berita acara now; absent for upcoming and archived waves.
	Report *documentReportState `json:"report,omitempty"`
}

type documentReportState struct {
	Open       bool       `json:"open"`
	OpensAt    *time.Time `json:"opens_at,omitempty"`
	Present    int        `json:"present"`
	Registered int        `json:"registered"`
	Notes      string     `json:"notes,omitempty"`
	NoIncident bool       `json:"no_incident,omitempty"`
	// Unsigned names the supervisors missing on the latest signed report.
	Unsigned  []string `json:"unsigned,omitempty"`
	CanCosign bool     `json:"can_cosign,omitempty"`
}

func (s documentScope) reportState(q documentDB, w documentWave, a waveActivity) (*documentReportState, bool, error) {
	s.room = w.RoomID
	now, err := s.attendance(q, w, a)
	if err != nil {
		return nil, false, err
	}
	state := &documentReportState{Open: now.Open, OpensAt: now.OpensAt, Present: now.Present, Registered: len(now.Students)}
	r, err := s.latestReport(q, w.SessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return state, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if state.NoIncident = r.snapshot.Notes == noIncident; !state.NoIncident {
		state.Notes = r.snapshot.Notes
	}
	for _, p := range r.snapshot.Supervisors {
		if !p.Signed {
			state.Unsigned = append(state.Unsigned, p.Name)
		}
	}
	stale := now.changedSince(r.snapshot.Students)
	state.CanCosign = !stale && r.canCosign(s.teacher, w.Supervisors)
	return state, stale, nil
}

type documentDB interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

// Mirror ListActiveForRoom, with two differences for documentation: a wave must
// have started, and it remains signable after its end. Compare time.Time values,
// not SQLite text: storage can include different UTC offsets.
func (s documentScope) waves(q documentDB, session int) ([]documentWave, error) {
	return s.availableWaves(q, session, false)
}

func (s documentScope) availableWaves(q documentDB, session int, includeFuture bool) ([]documentWave, error) {
	if s.teacher != 0 {
		if session != 0 && session != s.session {
			return nil, errDocDenied
		}
		session = s.session
	}
	rows, err := q.Query(`SELECT COALESCE(i.id,0),COALESCE(i.teacher1_id,0),COALESCE(i.teacher1_name,''),COALESCE(i.teacher2_id,0),COALESCE(i.teacher2_name,''),es.id,r.id,t.name,CASE e.jenis WHEN 'ulangan' THEN 'Ulangan Harian' WHEN 'tryout' THEN 'Tryout' ELSE coalesce(nullif(trim(st.exam_title),''),'Ujian Sekolah') END,
 r.nama_ruang,CASE WHEN es.susulan_id IS NULL THEN coalesce(nullif(trim(e.nama),''),m.nama_mapel) ELSE 'Ujian susulan' END,
 CASE WHEN es.susulan_id IS NULL THEN m.nama_mapel ELSE coalesce((SELECT group_concat(x.nama_mapel,', ') FROM
 (SELECT DISTINCT gm.nama_mapel FROM exam_session g JOIN exam ge ON ge.id=g.exam_id JOIN mapel gm ON gm.id=ge.mapel_id
  JOIN exam_session_peserta sp ON sp.session_id=g.id AND sp.ruang_id=r.id
  WHERE g.susulan_id=es.id AND g.deleted_at IS NULL ORDER BY gm.nama_mapel) x),m.nama_mapel) END,
 coalesce(nullif(trim(es.nama),''),'Gelombang '||es.id),es.waktu_mulai,es.waktu_selesai,es.status='selesai',
 CASE WHEN es.susulan_id IS NOT NULL THEN NOT EXISTS(SELECT 1 FROM exam_session_peserta sp JOIN exam_session g ON g.id=sp.session_id
  WHERE g.susulan_id=es.id AND g.deleted_at IS NULL AND sp.ruang_id=r.id)
 ELSE NOT EXISTS(SELECT 1 FROM exam_session_kelas sk JOIN kelas k ON k.id=sk.kelas_id AND k.deleted_at IS NULL
 JOIN peserta p ON p.kelas_id=k.id AND p.tenant_id=k.tenant_id AND p.deleted_at IS NULL
 WHERE sk.session_id=es.id AND k.tenant_id=t.id AND (p.ruang_id=r.id OR
 (COALESCE(p.ruang_id,0)=0 AND (SELECT COUNT(*) FROM exam_session_ruang WHERE session_id=es.id)=1))
 AND NOT EXISTS(SELECT 1 FROM exam_elective_out x WHERE x.session_id=es.id AND x.peserta_id=p.id)) END,
 CASE WHEN (SELECT COUNT(*) FROM exam_session_ruang WHERE session_id=es.id)<>1 THEN
 (SELECT COUNT(*) FROM exam_session_kelas sk JOIN kelas k ON k.id=sk.kelas_id AND k.deleted_at IS NULL
 JOIN peserta p ON p.kelas_id=k.id AND p.tenant_id=k.tenant_id AND p.deleted_at IS NULL
 WHERE sk.session_id=es.id AND k.tenant_id=t.id AND COALESCE(p.ruang_id,0)=0
 AND NOT EXISTS(SELECT 1 FROM exam_elective_out x WHERE x.session_id=es.id AND x.peserta_id=p.id)) ELSE 0 END
 FROM exam_session es
 JOIN tenants t ON t.id=es.tenant_id AND t.deleted_at IS NULL AND t.is_active=1
 JOIN exam e ON e.id=es.exam_id AND e.tenant_id=t.id AND e.deleted_at IS NULL
 JOIN mapel m ON m.id=e.mapel_id AND m.tenant_id=t.id AND m.deleted_at IS NULL
 JOIN ruang r ON r.tenant_id=t.id AND r.deleted_at IS NULL
 LEFT JOIN settings st ON st.tenant_id=t.id
 LEFT JOIN published_staffing i ON i.tenant_id=t.id AND i.session_id=es.id AND i.room_id=r.id AND i.state='published'
 WHERE t.id=? AND (?=0 OR r.id=?) AND (?=0 OR es.id=?)
 AND (?=0 OR (i.id=? AND ? IN(i.teacher1_id,i.teacher2_id)))
 AND es.status IN ('aktif','terjadwal','selesai') AND es.deleted_at IS NULL AND e.soal_package_id IS NOT NULL
 AND (es.susulan_id=es.id OR EXISTS(SELECT 1 FROM exam_session_kelas esk JOIN kelas k ON k.id=esk.kelas_id
            WHERE esk.session_id=es.id AND k.tenant_id=t.id AND k.deleted_at IS NULL))
 AND (EXISTS(SELECT 1 FROM exam_session_ruang er WHERE er.session_id=es.id AND er.ruang_id=r.id)
      OR (NOT EXISTS(SELECT 1 FROM exam_session_ruang er WHERE er.session_id=es.id)
          AND EXISTS(SELECT 1 FROM exam_session_kelas esk JOIN peserta p ON p.kelas_id=esk.kelas_id
                     WHERE esk.session_id=es.id AND p.tenant_id=t.id AND p.deleted_at IS NULL AND p.ruang_id=r.id
                     AND NOT EXISTS(SELECT 1 FROM exam_elective_out x WHERE x.session_id=es.id AND x.peserta_id=p.id))))`,
		s.tenant, s.room, s.room, session, session, s.staffing, s.staffing, s.teacher)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := time.Now()
	var waves []documentWave
	for rows.Next() {
		var w documentWave
		var a, b documentSupervisor
		var assignment int
		if err = rows.Scan(&assignment, &a.ID, &a.Name, &b.ID, &b.Name, &w.SessionID, &w.RoomID, &w.School, &w.Title, &w.Room, &w.Exam, &w.Subject, &w.Wave, &w.Start, &w.End, &w.Ended, &w.Empty, &w.Unassigned); err != nil {
			return nil, err
		}
		if assignment != 0 {
			w.Supervisors = []documentSupervisor{a}
			if b.ID != 0 {
				w.Supervisors = append(w.Supervisors, b)
			}
			w.SubmitterID = s.teacher
			w.StaffingHash = documentHash([]any{assignment, s.teacher, w.Supervisors})
		}
		w.Upcoming = w.Start.After(now)
		if !w.Start.IsZero() && (includeFuture || !w.Upcoming) && w.End.After(w.Start) {
			w.Ended = w.Ended || !w.End.After(now)
			waves = append(waves, w)
		}
	}
	return waves, rows.Err()
}

func ListExamDocuments(c *fiber.Ctx) error {
	s, ok := examDocumentAccess(c, false)
	if !ok {
		return docDenied(c)
	}
	waves, err := s.availableWaves(db.DB, 0, true)
	if err != nil {
		return docFailure(c)
	}
	groups := make(map[[2]int]*documentGroup)
	for _, w := range waves {
		groups[[2]int{w.SessionID, w.RoomID}] = &documentGroup{documentWave: w, History: []documentReceipt{}}
	}
	rows, err := db.DB.Query(`SELECT id,kind,version,attendance_version,signer,signed_at,wave FROM signed_exam_documents
 WHERE tenant_id=? AND (?=0 OR room_id=?) AND (?=0 OR session_id=?) ORDER BY id DESC`, s.tenant, s.room, s.room, s.session, s.session)
	if err != nil {
		return docFailure(c)
	}
	defer rows.Close()
	for rows.Next() {
		var r documentReceipt
		var w documentWave
		var raw []byte
		if rows.Scan(&r.ID, &r.Kind, &r.Version, &r.AttendanceVersion, &r.Signer, &r.SignedAt, &raw) != nil || json.Unmarshal(raw, &w) != nil {
			return docFailure(c)
		}
		r.SubmitterID = w.SubmitterID
		r.SubmittedBy = w.submitterName()
		key := [2]int{w.SessionID, w.RoomID}
		if groups[key] == nil {
			groups[key] = &documentGroup{documentWave: w, Archived: true}
		}
		groups[key].History = append(groups[key].History, r)
	}
	if rows.Err() != nil {
		return docFailure(c)
	}
	rows.Close() // the queries below need the connection
	activity := map[int]waveActivity{}
	out := make([]*documentGroup, 0, len(groups))
	for _, g := range groups {
		var attendance, report int
		for _, v := range g.History {
			if v.Kind == "attendance" && attendance == 0 {
				attendance = v.Version
			}
			if v.Kind == "report" && report == 0 {
				report = v.AttendanceVersion
			}
		}
		if g.Archived || g.Upcoming {
			g.ReportStale = report > 0 && report != attendance
		} else {
			a, known := activity[g.SessionID]
			if !known {
				if a, err = s.activity(db.DB, g.SessionID); err != nil {
					return docFailure(c)
				}
				activity[g.SessionID] = a
			}
			if g.Report, g.ReportStale, err = s.reportState(db.DB, g.documentWave, a); err != nil {
				return docFailure(c)
			}
		}
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Archived != b.Archived {
			return !a.Archived
		}
		if a.Upcoming != b.Upcoming {
			return !a.Upcoming
		}
		if a.Upcoming && !a.Start.Equal(b.Start) {
			return a.Start.Before(b.Start)
		}
		if !a.Start.Equal(b.Start) {
			return a.Start.After(b.Start)
		}
		if a.SessionID != b.SessionID {
			return a.SessionID > b.SessionID
		}
		return a.Room < b.Room
	})
	return utils.SuccessResponse(c, out, "")
}

type documentStudent struct {
	ID      int    `json:"id"`
	Number  string `json:"number"`
	Name    string `json:"name"`
	Class   string `json:"class_name"`
	Present *bool  `json:"present"`
}

// An unassigned participant can belong to a room by class only if that
// class's wave explicitly names exactly one room. Never count a student twice.
// A makeup sitting mixes subjects, so its class column also names the subject.
func (s documentScope) roster(q documentDB, session int) ([]documentStudent, error) {
	rows, err := q.Query(`SELECT p.id,p.no_id,p.nama_peserta,k.nama_kelas
 FROM exam_session_kelas esk JOIN kelas k ON k.id=esk.kelas_id AND k.deleted_at IS NULL
 JOIN peserta p ON p.kelas_id=k.id AND p.tenant_id=k.tenant_id AND p.deleted_at IS NULL
 WHERE esk.session_id=? AND k.tenant_id=? AND (p.ruang_id=? OR
 (COALESCE(p.ruang_id,0)=0 AND (SELECT COUNT(*) FROM exam_session_ruang WHERE session_id=?)=1))
 AND NOT EXISTS(SELECT 1 FROM exam_elective_out x WHERE x.session_id=esk.session_id AND x.peserta_id=p.id)
 UNION ALL
 SELECT p.id,p.no_id,p.nama_peserta,coalesce(k.nama_kelas||' · ','')||m.nama_mapel
 FROM exam_session g JOIN exam_session_peserta sp ON sp.session_id=g.id AND sp.ruang_id=?
 JOIN peserta p ON p.id=sp.peserta_id AND p.tenant_id=g.tenant_id AND p.deleted_at IS NULL
 JOIN exam e ON e.id=g.exam_id JOIN mapel m ON m.id=e.mapel_id
 LEFT JOIN kelas k ON k.id=p.kelas_id AND k.deleted_at IS NULL
 WHERE g.susulan_id=? AND g.tenant_id=? AND g.deleted_at IS NULL
 ORDER BY 4,2,1`, session, s.tenant, s.room, session, s.room, session, s.tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []documentStudent{}
	for rows.Next() {
		var student documentStudent
		if err = rows.Scan(&student.ID, &student.Number, &student.Name, &student.Class); err != nil {
			return nil, err
		}
		list = append(list, student)
	}
	return list, rows.Err()
}

func ExamDocumentRoster(c *fiber.Ctx) error {
	s, ok := examDocumentAccess(c, true)
	if !ok || s.room != c.QueryInt("room_id") {
		return docDenied(c)
	}
	id := c.QueryInt("session_id")
	if id <= 0 {
		return docMissing(c)
	}
	if err := s.checkWave(db.DB, id); err != nil {
		return snapshotError(c, err)
	}
	waves, err := s.waves(db.DB, id)
	if err != nil {
		return docFailure(c)
	}
	if len(waves) != 1 {
		return docMissing(c)
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return docFailure(c)
	}
	defer tx.Rollback()
	list, err := s.roster(tx, id)
	if err != nil {
		return docFailure(c)
	}
	// Students seen in the exam are marked present already. The others stay open until the
	// report opens, because early in the exam they may still be on their way.
	activity, err := s.activity(tx, id)
	if err != nil {
		return docFailure(c)
	}
	now, err := s.attendance(tx, waves[0], activity)
	if err != nil {
		return docFailure(c)
	}
	recorded := make(map[int]*bool, len(now.Students))
	for _, p := range now.Students {
		if *p.Present || now.Open {
			recorded[p.ID] = p.Present
		}
	}
	for i, p := range list {
		list[i].Present = recorded[p.ID]
	}
	baseArg := c.Query("base_version")
	if baseArg == "" {
		return utils.SuccessResponse(c, list, "")
	}
	base, err := strconv.Atoi(baseArg)
	if err != nil || base < 0 {
		return utils.ErrorResponse(c, 400, "Versi daftar hadir tidak valid.")
	}
	var previous documentSnapshot
	var version int
	var raw []byte
	err = tx.QueryRow(`SELECT version,snapshot FROM signed_exam_documents
	 WHERE tenant_id=? AND room_id=? AND session_id=? AND kind='attendance' ORDER BY version DESC LIMIT 1`,
		s.tenant, s.room, id).Scan(&version, &raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return docFailure(c)
	}
	if base != version {
		return snapshotError(c, errDocChanged)
	}
	needsReview, removed := 0, 0
	if version != 0 {
		if json.Unmarshal(raw, &previous) != nil {
			return docFailure(c)
		}
		saved := make(map[int]documentStudent, len(previous.Students))
		for _, item := range previous.Students {
			saved[item.ID] = item
		}
		for i, item := range list {
			old, found := saved[item.ID]
			delete(saved, item.ID)
			if found && old.Name == item.Name && old.Number == item.Number && old.Class == item.Class && old.Present != nil {
				if list[i].Present == nil {
					list[i].Present = old.Present
				}
			} else {
				needsReview++
			}
		}
		removed = len(saved)
	}
	return utils.SuccessResponse(c, fiber.Map{
		"students": list, "needs_review": needsReview, "removed": removed,
	}, "")
}

func DownloadExamDocument(c *fiber.Ctx) error {
	s, ok := examDocumentAccess(c, false)
	if !ok {
		return docDenied(c)
	}
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil || id <= 0 {
		return docMissing(c)
	}
	var pdf []byte
	var kind string
	var version, room, session int
	err = db.DB.QueryRow(`SELECT pdf,kind,version,room_id,session_id FROM signed_exam_documents
 WHERE id=? AND tenant_id=? AND (?=0 OR room_id=?) AND (?=0 OR session_id=?)`, id, s.tenant, s.room, s.room, s.session, s.session).Scan(&pdf, &kind, &version, &room, &session)
	if errors.Is(err, sql.ErrNoRows) {
		return docMissing(c)
	}
	if err != nil {
		return docFailure(c)
	}
	label := "daftar-hadir"
	if kind == "report" {
		label = "berita-acara"
	}
	if c.Query("signature") == "none" {
		label += "-tanpa-tanda-tangan"
		if pdf, err = s.unsignedCopy(db.DB, id); err != nil {
			return docFailure(c)
		}
	}
	c.Set("Content-Type", "application/pdf")
	c.Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s-ruang-%d-sesi-%d-v%d.pdf\"", label, room, session, version))
	return c.Send(pdf)
}
