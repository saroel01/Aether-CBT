package handlers

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/utils"
)

type EssayAnswerResponse struct {
	DetailID        int                      `json:"detail_id"`
	HasilTesID      int                      `json:"hasil_tes_id"`
	QuestionID      string                   `json:"question_id"`
	QuestionText    string                   `json:"question_text"`
	AwardedPoints   float64                  `json:"awarded_points"`
	MaxPoints       float64                  `json:"max_points"`
	UserAnswer      string                   `json:"user_answer"`
	CorrectAnswer   string                   `json:"correct_answer"`
	PesertaID       int                      `json:"peserta_id"`
	NoID            string                   `json:"no_id"`
	NamaPeserta     string                   `json:"nama_peserta"`
	NamaKelas       string                   `json:"nama_kelas"`
	ExamName        string                   `json:"exam_nama,omitempty"`
	SessionName     string                   `json:"session_nama,omitempty"`
	NamaMapel       string                   `json:"nama_mapel"`
	GradingState    string                   `json:"grading_state"`
	GradeVersion    int64                    `json:"grade_version"`
	AutomaticPoints float64                  `json:"automatic_points"`
	CanGrade        bool                     `json:"can_grade"`
	LastGrade       *service.EssayGradeEvent `json:"last_grade,omitempty"`
	// Rubric is what the maker of the question wrote for grading it. Only reviewers get it.
	Rubric string `json:"rubric,omitempty"`
}

// essaySelection is shared by the grading inbox and every essay export.
// Access scope remains caller-specific: teachers can list assigned essays;
// the admin export route does not grant export privileges to teachers.
func essaySelection(c *fiber.Ctx, tenant int, scope string, scopeArgs []any) (string, []any, bool) {
	filter, filterArgs := resultsFilterClauses(c)
	selection := " AND ht.status='submitted'" + scope + filter
	args := append([]any{tenant}, scopeArgs...)
	args = append(args, filterArgs...)
	if state := c.Query("grading_state"); state != "" {
		switch state {
		case "pending", "blank", "graded", "legacy":
		default:
			return "", nil, false
		}
		selection += " AND v.grading_state=?"
		args = append(args, state)
	}
	return selection, args, true
}

// GetEssayAnswers returns all essay questions answered by students, with dynamic class & subject filters
func GetEssayAnswers(c *fiber.Ctx) error {
	tenant, actor, role := teachingActor(c)
	c.Set("Cache-Control", "private, no-store")
	scope, scopeArgs, err := classResultScope(c)
	if err != nil {
		return utils.ErrorResponse(c, 403, "Akses koreksi esai tidak tersedia.")
	}
	selection, args, ok := essaySelection(c, tenant, scope, scopeArgs)
	if !ok {
		return utils.ErrorResponse(c, 400, "Filter koreksi esai tidak valid.")
	}
	// Invigilation alone does not grant access to essay results.
	canGrade := "0"
	reviewer := actor > 0 && (role == "teacher" || role == "admin" || role == "superadmin")
	if reviewer {
		canGrade = essayGradingAuthority
	}
	page, err := readResultPage(c)
	if err != nil {
		return utils.ErrorResponse(c, 400, "Nomor atau ukuran halaman tidak valid.")
	}
	ctx := c.UserContext()
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return utils.ErrorResponse(c, 500, "Gagal memuat jawaban esai.")
	}
	defer tx.Rollback()
	from := `
		FROM hasil_tes_detail htd
		JOIN hasil_tes ht ON htd.hasil_tes_id = ht.id
		JOIN peserta p ON ht.peserta_id = p.id AND p.tenant_id = ht.tenant_id
    JOIN essay_grade_current v ON v.detail_id=htd.id
    LEFT JOIN exam_session es ON es.id=ht.exam_session_id AND es.tenant_id=ht.tenant_id
    LEFT JOIN exam e ON e.id=es.exam_id AND e.tenant_id=ht.tenant_id
    LEFT JOIN kelas k ON k.id=ht.analysis_class_id AND k.tenant_id=ht.tenant_id
    LEFT JOIN mapel m ON m.id=ht.mapel_id AND m.tenant_id=ht.tenant_id
    WHERE ht.tenant_id = ?` + selection
	limit, offset, err := page.queryLimit(ctx, tx, from, args, true)
	if err != nil {
		return utils.ErrorResponse(c, 500, "Gagal menghitung jawaban esai.")
	}
	query := `
		SELECT htd.id, htd.hasil_tes_id, htd.question_id, COALESCE(htd.question_text, ''), COALESCE(htd.awarded_points, 0), COALESCE(htd.max_points, 0), COALESCE(htd.user_answer, ''), COALESCE(htd.correct_answer, ''),
		       p.id AS peserta_id, p.no_id, p.nama_peserta, COALESCE(k.nama_kelas, '—') AS nama_kelas, COALESCE(m.nama_mapel, '—') AS nama_mapel,
          COALESCE(e.nama,''),COALESCE(es.nama,''),v.grading_state,v.grade_version,v.automatic_points, (` + canGrade + `),
          COALESCE(v.points,0),COALESCE(v.reason,''),COALESCE(v.actor_role,''),COALESCE(v.actor_ref,''),
          COALESCE(v.actor_name,''),COALESCE(v.actor_instance,''),COALESCE(v.at,''),COALESCE(ht.analysis_package_id,e.soal_package_id,0)` + from + " ORDER BY p.nama_peserta ASC, htd.id ASC LIMIT ? OFFSET ?"
	rows, err := tx.QueryContext(ctx, query, append(args, limit, offset)...)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to retrieve essay answers")
	}
	defer rows.Close()

	list, packages := []EssayAnswerResponse{}, []int{}
	truncated := false
	for rows.Next() {
		if page == nil && len(list) >= maxEssayListRows {
			truncated = true
			break
		}
		var r EssayAnswerResponse
		var e service.EssayGradeEvent
		var pkg int
		if err := rows.Scan(
			&r.DetailID, &r.HasilTesID, &r.QuestionID, &r.QuestionText, &r.AwardedPoints, &r.MaxPoints, &r.UserAnswer, &r.CorrectAnswer,
			&r.PesertaID, &r.NoID, &r.NamaPeserta, &r.NamaKelas, &r.NamaMapel,
			&r.ExamName, &r.SessionName, &r.GradingState, &r.GradeVersion, &r.AutomaticPoints, &r.CanGrade,
			&e.Points, &e.Reason, &e.ActorRole, &e.ActorRef, &e.ActorName, &e.ActorInstance, &e.At, &pkg,
		); err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to read essay answer")
		}
		if reviewer && r.GradeVersion > 0 {
			e.QuestionID, e.Version = r.QuestionID, r.GradeVersion
			r.LastGrade = &e
		}
		list, packages = append(list, r), append(packages, pkg)
	}
	if err := rows.Err(); err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to iterate essay answers")
	}
	rows.Close()
	if reviewer && page != nil {
		keys := map[int]*ispring.AnswerKey{}
		for i, pkg := range packages {
			if _, seen := keys[pkg]; !seen {
				// Without a readable key the answers can still be graded.
				keys[pkg], _ = storedKey(ctx, tx, pkg)
			}
			if keys[pkg] == nil {
				continue
			}
			if k, known := keys[pkg].Question(list[i].QuestionID); known {
				list[i].Rubric = k.Rubric
			}
		}
	}

	if truncated {
		c.Set("X-Result-Truncated", "true")
		return utils.SuccessResponse(c, list, fmt.Sprintf("Essay answers retrieved (dibatasi %d baris; persempit filter kelas/mapel)", maxEssayListRows))
	}
	return resultListResponse(c, list, "Essay answers retrieved successfully", page)
}

type GradeEssayRequest struct {
	DetailID      int64    `json:"detail_id"`
	AwardedPoints *float64 `json:"awarded_points"`
	Version       *int64   `json:"version"`
	Reason        string   `json:"reason"`
}

// Derive teacher access from the same historical class/year/subject grant as
// item analysis, not from live class, invigilation or owning the question bank.
// classResultScope limits a teacher to the results of their own classes and subjects. A score
// is theirs as soon as the student hands in; it need not wait for the others.
func classResultScope(c *fiber.Ctx) (string, []any, error) {
	if c.Locals("role") != "teacher" {
		return resultScope(c)
	}
	q, args, err := teachingResultScope(c, sessionHeld)
	return strings.ReplaceAll(q, "h.", "ht."), args, err
}

// An essay may be graded once it is handed in, also while others still work. During a handoff
// the server that holds the exam grades: an offline destination may correct before sealing,
// the source may do so only on return.
// A no-wave legacy result is still correctable by its existing tenant admins.
const essayGradingAuthority = `ht.status='submitted' AND
 (ht.exam_session_id IS NULL OR (COALESCE(es.status,'') IN ('terjadwal','aktif','selesai') AND es.deleted_at IS NULL)) AND NOT EXISTS(
 SELECT 1 FROM exam_handoff eh WHERE eh.tenant_id=ht.tenant_id AND eh.session_id=ht.exam_session_id
 AND NOT ((eh.direction='source' AND eh.state IN ('returned','abandoned'))
       OR (eh.direction='destination' AND eh.state='active')))`

func GradeEssayAnswer(c *fiber.Ctx) error {
	tenant, actor, role := teachingActor(c)
	if actor <= 0 || tenant <= 0 || (role != "admin" && role != "superadmin" && role != "teacher") {
		return utils.ErrorResponse(c, 403, "Akses koreksi esai tidak tersedia.")
	}
	var req GradeEssayRequest
	dec := json.NewDecoder(bytes.NewReader(c.Body()))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || req.DetailID <= 0 || req.Version == nil ||
		*req.Version < 0 || *req.Version >= math.MaxInt64 || req.AwardedPoints == nil || math.IsNaN(*req.AwardedPoints) || math.IsInf(*req.AwardedPoints, 0) || *req.AwardedPoints < 0 {
		return utils.ErrorResponse(c, 400, "Isi nilai dan versi koreksi yang berlaku.")
	}
	scope, scopeArgs, err := classResultScope(c)
	if err != nil {
		return utils.ErrorResponse(c, 403, "Akses koreksi esai tidak tersedia.")
	}
	ctx := c.UserContext()
	identity, err := service.EssayGradingIdentity(ctx, db.DB, int64(tenant))
	if err != nil {
		return essayUpdateError(c, err)
	}
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return essayUpdateError(c, err)
	}
	defer tx.Rollback()
	var question string
	var result int64
	var canGrade bool
	args := append([]any{tenant, req.DetailID}, scopeArgs...)
	err = tx.QueryRowContext(ctx, `SELECT d.question_id,ht.id,(`+essayGradingAuthority+`)
 FROM hasil_tes_detail d JOIN hasil_tes ht ON ht.id=d.hasil_tes_id
 JOIN peserta p ON p.id=ht.peserta_id AND p.tenant_id=ht.tenant_id
 LEFT JOIN exam_session es ON es.id=ht.exam_session_id AND es.tenant_id=ht.tenant_id
 WHERE ht.tenant_id=? AND ht.status='submitted' AND d.id=? AND d.question_type='essayQuestion'`+scope, args...).Scan(&question, &result, &canGrade)
	if err != nil {
		return essayUpdateError(c, err)
	}
	if !canGrade {
		return utils.ErrorResponse(c, 409, "Koreksi harus dilakukan di server yang memegang hasil ujian ini.")
	}
	var name string
	if role == "teacher" {
		err = tx.QueryRowContext(ctx, `SELECT name FROM teacher_account WHERE id=? AND tenant_id=? AND active=1 AND deleted_at IS NULL`, actor, tenant).Scan(&name)
	} else {
		err = tx.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(trim(full_name),''),username) FROM users
   WHERE id=? AND tenant_id=? AND role=? AND is_active=1 AND deleted_at IS NULL`, actor, tenant, role).Scan(&name)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 403, "Akun pengoreksi sudah tidak aktif.")
	}
	if err != nil {
		return essayUpdateError(c, err)
	}
	event := service.EssayGradeEvent{QuestionID: question, Version: *req.Version + 1, Points: *req.AwardedPoints,
		Reason: strings.TrimSpace(req.Reason), ActorRole: role, ActorRef: role + ":" + strconv.Itoa(actor), ActorName: strings.TrimSpace(name),
		ActorInstance: identity, At: time.Now().UTC().Format(time.RFC3339Nano)}
	score, err := service.AppendEssayGrade(ctx, tx, int64(tenant), result, req.DetailID, event)
	if err != nil {
		return essayUpdateError(c, err)
	}
	var pending int
	var max float64
	var points, total sql.NullFloat64
	var awaiting, ability bool
	err = tx.QueryRowContext(ctx, `SELECT ht.skor,ht.skor_maks,`+awaitingCorrection+`,`+abilityResult+`,d.max_points,(SELECT count(*) FROM essay_grade_current v WHERE v.result_id=d.hasil_tes_id AND v.grading_state='pending')
 FROM hasil_tes_detail d JOIN hasil_tes ht ON ht.id=d.hasil_tes_id WHERE d.id=?`, req.DetailID).Scan(&points, &total, &awaiting, &ability, &max, &pending)
	if err != nil {
		return essayUpdateError(c, err)
	}
	if err := tx.Commit(); err != nil {
		return essayUpdateError(c, err)
	}
	nilai := finalScore(points, total, awaiting)
	if ability { // it has no score
		nilai = nil
	}
	return utils.SuccessResponse(c, fiber.Map{"hasil_tes_id": result, "new_total_skor": score, "nilai": nilai, "status": service.EssayGradeStatus(event.Points, max),
		"grading_state": "graded", "grade_version": event.Version, "pending_essay_count": pending, "last_grade": event}, "Koreksi esai disimpan.")
}

func essayUpdateError(c *fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return utils.ErrorResponse(c, 404, "Jawaban esai tidak ditemukan.")
	case errors.Is(err, service.ErrEssayGradeReason):
		return utils.ErrorResponse(c, 400, "Isi alasan perubahan nilai.")
	case errors.Is(err, service.ErrEssayGradeInvalid):
		return utils.ErrorResponse(c, 400, "Nilai melebihi batas atau data koreksi tidak valid.")
	case errors.Is(err, service.ErrEssayGradeConflict) || strings.Contains(err.Error(), "SQLITE_BUSY"):
		return utils.ErrorResponse(c, 409, "Nilai berubah. Muat ulang sebelum menyimpan kembali.")
	default:
		return utils.ErrorResponse(c, 500, "Koreksi esai belum tersimpan. Coba lagi.")
	}
}
