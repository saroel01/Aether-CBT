package handlers

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/jung-kurt/gofpdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
)

var schoolFont, schoolFontErr = sfnt.Parse(goregular.TTF)

func schoolPrintable(text string) bool {
	if schoolFontErr != nil || !validDocumentText(text, 512, false) {
		return false
	}
	var b sfnt.Buffer
	for _, r := range text {
		if i, e := schoolFont.GlyphIndex(&b, r); e != nil || i == 0 {
			return false
		}
	}
	return true
}

func schoolDate(t time.Time) string {
	months := [...]string{"", "Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}
	return fmt.Sprintf("%d %s %d", t.Day(), months[t.Month()], t.Year())
}
func schoolTimes(a, b time.Time) string {
	_, offset := a.Zone()
	zone := map[int]string{7 * 3600: "WIB", 8 * 3600: "WITA", 9 * 3600: "WIT"}[offset]
	if zone == "" {
		zone = a.Format("UTC-07:00")
	}
	end := b.Format("15.04")
	if a.Format(time.DateOnly) != b.Format(time.DateOnly) {
		end = b.Format("02/01/2006 15.04")
	}
	return a.Format("15.04") + " – " + end + " " + zone
}

func schoolImageBox(pdf *gofpdf.Fpdf, key string, data []byte, x, y, w, h float64) {
	if len(data) == 0 {
		return
	}
	opt := gofpdf.ImageOptions{ImageType: "PNG"}
	info := pdf.RegisterImageOptionsReader(key, opt, bytes.NewReader(data))
	if info == nil {
		return
	}
	iw, ih := info.Extent()
	scale := math.Min(w/iw, h/ih)
	pdf.ImageOptions(key, x+(w-iw*scale)/2, y+(h-ih*scale)/2, iw*scale, ih*scale, false, opt, 0, "")
}

// Pages are constructed as atomic session heading + column headings + at
// least one complete room. Reserve the sign-off *with* the final room.
func renderSchoolSchedule(p schoolProfile, rows []schoolDuty, signed bool) ([]byte, error) {
	if len(rows) == 0 || (signed && !p.ready()) {
		return nil, errDocumentText
	}
	for _, v := range []string{p.Name, p.Address, p.PrincipalName, p.DeputyName} {
		if !schoolPrintable(v) {
			return nil, errDocumentText
		}
	}
	pdf := gofpdf.New("L", "mm", "A4", "")
	pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdf.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	if pdf.Error() != nil {
		return nil, pdf.Error()
	}
	pdf.SetCreator("Aether CBT", true)
	pdf.SetTitle("Jadwal Pengawas · "+p.Name, true)
	pdf.SetAutoPageBreak(false, 0)
	pdf.SetMargins(14, 12, 14)
	pdf.SetLineWidth(.22)
	pdf.AliasNbPages("{total_pages}")
	pdf.SetFooterFunc(func() {
		pdf.SetDrawColor(192, 206, 214)
		pdf.Line(14, 193, 283, 193)
		pdf.SetTextColor(75, 92, 109)
		pdf.SetFont("Go", "", 9)
		pdf.Text(14, 199, "Jadwal Pengawas")
		pdf.Text(251, 199, fmt.Sprintf("Halaman %d / {total_pages}", pdf.PageNo()))
	})
	ink := func() { pdf.SetTextColor(26, 45, 64) }
	teal := func() { pdf.SetTextColor(14, 103, 98) }
	right := func(x, y float64, text string) { pdf.Text(x-pdf.GetStringWidth(text), y, text) }
	center := func(x, y float64, text string) { pdf.Text(x-pdf.GetStringWidth(text)/2, y, text) }
	lines := func(x, y float64, parts []string) {
		for i, text := range parts {
			pdf.Text(x, y+float64(i)*4.7, text)
		}
	}
	period := schoolDate(rows[0].Start)
	if last := schoolDate(rows[len(rows)-1].Start); last != period {
		period += " – " + last
	}
	// For many short sessions, one column heading per page is clearer
	// than repeating the same four labels for virtually every room.
	sessions := 1
	for i := 1; i < len(rows); i++ {
		if rows[i-1].Session != rows[i].Session {
			sessions++
		}
	}
	compact := sessions >= 3 && len(rows) <= sessions*3
	var y float64
	columns := func() {
		ink()
		pdf.SetFillColor(229, 241, 240)
		pdf.Rect(14, y, 269, 9, "F")
		pdf.SetFont("Go", "B", 9.5)
		for j, label := range []string{"No.", "Ruang", "Pengawas I", "Pengawas II"} {
			pdf.Text([]float64{17, 31, 90, 188}[j], y+5.8, label)
		}
		y += 9
	}
	next := func() {
		pdf.AddPage()
		x := 14.
		if len(p.Logo) > 0 {
			schoolImageBox(pdf, "logo", p.Logo, 14, 10, 17, 17)
			x += 21
		}
		ink()
		pdf.SetFont("Go", "B", 12)
		y = 16
		for _, text := range pdf.SplitText(p.Name, 180-x) {
			pdf.Text(x, y, text)
			y += 5.4
		}
		pdf.SetFont("Go", "", 9)
		pdf.SetTextColor(75, 92, 109)
		for _, text := range pdf.SplitText(p.Address, 180-x) {
			pdf.Text(x, y, text)
			y += 4
		}
		teal()
		pdf.SetFont("Go", "B", 18)
		right(283, 17, "Jadwal Pengawas")
		ink()
		pdf.SetFont("Go", "", 10)
		right(283, 24, period)
		y = math.Max(30, y+2)
		pdf.SetFillColor(14, 103, 98)
		pdf.Rect(14, y, 269, .8, "F")
		y += 5
		if compact {
			columns()
		}
	}
	pdf.SetFont("Go", "B", 10)
	principal := pdf.SplitText(p.PrincipalName, 108)
	deputy := pdf.SplitText(p.DeputyName, 108)
	signHeight := 36. + 4.5*float64(max(len(principal), len(deputy), 1))
	days := [...]string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"}
	next()
	pageTop := y
	for i, d := range rows {
		for _, s := range []string{d.Room, d.First, d.Second, d.Exam, d.Subject, d.Wave} {
			if !schoolPrintable(s) {
				return nil, errDocumentText
			}
		}
		exam := d.Exam
		if d.Subject != "" && !strings.Contains(strings.ToLower(exam), strings.ToLower(d.Subject)) {
			exam += " · " + d.Subject
		}
		pdf.SetFont("Go", "B", 11)
		heading := pdf.SplitText(exam, 181)
		pdf.SetFont("Go", "", 10)
		wave := pdf.SplitText(d.Wave, 181)
		groupH := math.Max(13, 4.7*float64(len(heading)+len(wave))+3.5)
		room, first, second := pdf.SplitText(d.Room, 54), pdf.SplitText(d.First, 93), pdf.SplitText(d.Second, 93)
		rowH := math.Max(8, 4.7*float64(max(len(room), len(first), len(second)))+3.3)
		needed := rowH
		if i == len(rows)-1 {
			needed += signHeight
		}
		newSession := i == 0 || d.Session != rows[i-1].Session
		sectionH := groupH + 9.
		if compact {
			groupH += 2
			sectionH = groupH
		} else if newSession && i > 0 {
			y += 4
		}
		// Avoid leaving the last two or three rows of one session split
		// across two pages merely to make room for the signatures.
		lookahead := needed
		if i < len(rows)-1 && len(rows)-i <= 3 && d.Session == rows[len(rows)-1].Session {
			lookahead += signHeight
			for _, r := range rows[i+1:] {
				if !schoolPrintable(r.Room) || !schoolPrintable(r.First) || !schoolPrintable(r.Second) {
					return nil, errDocumentText
				}
				count := max(len(pdf.SplitText(r.Room, 54)), len(pdf.SplitText(r.First, 93)), len(pdf.SplitText(r.Second, 93)))
				lookahead += math.Max(8, 4.7*float64(count)+3.3)
			}
			if lookahead+sectionH > 190-pageTop {
				lookahead = needed
			}
		}
		if (newSession && y+sectionH+lookahead > 190) || y+lookahead > 190 {
			next()
			newSession = true
		}
		if newSession {
			if y+sectionH+needed > 190 {
				return nil, errDocumentText
			}
			left := 14.
			if compact {
				pdf.SetFillColor(243, 247, 248)
				pdf.Rect(14, y, 269, groupH, "F")
				left += 3
				y += 1.5
			}
			teal()
			pdf.SetFont("Go", "B", 11)
			pdf.Text(left, y+4, days[d.Start.Weekday()]+", "+schoolDate(d.Start))
			ink()
			lines(98, y+4, heading)
			pdf.SetFont("Go", "", 10)
			pdf.Text(left, y+10, schoolTimes(d.Start, d.End))
			lines(98, y+4.7*float64(len(heading))+5, wave)
			if compact {
				y -= 1.5
			}
			y += groupH
			if !compact {
				columns()
			}
		}
		pdf.SetFont("Go", "", 10)
		ink()
		pdf.Text(17, y+5.8, strconv.Itoa(i+1))
		lines(31, y+5.8, room)
		lines(90, y+5.8, first)
		lines(188, y+5.8, second)
		y += rowH
		pdf.SetDrawColor(212, 223, 228)
		pdf.Line(14, y, 283, y)
	}
	y += 10
	pdf.SetFont("Go", "", 10)
	center(80, y, "Wakil Kepala Sekolah Bidang Kesiswaan")
	center(217, y, "Kepala Sekolah")
	if signed {
		schoolImageBox(pdf, "deputy", p.Deputy, 51, y+2, 58, 21)
		schoolImageBox(pdf, "principal", p.Principal, 188, y+2, 58, 21)
		schoolImageBox(pdf, "stamp", p.Stamp, 160, y+1, 24, 24)
	}
	pdf.SetFont("Go", "B", 10)
	for j, name := range [][]string{deputy, principal} {
		x := []float64{80, 217}[j]
		if len(name) == 0 {
			pdf.SetDrawColor(90, 106, 121)
			pdf.Line(x-33, y+29, x+33, y+29)
		}
		for k, line := range name {
			center(x, y+28+float64(k)*4.5, line)
		}
	}
	var out bytes.Buffer
	err := pdf.Output(&out)
	return out.Bytes(), err
}
