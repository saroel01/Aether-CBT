package handlers

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/utils"
)

type SupervisorLoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type SupervisorLoginResponse struct {
	Token    string `json:"token"`
	RuangID  int    `json:"ruang_id"`
	RoomName string `json:"room_name"`
}

// SupervisorLogin handles authenticating a room supervisor using Room credentials
func SupervisorLogin(c *fiber.Ctx) error {
	var req SupervisorLoginRequest
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body")
	}

	tenantID := c.Locals("tenant_id").(int)

	var id int
	var passwordHash string
	var namaRuang string
	var tokenVersion int
	err := db.DB.QueryRow(`
		SELECT id, password_hash, nama_ruang, token_version
		FROM ruang 
		WHERE username = ? AND tenant_id = ? AND deleted_at IS NULL
	`, req.Username, tenantID).Scan(&id, &passwordHash, &namaRuang, &tokenVersion)

	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusUnauthorized, "Invalid credentials")
	}

	if !utils.CheckPasswordHash(req.Password, passwordHash) {
		return utils.ErrorResponse(c, fiber.StatusUnauthorized, "Invalid credentials")
	}

	// Generate JWT token with supervisor role
	token, err := utils.GenerateTokenWithVersion(id, tenantID, "supervisor", tokenVersion)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to generate token")
	}

	return utils.SuccessResponse(c, SupervisorLoginResponse{
		Token:    token,
		RuangID:  id,
		RoomName: namaRuang,
	}, "Supervisor login successful")
}

type LiveStudentStatus struct {
	ID          int        `json:"id"`
	NoID        string     `json:"no_id"`
	NamaPeserta string     `json:"nama_peserta"`
	KelasID     int        `json:"kelas_id"`
	NamaKelas   string     `json:"nama_kelas"`
	IsLoggedIn  bool       `json:"is_logged_in"`
	LoginTime   *time.Time `json:"login_time,omitempty"`
	SessionID   *int       `json:"session_id,omitempty"`
	MapelID     *int       `json:"mapel_id,omitempty"`
	NamaMapel   *string    `json:"nama_mapel,omitempty"`
	Skor        *float64   `json:"skor,omitempty"`
	SkorMaks    *float64   `json:"skor_maks,omitempty"`
	HasilStatus *string    `json:"hasil_status,omitempty"`
	// ScoreSource is hasil_tes.score_source: server | mixed | client | unmatched (audit C1, D5).
	ScoreSource    *string    `json:"score_source,omitempty"`
	WaktuSelesai   *time.Time `json:"waktu_selesai,omitempty"`
	TabSwitches    int        `json:"tab_switches"`
	AnsweredCount  int        `json:"answered_count"`
	TotalQuestions int        `json:"total_questions"`
	Locked         bool       `json:"locked"`
	// Status is the effective per-session state: not_logged_in | in_progress | locked |
	// submitted (Requirement 11.1, 11.2). Computed server-side from cek_login + hasil_tes.
	Status string `json:"status"`
}

// fetchRoomStatus queries the per-student room overview, optionally scoped to a single
// exam_session (Requirement 11.1). Shared by GetRoomStatus and GetSupervisorCockpit so the
// two never drift apart. Each cek_login subquery is tenant-scoped (and session-scoped when
// sessionID > 0); the result stays one row per student.
func fetchRoomStatus(tenantID, ruangID, sessionID int) ([]LiveStudentStatus, error) {
	// sub is the per-student cek_login predicate fragment; subArgs are its bind values.
	sub := "cl.peserta_id = p.id AND cl.tenant_id = ?"
	subArgs := []any{tenantID}
	if sessionID > 0 {
		sub += " AND cl.session_id = ?"
		subArgs = append(subArgs, sessionID)
	}

	// hasilScope constrains which hasil_tes row may supply skor/status/waktu_selesai.
	//
	// hasil_tes holds one row per submitted exam, so joining it on peserta_id alone both
	// multiplied a participant into one output row per exam they had ever sat (breaking the
	// one-row-per-student contract above) and let the score shown for the requested session
	// come from a different exam entirely — while every cek_login subquery in the same
	// statement was already session-scoped (codebase-bug-sweep clause 2.7).
	//
	// Historical rows are handled explicitly: migration 031 added exam_session_id via ALTER
	// TABLE ADD COLUMN, so pre-031 rows carry NULL. A NULL-attributed row belongs to no known
	// session, so `h.exam_session_id = ?` correctly excludes it from a session-scoped request —
	// admitting it would reinstate the very leak this scope closes. An unscoped request
	// (sessionID == 0, the legacy mapel-based dashboard) still considers those rows.
	hasilScope := ""
	var hasilArgs []any
	if sessionID > 0 {
		hasilScope = " AND h.exam_session_id = ?"
		hasilArgs = append(hasilArgs, sessionID)
	} else {
		hasilScope = ` AND h.exam_session_id IN (
			SELECT es.id FROM exam_session es
			WHERE es.tenant_id = ? AND es.status IN ('aktif', 'terjadwal') AND es.deleted_at IS NULL
			  AND (
				NOT EXISTS (SELECT 1 FROM exam_session_ruang esr WHERE esr.session_id = es.id)
				OR EXISTS (SELECT 1 FROM exam_session_ruang esr WHERE esr.session_id = es.id AND esr.ruang_id = ?)
			  )
		)`
		hasilArgs = append(hasilArgs, tenantID, ruangID)
	}

	// The join stays a LEFT JOIN on a single-row selector, so a participant with no matching
	// hasil_tes still appears exactly once with empty result columns (clause 3.8). Ties are
	// broken toward the most recent result, which is what a live monitor should show.
	hasilJoin := `
		LEFT JOIN hasil_tes ht ON ht.id = (
			SELECT h.id FROM hasil_tes h
			WHERE h.peserta_id = p.id AND h.tenant_id = p.tenant_id` + hasilScope + `
			ORDER BY h.waktu_selesai DESC, h.id DESC
			LIMIT 1
		)`

	query := `
		SELECT p.id, p.no_id, p.nama_peserta, COALESCE(p.kelas_id, 0), COALESCE(k.nama_kelas, '—'),
		       EXISTS(SELECT 1 FROM cek_login cl WHERE ` + sub + `) AS is_logged_in,
		       (SELECT cl.login_time FROM cek_login cl WHERE ` + sub + `) AS login_time,
		       (SELECT cl.mapel_id FROM cek_login cl WHERE ` + sub + `) AS mapel_id,
		       (SELECT cl.session_id FROM cek_login cl WHERE ` + sub + `) AS session_id,
		       COALESCE((SELECT cl.locked FROM cek_login cl WHERE ` + sub + `), 0) AS locked,
		       (SELECT m.nama_mapel FROM mapel m WHERE m.id = (SELECT cl.mapel_id FROM cek_login cl WHERE ` + sub + `)) AS nama_mapel,
		       ht.skor, ht.skor_maks, ht.status, ht.score_source, ht.waktu_selesai,
		       COALESCE((SELECT cl.tab_switch_count FROM cek_login cl WHERE ` + sub + `), 0) AS tab_switches,
		       COALESCE((SELECT cl.answered_count FROM cek_login cl WHERE ` + sub + `), 0) AS answered_count,
		       COALESCE((SELECT cl.total_questions FROM cek_login cl WHERE ` + sub + `), 0) AS total_questions
		FROM peserta p
		LEFT JOIN kelas k ON p.kelas_id = k.id` + hasilJoin + `
		WHERE p.tenant_id = ? AND p.deleted_at IS NULL
		  AND (
			p.ruang_id = ?
			OR (
				(p.ruang_id IS NULL OR p.ruang_id = 0)
				AND EXISTS (
					SELECT 1 FROM exam_session_ruang esr
					JOIN exam_session_kelas esk ON esk.session_id = esr.session_id
					WHERE esr.ruang_id = ? AND esk.kelas_id = p.kelas_id
					  AND (? <= 0 OR esr.session_id = ?)
				)
			)
		  )
	`
	// Bind order follows the order the placeholders appear in the statement: 9 cek_login
	// subqueries in the SELECT list, then the hasil_tes join scope, then the trailing
	// tenant/ruang of the WHERE clause.
	args := make([]any, 0, 9*len(subArgs)+len(hasilArgs)+5)
	for i := 0; i < 9; i++ {
		args = append(args, subArgs...)
	}
	args = append(args, hasilArgs...)
	args = append(args, tenantID, ruangID, ruangID, sessionID, sessionID)

	rows, err := db.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []LiveStudentStatus
	for rows.Next() {
		var s LiveStudentStatus
		var loginTimeNull, waktuSelesaiNull sql.NullTime
		var mapelIDNull, sessionIDNull sql.NullInt64
		var lockedInt int
		var namaMapelNull sql.NullString
		var skorNull, skorMaksNull sql.NullFloat64
		var hasilStatusNull, scoreSourceNull sql.NullString

		if err := rows.Scan(
			&s.ID, &s.NoID, &s.NamaPeserta, &s.KelasID, &s.NamaKelas,
			&s.IsLoggedIn, &loginTimeNull, &mapelIDNull, &sessionIDNull, &lockedInt, &namaMapelNull,
			&skorNull, &skorMaksNull, &hasilStatusNull, &scoreSourceNull, &waktuSelesaiNull,
			&s.TabSwitches, &s.AnsweredCount, &s.TotalQuestions,
		); err != nil {
			return nil, err
		}
		if loginTimeNull.Valid {
			s.LoginTime = &loginTimeNull.Time
		}
		if mapelIDNull.Valid {
			idVal := int(mapelIDNull.Int64)
			s.MapelID = &idVal
		}
		if sessionIDNull.Valid {
			idVal := int(sessionIDNull.Int64)
			s.SessionID = &idVal
		}
		if namaMapelNull.Valid {
			s.NamaMapel = &namaMapelNull.String
		}
		if skorNull.Valid {
			s.Skor = &skorNull.Float64
		}
		if skorMaksNull.Valid {
			s.SkorMaks = &skorMaksNull.Float64
		}
		if hasilStatusNull.Valid {
			hs := hasilStatusNull.String
			s.HasilStatus = &hs
		}
		if scoreSourceNull.Valid {
			src := scoreSourceNull.String
			s.ScoreSource = &src
		}
		if waktuSelesaiNull.Valid {
			s.WaktuSelesai = &waktuSelesaiNull.Time
		}
		s.Locked = lockedInt != 0
		s.Status = computeStudentStatus(s.IsLoggedIn, s.Locked, s.HasilStatus)
		list = append(list, s)
	}
	return list, nil
}

// computeStudentStatus derives the effective state: submitted beats locked beats in-progress;
// a student with no active session and no submitted result is not_logged_in (Requirement 11.1).
func computeStudentStatus(isLoggedIn, locked bool, hasilStatus *string) string {
	if hasilStatus != nil && *hasilStatus == "submitted" {
		return "submitted"
	}
	if !isLoggedIn {
		return "not_logged_in"
	}
	if locked {
		return "locked"
	}
	return "in_progress"
}

// GetRoomStatus returns real-time status of all students in supervisor's assigned room
func GetRoomStatus(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	role := c.Locals("role").(string)
	ruangID := c.Locals("user_id").(int) // for supervisor, user_id maps to ruang_id

	if role != "supervisor" && role != "admin" {
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Unauthorized access")
	}

	if role == "admin" {
		// If admin is viewing, they can pass a room_id query parameter
		queryRoomID := c.QueryInt("room_id", 0)
		if queryRoomID > 0 {
			ruangID = queryRoomID
		} else {
			return utils.ErrorResponse(c, fiber.StatusBadRequest, "Room ID required for admin")
		}
	}

	sessionID := c.QueryInt("session_id", 0) // optional: scope to one exam_session
	list, err := fetchRoomStatus(tenantID, ruangID, sessionID)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to fetch room status")
	}
	return utils.SuccessResponse(c, list, "Room status retrieved")
}

// GetSupervisorCockpit returns room-scoped active sessions (token + schedule) and only
// the eligible students in that room for the selected session. When no active/scheduled
// session covers the room, has_linked_session is false and students is empty so supervisors
// never see a misleading "Belum masuk" list.
func GetSupervisorCockpit(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	role := c.Locals("role").(string)
	ruangID := c.Locals("user_id").(int)

	if role != "supervisor" && role != "admin" {
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Unauthorized access")
	}
	if role == "admin" {
		queryRoomID := c.QueryInt("room_id", 0)
		if queryRoomID <= 0 {
			return utils.ErrorResponse(c, fiber.StatusBadRequest, "Room ID required for admin")
		}
		ruangID = queryRoomID
	}

	var roomName string
	_ = db.DB.QueryRow(
		`SELECT nama_ruang FROM ruang WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL`,
		ruangID, tenantID,
	).Scan(&roomName)

	sessRepo := repository.NewExamSessionRepository(db.DB)
	activeSessions, err := sessRepo.ListActiveForRoom(tenantID, ruangID)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load active sessions for room")
	}
	if len(activeSessions) == 0 {
		return utils.SuccessResponse(c, fiber.Map{
			"room_name":           roomName,
			"has_linked_session":  false,
			"active_sessions":     []repository.RoomSessionSummary{},
			"selected_session_id": 0,
			"students":            []LiveStudentStatus{},
		}, "Room has no linked active exam session")
	}

	requestedSessionID := c.QueryInt("session_id", 0)
	selectedSessionID := activeSessions[0].ID
	for _, s := range activeSessions {
		if s.ID == requestedSessionID {
			selectedSessionID = s.ID
			break
		}
	}

	allStudents, err := fetchRoomStatus(tenantID, ruangID, selectedSessionID)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to fetch room status")
	}
	linkedClassIDs, err := sessRepo.GetLinkedClassIDs(tenantID, selectedSessionID)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to verify linked classes")
	}
	allowedClass := make(map[int]bool, len(linkedClassIDs))
	for _, cid := range linkedClassIDs {
		allowedClass[cid] = true
	}

	eligibleStudents := make([]LiveStudentStatus, 0, len(allStudents))
	for _, st := range allStudents {
		if allowedClass[st.KelasID] {
			eligibleStudents = append(eligibleStudents, st)
		}
	}

	return utils.SuccessResponse(c, fiber.Map{
		"room_name":           roomName,
		"has_linked_session":  true,
		"active_sessions":     activeSessions,
		"selected_session_id": selectedSessionID,
		"students":            eligibleStudents,
	}, "Supervisor cockpit retrieved")
}

// ForceSubmitStudentSession triggers iSpring auto-submit on an active student's browser
// (mode="trigger") or forcibly closes a stale attempt when the student's machine is dead
// (mode="close").
func ForceSubmitStudentSession(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	role := c.Locals("role").(string)

	if role != "supervisor" && role != "admin" {
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Unauthorized access")
	}

	var req struct {
		PesertaID int    `json:"peserta_id"`
		SessionID int    `json:"session_id"`
		Mode      string `json:"mode"`
		Reason    string `json:"reason"`
	}
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body")
	}
	if req.PesertaID <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid student ID")
	}
	if err := AssertSupervisorOwnsPeserta(c, req.PesertaID, req.SessionID); err != nil {
		return utils.ErrorResponse(c, fiber.StatusForbidden, err.Error())
	}

	mode := req.Mode
	if mode == "" {
		mode = "trigger"
	}
	if mode == "close" {
		actorID, _ := c.Locals("user_id").(int)
		res, closeErr := repository.NewCekLoginRepository(db.DB).ForceClose(
			tenantID, req.PesertaID, req.SessionID, actorID, role, req.Reason,
		)
		if closeErr != nil {
			if errors.Is(closeErr, repository.ErrNotFound) {
				return utils.ErrorResponse(c, fiber.StatusNotFound, "No active session found")
			}
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to close student session")
		}
		msg := "Sesi ditutup tanpa jawaban tersimpan di server (paket iSpring belum mengirim hasil)"
		if res.HasServerSubmission {
			msg = "Sesi ditutup dengan jawaban yang sudah diterima server"
		}
		return utils.SuccessResponse(c, fiber.Map{
			"mode":                  "close",
			"attempt_id":            res.AttemptID,
			"has_server_submission": res.HasServerSubmission,
			"receipt_id":            res.ReceiptID,
			"submission_status":     res.SubmissionStatus,
			"closed_status":         res.ClosedStatus,
		}, msg)
	}

	if err := repository.NewCekLoginRepository(db.DB).SetForceSubmit(tenantID, req.PesertaID, req.SessionID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return utils.ErrorResponse(c, fiber.StatusNotFound, "No active session found")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to trigger force submit")
	}
	return utils.SuccessResponse(c, fiber.Map{"mode": "trigger"}, "Force submit triggered")
}

// AssertSupervisorOwnsPeserta verifies that the caller has authority over the given student.
// Admins and superadmins have unrestricted access across all rooms.
// Supervisors are strictly restricted to students in their own room (ruang_id)
// or enrolled via exam_session_ruang / exam_session_kelas for the targeted exam session (P1-6).
func AssertSupervisorOwnsPeserta(c *fiber.Ctx, pesertaID int, sessionID int) error {
	tenantVal := c.Locals("tenant_id")
	tenantID, ok := tenantVal.(int)
	if !ok {
		return fiber.NewError(fiber.StatusUnauthorized, "Unauthorized")
	}

	roleVal := c.Locals("role")
	role, ok := roleVal.(string)
	if !ok {
		return fiber.NewError(fiber.StatusUnauthorized, "Unauthorized")
	}

	if role == "admin" || role == "superadmin" {
		return nil
	}
	if role != "supervisor" {
		return fiber.NewError(fiber.StatusForbidden, "Unauthorized access")
	}

	ruangVal := c.Locals("user_id")
	ruangID, ok := ruangVal.(int)
	if !ok {
		return fiber.NewError(fiber.StatusForbidden, "Invalid supervisor room identity")
	}

	// If sessionID is specified (>0), verify that if the session has room restrictions,
	// the supervisor's room is one of the assigned rooms.
	if sessionID > 0 {
		var hasRoomFilter int
		_ = db.DB.QueryRowContext(c.Context(),
			`SELECT COUNT(*) FROM exam_session_ruang WHERE session_id = ?`,
			sessionID,
		).Scan(&hasRoomFilter)
		if hasRoomFilter > 0 {
			var inSessionRoom int
			_ = db.DB.QueryRowContext(c.Context(),
				`SELECT COUNT(*) FROM exam_session_ruang WHERE session_id = ? AND ruang_id = ?`,
				sessionID, ruangID,
			).Scan(&inSessionRoom)
			if inSessionRoom == 0 {
				return fiber.NewError(fiber.StatusForbidden, "Supervisor room is not assigned to this exam session")
			}
		}
	}

	var belongs int
	query := `
		SELECT COUNT(*) FROM peserta p
		WHERE p.id = ? AND p.tenant_id = ? AND p.deleted_at IS NULL
		  AND (
			p.ruang_id = ?
			OR (
				(p.ruang_id IS NULL OR p.ruang_id = 0)
				AND EXISTS (
					SELECT 1 FROM exam_session_ruang esr
					JOIN exam_session_kelas esk ON esk.session_id = esr.session_id
					WHERE esr.ruang_id = ? AND esk.kelas_id = p.kelas_id
					  AND (? <= 0 OR esr.session_id = ?)
				)
			)
		  )
	`
	_ = db.DB.QueryRowContext(c.Context(), query, pesertaID, tenantID, ruangID, ruangID, sessionID, sessionID).Scan(&belongs)
	if belongs == 0 {
		return fiber.NewError(fiber.StatusForbidden, "Supervisor can only manage students in their assigned room")
	}
	return nil
}

// TransferStudentDevice explicitly transfers an active attempt to a new device,
// invalidating the old device's attempt_token and content_token immediately while preserving
// attempt history and audit logs.
func TransferStudentDevice(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	role := c.Locals("role").(string)
	actorID, _ := c.Locals("user_id").(int)

	if role != "supervisor" && role != "admin" {
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Unauthorized access")
	}

	var req struct {
		PesertaID int    `json:"peserta_id"`
		SessionID int    `json:"session_id"`
		Reason    string `json:"reason"`
	}
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body")
	}
	if req.PesertaID <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid student ID")
	}
	if strings.TrimSpace(req.Reason) == "" {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Alasan transfer perangkat wajib diisi")
	}
	if err := AssertSupervisorOwnsPeserta(c, req.PesertaID, req.SessionID); err != nil {
		return utils.ErrorResponse(c, fiber.StatusForbidden, err.Error())
	}

	newAttemptToken, err := utils.GenerateSecureToken(32)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to generate transfer attempt token")
	}
	newContentToken, err := utils.GenerateSecureToken(32)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to generate transfer content token")
	}

	res, err := repository.NewCekLoginRepository(db.DB).TransferDevice(
		tenantID, req.PesertaID, req.SessionID, actorID, role, req.Reason, newAttemptToken, newContentToken,
	)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return utils.ErrorResponse(c, fiber.StatusNotFound, "No active session found to transfer")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to transfer student device")
	}

	return utils.SuccessResponse(c, fiber.Map{
		"attempt_id":      res.AttemptID,
		"new_lease_epoch": res.NewLeaseEpoch,
		"old_device_id":   res.OldDeviceID,
	}, "Transfer perangkat diaktifkan. Perangkat lama telah dicabut; peserta dapat masuk dari perangkat baru.")
}

// ResetStudentSession resets a student's session by archiving the active attempt to
// cek_login_history before removing the active row so a fresh attempt can start with
// history preserved (Requirement 10.4, 11.3, P0-C).
func ResetStudentSession(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	role := c.Locals("role").(string)
	actorID, _ := c.Locals("user_id").(int)

	if role != "supervisor" && role != "admin" {
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Unauthorized access")
	}

	var req struct {
		PesertaID int    `json:"peserta_id"`
		SessionID int    `json:"session_id"`
		Reason    string `json:"reason"`
	}
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body")
	}
	if req.PesertaID <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid student ID")
	}

	// Verify room authorization for supervisors (P1-6)
	if err := AssertSupervisorOwnsPeserta(c, req.PesertaID, req.SessionID); err != nil {
		return utils.ErrorResponse(c, fiber.StatusForbidden, err.Error())
	}

	if err := repository.NewCekLoginRepository(db.DB).ArchiveAndReset(
		tenantID, req.PesertaID, req.SessionID, actorID, role, req.Reason,
	); err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to reset student session")
	}
	return utils.SuccessResponse(c, nil, "Student session reset successful")
}

// UnlockStudentSession clears a student's server-enforced lock without deleting their session.
func UnlockStudentSession(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	role := c.Locals("role").(string)

	if role != "supervisor" && role != "admin" {
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Unauthorized access")
	}

	var req struct {
		PesertaID int `json:"peserta_id"`
		SessionID int `json:"session_id"`
	}
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body")
	}
	if req.PesertaID <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid student ID")
	}

	if err := AssertSupervisorOwnsPeserta(c, req.PesertaID, req.SessionID); err != nil {
		return utils.ErrorResponse(c, fiber.StatusForbidden, err.Error())
	}

	cekRepo := repository.NewCekLoginRepository(db.DB)
	var err error
	if req.SessionID > 0 {
		err = cekRepo.Unlock(tenantID, req.PesertaID, req.SessionID)
	} else {
		res, execErr := db.DB.ExecContext(c.Context(),
			`UPDATE cek_login SET locked = 0, tab_switch_count = 0 WHERE tenant_id = ? AND peserta_id = ?`,
			tenantID, req.PesertaID,
		)
		if execErr != nil {
			err = execErr
		} else {
			rowsAffected, _ := res.RowsAffected()
			if rowsAffected == 0 {
				err = repository.ErrNotFound
			}
		}
	}

	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return utils.ErrorResponse(c, fiber.StatusNotFound, "No active locked session found")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to unlock student session")
	}

	return utils.SuccessResponse(c, nil, "Student session unlocked successfully")
}
