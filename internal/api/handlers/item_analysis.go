package handlers

import (
	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
)

// itemStat is one question's aggregate within a soal package (M9).
type itemStat struct {
	SoalPackageID int
	PackageNama   string
	MapelID       int
	QuestionID    string
	QuestionText  string
	QuestionType  string
	CorrectCount  int
	TotalCount    int
}

// queryItemStats aggregates hasil_tes_detail per soal package, so the same question_id in
// two different packages is never merged (M9). Attempts with no recorded
// package are grouped by subject, not joined to a mutable exam definition.
func queryItemStats(c *fiber.Ctx, tenantID int) ([]itemStat, error) {
	scope, scopeArgs, err := resultScope(c)
	if err != nil {
		return nil, err
	}
	query := `
		SELECT COALESCE(sp.id, 0) AS pkg_id,
		       COALESCE(MAX(sp.nama), '') AS pkg_nama,
		       CASE WHEN sp.id IS NULL THEN COALESCE(h.mapel_id, 0) ELSE 0 END AS grp_mapel,
		       hd.question_id, hd.question_text, hd.question_type,
		       SUM(CASE WHEN hd.status = 'correct' THEN 1 ELSE 0 END) AS correct_count,
		       COUNT(hd.id) AS total_attempts
		FROM hasil_tes_detail hd
		JOIN hasil_tes h ON hd.hasil_tes_id = h.id
		JOIN peserta p ON h.peserta_id = p.id AND p.tenant_id=h.tenant_id
		LEFT JOIN soal_package sp ON sp.id = h.analysis_package_id AND sp.tenant_id=h.tenant_id
		WHERE h.tenant_id = ? AND h.status='submitted'` + scope
	args := append([]any{tenantID}, scopeArgs...)
	if v := c.QueryInt("mapel_id", 0); v > 0 {
		query += " AND h.mapel_id = ?"
		args = append(args, v)
	}
	if v := c.QueryInt("package_id", 0); v > 0 {
		query += " AND sp.id = ?"
		args = append(args, v)
	}
	if v := c.QueryInt("session_id", 0); v > 0 {
		query += " AND h.exam_session_id = ?"
		args = append(args, v)
	}
	query += ` GROUP BY pkg_id, grp_mapel, hd.question_id, hd.question_text, hd.question_type
		ORDER BY pkg_id, grp_mapel, hd.question_id`

	rows, err := db.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []itemStat
	for rows.Next() {
		var s itemStat
		if err := rows.Scan(&s.SoalPackageID, &s.PackageNama, &s.MapelID, &s.QuestionID, &s.QuestionText,
			&s.QuestionType, &s.CorrectCount, &s.TotalCount); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// GetItemAnalysis reports per question what was answered and how difficult it turned out.
func GetItemAnalysis(c *fiber.Ctx) error {
	return getResponseAnalysis(c, c.Locals("tenant_id").(int))
}
