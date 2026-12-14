package handlers

import (
	"sort"
	"strings"
	"time"
)

type schoolMatrixWave struct {
	Session int       `json:"session"`
	Start   time.Time `json:"start"`
	End     time.Time `json:"end"`
	Wave    string    `json:"wave"`
	Exam    string    `json:"exam"`
	Subject string    `json:"subject"`
}
type schoolMatrixCell struct {
	First            string `json:"first"`
	Second           string `json:"second"`
	NeedsReplacement bool   `json:"needs_replacement"`
}
type schoolMatrixRoom struct {
	RoomID int                 `json:"room_id"`
	Name   string              `json:"name"`
	Cells  []*schoolMatrixCell `json:"cells"`
}
type schoolMatrixBlock struct {
	Date  string             `json:"date"`
	Part  int                `json:"part"`
	Parts int                `json:"parts"`
	Waves []schoolMatrixWave `json:"waves"`
	Rooms []schoolMatrixRoom `json:"rooms"`
}

type schoolMatrixRoomKey struct {
	id       int
	fallback string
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

// Both the web review and the PDF use this same matrix, derived only from
// the published roster. A date owns one room axis even if split horizontally.
func schoolScheduleBlocks(duties []schoolDuty) []schoolMatrixBlock {
	type day struct {
		labels map[schoolMatrixRoomKey]string
		waves  map[int]schoolMatrixWave
		cells  map[schoolMatrixRoomKey]map[int]*schoolMatrixCell
	}
	dates := map[string]*day{}
	orderedDates := []string{}
	for _, d := range duties {
		date := d.Start.Format(time.DateOnly)
		g := dates[date]
		if g == nil {
			g = &day{map[schoolMatrixRoomKey]string{}, map[int]schoolMatrixWave{}, map[schoolMatrixRoomKey]map[int]*schoolMatrixCell{}}
			dates[date] = g
			orderedDates = append(orderedDates, date)
		}
		g.waves[d.Session] = schoolMatrixWave{d.Session, d.Start, d.End, d.Wave, d.Exam, d.Subject}
		key := schoolMatrixRoomKey{id: d.RoomID}
		if key.id == 0 {
			key.fallback = d.Room
		}
		g.labels[key] = d.Room
		if g.cells[key] == nil {
			g.cells[key] = map[int]*schoolMatrixCell{}
		}
		g.cells[key][d.Session] = &schoolMatrixCell{d.First, d.Second, d.NeedsReplacement}
	}
	sort.Strings(orderedDates)
	blocks := []schoolMatrixBlock{}
	for _, date := range orderedDates {
		g := dates[date]
		waves := make([]schoolMatrixWave, 0, len(g.waves))
		for _, w := range g.waves {
			waves = append(waves, w)
		}
		sort.Slice(waves, func(i, j int) bool {
			a, b := waves[i], waves[j]
			if !a.Start.Equal(b.Start) {
				return a.Start.Before(b.Start)
			}
			return a.Session < b.Session
		})
		rooms := make([]schoolMatrixRoomKey, 0, len(g.labels))
		for k := range g.labels {
			rooms = append(rooms, k)
		}
		sort.Slice(rooms, func(i, j int) bool {
			a, b := rooms[i], rooms[j]
			if schoolRoomLess(g.labels[a], g.labels[b]) {
				return true
			}
			if schoolRoomLess(g.labels[b], g.labels[a]) {
				return false
			}
			if a.id != b.id {
				return a.id < b.id
			}
			return a.fallback < b.fallback
		})
		parts := (len(waves) + 2) / 3
		for part, first := 1, 0; part <= parts; part++ {
			remaining := parts - part + 1
			size := (len(waves) - first + remaining - 1) / remaining
			waveSet := waves[first : first+size]
			first += size
			b := schoolMatrixBlock{Date: date, Part: part, Parts: parts, Waves: waveSet}
			for _, k := range rooms {
				row := schoolMatrixRoom{RoomID: k.id, Name: g.labels[k]}
				for _, w := range waveSet {
					row.Cells = append(row.Cells, g.cells[k][w.Session])
				}
				b.Rooms = append(b.Rooms, row)
			}
			blocks = append(blocks, b)
		}
	}
	return blocks
}
