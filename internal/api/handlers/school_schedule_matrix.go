package handlers

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const maxScheduleRoomsPerPanel = 12

type schoolPiket struct {
	Session          int    `json:"session"`
	Teacher1ID       int    `json:"teacher1_id,omitempty"`
	Teacher2ID       int    `json:"teacher2_id,omitempty"`
	First            string `json:"first"`
	FirstCode        string `json:"first_code"`
	FirstDisplay     string `json:"first_display,omitempty"`
	Second           string `json:"second"`
	SecondCode       string `json:"second_code"`
	SecondDisplay    string `json:"second_display,omitempty"`
	NeedsReplacement bool   `json:"needs_replacement,omitempty"`
}

func (p *schoolPiket) hasAssignment() bool {
	return p != nil && (p.First != "" || p.Second != "")
}

// Only merge vertically when the exact same teacher identities and displayed
// codes occupy consecutive sessions — never merge different teachers.
func (p *schoolPiket) equalContent(other *schoolPiket) bool {
	if !p.hasAssignment() || !other.hasAssignment() {
		return false
	}
	return p.Teacher1ID == other.Teacher1ID && p.Teacher2ID == other.Teacher2ID &&
		p.First == other.First && p.FirstCode == other.FirstCode && p.FirstDisplay == other.FirstDisplay &&
		p.Second == other.Second && p.SecondCode == other.SecondCode && p.SecondDisplay == other.SecondDisplay
}

type schoolMatrixRoomCol struct {
	RoomID int    `json:"room_id"`
	Name   string `json:"name"`
}

type schoolMatrixCell struct {
	FirstID          int    `json:"first_id,omitempty"`
	First            string `json:"first"`
	FirstCode        string `json:"first_code"`
	FirstDisplay     string `json:"first_display,omitempty"`
	SecondID         int    `json:"second_id,omitempty"`
	Second           string `json:"second"`
	SecondCode       string `json:"second_code"`
	SecondDisplay    string `json:"second_display,omitempty"`
	NeedsReplacement bool   `json:"needs_replacement,omitempty"`
	MissingCode      bool   `json:"missing_code,omitempty"`
}

// Identity-strict comparison prevents merging cells of different teachers even
// if they historically shared a raw code or both lacked codes.
func (c *schoolMatrixCell) equalPair(other *schoolMatrixCell) bool {
	if c == nil || other == nil {
		return false
	}
	return c.FirstID == other.FirstID && c.SecondID == other.SecondID &&
		c.First == other.First && c.FirstCode == other.FirstCode && c.FirstDisplay == other.FirstDisplay &&
		c.Second == other.Second && c.SecondCode == other.SecondCode && c.SecondDisplay == other.SecondDisplay
}

type schoolMatrixRow struct {
	DayNo   int                 `json:"day_no"`
	Date    string              `json:"date"`
	Session int                 `json:"session"`
	Start   time.Time           `json:"start"`
	End     time.Time           `json:"end"`
	Wave    string              `json:"wave"`
	Exam    string              `json:"exam"`
	Subject string              `json:"subject"`
	Cells   []*schoolMatrixCell `json:"cells"`
	Piket   *schoolPiket        `json:"piket,omitempty"`
}

type schoolMatrixPanel struct {
	Panel     int                   `json:"panel"`
	Panels    int                   `json:"panels"`
	RoomRange string                `json:"room_range"`
	Rooms     []schoolMatrixRoomCol `json:"rooms"`
	Rows      []schoolMatrixRow     `json:"rows"`
}

type schoolLegendEntry struct {
	Code          string `json:"code"`
	RawCode       string `json:"raw_code,omitempty"`
	Name          string `json:"name"`
	Disambiguated bool   `json:"disambiguated,omitempty"`
}

type schoolMissingEntry struct {
	Marker string `json:"marker"`
	Name   string `json:"name"`
}

type schoolScheduleMatrix struct {
	Panels         []schoolMatrixPanel  `json:"panels"`
	Legend         []schoolLegendEntry  `json:"legend"`
	MissingCodes   []string             `json:"missing_codes"`
	MissingEntries []schoolMissingEntry `json:"missing_entries"`
	RoomCount      int                  `json:"room_count"`
	DayCount       int                  `json:"day_count"`
	CommonExam     string               `json:"common_exam,omitempty"`
}

type schoolMatrixRoomKey struct {
	id       int
	fallback string
}

// Distinct teacher identity within a rendered schedule.
type schoolPersonKey struct {
	id   int
	name string
}

func makePersonKey(id int, name string) schoolPersonKey {
	return schoolPersonKey{id: id, name: strings.TrimSpace(name)}
}

// Compare numbers in room labels naturally, without parsing an unbounded
// integer or depending on the original input order.
func schoolRoomLess(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	digit := func(s string) int {
		n := 0
		for n < len(s) && s[n] >= '0' && s[n] <= '9' {
			n++
		}
		return n
	}
	for len(a) > 0 && len(b) > 0 {
		n, m := digit(a), digit(b)
		if n > 0 && m > 0 {
			x, y := strings.TrimLeft(a[:n], "0"), strings.TrimLeft(b[:m], "0")
			if len(x) != len(y) {
				return len(x) < len(y)
			}
			if x != y {
				return x < y
			}
			a, b = a[n:], b[m:]
		} else {
			if a[0] != b[0] {
				return a[0] < b[0]
			}
			a, b = a[1:], b[1:]
		}
	}
	return len(a) < len(b)
}

func formatRoomRange(rooms []schoolMatrixRoomCol) string {
	if len(rooms) == 0 {
		return ""
	}
	if len(rooms) == 1 {
		return rooms[0].Name
	}
	return rooms[0].Name + " – " + rooms[len(rooms)-1].Name
}

// Both the web review and the PDF use this same matrix: rooms are columns
// grouped into balanced horizontal panels, and dates/sessions are rows.
// Every displayed code or uncoded marker maps 1-to-1 to a single teacher.
func buildSchoolScheduleMatrix(duties []schoolDuty, piketMap map[int]schoolPiket) schoolScheduleMatrix {
	res := schoolScheduleMatrix{
		Panels:         []schoolMatrixPanel{},
		Legend:         []schoolLegendEntry{},
		MissingCodes:   []string{},
		MissingEntries: []schoolMissingEntry{},
	}
	if len(duties) == 0 {
		return res
	}

	type sessionInfo struct {
		date    string
		session int
		start   time.Time
		end     time.Time
		wave    string
		exam    string
		subject string
	}

	type codePersonKey struct {
		code   string
		person schoolPersonKey
	}

	roomLabels := map[schoolMatrixRoomKey]string{}
	sessions := map[int]sessionInfo{}
	rawCells := map[int]map[schoolMatrixRoomKey]schoolDuty{}
	peopleByCode := map[string]map[schoolPersonKey]bool{}
	uncodedPeople := map[schoolPersonKey]bool{}

	recordPerson := func(id int, code, name string) {
		pk := makePersonKey(id, name)
		if pk.name == "" {
			return
		}
		code = strings.TrimSpace(code)
		if code == "" {
			uncodedPeople[pk] = true
			return
		}
		if peopleByCode[code] == nil {
			peopleByCode[code] = map[schoolPersonKey]bool{}
		}
		peopleByCode[code][pk] = true
	}

	for _, d := range duties {
		date := d.Start.Format(time.DateOnly)
		if _, exists := sessions[d.Session]; !exists {
			sessions[d.Session] = sessionInfo{
				date: date, session: d.Session, start: d.Start, end: d.End,
				wave: d.Wave, exam: d.Exam, subject: d.Subject,
			}
		}
		rk := schoolMatrixRoomKey{id: d.RoomID}
		if rk.id == 0 {
			rk.fallback = d.Room
		}
		roomLabels[rk] = d.Room
		if rawCells[d.Session] == nil {
			rawCells[d.Session] = map[schoolMatrixRoomKey]schoolDuty{}
		}
		rawCells[d.Session][rk] = d
		recordPerson(d.FirstID, d.FirstCode, d.First)
		recordPerson(d.SecondID, d.SecondCode, d.Second)
	}

	// Sort sessions chronologically by date, start time, end time, session ID.
	orderedSessions := make([]sessionInfo, 0, len(sessions))
	for _, s := range sessions {
		orderedSessions = append(orderedSessions, s)
	}
	sort.Slice(orderedSessions, func(i, j int) bool {
		a, b := orderedSessions[i], orderedSessions[j]
		if a.date != b.date {
			return a.date < b.date
		}
		if !a.start.Equal(b.start) {
			return a.start.Before(b.start)
		}
		if !a.end.Equal(b.end) {
			return a.end.Before(b.end)
		}
		return a.session < b.session
	})

	// Record piket teachers belonging to sessions in this schedule range.
	for _, s := range orderedSessions {
		if pk, ok := piketMap[s.session]; ok && pk.hasAssignment() {
			recordPerson(pk.Teacher1ID, pk.FirstCode, pk.First)
			recordPerson(pk.Teacher2ID, pk.SecondCode, pk.Second)
		}
	}

	// Build 1-to-1 display labels for every (rawCode, person) and every uncoded person.
	displayByCoded := map[codePersonKey]string{}
	sortedCodes := make([]string, 0, len(peopleByCode))
	for c := range peopleByCode {
		sortedCodes = append(sortedCodes, c)
	}
	sort.Strings(sortedCodes)
	sortPeople := func(set map[schoolPersonKey]bool) []schoolPersonKey {
		list := make([]schoolPersonKey, 0, len(set))
		for pk := range set {
			list = append(list, pk)
		}
		sort.Slice(list, func(i, j int) bool {
			li, lj := strings.ToLower(list[i].name), strings.ToLower(list[j].name)
			if li != lj {
				return li < lj
			}
			return list[i].id < list[j].id
		})
		return list
	}

	for _, rawCode := range sortedCodes {
		persons := sortPeople(peopleByCode[rawCode])
		if len(persons) == 1 {
			pk := persons[0]
			displayByCoded[codePersonKey{code: rawCode, person: pk}] = rawCode
			res.Legend = append(res.Legend, schoolLegendEntry{
				Code: rawCode,
				Name: pk.name,
			})
			continue
		}
		// Historical ambiguity: multiple distinct teachers share rawCode across dates/piket.
		for idx, pk := range persons {
			label := fmt.Sprintf("%s#%d", rawCode, idx+1)
			displayByCoded[codePersonKey{code: rawCode, person: pk}] = label
			res.Legend = append(res.Legend, schoolLegendEntry{
				Code:          label,
				RawCode:       rawCode,
				Name:          pk.name,
				Disambiguated: true,
			})
		}
	}

	// Traceable 1-to-1 markers (?1), (?2), ... for teachers without an explicit code.
	displayByUncoded := map[schoolPersonKey]string{}
	orderedUncoded := sortPeople(uncodedPeople)
	for idx, pk := range orderedUncoded {
		marker := fmt.Sprintf("(?%d)", idx+1)
		displayByUncoded[pk] = marker
		res.MissingCodes = append(res.MissingCodes, pk.name)
		res.MissingEntries = append(res.MissingEntries, schoolMissingEntry{
			Marker: marker,
			Name:   pk.name,
		})
	}

	resolveDisplay := func(id int, code, name string) string {
		pk := makePersonKey(id, name)
		if pk.name == "" {
			return ""
		}
		code = strings.TrimSpace(code)
		if code == "" {
			if m, ok := displayByUncoded[pk]; ok {
				return m
			}
			return "(?)"
		}
		if label, ok := displayByCoded[codePersonKey{code: code, person: pk}]; ok {
			return label
		}
		return code
	}

	// Sort rooms naturally.
	roomKeys := make([]schoolMatrixRoomKey, 0, len(roomLabels))
	for k := range roomLabels {
		roomKeys = append(roomKeys, k)
	}
	sort.Slice(roomKeys, func(i, j int) bool {
		a, b := roomKeys[i], roomKeys[j]
		if schoolRoomLess(roomLabels[a], roomLabels[b]) {
			return true
		}
		if schoolRoomLess(roomLabels[b], roomLabels[a]) {
			return false
		}
		if a.id != b.id {
			return a.id < b.id
		}
		return a.fallback < b.fallback
	})

	// Assign sequential day numbers and check for common exam title.
	dayNumbers := map[string]int{}
	dayCount := 0
	commonExam := ""
	examMixed := false
	for _, s := range orderedSessions {
		if _, ok := dayNumbers[s.date]; !ok {
			dayCount++
			dayNumbers[s.date] = dayCount
		}
		if s.exam != "" {
			if commonExam == "" {
				commonExam = s.exam
			} else if !strings.EqualFold(commonExam, s.exam) {
				examMixed = true
			}
		}
	}
	if examMixed {
		commonExam = ""
	}

	// Partition rooms evenly into horizontal panels of at most maxScheduleRoomsPerPanel.
	panelCount := (len(roomKeys) + maxScheduleRoomsPerPanel - 1) / maxScheduleRoomsPerPanel
	for panelIdx, first := 1, 0; panelIdx <= panelCount; panelIdx++ {
		remaining := panelCount - panelIdx + 1
		size := (len(roomKeys) - first + remaining - 1) / remaining
		sliceKeys := roomKeys[first : first+size]
		first += size

		roomCols := make([]schoolMatrixRoomCol, 0, len(sliceKeys))
		for _, rk := range sliceKeys {
			roomCols = append(roomCols, schoolMatrixRoomCol{RoomID: rk.id, Name: roomLabels[rk]})
		}

		rows := make([]schoolMatrixRow, 0, len(orderedSessions))
		for _, s := range orderedSessions {
			row := schoolMatrixRow{
				DayNo:   dayNumbers[s.date],
				Date:    s.date,
				Session: s.session,
				Start:   s.start,
				End:     s.end,
				Wave:    s.wave,
				Exam:    s.exam,
				Subject: s.subject,
				Cells:   make([]*schoolMatrixCell, 0, len(sliceKeys)),
			}
			for _, rk := range sliceKeys {
				d, ok := rawCells[s.session][rk]
				if !ok {
					row.Cells = append(row.Cells, nil)
					continue
				}
				missing := (d.First != "" && strings.TrimSpace(d.FirstCode) == "") ||
					(d.Second != "" && strings.TrimSpace(d.SecondCode) == "")
				row.Cells = append(row.Cells, &schoolMatrixCell{
					FirstID:          d.FirstID,
					First:            d.First,
					FirstCode:        d.FirstCode,
					FirstDisplay:     resolveDisplay(d.FirstID, d.FirstCode, d.First),
					SecondID:         d.SecondID,
					Second:           d.Second,
					SecondCode:       d.SecondCode,
					SecondDisplay:    resolveDisplay(d.SecondID, d.SecondCode, d.Second),
					NeedsReplacement: d.NeedsReplacement,
					MissingCode:      missing,
				})
			}
			if pk, ok := piketMap[s.session]; ok && pk.hasAssignment() {
				cp := pk
				cp.FirstDisplay = resolveDisplay(cp.Teacher1ID, cp.FirstCode, cp.First)
				cp.SecondDisplay = resolveDisplay(cp.Teacher2ID, cp.SecondCode, cp.Second)
				row.Piket = &cp
			}
			rows = append(rows, row)
		}

		res.Panels = append(res.Panels, schoolMatrixPanel{
			Panel:     panelIdx,
			Panels:    panelCount,
			RoomRange: formatRoomRange(roomCols),
			Rooms:     roomCols,
			Rows:      rows,
		})
	}

	sort.Slice(res.Legend, func(i, j int) bool {
		if res.Legend[i].Code != res.Legend[j].Code {
			return res.Legend[i].Code < res.Legend[j].Code
		}
		return strings.ToLower(res.Legend[i].Name) < strings.ToLower(res.Legend[j].Name)
	})

	res.RoomCount = len(roomKeys)
	res.DayCount = dayCount
	res.CommonExam = commonExam
	return res
}
