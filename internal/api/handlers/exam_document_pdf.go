package handlers

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"time"
	_ "time/tzdata" // Local HTTPS/LAN deployments and minimal container images may lack zoneinfo.

	"github.com/jung-kurt/gofpdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
)

var errDocumentText = errors.New("unsupported document text")

// gofpdf indexes a BMP width table by rune. Reject unsupported characters at
// preview, rather than printing a different spelling for a student's name.
func printableDocument(d documentSnapshot) bool {
	font, err := sfnt.Parse(goregular.TTF)
	if err != nil {
		return false
	}
	var buf sfnt.Buffer
	texts := []string{d.School, d.Title, d.Room, d.Wave, d.Subject, d.Exam, d.Signer, d.Notes, d.Address}
	for _, teacher := range d.Supervisors {
		texts = append(texts, teacher.Name)
	}
	for _, p := range d.Students {
		texts = append(texts, p.Name, p.Class, p.Number)
	}
	for _, s := range texts {
		if !validDocumentText(s, 1500, true) {
			return false
		}
		for _, r := range s {
			if r == '\n' {
				continue
			}
			i, e := font.GlyphIndex(&buf, r)
			if e != nil || i == 0 {
				return false
			}
		}
	}
	return true
}

// Include the display time and official school zone in the approved snapshot.
// Never depend on the printing device or server host's local timezone.
func documentScheduleIn(start, end time.Time, tz string) string {
	loc, _, zoneLabel := schoolLocation(tz)
	a, b := start.In(loc), end.In(loc)
	day := []string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"}
	month := []string{"", "Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}
	date := func(t time.Time) string {
		return fmt.Sprintf("%s, %d %s %d", day[t.Weekday()], t.Day(), month[t.Month()], t.Year())
	}
	if date(a) == date(b) {
		return date(a) + "   ·   " + a.Format("15.04") + "–" + b.Format("15.04") + " " + zoneLabel
	}
	return date(a) + " " + a.Format("15.04") + " " + zoneLabel + " – " + date(b) + " " + b.Format("15.04") + " " + zoneLabel
}

func documentSchedule(start, end time.Time) string {
	return documentScheduleIn(start, end, "Asia/Jakarta")
}

// Positions and wrapping are measured in millimetres (A4, portrait).
// Unified monochrome-safe school document family shared with Jadwal Pengawas.
type examSheet struct {
	*gofpdf.Fpdf
	d     documentSnapshot
	y     float64
	title string
}

const (
	sheetLeft   = 14.0
	sheetRight  = 196.0
	sheetWidth  = sheetRight - sheetLeft // 182.0 mm
	sheetBottom = 273.0
)

func (p *examSheet) ink()          { p.SetTextColor(24, 34, 46) }
func (p *examSheet) muted()        { p.SetTextColor(78, 88, 100) }
func (p *examSheet) borderStrong() { p.SetDrawColor(55, 65, 81); p.SetLineWidth(0.26) }
func (p *examSheet) borderLight()  { p.SetDrawColor(168, 178, 189); p.SetLineWidth(0.18) }

func renderExamDocument(d documentSnapshot, signed time.Time, strokes, partner [][][]int) ([]byte, error) {
	p := examSheet{Fpdf: gofpdf.New("P", "mm", "A4", ""), d: d, title: "Daftar hadir peserta ujian"}
	if d.Kind == "report" {
		p.title = "Berita acara pelaksanaan ujian"
	}
	p.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	p.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	if p.Error() != nil {
		return nil, p.Error()
	}
	p.SetMargins(sheetLeft, 12, sheetLeft)
	p.SetAutoPageBreak(false, 0)
	p.SetCreator("Aether CBT", true)
	p.SetTitle(p.title+" · "+d.Exam, true)
	p.SetCreationDate(signed)
	p.ink()
	p.borderLight()
	p.next()
	if err := p.letterhead(); err != nil {
		return nil, err
	}
	p.details()
	names := d.Supervisors
	if len(names) == 0 {
		names = []documentSupervisor{{Name: d.Signer, Signed: !d.paper}}
		if d.paper {
			names = append(names, documentSupervisor{})
		}
	}
	signHeight := 45.0
	p.SetFont("Go", "B", 9.5)
	for _, n := range names {
		signHeight = max(signHeight, 40+4.6*float64(max(1, len(p.SplitText(n.Name, 82)))))
	}
	if d.Kind == "report" && d.paper {
		p.paperReportBody(signHeight)
	} else if d.Kind == "report" {
		if d.Present < len(d.Students) {
			p.ensure(27)
			p.heading("Peserta tidak hadir")
			p.table(0)
		}
		p.SetFont("Go", "", 10)
		lines := p.SplitText(d.Notes, sheetWidth)
		if len(lines) <= 3 {
			p.ensure(signHeight + 22 + 5.2*float64(len(lines)))
		} else {
			p.ensure(20)
		}
		p.heading("Catatan pelaksanaan")
		for i, line := range lines {
			if p.y+5.2 > sheetBottom || (len(lines)-i <= 3 && p.y+5.2*float64(len(lines)-i)+signHeight+14 > sheetBottom) {
				p.next()
				p.heading("Catatan pelaksanaan (lanjutan)")
			}
			p.ink()
			p.SetFont("Go", "", 10)
			p.Text(sheetLeft, p.y+3.8, line)
			p.y += 5.2
		}
		p.y += 5
		p.ensure(signHeight + 9)
		p.ink()
		p.SetFont("Go", "", 9.6)
		p.Text(sheetLeft, p.y+3.8, "Demikian berita acara ini dibuat sesuai dengan pelaksanaan ujian di ruang tersebut.")
		p.y += 8.5
	} else {
		p.table(signHeight + 3)
	}
	p.signatures(names, signHeight, strokes, partner)
	loc, _, zoneLabel := schoolLocation(d.Timezone)
	pages := p.PageNo()
	for page := 1; page <= pages; page++ {
		p.SetPage(page)
		p.borderLight()
		p.Line(sheetLeft, 278, sheetRight, 278)
		p.muted()
		p.SetFont("Go", "", 8.0)
		left := p.title
		if !d.paper {
			left += fmt.Sprintf("   ·   Versi %d   ·   %s %s", d.Version, signed.In(loc).Format("02/01/2006 15.04"), zoneLabel)
		} else {
			left += "   ·   Formulir cetak (tanda tangan manual)"
		}
		p.Text(sheetLeft, 283.5, left)
		label := fmt.Sprintf("Halaman %d dari %d", page, pages)
		p.Text(sheetRight-p.GetStringWidth(label), 283.5, label)
	}
	var buf bytes.Buffer
	if err := p.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (p *examSheet) center(x, y float64, s string) { p.Text(x-p.GetStringWidth(s)/2, y, s) }
func (p *examSheet) rightText(x, y float64, s string) {
	p.Text(x-p.GetStringWidth(s), y, s)
}

func (p *examSheet) next() {
	p.AddPage()
	p.y = 12
	if p.PageNo() == 1 {
		return
	}
	p.ink()
	p.SetFont("Go", "B", 9.0)
	schoolLabel := p.d.School
	if schoolLabel == "" {
		schoolLabel = p.title
	}
	p.Text(sheetLeft, 15.5, schoolLabel)
	schoolW := p.GetStringWidth(schoolLabel)
	p.muted()
	p.SetFont("Go", "", 8.4)
	if p.d.School != "" {
		p.Text(sheetLeft+schoolW+2.5, 15.5, "·   "+p.title)
	}
	p.rightText(sheetRight, 15.5, p.d.Room+"  ·  "+p.d.Wave)
	p.y = 19.5
	for _, line := range p.SplitText(p.d.Exam, sheetWidth) {
		p.Text(sheetLeft, p.y, line)
		p.y += 4.0
	}
	p.borderStrong()
	p.Line(sheetLeft, p.y-0.8, sheetRight, p.y-0.8)
	p.y += 3.5
}

func (p *examSheet) ensure(height float64) {
	if p.y+height > sheetBottom {
		p.next()
	}
}

func (p *examSheet) letterhead() error {
	d := p.d
	cx := sheetLeft + sheetWidth/2
	width := sheetWidth - 4.0
	if len(d.logo) > 0 {
		opt := gofpdf.ImageOptions{ImageType: "PNG"}
		logo := p.RegisterImageOptionsReader("school", opt, bytes.NewReader(d.logo))
		if logo == nil || p.Error() != nil {
			return errors.New("invalid school logo")
		}
		w, h := logo.Extent()
		scale := 16.5 / max(w, h)
		p.ImageOptions("school", sheetLeft+9-w*scale/2, 20.5-h*scale/2, w*scale, h*scale, false, opt, 0, "")
		width = 140
	}
	p.SetFont("Go", "B", 13.5)
	school := p.SplitText(strings.ToUpper(d.School), width)
	p.SetFont("Go", "", 8.8)
	address := []string{}
	if strings.TrimSpace(d.Address) != "" {
		address = p.SplitText(d.Address, width)
	}
	height := float64(len(school))*5.6 + float64(len(address))*4.0
	if len(d.logo) > 0 {
		p.y += max(0, (17-height)/2)
	}
	p.ink()
	p.SetFont("Go", "B", 13.5)
	for _, line := range school {
		p.center(cx, p.y+4.6, line)
		p.y += 5.6
	}
	p.muted()
	p.SetFont("Go", "", 8.8)
	for _, line := range address {
		p.center(cx, p.y+3.5, line)
		p.y += 4.0
	}
	if len(d.logo) > 0 {
		p.y = max(30, p.y)
	}
	p.y += 2.2
	p.SetFillColor(34, 45, 58)
	p.Rect(sheetLeft, p.y, sheetWidth, 0.65, "F")
	p.borderStrong()
	p.Line(sheetLeft, p.y+1.4, sheetRight, p.y+1.4)
	p.ink()
	p.SetFont("Go", "B", 11.8)
	p.center(cx, p.y+8.4, strings.ToUpper(p.title))
	p.y += 10.2
	p.muted()
	p.SetFont("Go", "", 9.2)
	for _, line := range p.SplitText(d.Title, sheetWidth) {
		p.center(cx, p.y+3.5, line)
		p.y += 4.4
	}
	p.y += 3.5
	return nil
}

func (p *examSheet) heading(s string) {
	p.ink()
	p.SetFont("Go", "B", 10)
	p.Text(sheetLeft, p.y+4.0, s)
	p.y += 6.8
}

// Structured school-form header block (key-value details on left, compact
// bordered participant tally on right) rather than a dashboard KPI strip.
func (p *examSheet) details() {
	d := p.d
	exam := d.Exam
	if d.Subject != "" && !strings.Contains(strings.ToLower(d.Exam), strings.ToLower(d.Subject)) {
		exam += " · " + d.Subject
	}
	startY := p.y
	leftValX := sheetLeft + 27.5
	leftValW := 96.5 // ends around x = 138
	leftY := startY

	rows := [][2]string{
		{"Ujian / Mapel", exam},
		{"Ruang / Sesi", d.Room + "  ·  " + d.Wave},
		{"Jadwal", d.Schedule},
	}
	for _, pair := range rows {
		p.muted()
		p.SetFont("Go", "", 9.0)
		p.Text(sheetLeft, leftY+3.8, pair[0])
		p.Text(leftValX-2.5, leftY+3.8, ":")
		p.ink()
		p.SetFont("Go", "B", 9.0)
		lines := p.SplitText(pair[1], leftValW)
		if len(lines) == 0 {
			lines = []string{"—"}
		}
		for _, line := range lines {
			p.Text(leftValX, leftY+3.8, line)
			leftY += 4.6
		}
		leftY += 0.8
	}

	// Compact bordered tally box on the right (monochrome-friendly, no heavy KPI card).
	boxX := sheetRight - 53.0
	boxW := 53.0
	rowH := 5.8
	present, absent := strconv.Itoa(d.Present), strconv.Itoa(len(d.Students)-d.Present)
	if d.paper && !d.attendanceKnown {
		present = ""
		absent = ""
	}
	stats := [][2]string{
		{"Terdaftar", strconv.Itoa(len(d.Students))},
		{"Hadir", present},
		{"Tidak hadir", absent},
	}
	boxH := rowH * float64(len(stats))
	p.borderStrong()
	p.Rect(boxX, startY, boxW, boxH, "D")
	for i, stat := range stats {
		ry := startY + float64(i)*rowH
		if i > 0 {
			p.borderLight()
			p.Line(boxX, ry, boxX+boxW, ry)
		}
		p.muted()
		p.SetFont("Go", "", 8.6)
		p.Text(boxX+2.4, ry+4.0, stat[0])
		p.ink()
		p.SetFont("Go", "B", 9.0)
		if stat[1] == "" {
			p.borderLight()
			p.Line(boxX+30, ry+4.4, boxX+boxW-2.4, ry+4.4)
		} else {
			p.rightText(boxX+boxW-2.4, ry+4.0, stat[1])
		}
	}

	p.y = math.Max(leftY, startY+boxH) + 3.0

	if d.paper && d.Kind == "report" {
		_, _, zoneLabel := schoolLocation(d.Timezone)
		p.muted()
		p.SetFont("Go", "", 9.0)
		p.Text(sheetLeft, p.y+3.8, "Waktu aktual")
		p.Text(leftValX-2.5, p.y+3.8, ":")
		p.borderLight()
		p.Line(leftValX, p.y+4.4, leftValX+34, p.y+4.4)
		p.Text(leftValX+36, p.y+3.8, "s.d.")
		p.Line(leftValX+45, p.y+4.4, leftValX+79, p.y+4.4)
		p.ink()
		p.SetFont("Go", "B", 9.0)
		p.Text(leftValX+81.5, p.y+3.8, zoneLabel)
		p.y += 8.2
	} else {
		p.y += 2.0
	}
}

// Overall row number, not page-local, determines the active writing column.
func paperSignatureColumn(row int) int { return 4 + (row-1)%2 }

func (p *examSheet) table(reserve float64) {
	d := p.d
	headings := []string{"No.", "No. peserta", "Nama peserta", "Kelas", "Kehadiran"}
	xs := []float64{sheetLeft, sheetLeft + 9, sheetLeft + 37, sheetLeft + 127, sheetLeft + 151, sheetRight}
	manual := d.paper && d.Kind == "attendance"
	if manual {
		headings = []string{"No.", "No. peserta", "Nama peserta", "Kelas", "Tanda tangan", ""}
		xs = []float64{sheetLeft, sheetLeft + 9, sheetLeft + 35, sheetLeft + 94, sheetLeft + 117, sheetLeft + 149.5, sheetRight}
	} else if d.Kind == "report" {
		headings = headings[:4]
		xs = []float64{sheetLeft, sheetLeft + 9, sheetLeft + 39, sheetLeft + 154, sheetRight}
	}

	type measuredRow struct {
		n     int
		cells [6][]string
		h     float64
	}
	rows := []measuredRow{}
	p.SetFont("Go", "", 8.8)
	n := 0
	for _, s := range d.Students {
		if d.Kind == "report" && s.Present != nil && *s.Present {
			continue
		}
		n++
		status := ""
		if !manual && d.Kind == "attendance" {
			status = "Tidak hadir"
			if s.Present != nil && *s.Present {
				status = "Hadir"
			}
		}
		var cells [6][]string
		maxLines := 1
		vals := []string{strconv.Itoa(n), s.Number, s.Name, s.Class, status, ""}[:len(headings)]
		for col, v := range vals {
			if manual && col >= 4 {
				continue
			}
			cells[col] = p.SplitText(v, xs[col+1]-xs[col]-2.4)
			maxLines = max(maxLines, len(cells[col]))
		}
		h := float64(maxLines)*4.0 + 3.2
		if manual {
			h = max(h, 12.5)
		}
		rows = append(rows, measuredRow{n: n, cells: cells, h: h})
	}

	header := func() {
		const headerH = 8.0
		p.SetFillColor(236, 240, 244)
		p.Rect(sheetLeft, p.y, sheetWidth, headerH, "F")
		p.borderStrong()
		p.Rect(sheetLeft, p.y, sheetWidth, headerH, "D")
		p.borderLight()
		for col := 1; col < len(xs)-1; col++ {
			if manual && col == 5 {
				// Merged "Tanda tangan" header across the two alternating signature columns.
				continue
			}
			p.Line(xs[col], p.y, xs[col], p.y+headerH)
		}
		p.ink()
		p.SetFont("Go", "B", 8.6)
		for col, v := range headings {
			if manual && col == 5 {
				continue
			}
			if manual && col == 4 {
				p.center((xs[4]+xs[6])/2, p.y+5.2, v)
			} else if col == 0 {
				p.center((xs[0]+xs[1])/2, p.y+5.2, v)
			} else {
				p.Text(xs[col]+1.5, p.y+5.2, v)
			}
		}
		p.y += headerH
	}

	p.ensure(21)
	header()

	willBreakBefore := func(rowIdx int, curY float64) bool {
		remCount := len(rows) - rowIdx
		remH := 0.0
		if reserve > 0 && remCount <= 3 {
			for k := rowIdx; k < len(rows); k++ {
				remH += rows[k].h
			}
		}
		return curY+rows[rowIdx].h > sheetBottom || (reserve > 0 && remCount <= 3 && curY+remH+reserve > sheetBottom)
	}

	for idx, r := range rows {
		// Pre-computed exact remaining height prevents leaving signatures orphaned alone on the last page.
		if willBreakBefore(idx, p.y) {
			p.next()
			if d.Kind == "report" {
				p.heading("Peserta tidak hadir (lanjutan)")
			}
			header()
		}
		if manual {
			active := paperSignatureColumn(r.n)
			quiet := 9 - active
			p.SetFillColor(243, 245, 247)
			p.Rect(xs[quiet], p.y, xs[quiet+1]-xs[quiet], r.h, "F")
			p.muted()
			p.SetFont("Go", "", 7.6)
			p.Text(xs[active]+1.8, p.y+3.8, strconv.Itoa(r.n)+".")
		} else if r.n%2 == 0 {
			p.SetFillColor(249, 250, 251)
			p.Rect(sheetLeft, p.y, sheetWidth, r.h, "F")
		}

		p.borderLight()
		for col := 1; col < len(xs)-1; col++ {
			p.Line(xs[col], p.y, xs[col], p.y+r.h)
		}
		p.borderStrong()
		p.Line(sheetLeft, p.y, sheetLeft, p.y+r.h)
		p.Line(sheetRight, p.y, sheetRight, p.y+r.h)

		p.ink()
		p.SetFont("Go", "", 8.8)
		for col, lines := range r.cells {
			if len(lines) == 0 {
				continue
			}
			topY := p.y + (r.h-4.0*float64(len(lines)))/2
			for j, line := range lines {
				if col == 0 {
					p.center((xs[0]+xs[1])/2, topY+3.0+float64(j)*4.0, line)
				} else {
					p.Text(xs[col]+1.5, topY+3.0+float64(j)*4.0, line)
				}
			}
		}
		p.y += r.h
		if idx == len(rows)-1 || willBreakBefore(idx+1, p.y) {
			p.borderStrong()
		} else {
			p.borderLight()
		}
		p.Line(sheetLeft, p.y, sheetRight, p.y)
	}
	p.y += 4
}

func (p *examSheet) signatures(names []documentSupervisor, height float64, strokes, partner [][][]int) {
	p.ensure(height)
	p.y += 7
	for i, n := range names {
		x := 105.0
		title := "Pengawas ruang"
		if len(names) == 2 {
			x = 59 + 92*float64(i)
			title = []string{"Pengawas I", "Pengawas II"}[i]
		}
		p.ink()
		p.SetFont("Go", "", 9.4)
		p.center(x, p.y+3, title)
		if !p.d.paper && n.Signed {
			points := strokes
			if n.ID != p.d.SubmitterID {
				points = partner
			}
			p.SetLineCapStyle("round")
			p.SetLineWidth(0.5)
			p.SetDrawColor(22, 46, 82)
			for _, stroke := range points {
				for j := 1; j < len(stroke); j++ {
					a, b := stroke[j-1], stroke[j]
					p.Line(x-34+0.068*float64(a[0]), p.y+5+0.068*float64(a[1]), x-34+0.068*float64(b[0]), p.y+5+0.068*float64(b[1]))
				}
			}
			p.borderLight()
		} else if !p.d.paper {
			p.muted()
			p.SetFont("Go", "", 9.0)
			p.center(x, p.y+16, "Tidak menandatangani")
		}
		p.ink()
		p.SetFont("Go", "B", 9.5)
		if p.d.paper {
			p.borderStrong()
			p.Line(x-34, p.y+26, x+34, p.y+26)
		}
		for j, line := range p.SplitText(n.Name, 82) {
			p.center(x, p.y+30+float64(j)*4.6, line)
		}
	}
}

// A paper report contains witnessed fields to complete by hand. Do not
// render the digital closing statement or any prior signature on this form.
func (p *examSheet) paperReportBody(signatureHeight float64) {
	if p.d.attendanceKnown {
		if p.d.Present < len(p.d.Students) {
			p.ensure(29)
			p.heading("1. Peserta tidak hadir")
			p.table(0)
		} else {
			p.ensure(17)
			p.heading("1. Peserta tidak hadir")
			p.ink()
			p.SetFont("Go", "", 9.5)
			p.Text(sheetLeft, p.y+3.8, "Tidak ada peserta tidak hadir (berdasarkan daftar hadir digital).")
			p.y += 9.5
		}
	} else {
		p.ensure(46)
		p.heading("1. Peserta tidak hadir (nomor peserta / nama)")
		p.writingLines(4)
	}
	p.ensure(62 + signatureHeight)
	p.heading("2. Catatan pelaksanaan dan tindak lanjut")
	p.writingLines(5)
	p.muted()
	p.SetFont("Go", "", 9.2)
	p.Text(sheetLeft, p.y+3.2, "Tanggal penandatanganan")
	p.Text(sheetLeft+42, p.y+3.2, ":")
	p.borderLight()
	p.Line(sheetLeft+45, p.y+3.8, sheetLeft+112, p.y+3.8)
	p.y += 8.0
}

func (p *examSheet) writingLines(count int) {
	p.borderLight()
	for i := 0; i < count; i++ {
		p.y += 8.4
		p.Line(sheetLeft, p.y, sheetRight, p.y)
	}
	p.y += 6.5
}
