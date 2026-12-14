package handlers

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"
)

func scheduleFixture(venueCount, waves int, start time.Time) []schoolDuty {
	var rows []schoolDuty
	subjects := []string{"Kimia", "Matematika", "Seni Budaya", "Bahasa Indonesia", "Biologi", "Informatika", "Fisika"}
	for wave := 1; wave <= waves; wave++ {
		starts := start.Add(time.Duration(wave-1) * 110 * time.Minute)
		for room := 1; room <= venueCount; room++ {
			if waves > 2 && wave == 2 && room == venueCount {
				continue
			}
			// Keep room 1 with identical supervisors across waves 1 & 2 on the same day to verify vertical merging.
			idWave := wave
			if room == 1 && wave == 2 {
				idWave = 1
			}
			firstCode := fmt.Sprintf("A%02d", (idWave-1)*venueCount+room)
			secondCode := fmt.Sprintf("B%02d", (idWave-1)*venueCount+room)
			if len(firstCode) > 4 {
				firstCode = fmt.Sprintf("A%03d", (room%90)+1)
			}
			if len(secondCode) > 4 {
				secondCode = fmt.Sprintf("B%03d", (room%90)+1)
			}
			first := fmt.Sprintf("Pengawas Simulasi %s", firstCode)
			if room == 4 && wave == 2 {
				first = "Dr. Nur Amalia Sri Mulyani Pramesti Kartika Putri, S.Pd., M.Pd."
			}
			rows = append(rows, schoolDuty{
				Assignment: wave*100 + room,
				Session:    wave,
				RoomID:     room,
				Start:      starts,
				End:        starts.Add(90 * time.Minute),
				Room:       fmt.Sprintf("Ruang %d", room),
				Wave:       fmt.Sprintf("Sesi %d", wave),
				Exam:       "Penilaian Akhir Semester",
				Subject:    subjects[(wave-1)%len(subjects)],
				First:      first,
				FirstCode:  firstCode,
				Second:     fmt.Sprintf("Pengawas Pendamping %s", secondCode),
				SecondCode: secondCode,
			})
		}
	}
	return rows
}

func TestSchoolScheduleMatrix(t *testing.T) {
	start := time.Date(2026, 12, 15, 8, 0, 0, 0, time.FixedZone("WIB", 7*3600))
	day1 := scheduleFixture(20, 3, start)
	day2 := scheduleFixture(6, 2, start.AddDate(0, 0, 1))
	for i := range day2 {
		day2[i].Session += 3
		day2[i].Assignment += 500
	}
	piket := map[int]schoolPiket{
		1: {Session: 1, First: "Guru Piket Satu", FirstCode: "PK1", Second: "Guru Piket Dua", SecondCode: "PK2"},
		2: {Session: 2, First: "Guru Piket Satu", FirstCode: "PK1", Second: "Guru Piket Dua", SecondCode: "PK2"},
		// Session 3 intentionally has no piket.
	}
	m := buildSchoolScheduleMatrix(append(day1, day2...), piket)
	if m.RoomCount != 20 || m.DayCount != 2 {
		t.Fatalf("unexpected counts: rooms=%d days=%d", m.RoomCount, m.DayCount)
	}
	if len(m.Panels) != 2 || len(m.Panels[0].Rooms) != 10 || len(m.Panels[1].Rooms) != 10 {
		t.Fatalf("20 rooms should split evenly into 2x10 panels, got %d panels", len(m.Panels))
	}
	if m.Panels[0].RoomRange != "Ruang 1 – Ruang 10" || m.Panels[1].RoomRange != "Ruang 11 – Ruang 20" {
		t.Fatalf("unexpected room ranges: %q | %q", m.Panels[0].RoomRange, m.Panels[1].RoomRange)
	}
	// Rows are chronological sessions (3 on day1 + 2 on day2 = 5 rows).
	if len(m.Panels[0].Rows) != 5 || len(m.Panels[1].Rows) != 5 {
		t.Fatalf("expected 5 session rows per panel, got %d / %d", len(m.Panels[0].Rows), len(m.Panels[1].Rows))
	}
	// Room 20 in session 2 is intentionally unassigned.
	if m.Panels[1].Rows[1].Cells[9] != nil {
		t.Fatal("unassigned room cell should be nil")
	}
	// Piket is explicit per session and never inferred when missing.
	if m.Panels[0].Rows[0].Piket == nil || m.Panels[0].Rows[0].Piket.FirstCode != "PK1" {
		t.Fatal("session 1 should include explicit piket")
	}
	if m.Panels[0].Rows[2].Piket != nil {
		t.Fatal("session 3 without piket must stay nil")
	}
	// Same-day room 1 sessions 1 & 2 share identical supervisor pair (eligible for merge).
	if !m.Panels[0].Rows[0].Cells[0].equalPair(m.Panels[0].Rows[1].Cells[0]) {
		t.Fatal("expected room 1 waves 1 & 2 to share identical pair")
	}
	if len(m.MissingCodes) != 0 {
		t.Fatalf("unexpected missing codes: %v", m.MissingCodes)
	}
}

func TestSchoolScheduleMatrixUncodedTeacherNeverFabricated(t *testing.T) {
	start := time.Date(2026, 12, 15, 8, 0, 0, 0, time.FixedZone("WIB", 7*3600))
	rows := []schoolDuty{{
		Assignment: 1, Session: 1, RoomID: 1, Room: "Ruang 1",
		Start: start, End: start.Add(90 * time.Minute),
		Wave: "Sesi 1", Exam: "PAS", Subject: "Biologi",
		FirstID: 10, First: "Guru Tanpa Kode", FirstCode: "",
		SecondID: 11, Second: "Guru Berkode", SecondCode: "GB1",
	}}
	m := buildSchoolScheduleMatrix(rows, nil)
	if len(m.MissingCodes) != 1 || m.MissingCodes[0] != "Guru Tanpa Kode" {
		t.Fatalf("expected uncoded teacher to be flagged, got %v", m.MissingCodes)
	}
	if len(m.MissingEntries) != 1 || m.MissingEntries[0].Marker != "(?1)" || m.MissingEntries[0].Name != "Guru Tanpa Kode" {
		t.Fatalf("expected traceable marker (?1), got %+v", m.MissingEntries)
	}
	if len(m.Legend) != 1 || m.Legend[0].Code != "GB1" {
		t.Fatalf("legend must only contain explicit codes, got %+v", m.Legend)
	}
	cell := m.Panels[0].Rows[0].Cells[0]
	if cell.FirstDisplay != "(?1)" || strings.Contains(cell.FirstDisplay, "GT") {
		t.Fatalf("uncoded teacher must never receive an inferred code, got %q", cell.FirstDisplay)
	}
}

func TestSchoolScheduleHistoricalDisambiguationAndMultiUncoded(t *testing.T) {
	day1 := time.Date(2026, 12, 15, 8, 0, 0, 0, time.FixedZone("WIB", 7*3600))
	day2 := day1.AddDate(0, 0, 1)
	// Simulate pre-existing historical snapshots where two distinct teachers shared raw code BS1
	// across dates/piket, plus two distinct uncoded teachers across sessions.
	rows := []schoolDuty{
		{
			Assignment: 1, Session: 1, RoomID: 1, Room: "Ruang 1",
			Start: day1, End: day1.Add(90 * time.Minute), Wave: "Sesi 1", Exam: "PAS", Subject: "Matematika",
			FirstID: 1, First: "Budi Santoso, S.Pd.", FirstCode: "BS1",
			SecondID: 10, Second: "Tanpa Kode Alpha", SecondCode: "",
		},
		{
			Assignment: 2, Session: 2, RoomID: 1, Room: "Ruang 1",
			Start: day1.Add(110 * time.Minute), End: day1.Add(200 * time.Minute), Wave: "Sesi 2", Exam: "PAS", Subject: "Kimia",
			FirstID: 2, First: "Bambang Susilo, M.Pd.", FirstCode: "BS1",
			SecondID: 11, Second: "Tanpa Kode Beta", SecondCode: "",
		},
		{
			Assignment: 3, Session: 3, RoomID: 1, Room: "Ruang 1",
			Start: day2, End: day2.Add(90 * time.Minute), Wave: "Sesi 1", Exam: "PAS", Subject: "Fisika",
			FirstID: 3, First: "Citra Dewi, S.Pd.", FirstCode: "CD1",
			SecondID: 1, Second: "Budi Santoso, S.Pd.", SecondCode: "BS1",
		},
	}
	piket := map[int]schoolPiket{
		3: {Session: 3, Teacher1ID: 2, First: "Bambang Susilo, M.Pd.", FirstCode: "BS1", Teacher2ID: 11, Second: "Tanpa Kode Beta", SecondCode: ""},
	}
	m := buildSchoolScheduleMatrix(rows, piket)
	// Legend must disambiguate BS1 into BS1#1 (Bambang) and BS1#2 (Budi) -> strictly 1 code per teacher.
	seenLegend := map[string]string{}
	for _, e := range m.Legend {
		if prev, dup := seenLegend[e.Code]; dup {
			t.Fatalf("duplicate legend code %s for %q and %q", e.Code, prev, e.Name)
		}
		seenLegend[e.Code] = e.Name
	}
	if seenLegend["BS1#1"] != "Bambang Susilo, M.Pd." || seenLegend["BS1#2"] != "Budi Santoso, S.Pd." {
		t.Fatalf("historical collision not disambiguated cleanly: %+v", m.Legend)
	}
	// Two uncoded teachers must receive distinct traceable markers (?1) and (?2).
	if len(m.MissingEntries) != 2 || m.MissingEntries[0].Marker != "(?1)" || m.MissingEntries[1].Marker != "(?2)" {
		t.Fatalf("expected two distinct uncoded markers, got %+v", m.MissingEntries)
	}
	// Session 1 (Budi + Alpha) and Session 2 (Bambang + Beta) on Day 1 MUST NOT be merged.
	c1 := m.Panels[0].Rows[0].Cells[0]
	c2 := m.Panels[0].Rows[1].Cells[0]
	if c1.equalPair(c2) {
		t.Fatalf("different teachers with historical same code or uncoded markers must never merge: %+v vs %+v", c1, c2)
	}
	if c1.FirstDisplay != "BS1#2" || c2.FirstDisplay != "BS1#1" || c1.SecondDisplay != "(?1)" || c2.SecondDisplay != "(?2)" {
		t.Fatalf("unexpected cell display labels: c1=%+v c2=%+v", c1, c2)
	}
	pk3 := m.Panels[0].Rows[2].Piket
	if pk3 == nil || pk3.FirstDisplay != "BS1#1" || pk3.SecondDisplay != "(?2)" {
		t.Fatalf("piket disambiguation mismatch: %+v", pk3)
	}
	p := schoolProfile{schoolIdentity: schoolIdentity{Name: "SMA Simulasi", PrincipalName: "Kepala", DeputyName: "Wakil"}}
	pdf, err := renderSchoolSchedule(p, rows, piket, false)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatalf("disambiguated PDF render failed: %v", err)
	}
}

func TestSchoolScheduleSamePairNotCarriedToUnusedThirdSession(t *testing.T) {
	start := time.Date(2026, 12, 16, 7, 30, 0, 0, time.FixedZone("WIB", 7*3600))
	rows := []schoolDuty{
		{Assignment: 1, Session: 1, RoomID: 1, Room: "Ruang 1", Start: start, End: start.Add(90 * time.Minute), Wave: "Sesi 1", Exam: "PAS", Subject: "Matematika", FirstID: 1, First: "Budi", FirstCode: "BS1", SecondID: 2, Second: "Siti", SecondCode: "ST1"},
		{Assignment: 2, Session: 1, RoomID: 2, Room: "Ruang 2", Start: start, End: start.Add(90 * time.Minute), Wave: "Sesi 1", Exam: "PAS", Subject: "Matematika", FirstID: 3, First: "Agus", FirstCode: "AG1", SecondID: 4, Second: "Dewi", SecondCode: "DW1"},
		{Assignment: 3, Session: 2, RoomID: 1, Room: "Ruang 1", Start: start.Add(120 * time.Minute), End: start.Add(210 * time.Minute), Wave: "Sesi 2", Exam: "PAS", Subject: "Bahasa", FirstID: 1, First: "Budi", FirstCode: "BS1", SecondID: 2, Second: "Siti", SecondCode: "ST1"},
		{Assignment: 4, Session: 2, RoomID: 2, Room: "Ruang 2", Start: start.Add(120 * time.Minute), End: start.Add(210 * time.Minute), Wave: "Sesi 2", Exam: "PAS", Subject: "Bahasa", FirstID: 3, First: "Agus", FirstCode: "AG1", SecondID: 4, Second: "Dewi", SecondCode: "DW1"},
		// Session 3 uses ONLY Ruang 2; Ruang 1 is NOT used in Sesi 3!
		{Assignment: 5, Session: 3, RoomID: 2, Room: "Ruang 2", Start: start.Add(240 * time.Minute), End: start.Add(330 * time.Minute), Wave: "Sesi 3", Exam: "PAS", Subject: "Kimia", FirstID: 5, First: "Eko", FirstCode: "EK1", SecondID: 6, Second: "Lina", SecondCode: "LN1"},
	}
	m := buildSchoolScheduleMatrix(rows, nil)
	r1 := m.Panels[0].Rows[0].Cells[0]
	r2 := m.Panels[0].Rows[1].Cells[0]
	r3 := m.Panels[0].Rows[2].Cells[0]
	if !r1.equalPair(r2) {
		t.Fatal("expected Ruang 1 Sesi 1 & Sesi 2 to share identical pair")
	}
	if r3 != nil {
		t.Fatalf("unused Ruang 1 in Sesi 3 must remain nil (never carried from Sesi 1-2), got %+v", r3)
	}
	p := schoolProfile{schoolIdentity: schoolIdentity{Name: "SMA Simulasi", PrincipalName: "Kepala", DeputyName: "Wakil"}}
	if pdf, err := renderSchoolSchedule(p, rows, nil, false); err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatalf("render failed: %v", err)
	}
}

func TestSchoolScheduleMatrixPDF(t *testing.T) {
	start := time.Date(2026, 12, 15, 8, 0, 0, 0, time.FixedZone("WIB", 7*3600))
	p := schoolProfile{schoolIdentity: schoolIdentity{Name: "SMA Simulasi Nusantara", Address: "Jl. Pendidikan Simulasi No. 10", PrincipalName: "Dr. Kepala Simulasi, M.Pd.", DeputyName: "Wakil Kesiswaan Simulasi, S.Pd."}}
	p.Logo = schoolImage(t, 72)
	p.Principal = schoolImage(t, 120)
	p.Deputy = schoolImage(t, 128)
	p.Stamp = schoolImage(t, 80)

	day1 := scheduleFixture(22, 3, start)
	day2 := scheduleFixture(22, 3, start.AddDate(0, 0, 1))
	for i := range day2 {
		day2[i].Session += 3
		day2[i].Assignment += 500
	}
	piket := map[int]schoolPiket{
		1: {Session: 1, First: "Piket Simulasi A", FirstCode: "PK1", Second: "Piket Simulasi B", SecondCode: "PK2"},
		2: {Session: 2, First: "Piket Simulasi A", FirstCode: "PK1", Second: "Piket Simulasi B", SecondCode: "PK2"},
		4: {Session: 4, First: "Piket Simulasi C", FirstCode: "PK3"},
	}
	b, err := renderSchoolSchedule(p, append(day1, day2...), piket, true)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b, []byte("%PDF-")) {
		t.Fatal("expected valid PDF output")
	}
	if n := bytes.Count(b, []byte("/Type /Page\n")); n < 2 {
		t.Fatalf("22 rooms x 2 dates x 3 waves with legend should span multiple readable A4 pages, got %d", n)
	}
}
