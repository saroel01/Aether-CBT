package handlers

import (
	"bytes"
	"fmt"
	"math"
	"slices"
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

// The PDF is a landscape matrix, not a sequence of room lists. A row always
// stays intact, with repeated date, wave headers and room labels on continuation.
func renderSchoolSchedule(p schoolProfile, rows []schoolDuty, signed bool) ([]byte, error) {
	if len(rows) == 0 || (signed && !p.ready()) {
		return nil, errDocumentText
	}
	for _, s := range []string{p.Name, p.Address, p.PrincipalName, p.DeputyName} {
		if !schoolPrintable(s) {
			return nil, errDocumentText
		}
	}
	for _, d := range rows {
		for _, s := range []string{d.Room, d.Wave, d.Exam, d.Subject, d.First, d.Second} {
			if !schoolPrintable(s) {
				return nil, errDocumentText
			}
		}
	}
	blocks := schoolScheduleBlocks(rows)
	pdf := gofpdf.New("L", "mm", "A4", "")
	pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdf.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	if pdf.Error() != nil {
		return nil, pdf.Error()
	}
	pdf.SetCreator("Aether CBT", true)
	pdf.SetTitle("Jadwal Pengawas · "+p.Name, true)
	pdf.SetAutoPageBreak(false, 0)
	const (
		left       = 12.
		right      = 285.
		width      = right - left
		limit      = 190.
		roomWidth  = 42.
		bodyFont   = 9.35
		line       = 3.4
		rowPadding = 2.9
	)
	pdf.SetMargins(left, 10, 12)
	pdf.SetLineWidth(.20)
	pdf.AliasNbPages("{total_pages}")
	ink := func() { pdf.SetTextColor(25, 43, 54) }
	muted := func() { pdf.SetTextColor(71, 87, 97) }
	accent := func() { pdf.SetTextColor(12, 89, 86) }
	alignRight := func(x, y float64, s string) { pdf.Text(x-pdf.GetStringWidth(s), y, s) }
	center := func(x, y float64, s string) { pdf.Text(x-pdf.GetStringWidth(s)/2, y, s) }
	write := func(x, y, step float64, ss []string) {
		for i, s := range ss {
			pdf.Text(x, y+float64(i)*step, s)
		}
	}
	displayDay := func(value string, weekday bool) string {
		t, _ := time.Parse(time.DateOnly, value)
		date := schoolDate(t)
		if weekday {
			days := [...]string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"}
			return days[t.Weekday()] + ", " + date
		}
		return date
	}
	period := displayDay(blocks[0].Date, false)
	if last := blocks[len(blocks)-1].Date; last != blocks[0].Date {
		period += " – " + displayDay(last, false)
	}
	pageMissing := false
	pdf.SetFooterFunc(func() {
		pdf.SetDrawColor(174, 194, 205)
		pdf.Line(left, 194, right, 194)
		muted()
		pdf.SetFont("Go", "", 8.5)
		if pageMissing {
			pdf.Text(left, 200, "— Tidak ada penugasan yang diterbitkan")
		}
		alignRight(right, 200, fmt.Sprintf("Halaman %d / {total_pages}", pdf.PageNo()))
	})
	var y, top float64
	next := func() {
		pdf.AddPage()
		pageMissing = false
		x := left
		if len(p.Logo) > 0 {
			schoolImageBox(pdf, "logo", p.Logo, left, 8.5, 13.5, 13.5)
			x += 17.5
		}
		ink()
		pdf.SetFont("Go", "B", 11)
		y = 13
		for _, s := range pdf.SplitText(p.Name, 166-x) {
			pdf.Text(x, y, s)
			y += 4.15
		}
		muted()
		pdf.SetFont("Go", "", 8.6)
		for _, s := range pdf.SplitText(p.Address, 166-x) {
			pdf.Text(x, y, s)
			y += 3.55
		}
		accent()
		pdf.SetFont("Go", "B", 17)
		alignRight(right, 13, "Jadwal Pengawas")
		muted()
		pdf.SetFont("Go", "", 9)
		alignRight(right, 18, period)
		y = math.Max(y+1, 25.)
		pdf.SetFillColor(12, 89, 86)
		pdf.Rect(left, y, width, .75, "F")
		y += 3.25
		top = y
	}
	pdf.SetFont("Go", "B", 9.5)
	principal := pdf.SplitText(p.PrincipalName, 105)
	deputy := pdf.SplitText(p.DeputyName, 105)
	signHeight := 34. + line*float64(max(len(principal), len(deputy), 1))
	type wrappedCell struct {
		names   [2][]string
		missing bool
	}
	type matrixRow struct {
		label []string
		cells []wrappedCell
		h     float64
	}
	next()
	for bIdx, block := range blocks {
		last := bIdx == len(blocks)-1
		waveWidth := (width - roomWidth) / float64(len(block.Waves))
		headers := make([][]string, len(block.Waves))
		numHeaderLines := 1
		pdf.SetFont("Go", "", 8.6)
		for i, w := range block.Waves {
			labels := []string{}
			for _, v := range []string{w.Wave, w.Exam, w.Subject} {
				if v != "" && !slices.ContainsFunc(labels, func(s string) bool { return strings.EqualFold(s, v) }) {
					labels = append(labels, v)
				}
			}
			headers[i] = pdf.SplitText(strings.Join(labels, " · "), waveWidth-5)
			numHeaderLines = max(numHeaderLines, len(headers[i]))
		}
		headerH := 12. + line*float64(numHeaderLines)
		printHeader := func(start int) {
			pdf.SetFillColor(229, 240, 240)
			pdf.Rect(left, y, width, 5.7, "F")
			accent()
			pdf.SetFont("Go", "B", 9.5)
			pdf.Text(left+2.3, y+3.95, displayDay(block.Date, true))
			note := ""
			if block.Parts > 1 {
				note = fmt.Sprintf("Kolom %d dari %d", block.Part, block.Parts)
			}
			if start > 0 {
				if note != "" {
					note += "  ·  "
				}
				note += "Lanjutan"
			}
			if note != "" {
				pdf.SetFont("Go", "", 8.3)
				alignRight(right-2.3, y+3.95, note)
			}
			pdf.SetFillColor(243, 247, 248)
			pdf.Rect(left, y+5.7, width, headerH-5.7, "F")
			ink()
			pdf.SetFont("Go", "B", 9.4)
			pdf.Text(left+2.3, y+10.35, "Ruang")
			pdf.SetDrawColor(196, 212, 218)
			for i, w := range block.Waves {
				x := left + roomWidth + float64(i)*waveWidth
				pdf.Line(x, y+5.7, x, y+headerH)
				pdf.SetFont("Go", "B", 9.2)
				pdf.Text(x+2.3, y+9.85, schoolTimes(w.Start, w.End))
				pdf.SetFont("Go", "", 8.6)
				write(x+2.3, y+13.05, line, headers[i])
			}
			y += headerH
			pdf.Line(left, y, right, y)
		}
		measured := make([]matrixRow, 0, len(block.Rooms))
		for _, r := range block.Rooms {
			pdf.SetFont("Go", "B", bodyFont)
			m := matrixRow{label: pdf.SplitText(r.Name, roomWidth-4.0), h: 9.0}
			m.h = math.Max(m.h, rowPadding+line*float64(len(m.label)))
			pdf.SetFont("Go", "", bodyFont)
			for _, c := range r.Cells {
				if c == nil {
					m.cells = append(m.cells, wrappedCell{missing: true})
					continue
				}
				item := wrappedCell{names: [2][]string{pdf.SplitText(c.First, waveWidth-10), pdf.SplitText(c.Second, waveWidth-10)}}
				m.h = math.Max(m.h, rowPadding+line*float64(max(1, len(item.names[0]))+max(1, len(item.names[1]))))
				m.cells = append(m.cells, item)
			}
			measured = append(measured, m)
		}
		totalH := func(start, end int) float64 {
			h := 0.
			for _, r := range measured[start:end] {
				h += r.h
			}
			return h
		}
		for i := 0; i < len(measured); {
			gap := 0.
			if y != top {
				gap = 2.3
			}
			free := limit - y - gap - headerH
			remaining := len(measured) - i
			// If this is a short remaining block, keep it on one sheet whenever
			// possible. Longer blocks share the work across a meaningful last page.
			extra := 0.
			if last {
				extra = signHeight
			}
			full := totalH(i, len(measured)) + extra
			if y != top && ((remaining <= 5 && full > free && full <= limit-top-headerH) || free < measured[i].h) {
				next()
				continue
			}
			count := 0
			if full <= free {
				count = remaining
			} else {
				capRows := remaining
				if last {
					capRows--
					if remaining >= 6 {
						tail := max(3, (remaining+2)/3)
						if totalH(len(measured)-tail, len(measured))+signHeight <= limit-top-headerH {
							capRows = remaining - tail
						}
					}
				}
				h := 0.
				for count < capRows && h+measured[i+count].h <= free {
					h += measured[i+count].h
					count++
				}
			}
			if count == 0 {
				if y != top {
					next()
					continue
				}
				return nil, errDocumentText
			}
			y += gap
			printHeader(i)
			for j, r := range measured[i : i+count] {
				if (i+j)%2 == 1 {
					pdf.SetFillColor(248, 251, 252)
					pdf.Rect(left, y, width, r.h, "F")
				}
				pdf.SetFillColor(235, 243, 243)
				pdf.Rect(left, y, roomWidth, r.h, "F")
				ink()
				pdf.SetFont("Go", "B", bodyFont)
				write(left+2.3, y+(r.h-line*float64(len(r.label)))/2+2.25, line, r.label)
				pdf.SetDrawColor(204, 217, 222)
				pdf.Line(left, y, right, y)
				for k, c := range r.cells {
					x := left + roomWidth + float64(k)*waveWidth
					pdf.Line(x, y, x, y+r.h)
					if c.missing {
						muted()
						pdf.SetFont("Go", "", bodyFont)
						pdf.Text(x+2.3, y+r.h/2+1, "—")
						pageMissing = true
						continue
					}
					base := y + 3.65
					for n, name := range c.names {
						if len(name) == 0 {
							name = []string{"—"}
							pageMissing = true
						}
						muted()
						pdf.SetFont("Go", "", 7.7)
						pdf.Text(x+2.3, base, []string{"I", "II"}[n])
						ink()
						pdf.SetFont("Go", "", bodyFont)
						write(x+8, base, line, name)
						base += line * float64(len(name))
					}
				}
				y += r.h
				pdf.Line(left, y, right, y)
			}
			i += count
			if i < len(measured) {
				next()
			}
		}
	}
	// Leave a full writable region for both positions, irrespective of art.
	y += 7.8
	ink()
	pdf.SetFont("Go", "", 9.4)
	center(78, y, "Wakil Kepala Sekolah Bidang Kesiswaan")
	center(219, y, "Kepala Sekolah")
	if signed {
		schoolImageBox(pdf, "deputy", p.Deputy, 47, y+2, 62, 20)
		schoolImageBox(pdf, "principal", p.Principal, 188, y+2, 62, 20)
		schoolImageBox(pdf, "stamp", p.Stamp, 161, y+.5, 24, 24)
	}
	pdf.SetFont("Go", "B", 9.5)
	for j, name := range [][]string{deputy, principal} {
		x := []float64{78, 219}[j]
		if len(name) == 0 {
			pdf.SetDrawColor(90, 106, 121)
			pdf.Line(x-33, y+27, x+33, y+27)
		}
		for k, s := range name {
			center(x, y+26.7+float64(k)*line, s)
		}
	}
	var out bytes.Buffer
	err := pdf.Output(&out)
	return out.Bytes(), err
}
