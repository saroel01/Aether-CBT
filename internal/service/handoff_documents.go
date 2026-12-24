package service

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/saroel01/aether-cbt/internal/handoff"
)

const (
	maxDocumentPDF   = 8 << 20
	maxDocumentSet   = 64 << 20
	maxDocumentCount = 500
)

type documentReturn struct {
	Version                            int
	TransferID, WaveDigest, PlanDigest string
	Documents                          []transferredDocument
}

type transferredDocument struct {
	Room, Kind                                         string
	Version, AttendanceVersion                         int
	AttendanceDigest, RequestID, RequestHash, PDFHash  string
	Signer, SubmitterUsername, SubmitterName, SignedAt string
	// Keep the original JSON bytes alongside exactly the original PDF.
	Wave, Snapshot, PDF []byte
}

type documentSnapshotProof struct {
	SessionID         int64     `json:"session_id"`
	RoomID            int64     `json:"room_id"`
	Room              string    `json:"room"`
	Kind              string    `json:"kind"`
	Version           int       `json:"version"`
	AttendanceVersion int       `json:"attendance_version"`
	Start             time.Time `json:"start"`
	End               time.Time `json:"end"`
	Signer            string    `json:"signer"`
	SubmitterID       int64     `json:"submitter_id"`
	Supervisors       []struct {
		ID     int64  `json:"id"`
		Name   string `json:"name"`
		Signed bool   `json:"signed"`
	} `json:"supervisors"`
	Students []docStudentProof `json:"students"`
	Present  int               `json:"present"`
}
type docStudentProof struct {
	Number  string `json:"number"`
	Name    string `json:"name"`
	Class   string `json:"class_name"`
	Present *bool  `json:"present"`
}

type ArchivedDocument struct {
	ID                int64  `json:"id"`
	Room              string `json:"room"`
	Kind              string `json:"kind"`
	Version           int    `json:"version"`
	AttendanceVersion int    `json:"attendance_version"`
	Signer            string `json:"signer"`
	SubmittedBy       string `json:"submitted_by"`
	SignedAt          string `json:"signed_at"`
	PDFHash           string `json:"pdf_sha256"`
}

var errDocumentPlan = fmt.Errorf("%w: serah terima dokumen memerlukan penugasan pengawas yang cocok pada kedua server", ErrHandoffConflict)

func (p *WaveDocumentPlan) room(name string) *WaveDocumentRoom {
	for i := range p.Rooms {
		if p.Rooms[i].Name == name {
			return &p.Rooms[i]
		}
	}
	return nil
}

func parseDocProof(d transferredDocument, plan *WaveDocumentPlan) (documentSnapshotProof, error) {
	var s, w documentSnapshotProof
	if len(d.PDF) < 12 || len(d.PDF) > maxDocumentPDF || !bytes.HasPrefix(d.PDF, []byte("%PDF-")) ||
		!bytes.HasSuffix(bytes.TrimSpace(d.PDF), []byte("%%EOF")) || handoffBytesDigest(d.PDF) != d.PDFHash ||
		len(d.Snapshot) > 4<<20 || len(d.Wave) > 64<<10 || uuid.Validate(d.RequestID) != nil ||
		!validHandoffDigest(d.RequestHash) || !validHandoffDigest(d.AttendanceDigest) ||
		(d.Kind != "attendance" && d.Kind != "report") || d.Version < 1 || d.AttendanceVersion < 0 || (d.Kind == "attendance" && d.AttendanceVersion == 0) {
		return s, ErrHandoffConflict
	}
	if _, err := time.Parse(time.RFC3339, d.SignedAt); err != nil {
		return s, ErrHandoffConflict
	}
	if json.Unmarshal(d.Snapshot, &s) != nil || json.Unmarshal(d.Wave, &w) != nil {
		return s, ErrHandoffConflict
	}
	r := plan.room(d.Room)
	if r == nil || s.SessionID <= 0 || s.RoomID <= 0 || s.SessionID != w.SessionID || s.RoomID != w.RoomID ||
		s.Kind != d.Kind || s.Version != d.Version || s.AttendanceVersion != d.AttendanceVersion || s.Room != d.Room || w.Room != d.Room ||
		s.Start.Unix() != plan.Start || s.End.Unix() != plan.End || !s.Start.Equal(w.Start) || !s.End.Equal(w.End) ||
		s.Signer != d.Signer || len(s.Supervisors) != len(r.Teachers) || len(w.Supervisors) != len(r.Teachers) || s.SubmitterID != w.SubmitterID || s.SubmitterID <= 0 ||
		(len(s.Supervisors) == 2 && s.Supervisors[0].ID == s.Supervisors[1].ID) {
		return s, ErrHandoffConflict
	}
	if d.Kind == "attendance" && (d.AttendanceVersion != d.Version || d.AttendanceDigest != d.PDFHash) {
		return s, ErrHandoffConflict
	}
	// A report whose attendance came from the exam itself refers to no roll call.
	if d.AttendanceVersion == 0 && d.AttendanceDigest != d.PDFHash {
		return s, ErrHandoffConflict
	}
	var names []string
	matched := false
	for i, p := range s.Supervisors {
		if p.ID <= 0 || p != w.Supervisors[i] || p.Name != r.Teachers[i].Name {
			return s, ErrHandoffConflict
		}
		if p.Signed {
			names = append(names, p.Name)
		}
		if p.ID == s.SubmitterID {
			matched = p.Signed && r.Teachers[i].Username == d.SubmitterUsername && p.Name == d.SubmitterName
		}
	}
	if !matched || strings.Join(names, " dan ") != d.Signer || len(s.Students) != len(r.Students) {
		return s, ErrHandoffConflict
	}
	roster := make(map[string]HandoffStudent, len(r.Students))
	for _, p := range r.Students {
		roster[p.Number] = p
	}
	present := 0
	seen := make(map[string]bool, len(r.Students))
	for _, p := range s.Students {
		want, ok := roster[p.Number]
		if !ok || seen[p.Number] || p.Present == nil || p.Name != want.Name || p.Class != want.Class {
			return s, ErrHandoffConflict
		}
		seen[p.Number] = true
		if *p.Present {
			present++
		}
	}
	if s.Present != present {
		return s, ErrHandoffConflict
	}
	return s, nil
}

func sameDocRoster(a, b []docStudentProof) bool {
	if len(a) != len(b) {
		return false
	}
	aa := append([]docStudentProof(nil), a...)
	bb := append([]docStudentProof(nil), b...)
	sort.Slice(aa, func(i, j int) bool { return aa[i].Number < aa[j].Number })
	sort.Slice(bb, func(i, j int) bool { return bb[i].Number < bb[j].Number })
	for i, p := range aa {
		q := bb[i]
		if p.Number != q.Number || p.Name != q.Name || p.Class != q.Class || p.Present == nil || q.Present == nil || *p.Present != *q.Present {
			return false
		}
	}
	return true
}

func (h HandoffCoordinator) ExportDocuments(ctx context.Context, tenant, session, roomID int64, peerID string) ([]byte, error) {
	if tenant <= 0 || session <= 0 || roomID < 0 || !validHandoffDigest(peerID) {
		return nil, ErrHandoffConflict
	}
	secret, peer, err := HandoffKeys(ctx, h.DB, tenant, peerID)
	if err != nil {
		return nil, err
	}
	var archive documentReturn
	err = h.inspect(ctx, func(tx *sql.Tx) error {
		var local Handoff
		var phase, closed string
		err := tx.QueryRowContext(ctx, `SELECT h.id,h.snapshot_digest,h.state,s.status FROM exam_handoff h
		 JOIN exam_session s ON s.id=h.session_id AND s.tenant_id=h.tenant_id
		 WHERE h.tenant_id=? AND h.session_id=? AND h.peer_id=? AND h.direction='destination'`, tenant, session, peerID).Scan(
			&local.ID, &local.SnapshotDigest, &phase, &closed)
		if err != nil {
			return err
		}
		if (phase != "active" && phase != "sealed") || closed != "selesai" {
			return fmt.Errorf("%w: selesaikan gelombang lokal sebelum mengirim dokumen", ErrHandoffConflict)
		}
		plan, digest, err := loadDocumentPlan(ctx, tx, local.ID)
		if err != nil {
			return err
		}
		if plan == nil {
			return errDocumentPlan
		}
		archive = documentReturn{Version: 1, TransferID: local.ID, WaveDigest: local.SnapshotDigest, PlanDigest: digest}
		rows, err := tx.QueryContext(ctx, `SELECT r.room_key,r.room_id,r.teacher1_id,coalesce(r.teacher2_id,0),d.kind,d.version,d.attendance_version,
		 d.request_id,d.request_hash,d.signer,d.signed_at,d.submitter_teacher_id,d.wave,d.snapshot,d.pdf
		 FROM signed_exam_documents d
		 JOIN exam_handoff_document_room r ON r.handoff_id=? AND r.room_id=d.room_id AND r.staffing_id=d.staffing_id
		 WHERE d.tenant_id=? AND d.session_id=? AND (?=0 OR d.room_id=?)
		 ORDER BY r.room_key COLLATE BINARY,d.kind,d.version LIMIT ?`,
			local.ID, tenant, session, roomID, roomID, maxDocumentCount+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		type key struct {
			Room    string
			Version int
		}
		attendance := map[key]transferredDocument{}
		attProof := map[key]documentSnapshotProof{}
		bytesUsed := 0
		count := 0
		for rows.Next() {
			var d transferredDocument
			var rid, t1, t2, submitter int64
			if err := rows.Scan(&d.Room, &rid, &t1, &t2, &d.Kind, &d.Version, &d.AttendanceVersion, &d.RequestID, &d.RequestHash,
				&d.Signer, &d.SignedAt, &submitter, &d.Wave, &d.Snapshot, &d.PDF); err != nil {
				return err
			}
			bytesUsed += len(d.PDF) + len(d.Wave) + len(d.Snapshot)
			count++
			if count > maxDocumentCount || bytesUsed > maxDocumentSet {
				return fmt.Errorf("%w: dokumen terlalu banyak, unduh per ruang", ErrHandoffConflict)
			}
			r := plan.room(d.Room)
			if r == nil {
				return ErrHandoffConflict
			}
			i := 0
			if t2 != 0 && submitter == t2 {
				i = 1
			} else if submitter != t1 {
				return ErrHandoffConflict
			}
			d.SubmitterUsername, d.SubmitterName = r.Teachers[i].Username, r.Teachers[i].Name
			d.PDFHash = handoffBytesDigest(d.PDF)
			attKey := key{d.Room, d.AttendanceVersion}
			if d.Kind == "attendance" || d.AttendanceVersion == 0 {
				d.AttendanceDigest = d.PDFHash
			} else {
				d.AttendanceDigest = attendance[attKey].PDFHash
			}
			proof, err := parseDocProof(d, plan)
			if err != nil {
				return err
			}
			if proof.SessionID != session || proof.RoomID != rid || proof.SubmitterID != submitter ||
				proof.Supervisors[0].ID != t1 || (t2 != 0) != (len(proof.Supervisors) == 2) ||
				(t2 != 0 && proof.Supervisors[1].ID != t2) {
				return ErrHandoffConflict
			}
			if d.Kind == "attendance" {
				attendance[attKey] = d
				attProof[attKey] = proof
			} else if d.AttendanceVersion > 0 && !sameDocRoster(proof.Students, attProof[attKey].Students) {
				return ErrHandoffConflict
			}
			archive.Documents = append(archive.Documents, d)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		// Guard against silently omitting a row not belonging to the captured plan.
		var originals int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM signed_exam_documents
			WHERE tenant_id=? AND session_id=? AND (?=0 OR room_id=?)`, tenant, session, roomID, roomID).Scan(&originals); err != nil {
			return err
		}
		if originals != len(archive.Documents) {
			return ErrHandoffConflict
		}
		if originals == 0 {
			return fmt.Errorf("%w: belum ada dokumen bertanda tangan", ErrHandoffConflict)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(archive)
	if err != nil {
		return nil, err
	}
	return handoff.Seal(secret, peer, handoff.Documents, raw)
}

func (h HandoffCoordinator) ImportDocuments(ctx context.Context, tenant, session, actor int64, peerID string, wire []byte) (HandoffImportResult, error) {
	var result HandoffImportResult
	if tenant <= 0 || session <= 0 || actor <= 0 || !validHandoffDigest(peerID) || len(wire) > handoff.MaxEnvelope {
		return result, ErrHandoffConflict
	}
	secret, peer, err := HandoffKeys(ctx, h.DB, tenant, peerID)
	if err != nil {
		return result, err
	}
	plain, err := handoff.Open(secret, peer, handoff.Documents, wire)
	if err != nil {
		return result, ErrHandoffConflict
	}
	dec := json.NewDecoder(bytes.NewReader(plain))
	dec.DisallowUnknownFields()
	var archive documentReturn
	if dec.Decode(&archive) != nil || dec.Decode(new(any)) != io.EOF || archive.Version != 1 ||
		len(archive.Documents) == 0 || len(archive.Documents) > maxDocumentCount {
		return result, ErrHandoffConflict
	}
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	var id, base string
	err = tx.QueryRowContext(ctx, `SELECT id,snapshot_digest FROM exam_handoff
	 WHERE tenant_id=? AND session_id=? AND peer_id=? AND direction='source' AND state IN ('assigned','returned')`, tenant, session, peerID).Scan(&id, &base)
	if err != nil {
		return result, err
	}
	if id != archive.TransferID || base != archive.WaveDigest {
		return result, ErrHandoffConflict
	}
	plan, digest, err := loadDocumentPlan(ctx, tx, id)
	if err != nil {
		return result, err
	}
	if plan == nil || digest != archive.PlanDigest {
		return result, ErrHandoffConflict
	}
	// Process all attendance versions before the reports that refer to them.
	sort.Slice(archive.Documents, func(i, j int) bool {
		a, b := archive.Documents[i], archive.Documents[j]
		if a.Room != b.Room {
			return a.Room < b.Room
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.Version < b.Version
	})
	inserted, size := 0, 0
	seen := map[string]bool{}
	for _, d := range archive.Documents {
		size += len(d.PDF) + len(d.Wave) + len(d.Snapshot)
		if size > maxDocumentSet || seen[d.RequestID] {
			return result, ErrHandoffConflict
		}
		seen[d.RequestID] = true
		s, err := parseDocProof(d, plan)
		if err != nil {
			return result, err
		}
		if d.Kind == "report" && d.AttendanceVersion > 0 {
			var sha string
			var ars []byte
			err := tx.QueryRowContext(ctx, `SELECT pdf_sha256,original_snapshot FROM exam_handoff_document_archive
			 WHERE handoff_id=? AND room_key=? AND kind='attendance' AND version=?`, id, d.Room, d.AttendanceVersion).Scan(&sha, &ars)
			var att documentSnapshotProof
			if err != nil || sha != d.AttendanceDigest || json.Unmarshal(ars, &att) != nil || !sameDocRoster(s.Students, att.Students) {
				return result, ErrHandoffConflict
			}
		}
		original, err := handoffJSONDigest(d)
		if err != nil {
			return result, err
		}
		var old string
		err = tx.QueryRowContext(ctx, `SELECT origin_digest FROM exam_handoff_document_archive
		 WHERE handoff_id=? AND room_key=? AND kind=? AND version=?`, id, d.Room, d.Kind, d.Version).Scan(&old)
		if err == nil {
			if old != original {
				return result, fmt.Errorf("%w: isi dokumen berbeda pada versi yang sudah diterima", ErrHandoffConflict)
			}
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return result, err
		}
		var next int
		if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(version),0)+1 FROM exam_handoff_document_archive
		 WHERE handoff_id=? AND room_key=? AND kind=?`, id, d.Room, d.Kind).Scan(&next); err != nil {
			return result, err
		}
		if next != d.Version {
			return result, fmt.Errorf("%w: urutan versi dokumen belum lengkap", ErrHandoffConflict)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO exam_handoff_document_archive(handoff_id,room_key,kind,version,attendance_version,
		  attendance_digest,request_id,request_hash,origin_digest,pdf_sha256,signer,submitter_username,submitter_name,signed_at,original_wave,original_snapshot,pdf,imported_by)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, id, d.Room, d.Kind, d.Version, d.AttendanceVersion, d.AttendanceDigest, d.RequestID, d.RequestHash,
			original, d.PDFHash, d.Signer, d.SubmitterUsername, d.SubmitterName, d.SignedAt, string(d.Wave), string(d.Snapshot), d.PDF, actor)
		if err != nil {
			return result, err
		}
		inserted++
	}
	if err := tx.Commit(); err != nil {
		return result, err
	}
	return HandoffImportResult{Status: "documents_imported", SessionID: session, Deduplicated: inserted == 0, DocumentsCount: len(archive.Documents)}, nil
}

func (h HandoffCoordinator) ArchivedDocuments(ctx context.Context, tenant, session int64, peerID string) ([]ArchivedDocument, error) {
	records := []ArchivedDocument{}
	rows, err := h.DB.QueryContext(ctx, `SELECT a.id,a.room_key,a.kind,a.version,a.attendance_version,a.signer,
	 a.submitter_name,a.signed_at,a.pdf_sha256
	 FROM exam_handoff_document_archive a JOIN exam_handoff h ON h.id=a.handoff_id
	 WHERE h.tenant_id=? AND h.session_id=? AND h.peer_id=? AND h.direction='source'
	 ORDER BY a.room_key,a.kind,a.version DESC LIMIT ?`, tenant, session, peerID, maxDocumentCount)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d ArchivedDocument
		if err := rows.Scan(&d.ID, &d.Room, &d.Kind, &d.Version, &d.AttendanceVersion, &d.Signer, &d.SubmittedBy, &d.SignedAt, &d.PDFHash); err != nil {
			return nil, err
		}
		records = append(records, d)
	}
	return records, rows.Err()
}

func (h HandoffCoordinator) ArchivedDocumentPDF(ctx context.Context, tenant, session, id int64) ([]byte, error) {
	var pdf []byte
	var digest string
	err := h.DB.QueryRowContext(ctx, `SELECT a.pdf,a.pdf_sha256 FROM exam_handoff_document_archive a
	 JOIN exam_handoff h ON h.id=a.handoff_id WHERE h.tenant_id=? AND h.session_id=? AND h.direction='source' AND a.id=?`, tenant, session, id).Scan(&pdf, &digest)
	if err != nil {
		return nil, err
	}
	if handoffBytesDigest(pdf) != digest {
		return nil, ErrHandoffConflict
	}
	return pdf, nil
}

type HandoffDocumentDB interface {
	handoffDocDB
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// ValidateHandoffDocumentSigning is separate from response authority: the
// aligned proctors can still sign after the score envelope has been sealed.
// Both the preview and the commit use this check.
func ValidateHandoffDocumentSigning(ctx context.Context, q HandoffDocumentDB, tenant, session, room, staffing, teacher int64) error {
	var id, phase, direction string
	err := q.QueryRowContext(ctx, `SELECT id,state,direction FROM exam_handoff
		WHERE tenant_id=? AND session_id=? AND state IN ('assigned','returned','imported','active','sealed')`, tenant, session).Scan(&id, &phase, &direction)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if direction != "destination" || (phase != "active" && phase != "sealed") {
		return fmt.Errorf("%w: dokumen ditandatangani pada server ujian", ErrHandoffConflict)
	}
	var key string
	err = q.QueryRowContext(ctx, `SELECT room_key FROM exam_handoff_document_room
		WHERE handoff_id=? AND room_id=? AND staffing_id=? AND ? IN (teacher1_id,teacher2_id)`, id, room, staffing, teacher).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return errDocumentPlan
	}
	if err != nil {
		return err
	}
	p, _, err := loadDocumentPlan(ctx, q, id)
	if err != nil {
		return err
	}
	if p == nil {
		return errDocumentPlan
	}
	r := p.room(key)
	if r == nil {
		return ErrHandoffConflict
	}
	var currentName string
	if err := q.QueryRowContext(ctx, `SELECT nama_ruang FROM ruang WHERE id=? AND tenant_id=? AND deleted_at IS NULL`, room, tenant).Scan(&currentName); err != nil || currentName != key {
		return fmt.Errorf("%w: ruang telah berubah sejak serah terima", ErrHandoffConflict)
	}
	rows, err := q.QueryContext(ctx, `SELECT p.no_id,p.nama_peserta,k.nama_kelas FROM exam_session_kelas lk
		JOIN kelas k ON k.id=lk.kelas_id AND k.tenant_id=?2 AND k.deleted_at IS NULL
		JOIN peserta p ON p.kelas_id=k.id AND p.tenant_id=k.tenant_id AND p.deleted_at IS NULL
		WHERE lk.session_id=?1 AND (p.ruang_id=?3 OR
		 (coalesce(p.ruang_id,0)=0 AND (SELECT COUNT(*) FROM exam_session_ruang WHERE session_id=?1)=1))
		ORDER BY p.no_id COLLATE BINARY`, session, tenant, room)
	if err != nil {
		return err
	}
	defer rows.Close()
	students := 0
	for rows.Next() {
		var p HandoffStudent
		p.Room = currentName
		if err := rows.Scan(&p.Number, &p.Name, &p.Class); err != nil {
			return err
		}
		if students >= len(r.Students) || p != r.Students[students] {
			return fmt.Errorf("%w: daftar hadir berbeda dari daftar peserta yang dipindahkan", ErrHandoffConflict)
		}
		students++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if students != len(r.Students) {
		return fmt.Errorf("%w: daftar hadir sudah berubah", ErrHandoffConflict)
	}
	return nil
}
