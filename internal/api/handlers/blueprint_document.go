package handlers

import (
	"bytes"
	"database/sql"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/gofiber/fiber/v2"
	"github.com/jung-kurt/gofpdf"
	"github.com/saroel01/aether-cbt/internal/blueprint"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
)

// blueprintFileName keeps names usable on every operating system.
func blueprintFileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return ' '
		}
		return r
	}, name)
	name = strings.Join(strings.Fields(name), " ")
	if runes := []rune(name); len(runes) > 120 {
		name = strings.TrimSpace(string(runes[:120]))
	}
	return name
}

// attachNamed offers a download under a readable name with spaces and Indonesian letters.
func attachNamed(c *fiber.Ctx, name, ext string) {
	name = blueprintFileName(name) + ext
	ascii := strings.Map(func(r rune) rune {
		if r > unicode.MaxASCII {
			return '_'
		}
		return r
	}, name)
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, ascii, url.PathEscape(name)))
}

type blueprintHeading struct{ school, subject, classes, term string }

// blueprintRowPrint is all the printed kisi-kisi knows about a question. It has no field
// for the wording, so that the document can be handed to students.
type blueprintRowPrint struct {
	number              int
	kind                string
	material, tp, level string
	indicator           string
	difficulty          string
}

// documentBlueprint makes the kisi-kisi for the archive, for printing and for students.
func documentBlueprint(c *fiber.Ctx) error {
	d := c.Locals("question_blueprint").(*blueprintDocument)
	var h blueprintHeading
	var year string
	var semester int
	err := db.DB.QueryRowContext(c.UserContext(), `SELECT t.name,COALESCE(m.nama_mapel,''),COALESCE(tp.academic_year,''),COALESCE(tp.semester,0),
 COALESCE((SELECT group_concat(nama_kelas,', ') FROM (SELECT k.nama_kelas FROM teaching_package_class pc JOIN kelas k ON k.id=pc.class_id WHERE pc.package_id=tp.package_id ORDER BY k.nama_kelas)),'')
 FROM tenants t LEFT JOIN teaching_package tp ON tp.tenant_id=t.id AND tp.package_id=? LEFT JOIN mapel m ON m.id=tp.subject_id
 WHERE t.id=?`, d.packageID, d.tenantID).Scan(&h.school, &h.subject, &year, &semester, &h.classes)
	if err != nil && err != sql.ErrNoRows {
		return utils.ErrorResponse(c, 500, "Kisi-kisi belum bisa dibuat.")
	}
	if strings.EqualFold(strings.TrimSpace(h.school), "Default School") {
		h.school = ""
	}
	if semester > 0 {
		h.term = year
		if name := map[int]string{1: "Ganjil", 2: "Genap"}[semester]; name != "" {
			h.term = name + ", " + year
		}
	}
	rows := make([]blueprintRowPrint, len(d.Questions))
	for i, q := range d.Questions {
		rows[i] = blueprintRowPrint{q.Position, blueprintType(q.Type), q.Material, q.TP, blueprint.LevelLabel(q.Level), q.Indicator, blueprint.DifficultyLabel(q.Difficulty)}
	}
	data, err := renderBlueprint(d.name, h, rows)
	if err != nil {
		return utils.ErrorResponse(c, 500, "Kisi-kisi belum bisa dibuat.")
	}
	attachNamed(c, "Kisi-kisi "+d.name, ".pdf")
	c.Set("Content-Type", "application/pdf")
	return c.Send(data)
}

// printable replaces characters the embedded font cannot draw instead of dropping them.
func printable(text string) string {
	var b sfnt.Buffer
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if schoolFontErr == nil {
			if i, err := schoolFont.GlyphIndex(&b, r); err == nil && i != 0 && r <= 0xFFFF {
				return r
			}
		}
		return '□'
	}, text)), " ")
}

func renderBlueprint(name string, h blueprintHeading, rows []blueprintRowPrint) ([]byte, error) {
	const (
		left, right = 11.0, 286.0
		pageTop     = 19.0 // below the heading of a later page
		bottom      = 193.0
		line        = 4.0
		pad         = 1.8
	)
	columns := []struct {
		title string
		width float64
	}{{"No.", 11}, {"Materi", 45}, {"Tujuan pembelajaran", 71}, {"Indikator soal", 88}, {"Level kognitif", 29}, {"Bentuk soal", 31}}
	rated := slices.ContainsFunc(rows, func(r blueprintRowPrint) bool { return r.difficulty != "" })
	if rated {
		columns[2].width, columns[3].width = 62, 77
		columns = append(columns, struct {
			title string
			width float64
		}{"Kesulitan", 20})
	}

	pdf := gofpdf.New("L", "mm", "A4", "")
	pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdf.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	pdf.SetCreator("Aether CBT", true)
	pdf.SetTitle(printable("Kisi-kisi "+name), true)
	pdf.SetMargins(left, 11, left)
	pdf.SetAutoPageBreak(false, 0)
	pdf.AliasNbPages("{total}")
	pdf.SetFooterFunc(func() {
		pdf.SetFont("Go", "", 7.8)
		pdf.SetTextColor(78, 88, 100)
		pdf.SetXY(left, 199)
		pdf.CellFormat(right-left, 4, fmt.Sprintf("Halaman %d dari {total}", pdf.PageNo()), "", 0, "R", false, 0, "")
	})
	header := func() {
		pdf.SetFont("Go", "B", 8.6)
		pdf.SetTextColor(255, 255, 255)
		pdf.SetFillColor(38, 66, 127)
		pdf.SetX(left)
		for i, c := range columns {
			align := "L"
			if i == 0 {
				align = "C"
			}
			pdf.CellFormat(c.width, 8, c.title, "", 0, align, true, 0, "")
		}
		pdf.Ln(8)
		pdf.SetFont("Go", "", 8.6)
		pdf.SetTextColor(24, 34, 46)
	}

	pdf.AddPage()
	pdf.SetTextColor(24, 34, 46)
	if h.school != "" {
		pdf.SetFont("Go", "B", 12.5)
		pdf.MultiCell(right-left, 5.6, strings.ToUpper(printable(h.school)), "", "C", false)
	}
	pdf.SetFont("Go", "B", 11.5)
	pdf.CellFormat(right-left, 6.5, "KISI-KISI SOAL", "", 1, "C", false, 0, "")
	pdf.SetDrawColor(55, 65, 81)
	pdf.SetLineWidth(0.4)
	pdf.Line(left, pdf.GetY()+1.2, right, pdf.GetY()+1.2)
	pdf.Ln(4)
	for _, info := range [][2]string{{"Ujian", name}, {"Mata pelajaran", h.subject}, {"Kelas", h.classes}, {"Semester", h.term}, {"Jumlah soal", fmt.Sprint(len(rows))}} {
		if info[1] == "" {
			continue
		}
		pdf.SetFont("Go", "", 9)
		pdf.CellFormat(30, 4.8, info[0], "", 0, "L", false, 0, "")
		pdf.SetFont("Go", "B", 9)
		pdf.MultiCell(right-left-30, 4.8, printable(info[1]), "", "L", false)
	}
	pdf.Ln(3)
	header()
	pdf.SetDrawColor(168, 178, 189)
	pdf.SetLineWidth(0.18)
	draw := func(texts [][]string, height float64) {
		x, y := left, pdf.GetY()
		for i, lines := range texts {
			pdf.Rect(x, y, columns[i].width, height, "D")
			for j, text := range lines {
				at := x + pad
				if i == 0 {
					at = x + (columns[i].width-pdf.GetStringWidth(text))/2
				}
				pdf.Text(at, y+pad+3.1+float64(j)*line, text)
			}
			x += columns[i].width
		}
		pdf.SetXY(left, y+height)
	}
	for _, row := range rows {
		cells := []string{fmt.Sprint(row.number), row.material, row.tp, row.indicator, row.level, row.kind}
		if rated {
			cells = append(cells, row.difficulty)
		}
		texts := make([][]string, len(cells))
		height := 8.0
		for i, text := range cells {
			if text = printable(text); text == "" {
				text = "–"
			}
			texts[i] = pdf.SplitText(text, columns[i].width-2*pad)
			height = math.Max(height, float64(len(texts[i]))*line+2*pad)
		}
		next := func() {
			pdf.AddPage()
			header()
			pdf.SetDrawColor(168, 178, 189)
			pdf.SetLineWidth(0.18)
		}
		// Only a row that is taller than a whole page goes on over the next one.
		for height > bottom-pageTop {
			fit := int((bottom - pdf.GetY() - 2*pad) / line)
			if fit < 4 {
				next()
				continue
			}
			part := make([][]string, len(texts))
			rest := 0
			for i, lines := range texts {
				n := min(fit, len(lines))
				part[i], texts[i] = lines[:n], lines[n:]
				rest = max(rest, len(texts[i]))
			}
			draw(part, float64(fit)*line+2*pad)
			height = math.Max(8, float64(rest)*line+2*pad)
		}
		if pdf.GetY()+height > bottom {
			next()
		}
		draw(texts, height)
	}
	var out bytes.Buffer
	err := pdf.Output(&out)
	return out.Bytes(), err
}
