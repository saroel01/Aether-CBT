package handlers

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"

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
	texts := []string{d.School, d.Title, d.Room, d.Wave, d.Subject, d.Exam, d.Signer, d.Account, d.Notes}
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
	if a.Format("2006-01-02 -07:00") == b.Format("2006-01-02 -07:00") {
		return a.Format("02/01/2006   15:04") + " – " + b.Format("15:04   UTC-07:00")
	}
	const layout = "02/01/2006   15:04   UTC-07:00"
	return a.Format(layout) + " – " + b.Format(layout)
}

func renderExamDocument(d documentSnapshot, signed time.Time, strokes [][][]int) ([]byte, error) {
	p := gofpdf.New("P", "mm", "A4", "")
	p.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	p.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	if p.Error() != nil {
		return nil, p.Error()
	}
	p.SetMargins(16, 14, 16)
	p.SetAutoPageBreak(false, 0)
	p.SetCreator("Aether CBT", true)
	p.SetCreationDate(signed)
	title := "Daftar hadir"
	if d.Kind == "report" {
		title = "Berita acara"
	}
	p.SetTitle(title+" · "+d.Exam, true)
	p.SetTextColor(26, 45, 64)
	p.SetDrawColor(205, 218, 225)
	p.SetLineWidth(.25)
	p.SetFooterFunc(func() {
		p.SetFont("Go", "", 9)
		p.Line(16, 278, 194, 278)
		p.Text(16, 284, fmt.Sprintf("%s   /   Versi %d", title, d.Version))
		p.Text(170, 284, fmt.Sprintf("Halaman %d", p.PageNo()))
	})
	var y float64
	next := func() {
		p.AddPage()
		p.SetFillColor(14, 103, 98)
		p.Rect(16, 14, 178, 1, "F")
		y = 23
		if p.PageNo() > 1 {
			font, _ := p.GetFontSize()
			p.SetFont("Go", "B", 9)
			lines := p.SplitText(d.Room+"   /   "+d.Wave+"   /   "+d.Exam, 178)
			if len(lines) > 0 {
				p.Text(16, y, lines[0])
			}
			y += 9
			p.SetFont("Go", "", font)
		}
	}
	ensure := func(height float64) {
		if y+height > 272 {
			next()
		}
	}
	block := func(text string, bold string, size, step float64) {
		p.SetFont("Go", bold, size)
		for _, line := range p.SplitText(text, 178) {
			ensure(step)
			p.Text(16, y, line)
			y += step
		}
	}
	next()
	block(d.School, "B", 12, 6)
	block(d.Title, "", 10, 7)
	y += 2
	block(title, "B", 20, 10)
	exam := d.Exam
	if d.Subject != d.Exam {
		exam += " · " + d.Subject
	}
	block(exam+" · "+d.Wave+" · "+d.Room, "B", 11, 6)
	block(d.Schedule, "", 10, 8)
	y += 1
	block(fmt.Sprintf("%d peserta       %d hadir       %d tidak hadir", len(d.Students), d.Present, len(d.Students)-d.Present), "B", 11, 9)
	if d.Kind == "attendance" {
		xs := []float64{18, 30, 65, 136, 165, 194}
		header := func() {
			p.SetFillColor(230, 242, 241)
			p.Rect(16, y-6, 178, 9, "F")
			p.SetFont("Go", "B", 9)
			for i, v := range []string{"No.", "No. peserta", "Nama peserta", "Kelas", "Kehadiran"} {
				p.Text(xs[i], y, v)
			}
			p.SetFont("Go", "", 9)
			y += 9
		}
		ensure(19)
		header()
		for i, s := range d.Students {
			status := "Tidak hadir"
			if *s.Present {
				status = "Hadir"
			}
			var cells [5][]string
			n := 1
			for col, v := range []string{strconv.Itoa(i + 1), s.Number, s.Name, s.Class, status} {
				cells[col] = p.SplitText(v, xs[col+1]-xs[col])
				n = max(n, len(cells[col]))
			}
			if y+float64(n)*5+4 > 272 {
				next()
				header()
			}
			for j := 0; j < n; j++ {
				if y+5 > 272 {
					next()
					header()
				}
				for k, lines := range cells {
					if j < len(lines) {
						p.Text(xs[k], y, lines[j])
					}
				}
				y += 5
			}
			p.Line(16, y-2, 194, y-2)
			y += 3
		}
	} else {
		block(fmt.Sprintf("Daftar hadir versi %d", d.AttendanceVersion), "", 9, 9)
		if d.Present < len(d.Students) {
			ensure(14)
			block("Peserta tidak hadir", "B", 11, 7)
			for _, s := range d.Students {
				if !*s.Present {
					line := s.Number + "   ·   " + s.Name + "   ·   " + s.Class
					p.SetFont("Go", "", 10)
					ensure(5 * float64(len(p.SplitText(line, 178))))
					block(line, "", 10, 5)
				}
			}
			y += 5
		}
		ensure(14)
		block("Catatan pelaksanaan", "B", 11, 7)
		block(d.Notes, "", 10, 5)
	}
	p.SetFont("Go", "B", 11)
	names := p.SplitText(d.Signer, 85)
	p.SetFont("Go", "", 9)
	account := p.SplitText("Akun ruang: "+d.Account, 85)
	ensure(42 + 5*float64(len(names)+len(account)))
	y += 6
	p.SetFont("Go", "", 10)
	p.Text(109, y, "Pengawas ruang")
	y += 2
	p.SetLineCapStyle("round")
	p.SetLineWidth(.52)
	p.SetDrawColor(22, 50, 90)
	for _, stroke := range strokes {
		for i := 1; i < len(stroke); i++ {
			a, b := stroke[i-1], stroke[i]
			p.Line(109+.074*float64(a[0]), y+.074*float64(a[1]), 109+.074*float64(b[0]), y+.074*float64(b[1]))
		}
	}
	p.SetLineWidth(.25)
	p.SetDrawColor(205, 218, 225)
	y += 27
	p.SetFont("Go", "B", 11)
	for _, line := range names {
		p.Text(109, y, line)
		y += 5
	}
	p.SetFont("Go", "", 9)
	for _, line := range account {
		p.Text(109, y, line)
		y += 5
	}
	p.Text(109, y, signed.Local().Format("02/01/2006 15:04:05 UTC-07:00"))
	var out bytes.Buffer
	if err := p.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
