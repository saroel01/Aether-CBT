package handlers

import (
	"context"
	"database/sql"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/models"
)

// awaitingCorrection tells whether an essay that can still change the score of result ht
// has not been corrected. An essay worth no points never holds a score back.
const awaitingCorrection = `EXISTS(SELECT 1 FROM essay_grade_current v JOIN hasil_tes_detail vd ON vd.id=v.detail_id
	WHERE v.result_id=ht.id AND v.grading_state='pending' AND COALESCE(vd.max_points,0)>0)`

const awaitingCorrectionLabel = "Menunggu koreksi"

// essayColumns selects what essayShare holds for result ht.
const essayColumns = `(SELECT count(*) FROM essay_grade_current v JOIN hasil_tes_detail vd ON vd.id=v.detail_id
	WHERE v.result_id=ht.id AND v.grading_state='pending' AND COALESCE(vd.max_points,0)>0),
	COALESCE((SELECT sum(ed.awarded_points) FROM hasil_tes_detail ed WHERE ed.hasil_tes_id=ht.id AND ed.question_type='essayQuestion'),0),
	COALESCE((SELECT sum(ed.max_points) FROM hasil_tes_detail ed WHERE ed.hasil_tes_id=ht.id AND ed.question_type='essayQuestion'),0)`

// essayShare is the part of a result that comes from essays. Pending counts the essays that
// can still change the score.
type essayShare struct {
	pending     int
	points, max float64
}

func (e *essayShare) columns() []any { return []any{&e.pending, &e.points, &e.max} }

// provisionalScore is the score out of 100 on the questions other than essays. It exists only
// while an essay waits for correction, and never when every question is an essay. It is no
// final score: no verdict may be based on it, and it must always be labelled.
func provisionalScore(points, max sql.NullFloat64, e essayShare) *float64 {
	if e.pending == 0 {
		return nil
	}
	points.Float64 -= e.points
	max.Float64 -= e.max
	if max.Float64 < 1e-9 {
		return nil
	}
	return finalScore(points, max, false)
}

// finalScore is the only place where points become a score out of 100, rounded to one
// decimal. It is nil while the score is not final or cannot be computed.
func finalScore(points, max sql.NullFloat64, awaiting bool) *float64 {
	if awaiting || !points.Valid || !max.Valid || max.Float64 <= 0 {
		return nil
	}
	// The tiny addition keeps exact halves such as 58.35 from falling below the half.
	score := math.Round(points.Float64/max.Float64*1000+1e-9) / 10
	score = math.Min(100, math.Max(0, score))
	return &score
}

// passed compares the rounded score, so that the verdict always agrees with the number
// people see. It is nil without a final score or without a passing grade.
func passed(score *float64, kkm float64) *bool {
	if score == nil || kkm <= 0 {
		return nil
	}
	ok := *score >= kkm
	return &ok
}

func passedLabel(p *bool) string {
	switch {
	case p == nil:
		return "—"
	case *p:
		return "Tuntas"
	default:
		return "Belum tuntas"
	}
}

// scoreText writes a score the Indonesian way: 58,3.
func scoreText(score float64) string {
	return strings.Replace(strconv.FormatFloat(score, 'f', 1, 64), ".", ",", 1)
}

func resultStatusLabel(status string, awaiting bool) string {
	switch {
	case awaiting:
		return awaitingCorrectionLabel
	case status == "submitted":
		return "Terkirim"
	case status == "graded":
		return "Dinilai"
	default:
		return status
	}
}

// recapRow is one line of the score recap, the same in every file format.
type recapRow struct {
	noID, nama, kelas, ruang, jenis, exam, session, mapel, status, createdAt, scoreSource string
	skor, skorMaks                                                                        sql.NullFloat64
	kkm                                                                                   float64
	essays                                                                                essayShare
	id                                                                                    int
	ability                                                                               *abilityView // set for a test of ability, which has no score
}

// kindLabel names the kind of exam for teachers. A result without a session predates the kinds.
func (r *recapRow) kindLabel() string {
	switch r.jenis {
	case models.ExamKindQuiz:
		return "Ulangan harian"
	case models.ExamKindTryout:
		return "Tryout"
	case models.ExamKindSemester:
		return "Ujian semester"
	case kindPractice:
		return "Latihan"
	case kindAbility:
		return "Tes kemampuan"
	}
	return "—"
}

func (r *recapRow) awaiting() bool { return r.essays.pending > 0 }

var recapQuery = `
	SELECT ht.id, p.no_id, p.nama_peserta, COALESCE(k.nama_kelas, '—'), COALESCE(r.nama_ruang, '—'),
	       ` + examKind("ht") + `, COALESCE(NULLIF(TRIM(e.nama), ''), m.nama_mapel, '—'), COALESCE(es.nama, '—'), COALESCE(m.nama_mapel, '—'),
	       ht.skor, ht.skor_maks, COALESCE(ht.status, ''), COALESCE(ht.waktu_selesai, ht.created_at, ''), COALESCE(ht.score_source, 'client'),
	       COALESCE(e.kkm, 0), ` + essayColumns + `,
	       COALESCE((SELECT timezone FROM school_profiles WHERE tenant_id = ht.tenant_id), '')
	FROM hasil_tes ht
	JOIN peserta p ON ht.peserta_id = p.id AND p.tenant_id = ht.tenant_id
	LEFT JOIN kelas k ON ht.analysis_class_id = k.id AND k.tenant_id = ht.tenant_id
	LEFT JOIN ruang r ON ht.analysis_room_id = r.id AND r.tenant_id = ht.tenant_id
	LEFT JOIN exam_session es ON ht.exam_session_id = es.id AND es.tenant_id = ht.tenant_id
	LEFT JOIN exam e ON es.exam_id = e.id AND e.tenant_id = ht.tenant_id
	LEFT JOIN mapel m ON ht.mapel_id = m.id AND m.tenant_id = ht.tenant_id
	WHERE ht.tenant_id = ?`

func (r *recapRow) scan(rows *sql.Rows) error {
	var timezone string
	err := rows.Scan(append(append([]any{&r.id, &r.noID, &r.nama, &r.kelas, &r.ruang, &r.jenis, &r.exam, &r.session, &r.mapel,
		&r.skor, &r.skorMaks, &r.status, &r.createdAt, &r.scoreSource, &r.kkm}, r.essays.columns()...), &timezone)...)
	r.createdAt = schoolClock(r.createdAt, timezone)
	if r.jenis == kindAbility {
		r.ability, r.kkm = unreadAbility, 0
	}
	return err
}

// fillAbilities works out the results of the tests of ability among the records.
func fillAbilities(ctx context.Context, records []recapRow) error {
	ids := []int{}
	for i := range records {
		if records[i].ability != nil {
			ids = append(ids, records[i].id)
		}
	}
	views, err := readAbilities(ctx, db.DB, ids)
	if err != nil {
		return err
	}
	for i := range records {
		if v := views[records[i].id]; v != nil {
			records[i].ability = v
		}
	}
	return nil
}

// schoolClock writes a stored UTC time as the school's own clock, for people to read.
func schoolClock(stored, timezone string) string {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999 -0700 MST", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, stored); err == nil {
			loc, _, zone := schoolLocation(timezone)
			return t.In(loc).Format("2006-01-02 15:04 ") + zone
		}
	}
	return stored
}

// longClock writes what schoolClock gave with the month in words, as on the other prints.
func longClock(at string) string {
	const short = "2006-01-02 15:04"
	if len(at) < len(short) {
		return at
	}
	t, err := time.Parse(short, at[:len(short)])
	if err != nil {
		return at
	}
	return schoolDate(t) + t.Format(", 15.04") + at[len(short):]
}

func (r *recapRow) score() *float64 {
	if r.ability != nil {
		return nil
	}
	return finalScore(r.skor, r.skorMaks, r.awaiting())
}

// scoreCell is the score for a text cell. A provisional score always says so in the same cell,
// because recaps are copied into official gradebooks. As text it also stays out of averages.
func (r *recapRow) scoreCell() string {
	if r.ability != nil {
		return r.ability.Title
	}
	if s := r.score(); s != nil {
		return scoreText(*s)
	}
	if s := provisionalScore(r.skor, r.skorMaks, r.essays); s != nil {
		return scoreText(*s) + " (sementara)"
	}
	if r.awaiting() {
		return awaitingCorrectionLabel
	}
	return "—"
}

// csvScore uses a decimal point, which every program reads as a number in a CSV file.
func (r *recapRow) csvScore() string {
	if r.ability != nil {
		return SanitizeFormulaField(r.scoreCell())
	}
	return strings.Replace(r.scoreCell(), ",", ".", 1)
}

func (r *recapRow) kkmCell() string {
	if r.kkm <= 0 {
		return "—"
	}
	return strings.Replace(strconv.FormatFloat(r.kkm, 'f', -1, 64), ".", ",", 1)
}

func (r *recapRow) statusLabel() string { return resultStatusLabel(r.status, r.awaiting()) }

// points keeps the raw points for checking a score by hand.
func (r *recapRow) points() string {
	if r.ability != nil || !r.skor.Valid || !r.skorMaks.Valid || r.awaiting() {
		return "—"
	}
	number := func(v float64) string {
		return strings.Replace(strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64), ".", ",", 1)
	}
	return number(r.skor.Float64) + " dari " + number(r.skorMaks.Float64)
}

// printedAt is the time of printing on the school's own clock.
func printedAt(tenantID int) string {
	var timezone string
	_ = db.DB.QueryRow(`SELECT COALESCE(timezone, '') FROM school_profiles WHERE tenant_id = ?`, tenantID).Scan(&timezone)
	loc, _, zone := schoolLocation(timezone)
	now := time.Now().In(loc)
	return schoolDate(now) + now.Format(", 15.04 ") + zone
}
