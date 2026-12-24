package handlers

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

type suggestStaffingRequest struct {
	SessionID             int           `json:"session_id"`
	UnavailableTeacherIDs []int         `json:"unavailable_teacher_ids,omitempty"`
	LockedRooms           []staffChoice `json:"locked_rooms,omitempty"`
	// PerRoom is how many supervisors a room gets, one or two; two when omitted.
	PerRoom int `json:"supervisors_per_room,omitempty"`
}

type suggestConflict struct {
	RoomID      int    `json:"room_id"`
	RoomName    string `json:"room_name"`
	Slot        int    `json:"slot,omitempty"`
	TeacherID   int    `json:"teacher_id,omitempty"`
	TeacherName string `json:"teacher_name,omitempty"`
	Message     string `json:"message"`
}

type suggestedRoom struct {
	RoomID       int      `json:"room_id"`
	RoomName     string   `json:"room_name"`
	Locked       bool     `json:"locked"`
	Locked1      bool     `json:"locked1,omitempty"`
	Locked2      bool     `json:"locked2,omitempty"`
	Teacher1ID   int      `json:"teacher1_id"`
	Teacher1Name string   `json:"teacher1_name"`
	Teacher1Code string   `json:"teacher1_code"`
	Teacher2ID   int      `json:"teacher2_id"`
	Teacher2Name string   `json:"teacher2_name"`
	Teacher2Code string   `json:"teacher2_code"`
	Proposed     bool     `json:"proposed"`
	Reason       string   `json:"reason,omitempty"`
	Conflicts    []string `json:"conflicts,omitempty"`
}

type suggestStaffingSummary struct {
	RoomsTotal          int `json:"rooms_total"`
	RoomsLocked         int `json:"rooms_locked"`
	RoomsProposed       int `json:"rooms_proposed"`
	RoomsUnfilled       int `json:"rooms_unfilled"`
	RoomsWithConflict   int `json:"rooms_with_conflict"`
	SlotsNeeded         int `json:"slots_needed"`
	SlotsFilled         int `json:"slots_filled"`
	TeachersActive      int `json:"teachers_active"`
	TeachersAvailable   int `json:"teachers_available"`
	TeachersLockedWave  int `json:"teachers_locked_wave"`
	TeachersBusyOverlap int `json:"teachers_busy_overlap"`
	TeachersBusyPiket   int `json:"teachers_busy_piket"`
	TeachersUnavailable int `json:"teachers_unavailable"`
}

type suggestStaffingResponse struct {
	SessionID   int                    `json:"session_id"`
	Feasible    bool                   `json:"feasible"`
	Summary     suggestStaffingSummary `json:"summary"`
	Rooms       []suggestedRoom        `json:"rooms"`
	Conflicts   []suggestConflict      `json:"conflicts,omitempty"`
	Limitations []string               `json:"limitations"`
}

// SuggestStaffing generates a read-only draft proposal for unfilled room slots
// in a single exam wave. It validates every locked/manual slot with the same
// conflict rules as SaveStaffing (plus explicit unavailability), never writes
// to the database, never auto-publishes, and never overwrites manual entries.
func SuggestStaffing(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	var in suggestStaffingRequest
	if c.BodyParser(&in) != nil || in.SessionID <= 0 {
		return utils.ErrorResponse(c, 400, "Pilih gelombang ujian yang akan dibuatkan usulan draf.")
	}
	if in.PerRoom == 0 {
		in.PerRoom = 2
	}
	if in.PerRoom < 1 || in.PerRoom > 2 {
		return utils.ErrorResponse(c, 400, "Pilih satu atau dua pengawas per ruang.")
	}
	tenant := c.Locals("tenant_id").(int)
	tx, err := db.DB.Begin()
	if err != nil {
		return staffError(c)
	}
	defer tx.Rollback()

	resp, status, msg := buildStaffingSuggestion(tx, tenant, in)
	if status != 200 {
		return utils.ErrorResponse(c, status, msg)
	}
	return utils.SuccessResponse(c, resp, "Usulan draf siap ditinjau.")
}

func buildStaffingSuggestion(tx *sql.Tx, tenant int, in suggestStaffingRequest) (suggestStaffingResponse, int, string) {
	var out suggestStaffingResponse
	out.SessionID = in.SessionID
	out.Limitations = []string{
		"Usulan hanya berupa draf pratinjau; tidak otomatis diterbitkan dan tidak menimpa penugasan yang sudah terkunci.",
		"Aturan khusus sekolah yang belum dimodelkan di sistem (mis. batas maksimal sesi per hari, pengecualian pejabat sekolah, dan jadwal izin/cuti permanen) belum diterapkan otomatis.",
	}

	rooms, err := readStaffing(tx, tenant, in.SessionID, 0)
	if err != nil {
		return out, 500, "Jadwal dan data guru belum bisa diproses. Silakan coba lagi."
	}
	if len(rooms) == 0 {
		return out, 404, "Gelombang ujian atau ruang efektif tidak ditemukan."
	}
	w := rooms[0]
	if !w.Start.Before(w.End) || !time.Now().Before(w.End) || w.Status == "selesai" {
		return out, 409, "Gelombang sudah berakhir. Usulan jadwal tidak dapat dibuat."
	}

	sort.Slice(rooms, func(i, j int) bool {
		if schoolRoomLess(rooms[i].RoomName, rooms[j].RoomName) {
			return true
		}
		if schoolRoomLess(rooms[j].RoomName, rooms[i].RoomName) {
			return false
		}
		return rooms[i].Room < rooms[j].Room
	})

	type candidate struct {
		id     int
		name   string
		code   string
		active bool
	}
	allTeachers := map[int]candidate{}
	activeOrder := []int{}
	tRows, err := tx.Query("SELECT id,name,coalesce(code,''),active FROM teacher_account WHERE tenant_id=? AND deleted_at IS NULL ORDER BY id", tenant)
	if err != nil {
		return out, 500, "Jadwal dan data guru belum bisa diproses. Silakan coba lagi."
	}
	defer tRows.Close()
	for tRows.Next() {
		var t candidate
		if err = tRows.Scan(&t.id, &t.name, &t.code, &t.active); err != nil {
			return out, 500, "Jadwal dan data guru belum bisa diproses. Silakan coba lagi."
		}
		allTeachers[t.id] = t
		if t.active {
			activeOrder = append(activeOrder, t.id)
		}
	}
	if tRows.Err() != nil {
		return out, 500, "Jadwal dan data guru belum bisa diproses. Silakan coba lagi."
	}
	tRows.Close()

	// Collect overlaps, touching sessions, total workload, same-day workload, and prior pairings.
	overlapBusy := map[int]string{}
	touchingBusy := map[int]bool{}
	totalLoad := map[int]int{}
	dayLoad := map[int]int{}
	pairLoad := map[[2]int]int{}
	targetDay := w.Start.Format(time.DateOnly)

	invRows, err := tx.Query(`SELECT i.session_id, coalesce(i.teacher1_id,0), coalesce(i.teacher2_id,0), i.room_name, i.start_at, i.end_at, s.status
 FROM invigilation i
 JOIN exam_session s ON s.id=i.session_id AND s.tenant_id=i.tenant_id AND s.deleted_at IS NULL
 WHERE i.tenant_id=? AND i.state IN ('published','draft')`, tenant)
	if err != nil {
		return out, 500, "Jadwal dan data guru belum bisa diproses. Silakan coba lagi."
	}
	defer invRows.Close()
	for invRows.Next() {
		var sid, a, b int
		var roomLabel string
		var start, end time.Time
		var status string
		if err = invRows.Scan(&sid, &a, &b, &roomLabel, &start, &end, &status); err != nil {
			return out, 500, "Jadwal dan data guru belum bisa diproses. Silakan coba lagi."
		}
		for _, who := range []int{a, b} {
			if who == 0 {
				continue
			}
			totalLoad[who]++
			if start.Format(time.DateOnly) == targetDay {
				dayLoad[who]++
			}
		}
		if a > 0 && b > 0 {
			pairKey := [2]int{min(a, b), max(a, b)}
			pairLoad[pairKey]++
		}
		if sid == in.SessionID || status == "selesai" {
			continue
		}
		// Strict half-open interval overlap: touching [08:00,09:30) and [09:30,11:00) do NOT collide.
		if start.Before(w.End) && w.Start.Before(end) {
			if a > 0 {
				overlapBusy[a] = roomLabel
			}
			if b > 0 {
				overlapBusy[b] = roomLabel
			}
		} else if end.Equal(w.Start) || start.Equal(w.End) {
			if a > 0 {
				touchingBusy[a] = true
			}
			if b > 0 {
				touchingBusy[b] = true
			}
		}
	}
	if invRows.Err() != nil {
		return out, 500, "Jadwal dan data guru belum bisa diproses. Silakan coba lagi."
	}
	invRows.Close()

	// Check piket duties overlapping the target wave (including target session itself).
	piketBusy := map[int]bool{}
	pkRows, err := tx.Query(`SELECT coalesce(p.teacher1_id,0), coalesce(p.teacher2_id,0), s.waktu_mulai, s.waktu_selesai
 FROM invigilation_piket p
 JOIN exam_session s ON s.id=p.session_id AND s.tenant_id=p.tenant_id AND s.deleted_at IS NULL
 WHERE p.tenant_id=? AND s.status<>'selesai'`, tenant)
	if err != nil {
		return out, 500, "Jadwal dan data guru belum bisa diproses. Silakan coba lagi."
	}
	defer pkRows.Close()
	for pkRows.Next() {
		var a, b int
		var start, end time.Time
		if err = pkRows.Scan(&a, &b, &start, &end); err != nil {
			return out, 500, "Jadwal dan data guru belum bisa diproses. Silakan coba lagi."
		}
		if start.Before(w.End) && w.Start.Before(end) {
			if a > 0 {
				piketBusy[a] = true
			}
			if b > 0 {
				piketBusy[b] = true
			}
		}
	}
	if pkRows.Err() != nil {
		return out, 500, "Jadwal dan data guru belum bisa diproses. Silakan coba lagi."
	}
	pkRows.Close()

	unavailable := map[int]bool{}
	for _, id := range in.UnavailableTeacherIDs {
		if id > 0 {
			unavailable[id] = true
		}
	}

	formLocks := map[int]staffChoice{}
	for _, lr := range in.LockedRooms {
		formLocks[lr.Room] = lr
	}

	// Build initial room state, preserving EVERY published or manual slot verbatim
	// (even when invalid/conflicting) so manual input is never silently erased.
	usedInWave := map[int]bool{}
	lockedRoomsByTeacher := map[int][]string{}
	proposals := make([]suggestedRoom, len(rooms))
	slotsNeeded := 0
	roomsLocked := 0

	resolveTeacherLabel := func(id int, fallbackName, fallbackCode string) (string, string) {
		if t, ok := allTeachers[id]; ok {
			return t.name, t.code
		}
		if fallbackName != "" {
			return fallbackName, fallbackCode
		}
		return fmt.Sprintf("Guru #%d", id), ""
	}

	for i, r := range rooms {
		sr := suggestedRoom{RoomID: r.Room, RoomName: r.RoomName}
		isPublishedLocked := r.State == "published" && !r.Stale
		if isPublishedLocked {
			sr.Locked = true
			sr.Locked1 = true
			sr.Locked2 = true
			sr.Teacher1ID, sr.Teacher1Name, sr.Teacher1Code = r.First, r.Name1, r.Code1
			sr.Teacher2ID, sr.Teacher2Name, sr.Teacher2Code = r.Second, r.Name2, r.Code2
			for _, who := range []int{r.First, r.Second} {
				if who > 0 {
					usedInWave[who] = true
					lockedRoomsByTeacher[who] = append(lockedRoomsByTeacher[who], r.RoomName)
				}
			}
			roomsLocked++
			proposals[i] = sr
			continue
		}

		// Preserve manual draft selections from DB or from current form state.
		t1, t2 := r.First, r.Second
		if fl, ok := formLocks[r.Room]; ok {
			t1, t2 = fl.First, fl.Second
		}
		if t1 > 0 {
			sr.Teacher1ID = t1
			sr.Teacher1Name, sr.Teacher1Code = resolveTeacherLabel(t1, r.Name1, r.Code1)
			sr.Locked1 = true
			usedInWave[t1] = true
			lockedRoomsByTeacher[t1] = append(lockedRoomsByTeacher[t1], r.RoomName)
		}
		if t2 > 0 {
			sr.Teacher2ID = t2
			sr.Teacher2Name, sr.Teacher2Code = resolveTeacherLabel(t2, r.Name2, r.Code2)
			sr.Locked2 = true
			usedInWave[t2] = true
			if t2 != t1 {
				lockedRoomsByTeacher[t2] = append(lockedRoomsByTeacher[t2], r.RoomName)
			}
		}
		filled := 0
		for _, locked := range []bool{sr.Locked1, sr.Locked2} {
			if locked {
				filled++
			}
		}
		if filled >= in.PerRoom {
			sr.Locked = true
			roomsLocked++
		} else {
			slotsNeeded += in.PerRoom - filled
		}
		proposals[i] = sr
	}

	// Validate EVERY locked/manual slot against SaveStaffing rules + unavailability.
	roomsWithConflict := 0
	for i := range proposals {
		sr := &proposals[i]
		addConflict := func(slot, tid int, tname, msg string) {
			sr.Conflicts = append(sr.Conflicts, msg)
			out.Conflicts = append(out.Conflicts, suggestConflict{
				RoomID:      sr.RoomID,
				RoomName:    sr.RoomName,
				Slot:        slot,
				TeacherID:   tid,
				TeacherName: tname,
				Message:     msg,
			})
		}

		if sr.Locked1 && sr.Locked2 && sr.Teacher1ID == sr.Teacher2ID {
			addConflict(0, sr.Teacher1ID, sr.Teacher1Name, fmt.Sprintf("%s terpasang ganda pada Pengawas 1 dan Pengawas 2 di %s.", sr.Teacher1Name, sr.RoomName))
		}

		slots := []struct {
			num    int
			locked bool
			id     int
			name   string
		}{
			{1, sr.Locked1, sr.Teacher1ID, sr.Teacher1Name},
			{2, sr.Locked2, sr.Teacher2ID, sr.Teacher2Name},
		}
		seenInRoom := map[int]bool{}
		for _, sl := range slots {
			if !sl.locked || sl.id <= 0 || seenInRoom[sl.id] {
				continue
			}
			seenInRoom[sl.id] = true
			t, exists := allTeachers[sl.id]
			if !exists || !t.active {
				addConflict(sl.num, sl.id, sl.name, fmt.Sprintf("%s nonaktif atau tidak terdaftar di sekolah ini.", sl.name))
			}
			if len(lockedRoomsByTeacher[sl.id]) > 1 {
				others := []string{}
				for _, rn := range lockedRoomsByTeacher[sl.id] {
					if rn != sr.RoomName {
						others = append(others, rn)
					}
				}
				if len(others) > 0 {
					addConflict(sl.num, sl.id, sl.name, fmt.Sprintf("%s terpasang ganda di gelombang ini (juga di %s).", sl.name, strings.Join(others, ", ")))
				}
			}
			if otherRoom, busy := overlapBusy[sl.id]; busy {
				addConflict(sl.num, sl.id, sl.name, fmt.Sprintf("%s bentrok jam dengan penugasan di %s.", sl.name, otherRoom))
			}
			if piketBusy[sl.id] {
				addConflict(sl.num, sl.id, sl.name, fmt.Sprintf("%s sudah bertugas piket pada jam yang sama.", sl.name))
			}
			if unavailable[sl.id] {
				addConflict(sl.num, sl.id, sl.name, fmt.Sprintf("%s ditandai tidak tersedia pada gelombang ini.", sl.name))
			}
		}
		if len(sr.Conflicts) > 0 {
			roomsWithConflict++
		}
	}

	// Compute available active candidate pool (excluding locked-in-wave, overlap, piket, unavailable).
	available := []candidate{}
	countLockedWave, countOverlap, countPiket, countUnavail := 0, 0, 0, 0
	for _, id := range activeOrder {
		if usedInWave[id] {
			countLockedWave++
			continue
		}
		if _, busy := overlapBusy[id]; busy {
			countOverlap++
			continue
		}
		if piketBusy[id] {
			countPiket++
			continue
		}
		if unavailable[id] {
			countUnavail++
			continue
		}
		available = append(available, allTeachers[id])
	}

	pickCandidate := func(partnerID int) (candidate, bool) {
		if len(available) == 0 {
			return candidate{}, false
		}
		bestIdx := 0
		for i := 1; i < len(available); i++ {
			a, b := available[i], available[bestIdx]
			if totalLoad[a.id] != totalLoad[b.id] {
				if totalLoad[a.id] < totalLoad[b.id] {
					bestIdx = i
				}
				continue
			}
			if dayLoad[a.id] != dayLoad[b.id] {
				if dayLoad[a.id] < dayLoad[b.id] {
					bestIdx = i
				}
				continue
			}
			if partnerID > 0 {
				pa := pairLoad[[2]int{min(partnerID, a.id), max(partnerID, a.id)}]
				pb := pairLoad[[2]int{min(partnerID, b.id), max(partnerID, b.id)}]
				if pa != pb {
					if pa < pb {
						bestIdx = i
					}
					continue
				}
			}
			if touchingBusy[a.id] != touchingBusy[b.id] {
				if !touchingBusy[a.id] {
					bestIdx = i
				}
				continue
			}
			if a.id < b.id {
				bestIdx = i
			}
		}
		chosen := available[bestIdx]
		available = append(available[:bestIdx], available[bestIdx+1:]...)
		totalLoad[chosen.id]++
		dayLoad[chosen.id]++
		if partnerID > 0 {
			pairLoad[[2]int{min(partnerID, chosen.id), max(partnerID, chosen.id)}]++
		}
		return chosen, true
	}

	slotsFilled := 0
	roomsProposed := 0
	roomsUnfilled := 0
	initialAvail := len(available)

	buildShortageReason := func(needForRoom int) string {
		details := []string{}
		if countLockedWave > 0 {
			details = append(details, fmt.Sprintf("%d sudah terkunci di gelombang ini", countLockedWave))
		}
		if countOverlap > 0 {
			details = append(details, fmt.Sprintf("%d bentrok jam dengan gelombang lain", countOverlap))
		}
		if countPiket > 0 {
			details = append(details, fmt.Sprintf("%d bertugas piket pada jam ini", countPiket))
		}
		if countUnavail > 0 {
			details = append(details, fmt.Sprintf("%d ditandai tidak tersedia", countUnavail))
		}
		base := fmt.Sprintf("Guru aktif yang bebas tidak mencukupi (ruang butuh %d pengawas, tersisa %d guru bebas)", needForRoom, len(available))
		if len(details) > 0 {
			return base + ": " + strings.Join(details, ", ") + "."
		}
		return base + "."
	}

	// Pass 1: rooms needing exactly 1 teacher (one slot already manually locked).
	for i := range proposals {
		sr := &proposals[i]
		if sr.Locked || (sr.Locked1 == sr.Locked2) {
			continue
		}
		if len(available) < 1 {
			sr.Reason = buildShortageReason(1)
			roomsUnfilled++
			continue
		}
		partner := sr.Teacher1ID
		if sr.Locked2 {
			partner = sr.Teacher2ID
		}
		cand, _ := pickCandidate(partner)
		if !sr.Locked1 {
			sr.Teacher1ID, sr.Teacher1Name, sr.Teacher1Code = cand.id, cand.name, cand.code
		} else {
			sr.Teacher2ID, sr.Teacher2Name, sr.Teacher2Code = cand.id, cand.name, cand.code
		}
		sr.Proposed = true
		slotsFilled++
		roomsProposed++
	}

	// Pass 2: completely empty rooms needing one teacher, or two distinct ones.
	for i := range proposals {
		sr := &proposals[i]
		if sr.Locked || sr.Locked1 || sr.Locked2 {
			continue
		}
		if len(available) < in.PerRoom {
			sr.Reason = buildShortageReason(in.PerRoom)
			roomsUnfilled++
			continue
		}
		c1, _ := pickCandidate(0)
		sr.Teacher1ID, sr.Teacher1Name, sr.Teacher1Code = c1.id, c1.name, c1.code
		if in.PerRoom == 2 {
			c2, _ := pickCandidate(c1.id)
			sr.Teacher2ID, sr.Teacher2Name, sr.Teacher2Code = c2.id, c2.name, c2.code
		}
		sr.Proposed = true
		slotsFilled += in.PerRoom
		roomsProposed++
	}

	out.Feasible = roomsUnfilled == 0 && roomsWithConflict == 0
	out.Summary = suggestStaffingSummary{
		RoomsTotal:          len(rooms),
		RoomsLocked:         roomsLocked,
		RoomsProposed:       roomsProposed,
		RoomsUnfilled:       roomsUnfilled,
		RoomsWithConflict:   roomsWithConflict,
		SlotsNeeded:         slotsNeeded,
		SlotsFilled:         slotsFilled,
		TeachersActive:      len(activeOrder),
		TeachersAvailable:   initialAvail,
		TeachersLockedWave:  countLockedWave,
		TeachersBusyOverlap: countOverlap,
		TeachersBusyPiket:   countPiket,
		TeachersUnavailable: countUnavail,
	}
	out.Rooms = proposals
	return out, 200, ""
}
