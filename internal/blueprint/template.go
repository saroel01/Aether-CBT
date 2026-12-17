// Package blueprint exchanges optional teaching metadata. It never reads answers,
// matches a package or changes a saved mapping. Callers must validate every ID,
// package fingerprint and position against their authorized question catalog.
package blueprint

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

type Item struct {
	ID                                         string
	Position                                   int
	Text, Group, Type, Material, TP, Indicator string
}

type Row struct {
	Number                                                               int
	Positions                                                            []int
	ID, Fingerprint, Text, Group, Type, Material, TP, Indicator, Problem string
}

// Preview is also used to compare visible context against the bank after import.
func Preview(text string) string {
	short := []rune(strings.Join(strings.Fields(text), " "))
	if len(short) > 96 {
		return string(short[:95]) + "…"
	}
	return string(short)
}

const sheet = "Kisi-kisi"
const title = "AETHER CBT    /    KISI-KISI SOAL"
const maxRows = 2000

// Template keeps the source identity in the same sortable range as the teacher's
// columns. The hidden columns are not credentials or a substitute for validation.
func Template(name, fingerprint string, items []Item) ([]byte, error) {
	if len(items) == 0 || len(items) > maxRows || fingerprint == "" {
		return nil, errors.New("Paket harus memiliki 1–2.000 soal dan identitas yang valid.")
	}
	f := excelize.NewFile()
	defer f.Close()
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return nil, err
	}
	last := strconv.Itoa(len(items) + 3)
	hidden, fit := false, true
	width, height, paper, orientation := 1, 0, 9, "landscape"
	if err := errors.Join(
		f.SetSheetView(sheet, 0, &excelize.ViewOptions{ShowGridLines: &hidden}),
		f.SetSheetProps(sheet, &excelize.SheetPropsOptions{FitToPage: &fit}),
		f.SetPageLayout(sheet, &excelize.PageLayoutOptions{Size: &paper, Orientation: &orientation, FitToWidth: &width, FitToHeight: &height}),
		f.SetDefinedName(&excelize.DefinedName{Name: "_xlnm.Print_Titles", Scope: sheet, RefersTo: "'Kisi-kisi'!$1:$3"}),
		f.SetPanes(sheet, &excelize.Panes{Freeze: true, XSplit: 1, YSplit: 3, TopLeftCell: "B4", ActivePane: "bottomRight", Selection: []excelize.Selection{{Pane: "bottomRight", ActiveCell: "E4", SQRef: "E4"}}}),
		f.MergeCell(sheet, "A1", "G1"), f.MergeCell(sheet, "A2", "G2"),
		f.SetCellStr(sheet, "A1", title), f.SetCellStr(sheet, "A2", Preview(name)),
		f.SetRowHeight(sheet, 1, 23), f.SetRowHeight(sheet, 2, 34), f.SetRowHeight(sheet, 3, 31),
		f.AutoFilter(sheet, "A3:I"+last, nil), f.SetColVisible(sheet, "H:I", false),
	); err != nil {
		return nil, err
	}
	headers := []string{"No. soal", "Cuplikan soal", "Grup", "Bentuk soal", "Materi", "Tujuan pembelajaran", "Indikator", "ID soal", "Paket soal"}
	for j, w := range []float64{13, 40, 18, 20, 23, 31, 32, 20, 20} {
		col, _ := excelize.ColumnNumberToName(j + 1)
		if err := f.SetColWidth(sheet, col, col, w); err != nil {
			return nil, err
		}
		if err := f.SetCellStr(sheet, col+"3", headers[j]); err != nil {
			return nil, err
		}
	}
	for i, item := range items {
		r := i + 4
		if item.Position < 1 || item.ID == "" {
			return nil, errors.New("Ada soal tanpa nomor atau identitas.")
		}
		if err := f.SetCellInt(sheet, "A"+strconv.Itoa(r), int64(item.Position)); err != nil {
			return nil, err
		}
		lines := 4
		for j, s := range []string{Preview(item.Text), item.Group, item.Type, item.Material, item.TP, item.Indicator, item.ID, fingerprint} {
			if len(s) > 4096 {
				return nil, errors.New("Teks kisi-kisi terlalu panjang.")
			}
			// Reserve room for existing wrapped labels, not just the short prompt.
			if j < 6 {
				chars := []int{32, 13, 15, 18, 25, 26}[j]
				total := 0
				for _, line := range strings.Split(s, "\n") {
					total += max(1, (utf8.RuneCountInString(line)+chars-1)/chars)
				}
				lines = max(lines, total)
			}
			cell, _ := excelize.CoordinatesToCellName(j+2, r)
			if err := f.SetCellStr(sheet, cell, s); err != nil {
				return nil, err
			}
		}
		if err := f.SetRowHeight(sheet, r, float64(min(405, lines*14))); err != nil {
			return nil, err
		}
	}
	for _, block := range []struct {
		start, end, fg, bg, align string
		size                      float64
		bold                      bool
	}{
		{"A1", "G1", "98E6D8", "152F40", "left", 10, true},
		{"A2", "G2", "FFFFFF", "152F40", "left", 14, true},
		{"A3", "D3", "FFFFFF", "315267", "left", 10, true},
		{"E3", "I3", "FFFFFF", "116960", "left", 10, true},
		{"A4", "A" + last, "25465B", "EDF3F7", "center", 10, true},
		{"B4", "D" + last, "354B5C", "F6F8FB", "left", 10, false},
		{"E4", "G" + last, "145A68", "FFFFFF", "left", 10, false},
	} {
		style := excelize.Style{
			Font:      &excelize.Font{Family: "Calibri", Size: block.size, Color: block.fg, Bold: block.bold},
			Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{block.bg}},
			Alignment: &excelize.Alignment{Horizontal: block.align, Vertical: "center", WrapText: true},
		}
		if block.start == "E4" {
			// Preserve TP codes such as 01, 3.10 or 1-2 as text, not numbers or dates.
			style.NumFmt = 49
		}
		if block.align == "left" {
			style.Alignment.Indent = 1
		}
		if !block.bold || block.start == "A4" {
			style.Border = []excelize.Border{{Type: "bottom", Color: "DBE4E9", Style: 1}, {Type: "right", Color: "DBE4E9", Style: 1}}
		}
		id, err := f.NewStyle(&style)
		if err != nil {
			return nil, err
		}
		if err = f.SetCellStyle(sheet, block.start, block.end, id); err != nil {
			return nil, err
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
