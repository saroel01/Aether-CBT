package handlers

import (
	"database/sql"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/saroel01/aether-cbt/internal/db"
)

// awaitingCorrection tells whether an essay that can still change the score of result ht
// has not been corrected. An essay worth no points never holds a score back.
const awaitingCorrection = `EXISTS(SELECT 1 FROM essay_grade_current v JOIN hasil_tes_detail vd ON vd.id=v.detail_id
	WHERE v.result_id=ht.id AND v.grading_state='pending' AND COALESCE(vd.max_points,0)>0)`

const awaitingCorrectionLabel = "Menunggu koreksi"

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
	noID, nama, kelas, ruang, session, mapel, status, createdAt, scoreSource string
	skor, skorMaks                                                           sql.NullFloat64
	kkm                                                                      float64
	awaiting                                                                 bool
}

const recapQuery = `
	SELECT p.no_id, p.nama_peserta, COALESCE(k.nama_kelas, '—'), COALESCE(r.nama_ruang, '—'),
	       COALESCE(es.nama, '—'), COALESCE(m.nama_mapel, '—'),
	       ht.skor, ht.skor_maks, COALESCE(ht.status, ''), COALESCE(ht.waktu_selesai, ht.created_at, ''), COALESCE(ht.score_source, 'client'),
	       COALESCE(e.kkm, 0), ` + awaitingCorrection + `,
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
	err := rows.Scan(&r.noID, &r.nama, &r.kelas, &r.ruang, &r.session, &r.mapel,
		&r.skor, &r.skorMaks, &r.status, &r.createdAt, &r.scoreSource, &r.kkm, &r.awaiting, &timezone)
	r.createdAt = schoolClock(r.createdAt, timezone)
	return err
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

func (r *recapRow) score() *float64 { return finalScore(r.skor, r.skorMaks, r.awaiting) }

// scoreCell is the score for a text cell. A provisional number is never written, because
// recaps are copied into official gradebooks.
func (r *recapRow) scoreCell() string {
	if s := r.score(); s != nil {
		return scoreText(*s)
	}
	if r.awaiting {
		return awaitingCorrectionLabel
	}
	return "—"
}

// csvScore uses a decimal point, which every program reads as a number in a CSV file.
func (r *recapRow) csvScore() string { return strings.Replace(r.scoreCell(), ",", ".", 1) }

func (r *recapRow) kkmCell() string {
	if r.kkm <= 0 {
		return "—"
	}
	return strings.Replace(strconv.FormatFloat(r.kkm, 'f', -1, 64), ".", ",", 1)
}

func (r *recapRow) statusLabel() string { return resultStatusLabel(r.status, r.awaiting) }

// points keeps the raw points for checking a score by hand.
func (r *recapRow) points() string {
	if !r.skor.Valid || !r.skorMaks.Valid || r.awaiting {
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
