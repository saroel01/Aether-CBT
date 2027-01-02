package service

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/saroel01/aether-cbt/internal/handoff"
	"github.com/saroel01/aether-cbt/internal/submission"
)

var ErrEssayGradeInvalid = errors.New("invalid essay correction")
var ErrEssayGradeConflict = errors.New("essay correction version mismatch")
var ErrEssayGradeReason = errors.New("correction reason required")

type EssayGradeEvent struct {
	QuestionID    string  `json:"question_id"`
	Version       int64   `json:"version"`
	Points        float64 `json:"points"`
	Reason        string  `json:"reason"`
	ActorRole     string  `json:"actor_role"`
	ActorRef      string  `json:"actor_ref"`
	ActorName     string  `json:"actor_name"`
	ActorInstance string  `json:"actor_instance"`
	At            string  `json:"at"`
}
type EssayGradeBaseline struct {
	Points    float64
	Status    string
	MaxPoints float64
}
type EssayGradeEvidence struct {
	AutomaticScore *float64
	Baselines      map[string]EssayGradeBaseline
	Corrections    []EssayGradeEvent
}

func EssayGradeStatus(points, max float64) string {
	switch {
	case points == 0:
		return "incorrect"
	case points == max:
		return "correct"
	default:
		return "partial"
	}
}

func validEssayLine(s string, max int, required bool) bool {
	return (!required || strings.TrimSpace(s) != "") && utf8.ValidString(s) && utf8.RuneCountInString(s) <= max && strings.IndexFunc(s, unicode.IsControl) == -1
}

func validEssayEvent(e EssayGradeEvent) bool {
	switch e.ActorRole {
	case "admin", "superadmin", "teacher":
	default:
		return false
	}
	idText, ok := strings.CutPrefix(e.ActorRef, e.ActorRole+":")
	actorID, err := strconv.ParseUint(idText, 10, 63)
	if !ok || err != nil || actorID == 0 || idText != strconv.FormatUint(actorID, 10) {
		return false
	}
	t, err := time.Parse(time.RFC3339Nano, e.At)
	if err != nil || e.At != t.UTC().Format(time.RFC3339Nano) || t.Year() < 1900 {
		return false
	}
	if raw, err := hex.DecodeString(e.ActorInstance); err != nil || len(raw) != 32 || e.ActorInstance != strings.ToLower(e.ActorInstance) {
		return false
	}
	return e.Version > 0 && !math.IsNaN(e.Points) && !math.IsInf(e.Points, 0) && e.Points >= 0 &&
		validEssayLine(e.QuestionID, 500, true) && validEssayLine(e.ActorName, 160, true) && validEssayLine(e.Reason, 500, false)
}

// EssayGradingIdentity deliberately shares the server identity pinned for
// offline results. No private key or password appears in grading evidence.
func EssayGradingIdentity(ctx context.Context, d *sql.DB, tenant int64) (string, error) {
	secret, _, err := HandoffKeys(ctx, d, tenant, "")
	if err != nil {
		return "", err
	}
	pub, err := handoff.PublicKey(secret)
	if err != nil {
		return "", err
	}
	return handoff.Fingerprint(pub)
}

func ReadEssayGradeEvidence(ctx context.Context, tx *sql.Tx, tenantID, resultID int64) (EssayGradeEvidence, error) {
	var evidence EssayGradeEvidence
	var automatic, current float64
	err := tx.QueryRowContext(ctx, `SELECT b.automatic_score,h.skor FROM essay_grade_result_baseline b
 JOIN hasil_tes h ON h.id=b.result_id AND h.tenant_id=b.tenant_id
 WHERE b.tenant_id=? AND b.result_id=?`, tenantID, resultID).Scan(&automatic, &current)
	if errors.Is(err, sql.ErrNoRows) {
		return evidence, nil
	}
	if err != nil {
		return evidence, err
	}
	evidence.AutomaticScore = &automatic
	evidence.Baselines = map[string]EssayGradeBaseline{}
	rows, err := tx.QueryContext(ctx, `SELECT b.question_id,b.points,b.max_points,b.status,
  d.id,d.question_id,d.question_type,d.awarded_points,d.max_points,d.status,
  g.version,g.points,g.reason,g.actor_role,g.actor_ref,g.actor_name,g.actor_instance,g.at
 FROM essay_grade_baseline b LEFT JOIN hasil_tes_detail d ON d.id=b.detail_id AND d.hasil_tes_id=b.result_id
 LEFT JOIN essay_grade_revision g ON g.detail_id=b.detail_id
 WHERE b.result_id=? ORDER BY b.question_id COLLATE BINARY,g.version`, resultID)
	if err != nil {
		return evidence, err
	}
	defer rows.Close()
	last := EssayGradeEvent{}
	delta := 0.0
	var previousBase EssayGradeBaseline
	var previousPoints float64
	var previousStatus string
	flush := func() bool {
		if last.Version == 0 {
			return true
		}
		delta += last.Points - previousBase.Points
		return last.Points == previousPoints && EssayGradeStatus(last.Points, previousBase.MaxPoints) == previousStatus
	}
	for rows.Next() {
		var e EssayGradeEvent
		var b EssayGradeBaseline
		var detailID int64
		var currentQ, currentKind, status string
		var points, max float64
		err = rows.Scan(&e.QuestionID, &b.Points, &b.MaxPoints, &b.Status,
			&detailID, &currentQ, &currentKind, &points, &max, &status, &e.Version, &e.Points, &e.Reason, &e.ActorRole, &e.ActorRef, &e.ActorName, &e.ActorInstance, &e.At)
		if err != nil {
			return evidence, err
		}
		if currentQ != e.QuestionID || currentKind != "essayQuestion" || max != b.MaxPoints || e.Points > b.MaxPoints || !validEssayEvent(e) {
			return evidence, ErrEssayGradeInvalid
		}
		if e.QuestionID != last.QuestionID {
			if !flush() || e.Version != 1 {
				return evidence, ErrEssayGradeConflict
			}
			evidence.Baselines[e.QuestionID] = b
			previousBase, previousPoints, previousStatus = b, points, status
		} else if e.Version != last.Version+1 || strings.TrimSpace(e.Reason) == "" {
			return evidence, ErrEssayGradeConflict
		}
		last = e
		evidence.Corrections = append(evidence.Corrections, e)
	}
	if err := rows.Err(); err != nil {
		return evidence, err
	}
	if last.Version == 0 || !flush() {
		return evidence, ErrEssayGradeConflict
	}
	expected, err := withItemCorrections(ctx, tx, resultID, automatic, automatic+delta)
	if err != nil {
		return evidence, err
	}
	if !essayScoreEqual(expected, current) {
		return evidence, ErrEssayGradeConflict
	}
	return evidence, nil
}

// withItemCorrections adds corrections of automatically graded questions, which are kept
// apart from the essay baseline. A start below zero never shows in the score.
func withItemCorrections(ctx context.Context, tx *sql.Tx, resultID int64, automatic, score float64) (float64, error) {
	points, err := submission.ItemCorrectionPoints(ctx, tx, resultID)
	if err != nil || (points == 0 && automatic >= 0) {
		return score, err
	}
	var max float64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(skor_maks,0) FROM hasil_tes WHERE id=?`, resultID).Scan(&max); err != nil {
		return 0, err
	}
	return submission.ClampScore(score+points, max), nil
}

func essayScoreEqual(a, b float64) bool {
	return !math.IsNaN(a) && !math.IsNaN(b) && !math.IsInf(a, 0) && !math.IsInf(b, 0) &&
		math.Abs(a-b) <= 1e-9*math.Max(1, math.Max(math.Abs(a), math.Abs(b)))
}

// AppendEssayGrade runs inside the caller's write transaction. Authorization
// and authority are checked by the local handler or signed import workflow.
func AppendEssayGrade(ctx context.Context, tx *sql.Tx, tenant, result, detail int64, e EssayGradeEvent) (float64, error) {
	var q, oldStatus, state string
	var oldPoints, max, score, examMax float64
	var version int64
	err := tx.QueryRowContext(ctx, `SELECT d.question_id,COALESCE(d.status,''),v.grading_state,
 COALESCE(d.awarded_points,0),COALESCE(d.max_points,0),COALESCE(h.skor,0),COALESCE(h.skor_maks,0),v.grade_version
 FROM hasil_tes_detail d JOIN essay_grade_current v ON v.detail_id=d.id
 JOIN hasil_tes h ON h.id=d.hasil_tes_id AND h.tenant_id=?
 WHERE h.id=? AND d.id=? AND h.status='submitted'`, tenant, result, detail).
		Scan(&q, &oldStatus, &state, &oldPoints, &max, &score, &examMax, &version)
	if err != nil {
		return 0, err
	}
	if !validEssayEvent(e) || q != e.QuestionID || e.Points > max || max <= 0 || !essayScoreEqual(score, score) {
		return 0, ErrEssayGradeInvalid
	}
	if e.Version != version+1 {
		return 0, ErrEssayGradeConflict
	}
	if (version > 0 || state == "blank") && strings.TrimSpace(e.Reason) == "" {
		return 0, ErrEssayGradeReason
	}
	automatic, err := submission.AutomaticTotal(ctx, tx, result, score)
	if err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO essay_grade_result_baseline(result_id,tenant_id,automatic_score)
 VALUES(?1,?2,COALESCE((SELECT base_score FROM item_correction_result WHERE result_id=?1),?3)) ON CONFLICT(result_id) DO NOTHING`, result, tenant, automatic); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO essay_grade_baseline(detail_id,result_id,question_id,points,max_points,status)
 VALUES(?,?,?,?,?,?) ON CONFLICT(detail_id) DO NOTHING`, detail, result, q, oldPoints, max, oldStatus); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO essay_grade_revision(detail_id,version,points,reason,actor_role,actor_ref,actor_name,actor_instance,at)
 VALUES(?,?,?,?,?,?,?,?,?)`, detail, e.Version, e.Points, e.Reason, e.ActorRole, e.ActorRef, e.ActorName, e.ActorInstance, e.At); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE hasil_tes_detail SET awarded_points=?,status=? WHERE id=?`, e.Points, EssayGradeStatus(e.Points, max), detail); err != nil {
		return 0, err
	}
	// Aggregate deltas against the original package score. Unrelated automatic
	// items and any pre-existing legacy scoring policy are unchanged.
	err = tx.QueryRowContext(ctx, `SELECT b.automatic_score,b.automatic_score+COALESCE((SELECT sum(d.awarded_points-a.points)
 FROM essay_grade_baseline a JOIN hasil_tes_detail d ON d.id=a.detail_id AND d.hasil_tes_id=a.result_id
 WHERE a.result_id=b.result_id),0) FROM essay_grade_result_baseline b WHERE b.result_id=? AND b.tenant_id=?`, result, tenant).Scan(&automatic, &score)
	if err != nil {
		return 0, err
	}
	if score, err = withItemCorrections(ctx, tx, result, automatic, score); err != nil {
		return 0, err
	}
	if !essayScoreEqual(score, score) || !essayScoreEqual(examMax, examMax) || examMax < 0 ||
		(score < 0 && !essayScoreEqual(score, 0)) || (score > examMax && !essayScoreEqual(score, examMax)) {
		return 0, ErrEssayGradeInvalid
	}
	// Bound only representational rounding noise, not genuine over-max scores.
	score = math.Min(examMax, math.Max(0, score))
	_, err = tx.ExecContext(ctx, `UPDATE hasil_tes SET skor=?,updated_at=CURRENT_TIMESTAMP WHERE id=? AND tenant_id=?`, score, result, tenant)
	return score, err
}

func ApplyImportedEssayGrades(ctx context.Context, tx *sql.Tx, tenantID, resultID int64, events []EssayGradeEvent, peerInstance string) error {
	// A replay must be handled by the enclosing authenticated transfer. No
	// partial merging or duplicate version can change a preexisting result.
	previous := ""
	for _, e := range events {
		if e.ActorInstance != peerInstance || e.QuestionID < previous {
			return ErrEssayGradeInvalid
		}
		var detail, n int64
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(min(d.id),0),count(*)
   FROM hasil_tes_detail d JOIN hasil_tes h ON h.id=d.hasil_tes_id AND h.tenant_id=?
   WHERE h.id=? AND d.question_type='essayQuestion' AND d.question_id=?`, tenantID, resultID, e.QuestionID).Scan(&detail, &n); err != nil {
			return err
		}
		if n != 1 {
			return ErrEssayGradeInvalid
		}
		if _, err := AppendEssayGrade(ctx, tx, tenantID, resultID, detail, e); err != nil {
			return err
		}
		previous = e.QuestionID
	}
	return nil
}
