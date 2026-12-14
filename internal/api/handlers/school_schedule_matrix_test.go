package handlers

import (
	"bytes"
	"fmt"
	"testing"
	"time"
)

func scheduleFixture(venueCount, waves int, start time.Time) []schoolDuty {
	var rows []schoolDuty
	for wave := 1; wave <= waves; wave++ {
		starts := start.Add(time.Duration(wave-1) * 110 * time.Minute)
		for room := 1; room <= venueCount; room++ {
			if waves>3 && wave == 2 && room == venueCount {
				continue
			}
			first := fmt.Sprintf("Pengawas A%02d%02d", wave, room)
			if room == 4 && wave == 2 {
				first = "Dr. Nur Amalia Sri Mulyani Pramesti Kartika Putri, S.Pd., M.Pd."
			}
			rows = append(rows, schoolDuty{Assignment: wave*100 + room, Session: wave, RoomID: room, Start: starts, End: starts.Add(90 * time.Minute), Room: fmt.Sprintf("Ruang %d", room), Wave: fmt.Sprintf("Sesi %d", wave), Exam: "Penilaian Akhir Semester", Subject: []string{"Kimia", "Matematika", "Seni Budaya", "Bahasa Indonesia", "Biologi", "Informatika", "Fisika"}[wave-1], First: first, Second: fmt.Sprintf("Pengawas B%02d%02d", wave, room)})
		}
	}
	return rows
}

func TestSchoolScheduleMatrix(t *testing.T) {
	start := time.Date(2026, 12, 15, 8, 0, 0, 0, time.FixedZone("WIB", 7*3600))
	rows := scheduleFixture(20, 5, start)
	next := scheduleFixture(6, 2, start.AddDate(0, 0, 1))
	for i := range next {
		next[i].Session += 5
		next[i].Assignment += 500
	}
	blocks := schoolScheduleBlocks(append(rows, next...))
	if len(blocks) != 3 || len(blocks[0].Waves) != 3 || len(blocks[1].Waves) != 2 || len(blocks[2].Waves) != 2 {
		t.Fatalf("unbalanced split: %#v", blocks)
	}
	for i := range blocks[0].Rooms {
		a, b := blocks[0].Rooms[i], blocks[1].Rooms[i]
		if a.RoomID != i+1 || a.RoomID != b.RoomID || a.Name != b.Name {
			t.Fatal("room dropped or moved horizontally", a, b)
		}
	}
	last := blocks[0].Rooms[19]
	if last.Cells[0] == nil || last.Cells[1] != nil || last.Cells[2] == nil {
		t.Fatal("unassigned cell shows a name")
	}
	if blocks[0].Date != "2026-12-15" || blocks[2].Date != "2026-12-16" {
		t.Fatal("date split")
	}
}

func TestSchoolScheduleMatrixPDF(t *testing.T) {
	start := time.Date(2026, 12, 15, 8, 0, 0, 0, time.FixedZone("WIB", 7*3600))
	p := schoolProfile{schoolIdentity: schoolIdentity{Name: "SMA Percontohan", PrincipalName: "Kepala Sekolah", DeputyName: "Wakil Kepala Sekolah"}}
	p.Principal = schoolImage(t, 120)
	p.Deputy = schoolImage(t, 128)
	p.Stamp = schoolImage(t, 80)
	b, err := renderSchoolSchedule(p, scheduleFixture(20, 3, start), true)
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(b, []byte("/Type /Page\n")); n != 2 {
		t.Fatalf("20 rooms x 3 waves should occupy two readable A4 sheets, got %d", n)
	}
}
