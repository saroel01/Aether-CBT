package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jung-kurt/gofpdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/irt"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// resultSheet is the result of one student, printed on one page.
type resultSheet struct {
	Number, Name, Class string
	Tryout              *studentTryout
}

func readSchoolProfile(ctx context.Context, tenant int) (schoolProfile, error) {
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return schoolProfile{}, err
	}
	defer tx.Rollback()
	return readSchool(tx, tenant, false)
}

// studentResultSheet is the sheet a student downloads.
func studentResultSheet(c *fiber.Ctx) error {
	id, _ := c.ParamsInt("id")
	tenant, student := c.Locals("tenant_id").(int), c.Locals("user_id").(int)
	ctx := c.UserContext()
	t, err := visibleTryout(ctx, tenant, student, id)
	if err != nil {
		return studentResultError(c, err)
	}
	sheet := resultSheet{Tryout: t}
	if err := db.DB.QueryRowContext(ctx, `SELECT p.no_id,COALESCE(p.nama_peserta,p.no_id),COALESCE(k.nama_kelas,'') FROM peserta p LEFT JOIN kelas k ON k.id=p.kelas_id WHERE p.id=? AND p.tenant_id=?`, student, tenant).
		Scan(&sheet.Number, &sheet.Name, &sheet.Class); err != nil {
		return studentResultError(c, err)
	}
	school, err := readSchoolProfile(ctx, tenant)
	if err != nil {
		return studentResultError(c, err)
	}
	return sendResultSheets(c, school, []resultSheet{sheet})
}

// tryoutResultSheets prints the sheets of everybody, or of one class, to hand out.
func tryoutResultSheets(c *fiber.Ctx) error {
	id, _ := c.ParamsInt("id")
	class := c.QueryInt("class_id")
	tenant, teacher := tryoutReader(c)
	ctx := c.UserContext()
	book, err := readTryoutBook(ctx, tenant, teacher, id)
	if err != nil {
		return tryoutError(c, err)
	}
	if book.Tryout.State != "over" {
		return utils.ErrorResponse(c, fiber.StatusConflict, "Tryout belum selesai. Tunggu sampai jadwal terakhirnya ditutup.")
	}
	sheets := []resultSheet{}
	for _, s := range book.Students {
		if class != 0 && s.ClassID != class {
			continue
		}
		t, err := readStudentTryout(ctx, tenant, s.ID, &book.Tryout, &book.Results)
		if err != nil {
			return tryoutError(c, err)
		}
		sheets = append(sheets, resultSheet{Number: s.Number, Name: s.Name, Class: s.Class, Tryout: t})
	}
	if len(sheets) == 0 {
		return utils.ErrorResponse(c, fiber.StatusNotFound, "Tidak ada siswa di kelas ini.")
	}
	slices.SortStableFunc(sheets, func(a, b resultSheet) int { // the order in which a class receives them
		if a.Class != b.Class {
			return compareLabels(a.Class, b.Class)
		}
		return compareLabels(a.Number, b.Number)
	})
	school, err := readSchoolProfile(ctx, tenant)
	if err != nil {
		return tryoutError(c, err)
	}
	return sendResultSheets(c, school, sheets)
}

func sendResultSheets(c *fiber.Ctx, school schoolProfile, sheets []resultSheet) error {
	raw, err := renderResultSheets(school, sheets, time.Now())
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Lembar hasil belum dapat dibuat.")
	}
	c.Set("Content-Type", "application/pdf")
	c.Set("Content-Disposition", "attachment; filename="+exportFilename("hasil_tryout", "pdf", false))
	return c.Send(raw)
}

func renderResultSheets(school schoolProfile, sheets []resultSheet, now time.Time) ([]byte, error) {
	// A name with a character the font lacks is still a name; the sheet must not fail on it.
	clean := func(s string) string {
		return strings.Map(func(r rune) rune {
			if r == ' ' || r == '\n' || schoolPrintable(string(r)) {
				return r
			}
			return '?'
		}, s)
	}
	p := examSheet{Fpdf: gofpdf.New("P", "mm", "A4", ""), title: "Hasil tryout"}
	p.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	p.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	p.SetMargins(sheetLeft, 12, sheetLeft)
	p.SetAutoPageBreak(false, 0)
	p.SetCreator("Aether CBT", true)
	p.SetTitle(p.title, true)
	p.SetCreationDate(now)
	p.d.School, p.d.Address, p.d.logo = clean(school.Name), clean(school.Address), school.Logo
	for _, s := range sheets {
		p.AddPage()
		p.y = 12
		p.d.Title = clean(s.Tryout.Name)
		if err := p.letterhead(); err != nil {
			return nil, err
		}
		p.result(s, clean, school.Timezone)
	}
	var buf bytes.Buffer
	if err := p.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (p *examSheet) result(s resultSheet, clean func(string) string, zone string) {
	t := s.Tryout
	line := func(name, value string) {
		p.muted()
		p.SetFont("Go", "", 9.5)
		p.Text(sheetLeft, p.y+4, name)
		p.Text(sheetLeft+27, p.y+4, ":")
		p.ink()
		p.SetFont("Go", "B", 9.5)
		for _, text := range p.SplitText(value, sheetWidth-30) {
			p.Text(sheetLeft+30, p.y+4, text)
			p.y += 5.2
		}
	}
	line("Nama", clean(s.Name))
	line("Nomor peserta", clean(s.Number))
	line("Kelas", clean(s.Class))
	if len(t.Parts) > 0 {
		line("Pelaksanaan", sheetDays(t.StartAt, t.Parts[len(t.Parts)-1].StartAt, zone))
	}
	p.y += 4

	partHead := "Mapel"
	if t.Sequential {
		partHead = "Bagian"
	}
	withIRT := false
	for _, part := range t.Parts {
		withIRT = withIRT || part.IRT != nil
	}
	heads := []string{partHead, "Nilai", "Benar", "Benar sebagian", "Salah", "Kosong", "Jumlah soal"}
	widths := []float64{66, 20, 18, 24, 18, 18, 18}
	if withIRT {
		heads = []string{partHead, "Nilai", "Skor IRT latihan", "Benar", "Benar sebagian", "Salah", "Kosong", "Jumlah soal"}
		widths = []float64{46, 20, 24, 17, 22, 17, 18, 18}
	}
	edges := []float64{sheetLeft}
	for _, w := range widths {
		edges = append(edges, edges[len(edges)-1]+w)
	}
	row := func(cells []string, bold, head bool) {
		style := ""
		if bold {
			style = "B"
		}
		p.SetFont("Go", style, 9)
		lines, height := make([][]string, len(cells)), 1
		for i, cell := range cells {
			lines[i] = p.SplitText(cell, widths[i]-3)
			height = max(height, len(lines[i]))
		}
		h := float64(height)*4.2 + 3.4
		if p.y+h > sheetBottom {
			p.AddPage()
			p.y = 14
			p.SetFont("Go", style, 9)
		}
		if head {
			p.SetFillColor(234, 238, 244)
			p.Rect(sheetLeft, p.y, sheetWidth, h, "F")
		}
		for i := range cells {
			top := p.y + (h-float64(len(lines[i]))*4.2)/2 + 3.2
			for n, text := range lines[i] {
				if i == 0 {
					p.Text(edges[i]+2, top+float64(n)*4.2, text)
				} else {
					p.center(edges[i]+widths[i]/2, top+float64(n)*4.2, text)
				}
			}
		}
		p.borderLight()
		p.Rect(sheetLeft, p.y, sheetWidth, h, "D")
		for _, x := range edges[1 : len(edges)-1] {
			p.Line(x, p.y, x, p.y+h)
		}
		p.y += h
	}
	p.ink()
	row(heads, true, true)
	pending := false
	irtText := func(score *int) string {
		if score == nil {
			return "–"
		}
		return strconv.Itoa(*score)
	}
	for _, part := range t.Parts {
		cells := []string{clean(part.Subject), "Tidak ikut"}
		if part.Taken {
			switch {
			case part.Score != nil:
				cells[1] = scoreText(*part.Score)
			case part.Provisional != nil:
				cells[1], pending = scoreText(*part.Provisional)+"*", true
			default:
				cells[1] = "–"
			}
		}
		if withIRT {
			cells = append(cells, irtText(part.IRT))
		}
		for _, n := range []int{part.Right, part.Partial, part.Wrong, part.Empty, part.Questions} {
			if part.Taken {
				cells = append(cells, strconv.Itoa(n))
			} else {
				cells = append(cells, "–")
			}
		}
		row(cells, false, false)
	}
	if t.Average != nil && len(t.Parts) > 1 {
		cells := []string{"Rata-rata", scoreText(*t.Average)}
		if withIRT {
			cells = append(cells, irtText(t.IRT))
		}
		for len(cells) < len(heads) {
			cells = append(cells, "")
		}
		row(cells, true, false)
	}
	p.y += 4

	hard, guessable := false, 0
	for _, part := range t.Parts {
		hard = hard || part.Hard != nil
		guessable += part.Guessable
	}
	if hard {
		p.heading("Jawaban benar menurut tingkat kesulitan")
		heads = []string{partHead, "Soal mudah", "Soal sedang", "Soal sukar"}
		widths = []float64{65, 39, 39, 39}
		edges = []float64{sheetLeft}
		for _, w := range widths {
			edges = append(edges, edges[len(edges)-1]+w)
		}
		row(heads, true, true)
		count := func(d *difficultyCount) string {
			if d == nil || d.Of == 0 {
				return "–"
			}
			return fmt.Sprintf("%d dari %d", d.Right, d.Of)
		}
		for _, part := range t.Parts {
			if part.Taken {
				row([]string{clean(part.Subject), count(part.Easy), count(part.Medium), count(part.Hard)}, false, false)
			}
		}
		p.y += 4
	}

	notes := []string{}
	if pending {
		notes = append(notes, "* Nilai sementara. Esai belum selesai dikoreksi.")
	}
	if withIRT {
		notes = append(notes,
			fmt.Sprintf("Skor IRT latihan berada di antara %d dan %d. Rata-rata peserta tryout ini %d.", irt.Lowest, irt.Highest, irt.Mean),
			"Skor ini melihat soal mana yang benar, bukan hanya berapa yang benar, sehingga urutannya bisa berbeda dari nilai. Soal yang benar sebagian belum dihitung benar.",
			"Skor ini untuk mengenal cara penilaian IRT, bukan perkiraan nilai TKA atau UTBK.")
	}
	if hard {
		notes = append(notes, "Rata-rata nilai peserta di atas 70% pada soal mudah, dan paling tinggi 30% pada soal sukar.")
		if guessable > 0 {
			notes = append(notes, fmt.Sprintf("%d soal tidak dikelompokkan karena mudah ditebak, misalnya benar atau salah.", guessable))
		}
	}
	p.muted()
	p.SetFont("Go", "", 8.6)
	for _, note := range notes {
		for _, text := range p.SplitText(note, sheetWidth) {
			p.Text(sheetLeft, p.y+3.6, text)
			p.y += 4.3
		}
		p.y += 1
	}
	p.ink()
}

func sheetDays(first, last time.Time, zone string) string {
	loc, _, _ := schoolLocation(zone)
	from, to := schoolDate(first.In(loc)), schoolDate(last.In(loc))
	if from == to {
		return from
	}
	return from + " sampai " + to
}
