package handlers

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/utils"
)

type documentInput struct {
	Mode           string    `json:"mode,omitempty"`
	StaffingHash   string    `json:"staffing_hash,omitempty"`
	PartnerStrokes [][][]int `json:"partner_strokes,omitempty"`
	Kind           string    `json:"kind"`
	SessionID      int       `json:"session_id"`
	RoomID         int       `json:"room_id"`
	BaseVersion    int       `json:"base_version"`
	Signer         string    `json:"signer"`
	Attendance     []struct {
		ID      int   `json:"id"`
		Present *bool `json:"present"`
	} `json:"attendance,omitempty"`
	NoIncident  bool      `json:"no_incident,omitempty"`
	Notes       string    `json:"notes,omitempty"`
	PreviewHash string    `json:"preview_hash,omitempty"`
	RequestID   string    `json:"request_id,omitempty"`
	Strokes     [][][]int `json:"strokes,omitempty"`
}

type documentSnapshot struct {
	Address         string `json:"address,omitempty"`
	Timezone        string `json:"timezone,omitempty"`
	LogoHash        string `json:"logo_hash,omitempty"`
	logo            []byte
	paper           bool
	attendanceKnown bool
	Schedule        string `json:"schedule"`
	documentWave
	Kind              string            `json:"kind"`
	Version           int               `json:"version"`
	Signer            string            `json:"signer"`
	AttendanceVersion int               `json:"attendance_version"`
	Students          []documentStudent `json:"students"`
	Present           int               `json:"present"`
	Notes             string            `json:"notes"`
}

func validDocumentText(s string, maxRunes int, multiline bool) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxRunes {
		return false
	}
	for _, r := range s {
		if (unicode.IsControl(r) && !(multiline && r == '\n')) || unicode.Is(unicode.Cf, r) || r > 0xffff {
			return false
		}
	}
	return true
}

// The signature is bounded pen data, not arbitrary file content. Strokes are
// converted to vector paths in the PDF; the original coordinates aren't stored.
func validDocumentInk(strokes [][][]int) bool {
	if len(strokes) > 128 {
		return false
	}
	points := 0
	length := 0.0
	for _, stroke := range strokes {
		points += len(stroke)
		if len(stroke) < 2 || points > 6000 {
			return false
		}
		for i, p := range stroke {
			if len(p) != 2 || p[0] < 0 || p[0] > 1000 || p[1] < 0 || p[1] > 300 {
				return false
			}
			if i > 0 {
				length += math.Hypot(float64(p[0]-stroke[i-1][0]), float64(p[1]-stroke[i-1][1]))
			}
		}
	}
	return points >= 3 && length >= 35
}

func decodeDocument(c *fiber.Ctx, s documentScope, sign bool) (documentInput, string) {
	var in documentInput
	if len(c.Body()) > 192*1024 || !utf8.Valid(c.Body()) {
		return in, "Isi dokumen terlalu besar atau tidak terbaca."
	}
	dec := json.NewDecoder(bytes.NewReader(c.Body()))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || in.SessionID <= 0 || in.BaseVersion < 0 {
		return in, "Periksa data dokumen."
	}
	if in.RoomID != s.room {
		return in, "Ruang tidak sesuai."
	}
	in.Signer = strings.TrimSpace(in.Signer)
	in.Notes = strings.TrimSpace(strings.ReplaceAll(in.Notes, "\r\n", "\n"))
	if s.teacher != 0 {
		if in.Signer != "" || len(in.StaffingHash) != 64 || (in.Mode != "single" && !(in.Mode == "both" && in.Kind == "report")) {
			return in, "Pilih pengawas yang akan menandatangani."
		}
	} else if in.Mode != "" || in.StaffingHash != "" || !validDocumentText(in.Signer, 100, false) || strings.IndexFunc(in.Signer, unicode.IsLetter) < 0 {
		return in, "Isi nama pengawas yang menandatangani."
	}
	switch in.Kind {
	case "attendance":
		if len(in.Attendance) == 0 || in.Notes != "" || in.NoIncident {
			return in, "Lengkapi daftar hadir."
		}
	case "report":
		if len(in.Attendance) != 0 || (in.Notes != "") == in.NoIncident || !validDocumentText(in.Notes, 1500, true) {
			return in, "Isi catatan kejadian atau pilih Tidak ada kejadian."
		}
	default:
		return in, "Jenis dokumen tidak dikenal."
	}
	if sign {
		if _, err := uuid.Parse(in.RequestID); err != nil || len(in.RequestID) != 36 || len(in.PreviewHash) != 64 {
			return in, "Periksa dokumen kembali."
		}
		if !validDocumentInk(in.Strokes) {
			return in, "Tanda tangan belum jelas. Silakan ulangi."
		}
		if in.Mode == "both" {
			if !validDocumentInk(in.PartnerStrokes) || documentHash(in.Strokes) == documentHash(in.PartnerStrokes) {
				return in, "Kedua pengawas perlu menandatangani sendiri pada kolom masing-masing."
			}
		} else if len(in.PartnerStrokes) != 0 {
			return in, "Periksa kembali jumlah tanda tangan."
		}
	} else if in.RequestID != "" || len(in.Strokes) > 0 || len(in.PartnerStrokes) > 0 {
		return in, "Periksa dokumen sebelum menandatangani."
	}
	return in, ""
}

var errDocOngoing = errors.New("wave has not ended")
var errDocChanged = errors.New("document changed")
var errDocUnmarked = errors.New("unmarked attendance")
var errDocNoAttendance = errors.New("unsigned attendance")

func (s documentScope) snapshot(q documentDB, in documentInput) (documentSnapshot, error) {
	var d documentSnapshot
	if err := s.checkWave(q, in.SessionID); err != nil {
		return d, err
	}
	waves, err := s.waves(q, in.SessionID)
	if err != nil {
		return d, err
	}
	if len(waves) != 1 {
		return d, sql.ErrNoRows
	}
	var base int
	err = q.QueryRow(`SELECT COALESCE(MAX(version),0) FROM signed_exam_documents
 WHERE tenant_id=? AND room_id=? AND session_id=? AND kind=?`, s.tenant, s.room, in.SessionID, in.Kind).Scan(&base)
	if err != nil {
		return d, err
	}
	if base != in.BaseVersion {
		return d, errDocChanged
	}
	if in.Kind == "attendance" {
		d.documentWave = waves[0]
		d.Ended = false // Ending the wave does not invalidate a reviewed roll call.
		d.Students, err = s.roster(q, in.SessionID)
		if err != nil {
			return d, err
		}
		if len(d.Students) != len(in.Attendance) {
			return d, errDocChanged
		}
		decisions := make(map[int]*bool, len(in.Attendance))
		for _, a := range in.Attendance {
			if a.Present == nil || decisions[a.ID] != nil {
				return d, errDocUnmarked
			}
			decisions[a.ID] = a.Present
		}
		for i, p := range d.Students {
			present := decisions[p.ID]
			if present == nil {
				return d, errDocChanged
			}
			d.Students[i].Present = present
			if *present {
				d.Present++
			}
		}
		d.AttendanceVersion = base + 1
	} else {
		if !waves[0].Ended {
			return d, errDocOngoing
		}
		// The report belongs to the signed roll call, not a mutable student list.
		var raw []byte
		err = q.QueryRow(`SELECT snapshot FROM signed_exam_documents
  WHERE tenant_id=? AND room_id=? AND session_id=? AND kind='attendance'
  ORDER BY version DESC LIMIT 1`, s.tenant, s.room, in.SessionID).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return d, errDocNoAttendance
		}
		if err != nil {
			return d, err
		}
		if err = json.Unmarshal(raw, &d); err != nil {
			return d, err
		}
		d.Account = waves[0].Account
		d.Notes = in.Notes
		if in.NoIncident {
			d.Notes = "Tidak ada kejadian."
		}
	}
	d.Kind = in.Kind
	if err = d.selectSigners(waves[0], in); err != nil {
		return d, err
	}
	if err = s.loadProfile(q, &d); err != nil {
		return d, err
	}
	if in.Kind == "attendance" {
		d.Schedule = documentScheduleIn(d.Start, d.End, d.Timezone)
	}
	d.Version = base + 1
	if !printableDocument(d) {
		return d, errDocumentText
	}
	return d, nil
}
func snapshotError(c *fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, service.ErrHandoffConflict):
		return handoffTransferError(c, err)
	case errors.Is(err, errDocDenied):
		return docDenied(c)
	case errors.Is(err, errDocOngoing):
		return utils.ErrorResponse(c, 409, "Berita acara dapat dibuat setelah gelombang selesai.")
	case errors.Is(err, errDocumentText):
		return utils.ErrorResponse(c, 400, "Periksa nama dan catatan. Ada karakter yang tidak dapat dicetak.")
	case errors.Is(err, errDocChanged):
		return docStale(c)
	case errors.Is(err, sql.ErrNoRows):
		return docMissing(c)
	case errors.Is(err, errDocUnmarked):
		return utils.ErrorResponse(c, 400, "Tentukan kehadiran setiap peserta.")
	case errors.Is(err, errDocNoAttendance):
		return utils.ErrorResponse(c, 409, "Kirim daftar hadir terlebih dahulu.")
	default:
		return docFailure(c)
	}
}
func documentHash(v any) string {
	b, _ := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func PreviewExamDocument(c *fiber.Ctx) error {
	s, ok := examDocumentAccess(c, true)
	if !ok {
		return docDenied(c)
	}
	in, msg := decodeDocument(c, s, false)
	if in.RoomID != s.room && in.RoomID != 0 {
		return docDenied(c)
	}
	if msg != "" {
		return utils.ErrorResponse(c, 400, msg)
	}
	if err := validateSigningHandoff(c, db.DB, s, in.SessionID); err != nil {
		return snapshotError(c, err)
	}
	d, err := s.snapshot(db.DB, in)
	if err != nil {
		return snapshotError(c, err)
	}
	return utils.SuccessResponse(c, fiber.Map{"document": d, "preview_hash": documentHash(d)}, "")
}

func (s documentScope) replay(q documentDB, session int, id, hash string) (documentReceipt, error) {
	var old documentReceipt
	var savedHash string
	var savedWave documentWave
	var raw []byte
	var assignment int
	err := q.QueryRow(`SELECT id,kind,version,attendance_version,signer,signed_at,request_hash,wave,COALESCE(staffing_id,0)
 FROM signed_exam_documents WHERE tenant_id=? AND room_id=? AND request_id=?`, s.tenant, s.room, id).Scan(
		&old.ID, &old.Kind, &old.Version, &old.AttendanceVersion, &old.Signer, &old.SignedAt, &savedHash, &raw, &assignment)
	if err != nil {
		return old, err
	}
	if err = json.Unmarshal(raw, &savedWave); err != nil {
		return old, err
	}
	if savedHash != hash || savedWave.SubmitterID != s.teacher || savedWave.SessionID != session || assignment != s.staffing {
		return old, errDocChanged
	}
	old.SubmittedBy = savedWave.submitterName()
	old.SubmitterID = savedWave.SubmitterID
	return old, nil
}
func SignExamDocument(c *fiber.Ctx) error {
	s, ok := examDocumentAccess(c, true)
	if !ok {
		return docDenied(c)
	}
	in, msg := decodeDocument(c, s, true)
	if in.RoomID != s.room && in.RoomID != 0 {
		return docDenied(c)
	}
	if msg != "" {
		return utils.ErrorResponse(c, 400, msg)
	}
	if err := validateSigningHandoff(c, db.DB, s, in.SessionID); err != nil {
		return snapshotError(c, err)
	}
	if err := s.checkWave(db.DB, in.SessionID); err != nil {
		return snapshotError(c, err)
	}
	hash := documentHash(in)
	if old, err := s.replay(db.DB, in.SessionID, in.RequestID, hash); err == nil {
		return utils.SuccessResponse(c, old, "Dokumen sudah diterima.")
	} else if !errors.Is(err, sql.ErrNoRows) {
		return snapshotError(c, err)
	}
	d, err := s.snapshot(db.DB, in)
	if err != nil || documentHash(d) != in.PreviewHash {
		// A concurrent copy may have committed between the idempotency and version reads.
		if old, retryErr := s.replay(db.DB, in.SessionID, in.RequestID, hash); retryErr == nil {
			return utils.SuccessResponse(c, old, "Dokumen sudah diterima.")
		}
		if err != nil {
			return snapshotError(c, err)
		}
		return docStale(c)
	}
	signed := time.Now().UTC().Truncate(time.Second)
	pdf, err := renderExamDocument(d, signed, in.Strokes, in.PartnerStrokes)
	if err != nil {
		return docFailure(c)
	}
	// Rendering can take longer than an exam autosave. Keep it OUT of the SQLite
	// writer lock, then recompute the entire approved state under BEGIN IMMEDIATE.
	tx, err := db.DB.Begin()
	if err != nil {
		return docFailure(c)
	}
	defer tx.Rollback()
	if err := validateSigningHandoff(c, tx, s, in.SessionID); err != nil {
		return snapshotError(c, err)
	}
	if old, err := s.replay(tx, in.SessionID, in.RequestID, hash); err == nil {
		return utils.SuccessResponse(c, old, "Dokumen sudah diterima.")
	} else if !errors.Is(err, sql.ErrNoRows) {
		return snapshotError(c, err)
	}
	current, err := s.snapshot(tx, in)
	if err != nil {
		return snapshotError(c, err)
	}
	if documentHash(current) != in.PreviewHash {
		return docStale(c)
	}
	wave, _ := json.Marshal(d.documentWave)
	snapshot, _ := json.Marshal(d)
	r := documentReceipt{SubmittedBy: d.submitterName(), SubmitterID: s.teacher, Kind: d.Kind, Version: d.Version, AttendanceVersion: d.AttendanceVersion, Signer: d.Signer, SignedAt: signed.Format(time.RFC3339)}
	res, err := tx.Exec(`INSERT INTO signed_exam_documents
 (tenant_id,room_id,session_id,kind,version,attendance_version,signer,signed_at,request_id,request_hash,wave,snapshot,pdf,submitter_teacher_id,staffing_id)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,nullif(?,0),nullif(?,0))`, s.tenant, s.room, in.SessionID, r.Kind, r.Version, r.AttendanceVersion, r.Signer, r.SignedAt, in.RequestID, hash, string(wave), string(snapshot), pdf, s.teacher, s.staffing)
	if err != nil {
		return docFailure(c)
	}
	id, err := res.LastInsertId()
	if err != nil || tx.Commit() != nil {
		return docFailure(c)
	}
	r.ID = int(id)
	return utils.SuccessResponse(c, r, "Dokumen diterima.")
}

func validateSigningHandoff(c *fiber.Ctx, q service.HandoffDocumentDB, s documentScope, session int) error {
	return service.ValidateHandoffDocumentSigning(c.UserContext(), q, int64(s.tenant), int64(session), int64(s.room), int64(s.staffing), int64(s.teacher))
}
