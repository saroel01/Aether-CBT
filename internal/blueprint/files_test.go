package blueprint

import (
	"archive/zip"
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func save(t *testing.T, f *excelize.File) []byte {
	t.Helper()
	b, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestPackageTemplate(t *testing.T) {
	items := []Item{
		{ID: "001", Position: 1, Text: "=1+1", Group: "A", Type: "Pilihan ganda"},
		{ID: "002", Position: 2, Text: strings.Repeat("Kelas XI  ", 20), Material: "=1+1"},
		{ID: "003", Position: 3, Text: "Kosong"},
	}
	data, err := Template("Kimia XI", "sha-1", items)
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	const sheet = "Kisi-kisi"
	for _, cell := range []string{"E4", "F4", "G6"} {
		id, err := f.GetCellStyle(sheet, cell)
		if err != nil {
			t.Fatal(err)
		}
		style, err := f.GetStyle(id)
		if err != nil || style.NumFmt != 49 {
			t.Fatal("teacher labels must preserve literal codes", cell, style, err)
		}
	}
	for _, c := range []string{"H", "I"} {
		if visible, err := f.GetColVisible(sheet, c); err != nil || visible {
			t.Fatal(c, visible, err)
		}
	}
	for _, c := range []string{"B4", "E5"} {
		if formula, err := f.GetCellFormula(sheet, c); err != nil || formula != "" {
			t.Fatal(c, formula, err)
		}
	}
	if err = f.SetCellStr(sheet, "F4", "Mengenali rumus"); err != nil {
		t.Fatal(err)
	}
	if err = f.SetCellStr(sheet, "G4", "A & B < C"); err != nil {
		t.Fatal(err)
	}
	a, err := f.GetRows(sheet)
	if err != nil {
		t.Fatal(err)
	}
	for i, row := range [][]string{a[4], a[3]} {
		cell, _ := excelize.CoordinatesToCellName(1, i+4)
		if err = f.SetSheetRow(sheet, cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := Parse("KISI.XLSX", save(t, f))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Number != 4 || rows[0].ID != "002" || rows[0].Fingerprint != "sha-1" || rows[0].Material != "=1+1" || rows[0].Text != Preview(items[1].Text) || rows[0].Problem != "" || rows[1].ID != "001" || rows[1].TP != "Mengenali rumus" || rows[1].Indicator != "A & B < C" || rows[1].Positions[0] != 1 || rows[1].Problem != "" {
		t.Fatalf("%+v", rows)
	}
	if err = f.SetCellStr(sheet, "I4", ""); err != nil {
		t.Fatal(err)
	}
	if rows, err = Parse("a.xlsx", save(t, f)); err == nil && rows[0].Problem == "" {
		t.Fatal("missing binding accepted")
	}
}

func plain(t *testing.T, rs ...[]string) []byte {
	f := excelize.NewFile()
	defer f.Close()
	for i, row := range rs {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := f.SetSheetRow("Sheet1", cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	return save(t, f)
}

func TestTeacherXLSX(t *testing.T) {
	data := plain(t, []string{"KISI-KISI SEMESTER GANJIL"}, []string{"No.", "Materi Pokok", "Tujuan Pembelajaran (TP)", "Indikator Soal", "No. Soal", "Bentuk Soal"}, []string{"8", "Ikatan", "Analisis", "I1", "1, 3–5 dan 7", "PG"}, []string{"9", "Asam", "", "I2", "7–3"}, []string{"10", "", "TP3", "", "1-99999999"}, []string{"11", "A", "", "", "1-3; 3"})
	rows, err := Parse("guru.xlsx", data)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 || rows[0].Number != 3 || !reflect.DeepEqual(rows[0].Positions, []int{1, 3, 4, 5, 7}) || rows[0].Material != "Ikatan" || rows[0].TP != "Analisis" || rows[0].Indicator != "I1" || rows[0].Type != "PG" || rows[0].Problem != "" {
		t.Fatalf("%+v", rows)
	}
	for _, r := range rows[1:] {
		if r.Problem == "" || len(r.Positions) > 0 {
			t.Fatalf("ambiguous input %+v", r)
		}
	}
	rows, err = Parse("t.xlsx", plain(t, []string{"No", "Materi", "Indikator"}, []string{"2", "Tema", "I"}))
	if err != nil || len(rows) != 1 || len(rows[0].Positions) != 0 {
		t.Fatal("ordinal used as question", rows, err)
	}
	if _, err = Parse("t.xlsx", plain(t, []string{"Nomor soal", "Materi", "Materi Pokok"}, []string{"2", "Tema", "Lain"})); err == nil {
		t.Fatal("duplicate header")
	}
}

func zipped(t *testing.T, parts map[string]string) []byte {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for k, v := range parts {
		p, e := w.Create(k)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = p.Write([]byte(v)); e != nil {
			t.Fatal(e)
		}
	}
	if e := w.Close(); e != nil {
		t.Fatal(e)
	}
	return buf.Bytes()
}

func TestRejectInvalidFiles(t *testing.T) {
	if _, err := Parse("unsupported.docx", bytes.Repeat([]byte{'a'}, 6<<20)); err != errFormat {
		t.Fatalf("accepted non-Excel extension: %v", err)
	}

	for file, data := range map[string][]byte{
		"a.csv":  []byte("No. soal,Materi"),
		"b.docx": plain(t, []string{"Materi", "TP"}),
		"c.xlsx": []byte("xyz"),
		"d.xlsx": zipped(t, map[string]string{"xl/workbook.xml": strings.Repeat("a", 26<<20)}),
		"e.xlsx": zipped(t, map[string]string{"xl/vbaProject.bin": "xyz", "xl/workbook.xml": "<doc/>"}),
	} {
		if _, err := Parse(file, data); err == nil {
			t.Fatal(file)
		}
	}
	f := excelize.NewFile()
	defer f.Close()
	f.SetCellStr("Sheet1", "A1", "Materi")
	f.SetCellStr("Sheet1", "B1", "No. Soal")
	f.SetCellStr("Sheet1", "A2", "A")
	f.SetCellFormula("Sheet1", "B2", "=1+1")
	rows, err := Parse("a.xlsx", save(t, f))
	if err == nil && (len(rows) == 0 || rows[0].Problem == "") {
		t.Fatal("formula accepted")
	}
}

func TestMergedTeacherLabels(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	for c, v := range map[string]string{"A1": "No. soal", "B1": "Materi", "C1": "TP", "A2": "1", "B2": "Kinetika", "C2": "Laju reaksi", "A3": "2", "A4": "3", "C4": "Ion"} {
		if err := f.SetCellStr("Sheet1", c, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.MergeCell("Sheet1", "B2", "B3"); err != nil {
		t.Fatal(err)
	}
	rows, err := Parse("m.xlsx", save(t, f))
	if err != nil || len(rows) != 3 || rows[1].Material != "Kinetika" || rows[1].TP != "" || rows[2].Material != "" {
		t.Fatalf("merge: %+v %v", rows, err)
	}
}

func TestLongLabels(t *testing.T) {
	data, err := Template("XI", "pkg", []Item{{ID: "id", Position: 1, TP: strings.Repeat("Suhu dan konsentrasi. ", 15)}})
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if h, err := f.GetRowHeight(sheet, 4); err != nil || h < 140 {
		t.Fatal(h, err)
	}
}
