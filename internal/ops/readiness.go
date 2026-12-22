package ops

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/saroel01/aether-cbt/internal/db"
)

// ActiveSessionToken represents a live or scheduled exam session ready for proctors to share.
type ActiveSessionToken struct {
	SessionID   int    `json:"sessionId"`
	SessionName string `json:"sessionName"`
	ExamName    string `json:"examName"`
	SubjectName string `json:"subjectName"`
	Token       string `json:"token"`
	Status      string `json:"status"`
	StartTime   string `json:"startTime"`
	EndTime     string `json:"endTime"`
	HasPackage  bool   `json:"hasPackage"`
	ClassCount  int    `json:"classCount"`
}

// ExamReadiness summarizes real database counts and active session tokens so the
// desktop control panel can guide the proctor accurately through exam preparation.
type ExamReadiness struct {
	DatabaseExists         bool                 `json:"databaseExists"`
	AdminCount             int                  `json:"adminCount"`
	StudentCount           int                  `json:"studentCount"`
	ClassCount             int                  `json:"classCount"`
	RoomCount              int                  `json:"roomCount"`
	SubjectCount           int                  `json:"subjectCount"`
	SoalPackageCount       int                  `json:"soalPackageCount"`
	ExamCount              int                  `json:"examCount"`
	ScheduledCount         int                  `json:"scheduledCount"`
	ActiveCount            int                  `json:"activeCount"`
	SessionsMissingPackage int                  `json:"sessionsMissingPackage"`
	SessionsMissingClasses int                  `json:"sessionsMissingClasses"`
	ReadyActiveCount       int                  `json:"readyActiveCount"`
	BlockingReasons        []string             `json:"blockingReasons"`
	Sessions               []ActiveSessionToken `json:"sessions"`
}

// CheckExamReadiness inspects dbPath and returns real operational counts from SQLite.
func CheckExamReadiness(dbPath string) (*ExamReadiness, error) {
	res := &ExamReadiness{
		BlockingReasons: []string{},
		Sessions:        []ActiveSessionToken{},
	}
	if strings.TrimSpace(dbPath) == "" {
		return res, errors.New("database path is required")
	}
	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		return res, nil
	} else if err != nil {
		return res, fmt.Errorf("stat database %q: %w", dbPath, err)
	}
	res.DatabaseExists = true

	conn, err := sql.Open("sqlite", db.DSN(dbPath))
	if err != nil {
		return res, fmt.Errorf("open database: %w", err)
	}
	defer conn.Close()

	res.AdminCount = safeCountQuery(conn, `SELECT COUNT(*) FROM users WHERE role IN ('admin', 'superadmin') AND is_active = 1 AND deleted_at IS NULL`)
	res.StudentCount = safeCountQuery(conn, `SELECT COUNT(*) FROM peserta WHERE deleted_at IS NULL`)
	res.ClassCount = safeCountQuery(conn, `SELECT COUNT(*) FROM kelas WHERE deleted_at IS NULL`)
	res.RoomCount = safeCountQuery(conn, `SELECT COUNT(*) FROM ruang WHERE deleted_at IS NULL`)
	res.SubjectCount = safeCountQuery(conn, `SELECT COUNT(*) FROM mapel WHERE deleted_at IS NULL`)
	res.SoalPackageCount = safeCountQuery(conn, `SELECT COUNT(*) FROM soal_package WHERE deleted_at IS NULL`)
	res.ExamCount = safeCountQuery(conn, `SELECT COUNT(*) FROM exam WHERE deleted_at IS NULL`)
	res.ScheduledCount = safeCountQuery(conn, `SELECT COUNT(*) FROM exam_session WHERE status = 'terjadwal' AND deleted_at IS NULL`)
	res.ActiveCount = safeCountQuery(conn, `SELECT COUNT(*) FROM exam_session WHERE status = 'aktif' AND deleted_at IS NULL`)

	rows, err := conn.Query(`
		SELECT
			es.id,
			COALESCE(es.nama, 'Jadwal ujian'),
			COALESCE(e.nama, ''),
			COALESCE(m.nama_mapel, ''),
			COALESCE(es.token, ''),
			COALESCE(es.status, ''),
			COALESCE(CAST(es.waktu_mulai AS TEXT), ''),
			COALESCE(CAST(es.waktu_selesai AS TEXT), ''),
			CASE WHEN sp.id IS NOT NULL THEN 1 ELSE 0 END AS has_package,
			CASE WHEN es.susulan_id IS NULL THEN
			(SELECT COUNT(*) FROM exam_session_kelas esk
			 JOIN kelas k ON k.id = esk.kelas_id AND k.tenant_id = es.tenant_id AND k.deleted_at IS NULL
			 WHERE esk.session_id = es.id)
			ELSE
			(SELECT COUNT(DISTINCT p.kelas_id) FROM exam_session_peserta sp
			 JOIN peserta p ON p.id = sp.peserta_id AND p.deleted_at IS NULL
			 WHERE sp.session_id = es.id)
			END AS class_count,
			COALESCE(es.susulan_id, 0)
		FROM exam_session es
		LEFT JOIN exam e ON e.id = es.exam_id AND e.tenant_id = es.tenant_id AND e.deleted_at IS NULL
		LEFT JOIN soal_package sp ON sp.id = e.soal_package_id AND sp.tenant_id = es.tenant_id AND sp.deleted_at IS NULL
		LEFT JOIN mapel m ON m.id = e.mapel_id AND m.tenant_id = es.tenant_id AND m.deleted_at IS NULL
		WHERE es.deleted_at IS NULL
		  AND es.status IN ('aktif', 'terjadwal')
		ORDER BY
			CASE WHEN es.status = 'aktif' THEN 0 ELSE 1 END,
			es.waktu_mulai ASC, es.id ASC
	`)
	if err != nil {
		// Unmigrated or partial schema: return counts collected so far cleanly.
		reason := strings.ToLower(err.Error())
		if strings.Contains(reason, "no such table") || strings.Contains(reason, "no such column") {
			return res, nil
		}
		return res, fmt.Errorf("query exam sessions: %w", err)
	}
	defer rows.Close()

	listedMakeup := map[int]bool{}
	for rows.Next() {
		var tok ActiveSessionToken
		var hasPkgInt, makeup int
		if scanErr := rows.Scan(
			&tok.SessionID,
			&tok.SessionName,
			&tok.ExamName,
			&tok.SubjectName,
			&tok.Token,
			&tok.Status,
			&tok.StartTime,
			&tok.EndTime,
			&hasPkgInt,
			&tok.ClassCount,
			&makeup,
		); scanErr != nil {
			return res, fmt.Errorf("scan exam session token: %w", scanErr)
		}
		tok.HasPackage = hasPkgInt != 0
		label := strings.TrimSpace(tok.ExamName)
		if label == "" {
			label = strings.TrimSpace(tok.SubjectName)
		}
		if label == "" {
			label = strings.TrimSpace(tok.SessionName)
		}
		if !tok.HasPackage {
			res.SessionsMissingPackage++
			res.BlockingReasons = append(res.BlockingReasons, fmt.Sprintf("Jadwal %s belum punya soal", label))
		}
		if tok.ClassCount == 0 {
			res.SessionsMissingClasses++
			res.BlockingReasons = append(res.BlockingReasons, fmt.Sprintf("Jadwal %s belum punya kelas", label))
		}
		if tok.Status == "aktif" && tok.HasPackage && tok.ClassCount > 0 {
			res.ReadyActiveCount++
		}
		if makeup > 0 {
			// The subjects of a makeup sitting share one token, so the sitting is listed once,
			// under whichever subject is still open.
			if listedMakeup[makeup] {
				continue
			}
			listedMakeup[makeup] = true
			tok.ExamName, tok.SubjectName = "Ujian susulan", ""
		}
		res.Sessions = append(res.Sessions, tok)
	}
	if err := rows.Err(); err != nil {
		return res, fmt.Errorf("iterate exam sessions: %w", err)
	}

	if res.ClassCount == 0 || res.RoomCount == 0 {
		res.BlockingReasons = append(res.BlockingReasons, "Kelas dan ruang belum diisi")
	}
	if res.StudentCount == 0 {
		res.BlockingReasons = append(res.BlockingReasons, "Siswa belum dimasukkan")
	}
	if res.SoalPackageCount == 0 {
		res.BlockingReasons = append(res.BlockingReasons, "Soal belum diunggah")
	}
	if res.ExamCount == 0 {
		res.BlockingReasons = append(res.BlockingReasons, "Ujian belum dibuat")
	}
	if res.ActiveCount == 0 && res.ScheduledCount == 0 {
		res.BlockingReasons = append(res.BlockingReasons, "Belum ada jadwal ujian")
	}

	return res, nil
}

func safeCountQuery(conn *sql.DB, query string) int {
	var n int
	if err := conn.QueryRow(query).Scan(&n); err != nil {
		return 0
	}
	return n
}
