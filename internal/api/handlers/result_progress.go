package handlers

import (
	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// ResultProgress tells how many students of one exam have handed in, so that an unfinished
// recap is not mistaken for a complete one. A teacher counts the classes they teach.
func ResultProgress(c *fiber.Ctx) error {
	tenant, _ := c.Locals("tenant_id").(int)
	role, _ := c.Locals("role").(string)
	session, class := c.QueryInt("session_id", 0), c.QueryInt("kelas_id", 0)
	if session <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Pilih ujian lebih dulu.")
	}
	mine, args := "", []any{session, session, tenant, class, class}
	// A student who changed class after handing in still counts where they sat the exam.
	switch role {
	case "admin", "superadmin":
	case "teacher":
		mine = ` AND EXISTS(SELECT 1 FROM exam_session es JOIN exam e ON e.id=es.exam_id
			JOIN teaching_package tp ON tp.package_id=e.soal_package_id AND tp.tenant_id=es.tenant_id
			JOIN teaching_package_class pc ON pc.package_id=tp.package_id AND pc.class_id=r.class
			WHERE es.id=? AND ` + sessionHeld + ` AND es.deleted_at IS NULL AND EXISTS(SELECT 1` + teachingAssignmentTables + `
			 WHERE a.tenant_id=tp.tenant_id AND a.teacher_id=? AND a.class_id=pc.class_id AND a.subject_id=tp.subject_id
			 AND a.academic_year=tp.academic_year AND a.semester=tp.semester AND a.revoked_at IS NULL))`
		args = append(args, session, c.Locals("user_id"))
	default:
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Unauthorized access")
	}
	var out struct {
		Submitted int `json:"submitted"`
		Expected  int `json:"expected"`
	}
	err := db.DB.QueryRowContext(c.UserContext(), `WITH roster AS (
		 SELECT DISTINCT p.id, h.id IS NOT NULL AS done, COALESCE(h.analysis_class_id, p.kelas_id) AS class
		 FROM exam_session s JOIN peserta p ON p.tenant_id=s.tenant_id AND p.deleted_at IS NULL
		 LEFT JOIN hasil_tes h ON h.tenant_id=s.tenant_id AND h.peserta_id=p.id AND h.exam_session_id=? AND h.status='submitted'
		 WHERE s.id=? AND s.tenant_id=? AND s.deleted_at IS NULL AND (h.id IS NOT NULL
		  OR EXISTS(SELECT 1 FROM exam_session_kelas sk WHERE sk.session_id=s.id AND sk.kelas_id=p.kelas_id
		   AND NOT EXISTS(SELECT 1 FROM exam_elective_out x WHERE x.session_id=s.id AND x.peserta_id=p.id))
		  OR EXISTS(SELECT 1 FROM exam_session_peserta sp WHERE sp.session_id=s.id AND sp.peserta_id=p.id)))
		SELECT COALESCE(SUM(r.done),0), COUNT(*) FROM roster r WHERE (?=0 OR r.class=?)`+mine, args...).Scan(&out.Submitted, &out.Expected)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Jumlah siswa belum dapat dihitung.")
	}
	return utils.SuccessResponse(c, out, "Jumlah siswa yang mengumpulkan")
}
