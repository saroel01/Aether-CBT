package blueprint

import (
	"archive/zip"
	"bytes"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/xuri/excelize/v2"
)

var errSize = errors.New("Kisi-kisi terlalu besar. Gunakan satu tabel berisi paling banyak 2.000 soal.")
var errFormat = errors.New("Berkas tidak dapat dibaca. Gunakan tabel Excel (.xlsx) tanpa makro.")
var errTemplate = errors.New("Berkas ini bukan lembar isian dari aplikasi, atau susunan kolomnya sudah berubah. Unduh lembar isian untuk soal ini, isi, lalu unggah kembali.")

const maxColumns = 64

// Parse reads the app's own template and nothing else. It does not evaluate formulas or
// fetch linked documents.
func Parse(filename string, data []byte) ([]Row, error) {
	if !strings.EqualFold(filepath.Ext(filename), ".xlsx") {
		return nil, errFormat
	}
	if len(data) > 5<<20 {
		return nil, errSize
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errFormat
	}
	if len(z.File) > 512 {
		return nil, errSize
	}
	budget := uint64(25 << 20)
	parts := make(map[string]*zip.File)
	for _, f := range z.File {
		if f.UncompressedSize64 > budget {
			return nil, errSize
		}
		budget -= f.UncompressedSize64
		key := strings.ToLower(f.Name)
		if parts[key] != nil || strings.Contains(key, "vbaproject") || strings.Contains(key, "/macrosheets/") {
			return nil, errFormat
		}
		parts[key] = f
	}
	var doc document
	if err := doc.excel(parts); err != nil {
		return nil, err
	}
	if !doc.found {
		return nil, errTemplate
	}
	if len(doc.rows) == 0 {
		return nil, errors.New("Lembar isian ini masih kosong. Isi materi, tujuan, level, atau indikator pada lembar Kisi-kisi.")
	}
	return doc.rows, nil
}

type document struct {
	rows         []Row
	found        bool
	lines, bytes int
}

type table struct{ columns map[string]int }

func label(s string) string {
	key := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
	switch key {
	case "nosoal":
		return "position"
	case "cuplikansoal", "pertanyaanotomatisdarisoal":
		return "text"
	case "grup":
		return "group"
	case "bentuksoal":
		return "type"
	case "materi":
		return "material"
	case "tujuanpembelajaran":
		return "tp"
	case "levelkognitif":
		return "level"
	case "indikator", "indikatorsoal":
		return "indicator"
	case "kesulitan":
		return "difficulty"
	case "idsoal":
		return "id"
	case "paketsoal":
		return "package"
	case "sidiksoal":
		return "digest"
	}
	return ""
}

// teacherColumns are the columns a teacher fills in.
var teacherColumns = []string{"material", "tp", "level", "indicator", "difficulty"}

// add reads one sheet row. formulas holds the columns whose value is not plain text.
func (d *document) add(t *table, n int, cells []string, formulas map[int]bool) error {
	d.lines++
	if d.lines > maxRows+1024 || len(cells) > maxColumns {
		return errSize
	}
	for _, s := range cells {
		d.bytes += len(s)
		if len(s) > 4*MaxText || d.bytes > 4<<20 {
			return errSize
		}
	}
	if t.columns == nil {
		columns := make(map[string]int)
		for i, s := range cells {
			k := label(s)
			if k == "" {
				continue
			}
			if _, ok := columns[k]; ok {
				return nil // not the header of a template
			}
			columns[k] = i
		}
		for _, k := range []string{"id", "package", "text", "type", "material", "tp", "indicator"} {
			if _, ok := columns[k]; !ok {
				return nil
			}
		}
		if d.found {
			return errors.New("Ada dua lembar kisi-kisi dalam berkas ini. Sisakan satu, lalu unggah lagi.")
		}
		t.columns = columns
		d.found = true
		return nil
	}
	get := func(k string) string {
		if i, ok := t.columns[k]; ok && i < len(cells) {
			return strings.TrimSpace(cells[i])
		}
		return ""
	}
	r := Row{Number: n, Text: get("text"), Group: get("group"), Type: get("type"), ID: get("id"), Fingerprint: get("package"), Digest: get("digest"),
		Material: get("material"), TP: get("tp"), Indicator: get("indicator"), Level: get("level"), Difficulty: get("difficulty")}
	r.Position, _ = strconv.Atoi(get("position"))
	for _, k := range teacherColumns {
		if i, ok := t.columns[k]; ok && formulas[i] && r.Problem == "" {
			cell, _ := excelize.CoordinatesToCellName(i+1, n)
			r.Problem = "Sel " + cell + " berisi rumus. Ganti dengan tulisan biasa."
		}
	}
	if r.Problem == "" && r.Material == "" && r.TP == "" && r.Indicator == "" && r.Level == "" && r.Difficulty == "" {
		return nil
	}
	if r.Problem == "" && (r.ID == "" || r.Fingerprint == "") {
		r.Problem = "Penanda soal di baris ini terhapus. Isi ulang baris ini di lembar isian baru."
	}
	if len(d.rows) >= maxRows {
		return errSize
	}
	d.rows = append(d.rows, r)
	return nil
}
