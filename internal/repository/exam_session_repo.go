package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/saroel01/aether-cbt/internal/models"
)

// sqliteDatetimeLayout is the canonical format in which exam_session timestamps are
// stored. Formatting consistently (rather than letting the driver choose) keeps the
// stored values lexically comparable, so token-overlap window checks work correctly
// even when some rows were seeded directly with the same format.
const sqliteDatetimeLayout = "2006-01-02 15:04:05"

func sqlDatetime(t time.Time) string {
	return t.UTC().Format(sqliteDatetimeLayout)
}

// SessionInput carries the caller-supplied fields for creating/updating an exam session
// (Requirement 4.1). Status defaults to "draft" when empty.
type SessionInput struct {
	ExamID            int
	Nama              *string
	WaktuMulai        time.Time
	WaktuSelesai      time.Time
	Token             string
	Status            string
	KeyExposurePolicy string
	// DurasiMenit is the working time in this schedule. Nil means the exam's duration on
	// create and the stored value on update.
	DurasiMenit *int
}

func normalizeKeyExposurePolicy(policy string) string {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case models.KeyExposurePolicyAllowLegacy:
		return models.KeyExposurePolicyAllowLegacy
	case models.KeyExposurePolicyForbidClientKey:
		return models.KeyExposurePolicyForbidClientKey
	default:
		return models.KeyExposurePolicyUnspecified
	}
}

// ExamSessionRepository manages scheduled exam waves and their class/room relations.
// All access is tenant-scoped (Requirement 15.2). Token-overlap detection is exposed as
// a query (TokenOverlaps) for the scheduling service to enforce (Requirement 4.4).
type ExamSessionRepository struct {
	db *sql.DB
}

func NewExamSessionRepository(db *sql.DB) *ExamSessionRepository {
	return &ExamSessionRepository{db: db}
}

const examSessionColumns = `id, tenant_id, exam_id, nama, waktu_mulai, waktu_selesai, token, status, COALESCE(key_exposure_policy, 'unspecified'), susulan_id, guru_id, asal_id, tryout_id, durasi_menit, created_at, updated_at, deleted_at`

func scanExamSession(s scanner) (*models.ExamSession, error) {
	ss := &models.ExamSession{}
	var nama sql.NullString
	var susulan, guru, asal, tryout, durasi sql.NullInt64
	var deletedAt sql.NullTime
	if err := s.Scan(
		&ss.ID, &ss.TenantID, &ss.ExamID, &nama, &ss.WaktuMulai, &ss.WaktuSelesai, &ss.Token, &ss.Status,
		&ss.KeyExposurePolicy, &susulan, &guru, &asal, &tryout, &durasi, &ss.CreatedAt, &ss.UpdatedAt, &deletedAt,
	); err != nil {
		return nil, err
	}
	ss.Nama = nullString(nama)
	ss.SusulanID, ss.GuruID, ss.AsalID, ss.TryoutID = nullInt(susulan), nullInt(guru), nullInt(asal), nullInt(tryout)
	if durasi.Valid {
		minutes := int(durasi.Int64)
		ss.DurasiMenit = &minutes
	}
	ss.DeletedAt = nullTime(deletedAt)
	return ss, nil
}

// validateExam returns ErrInvalidReference if the exam does not belong to the tenant.
func (r *ExamSessionRepository) validateExam(tenantID, examID int) error {
	var count int
	if err := r.db.QueryRow(
		`SELECT COUNT(*) FROM exam WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL`,
		examID, tenantID,
	).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		return ErrInvalidReference
	}
	return nil
}

// tenantHasRow reports whether a master-table row belongs to the tenant. table is a
// compile-time-constant table name from this package's own callers ("kelas"/"ruang"),
// never user input, so interpolating it is safe.
func (r *ExamSessionRepository) tenantHasRow(table string, tenantID, id int) (bool, error) {
	var count int
	err := r.db.QueryRow(
		`SELECT COUNT(*) FROM `+table+` WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL`,
		id, tenantID,
	).Scan(&count)
	return count > 0, err
}

// tenantOwnsSession reports whether the session belongs to the tenant and is still live.
// Same shape as tenantHasRow, but for the session itself rather than a master-table row it
// references. Callers turn a false into ErrNotFound rather than ErrInvalidReference: the
// session id is the addressed resource, not a reference inside a payload, and reporting
// "not found" is what keeps the existence of another tenant's session unobservable
// (codebase-bug-sweep clause 2.5).
func (r *ExamSessionRepository) tenantOwnsSession(tenantID, sessionID int) (bool, error) {
	var count int
	err := r.db.QueryRow(
		`SELECT COUNT(*) FROM exam_session WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL`,
		sessionID, tenantID,
	).Scan(&count)
	return count > 0, err
}

// Create inserts a new exam session (Requirement 4.1), defaulting status to "draft".
// Create inserts a new session. The token-overlap check and the INSERT run inside a
// single BEGIN IMMEDIATE transaction so concurrent creates of the same token with
// overlapping windows cannot both succeed (closes the TOCTOU that ValidateCreate + Create
// previously had as two separate statements — review H5, Task 15). On conflict it returns
// ErrConflict. The scheduling service's ValidateCreate is kept as a cheap pre-check.
func (r *ExamSessionRepository) Create(tenantID int, in SessionInput) (*models.ExamSession, error) {
	if err := r.validateExam(tenantID, in.ExamID); err != nil {
		return nil, err
	}
	status := in.Status
	if status == "" {
		status = models.SessionStatusDraft
	}

	// BEGIN IMMEDIATE acquires the write lock up front; modernc.org/sqlite maps
	// sql.LevelSerializable to it. The overlap SELECT then reads a stable snapshot that no
	// concurrent writer can change before this tx commits. A concurrent writer that hits the
	// lock gets SQLITE_BUSY; we retry briefly with backoff so the loser eventually acquires
	// the lock and sees the winner's row, returning a clean ErrConflict (review H5, Task 15).
	var tx *sql.Tx
	var err error
	for attempt := 0; ; attempt++ {
		tx, err = r.db.BeginTx(context.Background(), &sql.TxOptions{Isolation: sql.LevelSerializable})
		if err == nil {
			break
		}
		if !isBusyErr(err) {
			return nil, err
		}
		if attempt >= busyRetries {
			return nil, err
		}
		time.Sleep(busyBackoff << uint(attempt)) // 5ms, 10ms, 20ms, 40ms, 80ms
	}
	defer tx.Rollback() //nolint:errcheck

	// Authoritative in-tx overlap check.
	var count int
	if err := tx.QueryRow(`
		SELECT COUNT(*) FROM exam_session
		WHERE tenant_id = ? AND token = ? AND deleted_at IS NULL AND id <> 0
		  AND waktu_mulai < ? AND waktu_selesai > ?
	`, tenantID, in.Token, sqlDatetime(in.WaktuSelesai), sqlDatetime(in.WaktuMulai)).Scan(&count); err != nil {
		return nil, err
	}
	if count > 0 {
		return nil, ErrConflict
	}

	policy := normalizeKeyExposurePolicy(in.KeyExposurePolicy)
	res, err := tx.Exec(`
		INSERT INTO exam_session (tenant_id, exam_id, nama, waktu_mulai, waktu_selesai, token, status, key_exposure_policy, durasi_menit)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, tenantID, in.ExamID, in.Nama, sqlDatetime(in.WaktuMulai), sqlDatetime(in.WaktuSelesai), in.Token, status, policy, in.DurasiMenit)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return r.GetByID(tenantID, int(id))
}

// GetByID returns the session for the tenant, or ErrNotFound.
func (r *ExamSessionRepository) GetByID(tenantID, id int) (*models.ExamSession, error) {
	s, err := scanExamSession(r.db.QueryRow(
		`SELECT `+examSessionColumns+` FROM exam_session WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL`,
		id, tenantID,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return s, nil
}

// List returns every session in the tenant, newest first (Requirement 4.6).
func (r *ExamSessionRepository) List(tenantID int) ([]models.ExamSession, error) {
	rows, err := r.db.Query(
		`SELECT `+examSessionColumns+` FROM exam_session WHERE tenant_id = ? AND deleted_at IS NULL ORDER BY created_at DESC`,
		tenantID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sessions []models.ExamSession
	for rows.Next() {
		s, err := scanExamSession(rows)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, *s)
	}
	return sessions, rows.Err()
}

// Update overwrites session fields without changing the class or room selection.
func (r *ExamSessionRepository) Update(tenantID, id int, in SessionInput) (*models.ExamSession, error) {
	return r.UpdateWithLinks(tenantID, id, in, nil, nil)
}

// UpdateWithLinks saves fields and any supplied selections in one transaction.
// A nil selection leaves existing links intact. An empty non-nil selection clears them.
func (r *ExamSessionRepository) UpdateWithLinks(tenantID, id int, in SessionInput, kelasIDs, ruangIDs []int) (*models.ExamSession, error) {
	return r.updateSession(tenantID, id, in.ExamID, &in, kelasIDs, ruangIDs)
}

var ErrSessionRequiresClasses = errors.New("active session requires classes")

// ReplaceParticipants leaves schedule, token, and status intact. Verify the displayed
// exam did not change before applying choices collected for that exam.
func (r *ExamSessionRepository) ReplaceParticipants(tenantID, id, examID int, kelasIDs, ruangIDs []int) error {
	_, err := r.updateSession(tenantID, id, examID, nil, kelasIDs, ruangIDs)
	return err
}

func (r *ExamSessionRepository) updateSession(tenantID, id, examID int, in *SessionInput, kelasIDs, ruangIDs []int) (*models.ExamSession, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	existing, err := scanExamSession(tx.QueryRow("SELECT "+examSessionColumns+" FROM exam_session WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL", id, tenantID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if in == nil && examID != existing.ExamID {
		return nil, ErrConflict
	}
	if in == nil && existing.Status == models.SessionStatusAktif && len(kelasIDs) == 0 {
		return nil, ErrSessionRequiresClasses
	}
	for _, scope := range []struct {
		table string
		ids   []int
	}{{"exam", []int{examID}}, {"kelas", kelasIDs}, {"ruang", ruangIDs}} {
		for _, ref := range scope.ids {
			var n int
			err := tx.QueryRow("SELECT COUNT(*) FROM "+scope.table+" WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL", ref, tenantID).Scan(&n)
			if err != nil {
				return nil, err
			}
			if n != 1 {
				return nil, ErrInvalidReference
			}
		}
	}
	// Remove only a supplied class selection before changing the exam. This allows
	// replacing the classes and switching packages together without temporarily
	// validating the old classes against the new package's scope.
	if kelasIDs != nil {
		if _, err := tx.Exec("DELETE FROM exam_session_kelas WHERE session_id = ?", id); err != nil {
			return nil, err
		}
	}
	if in != nil {
		status := in.Status
		if status == "" {
			status = models.SessionStatusDraft
		}
		policy := existing.KeyExposurePolicy
		if strings.TrimSpace(in.KeyExposurePolicy) != "" {
			policy = normalizeKeyExposurePolicy(in.KeyExposurePolicy)
		}
		if policy == "" {
			policy = models.KeyExposurePolicyUnspecified
		}
		if _, err := tx.Exec(`
		UPDATE exam_session SET exam_id = ?, nama = ?, waktu_mulai = ?, waktu_selesai = ?,
			token = ?, status = ?, key_exposure_policy = ?, durasi_menit = COALESCE(?, durasi_menit), updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL
	`, in.ExamID, in.Nama, sqlDatetime(in.WaktuMulai), sqlDatetime(in.WaktuSelesai), in.Token, status, policy, in.DurasiMenit, id, tenantID); err != nil {
			return nil, err
		}
	}
	for _, kelasID := range kelasIDs {
		if _, err := tx.Exec("INSERT OR IGNORE INTO exam_session_kelas (session_id, kelas_id) VALUES (?, ?)", id, kelasID); err != nil {
			return nil, err
		}
	}
	if ruangIDs != nil {
		if _, err := tx.Exec("DELETE FROM exam_session_ruang WHERE session_id = ?", id); err != nil {
			return nil, err
		}
		for _, ruangID := range ruangIDs {
			if _, err := tx.Exec("INSERT OR IGNORE INTO exam_session_ruang (session_id, ruang_id) VALUES (?, ?)", id, ruangID); err != nil {
				return nil, err
			}
		}
	}
	updated, err := scanExamSession(tx.QueryRow("SELECT "+examSessionColumns+" FROM exam_session WHERE id = ? AND tenant_id = ?", id, tenantID))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return updated, nil
}

// Delete soft-deletes the session (it can no longer be found via the tenant-scoped
// lookups, satisfying Requirement 4.7 / 14.4 without dropping rows).
func (r *ExamSessionRepository) Delete(tenantID, id int) error {
	if _, err := r.GetByID(tenantID, id); err != nil {
		return err
	}
	_, err := r.db.Exec(`UPDATE exam_session SET deleted_at = CURRENT_TIMESTAMP WHERE id = ? AND tenant_id = ?`, id, tenantID)
	return err
}

// AttachClasses links the given classes to the session. The session must belong to the
// tenant (ErrNotFound) and every class must belong to the tenant (ErrInvalidReference), both
// checked before any write, or the whole operation is rejected (Requirement 4.7).
// Already-linked classes are a no-op (INSERT OR IGNORE).
func (r *ExamSessionRepository) AttachClasses(tenantID, sessionID int, kelasIDs []int) error {
	return r.attachSessionLinks(tenantID, sessionID, "kelas", kelasIDs)
}

// AttachRooms links the given rooms to the session, with the same atomicity
// and tenant checks as AttachClasses.
func (r *ExamSessionRepository) AttachRooms(tenantID, sessionID int, ruangIDs []int) error {
	return r.attachSessionLinks(tenantID, sessionID, "ruang", ruangIDs)
}

// table is a compile-time constant chosen only by the two methods above.
// All errors, including scope or handoff guards, roll back the whole batch.
func (r *ExamSessionRepository) attachSessionLinks(tenantID, sessionID int, table string, ids []int) error {
	tx, err := r.db.BeginTx(context.Background(), &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM exam_session WHERE id=? AND tenant_id=? AND deleted_at IS NULL)`, sessionID, tenantID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	for _, id := range ids {
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM `+table+` WHERE id=? AND tenant_id=? AND deleted_at IS NULL)`, id, tenantID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrInvalidReference
		}
	}
	for _, id := range ids {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO exam_session_`+table+`(session_id,`+table+`_id) VALUES(?,?)`, sessionID, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// RoomSessionSummary describes an active/scheduled session that applies to a room.
type RoomSessionSummary struct {
	ID           int       `json:"id"`
	ExamID       int       `json:"exam_id"`
	Nama         string    `json:"nama"`
	ExamNama     string    `json:"exam_nama"`
	WaktuMulai   time.Time `json:"waktu_mulai"`
	WaktuSelesai time.Time `json:"waktu_selesai"`
	Token        string    `json:"token"`
	Status       string    `json:"status"`
	HasPackage   bool      `json:"has_package"`
	Susulan      bool      `json:"susulan,omitempty"`
}

// CreateWithLinks inserts a session and replaces its class/room links atomically inside
// a single BEGIN IMMEDIATE transaction.
func (r *ExamSessionRepository) CreateWithLinks(
	tenantID int,
	in SessionInput,
	kelasIDs []int,
	ruangIDs []int,
) (*models.ExamSession, error) {
	if err := r.validateExam(tenantID, in.ExamID); err != nil {
		return nil, err
	}
	for _, kelasID := range kelasIDs {
		ok, err := r.tenantHasRow("kelas", tenantID, kelasID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrInvalidReference
		}
	}
	for _, ruangID := range ruangIDs {
		ok, err := r.tenantHasRow("ruang", tenantID, ruangID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrInvalidReference
		}
	}
	status := in.Status
	if status == "" {
		status = models.SessionStatusDraft
	}

	var tx *sql.Tx
	var err error
	for attempt := 0; ; attempt++ {
		tx, err = r.db.BeginTx(context.Background(), &sql.TxOptions{Isolation: sql.LevelSerializable})
		if err == nil {
			break
		}
		if !isBusyErr(err) || attempt >= busyRetries {
			return nil, err
		}
		time.Sleep(busyBackoff << uint(attempt))
	}
	defer tx.Rollback() //nolint:errcheck

	var count int
	if err := tx.QueryRow(`
		SELECT COUNT(*) FROM exam_session
		WHERE tenant_id = ? AND token = ? AND deleted_at IS NULL AND id <> 0
		  AND waktu_mulai < ? AND waktu_selesai > ?
	`, tenantID, in.Token, sqlDatetime(in.WaktuSelesai), sqlDatetime(in.WaktuMulai)).Scan(&count); err != nil {
		return nil, err
	}
	if count > 0 {
		return nil, ErrConflict
	}

	policy := normalizeKeyExposurePolicy(in.KeyExposurePolicy)
	res, err := tx.Exec(`
		INSERT INTO exam_session (tenant_id, exam_id, nama, waktu_mulai, waktu_selesai, token, status, key_exposure_policy, durasi_menit)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, tenantID, in.ExamID, in.Nama, sqlDatetime(in.WaktuMulai), sqlDatetime(in.WaktuSelesai), in.Token, status, policy, in.DurasiMenit)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	sessionID := int(id)
	for _, kelasID := range kelasIDs {
		if _, err := tx.Exec(
			`INSERT OR IGNORE INTO exam_session_kelas (session_id, kelas_id) VALUES (?, ?)`,
			sessionID, kelasID,
		); err != nil {
			return nil, err
		}
	}
	for _, ruangID := range ruangIDs {
		if _, err := tx.Exec(
			`INSERT OR IGNORE INTO exam_session_ruang (session_id, ruang_id) VALUES (?, ?)`,
			sessionID, ruangID,
		); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetByID(tenantID, sessionID)
}

// GetLinkedClassIDs returns the class IDs linked to a session.
func (r *ExamSessionRepository) GetLinkedClassIDs(tenantID, sessionID int) ([]int, error) {
	owns, err := r.tenantOwnsSession(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	if !owns {
		return nil, ErrNotFound
	}
	rows, err := r.db.Query(
		`SELECT kelas_id FROM exam_session_kelas WHERE session_id = ? ORDER BY kelas_id ASC`,
		sessionID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ids := []int{}
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// GetLinkedRoomIDs returns the room IDs linked to a session.
func (r *ExamSessionRepository) GetLinkedRoomIDs(tenantID, sessionID int) ([]int, error) {
	owns, err := r.tenantOwnsSession(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	if !owns {
		return nil, ErrNotFound
	}
	rows, err := r.db.Query(
		`SELECT ruang_id FROM exam_session_ruang WHERE session_id = ? ORDER BY ruang_id ASC`,
		sessionID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ids := []int{}
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// CountLinkedClasses returns the number of classes linked to a session.
func (r *ExamSessionRepository) CountLinkedClasses(tenantID, sessionID int) (int, error) {
	owns, err := r.tenantOwnsSession(tenantID, sessionID)
	if err != nil {
		return 0, err
	}
	if !owns {
		return 0, ErrNotFound
	}
	var count int
	if err := r.db.QueryRow(
		`SELECT COUNT(*) FROM exam_session_kelas WHERE session_id = ?`,
		sessionID,
	).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// ReplaceClasses atomically replaces the session's linked classes.
func (r *ExamSessionRepository) ReplaceClasses(tenantID, sessionID int, kelasIDs []int) error {
	ownsSession, err := r.tenantOwnsSession(tenantID, sessionID)
	if err != nil {
		return err
	}
	if !ownsSession {
		return ErrNotFound
	}
	for _, kelasID := range kelasIDs {
		ok, err := r.tenantHasRow("kelas", tenantID, kelasID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrInvalidReference
		}
	}
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	if _, err := tx.Exec(`DELETE FROM exam_session_kelas WHERE session_id = ?`, sessionID); err != nil {
		return err
	}
	for _, kelasID := range kelasIDs {
		if _, err := tx.Exec(
			`INSERT OR IGNORE INTO exam_session_kelas (session_id, kelas_id) VALUES (?, ?)`,
			sessionID, kelasID,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ReplaceRooms atomically replaces the session's linked rooms.
func (r *ExamSessionRepository) ReplaceRooms(tenantID, sessionID int, ruangIDs []int) error {
	ownsSession, err := r.tenantOwnsSession(tenantID, sessionID)
	if err != nil {
		return err
	}
	if !ownsSession {
		return ErrNotFound
	}
	for _, ruangID := range ruangIDs {
		ok, err := r.tenantHasRow("ruang", tenantID, ruangID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrInvalidReference
		}
	}
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	if _, err := tx.Exec(`DELETE FROM exam_session_ruang WHERE session_id = ?`, sessionID); err != nil {
		return err
	}
	for _, ruangID := range ruangIDs {
		if _, err := tx.Exec(
			`INSERT OR IGNORE INTO exam_session_ruang (session_id, ruang_id) VALUES (?, ?)`,
			sessionID, ruangID,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// RotateToken updates a session's token after verifying no overlapping session uses the
// new token.
func (r *ExamSessionRepository) RotateToken(tenantID, sessionID int, newToken string) (*models.ExamSession, error) {
	sess, err := r.GetByID(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	overlaps, err := r.TokenOverlaps(tenantID, newToken, sess.WaktuMulai, sess.WaktuSelesai, sessionID)
	if err != nil {
		return nil, err
	}
	if overlaps {
		return nil, ErrConflict
	}
	// Every session of a makeup sitting shares one token.
	group := sessionID
	if sess.SusulanID != nil {
		group = *sess.SusulanID
	}
	if _, err := r.db.Exec(
		`UPDATE exam_session SET token = ?, updated_at = CURRENT_TIMESTAMP
		 WHERE (id = ? OR susulan_id = ?) AND tenant_id = ? AND deleted_at IS NULL`,
		newToken, sessionID, group, tenantID,
	); err != nil {
		return nil, err
	}
	return r.GetByID(tenantID, sessionID)
}

// ListActiveForRoom returns active/scheduled sessions applicable to a room: either the room
// is explicitly linked via exam_session_ruang, OR exam_session_ruang is empty and at least
// one student in the room belongs to a class linked via exam_session_kelas.
func (r *ExamSessionRepository) ListActiveForRoom(tenantID, ruangID int) ([]RoomSessionSummary, error) {
	rows, err := r.db.Query(`
		SELECT DISTINCT
			es.id,
			es.exam_id,
			COALESCE(es.nama, ''),
			CASE WHEN es.susulan_id IS NULL THEN COALESCE(e.nama, m.nama_mapel, '') ELSE 'Ujian susulan' END,
			es.waktu_mulai,
			es.waktu_selesai,
			es.token,
			es.status,
			CASE WHEN e.soal_package_id IS NOT NULL THEN 1 ELSE 0 END,
			es.susulan_id IS NOT NULL
		FROM exam_session es
		JOIN exam e ON e.id = es.exam_id AND e.deleted_at IS NULL
		LEFT JOIN mapel m ON m.id = e.mapel_id AND m.deleted_at IS NULL
		WHERE es.tenant_id = ?
		  AND es.deleted_at IS NULL
		  AND es.status IN ('aktif', 'terjadwal')
		  AND es.guru_id IS NULL
		  AND e.soal_package_id IS NOT NULL
		  AND (es.susulan_id = es.id OR EXISTS (SELECT 1 FROM exam_session_kelas esk WHERE esk.session_id = es.id))
		  AND (
			EXISTS (
				SELECT 1 FROM exam_session_ruang esr
				WHERE esr.session_id = es.id AND esr.ruang_id = ?
			)
			OR (
				NOT EXISTS (SELECT 1 FROM exam_session_ruang esr WHERE esr.session_id = es.id)
				AND EXISTS (
					SELECT 1 FROM exam_session_kelas esk
					JOIN peserta p ON p.kelas_id = esk.kelas_id
					WHERE esk.session_id = es.id
					  AND p.ruang_id = ?
					  AND p.tenant_id = ?
					  AND p.deleted_at IS NULL
					  AND NOT EXISTS(SELECT 1 FROM exam_elective_out x WHERE x.session_id=es.id AND x.peserta_id=p.id)
				)
			)
		  )
		ORDER BY CASE WHEN es.status = 'aktif' THEN 0 ELSE 1 END, es.waktu_mulai ASC
	`, tenantID, ruangID, ruangID, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []RoomSessionSummary{}
	for rows.Next() {
		var item RoomSessionSummary
		var hasPkg int
		if err := rows.Scan(
			&item.ID,
			&item.ExamID,
			&item.Nama,
			&item.ExamNama,
			&item.WaktuMulai,
			&item.WaktuSelesai,
			&item.Token,
			&item.Status,
			&hasPkg,
			&item.Susulan,
		); err != nil {
			return nil, err
		}
		item.HasPackage = hasPkg != 0
		if strings.TrimSpace(item.Nama) == "" {
			item.Nama = item.ExamNama
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// TokenOverlaps reports whether another non-deleted session in the tenant uses the same
// token with an overlapping time window (Requirement 4.4). Pass excludeSessionID to skip
// a session itself (use during updates); 0 excludes nothing.
func (r *ExamSessionRepository) TokenOverlaps(tenantID int, token string, mulai, selesai time.Time, excludeSessionID int) (bool, error) {
	var count int
	err := r.db.QueryRow(`
		SELECT COUNT(*) FROM exam_session
		WHERE tenant_id = ? AND token = ? AND deleted_at IS NULL AND id <> ?
		  AND waktu_mulai < ? AND waktu_selesai > ?
	`, tenantID, token, excludeSessionID, sqlDatetime(selesai), sqlDatetime(mulai)).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// SessionsForPeserta returns the tenant's sessions whose linked classes include the
// participant's class (Requirement 5.1). The caller filters by effective status/window
// via the scheduling service. Columns are qualified because the join pulls in tables that
// also expose id/tenant_id.
func (r *ExamSessionRepository) SessionsForPeserta(tenantID, pesertaID int) ([]models.ExamSession, error) {
	rows, err := r.db.Query(`
		SELECT DISTINCT es.id, es.tenant_id, es.exam_id, es.nama, es.waktu_mulai, es.waktu_selesai, es.token, es.status, COALESCE(es.key_exposure_policy, 'unspecified'), es.susulan_id, es.guru_id, es.asal_id, es.tryout_id, es.durasi_menit, es.created_at, es.updated_at, es.deleted_at
		FROM exam_session es
		JOIN peserta p ON p.tenant_id = es.tenant_id
		WHERE es.tenant_id = ? AND p.id = ? AND p.tenant_id = ? AND p.deleted_at IS NULL
		  AND es.deleted_at IS NULL
		  AND (EXISTS (SELECT 1 FROM exam_session_kelas esk WHERE esk.session_id = es.id AND esk.kelas_id = p.kelas_id)
		    OR EXISTS (SELECT 1 FROM exam_session_peserta sp WHERE sp.session_id = es.id AND sp.peserta_id = p.id))
		ORDER BY es.waktu_mulai ASC`,
		tenantID, pesertaID, tenantID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sessions []models.ExamSession
	for rows.Next() {
		s, err := scanExamSession(rows)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, *s)
	}
	return sessions, rows.Err()
}

// FindByToken returns all non-deleted sessions in the tenant that share the token. More
// than one may exist when their windows do not overlap (Requirement 4.4 / 4.8); the
// scheduling service selects the effective one. Returns ErrNotFound when none match.
func (r *ExamSessionRepository) FindByToken(tenantID int, token string) ([]models.ExamSession, error) {
	rows, err := r.db.Query(
		`SELECT `+examSessionColumns+` FROM exam_session WHERE tenant_id = ? AND token = ? AND deleted_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM exam_handoff_run_lock h WHERE h.session_id=exam_session.id)`,
		tenantID, token,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sessions []models.ExamSession
	for rows.Next() {
		s, err := scanExamSession(rows)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, *s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(sessions) == 0 {
		return nil, ErrNotFound
	}
	return sessions, nil
}

// ParticipantEligible reports whether the participant may enter the session, computed
// entirely server-side from class/room membership (Requirement 5.3): the participant's
// class must be linked to the session, and if the session lists any rooms, the
// participant's room must also be linked (Requirement 5.1, 5.2). A cross-tenant or
// unknown participant is never eligible. A makeup session admits only its named students.
func (r *ExamSessionRepository) ParticipantEligible(tenantID, pesertaID, sessionID int) (bool, error) {
	var eligible int
	err := r.db.QueryRow(`
		SELECT CAST(
			EXISTS(
				SELECT 1 FROM exam_session_peserta sp
				JOIN peserta p ON p.id = sp.peserta_id
				WHERE sp.session_id = ? AND p.id = ? AND p.tenant_id = ? AND p.deleted_at IS NULL
			)
			OR EXISTS(
				SELECT 1 FROM exam_session_kelas esk
				JOIN peserta p ON p.kelas_id = esk.kelas_id
				WHERE esk.session_id = ? AND p.id = ? AND p.tenant_id = ? AND p.deleted_at IS NULL
				  AND NOT EXISTS(SELECT 1 FROM exam_elective_out x WHERE x.session_id=esk.session_id AND x.peserta_id=p.id)
			)
			AND (
				NOT EXISTS(SELECT 1 FROM exam_session_ruang esr WHERE esr.session_id = ?)
				OR EXISTS(
					SELECT 1 FROM exam_session_ruang esr
					JOIN peserta p ON p.ruang_id = esr.ruang_id
					WHERE esr.session_id = ? AND p.id = ? AND p.tenant_id = ? AND p.deleted_at IS NULL
				)
				-- With one room for the whole exam, a student without a room sits there.
				OR (
					(SELECT COUNT(*) FROM exam_session_ruang esr WHERE esr.session_id = ?) = 1
					AND EXISTS(SELECT 1 FROM peserta p WHERE p.id = ? AND p.tenant_id = ? AND COALESCE(p.ruang_id, 0) = 0 AND p.deleted_at IS NULL)
				)
			)
		AS INTEGER)`,
		sessionID, pesertaID, tenantID,
		sessionID, pesertaID, tenantID, sessionID, sessionID, pesertaID, tenantID,
		sessionID, pesertaID, tenantID,
	).Scan(&eligible)
	if err != nil {
		return false, err
	}
	return eligible != 0, nil
}

// NamedStudentIDs returns the students named in a makeup session or an elective part.
func (r *ExamSessionRepository) NamedStudentIDs(tenantID, sessionID int) ([]int, error) {
	rows, err := r.db.Query(`SELECT p.id FROM peserta p WHERE p.tenant_id = ? AND p.deleted_at IS NULL
		AND (EXISTS (SELECT 1 FROM exam_session_peserta sp WHERE sp.session_id = ? AND sp.peserta_id = p.id)
		  OR EXISTS (SELECT 1 FROM exam_session_pilihan sp WHERE sp.session_id = ? AND sp.peserta_id = p.id))
		ORDER BY p.id`, tenantID, sessionID, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int{}
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// busyRetries / busyBackoff govern the BEGIN IMMEDIATE retry loop in Create. SQLite hands a
// concurrent writer SQLITE_BUSY; retrying with backoff lets the loser acquire the lock and
// observe the winner's row instead of surfacing a hard error (review H5, Task 15).
const (
	busyRetries = 20
	busyBackoff = 25 * time.Millisecond
)

// isBusyErr reports whether err is a SQLite SQLITE_BUSY error (modernc.org/sqlite surfaces
// it as "database is locked (5) (SQLITE_BUSY)").
func isBusyErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "SQLITE_BUSY") || strings.Contains(msg, "database is locked")
}
