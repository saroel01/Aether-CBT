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

// Supervisors authenticate as rooms. The human name is declared on each document;
// it must never be used as an authorization key.
type documentScope struct {
	tenant, room int
}

func examDocumentAccess(c *fiber.Ctx, writing bool) (documentScope, bool) {
	c.Set("Cache-Control", "private, no-store")
	tenant, _ := c.Locals("tenant_id").(int)
	user, _ := c.Locals("user_id").(int)
	role, _ := c.Locals("role").(string)
	if tenant > 0 && user > 0 {
		if role == "supervisor" {
			return documentScope{tenant, user}, true
		}
		if !writing && (role == "admin" || role == "superadmin") {
			return documentScope{tenant, 0}, true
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
	SessionID  int       `json:"session_id"`
	RoomID     int       `json:"room_id"`
	School     string    `json:"school"`
	Title      string    `json:"title"`
	Room       string    `json:"room"`
	Account    string    `json:"account"`
	Exam       string    `json:"exam"`
	Subject    string    `json:"subject"`
	Wave       string    `json:"wave"`
	Start      time.Time `json:"start"`
	End        time.Time `json:"end"`
	Empty      bool      `json:"empty"`
	Unassigned int       `json:"unassigned"`
	Ended      bool      `json:"ended"`
}
type documentReceipt struct {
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
}
type documentDB interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

// Mirror ListActiveForRoom, with two differences for documentation: a wave must
// have started, and it remains signable after its end. Compare time.Time values,
// not SQLite text: storage can include different UTC offsets.
func (s documentScope) waves(q documentDB, session int) ([]documentWave, error) {
	rows, err := q.Query(`SELECT es.id,r.id,t.name,coalesce(nullif(trim(st.exam_title),''),'Ujian Sekolah'),
 r.nama_ruang,r.username,coalesce(nullif(trim(e.nama),''),m.nama_mapel),m.nama_mapel,
 coalesce(nullif(trim(es.nama),''),'Gelombang '||es.id),es.waktu_mulai,es.waktu_selesai,es.status='selesai',
 NOT EXISTS(SELECT 1 FROM exam_session_kelas sk JOIN kelas k ON k.id=sk.kelas_id AND k.deleted_at IS NULL
 JOIN peserta p ON p.kelas_id=k.id AND p.tenant_id=k.tenant_id AND p.deleted_at IS NULL
 WHERE sk.session_id=es.id AND k.tenant_id=t.id AND (p.ruang_id=r.id OR
 (COALESCE(p.ruang_id,0)=0 AND (SELECT COUNT(*) FROM exam_session_ruang WHERE session_id=es.id)=1))),
 CASE WHEN (SELECT COUNT(*) FROM exam_session_ruang WHERE session_id=es.id)<>1 THEN
 (SELECT COUNT(*) FROM exam_session_kelas sk JOIN kelas k ON k.id=sk.kelas_id AND k.deleted_at IS NULL
 JOIN peserta p ON p.kelas_id=k.id AND p.tenant_id=k.tenant_id AND p.deleted_at IS NULL
 WHERE sk.session_id=es.id AND k.tenant_id=t.id AND COALESCE(p.ruang_id,0)=0) ELSE 0 END
 FROM exam_session es
 JOIN tenants t ON t.id=es.tenant_id AND t.deleted_at IS NULL AND t.is_active=1
 JOIN exam e ON e.id=es.exam_id AND e.tenant_id=t.id AND e.deleted_at IS NULL
 JOIN mapel m ON m.id=e.mapel_id AND m.tenant_id=t.id AND m.deleted_at IS NULL
 JOIN ruang r ON r.tenant_id=t.id AND r.deleted_at IS NULL
 LEFT JOIN settings st ON st.tenant_id=t.id
 WHERE t.id=? AND (?=0 OR r.id=?) AND (?=0 OR es.id=?)
 AND es.status IN ('aktif','terjadwal','selesai') AND es.deleted_at IS NULL AND e.soal_package_id IS NOT NULL
 AND EXISTS(SELECT 1 FROM exam_session_kelas esk JOIN kelas k ON k.id=esk.kelas_id
            WHERE esk.session_id=es.id AND k.tenant_id=t.id AND k.deleted_at IS NULL)
 AND (EXISTS(SELECT 1 FROM exam_session_ruang er WHERE er.session_id=es.id AND er.ruang_id=r.id)
      OR (NOT EXISTS(SELECT 1 FROM exam_session_ruang er WHERE er.session_id=es.id)
          AND EXISTS(SELECT 1 FROM exam_session_kelas esk JOIN peserta p ON p.kelas_id=esk.kelas_id
                     WHERE esk.session_id=es.id AND p.tenant_id=t.id AND p.deleted_at IS NULL AND p.ruang_id=r.id)))`,
		s.tenant, s.room, s.room, session, session)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := time.Now()
	var waves []documentWave
	for rows.Next() {
		var w documentWave
		if err = rows.Scan(&w.SessionID, &w.RoomID, &w.School, &w.Title, &w.Room, &w.Account, &w.Exam, &w.Subject, &w.Wave, &w.Start, &w.End, &w.Ended, &w.Empty, &w.Unassigned); err != nil {
			return nil, err
		}
		if !w.Start.IsZero() && !w.Start.After(now) && w.End.After(w.Start) {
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
	waves, err := s.waves(db.DB, 0)
	if err != nil {
		return docFailure(c)
	}
	groups := make(map[[2]int]*documentGroup)
	for _, w := range waves {
		groups[[2]int{w.SessionID, w.RoomID}] = &documentGroup{documentWave: w, History: []documentReceipt{}}
	}
	rows, err := db.DB.Query(`SELECT id,kind,version,attendance_version,signer,signed_at,wave FROM signed_exam_documents
 WHERE tenant_id=? AND (?=0 OR room_id=?) ORDER BY id DESC`, s.tenant, s.room, s.room)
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
		key := [2]int{w.SessionID, w.RoomID}
		if groups[key] == nil {
			groups[key] = &documentGroup{documentWave: w, Archived: true}
		}
		groups[key].History = append(groups[key].History, r)
	}
	if rows.Err() != nil {
		return docFailure(c)
	}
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
		g.ReportStale = report > 0 && report != attendance
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Archived != b.Archived {
			return !a.Archived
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
func (s documentScope) roster(q documentDB, session int) ([]documentStudent, error) {
	rows, err := q.Query(`SELECT p.id,p.no_id,p.nama_peserta,k.nama_kelas
 FROM exam_session_kelas esk JOIN kelas k ON k.id=esk.kelas_id AND k.deleted_at IS NULL
 JOIN peserta p ON p.kelas_id=k.id AND p.tenant_id=k.tenant_id AND p.deleted_at IS NULL
 WHERE esk.session_id=? AND k.tenant_id=? AND (p.ruang_id=? OR
 (COALESCE(p.ruang_id,0)=0 AND (SELECT COUNT(*) FROM exam_session_ruang WHERE session_id=?)=1))
 ORDER BY k.nama_kelas,p.no_id,p.id`, session, s.tenant, s.room, session)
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
	waves, err := s.waves(db.DB, id)
	if err != nil {
		return docFailure(c)
	}
	if len(waves) != 1 {
		return docMissing(c)
	}
	list, err := s.roster(db.DB, id)
	if err != nil {
		return docFailure(c)
	}
	return utils.SuccessResponse(c, list, "")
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
 WHERE id=? AND tenant_id=? AND (?=0 OR room_id=?)`, id, s.tenant, s.room, s.room).Scan(&pdf, &kind, &version, &room, &session)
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
	c.Set("Content-Type", "application/pdf")
	c.Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s-ruang-%d-sesi-%d-v%d.pdf\"", label, room, session, version))
	return c.Send(pdf)
}
