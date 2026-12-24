package handlers

import (
	"context"
	"database/sql"
	"errors"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// Why a student is in nobody's room. A room supervisor sees neither group.
const (
	// The student has no room. Without rooms on the schedule they can still sit the exam unwatched.
	placementNoRoom = "no_room"
	// The student's room is not on the schedule, so they cannot enter.
	placementOtherRoom = "other_room"
)

type studentRoom struct {
	id        int
	name      string
	placement string
}

// GetSessionLive returns every student of one exam at once, also those no room covers.
func GetSessionLive(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Jadwal ujian tidak valid.")
	}
	c.Set("Cache-Control", "private, no-store")
	summary, err := liveSession(tenantID, id)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, fiber.StatusNotFound, "Jadwal ujian tidak ditemukan.")
	}
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Jadwal ujian belum dapat dimuat.")
	}
	students, err := fetchSessionStatus(tenantID, id)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Status siswa belum dapat dimuat.")
	}
	var rooms int
	if err := db.DB.QueryRow(`SELECT COUNT(*) FROM exam_session_ruang WHERE session_id = ?`, id).Scan(&rooms); err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Ruang ujian belum dapat dimuat.")
	}
	running, err := runningPart(c.UserContext(), id)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Jadwal ujian belum dapat dimuat.")
	}
	return utils.SuccessResponse(c, fiber.Map{
		"running_part":        running,
		"has_rooms":           rooms > 0,
		"room_name":           summary.ExamNama,
		"has_linked_session":  true,
		"active_sessions":     []repository.RoomSessionSummary{summary},
		"selected_session_id": id,
		"students":            students,
	}, "Status ujian")
}

// runningPart returns the part of a sequential tryout that students are in now, once the
// given part of it is over.
func runningPart(ctx context.Context, sessionID int) (*tryoutClass, error) {
	var part tryoutClass
	err := db.DB.QueryRowContext(ctx, `SELECT n.id,m.nama_mapel FROM exam_session s JOIN tryout t ON t.id=s.tryout_id AND t.berurutan=1
 JOIN exam_session n ON n.tryout_id=t.id AND n.id<>s.id AND n.deleted_at IS NULL AND n.status IN ('terjadwal','aktif')
 JOIN exam e ON e.id=n.exam_id JOIN mapel m ON m.id=e.mapel_id
 WHERE s.id=? AND unixepoch(s.waktu_selesai)<=unixepoch('now') AND unixepoch(n.waktu_mulai)<=unixepoch('now') AND unixepoch(n.waktu_selesai)>unixepoch('now')
 ORDER BY n.waktu_mulai DESC LIMIT 1`, sessionID).Scan(&part.ID, &part.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &part, err
}

func liveSession(tenantID, sessionID int) (repository.RoomSessionSummary, error) {
	var s repository.RoomSessionSummary
	err := db.DB.QueryRow(`
		SELECT es.id, es.exam_id, COALESCE(es.nama, ''),
		       CASE WHEN es.susulan_id IS NULL THEN COALESCE(NULLIF(TRIM(e.nama), ''), m.nama_mapel, '') ELSE 'Ujian susulan' END,
		       es.waktu_mulai, es.waktu_selesai, es.token, es.status, e.soal_package_id IS NOT NULL, es.susulan_id IS NOT NULL
		FROM exam_session es
		JOIN exam e ON e.id = es.exam_id
		LEFT JOIN mapel m ON m.id = e.mapel_id
		WHERE es.id = ? AND es.tenant_id = ? AND es.deleted_at IS NULL
		  AND es.status IN ('terjadwal', 'aktif', 'selesai')`, sessionID, tenantID).Scan(
		&s.ID, &s.ExamID, &s.Nama, &s.ExamNama, &s.WaktuMulai, &s.WaktuSelesai, &s.Token, &s.Status, &s.HasPackage, &s.Susulan)
	return s, err
}

// fetchSessionStatus is the room overview for a whole exam, or for every exam of a makeup sitting.
func fetchSessionStatus(tenantID, sessionID int) ([]LiveStudentStatus, error) {
	sitting, err := makeupSitting(tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	all := []LiveStudentStatus{}
	if len(sitting) == 0 {
		var owned bool
		if err := db.DB.QueryRow(`SELECT guru_id IS NOT NULL FROM exam_session WHERE id = ? AND tenant_id = ?`, sessionID, tenantID).Scan(&owned); err != nil {
			return nil, err
		}
		if owned { // The teacher who holds a quiz watches all of it, so rooms do not matter.
			return queryRoomStatus(tenantID, 0, sessionID, `EXISTS(SELECT 1 FROM exam_session s WHERE s.id = ? AND `+quizRoster+`)`, []any{sessionID})
		}
		list, err := queryRoomStatus(tenantID, 0, sessionID, `EXISTS (
			SELECT 1 FROM exam_session_kelas sk JOIN kelas lk ON lk.id = sk.kelas_id AND lk.deleted_at IS NULL
			WHERE sk.session_id = ? AND sk.kelas_id = p.kelas_id AND NOT EXISTS(SELECT 1 FROM exam_elective_out x WHERE x.session_id=sk.session_id AND x.peserta_id=p.id))`, []any{sessionID})
		if err != nil {
			return nil, err
		}
		all = append(all, list...)
		rooms, err := sessionRooms(`SELECT p.id, COALESCE(r.id, 0), COALESCE(r.nama_ruang, ''), CASE
			WHEN r.id IS NULL AND (SELECT COUNT(*) FROM exam_session_ruang WHERE session_id = sk.session_id) <> 1 THEN '`+placementNoRoom+`'
			WHEN r.id IS NOT NULL AND EXISTS(SELECT 1 FROM exam_session_ruang WHERE session_id = sk.session_id)
			 AND NOT EXISTS(SELECT 1 FROM exam_session_ruang WHERE session_id = sk.session_id AND ruang_id = r.id) THEN '`+placementOtherRoom+`'
			ELSE '' END
			FROM exam_session_kelas sk JOIN peserta p ON p.kelas_id = sk.kelas_id AND p.deleted_at IS NULL
			LEFT JOIN ruang r ON r.id = p.ruang_id AND r.tenant_id = p.tenant_id AND r.deleted_at IS NULL
			WHERE p.tenant_id = ? AND sk.session_id = ? AND NOT EXISTS(SELECT 1 FROM exam_elective_out x WHERE x.session_id=sk.session_id AND x.peserta_id=p.id)`, tenantID, sessionID)
		if err != nil {
			return nil, err
		}
		placeStudents(all, rooms)
		return all, nil
	}
	for _, exam := range sitting {
		list, err := queryRoomStatus(tenantID, 0, exam.session, `EXISTS (
			SELECT 1 FROM exam_session_peserta sp WHERE sp.session_id = ? AND sp.peserta_id = p.id)`, []any{exam.session})
		if err != nil {
			return nil, err
		}
		rooms, err := sessionRooms(`SELECT sp.peserta_id, r.id, r.nama_ruang, '' FROM exam_session_peserta sp
			JOIN ruang r ON r.id = sp.ruang_id WHERE r.tenant_id = ? AND sp.session_id = ?`, tenantID, exam.session)
		if err != nil {
			return nil, err
		}
		for i := range list {
			list[i].SessionID, list[i].MapelID, list[i].NamaMapel = &exam.session, &exam.subjectID, &exam.subject
		}
		placeStudents(list, rooms)
		all = append(all, list...)
	}
	return all, nil
}

func sessionRooms(query string, args ...any) (map[int]studentRoom, error) {
	rows, err := db.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]studentRoom{}
	for rows.Next() {
		var student int
		var room studentRoom
		if err := rows.Scan(&student, &room.id, &room.name, &room.placement); err != nil {
			return nil, err
		}
		out[student] = room
	}
	return out, rows.Err()
}

func placeStudents(list []LiveStudentStatus, rooms map[int]studentRoom) {
	for i := range list {
		room := rooms[list[i].ID]
		list[i].RuangID, list[i].NamaRuang, list[i].Placement = room.id, room.name, room.placement
	}
}
