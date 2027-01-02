package handlers

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/utils"
)

type LiveStudentStatus struct {
	ID          int    `json:"id"`
	NoID        string `json:"no_id"`
	NamaPeserta string `json:"nama_peserta"`
	KelasID     int    `json:"kelas_id"`
	NamaKelas   string `json:"nama_kelas"`
	// RuangID, NamaRuang and Placement are set when a whole exam is shown instead of one room.
	RuangID    int        `json:"ruang_id,omitempty"`
	NamaRuang  string     `json:"nama_ruang,omitempty"`
	Placement  string     `json:"placement,omitempty"`
	IsLoggedIn bool       `json:"is_logged_in"`
	LoginTime  *time.Time `json:"login_time,omitempty"`
	SessionID  *int       `json:"session_id,omitempty"`
	MapelID    *int       `json:"mapel_id,omitempty"`
	NamaMapel  *string    `json:"nama_mapel,omitempty"`
	Skor       *float64   `json:"skor,omitempty"`
	SkorMaks   *float64   `json:"skor_maks,omitempty"`
	// Nilai is the final score out of 100; absent while an essay waits for correction.
	Nilai *float64 `json:"nilai,omitempty"`
	// NilaiSementara is the score without the essays, only while one waits for correction.
	NilaiSementara     *float64 `json:"nilai_sementara,omitempty"`
	PendingEssayCount  int      `json:"pending_essay_count,omitempty"`
	AwaitingCorrection bool     `json:"awaiting_correction,omitempty"`
	HasilStatus        *string  `json:"hasil_status,omitempty"`
	// ScoreSource is hasil_tes.score_source: server | mixed | client | unmatched (audit C1, D5).
	ScoreSource  *string    `json:"score_source,omitempty"`
	WaktuSelesai *time.Time `json:"waktu_selesai,omitempty"`
	// TabSwitches is how often the student left the exam page, also before an unlock.
	TabSwitches    int `json:"tab_switches"`
	AnsweredCount  int `json:"answered_count"`
	TotalQuestions int `json:"total_questions"`
	// AnswersSavedAt is when the server last received the answers of the running attempt.
	AnswersSavedAt *time.Time `json:"answers_saved_at,omitempty"`
	// AutoCollected is set when the server handed in the saved answers after the time was over.
	AutoCollected bool `json:"auto_collected,omitempty"`
	Locked        bool `json:"locked"`
	// Status is the effective per-session state: not_logged_in | in_progress | locked |
	// submitted | closed_no_submission. Computed from leases, receipts, results and history.
	Status string `json:"status"`
	// Ability is the result of a test of ability, which has no score.
	Ability  *abilityView `json:"ability,omitempty"`
	resultID int
}

// fillAbility puts the results of tests of ability in the place of scores.
func fillAbility(list []LiveStudentStatus) error {
	ids := []int{}
	for i := range list {
		if list[i].resultID > 0 {
			ids = append(ids, list[i].resultID)
		}
	}
	views, err := readAbilities(context.Background(), db.DB, ids)
	if err != nil {
		return err
	}
	for i := range list {
		s := &list[i]
		if s.Ability = views[s.resultID]; s.Ability != nil {
			s.Skor, s.SkorMaks, s.Nilai, s.NilaiSementara = nil, nil, nil, nil
		}
	}
	return nil
}

// fetchRoomStatus queries the per-student room overview, optionally scoped to a single
// exam_session (Requirement 11.1). Shared by GetRoomStatus and GetSupervisorCockpit so the
// two never drift apart. Select at most one attempt and one result each.
// Older databases can still have multiple legacy, mapel-only login rows.
func fetchRoomStatus(tenantID, ruangID, sessionID int) ([]LiveStudentStatus, error) {
	return fetchScopedRoomStatus(tenantID, ruangID, sessionID, false)
}
func fetchScopedRoomStatus(tenantID, ruangID, sessionID int, teacher bool) ([]LiveStudentStatus, error) {
	if teacher && (sessionID <= 0 || ruangID <= 0) {
		return nil, errScopeForbidden
	}
	sitting, err := makeupSitting(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	if len(sitting) == 0 {
		where := `(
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
		  ) AND NOT EXISTS (SELECT 1 FROM exam_elective_out x WHERE x.session_id = ? AND x.peserta_id = p.id)`
		args := []any{ruangID, ruangID, sessionID, sessionID, sessionID}
		if teacher {
			where += teacherMembership
			args = append(args, membershipArgs(sessionID, ruangID)...)
		}
		return queryRoomStatus(tenantID, ruangID, sessionID, where, args)
	}

	// A makeup room holds several exams. Read each one and always name its subject.
	all := []LiveStudentStatus{}
	for _, exam := range sitting {
		list, err := queryRoomStatus(tenantID, ruangID, exam.session, `EXISTS (
			SELECT 1 FROM exam_session_peserta sp
			WHERE sp.session_id = ? AND sp.peserta_id = p.id AND sp.ruang_id = ?)`, []any{exam.session, ruangID})
		if err != nil {
			return nil, err
		}
		for i := range list {
			list[i].SessionID = &exam.session
			list[i].MapelID = &exam.subjectID
			list[i].NamaMapel = &exam.subject
		}
		all = append(all, list...)
	}
	return all, nil
}

type makeupExam struct {
	session, subjectID int
	subject            string
}

// makeupSitting lists the exams held together in a makeup sitting, or none for a regular session.
func makeupSitting(tenantID, sessionID int) ([]makeupExam, error) {
	if sessionID <= 0 {
		return nil, nil
	}
	rows, err := db.DB.Query(`SELECT g.id, m.id, m.nama_mapel FROM exam_session s
		JOIN exam_session g ON g.susulan_id = s.susulan_id AND g.tenant_id = s.tenant_id AND g.deleted_at IS NULL
		JOIN exam e ON e.id = g.exam_id
		JOIN mapel m ON m.id = e.mapel_id
		WHERE s.id = ? AND s.tenant_id = ? AND s.deleted_at IS NULL
		ORDER BY m.nama_mapel, g.id`, sessionID, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []makeupExam{}
	for rows.Next() {
		var item makeupExam
		if err := rows.Scan(&item.session, &item.subjectID, &item.subject); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

func queryRoomStatus(tenantID, ruangID, sessionID int, where string, whereArgs []any) ([]LiveStudentStatus, error) {
	leaseScope := ""
	args := []any{sessionID}
	if sessionID > 0 {
		leaseScope = " AND a.session_id = ?"
		args = append(args, sessionID)
	}

	// Session-specific results never include a historical row with a NULL
	// session. Without a selection, restrict results to live waves for this room.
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

	historyScope := strings.ReplaceAll(hasilScope, "h.exam_session_id", "h.session_id")
	query := `
		SELECT p.id, p.no_id, p.nama_peserta, COALESCE(p.kelas_id, 0), COALESCE(k.nama_kelas, '—'),
		       cl.id IS NOT NULL, cl.login_time, cl.mapel_id, cl.session_id, COALESCE(cl.locked, 0), m.nama_mapel,
		       COALESCE(ht.id, 0), ht.skor, ht.skor_maks, ht.status, ht.score_source, ht.waktu_selesai, ` + essayColumns + `,
		       -- A device transfer copies the running attempt to the history, so skip that copy.
		       COALESCE(cl.exit_total, 0) + COALESCE((SELECT sum(h.exit_total) FROM cek_login_history h
		           WHERE h.tenant_id = p.tenant_id AND h.peserta_id = p.id AND h.attempt_status <> 'transferred'` + historyScope + `), 0),
		       COALESCE(cl.answered_count, auto.answered_count, 0), COALESCE(cl.total_questions, auto.total_questions, 0),
		       (SELECT c.saved_at FROM exam_answer_copy c WHERE c.attempt_id = COALESCE(NULLIF(cl.attempt_id, ''), cl.attempt_token)),
		       auto.id IS NOT NULL,
		       EXISTS(SELECT 1 FROM submission_intake si
		              WHERE si.tenant_id = p.tenant_id AND si.peserta_id = p.id
		                AND si.session_id = COALESCE(NULLIF(?, 0), cl.session_id)
		                AND si.status IN ('accepted','grading')),
               COALESCE((SELECT h.attempt_status FROM cek_login_history h
                   WHERE h.tenant_id = p.tenant_id AND h.peserta_id = p.id` + historyScope + `
                   ORDER BY h.id DESC LIMIT 1), '')
		FROM peserta p
		LEFT JOIN kelas k ON p.kelas_id = k.id AND k.tenant_id = p.tenant_id
		LEFT JOIN cek_login cl ON cl.id = (
			SELECT a.id FROM cek_login a
			WHERE a.peserta_id = p.id AND a.tenant_id = p.tenant_id` + leaseScope + `
			ORDER BY a.id DESC LIMIT 1
		)
		LEFT JOIN mapel m ON m.id = cl.mapel_id AND m.tenant_id = p.tenant_id` + hasilJoin + `
		LEFT JOIN cek_login_history auto ON auto.id = (
			SELECT h.id FROM submission_intake i JOIN cek_login_history h
			  ON h.tenant_id = i.tenant_id AND h.attempt_token = i.attempt_token AND h.attempt_status = 'submitted'
			WHERE i.receipt_id = ht.receipt_id AND i.collected = 'auto' LIMIT 1)
		WHERE p.tenant_id = ? AND p.deleted_at IS NULL
		  AND ` + where
	args = append(append([]any{}, hasilArgs...), args...) // exits in SELECT
	args = append(args, hasilArgs...)                     // last attempt in SELECT
	args = append(args, hasilArgs...)                     // results in JOIN
	args = append(args, tenantID)
	args = append(args, whereArgs...)

	rows, err := db.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []LiveStudentStatus
	for rows.Next() {
		var s LiveStudentStatus
		var awaitingGrade bool
		var essays essayShare
		var archivedState string
		var loginTimeNull, waktuSelesaiNull, savedAtNull sql.NullTime
		var mapelIDNull, sessionIDNull sql.NullInt64
		var lockedInt int
		var namaMapelNull sql.NullString
		var skorNull, skorMaksNull sql.NullFloat64
		var hasilStatusNull, scoreSourceNull sql.NullString

		if err := rows.Scan(
			&s.ID, &s.NoID, &s.NamaPeserta, &s.KelasID, &s.NamaKelas,
			&s.IsLoggedIn, &loginTimeNull, &mapelIDNull, &sessionIDNull, &lockedInt, &namaMapelNull,
			&s.resultID, &skorNull, &skorMaksNull, &hasilStatusNull, &scoreSourceNull, &waktuSelesaiNull, &essays.pending, &essays.points, &essays.max,
			&s.TabSwitches, &s.AnsweredCount, &s.TotalQuestions, &savedAtNull, &s.AutoCollected, &awaitingGrade, &archivedState,
		); err != nil {
			return nil, err
		}
		if loginTimeNull.Valid {
			s.LoginTime = &loginTimeNull.Time
		}
		if savedAtNull.Valid {
			s.AnswersSavedAt = &savedAtNull.Time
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
		s.PendingEssayCount, s.AwaitingCorrection = essays.pending, essays.pending > 0
		s.NilaiSementara = provisionalScore(skorNull, skorMaksNull, essays)
		s.Nilai = finalScore(skorNull, skorMaksNull, s.AwaitingCorrection)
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
		if awaitingGrade {
			// A receipt is proof of submission, not a grade. Do not show
			// an earlier wave's score while the current answer is queued.
			s.Status = "submitted"
			s.Skor, s.SkorMaks, s.ScoreSource, s.HasilStatus, s.WaktuSelesai = nil, nil, nil, nil, nil
			s.Nilai, s.NilaiSementara, s.PendingEssayCount, s.AwaitingCorrection = nil, nil, 0, false
			s.resultID = 0
		} else if s.Status == "not_logged_in" && archivedState == "closed_no_submission" {
			s.Status = "closed_no_submission"
		}
		list = append(list, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return list, fillAbility(list)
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

// Only administrators choose a venue. StaffingAccess supplies both IDs for teachers.
func monitoringScope(c *fiber.Ctx) (room, session int, ok bool) {
	switch c.Locals("role") {
	case "teacher":
		room, session = teacherRoom(c)
		return room, session, room > 0 && session > 0
	case "admin":
		room = c.QueryInt("room_id", 0)
		return room, c.QueryInt("session_id", 0), room > 0
	default:
		return 0, 0, false
	}
}
func monitoringDenied(c *fiber.Ctx) error {
	if c.Locals("role") == "admin" {
		return utils.ErrorResponse(c, 400, "Room ID required for admin")
	}
	return utils.ErrorResponse(c, 403, "Tidak ada penugasan di ruang ini.")
}

// GetRoomStatus returns real-time status of students in the selected room.
func GetRoomStatus(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	role := c.Locals("role")
	ruangID, sessionID, ok := monitoringScope(c)
	if !ok {
		return monitoringDenied(c)
	}
	list, err := fetchScopedRoomStatus(tenantID, ruangID, sessionID, role == "teacher")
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
	ruangID, requestedSessionID, ok := monitoringScope(c)
	if !ok {
		return monitoringDenied(c)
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
	if role == "teacher" {
		scoped := []repository.RoomSessionSummary{}
		for _, item := range activeSessions {
			if item.ID == requestedSessionID {
				scoped = append(scoped, item)
			}
		}
		activeSessions = scoped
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

	selectedSessionID, makeup := activeSessions[0].ID, activeSessions[0].Susulan
	for _, s := range activeSessions {
		if s.ID == requestedSessionID {
			selectedSessionID, makeup = s.ID, s.Susulan
			break
		}
	}

	allStudents, err := fetchScopedRoomStatus(tenantID, ruangID, selectedSessionID, role == "teacher")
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
		if makeup || allowedClass[st.KelasID] {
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
// (mode="close"). mode="saved" hands in the answers that the server already holds.
func ForceSubmitStudentSession(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	role := c.Locals("role").(string)

	if role != "teacher" && role != "admin" {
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
	actorID, _ := c.Locals("user_id").(int)
	if mode == "saved" {
		return submitSavedAnswers(c, tenantID, req.PesertaID, req.SessionID, actorID, role)
	}
	if mode == "close" {
		// Closing gives up on the device, not on the answers that already arrived.
		kept := keepUnsentAnswers(c.UserContext(), tenantID, req.PesertaID, req.SessionID, false)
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
		} else if kept {
			msg = "Sesi ditutup. Jawaban yang tersimpan di server menunggu diperiksa"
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

// AssertSupervisorOwnsPeserta ties teacher interventions to a published assignment.
func AssertSupervisorOwnsPeserta(c *fiber.Ctx, pesertaID int, sessionID int) error {
	if tenant, ok := c.Locals("tenant_id").(int); !ok || tenant <= 0 {
		return fiber.NewError(401, "Unauthorized")
	}
	switch c.Locals("role") {
	case "admin", "superadmin":
		return nil
	case "teacher":
		return checkTeacherStudent(c, pesertaID, sessionID)
	default:
		return fiber.NewError(403, "Unauthorized access")
	}
}

// TransferStudentDevice explicitly transfers an active attempt to a new device,
// invalidating the old device's attempt_token and content_token immediately while preserving
// attempt history and audit logs.
func TransferStudentDevice(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	role := c.Locals("role").(string)
	actorID, _ := c.Locals("user_id").(int)

	if role != "teacher" && role != "admin" {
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
		if errors.Is(err, repository.ErrSubmitted) {
			return utils.ErrorResponse(c, fiber.StatusConflict, "Jawaban sudah diterima. Sesi tidak dapat diubah.")
		}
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

	if role != "teacher" && role != "admin" {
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
		if errors.Is(err, repository.ErrSubmitted) {
			return utils.ErrorResponse(c, fiber.StatusConflict, "Jawaban sudah diterima. Sesi tidak dapat diubah.")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to reset student session")
	}
	return utils.SuccessResponse(c, nil, "Student session reset successful")
}

// UnlockStudentSession clears a student's server-enforced lock without deleting their session.
func UnlockStudentSession(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	role := c.Locals("role").(string)

	if role != "teacher" && role != "admin" {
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
