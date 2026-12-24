package service

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/utils"
)

const (
	// A submission may still arrive this long after an exam ends (submission.gracePeriod).
	makeupGrace = 5 * time.Minute
	// Exams older than this belong to an earlier exam period.
	makeupPeriod   = 60 * 24 * time.Hour
	sqliteDatetime = "2006-01-02 15:04:05"
)

// MakeupService finds students who still owe an exam and schedules them.
type MakeupService struct {
	DB  *sql.DB
	Now func() time.Time
}

// NewMakeupService returns a service using the real clock.
func NewMakeupService(database *sql.DB) *MakeupService {
	return &MakeupService{DB: database, Now: time.Now}
}

type makeupReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type examStudent struct{ exam, student int }

type timeSpan struct{ start, end int64 }

func (a timeSpan) overlaps(start, end time.Time) bool {
	return a.start < end.Unix() && a.end > start.Unix()
}

// regularSessions are waves whose results live on this server. A wave handed to
// another server has no results here yet, so nobody in it can be called missing.
// tracked leaves out quizzes, whose teacher follows them up, and tryouts, which nobody owes.
const regularSessions = `SELECT s.id, s.exam_id, unixepoch(s.waktu_mulai) AS start_at, unixepoch(s.waktu_selesai) AS end_at,
  (s.status='selesai' OR unixepoch(s.waktu_selesai) <= ?) AS ended,
  (SELECT COUNT(*) FROM exam_session_ruang r WHERE r.session_id=s.id) AS rooms,
  (s.guru_id IS NULL AND EXISTS(SELECT 1 FROM exam e WHERE e.id=s.exam_id AND e.jenis<>'tryout')) AS tracked
 FROM exam_session s
 WHERE s.tenant_id=? AND s.deleted_at IS NULL AND s.susulan_id IS NULL
  AND s.status IN ('terjadwal','aktif','selesai')
  AND unixepoch(s.waktu_selesai) IS NOT NULL
  AND NOT EXISTS(SELECT 1 FROM exam_handoff h WHERE h.session_id=s.id
   AND h.state NOT IN ('prepared','returned','abandoned'))`

// Missing lists every exam that students still owe, newest first.
func (s *MakeupService) Missing(ctx context.Context, tenantID int) ([]MakeupExam, error) {
	exams, _, err := s.missing(ctx, s.DB, tenantID)
	return exams, err
}

// missing also returns the exams each student is already due to sit, to avoid clashes.
func (s *MakeupService) missing(ctx context.Context, q makeupReader, tenantID int) ([]MakeupExam, map[int][]timeSpan, error) {
	now := s.Now()
	cutoff := now.Add(-makeupGrace).Unix()

	submitted, err := readPairs(ctx, q, `SELECT s.exam_id, h.peserta_id FROM hasil_tes h
  JOIN exam_session s ON s.id=h.exam_session_id AND s.tenant_id=h.tenant_id
  WHERE h.tenant_id=?1 AND h.status='submitted'
 UNION SELECT s.exam_id, i.peserta_id FROM submission_intake i
  JOIN exam_session s ON s.id=i.session_id AND s.tenant_id=i.tenant_id
  WHERE i.tenant_id=?1 AND i.status IN ('graded','approved')`, tenantID)
	if err != nil {
		return nil, nil, err
	}
	waiting, err := readPairs(ctx, q, `SELECT DISTINCT s.exam_id, i.peserta_id FROM submission_intake i
  JOIN exam_session s ON s.id=i.session_id AND s.tenant_id=i.tenant_id
  WHERE i.tenant_id=? AND i.status IN ('accepted','grading','pending_review')`, tenantID)
	if err != nil {
		return nil, nil, err
	}
	attempted, err := readPairs(ctx, q, `SELECT s.exam_id, c.peserta_id FROM cek_login c
  JOIN exam_session s ON s.id=c.session_id AND s.tenant_id=c.tenant_id WHERE c.tenant_id=?1
 UNION SELECT s.exam_id, h.peserta_id FROM cek_login_history h
  JOIN exam_session s ON s.id=h.session_id AND s.tenant_id=h.tenant_id WHERE h.tenant_id=?1
 UNION SELECT s.exam_id, i.peserta_id FROM submission_intake i
  JOIN exam_session s ON s.id=i.session_id AND s.tenant_id=i.tenant_id WHERE i.tenant_id=?1`, tenantID)
	if err != nil {
		return nil, nil, err
	}

	busy := map[int][]timeSpan{}
	pending := map[examStudent]bool{}
	if err := readUpcomingMakeup(ctx, q, tenantID, cutoff, pending, busy); err != nil {
		return nil, nil, err
	}

	type enrolment struct {
		examStudent
		session int
		start   int64
		minutes int
		student MakeupStudent
	}
	rows, err := q.QueryContext(ctx, `WITH base AS (`+regularSessions+`)
 SELECT b.id, b.exam_id, b.start_at, b.end_at, b.ended,
  COALESCE((SELECT durasi_menit FROM exam_session WHERE id=b.id),(SELECT durasi_menit FROM exam WHERE id=b.exam_id)),
  p.id, p.no_id, p.nama_peserta, k.nama_kelas
 FROM base b JOIN exam_session_kelas sk ON sk.session_id=b.id
 JOIN kelas k ON k.id=sk.kelas_id AND k.deleted_at IS NULL
 JOIN peserta p ON p.kelas_id=k.id AND p.tenant_id=? AND p.deleted_at IS NULL
 WHERE (b.ended=0 OR (b.tracked AND b.start_at>=?))
  AND (b.rooms=0 OR (b.rooms=1 AND COALESCE(p.ruang_id,0)=0)
   OR EXISTS(SELECT 1 FROM exam_session_ruang r WHERE r.session_id=b.id AND r.ruang_id=p.ruang_id))
  AND NOT EXISTS(SELECT 1 FROM exam_elective_out x WHERE x.session_id=b.id AND x.peserta_id=p.id)
 ORDER BY b.start_at DESC, b.id DESC, k.nama_kelas, p.no_id, p.id`, cutoff, tenantID, tenantID, now.Add(-makeupPeriod).Unix())
	if err != nil {
		return nil, nil, fmt.Errorf("read exam rosters: %w", err)
	}
	defer rows.Close()
	ended := []enrolment{}
	for rows.Next() {
		var item enrolment
		var end int64
		var over bool
		student := &item.student
		if err := rows.Scan(&item.session, &item.exam, &item.start, &end, &over, &item.minutes,
			&student.ID, &student.Number, &student.Name, &student.Class); err != nil {
			return nil, nil, fmt.Errorf("scan exam roster: %w", err)
		}
		item.examStudent.student = student.ID
		student.SourceID = item.session
		if over {
			ended = append(ended, item)
			continue
		}
		pending[item.examStudent] = true
		busy[student.ID] = append(busy[student.ID], timeSpan{item.start, end})
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("read exam rosters: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, nil, err
	}

	byExam := map[int]*MakeupExam{}
	seen := map[examStudent]bool{}
	order := []int{}
	for _, item := range ended {
		key := item.examStudent
		if seen[key] || submitted[key] || pending[key] {
			continue
		}
		seen[key] = true
		exam := byExam[key.exam]
		if exam == nil {
			exam = &MakeupExam{ID: key.exam, HeldAt: time.Unix(item.start, 0).UTC(), Students: []MakeupStudent{}}
			byExam[key.exam] = exam
			order = append(order, key.exam)
		}
		exam.Minutes = max(exam.Minutes, item.minutes)
		if waiting[key] {
			exam.Waiting++
			continue
		}
		item.student.Reason = MakeupAbsent
		if attempted[key] {
			item.student.Reason = MakeupNoScore
		}
		exam.Students = append(exam.Students, item.student)
	}

	out := make([]MakeupExam, 0, len(order))
	for _, id := range order {
		exam := byExam[id]
		err := q.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(trim(e.nama),''),m.nama_mapel), m.nama_mapel
  FROM exam e JOIN mapel m ON m.id=e.mapel_id AND m.tenant_id=e.tenant_id
  JOIN soal_package p ON p.id=e.soal_package_id AND p.tenant_id=e.tenant_id AND p.deleted_at IS NULL
  WHERE e.id=? AND e.tenant_id=? AND e.deleted_at IS NULL`, id, tenantID).Scan(&exam.Name, &exam.Subject)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, nil, fmt.Errorf("read exam: %w", err)
		}
		slices.SortStableFunc(exam.Students, func(a, b MakeupStudent) int {
			return cmp.Or(cmp.Compare(a.Class, b.Class), cmp.Compare(a.Number, b.Number), cmp.Compare(a.ID, b.ID))
		})
		out = append(out, *exam)
	}
	return out, busy, nil
}

func readUpcomingMakeup(
	ctx context.Context,
	q makeupReader,
	tenantID int,
	cutoff int64,
	pending map[examStudent]bool,
	busy map[int][]timeSpan,
) error {
	rows, err := q.QueryContext(ctx, `SELECT s.exam_id, sp.peserta_id, unixepoch(s.waktu_mulai), unixepoch(s.waktu_selesai)
 FROM exam_session s JOIN exam_session_peserta sp ON sp.session_id=s.id
 WHERE s.tenant_id=? AND (s.susulan_id IS NOT NULL OR s.asal_id IS NOT NULL) AND s.deleted_at IS NULL
  AND s.status IN ('terjadwal','aktif') AND unixepoch(s.waktu_selesai) > ?`, tenantID, cutoff)
	if err != nil {
		return fmt.Errorf("read upcoming makeup exams: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key examStudent
		var span timeSpan
		if err := rows.Scan(&key.exam, &key.student, &span.start, &span.end); err != nil {
			return fmt.Errorf("scan upcoming makeup exam: %w", err)
		}
		pending[key] = true
		busy[key.student] = append(busy[key.student], span)
	}
	return rows.Err()
}

func readPairs(ctx context.Context, q makeupReader, query string, tenantID int) (map[examStudent]bool, error) {
	rows, err := q.QueryContext(ctx, query, tenantID)
	if err != nil {
		return nil, fmt.Errorf("read exam progress: %w", err)
	}
	defer rows.Close()
	pairs := map[examStudent]bool{}
	for rows.Next() {
		var key examStudent
		if err := rows.Scan(&key.exam, &key.student); err != nil {
			return nil, fmt.Errorf("scan exam progress: %w", err)
		}
		pairs[key] = true
	}
	return pairs, rows.Err()
}

// Plan proposes a timetable for the chosen exams without saving anything.
func (s *MakeupService) Plan(ctx context.Context, tenantID int, in MakeupRequest) (MakeupPlan, error) {
	return s.plan(ctx, s.DB, tenantID, in)
}

func (s *MakeupService) plan(ctx context.Context, q makeupReader, tenantID int, in MakeupRequest) (MakeupPlan, error) {
	var none MakeupPlan
	if !in.Start.After(s.Now()) {
		return none, makeupRefusal("Pilih waktu mulai yang belum lewat.")
	}
	if in.BreakMinutes < 0 || in.BreakMinutes > maxMakeupBreak {
		return none, makeupRefusal("Jeda antar jam paling lama 180 menit.")
	}
	rooms, err := readMakeupRooms(ctx, q, tenantID, in.RoomIDs)
	if err != nil {
		return none, err
	}
	all, busy, err := s.missing(ctx, q, tenantID)
	if err != nil {
		return none, err
	}
	chosen := []MakeupExam{}
	for _, exam := range all {
		if slices.Contains(in.ExamIDs, exam.ID) && len(exam.Students) > 0 {
			chosen = append(chosen, exam)
		}
	}
	if len(chosen) == 0 {
		return none, makeupRefusal("Pilih minimal satu ujian yang masih perlu disusulkan.")
	}
	plan, err := planMakeup(chosen, rooms, in.Start, in.BreakMinutes)
	if err != nil {
		return none, err
	}
	if len(plan.Rounds) > maxMakeupRounds {
		return none, makeupRefusal("Terlalu banyak ujian untuk sekali jalan. Pilih sebagian ujian lebih dulu.")
	}
	return plan, checkMakeupClashes(ctx, q, tenantID, plan, busy)
}

func readMakeupRooms(ctx context.Context, q makeupReader, tenantID int, ids []int) ([]MakeupRoom, error) {
	rooms := make([]MakeupRoom, 0, len(ids))
	for _, id := range ids {
		if slices.ContainsFunc(rooms, func(r MakeupRoom) bool { return r.ID == id }) {
			continue
		}
		room := MakeupRoom{ID: id}
		err := q.QueryRowContext(ctx, `SELECT nama_ruang FROM ruang WHERE id=? AND tenant_id=? AND deleted_at IS NULL`,
			id, tenantID).Scan(&room.Name)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, makeupRefusal("Ruang yang dipilih sudah tidak tersedia.")
		}
		if err != nil {
			return nil, fmt.Errorf("read room: %w", err)
		}
		rooms = append(rooms, room)
	}
	if len(rooms) == 0 {
		return nil, makeupRefusal("Pilih minimal satu ruang.")
	}
	return rooms, nil
}

func checkMakeupClashes(ctx context.Context, q makeupReader, tenantID int, plan MakeupPlan, busy map[int][]timeSpan) error {
	for _, round := range plan.Rounds {
		for _, room := range round.Rooms {
			var other int
			if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM staffing_wave
  WHERE tenant_id=? AND room_id=? AND status IN ('draft','terjadwal','aktif')
   AND unixepoch(start_at) < ? AND unixepoch(end_at) > ?`,
				tenantID, room.ID, round.End.Unix(), round.Start.Unix()).Scan(&other); err != nil {
				return fmt.Errorf("check room: %w", err)
			}
			if other > 0 {
				return makeupRefusal(room.Name + " dipakai ujian lain pada waktu itu. Pilih ruang atau waktu lain.")
			}
		}
		clash := 0
		for _, exam := range round.Exams {
			for _, seat := range exam.Seats {
				if slices.ContainsFunc(busy[seat.Student], func(t timeSpan) bool { return t.overlaps(round.Start, round.End) }) {
					clash++
				}
			}
		}
		if clash > 0 {
			return makeupRefusal(fmt.Sprintf("%d siswa punya ujian lain pada waktu itu. Pilih waktu lain.", clash))
		}
	}
	return nil
}

// Create saves the plan the administrator confirmed and links its students.
func (s *MakeupService) Create(ctx context.Context, tenantID, actorID int, in MakeupRequest) error {
	plan, err := s.plan(ctx, s.DB, tenantID, in)
	if err != nil {
		return err
	}
	changed := &MakeupError{Message: "Daftar siswa berubah. Periksa kembali sebelum membuat jadwal.", Changed: true}
	if in.Digest != plan.Digest {
		return changed
	}
	if err := s.closeEndedAttempts(ctx, tenantID, actorID, plan); err != nil {
		return err
	}

	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return fmt.Errorf("begin makeup: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	// Take the write lock before reading again, so two administrators cannot link twice.
	if _, err := tx.ExecContext(ctx, `UPDATE exam_session SET status=status WHERE id=-1`); err != nil {
		return fmt.Errorf("lock makeup: %w", err)
	}
	plan, err = s.plan(ctx, tx, tenantID, in)
	if err != nil {
		return err
	}
	if in.Digest != plan.Digest {
		return changed
	}
	var held int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(DISTINCT susulan_id) FROM exam_session
  WHERE tenant_id=? AND susulan_id IS NOT NULL AND unixepoch(waktu_mulai) >= ?`,
		tenantID, s.Now().Add(-makeupPeriod).Unix()).Scan(&held); err != nil {
		return fmt.Errorf("number makeup: %w", err)
	}
	for i, round := range plan.Rounds {
		if err := insertMakeupRound(ctx, tx, tenantID, fmt.Sprintf("Susulan %d", held+i+1), round); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit makeup: %w", err)
	}
	return nil
}

// closeEndedAttempts archives attempts left open after their exam ended. A student can
// hold one open attempt only, so a forgotten one would block the makeup exam.
func (s *MakeupService) closeEndedAttempts(ctx context.Context, tenantID, actorID int, plan MakeupPlan) error {
	listed := map[int]bool{}
	for _, round := range plan.Rounds {
		for _, exam := range round.Exams {
			for _, seat := range exam.Seats {
				listed[seat.Student] = true
			}
		}
	}
	rows, err := s.DB.QueryContext(ctx, `WITH base AS (`+regularSessions+`)
 SELECT c.peserta_id, c.session_id FROM cek_login c JOIN base b ON b.id=c.session_id
 WHERE c.tenant_id=? AND b.ended`, s.Now().Add(-makeupGrace).Unix(), tenantID, tenantID)
	if err != nil {
		return fmt.Errorf("read open attempts: %w", err)
	}
	defer rows.Close()
	type attempt struct{ student, session int }
	open := []attempt{}
	for rows.Next() {
		var item attempt
		if err := rows.Scan(&item.student, &item.session); err != nil {
			return fmt.Errorf("scan open attempt: %w", err)
		}
		if listed[item.student] {
			open = append(open, item)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read open attempts: %w", err)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	repo := repository.NewCekLoginRepository(s.DB)
	for _, item := range open {
		_, err := repo.ForceClose(tenantID, item.student, item.session, actorID, "admin", "Ujian berakhir, dijadwalkan susulan")
		if err != nil && !errors.Is(err, repository.ErrNotFound) {
			return fmt.Errorf("close ended attempt: %w", err)
		}
	}
	return nil
}

func insertMakeupRound(ctx context.Context, tx *sql.Tx, tenantID int, name string, round MakeupTurn) error {
	start, end := round.Start.UTC().Format(sqliteDatetime), round.End.UTC().Format(sqliteDatetime)
	token, err := freeMakeupToken(ctx, tx, tenantID, start, end)
	if err != nil {
		return err
	}
	var lead int64
	for _, exam := range round.Exams {
		res, err := tx.ExecContext(ctx, `INSERT INTO exam_session
  (tenant_id,exam_id,nama,waktu_mulai,waktu_selesai,token,status,key_exposure_policy,durasi_menit)
  SELECT ?,?,?,?,?,?,'terjadwal',key_exposure_policy,? FROM exam_session WHERE id=?`,
			tenantID, exam.ExamID, name, start, end, token, exam.Minutes, exam.Seats[0].Source)
		if err != nil {
			return fmt.Errorf("insert makeup session: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if lead == 0 {
			lead = id
		}
		if _, err := tx.ExecContext(ctx, `UPDATE exam_session SET susulan_id=? WHERE id=?`, lead, id); err != nil {
			return fmt.Errorf("group makeup session: %w", err)
		}
		for _, room := range round.Rooms {
			if _, err := tx.ExecContext(ctx, `INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,?)`, id, room.ID); err != nil {
				return fmt.Errorf("link makeup room: %w", err)
			}
		}
		for _, seat := range exam.Seats {
			if _, err := tx.ExecContext(ctx, `INSERT INTO exam_session_peserta(session_id,peserta_id,ruang_id,source_session_id)
  VALUES(?,?,?,?)`, id, seat.Student, seat.Room, seat.Source); err != nil {
				return fmt.Errorf("link makeup student: %w", err)
			}
		}
	}
	return nil
}

func freeMakeupToken(ctx context.Context, tx *sql.Tx, tenantID int, start, end string) (string, error) {
	for range 20 {
		token, err := utils.GenerateExamToken(6, "mixed")
		if err != nil {
			return "", fmt.Errorf("generate exam token: %w", err)
		}
		var used int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM exam_session WHERE tenant_id=? AND token=?
  AND deleted_at IS NULL AND unixepoch(waktu_mulai) < unixepoch(?) AND unixepoch(waktu_selesai) > unixepoch(?)`,
			tenantID, token, end, start).Scan(&used); err != nil {
			return "", fmt.Errorf("check exam token: %w", err)
		}
		if used == 0 {
			return token, nil
		}
	}
	return "", errors.New("no free exam token")
}

// MakeupSeat is one linked student as shown in a scheduled sitting.
type MakeupSeat struct {
	Number  string `json:"number"`
	Name    string `json:"name"`
	Class   string `json:"class_name"`
	Subject string `json:"subject"`
	Room    string `json:"room_name"`
	Done    bool   `json:"done"`
}

// MakeupSitting is a scheduled sitting.
type MakeupSitting struct {
	ID         int          `json:"id"`
	Name       string       `json:"name"`
	Start      time.Time    `json:"start"`
	End        time.Time    `json:"end"`
	Token      string       `json:"token"`
	Rooms      int          `json:"rooms"`
	Staffed    int          `json:"staffed"`
	Cancelable bool         `json:"cancelable"`
	Students   []MakeupSeat `json:"students"`
}

// Attempts, receipts or results mean the sitting has been used.
const makeupUsed = `(EXISTS(SELECT 1 FROM cek_login c JOIN exam_session g ON g.id=c.session_id WHERE g.susulan_id=s.id)
 OR EXISTS(SELECT 1 FROM cek_login_history h JOIN exam_session g ON g.id=h.session_id WHERE g.susulan_id=s.id)
 OR EXISTS(SELECT 1 FROM submission_intake i JOIN exam_session g ON g.id=i.session_id WHERE g.susulan_id=s.id)
 OR EXISTS(SELECT 1 FROM hasil_tes r JOIN exam_session g ON g.id=r.exam_session_id WHERE g.susulan_id=s.id))`

// Sittings lists this period's sittings, soonest first.
func (s *MakeupService) Sittings(ctx context.Context, tenantID int) ([]MakeupSitting, error) {
	now := s.Now()
	rows, err := s.DB.QueryContext(ctx, `SELECT s.id, COALESCE(s.nama,''), s.waktu_mulai, s.waktu_selesai, s.token,
  (SELECT COUNT(*) FROM exam_session_ruang r WHERE r.session_id=s.id),
  (SELECT COUNT(*) FROM published_staffing i WHERE i.tenant_id=s.tenant_id AND i.session_id=s.id), `+makeupUsed+`
 FROM exam_session s WHERE s.tenant_id=? AND s.susulan_id=s.id AND s.deleted_at IS NULL
  AND unixepoch(s.waktu_mulai) >= ? ORDER BY unixepoch(s.waktu_mulai), s.id`, tenantID, now.Add(-makeupPeriod).Unix())
	if err != nil {
		return nil, fmt.Errorf("read makeup sittings: %w", err)
	}
	defer rows.Close()
	list := []MakeupSitting{}
	index := map[int]int{}
	for rows.Next() {
		item := MakeupSitting{Students: []MakeupSeat{}}
		var used bool
		if err := rows.Scan(&item.ID, &item.Name, &item.Start, &item.End, &item.Token, &item.Rooms, &item.Staffed, &used); err != nil {
			return nil, fmt.Errorf("scan makeup sitting: %w", err)
		}
		item.Cancelable = !used && now.Before(item.End)
		index[item.ID] = len(list)
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read makeup sittings: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	seats, err := s.DB.QueryContext(ctx, `SELECT g.susulan_id, p.no_id, p.nama_peserta, COALESCE(k.nama_kelas,''), m.nama_mapel, r.nama_ruang,
  EXISTS(SELECT 1 FROM hasil_tes h WHERE h.tenant_id=g.tenant_id AND h.peserta_id=p.id AND h.exam_session_id=g.id AND h.status='submitted')
 FROM exam_session g JOIN exam_session_peserta sp ON sp.session_id=g.id
 JOIN peserta p ON p.id=sp.peserta_id AND p.deleted_at IS NULL
 JOIN ruang r ON r.id=sp.ruang_id
 JOIN exam e ON e.id=g.exam_id JOIN mapel m ON m.id=e.mapel_id
 LEFT JOIN kelas k ON k.id=p.kelas_id AND k.deleted_at IS NULL
 WHERE g.tenant_id=? AND g.deleted_at IS NULL
 ORDER BY r.nama_ruang, m.nama_mapel, k.nama_kelas, p.no_id`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("read makeup students: %w", err)
	}
	defer seats.Close()
	for seats.Next() {
		var group int
		var seat MakeupSeat
		if err := seats.Scan(&group, &seat.Number, &seat.Name, &seat.Class, &seat.Subject, &seat.Room, &seat.Done); err != nil {
			return nil, fmt.Errorf("scan makeup student: %w", err)
		}
		if at, ok := index[group]; ok {
			list[at].Students = append(list[at].Students, seat)
		}
	}
	return list, seats.Err()
}

// Cancel removes a sitting nobody has entered. Its students return to the missing list.
func (s *MakeupService) Cancel(ctx context.Context, tenantID, sittingID int) error {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return fmt.Errorf("begin cancel makeup: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	if _, err := tx.ExecContext(ctx, `UPDATE exam_session SET status=status WHERE id=-1`); err != nil {
		return fmt.Errorf("lock makeup: %w", err)
	}
	var used bool
	var end time.Time
	err = tx.QueryRowContext(ctx, `SELECT `+makeupUsed+`, s.waktu_selesai FROM exam_session s
 WHERE s.id=? AND s.tenant_id=? AND s.susulan_id=s.id AND s.deleted_at IS NULL`, sittingID, tenantID).Scan(&used, &end)
	if errors.Is(err, sql.ErrNoRows) {
		return repository.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read makeup sitting: %w", err)
	}
	if used {
		return makeupRefusal("Sudah ada siswa yang mengerjakan. Jadwal susulan ini tidak bisa dibatalkan.")
	}
	if !s.Now().Before(end) {
		return makeupRefusal("Ujian susulan ini sudah berakhir.")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE exam_session SET deleted_at=CURRENT_TIMESTAMP, updated_at=CURRENT_TIMESTAMP
 WHERE susulan_id=? AND tenant_id=?`, sittingID, tenantID); err != nil {
		return fmt.Errorf("cancel makeup: %w", err)
	}
	return tx.Commit()
}
