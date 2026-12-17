package handlers

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jung-kurt/gofpdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

const (
	attendanceLeft   = 11.0
	attendanceWidth  = 275.0
	attendanceBottom = 191.5
	attendanceLine   = 3.9
	attendanceTitle  = "Rekap kehadiran pengawas"
)

type attendanceSheet struct {
	*gofpdf.Fpdf
	school    schoolProfile
	period    string
	temporary bool
	top, y    float64
	waves     int
}

type attendanceColumn struct {
	title    string
	width    float64
	centered bool
}

func renderProctorAttendancePDF(report ProctorAttendanceReport, school schoolProfile) ([]byte, error) {
	if !schoolPrintable(school.Name) || !schoolPrintable(school.Address) || len(report.Room)+len(report.Piket) == 0 {
		return nil, errDocumentText
	}
	zone := report.Timezone
	if zone == "" {
		zone = school.Timezone
	}
	loc, _, zoneName := schoolLocation(zone)
	var first, last time.Time
	var remote, temporary bool
	waves := make(map[int]struct{})
	for _, slot := range report.Slots {
		if first.IsZero() || slot.Start.Before(first) {
			first = slot.Start
		}
		if last.IsZero() || slot.Start.After(last) {
			last = slot.Start
		}
		remote = remote || slot.Remote
		waves[slot.SessionID] = struct{}{}
		for _, s := range []string{slot.Room, slot.Exam, slot.Subject, slot.Wave} {
			if !schoolPrintable(s) {
				return nil, errDocumentText
			}
		}
	}
	if first.IsZero() {
		return nil, errDocumentText
	}
	for _, totals := range [][]ProctorTotal{report.Room, report.Piket} {
		for _, teacher := range totals {
			temporary = temporary || teacher.Unfilled > 0
		}
	}
	p := &attendanceSheet{Fpdf: gofpdf.New("L", "mm", "A4", ""), school: school, temporary: temporary || remote, waves: len(waves)}
	p.period = schoolDate(first.In(loc))
	if end := schoolDate(last.In(loc)); end != p.period {
		p.period += " – " + end
	}
	p.period += "   ·   " + zoneName
	p.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	p.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	if p.Error() != nil {
		return nil, p.Error()
	}
	p.SetTitle(attendanceTitle, true)
	p.SetCreator("Aether CBT", true)
	p.SetAutoPageBreak(false, 0)
	p.SetMargins(attendanceLeft, 10, attendanceLeft)
	p.SetCellMargin(0)

	// Both summaries precede the detail sheets, so staff may print totals alone.
	sections := []struct {
		role, title string
		totals      []ProctorTotal
	}{
		{"room", "Pengawas ruang", report.Room}, {"piket", "Piket", report.Piket},
	}
	summary := []attendanceColumn{{"No.", 11, true}, {"Kode", 20, true}, {"Nama guru", 114, false}, {"Dijadwalkan", 36, true}, {"Hadir", 27, true}, {"Tidak hadir", 34, true}, {"Belum diisi", 33, true}}
	p.next()
	for _, section := range sections {
		if len(section.totals) == 0 {
			continue
		}
		rows := make([][]string, 0, len(section.totals)+1)
		var total, present, absent, unfilled int
		for i, t := range section.totals {
			if !schoolPrintable(t.Name) || !schoolPrintable(t.Code) {
				return nil, errDocumentText
			}
			rows = append(rows, []string{strconv.Itoa(i + 1), t.Code, t.Name, strconv.Itoa(t.Total), strconv.Itoa(t.Present), strconv.Itoa(t.Absent), strconv.Itoa(t.Unfilled)})
			total += t.Total
			present += t.Present
			absent += t.Absent
			unfilled += t.Unfilled
		}
		rows = append(rows, []string{"", "", "Jumlah penugasan", strconv.Itoa(total), strconv.Itoa(present), strconv.Itoa(absent), strconv.Itoa(unfilled)})
		p.table(section.title, summary, rows, true)
	}
	p.next()
	for _, section := range sections {
		if len(section.totals) == 0 {
			continue
		}
		cols := []attendanceColumn{{"Tanggal", 27, false}, {"Waktu", 32, false}, {"Ujian dan gelombang", 69, false}}
		nameWidth := 97.0
		if section.role == "room" {
			cols = append(cols, attendanceColumn{"Ruang", 29, false})
			nameWidth -= 29
		}
		cols = append(cols, attendanceColumn{"Kode", 19, true}, attendanceColumn{"Nama guru", nameWidth, false}, attendanceColumn{"Kehadiran", 31, true})
		var rows [][]string
		for _, slot := range report.Slots {
			if slot.Role != section.role {
				continue
			}
			start, end := slot.Start.In(loc), slot.End.In(loc)
			labels := []string{}
			for _, label := range []string{slot.Exam, slot.Subject, slot.Wave} {
				if label != "" && (len(labels) == 0 || !strings.EqualFold(labels[len(labels)-1], label)) {
					labels = append(labels, label)
				}
			}
			label := strings.Join(labels, " · ")
			if slot.Remote {
				label += " *"
			}
			p.SetFont("Go", "", 9.1)
			if len(labels) > 1 && p.GetStringWidth(label) > cols[2].width-4.5 {
				label = strings.Join(labels[:len(labels)-1], " · ") + "\n" + labels[len(labels)-1]
				if slot.Remote {
					label += " *"
				}
			}
			for _, r := range slot.Rows {
				if !schoolPrintable(r.Name) || !schoolPrintable(r.Code) || !schoolPrintable(r.RecordedRoom) {
					return nil, errDocumentText
				}
				var status string
				switch r.Status {
				case "present":
					status = "Hadir"
				case "absent":
					status = "Tidak hadir"
				case "unfilled":
					status = "Belum diisi"
				default:
					return nil, errDocumentText
				}
				row := []string{schoolShortDate(start), schoolClockSpan(start, end), label}
				if section.role == "room" {
					room := slot.Room
					if r.RecordedRoom != "" && r.RecordedRoom != slot.Room {
						room = r.RecordedRoom + "\n(saat dicatat)"
					}
					row = append(row, room)
				}
				rows = append(rows, append(row, r.Code, r.Name, status))
			}
		}
		if len(rows) == 0 {
			return nil, errDocumentText
		}
		p.table("Rincian "+strings.ToLower(section.title), cols, rows, false)
	}
	pages := p.PageNo()
	for n := 1; n <= pages; n++ {
		p.SetPage(n)
		p.SetDrawColor(151, 165, 176)
		p.Line(attendanceLeft, 195, attendanceLeft+attendanceWidth, 195)
		p.SetTextColor(70, 84, 98)
		p.SetFont("Go", "", 8.3)
		if remote {
			p.Text(attendanceLeft, 200, "* Kehadiran gelombang yang dialihkan dicatat di server pelaksana.")
		}
		p.right(200, fmt.Sprintf("Halaman %d dari %d", n, pages))
	}
	var out bytes.Buffer
	if err := p.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func (p *attendanceSheet) right(y float64, text string) {
	p.Text(attendanceLeft+attendanceWidth-p.GetStringWidth(text), y, text)
}

func (p *attendanceSheet) next() {
	p.AddPage()
	p.SetTextColor(24, 34, 46)
	x := attendanceLeft
	if len(p.school.Logo) > 0 {
		schoolImageBox(p.Fpdf, "school", p.school.Logo, x, 9, 14, 14)
		x += 18
	}
	p.SetFont("Go", "B", 11)
	y := 13.2
	for _, line := range p.SplitText(p.school.Name, attendanceLeft+attendanceWidth-x-100) {
		p.Text(x, y, line)
		y += 4.8
	}
	p.SetTextColor(72, 86, 100)
	p.SetFont("Go", "", 8.4)
	for _, line := range p.SplitText(p.school.Address, attendanceLeft+attendanceWidth-x-100) {
		p.Text(x, y, line)
		y += 3.8
	}
	p.SetTextColor(24, 34, 46)
	p.SetFont("Go", "B", 13)
	p.right(13.2, attendanceTitle)
	p.SetFont("Go", "", 8.8)
	p.right(18.1, p.period)
	caption := fmt.Sprintf("%d gelombang", p.waves)
	if p.temporary {
		caption += "   ·   Sementara"
		p.SetFont("Go", "B", 8.8)
		p.SetTextColor(136, 73, 15)
	}
	p.right(22.7, caption)
	p.y = max(25.7, y)
	p.SetFillColor(30, 49, 68)
	p.Rect(attendanceLeft, p.y, attendanceWidth, 0.55, "F")
	p.y += 3
	p.top = p.y
}

// Keep a row together when possible. A single exceptionally long value can
// span a page, in which case continue its lines under the same column labels.
func (p *attendanceSheet) table(title string, cols []attendanceColumn, rows [][]string, summary bool) {
	const heading = 16.0
	header := func() {
		p.SetFont("Go", "B", 10.5)
		p.SetTextColor(24, 34, 46)
		p.Text(attendanceLeft, p.y+4.6, title)
		p.y += 7.5
		p.SetFillColor(227, 234, 240)
		p.Rect(attendanceLeft, p.y, attendanceWidth, 8.5, "F")
		p.SetFont("Go", "B", 8.7)
		x := attendanceLeft
		for _, col := range cols {
			p.cellText(x, p.y+5.4, col, col.title)
			x += col.width
		}
		p.y += 8.5
	}
	if p.y > p.top {
		p.y += 5
	}
	for i, row := range rows {
		total := summary && i == len(rows)-1
		style := ""
		if total {
			style = "B"
		}
		p.SetFont("Go", style, 9.1)
		lines := make([][]string, len(cols))
		count := 1
		for c, col := range cols {
			lines[c] = p.SplitText(row[c], col.width-4.5)
			count = max(count, len(lines[c]))
		}
		need := float64(count)*attendanceLine + 3.2
		if summary && i == len(rows)-2 {
			need += attendanceLine + 3.2
		}
		if i == 0 {
			need += heading
		}
		if p.y > p.top && p.y+need > attendanceBottom {
			p.next()
			header()
		} else if i == 0 {
			header()
		}
		for lo := 0; lo < count; {
			fit := int((attendanceBottom - p.y - 3.2) / attendanceLine)
			if fit < 1 {
				p.next()
				header()
				continue
			}
			hi := min(lo+fit, count)
			h := attendanceLine*float64(hi-lo) + 3.2
			if total || i%2 == 1 {
				p.SetFillColor(246, 248, 250)
				if total {
					p.SetFillColor(230, 239, 243)
				}
				p.Rect(attendanceLeft, p.y, attendanceWidth, h, "F")
			}
			p.SetFont("Go", style, 9.1)
			x := attendanceLeft
			for c, col := range cols {
				cell := lines[c]
				n := max(0, min(hi, len(cell))-lo)
				y := p.y + (h-attendanceLine*float64(n))/2 + 3.05
				for k := 0; k < n; k++ {
					p.cellText(x, y, col, cell[lo+k])
					y += attendanceLine
				}
				x += col.width
			}
			p.y += h
			p.SetDrawColor(188, 200, 210)
			p.SetLineWidth(0.16)
			p.Line(attendanceLeft, p.y, attendanceLeft+attendanceWidth, p.y)
			lo = hi
			if lo < count {
				p.next()
				header()
			}
		}
	}
}

func (p *attendanceSheet) cellText(x, y float64, col attendanceColumn, text string) {
	if col.centered {
		p.Text(x+(col.width-p.GetStringWidth(text))/2, y, text)
	} else {
		p.Text(x+2, y, text)
	}
}
