package blueprint

import (
	"archive/zip"
	"bytes"
	"errors"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var errSize = errors.New("Kisi-kisi terlalu besar. Gunakan satu tabel berisi paling banyak 2.000 soal.")
var errFormat = errors.New("Berkas tidak dapat dibaca. Gunakan tabel .xlsx atau .docx tanpa makro.")
var errHeaders = errors.New("Kolom kisi-kisi tidak jelas. Gunakan satu baris judul dengan nama kolom yang berbeda.")

const maxColumns = 64

// Parse extracts data only. In particular it does not evaluate formulas, fetch
// linked documents, or treat an ordinal column ("No.") as a question number.
func Parse(filename string, data []byte) ([]Row, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	if ext != ".xlsx" && ext != ".docx" {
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
	if ext == ".xlsx" {
		err = doc.excel(parts)
	} else {
		err = doc.word(parts["word/document.xml"])
	}
	if err != nil {
		return nil, err
	}
	if !doc.found {
		return nil, errors.New("Tabel kisi-kisi tidak ditemukan. Sertakan kolom Materi, Tujuan pembelajaran atau Indikator.")
	}
	if len(doc.rows) == 0 {
		return nil, errors.New("Isi Materi, Tujuan pembelajaran atau Indikator pada setidaknya satu baris.")
	}
	return doc.rows, nil
}

type document struct {
	rows                []Row
	found               bool
	lines, bytes, links int
}

type table struct {
	columns map[string]int
	bound   bool
}

func label(s string) string {
	key := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
	switch key {
	case "no", "nomor", "nourut", "nomorurut":
		return "ordinal"
	case "nosoal", "nomorsoal", "nobutir", "nomorbutir", "nobutirsoal", "nomorbutirsoal", "nomorsoalbank", "nomordibank", "nomorsoaldibank", "nomorbank", "nobank", "nosoaldibank", "questionnumber":
		return "position"
	case "cuplikansoal", "tekssoal", "pertanyaan", "butirsoal", "rumusansoal", "soal", "question":
		return "text"
	case "grup", "grupsoal", "kelompok", "kelompoksoal", "group":
		return "group"
	case "bentuksoal", "jenissoal", "tipesoal", "bentuk", "tipe", "jenis":
		return "type"
	case "materi", "materipokok", "materisoal", "materiajar", "materipembelajaran", "lingkupmateri", "materitopik", "topik", "pokokbahasan", "bab":
		return "material"
	case "tp", "tujuanpembelajaran", "tujuanpembelajarantp", "tptujuanpembelajaran", "kodetp":
		return "tp"
	case "indikator", "indikatorsoal", "indikatorbutirsoal", "indikatorpencapaian", "indikatorpencapaiankompetensi", "ipk", "indikatorpertanyaan":
		return "indicator"
	case "idsoal":
		return "id"
	case "paketsoal":
		return "package"
	}
	return ""
}

func (d *document) add(t *table, n int, cells []string) error {
	d.lines++
	if d.lines > maxRows+256 || len(cells) > maxColumns {
		return errSize
	}
	for _, s := range cells {
		d.bytes += len(s)
		if len(s) > 4096 || d.bytes > 4<<20 {
			return errSize
		}
	}
	if t.columns == nil {
		if len(cells) > 0 && strings.TrimSpace(cells[0]) == title {
			t.bound = true
		}
		columns := make(map[string]int)
		duplicate, hasLabel := false, false
		for i, s := range cells {
			k := label(s)
			if k == "" {
				continue
			}
			if _, ok := columns[k]; ok {
				duplicate = true
			}
			columns[k] = i
			if k == "material" || k == "tp" || k == "indicator" {
				hasLabel = true
			}
		}
		if !hasLabel || len(columns) < 2 {
			return nil
		}
		if d.found {
			return errors.New("Ada beberapa tabel kisi-kisi. Unggah satu tabel per berkas.")
		}
		_, id := columns["id"]
		_, pkg := columns["package"]
		if duplicate || id != pkg || t.bound && !id {
			return errHeaders
		}
		t.bound = id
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
	r := Row{Number: n, Text: get("text"), Group: get("group"), Type: get("type"), ID: get("id"), Fingerprint: get("package"), Material: get("material"), TP: get("tp"), Indicator: get("indicator")}
	if r.Material == "" && r.TP == "" && r.Indicator == "" {
		return nil
	}
	if t.bound && (r.Fingerprint == "" || r.ID == "" || get("position") == "") {
		r.Problem = "Identitas atau nomor soal pada templat tidak lengkap."
	} else if s := get("position"); s != "" {
		r.Positions = positions(s)
		if len(r.Positions) == 0 || t.bound && len(r.Positions) != 1 {
			r.Problem = "Nomor soal tidak jelas atau berulang."
		}
	}
	d.links += len(r.Positions)
	if d.links > maxRows*2 || len(d.rows) >= maxRows {
		return errSize
	}
	d.rows = append(d.rows, r)
	return nil
}

var rangeSep = regexp.MustCompile("(?i)\\s*(?:[-–—−]|s[.]?d[.]?|sampai(?: dengan)?)\\s*")
var listSep = regexp.MustCompile("(?i)\\s*(?:[,;\\n]|\\bdan\\b)\\s*")

func positions(text string) []int {
	var out []int
	seen := map[int]bool{}
	for _, part := range listSep.Split(text, -1) {
		bounds := rangeSep.Split(part, -1)
		if len(bounds) > 2 {
			return nil
		}
		a, e1 := strconv.Atoi(bounds[0])
		b, e2 := strconv.Atoi(bounds[len(bounds)-1])
		if e1 != nil || e2 != nil || a <= 0 || b < a || b > maxRows || strings.Contains(part, "+") {
			return nil
		}
		for i := a; i <= b; i++ {
			if seen[i] {
				return nil
			}
			seen[i] = true
			out = append(out, i)
		}
	}
	return out
}
