package blueprint

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"io"
	"path"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

var errFormula = errors.New("Ubah rumus dan galat Excel menjadi nilai biasa sebelum mengunggah.")

// Scan the required XML parts in memory, never extract paths or open relation
// targets outside the zip. Keep the entire document bounded, including repeated
// references to shared strings and sparse sheet coordinates.
func scan(f *zip.File, visit func(*xml.Decoder, xml.StartElement) error) error {
	if f == nil {
		return errFormat
	}
	r, err := f.Open()
	if err != nil {
		return errFormat
	}
	defer r.Close()
	dec := xml.NewDecoder(r)
	for {
		token, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return errFormat
		}
		if start, ok := token.(xml.StartElement); ok {
			if err = visit(dec, start); err != nil {
				return err
			}
		}
	}
}

func attr(e xml.StartElement, name string) string {
	for _, a := range e.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// richText handles split runs in both Word cells and Excel shared/inline strings.
func richText(dec *xml.Decoder, root xml.StartElement, merge *string) (string, int, error) {
	var s strings.Builder
	span := 1
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", 0, errFormat
		}
		switch e := tok.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "t":
				var text string
				if dec.DecodeElement(&text, &e) != nil {
					return "", 0, errFormat
				}
				s.WriteString(text)
			case "p", "tab", "br":
				if s.Len() > 0 {
					s.WriteString(" ")
				}
			case "vMerge":
				if merge != nil {
					*merge = attr(e, "val")
					if *merge == "" {
						*merge = "continue"
					}
				}
			case "gridSpan":
				span, err = strconv.Atoi(attr(e, "val"))
				if err != nil || span <= 0 || span > maxColumns {
					return "", 0, errFormat
				}
			case "tbl", "fldSimple", "instrText":
				return "", 0, errFormat
			case "del", "rPh":
				if dec.Skip() != nil {
					return "", 0, errFormat
				}
			}
			if s.Len() > 4096 {
				return "", 0, errSize
			}
		case xml.EndElement:
			if e.Name == root.Name {
				return s.String(), span, nil
			}
		}
	}
}

func (d *document) word(f *zip.File) error {
	var t table
	var previous [maxColumns]string
	n := 0
	return scan(f, func(dec *xml.Decoder, e xml.StartElement) error {
		switch e.Name.Local {
		case "tbl":
			t = table{}
			previous = [maxColumns]string{}
		case "tr":
			n++
			var cells []string
			var merged [maxColumns]string
			for {
				tok, err := dec.Token()
				if err != nil {
					return errFormat
				}
				switch sub := tok.(type) {
				case xml.StartElement:
					if sub.Name.Local == "tc" {
						var merge string
						text, span, err := richText(dec, sub, &merge)
						if err != nil {
							return err
						}
						if len(cells)+span > maxColumns {
							return errSize
						}
						col := len(cells)
						if merge != "" && t.teachingColumn(col) {
							if merge == "continue" {
								if text != "" {
									return errHeaders
								}
								text = previous[col]
							}
							merged[col] = text
						}
						cells = append(cells, text)
						for i := 1; i < span; i++ {
							cells = append(cells, "")
						}
					}
				case xml.EndElement:
					if sub.Name == e.Name {
						previous = merged
						return d.add(&t, n, cells)
					}
				}
			}
		}
		return nil
	})
}

func (d *document) excel(parts map[string]*zip.File) error {
	rels := map[string]string{}
	if err := scan(parts["xl/_rels/workbook.xml.rels"], func(_ *xml.Decoder, e xml.StartElement) error {
		if e.Name.Local != "Relationship" || !strings.HasSuffix(attr(e, "Type"), "/worksheet") {
			return nil
		}
		target := strings.ToLower(attr(e, "Target"))
		if !strings.HasPrefix(target, "/") {
			target = path.Join("xl", target)
		}
		target = strings.TrimPrefix(target, "/")
		if attr(e, "TargetMode") == "External" || !strings.HasPrefix(target, "xl/worksheets/") {
			return errFormat
		}
		rels[attr(e, "Id")] = target
		return nil
	}); err != nil {
		return err
	}
	var ss []string
	if f := parts["xl/sharedstrings.xml"]; f != nil {
		if err := scan(f, func(dec *xml.Decoder, e xml.StartElement) error {
			if e.Name.Local != "si" {
				return nil
			}
			if len(ss) >= 100000 {
				return errSize
			}
			v, _, err := richText(dec, e, nil)
			ss = append(ss, v)
			return err
		}); err != nil {
			return err
		}
	}
	used := map[string]bool{}
	return scan(parts["xl/workbook.xml"], func(_ *xml.Decoder, e xml.StartElement) error {
		if e.Name.Local != "sheet" {
			return nil
		}
		switch strings.ToLower(strings.TrimSpace(attr(e, "name"))) {
		case "petunjuk", "contoh":
			return nil
		}
		target := rels[attr(e, "id")]
		if target == "" || used[target] {
			return errFormat
		}
		used[target] = true
		ranges, err := verticalMerges(parts[target])
		if err != nil {
			return err
		}
		var t table
		n := 0
		return scan(parts[target], func(dec *xml.Decoder, e xml.StartElement) error {
			if e.Name.Local != "row" {
				return nil
			}
			n++
			if v := attr(e, "r"); v != "" {
				i, err := strconv.Atoi(v)
				if err != nil || i < n || i > 1048576 {
					return errFormat
				}
				n = i
			}
			var cells []string
			for {
				tok, err := dec.Token()
				if err != nil {
					return errFormat
				}
				switch cell := tok.(type) {
				case xml.StartElement:
					if cell.Name.Local != "c" {
						continue
					}
					col := len(cells) + 1
					if r := attr(cell, "r"); r != "" {
						c, i, err := excelize.CellNameToCoordinates(r)
						if err != nil || i != n || c <= len(cells) {
							return errFormat
						}
						col = c
					}
					if col > maxColumns {
						return errSize
					}
					for len(cells) < col {
						cells = append(cells, "")
					}
					v, err := excelValue(dec, cell, ss)
					if err != nil {
						return err
					}
					cells[col-1] = v
				case xml.EndElement:
					if cell.Name == e.Name {
						for _, m := range ranges[n] {
							if !t.teachingColumn(m.col) {
								continue
							}
							for len(cells) <= m.col {
								cells = append(cells, "")
							}
							if n == m.first {
								m.text = cells[m.col]
							} else if cells[m.col] == "" {
								cells[m.col] = m.text
							} else {
								return errHeaders
							}
						}
						return d.add(&t, n, cells)
					}
				}
			}
		})
	})
}

func excelValue(dec *xml.Decoder, e xml.StartElement, ss []string) (string, error) {
	var value string
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", errFormat
		}
		switch sub := tok.(type) {
		case xml.StartElement:
			switch sub.Name.Local {
			case "f":
				return "", errFormula
			case "is":
				value, _, err = richText(dec, sub, nil)
				if err != nil {
					return "", err
				}
			case "v":
				if dec.DecodeElement(&value, &sub) != nil {
					return "", errFormat
				}
			}
		case xml.EndElement:
			if sub.Name == e.Name {
				switch attr(e, "t") {
				case "s":
					i, err := strconv.Atoi(value)
					if err != nil || i < 0 || i >= len(ss) {
						return "", errFormat
					}
					value = ss[i]
				case "e":
					return "", errFormula
				}
				return value, nil
			}
		}
	}
}

// Never infer a mapping by filling down blank cells. Only explicit vertical
// merges in an ordinary teacher table carry metadata, not numbers or IDs.
func (t *table) teachingColumn(col int) bool {
	if t.bound {
		return false
	}
	for _, key := range []string{"material", "tp", "indicator"} {
		if i, ok := t.columns[key]; ok && i == col {
			return true
		}
	}
	return false
}

type mergeRange struct {
	col, first int
	text       string
}

// Excel writes merge declarations after its rows. Index the bounded ranges
// before reading the cells so a labelled group works even with sparse rows.
func verticalMerges(f *zip.File) (map[int][]*mergeRange, error) {
	ranges := make(map[int][]*mergeRange)
	remaining := maxRows * maxColumns
	err := scan(f, func(_ *xml.Decoder, e xml.StartElement) error {
		if e.Name.Local != "mergeCell" {
			return nil
		}
		left, right, ok := strings.Cut(attr(e, "ref"), ":")
		if !ok {
			return errFormat
		}
		x, a, e1 := excelize.CellNameToCoordinates(left)
		y, b, e2 := excelize.CellNameToCoordinates(right)
		if e1 != nil || e2 != nil || b < a || y < x {
			return errFormat
		}
		if b == a || x != y {
			return nil
		}
		if b-a+1 > maxRows || b-a+1 > remaining {
			return errSize
		}
		remaining -= b - a + 1
		m := &mergeRange{col: x - 1, first: a}
		for n := a; n <= b; n++ {
			ranges[n] = append(ranges[n], m)
		}
		return nil
	})
	return ranges, err
}
