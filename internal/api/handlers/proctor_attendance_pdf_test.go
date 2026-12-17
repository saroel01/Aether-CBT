package handlers

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"
)

func attendancePDFSample(rooms int) ProctorAttendanceReport {
	report := ProctorAttendanceReport{Timezone: "Asia/Makassar"}
	start := time.Date(2026, 12, 16, 23, 30, 0, 0, time.UTC)
	for i := 1; i <= rooms; i++ {
		code := fmt.Sprintf("G%02d", i)
		name := fmt.Sprintf("Nur Fitriani %02d, S.Pd.", i)
		if i == rooms && i > 1 {
			name = strings.Repeat("Wijaya ", 21) + "Émilia"
		}
		report.Room = append(report.Room, ProctorTotal{TeacherID: i, Name: name, Code: code, Total: 3, Present: 1, Absent: 1, Unfilled: 1})
	}
	for day, status := range []string{"present", "absent", "unfilled"} {
		at := start.AddDate(0, 0, day)
		for _, teacher := range report.Room {
			report.Slots = append(report.Slots, ProctorSlot{SessionID: day + 1, RoomID: teacher.TeacherID, Room: fmt.Sprintf("Lab %d", teacher.TeacherID), Role: "room", Wave: "Gelombang 1", Subject: "Kimia", Exam: "Ujian Semester", Start: at, End: at.Add(time.Hour), Rows: []ProctorRow{{TeacherID: teacher.TeacherID, Name: teacher.Name, Code: teacher.Code, Status: status}}})
		}
	}
	// The same teacher on a different wave counts separately for piket.
	at := start.Add(2 * time.Hour)
	report.Piket = []ProctorTotal{{TeacherID: 1, Code: "G01", Name: report.Room[0].Name, Total: 1, Present: 1}}
	report.Slots = append(report.Slots, ProctorSlot{SessionID: 4, Role: "piket", Wave: "Gelombang 2", Subject: "Fisika", Exam: "Ujian Semester", Start: at, End: at.Add(time.Hour), Rows: []ProctorRow{{TeacherID: 1, Code: "G01", Name: report.Room[0].Name, Status: "present"}}})
	return report
}

func TestProctorAttendancePDF(t *testing.T) {
	school := schoolProfile{schoolIdentity: schoolIdentity{Name: "Sekolah Percontohan", Address: "Jalan Pendidikan", PrincipalName: "Never display"}, Logo: schoolImage(t, 72)}
	report := attendancePDFSample(24)
	report.Slots[0].Rows[0].RecordedRoom = "Aula Barat"
	raw, err := renderProctorAttendancePDF(report, school)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(raw, []byte("%PDF-")) || !bytes.Contains(raw, []byte("/Subtype /Image")) || !bytes.Contains(raw, []byte("/MediaBox [0 0 841.89 595.28]")) {
		t.Fatal("expected a branded A4 landscape document")
	}
	doc := extractPDF(t, raw)
	if doc.PageCount < 4 {
		t.Fatalf("only %d pages", doc.PageCount)
	}
	var full strings.Builder
	for _, p := range doc.Pages {
		txt := strings.Join(p.TextRuns, "|")
		for _, want := range []string{"Sekolah Percontohan", "Rekap kehadiran pengawas", "Sementara", "Nama guru", fmt.Sprintf("Halaman %d dari %d", p.Page, doc.PageCount)} {
			if !strings.Contains(txt, want) {
				t.Errorf("page %d missing %q", p.Page, want)
			}
		}
		full.WriteString(txt)
	}
	txt := full.String()
	for _, want := range []string{"Pengawas ruang", "Rincian pengawas ruang", "Piket", "Rincian piket", "Dijadwalkan|Hadir|Tidak hadir|Belum diisi", "G01|Nur Fitriani 01, S.Pd.|3|1|1|1", "G01|Nur Fitriani 01, S.Pd.|1|1|0|0", "17 Des 2026", "07.30–08.30", "WITA", "Gelombang 2", "Aula Barat", "(saat dicatat)", "Lab 24", "Fisika", "Kimia"} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Count(txt, "Émilia") != 4 || strings.Contains(txt, "Never display") {
		t.Fatal("long name was clipped or unrelated official included")
	}
}

func TestProctorAttendancePDFCompleteAndRemote(t *testing.T) {
	report := attendancePDFSample(1)
	report.Room = nil
	report.Slots = report.Slots[3:]

	school := schoolProfile{}
	raw, err := renderProctorAttendancePDF(report, school)
	if err != nil {
		t.Fatal(err)
	}
	if testPDFContains(t, raw, "Sementara") || testPDFContains(t, raw, "Pengawas ruang") {
		t.Fatal("unexpected report scope or remote note")
	}
	report.Slots[0].Remote = true
	raw, err = renderProctorAttendancePDF(report, school)
	if err != nil || !testPDFContains(t, raw, "Sementara") || !testPDFContains(t, raw, "server pelaksana") {
		t.Fatal("remote records require a provisional note")
	}
	report.Piket[0].Name = "Nama 🖊"
	if _, err := renderProctorAttendancePDF(report, school); err == nil {
		t.Fatal("unsupported glyph silently lost")
	}
}

func TestProctorAttendancePDFOverflow(t *testing.T) {
	report := attendancePDFSample(1)
	school := schoolProfile{schoolIdentity: schoolIdentity{Name: strings.Repeat("Sekolah ", 40), Address: strings.Repeat("Alamat ", 60)}}
	report.Slots[0].Room = strings.Repeat("W", 500) + "X"
	report.Slots[0].Exam = strings.Repeat("Ujian ", 80)
	report.Slots[0].Subject = strings.Repeat("Kursus ", 72)
	report.Slots[0].Wave = strings.Repeat("W", 511) + "Y"
	raw, err := renderProctorAttendancePDF(report, school)
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for _, page := range extractPDF(t, raw).Pages {
		txt := strings.Join(page.TextRuns, " ")
		if !strings.Contains(txt, "Nama guru") {
			t.Errorf("page %d has no table", page.Page)
		}
		text.WriteString(txt)
	}
	if !strings.Contains(text.String(), "X") || !strings.Contains(text.String(), "Y") {
		t.Fatal("end of overlong column was lost")
	}
}
