package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/models"
)

const snapshotVersion = 1

// WaveSnapshot is the exact, credential-free portable description of one
// wave. Its digest is independent of SQLite IDs and of local login/session
// tokens. Binary package content is verified separately against the manifest
// and must not be inferred from mutable app paths.
type WaveSnapshot struct {
	SchoolName                                                         string
	Blueprint                                                          json.RawMessage `json:"blueprint,omitempty"`
	Version                                                            int
	School, Subject, SubjectCode, Exam, Level, Wave                    string
	Start, End, Minutes                                                int64
	Minimum                                                            float64
	ShuffleQuestions, ShuffleAnswers                                   bool
	KeyPolicy, PackageChecksum, KeyHash, KeyExposure, PackageAssurance string
	// What students see, when it is not the screen of this application.
	Screen  string `json:",omitempty"`
	Animate bool   `json:",omitempty"`
	// Practice that is to be a score.
	Counted bool `json:",omitempty"`
	// Maximum points a teacher entered for essays, by question ID.
	EssayPoints map[string]float64 `json:",omitempty"`
	Classes     []HandoffNamedClass
	Rooms       []string
	Students    []HandoffStudent
}

type HandoffNamedClass struct{ Name, Level string }
type HandoffStudent struct{ Number, Name, Class, Room string }

// SnapshotLocalIDs is never sent as wave metadata; it translates validated
// natural identities into installation-specific IDs for the persistence layer.
type SnapshotLocalIDs struct {
	PackageUUID              string
	Exam, Package, Subject   int64
	Classes, Rooms, Students map[string]int64
}

func (s WaveSnapshot) Digest() (string, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// ReadWaveSnapshot must be invoked in the same write transaction as the
// lifecycle transition. The caller separately pins the trusted school identity,
// authenticates the peer, and verifies the installed content manifest. This
// first, intentionally strict path requires explicit room and class links and
// an iSpring answer key. Unsupported evidence must never be dropped silently.
func ReadWaveSnapshot(ctx context.Context, tx *sql.Tx, tenantID, sessionID int64) (WaveSnapshot, SnapshotLocalIDs, error) {
	s := WaveSnapshot{Version: snapshotVersion, Classes: []HandoffNamedClass{}, Rooms: []string{}, Students: []HandoffStudent{}}
	ids := SnapshotLocalIDs{Classes: map[string]int64{}, Rooms: map[string]int64{}, Students: map[string]int64{}}
	var answerKey, status, kind string
	var screen sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT t.slug,t.name,m.nama_mapel, coalesce(m.kode_mapel,''),
		coalesce(e.nama,''),coalesce(e.tingkat,''),coalesce(s.nama,''),unixepoch(s.waktu_mulai),unixepoch(s.waktu_selesai),
		coalesce(s.durasi_menit,e.durasi_menit),e.kkm,e.shuffle_questions,e.shuffle_answers,s.key_exposure_policy,coalesce(p.checksum,''),
		coalesce(p.answer_key,''),p.client_key_exposure,coalesce(p.answer_key_status,''),s.status,e.jenis,nullif(e.layar,'cbt'),e.layar_animasi,e.masuk_nilai,
		e.id,p.id,m.id,p.package_uuid
		FROM exam_session s
		JOIN tenants t ON t.id=s.tenant_id AND t.deleted_at IS NULL AND t.is_active=1
		JOIN exam e ON e.id=s.exam_id AND e.tenant_id=s.tenant_id AND e.deleted_at IS NULL
		JOIN mapel m ON m.id=e.mapel_id AND m.tenant_id=s.tenant_id AND m.deleted_at IS NULL
		JOIN soal_package p ON p.id=e.soal_package_id AND p.tenant_id=s.tenant_id AND p.deleted_at IS NULL
		WHERE s.tenant_id=? AND s.id=? AND s.deleted_at IS NULL`, tenantID, sessionID).Scan(
		&s.School, &s.SchoolName, &s.Subject, &s.SubjectCode, &s.Exam, &s.Level, &s.Wave, &s.Start, &s.End,
		&s.Minutes, &s.Minimum, &s.ShuffleQuestions, &s.ShuffleAnswers, &s.KeyPolicy, &s.PackageChecksum, &answerKey,
		&s.KeyExposure, &s.PackageAssurance, &status, &kind, &screen, &s.Animate, &s.Counted, &ids.Exam, &ids.Package, &ids.Subject, &ids.PackageUUID)
	if errors.Is(err, sql.ErrNoRows) {
		return s, ids, fmt.Errorf("%w: ujian dan paket soal harus tersedia", ErrHandoffConflict)
	}
	if err != nil {
		return s, ids, err
	}
	s.Screen = screen.String
	if kind != models.ExamKindSemester {
		return s, ids, fmt.Errorf("%w: hanya ujian semester yang bisa dipindahkan ke server lain", ErrHandoffConflict)
	}
	// An absent/unverifiable key uses the legacy fallback path. Do not
	// mistake a client-provided score for portable evidence.
	if s.PackageAssurance == ispring.AnswerKeyNone {
		return s, ids, fmt.Errorf("%w: paket tidak memiliki kunci atau dasar penilaian yang dapat diperiksa", ErrHandoffConflict)
	}
	if !validHandoffDigest(s.PackageChecksum) || (s.PackageAssurance != "full" && s.PackageAssurance != "partial") ||
		answerKey == "" || s.Start >= s.End ||
		(status != "draft" && status != "terjadwal" && status != "aktif" && status != "selesai") {
		return s, ids, fmt.Errorf("%w: paket harus memiliki kunci yang dapat diperiksa dan jadwal yang valid", ErrHandoffConflict)
	}
	if s.KeyPolicy == models.KeyExposurePolicyForbidClientKey && s.KeyExposure != models.ClientKeyExposureServerOnly {
		return s, ids, fmt.Errorf("%w: kebijakan ujian tidak mengizinkan kunci tertanam di paket iSpring", ErrHandoffConflict)
	}
	key, err := ispring.ReadKey(answerKey)
	if err != nil || key == nil || key.Status != s.PackageAssurance || len(key.Questions) == 0 {
		return s, ids, fmt.Errorf("%w: paket tidak memiliki kunci soal yang dapat diverifikasi", ErrHandoffConflict)
	}
	// A scored essay must have a portable item ID and a known maximum so
	// the destination can preserve the original answer and correction cap.
	itemIDs := make(map[string]int, len(key.Questions))
	for _, q := range key.Questions {
		itemIDs[q.ID]++
	}
	for _, q := range key.Questions {
		if essayType(q.Type) && (q.ID == "" || itemIDs[q.ID] != 1 || q.Points <= 0 || q.Gradable) {
			return s, ids, fmt.Errorf("%w: identitas atau batas nilai esai tidak dapat dipastikan", ErrHandoffConflict)
		}
	}
	if points := key.EssayPoints(); len(points) > 0 {
		s.EssayPoints = points
	}
	keyHash := sha256.Sum256([]byte(answerKey))
	s.KeyHash = hex.EncodeToString(keyHash[:])
	var labels string
	err = tx.QueryRowContext(ctx, `SELECT labels FROM question_blueprint WHERE tenant_id=? AND package_id=? AND revision=?`,
		tenantID, ids.Package, handoffBlueprintRevision(tenantID, ids.Package, ids.PackageUUID, s.PackageChecksum, s.KeyHash)).Scan(&labels)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return s, ids, err
	}
	if err == nil {
		s.Blueprint, err = normalizeHandoffBlueprint([]byte(labels), key)
		if err != nil {
			return s, ids, err
		}
	}
	if err := snapshotRows(ctx, tx, `SELECT k.id,k.nama_kelas,coalesce(k.tingkat,'')
		FROM exam_session_kelas lk LEFT JOIN kelas k ON k.id=lk.kelas_id AND k.tenant_id=? AND k.deleted_at IS NULL
		WHERE lk.session_id=? ORDER BY k.nama_kelas COLLATE BINARY`, tenantID, sessionID, func(rows *sql.Rows) error {
		var id int64
		var c HandoffNamedClass
		if err := rows.Scan(&id, &c.Name, &c.Level); err != nil {
			return err
		}
		ids.Classes[c.Name] = id
		s.Classes = append(s.Classes, c)
		return nil
	}); err != nil {
		return s, ids, err
	}
	if err := snapshotRows(ctx, tx, `SELECT r.id,r.nama_ruang
		FROM exam_session_ruang lk LEFT JOIN ruang r ON r.id=lk.ruang_id AND r.tenant_id=? AND r.deleted_at IS NULL
		WHERE lk.session_id=? ORDER BY r.nama_ruang COLLATE BINARY`, tenantID, sessionID, func(rows *sql.Rows) error {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return err
		}
		ids.Rooms[name] = id
		s.Rooms = append(s.Rooms, name)
		return nil
	}); err != nil {
		return s, ids, err
	}
	if len(s.Rooms) == 0 || len(s.Classes) == 0 {
		return s, ids, fmt.Errorf("%w: tautkan kelas dan ruang terlebih dahulu", ErrHandoffConflict)
	}
	// With one room there is no doubt where a student without a room sits, just as in the exam itself.
	if len(s.Rooms) > 1 {
		var missing []string
		if err := snapshotRows(ctx, tx, `SELECT p.nama_peserta FROM peserta p JOIN exam_session_kelas lk
			ON lk.kelas_id=p.kelas_id AND lk.session_id=? WHERE p.tenant_id=? AND p.deleted_at IS NULL AND coalesce(p.ruang_id,0)=0
			ORDER BY p.nama_peserta COLLATE NOCASE,p.id`, sessionID, tenantID, func(rows *sql.Rows) error {
			var name string
			err := rows.Scan(&name)
			missing = append(missing, name)
			return err
		}); err != nil {
			return s, ids, err
		}
		if len(missing) > 0 {
			return s, ids, fmt.Errorf("%w: %s belum punya ruang. Atur ruangnya di menu Siswa, lalu coba lagi", ErrHandoffConflict, someNames(missing))
		}
	}
	if err := snapshotRows(ctx, tx, `SELECT p.id,p.no_id,p.nama_peserta,k.nama_kelas,r.nama_ruang
		FROM peserta p
		JOIN exam_session_kelas lk ON lk.kelas_id=p.kelas_id AND lk.session_id=?
		JOIN kelas k ON k.id=p.kelas_id AND k.tenant_id=p.tenant_id AND k.deleted_at IS NULL
		JOIN exam_session_ruang lr ON lr.session_id=lk.session_id AND `+seatedIn+`
		JOIN ruang r ON r.id=lr.ruang_id AND r.tenant_id=p.tenant_id AND r.deleted_at IS NULL
		WHERE p.tenant_id=? AND p.deleted_at IS NULL
		ORDER BY p.no_id COLLATE BINARY LIMIT 5001`, sessionID, tenantID, func(rows *sql.Rows) error {
		var id int64
		var p HandoffStudent
		if err := rows.Scan(&id, &p.Number, &p.Name, &p.Class, &p.Room); err != nil {
			return err
		}
		if strings.TrimSpace(p.Number) == "" {
			return ErrHandoffConflict
		}
		ids.Students[p.Number] = id
		s.Students = append(s.Students, p)
		return nil
	}); err != nil {
		return s, ids, err
	}
	if len(s.Students) == 0 || len(s.Students) > 5000 {
		return s, ids, fmt.Errorf("%w: peserta harus berjumlah 1–5000", ErrHandoffConflict)
	}
	return s, ids, nil
}

// seatedIn tells whether student p sits in room lr of a schedule: their own room, or the
// only room there is when they have none.
const seatedIn = `(lr.ruang_id=p.ruang_id OR (coalesce(p.ruang_id,0)=0
 AND (SELECT COUNT(*) FROM exam_session_ruang o WHERE o.session_id=lr.session_id)=1))`

// someNames lists at most five names and counts the rest.
func someNames(names []string) string {
	if len(names) > 5 {
		return fmt.Sprintf("%s, dan %d siswa lain", strings.Join(names[:5], ", "), len(names)-5)
	}
	return strings.Join(names, ", ")
}

func handoffBlueprintRevision(tenantID, packageID int64, packageUUID, checksum, keyHash string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("v1:%d:%d:%q:%q:%s", tenantID, packageID, packageUUID, checksum, keyHash)))
	return hex.EncodeToString(sum[:])
}

func normalizeHandoffBlueprint(raw []byte, key *ispring.AnswerKey) (json.RawMessage, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) > 8<<20 {
		return nil, ErrHandoffConflict
	}
	type label struct {
		Material  string `json:"material"`
		TP        string `json:"tp"`
		Indicator string `json:"indicator"`
		Level     string `json:"level,omitempty"`
	}
	var labels map[string]label
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.DisallowUnknownFields()
	if err := d.Decode(&labels); err != nil || labels == nil {
		return nil, ErrHandoffConflict
	}
	valid := make(map[string]bool, len(key.Questions))
	for _, q := range key.Questions {
		valid[q.ID] = true
	}
	for id := range labels {
		if !valid[id] {
			return nil, ErrHandoffConflict
		}
	}
	if len(labels) == 0 {
		return nil, nil
	}
	return json.Marshal(labels)
}

func snapshotRows(ctx context.Context, tx *sql.Tx, q string, tenantOrSession, sessionOrTenant int64, iterate func(*sql.Rows) error) error {
	rows, err := tx.QueryContext(ctx, q, tenantOrSession, sessionOrTenant)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := iterate(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
