// Package blueprint exchanges optional teaching metadata. It never reads answers,
// matches a package or changes a saved mapping. Callers must validate every ID,
// package fingerprint and position against their authorized question catalog.
package blueprint

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

type Item struct {
	ID                                                            string
	Position                                                      int
	Text, Group, Type, Material, TP, Indicator, Level, Difficulty string
}

// Row is one filled question row of a template. Problem explains a row that cannot be
// used as it is; the other rows stay usable.
type Row struct {
	Number, Position                                                                                int
	ID, Fingerprint, Digest, Text, Group, Type, Material, TP, Indicator, Level, Difficulty, Problem string
}

// levels are the cognitive levels a teacher chooses from. Only the code is stored.
var levels = []struct{ code, label, meaning string }{
	{"L1", "L1 Memahami", "Mengingat atau menjelaskan konsep."},
	{"L2", "L2 Menerapkan", "Memakai konsep atau rumus untuk menyelesaikan soal."},
	{"L3", "L3 Menalar", "Menganalisis, menilai, atau menyimpulkan dari data atau masalah baru."},
	{"C1", "C1 Mengingat", "Menyebutkan kembali fakta, istilah, atau rumus."},
	{"C2", "C2 Memahami", "Menjelaskan atau memberi contoh dengan kalimat sendiri."},
	{"C3", "C3 Menerapkan", "Memakai cara yang sudah dipelajari."},
	{"C4", "C4 Menganalisis", "Menguraikan bagian-bagian dan hubungannya."},
	{"C5", "C5 Mengevaluasi", "Menilai dengan alasan atau kriteria."},
	{"C6", "C6 Mencipta", "Menyusun sesuatu yang baru."},
}

// Level returns the stored code for a level as chosen in the template or the app.
func Level(text string) (string, bool) {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return "", true
	}
	for _, l := range levels {
		if strings.EqualFold(text, l.code) || strings.EqualFold(text, l.label) || strings.EqualFold(text, strings.TrimPrefix(l.label, l.code+" ")) {
			return l.code, true
		}
	}
	return "", false
}

// LevelLabel names a stored level code.
func LevelLabel(code string) string {
	for _, l := range levels {
		if l.code == code {
			return l.label
		}
	}
	return ""
}

// Preview shows how a question starts and ends, because long questions open with a story
// and ask something in their last sentence.
func Preview(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) <= 190 {
		return text
	}
	head, tail := string(runes[:92]), string(runes[len(runes)-92:])
	if i := strings.LastIndex(head, " "); i > 0 {
		head = head[:i]
	}
	if i := strings.Index(tail, " "); i >= 0 {
		tail = tail[i+1:]
	}
	return head + " … " + tail
}

// Excerpt shows just enough of a question to recognise it. It never holds more than half
// of the words, because the workbook may end up with a student. With ends, it also shows
// how the question closes, for questions that open with the same words.
func Excerpt(text string, ends bool) string {
	words := strings.Fields(text)
	if len(words) < 2 {
		runes := []rune(strings.Join(words, ""))
		if len(runes) == 0 {
			return ""
		}
		return string(runes[:min(30, len(runes)/2)]) + "…"
	}
	n := min(8, len(words)/2)
	if ends && n > 1 {
		return clip(strings.Join(words[:n-n/2], " "), 40) + " … " + clip(strings.Join(words[len(words)-n/2:], " "), 40)
	}
	return clip(strings.Join(words[:n], " "), 60) + " …"
}

func clip(text string, limit int) string {
	if runes := []rune(text); len(runes) > limit {
		return string(runes[:limit])
	}
	return text
}

// excerpts lengthens nothing: questions with the same opening show their ending instead.
func excerpts(items []Item) []string {
	seen := map[string]int{}
	for _, item := range items {
		seen[Excerpt(item.Text, false)]++
	}
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = Excerpt(item.Text, seen[Excerpt(item.Text, false)] > 1)
	}
	return out
}

// Digest identifies the full wording of a question without revealing it.
func Digest(text string) string {
	sum := sha256.Sum256([]byte(strings.Join(strings.Fields(text), " ")))
	return hex.EncodeToString(sum[:12])
}

// Describes tells whether a row belongs to a question. The digest covers the full wording;
// the visible excerpt still has to agree, in case cells were moved between rows.
func (r Row) Describes(text string) bool {
	if r.Digest == "" {
		return samePreview(r.Text, text)
	}
	excerpt := strings.Join(strings.Fields(r.Text), " ")
	return r.Digest == Digest(text) && (excerpt == Excerpt(text, false) || excerpt == Excerpt(text, true))
}

// samePreview reads templates from before 2027, which held a longer excerpt and no digest.
// The oldest ones held the first 95 characters.
func samePreview(excerpt, text string) bool {
	excerpt = strings.Join(strings.Fields(excerpt), " ")
	if excerpt == strings.Join(strings.Fields(Preview(text)), " ") {
		return true
	}
	runes := []rune(strings.Join(strings.Fields(text), " "))
	return len(runes) > 96 && excerpt == strings.TrimSpace(string(runes[:95])+"…")
}

const (
	sheet     = "Kisi-kisi"
	listSheet = "Daftar"
	maxRows   = 2000
	headerRow = 5
	firstRow  = 6
	listStart = 5
)

const (
	colorNight     = "101A33"
	colorAccent    = "26427F"
	colorSoft      = "EAEFFA"
	colorCanvas    = "F4F6FA"
	colorInk       = "121A2C"
	colorInk2      = "3F4A60"
	colorMuted     = "5C677D"
	colorLine      = "D5DBE6"
	colorAlert     = "B3261E"
	colorAlertSoft = "FCE8E6"
)

// Warning is printed on every sheet, because each of them can be printed on its own.
const Warning = "Memuat soal ujian. Jangan dibagikan ke siswa."

var tableHeaders = []string{"No. soal", "Pertanyaan (otomatis dari soal)", "Bentuk soal", "Materi", "Tujuan pembelajaran", "Level kognitif", "Indikator soal", "Kesulitan", "Grup", "ID soal", "Paket soal", "Sidik soal"}

// book collects the first error, so that a sheet can be described step by step.
type book struct {
	f      *excelize.File
	styles map[cellStyle]int
	err    error
}

type cellStyle struct {
	size            float64
	bold            bool
	color, fill     string
	align, vertical string
	indent          int
	box, text, open bool // border, literal text, editable on a protected sheet
}

func (b *book) do(err error) {
	if b.err == nil {
		b.err = err
	}
}

func (b *book) style(s cellStyle) int {
	if id, ok := b.styles[s]; ok {
		return id
	}
	if s.vertical == "" {
		s.vertical = "center"
	}
	style := excelize.Style{
		Font:       &excelize.Font{Family: "Arial", Size: s.size, Bold: s.bold, Color: s.color},
		Alignment:  &excelize.Alignment{Horizontal: s.align, Vertical: s.vertical, WrapText: true, Indent: s.indent},
		Protection: &excelize.Protection{Locked: !s.open},
	}
	if s.fill != "" {
		style.Fill = excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{s.fill}}
	}
	if s.text {
		style.NumFmt = 49 // keep codes such as 3.10 or 1-2 as text
	}
	if s.box {
		for _, side := range []string{"left", "right", "top", "bottom"} {
			style.Border = append(style.Border, excelize.Border{Type: side, Color: colorLine, Style: 1})
		}
	}
	id, err := b.f.NewStyle(&style)
	b.do(err)
	b.styles[s] = id
	return id
}

func (b *book) set(ws, cell string, value any, s cellStyle) {
	switch v := value.(type) {
	case nil:
	case int:
		b.do(b.f.SetCellInt(ws, cell, int64(v)))
	case string:
		if v != "" {
			b.do(b.f.SetCellStr(ws, cell, v))
		}
	}
	b.do(b.f.SetCellStyle(ws, cell, cell, b.style(s)))
}

func (b *book) head(ws, name, sub, last string) {
	b.do(b.f.MergeCell(ws, "A1", last+"1"))
	b.do(b.f.MergeCell(ws, "A2", last+"2"))
	top := cellStyle{size: 15, bold: true, color: "FFFFFF", fill: colorNight, align: "left", indent: 1}
	under := cellStyle{size: 10, color: "C1CADB", fill: colorNight, align: "left", indent: 1}
	b.set(ws, "A1", name, top)
	b.set(ws, "A2", sub, under)
	b.do(b.f.SetCellStyle(ws, "A1", last+"1", b.style(top)))
	b.do(b.f.SetCellStyle(ws, "A2", last+"2", b.style(under)))
	b.do(b.f.SetRowHeight(ws, 1, 30))
	b.do(b.f.SetRowHeight(ws, 2, 22))
	warn := cellStyle{size: 10.5, bold: true, color: colorAlert, fill: colorAlertSoft, align: "left", indent: 1}
	b.do(b.f.MergeCell(ws, "A3", last+"3"))
	b.set(ws, "A3", Warning, warn)
	b.do(b.f.SetCellStyle(ws, "A3", last+"3", b.style(warn)))
	b.do(b.f.SetRowHeight(ws, 3, 24))
}

// finish hides grid lines, protects the cells teachers do not fill, and prints on A4.
func (b *book) finish(ws, titleRows string) {
	hidden, fit := false, true
	width, height, paper, orientation := 1, 0, 9, "landscape"
	b.do(b.f.SetSheetView(ws, 0, &excelize.ViewOptions{ShowGridLines: &hidden}))
	b.do(b.f.SetSheetProps(ws, &excelize.SheetPropsOptions{FitToPage: &fit}))
	b.do(b.f.SetPageLayout(ws, &excelize.PageLayoutOptions{Size: &paper, Orientation: &orientation, FitToWidth: &width, FitToHeight: &height}))
	b.do(b.f.SetHeaderFooter(ws, &excelize.HeaderFooterOptions{OddFooter: "&L" + Warning + "&RHalaman &P dari &N"}))
	b.do(b.f.ProtectSheet(ws, &excelize.SheetProtectionOptions{SelectLockedCells: true, SelectUnlockedCells: true, FormatColumns: true, FormatRows: true, AutoFilter: true}))
	if titleRows != "" {
		b.do(b.f.SetDefinedName(&excelize.DefinedName{Name: "_xlnm.Print_Titles", Scope: ws, RefersTo: "'" + ws + "'!" + titleRows}))
	}
}

func (b *book) widths(ws string, widths ...float64) {
	for i, w := range widths {
		col, _ := excelize.ColumnNumberToName(i + 1)
		b.do(b.f.SetColWidth(ws, col, col, w))
	}
}

func (b *book) table(ws string, items []Item, fingerprint string, open bool) {
	for _, part := range []struct{ from, to, text, color string }{{"A4", "C4", "Sudah terisi dari soal", colorMuted}, {"D4", "H4", "Diisi guru", colorAccent}} {
		b.do(b.f.MergeCell(ws, part.from, part.to))
		b.set(ws, part.from, part.text, cellStyle{size: 9, bold: true, color: part.color, align: "left"})
	}
	columns := len(tableHeaders)
	if !open {
		columns = 8
	}
	cell := func(col, row int) string {
		name, _ := excelize.CoordinatesToCellName(col, row)
		return name
	}
	side := func(j int) (string, int) {
		if j == 1 {
			return "center", 0
		}
		return "left", 1
	}
	for j := 1; j <= columns; j++ {
		fill := colorAccent
		if j < 4 || j > 8 {
			fill = colorInk2
		}
		align, indent := side(j)
		b.set(ws, cell(j, headerRow), tableHeaders[j-1], cellStyle{size: 10, bold: true, color: "FFFFFF", fill: fill, align: align, indent: indent, box: true})
	}
	b.do(b.f.SetRowHeight(ws, 4, 20))
	b.do(b.f.SetRowHeight(ws, headerRow, 28))
	shown := excerpts(items)
	for i, item := range items {
		r := firstRow + i
		values := []any{item.Position, shown[i], item.Type, item.Material, item.TP, LevelLabel(item.Level), item.Indicator, DifficultyLabel(item.Difficulty), item.Group, item.ID, fingerprint, Digest(item.Text)}
		lines := 1
		for j := 1; j <= columns; j++ {
			text, _ := values[j-1].(string)
			if len(text) > 4*MaxText {
				b.do(errors.New("Teks kisi-kisi terlalu panjang."))
				return
			}
			if j <= 8 {
				lines = max(lines, wrapped(text, []int{9, 42, 15, 20, 33, 14, 42, 11}[j-1]))
			}
			style := cellStyle{size: 10, bold: j == 1, color: colorInk, fill: "FFFFFF", vertical: "top", box: true, text: j > 1}
			style.align, style.indent = side(j)
			if j < 4 || j > 8 {
				style.fill = colorCanvas
				if j > 1 {
					style.color = colorInk2
				}
			} else {
				style.open = open
			}
			b.set(ws, cell(j, r), values[j-1], style)
		}
		b.do(b.f.SetRowHeight(ws, r, float64(min(405, max(48, 13*lines+8)))))
	}
	b.widths(ws, 9, 48, 18, 24, 38, 17, 48, 14)
}

func wrapped(text string, width int) int {
	lines := 0
	for _, line := range strings.Split(text, "\n") {
		lines += max(1, (utf8.RuneCountInString(line)+width-1)/width)
	}
	return lines
}

func (b *book) validate(ws, area, list, name, message string) {
	dv := excelize.NewDataValidation(true)
	dv.Sqref = area
	dv.SetSqrefDropList(list)
	dv.SetError(excelize.DataValidationErrorStyleStop, name, message)
	b.do(b.f.AddDataValidation(ws, dv))
}

func (b *book) limit(ws, area string, n int) {
	dv := excelize.NewDataValidation(true)
	dv.Sqref = area
	b.do(dv.SetRange(0, n, excelize.DataValidationTypeTextLength, excelize.DataValidationOperatorBetween))
	dv.SetError(excelize.DataValidationErrorStyleStop, "Terlalu panjang", fmt.Sprintf("Paling banyak %d huruf.", n))
	b.do(b.f.AddDataValidation(ws, dv))
}

// pick offers a short fixed list.
func (b *book) pick(ws, area, name string, values []string) {
	dv := excelize.NewDataValidation(true)
	dv.Sqref = area
	b.do(dv.SetDropList(values))
	dv.SetError(excelize.DataValidationErrorStyleStop, name, "Pilih salah satu dari daftar di sel itu.")
	b.do(b.f.AddDataValidation(ws, dv))
}

// tintBlank colours cells that still need an answer.
func (b *book) tintBlank(ws, area, first string) {
	id, err := b.f.NewConditionalStyle(&excelize.Style{Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{colorSoft}}})
	b.do(err)
	b.do(b.f.SetConditionalFormat(ws, area, []excelize.ConditionalFormatOptions{{Type: "formula", Criteria: "LEN(TRIM(" + first + "))=0", Format: &id}}))
}

// Template builds the one workbook teachers fill in. Topics and objectives are written
// once on the Daftar sheet and then chosen, so that spelling differences do not split the
// analysis. Hidden columns tie each row to its question; they are not credentials.
func Template(name, fingerprint string, items []Item) ([]byte, error) {
	if len(items) == 0 || len(items) > maxRows || fingerprint == "" {
		return nil, errors.New("Paket harus memiliki 1–2.000 soal dan identitas yang valid.")
	}
	var materials, objectives []string
	seen := map[string]bool{}
	for _, item := range items {
		if item.Position < 1 || item.ID == "" {
			return nil, errors.New("Ada soal tanpa nomor atau identitas.")
		}
		if v := item.Material; v != "" && !seen["m"+v] {
			seen["m"+v], materials = true, append(materials, v)
		}
		if v := item.TP; v != "" && !seen["t"+v] {
			seen["t"+v], objectives = true, append(objectives, v)
		}
	}
	b := &book{f: excelize.NewFile(), styles: map[cellStyle]int{}}
	defer b.f.Close()
	b.do(b.f.SetSheetName("Sheet1", "Petunjuk"))
	for _, ws := range []string{listSheet, sheet, "Contoh"} {
		_, err := b.f.NewSheet(ws)
		b.do(err)
	}
	last := firstRow + len(items) - 1
	sub := Preview(name)

	b.head(sheet, "Lembar isian guru", sub, "H")
	b.table(sheet, items, fingerprint, true)
	b.do(b.f.SetColVisible(sheet, "I:L", false))
	b.do(b.f.SetPanes(sheet, &excelize.Panes{Freeze: true, XSplit: 2, YSplit: headerRow, TopLeftCell: "C6", ActivePane: "bottomRight", Selection: []excelize.Selection{{Pane: "bottomRight", ActiveCell: "D6", SQRef: "D6"}}}))
	b.do(b.f.AutoFilter(sheet, fmt.Sprintf("A%d:H%d", headerRow, last), nil))
	area := func(col string) string { return fmt.Sprintf("%s%d:%s%d", col, firstRow, col, last) }
	b.tintBlank(sheet, fmt.Sprintf("D%d:H%d", firstRow, last), "D6")
	listEnd := func(list []string) int { return listStart - 1 + max(40, len(list)+10) }
	choices := func(col string, end int) string {
		start := fmt.Sprintf("%s!$%s$%d", listSheet, col, listStart)
		return fmt.Sprintf("OFFSET(%s,0,0,MAX(1,COUNTA(%s:$%s$%d)),1)", start, start, col, end)
	}
	b.validate(sheet, area("D"), choices("B", listEnd(materials)), "Materi belum ada di daftar", "Tulis materinya dulu di lembar Daftar, lalu pilih di sini.")
	b.validate(sheet, area("E"), choices("D", listEnd(objectives)), "Tujuan belum ada di daftar", "Tulis tujuannya dulu di lembar Daftar, lalu pilih di sini.")
	names := make([]string, len(levels))
	for i, l := range levels {
		names[i] = l.label
	}
	b.pick(sheet, area("F"), "Pilih level kognitif", names)
	b.limit(sheet, area("G"), MaxText)
	names = nil
	for _, o := range Difficulties {
		names = append(names, o.Label)
	}
	b.pick(sheet, area("H"), "Pilih kesulitan", names)
	b.finish(sheet, "$4:$5")

	b.lists(materials, listEnd(materials), objectives, listEnd(objectives))
	b.example()
	b.guide(sub, last)
	// Counts on the first sheet are formulas; let the spreadsheet program work them out.
	recalculate := true
	b.do(b.f.SetCalcProps(&excelize.CalcPropsOptions{FullCalcOnLoad: &recalculate}))
	b.f.SetActiveSheet(0)
	if b.err != nil {
		return nil, b.err
	}
	buf, err := b.f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (b *book) lists(materials []string, endMaterials int, objectives []string, endObjectives int) {
	const ws = listSheet
	b.head(ws, "Daftar materi dan tujuan pembelajaran", "Tulis masing-masing satu kali. Daftar ini menjadi pilihan di lembar Kisi-kisi.", "D")
	for _, part := range []struct {
		number, col, name string
		values            []string
		end, limit        int
	}{{"A", "B", "Daftar materi", materials, endMaterials, MaxMaterial}, {"C", "D", "Daftar tujuan pembelajaran", objectives, endObjectives, MaxText}} {
		header := cellStyle{size: 10, bold: true, color: "FFFFFF", fill: colorAccent, align: "center", box: true}
		b.set(ws, part.number+"4", "No.", header)
		header.align, header.indent = "left", 1
		b.set(ws, part.col+"4", part.name, header)
		for r := listStart; r <= part.end; r++ {
			i := r - listStart
			b.set(ws, part.number+strconv.Itoa(r), i+1, cellStyle{size: 10, color: colorMuted, fill: colorCanvas, align: "center", box: true})
			var value any
			if i < len(part.values) {
				value = part.values[i]
			}
			b.set(ws, part.col+strconv.Itoa(r), value, cellStyle{size: 10, color: colorInk, align: "left", indent: 1, box: true, text: true, open: true})
			b.do(b.f.SetRowHeight(ws, r, 30))
		}
		cells := fmt.Sprintf("%s%d:%s%d", part.col, listStart, part.col, part.end)
		b.limit(ws, cells, part.limit)
		b.tintBlank(ws, cells, part.col+strconv.Itoa(listStart))
	}
	b.do(b.f.SetRowHeight(ws, 4, 26))
	b.widths(ws, 6, 36, 6, 80)
	b.do(b.f.SetPanes(ws, &excelize.Panes{Freeze: true, YSplit: 4, TopLeftCell: "A5", ActivePane: "bottomLeft", Selection: []excelize.Selection{{Pane: "bottomLeft", ActiveCell: "B5", SQRef: "B5"}}}))
	b.finish(ws, "$4:$4")
}

func (b *book) example() {
	const ws = "Contoh"
	b.head(ws, "Contoh pengisian", "Contoh umum untuk melihat cara mengisi. Lembar ini tidak ikut masuk ke aplikasi.", "H")
	b.table(ws, []Item{
		{Position: 1, Type: "Pilihan ganda", Level: "L2", Difficulty: "easy", Material: "Persentase", TP: "Menerapkan persentase dalam masalah jual beli",
			Text:      "Sebuah toko memberi potongan 20% untuk sepatu seharga Rp250.000. Harga yang harus dibayar adalah …",
			Indicator: "Disajikan harga barang dan potongannya, peserta didik dapat menghitung harga yang harus dibayar."},
		{Position: 2, Type: "Pilihan ganda kompleks", Level: "L3", Difficulty: "hard", Material: "Penyajian data", TP: "Menganalisis data yang disajikan dalam tabel dan grafik",
			Text:      "Perhatikan grafik jumlah pengunjung perpustakaan selama enam bulan. Pilih semua pernyataan yang benar.",
			Indicator: "Disajikan grafik garis, peserta didik dapat menentukan pernyataan yang sesuai dengan data."},
		{Position: 3, Type: "Esai", Level: "L1", Difficulty: "medium", Material: "Ukuran pemusatan data", TP: "Menjelaskan ukuran pemusatan data",
			Text:      "Jelaskan perbedaan antara median dan rata-rata dari sekumpulan data.",
			Indicator: "Peserta didik dapat menjelaskan perbedaan median dan rata-rata."},
	}, "", false)
	b.finish(ws, "")
}

func (b *book) guide(sub string, last int) {
	const ws = "Petunjuk"
	b.head(ws, "Cara mengisi lembar ini", sub, "C")
	r := 4
	at := func(col string) string { return col + strconv.Itoa(r) }
	for i, step := range []struct {
		text   string
		height float64
	}{
		{"Buka lembar Daftar. Tulis semua materi dan tujuan pembelajaran yang diujikan, masing-masing satu kali.", 34},
		{"Buka lembar Kisi-kisi. Untuk setiap soal, pilih materi, tujuan pembelajaran, dan level kognitif, lalu tulis indikatornya. Kesulitan adalah perkiraan Anda. Semua kolom boleh dikosongkan. Kolom biru muda adalah yang masih kosong.", 48},
		{"Simpan berkas ini, lalu unggah di aplikasi pada soal yang sama. Kisi-kisi untuk dibagikan atau dicetak diunduh dari aplikasi, bukan dari berkas ini.", 34},
	} {
		b.set(ws, at("A"), i+1, cellStyle{size: 12, bold: true, color: colorAccent, align: "center", vertical: "top"})
		b.do(b.f.MergeCell(ws, at("B"), at("C")))
		b.set(ws, at("B"), step.text, cellStyle{size: 10.5, color: colorInk, align: "left", vertical: "top"})
		b.do(b.f.SetRowHeight(ws, r, step.height))
		r++
	}
	section := func(name string) {
		b.do(b.f.SetRowHeight(ws, r, 10))
		r++
		b.do(b.f.MergeCell(ws, at("A"), at("C")))
		b.set(ws, at("A"), name, cellStyle{size: 11, bold: true, color: colorInk, align: "left"})
		b.do(b.f.SetRowHeight(ws, r, 24))
		r++
	}
	label := func(name string, bold bool) {
		b.do(b.f.MergeCell(ws, at("A"), at("B")))
		b.set(ws, at("A"), name, cellStyle{size: 10, bold: bold, color: colorInk, align: "left"})
		b.do(b.f.SetRowHeight(ws, r, 20))
	}
	section("Yang sudah terisi")
	for i, name := range tableHeaders[3:8] {
		col := string(rune('D' + i))
		label(name, false)
		b.set(ws, at("C"), nil, cellStyle{size: 10, bold: true, color: colorInk, align: "left"})
		b.do(b.f.SetCellFormula(ws, at("C"), fmt.Sprintf(`COUNTA('%s'!%s%d:%s%d)&" dari "&COUNT('%s'!A%d:A%d)&" soal"`, sheet, col, firstRow, col, last, sheet, firstRow, last)))
		r++
	}
	section("Level kognitif: tingkat berpikir yang dibutuhkan untuk menjawab soal. Pakai L1 sampai L3, atau C1 sampai C6 bila sekolah memakainya.")
	for _, l := range levels {
		label(l.label, true)
		b.set(ws, at("C"), l.meaning, cellStyle{size: 10, color: colorInk, align: "left"})
		r++
	}
	section("Indikator soal: kemampuan yang diuji oleh soal itu")
	b.do(b.f.MergeCell(ws, at("A"), at("C")))
	b.set(ws, at("A"), `Pola yang mudah: "Disajikan …, peserta didik dapat …". Lihat lembar Contoh.`, cellStyle{size: 10, color: colorInk, align: "left"})
	b.do(b.f.SetRowHeight(ws, r, 22))
	b.widths(ws, 6, 18, 80)
	b.finish(ws, "")
}
