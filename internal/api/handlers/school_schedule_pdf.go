package handlers

import (
	"bytes"
	"fmt"
	"math"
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

func schoolShortDate(t time.Time) string {
	months := [...]string{"", "Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agt", "Sep", "Okt", "Nov", "Des"}
	return fmt.Sprintf("%d %s %d", t.Day(), months[t.Month()], t.Year())
}

func schoolWeekday(t time.Time) string {
	days := [...]string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"}
	return days[t.Weekday()]
}

func schoolZoneLabel(t time.Time) string {
	_, offset := t.Zone()
	if zone := map[int]string{7 * 3600: "WIB", 8 * 3600: "WITA", 9 * 3600: "WIT"}[offset]; zone != "" {
		return zone
	}
	return t.Format("UTC-07:00")
}

func schoolClockSpan(a, b time.Time) string {
	end := b.Format("15.04")
	if a.Format(time.DateOnly) != b.Format(time.DateOnly) {
		end = b.Format("02/01 15.04")
	}
	return a.Format("15.04") + "–" + end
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

func isUncodedMarker(label string) bool {
	return strings.HasPrefix(label, "(?")
}

// Render the official A4 landscape invigilation schedule where rooms are
// columns (grouped into balanced panels when numerous) and sessions are rows
// grouped by date, with explicit teacher codes, a code->name legend, and
// optional standalone piket assignments.
func renderSchoolSchedule(p schoolProfile, rows []schoolDuty, piketMap map[int]schoolPiket, signed bool) ([]byte, error) {
	if len(rows) == 0 || (signed && !p.ready()) {
		return nil, errDocumentText
	}
	for _, s := range []string{p.Name, p.Address, p.PrincipalName, p.DeputyName} {
		if !schoolPrintable(s) {
			return nil, errDocumentText
		}
	}
	for _, d := range rows {
		for _, s := range []string{d.Room, d.Wave, d.Exam, d.Subject, d.First, d.FirstCode, d.Second, d.SecondCode} {
			if !schoolPrintable(s) {
				return nil, errDocumentText
			}
		}
	}
	for _, pk := range piketMap {
		for _, s := range []string{pk.First, pk.FirstCode, pk.Second, pk.SecondCode} {
			if !schoolPrintable(s) {
				return nil, errDocumentText
			}
		}
	}

	matrix := buildSchoolScheduleMatrix(rows, piketMap)
	if len(matrix.Panels) == 0 {
		return nil, errDocumentText
	}

	pdf := gofpdf.New("L", "mm", "A4", "")
	pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdf.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	if pdf.Error() != nil {
		return nil, pdf.Error()
	}
	pdf.SetCreator("Aether CBT", true)
	pdf.SetTitle("Jadwal Pengawas Ujian · "+p.Name, true)
	pdf.SetAutoPageBreak(false, 0)

	const (
		left     = 11.0
		right    = 286.0
		width    = right - left // 275.0 mm
		limit    = 191.5
		colNo    = 7.5
		colDay   = 25.5
		colTime  = 22.5
		colSubj  = 34.5
		colRooms = 165.0
		colPiket = 20.0
		lineH    = 3.4
	)
	const (
		xNo    = left
		xDay   = xNo + colNo
		xTime  = xDay + colDay
		xSubj  = xTime + colTime
		xRooms = xSubj + colSubj
		xPiket = xRooms + colRooms
	)

	pdf.SetMargins(left, 10, left)
	pdf.AliasNbPages("{total_pages}")

	// Monochrome-friendly school document palette (shared family with Daftar Hadir & Berita Acara).
	setInk := func() { pdf.SetTextColor(24, 34, 46) }
	setMuted := func() { pdf.SetTextColor(78, 88, 100) }
	setBorderStrong := func() { pdf.SetDrawColor(55, 65, 81); pdf.SetLineWidth(0.26) }
	setBorderLight := func() { pdf.SetDrawColor(168, 178, 189); pdf.SetLineWidth(0.18) }
	alignRight := func(x, y float64, s string) { pdf.Text(x-pdf.GetStringWidth(s), y, s) }
	centerText := func(x, y float64, s string) { pdf.Text(x-pdf.GetStringWidth(s)/2, y, s) }
	drawLines := func(x, y, step float64, ss []string) {
		for i, s := range ss {
			pdf.Text(x, y+float64(i)*step, s)
		}
	}
	drawCenteredLines := func(cx, y, step float64, ss []string) {
		for i, s := range ss {
			centerText(cx, y+float64(i)*step, s)
		}
	}

	firstRows := matrix.Panels[0].Rows
	firstDate, _ := time.Parse(time.DateOnly, firstRows[0].Date)
	lastDate, _ := time.Parse(time.DateOnly, firstRows[len(firstRows)-1].Date)
	period := schoolDate(firstDate)
	if firstRows[0].Date != firstRows[len(firstRows)-1].Date {
		period += " – " + schoolDate(lastDate)
	}
	subtitle := period
	if matrix.CommonExam != "" {
		subtitle = matrix.CommonExam + "   ·   " + period
	}

	pageFooterNote := ""
	pageHasDash := false
	pageHasMissingCode := false
	pdf.SetFooterFunc(func() {
		setBorderLight()
		pdf.Line(left, 195.5, right, 195.5)
		setMuted()
		pdf.SetFont("Go", "", 7.8)
		parts := []string{}
		if pageFooterNote != "" {
			parts = append(parts, pageFooterNote)
		}
		if pageHasDash {
			parts = append(parts, "— Belum/tidak ada penugasan")
		}
		if pageHasMissingCode {
			parts = append(parts, "(?) Kode guru belum diatur")
		}
		if len(parts) > 0 {
			pdf.Text(left, 200.5, strings.Join(parts, "   ·   "))
		}
		alignRight(right, 200.5, fmt.Sprintf("Halaman %d dari {total_pages}", pdf.PageNo()))
	})

	var y, top float64
	newPage := func(note string) {
		pdf.AddPage()
		pageFooterNote = note
		pageHasDash = false
		pageHasMissingCode = false
		if pdf.PageNo() == 1 {
			cx := left + width/2
			maxTextW := width - 4.0
			if len(p.Logo) > 0 {
				schoolImageBox(pdf, "logo", p.Logo, left+1, 9.5, 15.5, 15.5)
				maxTextW = width - 40.0
			}
			setInk()
			pdf.SetFont("Go", "B", 13)
			schoolLines := pdf.SplitText(strings.ToUpper(p.Name), maxTextW)
			pdf.SetFont("Go", "", 8.4)
			addrLines := []string{}
			if strings.TrimSpace(p.Address) != "" {
				addrLines = pdf.SplitText(p.Address, maxTextW)
			}
			y = 13.5
			pdf.SetFont("Go", "B", 13)
			for _, s := range schoolLines {
				centerText(cx, y, s)
				y += 5.0
			}
			setMuted()
			pdf.SetFont("Go", "", 8.4)
			for _, s := range addrLines {
				centerText(cx, y, s)
				y += 3.6
			}
			if len(p.Logo) > 0 {
				y = math.Max(y+0.5, 26.2)
			} else {
				y += 0.8
			}
			pdf.SetFillColor(34, 45, 58)
			pdf.Rect(left, y, width, 0.65, "F")
			setBorderStrong()
			pdf.Line(left, y+1.4, right, y+1.4)
			y += 6.2
			setInk()
			pdf.SetFont("Go", "B", 11.2)
			centerText(cx, y, "JADWAL PENGAWAS UJIAN")
			y += 4.3
			setMuted()
			pdf.SetFont("Go", "", 8.6)
			centerText(cx, y, subtitle)
			y += 4.0
			top = y
			return
		}
		// Compact continuation header on page 2+.
		setInk()
		pdf.SetFont("Go", "B", 9.0)
		pdf.Text(left, 14.0, p.Name)
		nameW := pdf.GetStringWidth(p.Name)
		setMuted()
		pdf.SetFont("Go", "", 8.4)
		pdf.Text(left+nameW+3.0, 14.0, "·   Jadwal Pengawas Ujian")
		alignRight(right, 14.0, period)
		setBorderStrong()
		pdf.Line(left, 16.5, right, 16.5)
		y = 20.5
		top = y
	}

	// Pre-calculate approval block dimensions (strictly from schoolProfile).
	pdf.SetFont("Go", "B", 9.0)
	principalLines := pdf.SplitText(p.PrincipalName, 96)
	deputyLines := pdf.SplitText(p.DeputyName, 96)
	signHeight := 34.0 + lineH*float64(max(len(principalLines), len(deputyLines), 1))

	type measuredRow struct {
		row      schoolMatrixRow
		timeMain string
		timeSub  []string
		subjMain []string
		subjSub  []string
		h        float64
	}

	firstNote := ""
	if len(matrix.Panels) > 1 {
		firstNote = fmt.Sprintf("Panel 1/%d (%s)", len(matrix.Panels), matrix.Panels[0].RoomRange)
	}
	newPage(firstNote)

	for pIdx, panel := range matrix.Panels {
		panelNote := ""
		if panel.Panels > 1 {
			panelNote = fmt.Sprintf("Panel %d/%d (%s)", panel.Panel, panel.Panels, panel.RoomRange)
		}
		roomW := colRooms / float64(len(panel.Rooms))

		// Measure two-tier header height for this panel.
		pdf.SetFont("Go", "B", 7.4)
		roomHeadLines := make([][]string, len(panel.Rooms))
		maxRoomHead := 1
		for i, rc := range panel.Rooms {
			lines := pdf.SplitText(rc.Name, math.Max(roomW-1.6, 6.0))
			if len(lines) == 0 {
				lines = []string{rc.Name}
			}
			roomHeadLines[i] = lines
			maxRoomHead = max(maxRoomHead, len(lines))
		}
		tier1H := 5.4
		tier2H := math.Max(6.2, 2.2+3.0*float64(maxRoomHead))
		panelBarH := 0.0
		if panel.Panels > 1 {
			panelBarH = 5.4
		}
		headerTotalH := panelBarH + tier1H + tier2H

		// Measure every session row in this panel.
		measured := make([]measuredRow, len(panel.Rows))
		for i, r := range panel.Rows {
			m := measuredRow{row: r, timeMain: schoolClockSpan(r.Start, r.End)}
			subParts := []string{}
			if r.Wave != "" {
				subParts = append(subParts, r.Wave)
			}
			subParts = append(subParts, schoolZoneLabel(r.Start))
			pdf.SetFont("Go", "", 7.1)
			m.timeSub = pdf.SplitText(strings.Join(subParts, " · "), colTime-2.6)

			subj := r.Subject
			extraExam := ""
			if subj == "" {
				subj = r.Exam
			} else if matrix.CommonExam == "" && r.Exam != "" && !strings.EqualFold(r.Exam, subj) {
				extraExam = r.Exam
			}
			pdf.SetFont("Go", "B", 7.9)
			m.subjMain = pdf.SplitText(subj, colSubj-3.0)
			if extraExam != "" {
				pdf.SetFont("Go", "", 7.0)
				m.subjSub = pdf.SplitText(extraExam, colSubj-3.0)
			}

			timeH := 3.4 + 3.2 + 2.9*float64(len(m.timeSub))
			subjH := 3.4 + 3.2*float64(len(m.subjMain)) + 2.9*float64(len(m.subjSub))
			cellH := 9.2 // comfortable space for two stacked codes
			m.h = math.Max(math.Max(timeH, subjH), cellH)
			measured[i] = m
		}

		// Ensure each day block has enough total vertical height for its Hari/Tgl label.
		for i := 0; i < len(measured); {
			j := i + 1
			for j < len(measured) && measured[j].row.Date == measured[i].row.Date {
				j++
			}
			daySum := 0.0
			for k := i; k < j; k++ {
				daySum += measured[k].h
			}
			minDayH := 10.5
			if daySum < minDayH {
				add := (minDayH - daySum) / float64(j-i)
				for k := i; k < j; k++ {
					measured[k].h += add
				}
			}
			i = j
		}

		sumRowsH := func(a, b int) float64 {
			s := 0.0
			for k := a; k < b; k++ {
				s += measured[k].h
			}
			return s
		}

		drawTableHeader := func(continued bool) {
			if panel.Panels > 1 {
				pdf.SetFillColor(244, 246, 248)
				pdf.Rect(left, y, width, panelBarH, "F")
				setBorderStrong()
				pdf.Rect(left, y, width, panelBarH, "D")
				setInk()
				pdf.SetFont("Go", "B", 8.2)
				label := fmt.Sprintf("Panel %d dari %d  ·  %s", panel.Panel, panel.Panels, panel.RoomRange)
				if continued {
					label += "  (Lanjutan)"
				}
				pdf.Text(left+2.2, y+3.75, label)
				setMuted()
				pdf.SetFont("Go", "", 7.6)
				alignRight(right-2.2, y+3.75, fmt.Sprintf("%d ruang  ·  %d hari", matrix.RoomCount, matrix.DayCount))
				y += panelBarH
			}
			th := tier1H + tier2H
			pdf.SetFillColor(236, 240, 244)
			pdf.Rect(left, y, width, th, "F")
			pdf.SetFillColor(246, 248, 250)
			pdf.Rect(xRooms, y+tier1H, colRooms, tier2H, "F")

			setBorderStrong()
			pdf.Rect(left, y, width, th, "D")
			for _, x := range []float64{xDay, xTime, xSubj, xRooms, xPiket} {
				pdf.Line(x, y, x, y+th)
			}
			pdf.Line(xRooms, y+tier1H, xPiket, y+tier1H)
			setBorderLight()
			for i := 1; i < len(panel.Rooms); i++ {
				rx := xRooms + float64(i)*roomW
				pdf.Line(rx, y+tier1H, rx, y+th)
			}

			setInk()
			pdf.SetFont("Go", "B", 8.0)
			midY := y + th/2 + 1.0
			centerText(xNo+colNo/2, midY, "No.")
			centerText(xDay+colDay/2, midY, "Hari / Tgl")
			centerText(xTime+colTime/2, midY, "Waktu")
			centerText(xSubj+colSubj/2, midY, "Mata Pelajaran")
			centerText(xPiket+colPiket/2, midY, "Piket")

			pdf.SetFont("Go", "B", 8.0)
			centerText(xRooms+colRooms/2, y+tier1H/2+1.0, "RUANG UJIAN")

			pdf.SetFont("Go", "B", 7.4)
			for i, lines := range roomHeadLines {
				cx := xRooms + (float64(i)+0.5)*roomW
				startY := y + tier1H + (tier2H-3.0*float64(len(lines)))/2 + 2.2
				drawCenteredLines(cx, startY, 3.0, lines)
			}
			y += th
		}

		// Start a new page for subsequent panels unless the whole panel fits comfortably on the current page.
		if pIdx > 0 {
			gap := 6.0
			needed := gap + headerTotalH + sumRowsH(0, len(measured))
			if y != top && y+needed > limit {
				newPage(panelNote)
			} else if y != top {
				y += gap
				if panel.Panels > 1 {
					firstRoom := matrix.Panels[0].Rooms[0].Name
					lastRoom := panel.Rooms[len(panel.Rooms)-1].Name
					pageFooterNote = fmt.Sprintf("Panel 1–%d/%d (%s – %s)", panel.Panel, panel.Panels, firstRoom, lastRoom)
				}
			}
		} else {
			pageFooterNote = panelNote
		}

		for start := 0; start < len(measured); {
			free := limit - y - headerTotalH
			if y != top && free < measured[start].h {
				newPage(panelNote)
				free = limit - y - headerTotalH
			}
			end := start
			used := 0.0
			for end < len(measured) && used+measured[end].h <= free {
				used += measured[end].h
				end++
			}
			if end == start {
				if y != top {
					newPage(panelNote)
					continue
				}
				return nil, errDocumentText
			}

			drawTableHeader(start > 0)
			slice := measured[start:end]
			rowTop := make([]float64, len(slice)+1)
			rowTop[0] = y
			for k, m := range slice {
				rowTop[k+1] = rowTop[k] + m.h
			}
			sliceBottom := rowTop[len(slice)]

			// Subtle alternating day-block background tint for crisp visual grouping.
			for k, m := range slice {
				if m.row.DayNo%2 == 0 {
					pdf.SetFillColor(248, 250, 252)
					pdf.Rect(left, rowTop[k], width, m.h, "F")
				}
			}

			// Draw per-row Waktu & Mata Pelajaran content and horizontal inner separators.
			for k, m := range slice {
				ry := rowTop[k]
				// Waktu
				setInk()
				pdf.SetFont("Go", "B", 7.8)
				timeBlockH := 3.2 + 2.9*float64(len(m.timeSub))
				ty := ry + (m.h-timeBlockH)/2 + 2.4
				centerText(xTime+colTime/2, ty, m.timeMain)
				setMuted()
				pdf.SetFont("Go", "", 7.1)
				drawCenteredLines(xTime+colTime/2, ty+3.1, 2.9, m.timeSub)

				// Mata Pelajaran
				subjBlockH := 3.2*float64(len(m.subjMain)) + 2.9*float64(len(m.subjSub))
				sy := ry + (m.h-subjBlockH)/2 + 2.4
				setInk()
				pdf.SetFont("Go", "B", 7.9)
				drawLines(xSubj+1.6, sy, 3.2, m.subjMain)
				if len(m.subjSub) > 0 {
					setMuted()
					pdf.SetFont("Go", "", 7.0)
					drawLines(xSubj+1.6, sy+3.2*float64(len(m.subjMain)), 2.9, m.subjSub)
				}

				// Horizontal row divider across Waktu and Mata Pelajaran.
				if k > 0 {
					setBorderLight()
					pdf.Line(xTime, ry, xRooms, ry)
				}
			}

			// Draw Day blocks (No. and Hari/Tgl merged vertically per Date within this slice).
			for dStart := 0; dStart < len(slice); {
				dEnd := dStart + 1
				for dEnd < len(slice) && slice[dEnd].row.Date == slice[dStart].row.Date {
					dEnd++
				}
				y0, y1 := rowTop[dStart], rowTop[dEnd]
				if dStart > 0 {
					setBorderStrong()
					pdf.Line(left, y0, right, y0)
				}

				// Day number
				setInk()
				pdf.SetFont("Go", "B", 8.2)
				centerText(xNo+colNo/2, (y0+y1)/2+1.0, fmt.Sprintf("%d", slice[dStart].row.DayNo))

				// Hari / Tgl
				t, _ := time.Parse(time.DateOnly, slice[dStart].row.Date)
				daySplitBefore := start+dStart > 0 && measured[start+dStart-1].row.Date == slice[dStart].row.Date
				dayLines := []string{schoolWeekday(t) + ",", schoolShortDate(t)}
				if daySplitBefore {
					dayLines = append(dayLines, "(lanj.)")
				}
				dayH := 3.3 * float64(len(dayLines))
				dy := y0 + (y1-y0-dayH)/2 + 2.4
				setInk()
				pdf.SetFont("Go", "B", 7.9)
				pdf.Text(xDay+1.6, dy, dayLines[0])
				pdf.SetFont("Go", "", 7.7)
				pdf.Text(xDay+1.6, dy+3.3, dayLines[1])
				if len(dayLines) == 3 {
					setMuted()
					pdf.SetFont("Go", "", 6.9)
					pdf.Text(xDay+1.6, dy+6.5, dayLines[2])
				}

				// Room columns: merge consecutive identical non-nil supervisor pairs within this day block.
				for cIdx := range panel.Rooms {
					rx := xRooms + float64(cIdx)*roomW
					cx := rx + roomW/2
					for rPos := dStart; rPos < dEnd; {
						cell := slice[rPos].row.Cells[cIdx]
						rNext := rPos + 1
						if cell != nil {
							for rNext < dEnd && slice[rNext].row.Cells[cIdx].equalPair(cell) {
								rNext++
							}
						}
						cy0, cy1 := rowTop[rPos], rowTop[rNext]
						if rPos > dStart {
							setBorderLight()
							pdf.Line(rx, cy0, rx+roomW, cy0)
						}
						if cell == nil {
							pageHasDash = true
							setMuted()
							pdf.SetFont("Go", "", 8.2)
							centerText(cx, (cy0+cy1)/2+1.0, "—")
						} else {
							c1 := cell.FirstDisplay
							if c1 == "" {
								c1 = cell.FirstCode
							}
							c2 := cell.SecondDisplay
							if c2 == "" {
								c2 = cell.SecondCode
							}
							if isUncodedMarker(c1) || isUncodedMarker(c2) {
								pageHasMissingCode = true
							}
							mid := (cy0 + cy1) / 2
							setInk()
							pdf.SetFont("Go", "B", 7.8)
							if cell.Second == "" {
								centerText(cx, mid+1.0, c1)
							} else {
								centerText(cx, mid-0.6, c1)
								pdf.SetFont("Go", "", 7.7)
								centerText(cx, mid+2.8, c2)
							}
						}
						rPos = rNext
					}
				}

				// Piket column: merge consecutive identical non-empty piket assignments within this day block.
				for rPos := dStart; rPos < dEnd; {
					pk := slice[rPos].row.Piket
					rNext := rPos + 1
					if pk.hasAssignment() {
						for rNext < dEnd && slice[rNext].row.Piket.equalContent(pk) {
							rNext++
						}
					}
					cy0, cy1 := rowTop[rPos], rowTop[rNext]
					if rPos > dStart {
						setBorderLight()
						pdf.Line(xPiket, cy0, right, cy0)
					}
					cx := xPiket + colPiket/2
					if !pk.hasAssignment() {
						pageHasDash = true
						setMuted()
						pdf.SetFont("Go", "", 8.2)
						centerText(cx, (cy0+cy1)/2+1.0, "—")
					} else {
						codes := []string{}
						if pk.First != "" {
							c := pk.FirstDisplay
							if c == "" {
								c = pk.FirstCode
							}
							if isUncodedMarker(c) {
								pageHasMissingCode = true
							}
							codes = append(codes, c)
						}
						if pk.Second != "" {
							c := pk.SecondDisplay
							if c == "" {
								c = pk.SecondCode
							}
							if isUncodedMarker(c) {
								pageHasMissingCode = true
							}
							codes = append(codes, c)
						}
						blockH := 3.3 * float64(len(codes))
						py := cy0 + (cy1-cy0-blockH)/2 + 2.5
						setInk()
						for idx, code := range codes {
							if idx == 0 {
								pdf.SetFont("Go", "B", 7.8)
							} else {
								pdf.SetFont("Go", "", 7.7)
							}
							centerText(cx, py+float64(idx)*3.4, code)
						}
					}
					rPos = rNext
				}

				dStart = dEnd
			}

			// Vertical column lines + crisp outer frame for this rendered table slice.
			setBorderLight()
			for i := 1; i < len(panel.Rooms); i++ {
				rx := xRooms + float64(i)*roomW
				pdf.Line(rx, y, rx, sliceBottom)
			}
			setBorderStrong()
			for _, x := range []float64{xDay, xTime, xSubj, xRooms, xPiket} {
				pdf.Line(x, y, x, sliceBottom)
			}
			pdf.Rect(left, y, width, sliceBottom-y, "D")
			y = sliceBottom

			start = end
			if start < len(measured) {
				newPage(panelNote)
			}
		}
	}

	// Render Legenda Kode Pengawas (3-column grid across 275mm) + traceable uncoded teacher list.
	if len(matrix.Legend) > 0 || len(matrix.MissingEntries) > 0 {
		const (
			legendCols   = 3
			legendGutter = 4.0
			legendColW   = (width - legendGutter*float64(legendCols-1)) / float64(legendCols) // ~89 mm
			codeBoxW     = 16.0
			nameColW     = legendColW - codeBoxW - 3.0
		)

		type legendRowMeasure struct {
			entries [legendCols]*schoolLegendEntry
			lines   [legendCols][]string
			h       float64
		}
		legendRows := []legendRowMeasure{}
		pdf.SetFont("Go", "", 7.8)
		for i := 0; i < len(matrix.Legend); i += legendCols {
			var lr legendRowMeasure
			maxL := 1
			for c := 0; c < legendCols && i+c < len(matrix.Legend); c++ {
				e := matrix.Legend[i+c]
				lr.entries[c] = &e
				labelName := e.Name
				if e.Disambiguated && e.RawCode != "" {
					labelName += fmt.Sprintf(" (kode historis %s)", e.RawCode)
				}
				lr.lines[c] = pdf.SplitText(labelName, nameColW)
				if len(lr.lines[c]) == 0 {
					lr.lines[c] = []string{labelName}
				}
				maxL = max(maxL, len(lr.lines[c]))
			}
			lr.h = math.Max(5.6, 2.2+3.1*float64(maxL))
			legendRows = append(legendRows, lr)
		}

		// Measure traceable uncoded teachers note if any.
		missingLines := []string{}
		missingH := 0.0
		if len(matrix.MissingEntries) > 0 {
			parts := make([]string, 0, len(matrix.MissingEntries))
			for _, me := range matrix.MissingEntries {
				parts = append(parts, me.Marker+" "+me.Name)
			}
			pdf.SetFont("Go", "", 7.8)
			missingLines = pdf.SplitText("Pengawas belum memiliki kode: "+strings.Join(parts, "   ·   "), width-5.0)
			missingH = 4.5 + 3.2*float64(len(missingLines))
		}

		legendHeadH := 7.0
		firstLegendChunk := legendHeadH
		if len(legendRows) > 0 {
			firstLegendChunk += legendRows[0].h
		} else {
			firstLegendChunk += missingH
		}

		// Start legend on next page if even heading + first row won't fit comfortably.
		if y != top && y+5.5+firstLegendChunk > limit {
			newPage("Legenda Kode Pengawas")
		} else if y != top {
			y += 5.5
		}

		drawLegendHeader := func(continued bool) {
			setInk()
			pdf.SetFont("Go", "B", 8.6)
			title := "LEGENDA KODE PENGAWAS"
			if continued {
				title += " (LANJUTAN)"
			}
			pdf.Text(left, y+3.6, title)
			setBorderStrong()
			pdf.Line(left, y+5.0, right, y+5.0)
			y += legendHeadH
		}

		if len(legendRows) > 0 {
			drawLegendHeader(false)
			for idx, lr := range legendRows {
				// Avoid leaving the approval block orphaned on its own page after the final legend rows.
				remH := missingH + signHeight + 4.0
				for k := idx; k < len(legendRows); k++ {
					remH += legendRows[k].h
				}
				if y+lr.h > limit || (len(legendRows)-idx <= 2 && y != top && y+remH > limit && remH <= limit-top-legendHeadH) {
					newPage("Legenda Kode Pengawas")
					drawLegendHeader(true)
				}
				for c := 0; c < legendCols; c++ {
					entry := lr.entries[c]
					if entry == nil {
						continue
					}
					cx := left + float64(c)*(legendColW+legendGutter)
					pdf.SetFillColor(242, 245, 248)
					pdf.Rect(cx, y, codeBoxW, lr.h, "F")
					setBorderLight()
					pdf.Rect(cx, y, legendColW, lr.h, "D")
					pdf.Line(cx+codeBoxW, y, cx+codeBoxW, y+lr.h)
					setInk()
					pdf.SetFont("Go", "B", 7.9)
					centerText(cx+codeBoxW/2, y+lr.h/2+1.0, entry.Code)
					pdf.SetFont("Go", "", 7.8)
					ty := y + (lr.h-3.1*float64(len(lr.lines[c])))/2 + 2.3
					drawLines(cx+codeBoxW+1.8, ty, 3.1, lr.lines[c])
				}
				y += lr.h
			}
		}

		if len(missingLines) > 0 {
			pageHasMissingCode = true
			if y+2.5+missingH > limit {
				newPage("Catatan Kode Pengawas")
			} else {
				y += 2.5
			}
			pdf.SetFillColor(248, 249, 250)
			pdf.Rect(left, y, width, missingH, "F")
			setBorderLight()
			pdf.Rect(left, y, width, missingH, "D")
			setMuted()
			pdf.SetFont("Go", "", 7.8)
			drawLines(left+2.5, y+3.6, 3.2, missingLines)
			y += missingH
		}
	}

	// Ensure approval block fits; if it overflows, break cleanly.
	if y+signHeight > limit {
		newPage("Pengesahan")
	}

	// Leave a full writable region for both positions, strictly from schoolProfile.
	y += 7.0
	setInk()
	pdf.SetFont("Go", "", 9.0)
	centerText(78, y, "Wakil Kepala Sekolah Bidang Kesiswaan")
	centerText(219, y, "Kepala Sekolah")
	if signed {
		schoolImageBox(pdf, "deputy", p.Deputy, 47, y+2, 62, 20)
		schoolImageBox(pdf, "principal", p.Principal, 188, y+2, 62, 20)
		schoolImageBox(pdf, "stamp", p.Stamp, 161, y+0.5, 24, 24)
	}
	pdf.SetFont("Go", "B", 9.1)
	for j, nameLines := range [][]string{deputyLines, principalLines} {
		cx := []float64{78, 219}[j]
		if len(nameLines) == 0 {
			setBorderStrong()
			pdf.Line(cx-33, y+26.5, cx+33, y+26.5)
		}
		for k, s := range nameLines {
			centerText(cx, y+26.2+float64(k)*lineH, s)
		}
	}

	var out bytes.Buffer
	err := pdf.Output(&out)
	return out.Bytes(), err
}
