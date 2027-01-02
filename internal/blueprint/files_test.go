package blueprint

import (
	"archive/zip"
	"bytes"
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

func open(t *testing.T, data []byte) *excelize.File {
	t.Helper()
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func fill(t *testing.T, f *excelize.File, cells map[string]string) {
	t.Helper()
	for cell, v := range cells {
		if err := f.SetCellStr(sheet, cell, v); err != nil {
			t.Fatal(err)
		}
	}
}

func sample(t *testing.T) *excelize.File {
	t.Helper()
	data, err := Template("Kimia XI", "sha-1", []Item{
		{ID: "001", Position: 1, Text: "=1+1", Group: "A", Type: "Pilihan ganda"},
		{ID: "002", Position: 2, Text: strings.Repeat("Kelas XI  ", 40), Material: "=1+1", Level: "L3"},
		{ID: "003", Position: 3, Text: "Kosong", Type: "Esai"},
		{ID: "004", Position: 4, Text: "Lain", Type: "Esai"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return open(t, data)
}

func TestTemplateRoundTrip(t *testing.T) {
	f := sample(t)
	for _, cell := range []string{"D6", "E6", "G9"} {
		id, err := f.GetCellStyle(sheet, cell)
		if err != nil {
			t.Fatal(err)
		}
		style, err := f.GetStyle(id)
		if err != nil || style.NumFmt != 49 || style.Protection == nil || style.Protection.Locked {
			t.Fatal("teacher cells must be open and keep literal codes", cell, style, err)
		}
	}
	for _, c := range []string{"I", "J", "K", "L"} {
		if visible, err := f.GetColVisible(sheet, c); err != nil || visible {
			t.Fatal(c, visible, err)
		}
	}
	for _, c := range []string{"B6", "D7"} {
		if formula, err := f.GetCellFormula(sheet, c); err != nil || formula != "" {
			t.Fatal(c, formula, err)
		}
	}
	if v, _ := f.GetCellValue(listSheet, "B5"); v != "=1+1" {
		t.Fatalf("saved topics belong in the list: %q", v)
	}
	if dv, err := f.GetDataValidations(sheet); err != nil || len(dv) != 5 {
		t.Fatal(dv, err)
	}
	fill(t, f, map[string]string{"D6": "Mol", "E6": "3.10", "F6": "L2 Menerapkan", "G6": "A & B < C", "H6": "Sukar"})
	// Teachers sort and filter the table; each row carries its own identity.
	a, err := f.GetRows(sheet)
	if err != nil {
		t.Fatal(err)
	}
	for i, row := range [][]string{a[6], a[5]} {
		cell, _ := excelize.CoordinatesToCellName(1, i+firstRow)
		if err = f.SetSheetRow(sheet, cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := Parse("KISI.XLSX", save(t, f))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Number != 6 || rows[0].ID != "002" || rows[0].Fingerprint != "sha-1" || rows[0].Material != "=1+1" || rows[0].Level != "L3 Menalar" ||
		!rows[0].Describes(strings.Repeat("Kelas XI  ", 40)) || rows[0].Problem != "" ||
		rows[1].ID != "001" || rows[1].TP != "3.10" || rows[1].Indicator != "A & B < C" || rows[1].Position != 1 || rows[1].Level != "L2 Menerapkan" || rows[1].Difficulty != "Sukar" || rows[1].Problem != "" {
		t.Fatalf("%+v", rows)
	}
	fill(t, f, map[string]string{"J6": ""})
	if rows, err = Parse("a.xlsx", save(t, f)); err != nil || len(rows) != 2 || rows[0].Problem == "" || rows[1].Problem != "" {
		t.Fatalf("a row without identity must be reported on its own: %+v %v", rows, err)
	}
}

func TestMergedCellsCoverEveryRow(t *testing.T) {
	f := sample(t)
	fill(t, f, map[string]string{"D6": "Kinetika", "D7": "", "F8": "L1 Memahami"})
	for _, m := range [][2]string{{"D6", "D8"}, {"F8", "F9"}} {
		if err := f.MergeCell(sheet, m[0], m[1]); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := Parse("m.xlsx", save(t, f))
	if err != nil || len(rows) != 4 || rows[0].Material != "Kinetika" || rows[1].Material != "Kinetika" || rows[2].Material != "Kinetika" ||
		rows[2].Level != "L1 Memahami" || rows[3].Level != "L1 Memahami" || rows[3].Material != "" {
		t.Fatalf("merge: %+v %v", rows, err)
	}
}

func TestFormulaNamesItsCell(t *testing.T) {
	f := sample(t)
	fill(t, f, map[string]string{"D6": "Mol"})
	if err := f.SetCellFormula(sheet, "E8", "=D6"); err != nil {
		t.Fatal(err)
	}
	rows, err := Parse("a.xlsx", save(t, f))
	if err != nil || len(rows) != 3 || rows[0].Problem != "" || !strings.Contains(rows[2].Problem, "E8") {
		t.Fatalf("%+v %v", rows, err)
	}
}

func TestOnlyTheTemplateIsAccepted(t *testing.T) {
	for _, data := range [][]byte{
		plain(t, []string{"No.", "Materi Pokok", "Tujuan Pembelajaran", "Indikator Soal", "No. Soal"}, []string{"1", "Ikatan", "Analisis", "I1", "1"}),
		plain(t, []string{"No. soal", "Materi"}, []string{"2", "Tema"}),
	} {
		if _, err := Parse("guru.xlsx", data); err != errTemplate {
			t.Fatalf("want template message, got %v", err)
		}
	}
	if _, err := Parse("kosong.xlsx", save(t, func() *excelize.File { f := sample(t); fill(t, f, map[string]string{"D7": "", "F7": ""}); return f }())); err == nil || err == errTemplate {
		t.Fatalf("an empty template needs its own message: %v", err)
	}
}

func TestLevel(t *testing.T) {
	for in, want := range map[string]string{"": "", "L2": "L2", " l3  menalar ": "L3", "Memahami": "L1", "C2 Memahami": "C2", "c4": "C4"} {
		if got, ok := Level(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	if _, ok := Level("C7"); ok {
		t.Error("unknown level accepted")
	}
}

func TestPreviewKeepsTheQuestion(t *testing.T) {
	text := strings.Repeat("Cerita panjang tentang percobaan. ", 12) + "Berapakah pH larutan itu?"
	short := Preview(text)
	if len([]rune(short)) > 190 || !strings.HasPrefix(short, "Cerita") || !strings.HasSuffix(short, "Berapakah pH larutan itu?") || !samePreview(short, text) {
		t.Fatal(short)
	}
	old := string([]rune(text)[:95]) + "…"
	if !samePreview(old, text) || samePreview("lain", text) {
		t.Fatal("excerpt of an older template")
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
}

func TestLongLabels(t *testing.T) {
	data, err := Template("XI", "pkg", []Item{{ID: "id", Position: 1, TP: strings.Repeat("Suhu dan konsentrasi. ", 15)}})
	if err != nil {
		t.Fatal(err)
	}
	if h, err := open(t, data).GetRowHeight(sheet, firstRow); err != nil || h < 130 {
		t.Fatal(h, err)
	}
}

func TestExcerptNeverHoldsTheWholeQuestion(t *testing.T) {
	long := "Perhatikan gambar berikut dengan saksama lalu tentukan nama proses yang ditunjukkan oleh anak panah nomor dua"
	for text, want := range map[string]string{
		"": "", "Fotosintesis": "Fotosi…", "Perubahan wujud gas menjadi cair disebut apa?": "Perubahan wujud gas …",
		long: "Perhatikan gambar berikut dengan saksama lalu tentukan nama …",
	} {
		if got := Excerpt(text, false); got != want {
			t.Errorf("%q: %q", text, got)
		}
	}
	if got := Excerpt(long, true); got != "Perhatikan gambar berikut dengan … anak panah nomor dua" {
		t.Error(got)
	}
	shown := excerpts([]Item{{Text: long}, {Text: long + " belas"}, {Text: "Sebutkan tiga contoh perubahan kimia"}})
	if shown[0] == shown[1] || shown[2] != "Sebutkan tiga …" {
		t.Error(shown)
	}
}

func TestRowFindsItsQuestion(t *testing.T) {
	text := "Perubahan wujud gas menjadi cair disebut apa?"
	row := Row{Text: Excerpt(text, false), Digest: Digest(text)}
	if !row.Describes("  Perubahan wujud gas  menjadi cair disebut apa? ") {
		t.Error("spacing must not matter")
	}
	if row.Describes("Perubahan wujud gas menjadi padat disebut apa?") {
		t.Error("an edited question with the same opening is another question")
	}
	row.Text = "Soal lain …"
	if row.Describes(text) {
		t.Error("cells moved between rows must be noticed")
	}
	if old := (Row{Text: Preview(text)}); !old.Describes(text) || old.Describes("Lain") {
		t.Error("templates from before must keep working")
	}
}

func TestEverySheetWarnsAndHidesQuestions(t *testing.T) {
	question := "Sebuah toko memberi potongan harga untuk sepatu olahraga anak"
	data, err := Template("Kimia XI", "pkg", []Item{{ID: "id", Position: 1, Text: question, Type: "Esai"}})
	if err != nil {
		t.Fatal(err)
	}
	f := open(t, data)
	for _, ws := range f.GetSheetList() {
		if v, _ := f.GetCellValue(ws, "A3"); v != Warning {
			t.Errorf("%s: %q", ws, v)
		}
		rows, err := f.GetRows(ws)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if strings.Contains(strings.Join(row, " "), "sepatu olahraga") {
				t.Errorf("%s holds the question: %v", ws, row)
			}
		}
	}
}
