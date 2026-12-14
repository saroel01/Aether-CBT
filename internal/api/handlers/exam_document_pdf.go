package handlers

import (
	"bytes"
	"errors"
	"fmt"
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

// Include the display time and offset in the approved snapshot. A browser in
// another zone must still preview exactly the schedule printed by the server.
func documentSchedule(start, end time.Time) string {
	a, b := start.Local(), end.Local()
	day := []string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"}
	month := []string{"", "Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}
	date := func(t time.Time) string {
		return fmt.Sprintf("%s, %d %s %d", day[t.Weekday()], t.Day(), month[t.Month()], t.Year())
	}
	zone := func(t time.Time) string {
		_, z := t.Zone()
		switch z {
		case 7 * 3600:
			return "WIB"
		case 8 * 3600:
			return "WITA"
		case 9 * 3600:
			return "WIT"
		}
		return t.Format("UTC-07:00")
	}
	if date(a) == date(b) && zone(a) == zone(b) {
		return date(a) + "   ·   " + a.Format("15.04") + "–" + b.Format("15.04") + " " + zone(b)
	}
	return date(a) + a.Format(" 15.04 ") + zone(a) + " – " + date(b) + b.Format(" 15.04 ") + zone(b)
}

// Positions and wrapping are measured in millimetres (A4, portrait).
// Keep the very same print geometry for all room documents, including the
// unmarked fallback form, without ever rendering new bytes for old archives.
type examSheet struct {
	*gofpdf.Fpdf
	d     documentSnapshot
	y     float64
	title string
}

const sheetBottom = 273.0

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
	p.SetMargins(15, 13, 15)
	p.SetAutoPageBreak(false, 0)
	p.SetCreator("Aether CBT", true)
	p.SetTitle(p.title+" · "+d.Exam, true)
	p.SetCreationDate(signed)
	p.SetTextColor(26, 45, 64)
	p.SetDrawColor(184, 202, 207)
	p.SetLineWidth(.2)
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
	signHeight := 46.0
	p.SetFont("Go", "B", 10)
	for _, n := range names {
		signHeight = max(signHeight, 41+5*float64(len(p.SplitText(n.Name, 86))))
	}
	if d.Kind == "report" && d.paper {
		p.paperReportBody(signHeight)
	} else if d.Kind == "report" {
		if d.Present < len(d.Students) {
			p.ensure(27)
			p.heading("Peserta tidak hadir")
			p.table(0)
		}
		p.SetFont("Go", "", 10.5)
		lines := p.SplitText(d.Notes, 180)
		if len(lines) <= 3 {
			p.ensure(signHeight + 23 + 5.5*float64(len(lines)))
		} else {
			p.ensure(20)
		}
		p.heading("Catatan pelaksanaan")
		for i, line := range lines {
			if p.y+5.5 > sheetBottom || (len(lines)-i <= 3 && p.y+5.5*float64(len(lines)-i)+signHeight+14 > sheetBottom) {
				p.next()
				p.heading("Catatan pelaksanaan (lanjutan)")
			}
			p.SetFont("Go", "", 10.5)
			p.Text(15, p.y+4, line)
			p.y += 5.5
		}
		p.y += 6
		p.ensure(signHeight + 9)
		p.SetFont("Go", "", 10)
		p.Text(15, p.y+4, "Demikian berita acara ini dibuat sesuai dengan pelaksanaan ujian di ruang tersebut.")
		p.y += 9
	} else {
		p.table(signHeight + 3)
	}
	p.signatures(names, signHeight, strokes, partner)
	pages := p.PageNo()
	for page := 1; page <= pages; page++ {
		p.SetPage(page)
		p.SetFont("Go", "", 8.5)
		p.SetTextColor(69, 88, 102)
		p.Line(15, 278, 195, 278)
		left := p.title
		if !d.paper {
			left += fmt.Sprintf("   ·   Versi %d   ·   %s", d.Version, signed.Local().Format("02/01/2006 15:04 UTC-07:00"))
		} else {
			left += "   ·   Tanda tangan manual"
		}
		p.Text(15, 284, left)
		label := fmt.Sprintf("Halaman %d dari %d", page, pages)
		p.Text(195-p.GetStringWidth(label), 284, label)
	}
	var buf bytes.Buffer
	if err := p.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (p *examSheet) center(x, y float64, s string) { p.Text(x-p.GetStringWidth(s)/2, y, s) }

func (p *examSheet) next() {
	p.AddPage()
	p.y = 13
	if p.PageNo() == 1 {
		return
	}
	p.SetFont("Go", "B", 10)
	p.Text(15, 17, p.title)
	p.SetFont("Go", "", 9)
	p.y = 23
	for _, line := range p.SplitText(p.d.Room+"   ·   "+p.d.Wave+"   ·   "+p.d.Exam, 180) {
		p.Text(15, p.y, line)
		p.y += 4.6
	}
	p.Line(15, p.y, 195, p.y)
	p.y += 4
}

func (p *examSheet) ensure(height float64) {
	if p.y+height > sheetBottom {
		p.next()
	}
}

func (p *examSheet) letterhead() error {
	d := p.d
	width := 180.0
	if len(d.logo) > 0 {
		opt := gofpdf.ImageOptions{ImageType: "PNG"}
		logo := p.RegisterImageOptionsReader("school", opt, bytes.NewReader(d.logo))
		if logo == nil || p.Error() != nil {
			return errors.New("invalid school logo")
		}
		w, h := logo.Extent()
		scale := 18 / max(w, h)
		p.ImageOptions("school", 24-w*scale/2, 22-h*scale/2, w*scale, h*scale, false, opt, 0, "")
		width = 138
	}
	p.SetFont("Go", "B", 15)
	school := p.SplitText(d.School, width)
	p.SetFont("Go", "", 9.5)
	address := p.SplitText(d.Address, width)
	height := float64(len(school))*7 + float64(len(address))*4.5
	if len(d.logo) > 0 {
		p.y += max(0, (18-height)/2)
	}
	p.SetFont("Go", "B", 15)
	for _, line := range school {
		p.center(105, p.y+5.3, line)
		p.y += 7
	}
	p.SetFont("Go", "", 9.5)
	for _, line := range address {
		p.center(105, p.y+3.8, line)
		p.y += 4.5
	}
	if len(d.logo) > 0 {
		p.y = max(31, p.y)
	}
	p.y += 3
	p.SetFillColor(14, 103, 98)
	p.Rect(15, p.y, 180, .8, "F")
	p.Line(15, p.y+1.7, 195, p.y+1.7)
	p.SetFont("Go", "B", 13)
	p.center(105, p.y+11, strings.ToUpper(p.title))
	p.y += 13
	p.SetFont("Go", "", 10.5)
	for _, line := range p.SplitText(d.Title, 180) {
		p.center(105, p.y+4, line)
		p.y += 5.3
	}
	p.y += 5
	return nil
}

func (p *examSheet) heading(s string) {
	p.SetFont("Go", "B", 11)
	p.Text(15, p.y+4.4, s)
	p.y += 8
}

func (p *examSheet) details() {
	d := p.d
	exam := d.Exam
	if !strings.Contains(strings.ToLower(d.Exam), strings.ToLower(d.Subject)) {
		exam += " · " + d.Subject
	}
	for _, pair := range [][2]string{{"Ujian", exam}, {"Ruang", d.Room + "   ·   " + d.Wave}, {"Jadwal", d.Schedule}} {
		p.SetFont("Go", "", 10)
		p.Text(15, p.y+4, pair[0])
		p.SetFont("Go", "B", 10)
		for _, line := range p.SplitText(pair[1], 147) {
			p.Text(48, p.y+4, line)
			p.y += 5.2
		}
		p.y += 1
	}
	p.y += 3
	present, absent := strconv.Itoa(d.Present), strconv.Itoa(len(d.Students)-d.Present)
	if d.paper {
		if !d.attendanceKnown {
			present = ""
			absent = ""
		}
		if d.Kind == "report" {
			p.SetFont("Go", "", 10)
			p.Text(15, p.y+4, "Waktu pelaksanaan")
			p.Line(51, p.y+4.6, 195, p.y+4.6)
			p.y += 9
		}
	}
	p.SetFillColor(239, 245, 245)
	p.Rect(15, p.y, 180, 12, "F")
	for i, stat := range [][2]string{{"Terdaftar", strconv.Itoa(len(d.Students))}, {"Hadir", present}, {"Tidak hadir", absent}} {
		x := 15 + 60*float64(i)
		if i > 0 {
			p.Line(x, p.y+2, x, p.y+10)
		}
		p.SetFont("Go", "", 10)
		p.Text(x+4, p.y+7.3, stat[0])
		p.SetFont("Go", "B", 11)
		if stat[1] == "" {
			p.Line(x+38, p.y+8, x+56, p.y+8)
		} else {
			p.Text(x+56-p.GetStringWidth(stat[1]), p.y+7.3, stat[1])
		}
	}
	p.y += 18
}

// Overall row number, not page-local, determines the writing column.
func paperSignatureColumn(row int) int { return 4 + (row-1)%2 }
func (p *examSheet) table(reserve float64) {
	d := p.d
	headings := []string{"No.", "No. peserta", "Nama peserta", "Kelas", "Kehadiran"}
	xs := []float64{15, 26, 57, 135, 162, 195}
	manual := d.paper && d.Kind == "attendance"
	if manual {
		headings = append(headings[:4], "Tanda tangan", "Tanda tangan")
		xs = []float64{15, 25, 52, 105, 121, 158, 195}
	} else if d.Kind == "report" {
		headings = headings[:4]
		xs = []float64{15, 26, 63, 161, 195}
	}
	header := func() {
		p.SetFont("Go", "B", 9)
		p.SetFillColor(222, 236, 235)
		p.Rect(15, p.y, 180, 8.5, "F")
		for col, v := range headings {
			if manual && col >= 4 {
				p.center((xs[col]+xs[col+1])/2, p.y+5.5, v)
			} else {
				p.Text(xs[col]+1.6, p.y+5.5, v)
			}
		}
		p.y += 8.5
		p.Line(15, p.y, 195, p.y)
	}
	p.ensure(21)
	header()
	n := 0
	for index, s := range d.Students {
		if d.Kind == "report" && *s.Present {
			continue
		}
		n++
		status := ""
		if !manual {
			status = "Tidak hadir"
			if *s.Present {
				status = "Hadir"
			}
		}
		p.SetFont("Go", "", 9)
		var cells [6][]string
		lines := 1
		for col, v := range []string{strconv.Itoa(n), s.Number, s.Name, s.Class, status, ""}[:len(headings)] {
			cells[col] = p.SplitText(v, xs[col+1]-xs[col]-1.6)
			lines = max(lines, len(cells[col]))
		}
		height := float64(lines)*4.25 + 3.5
		if manual {
			height = max(height, 12.5)
		}
		// Break before the final rows rather than leaving a sheet of signatures.
		remaining := len(d.Students) - index
		if p.y+height > sheetBottom || (reserve > 0 && remaining <= 3 && p.y+height*float64(remaining)+reserve > sheetBottom) {
			p.next()
			if d.Kind == "report" {
				p.heading("Peserta tidak hadir (lanjutan)")
			}
			header()
		}
		p.SetFont("Go", "", 9)
		if manual {
			active := paperSignatureColumn(n)
			quiet := 9 - active
			p.SetFillColor(242, 242, 242)
			p.Rect(xs[quiet], p.y, xs[quiet+1]-xs[quiet], height, "F")
			p.SetFont("Go", "", 8)
			p.SetTextColor(66, 76, 83)
			p.Text(xs[active]+2, p.y+4, strconv.Itoa(n)+".")
			p.SetTextColor(26, 45, 64)
			p.SetFont("Go", "", 9)
			for _, x := range xs {
				p.Line(x, p.y, x, p.y+height)
			}
		} else if n%2 == 0 {
			p.SetFillColor(248, 250, 251)
			p.Rect(15, p.y, 180, height, "F")
		}
		for col, lines := range cells {
			top := p.y + (height-4.25*float64(len(lines)))/2
			for j, line := range lines {
				p.Text(xs[col]+1.6, top+3.3+float64(j)*4.25, line)
			}
		}
		p.y += height
		p.Line(15, p.y, 195, p.y)
	}
	p.y += 4
}

func (p *examSheet) signatures(names []documentSupervisor, height float64, strokes, partner [][][]int) {
	p.ensure(height)
	p.y += 8
	p.Line(15, p.y-4, 195, p.y-4)
	for i, n := range names {
		x := 105.0
		title := "Pengawas ruang"
		if len(names) == 2 {
			x = 59 + 92*float64(i)
			title = []string{"Pengawas I", "Pengawas II"}[i]
		}
		p.SetFont("Go", "", 10)
		p.center(x, p.y+3, title)
		if !p.d.paper && n.Signed {
			points := strokes
			if n.ID != p.d.SubmitterID {
				points = partner
			}
			p.SetLineCapStyle("round")
			p.SetLineWidth(.5)
			p.SetDrawColor(22, 50, 90)
			for _, stroke := range points {
				for j := 1; j < len(stroke); j++ {
					a, b := stroke[j-1], stroke[j]
					p.Line(x-34+.068*float64(a[0]), p.y+5+.068*float64(a[1]), x-34+.068*float64(b[0]), p.y+5+.068*float64(b[1]))
				}
			}
			p.SetLineWidth(.2)
			p.SetDrawColor(184, 202, 207)
		} else if !p.d.paper {
			p.SetFont("Go", "", 9.5)
			p.center(x, p.y+16, "Tidak menandatangani")
		}
		p.SetFont("Go", "B", 10)
		if p.d.paper {
			p.Line(x-34, p.y+27, x+34, p.y+27)
		}
		for j, line := range p.SplitText(n.Name, 86) {
			p.center(x, p.y+30+float64(j)*5, line)
		}
	}
}

// A paper report contains witnessed fields to complete by hand. Do not
// render the digital closing statement or any prior signature on this form.
func (p *examSheet) paperReportBody(signatureHeight float64) {
	if p.d.attendanceKnown {
		if p.d.Present < len(p.d.Students) {
			p.ensure(29)
			p.heading("Peserta tidak hadir")
			p.table(0)
		} else {
			p.ensure(17)
			p.heading("Peserta tidak hadir")
			p.SetFont("Go", "", 10)
			p.Text(15, p.y+4, "Tidak ada, sesuai daftar hadir digital.")
			p.y += 10
		}
	} else {
		p.ensure(39)
		p.heading("Peserta tidak hadir (nomor peserta atau nama)")
		p.writingLines(3)
	}
	p.ensure(55 + signatureHeight)
	p.heading("Catatan pelaksanaan dan tindak lanjut")
	p.writingLines(4)
	p.SetFont("Go", "", 10)
	p.Text(15, p.y+3, "Tanggal penandatanganan")
	p.Line(60, p.y+3.6, 115, p.y+3.6)
	p.y += 8
}
func (p *examSheet) writingLines(count int) {
	for i := 0; i < count; i++ {
		p.y += 8
		p.Line(15, p.y, 195, p.y)
	}
	p.y += 7
}
