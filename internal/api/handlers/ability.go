package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jung-kurt/gofpdf"
	"github.com/xuri/excelize/v2"

	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/soal"
	"github.com/saroel01/aether-cbt/internal/submission"
)

// abilityView is the outcome of a test of ability in words for teachers. Screens, files and
// prints all take it from here, so that they never say different things.
type abilityView struct {
	Title  string         `json:"title"`
	Known  bool           `json:"known"`
	Lines  []string       `json:"lines"`
	Second string         `json:"second,omitempty"` // the level of the questions given in Part 2
	Levels []abilityLevel `json:"levels"`           // easiest first, also those not tested
	Topics []abilityLevel `json:"topics,omitempty"`
	Hint   string         `json:"hint,omitempty"` // how far the topics can be trusted
}

type abilityLevel struct {
	Name  string `json:"name"`
	Right int    `json:"right"`
	Of    int    `json:"of"`
	Here  bool   `json:"here,omitempty"` // the level the student reached
	Note  string `json:"note,omitempty"`
}

func (l abilityLevel) text() string {
	if l.Of == 0 {
		return "belum diuji"
	}
	return fmt.Sprintf("%d dari %d benar", l.Right, l.Of)
}

// unreadAbility stands for a result that cannot be worked out. It must never look like a score.
var unreadAbility = &abilityView{Title: "Hasil tidak bisa dibaca", Lines: []string{}, Levels: []abilityLevel{}}

func viewAbility(plan *quiz.AbilityPlan, r *quiz.AbilityResult, how *soal.DetailAbility) *abilityView {
	name := func(i int) string {
		if i < 0 || i >= len(plan.Levels) {
			return "—"
		}
		return plan.Levels[i]
	}
	v := &abilityView{Known: r.Known, Lines: []string{}, Levels: []abilityLevel{}}
	say := func(format string, a ...any) { v.Lines = append(v.Lines, fmt.Sprintf(format, a...)) }
	there := []int{}
	for _, at := range plan.Of {
		if !slices.Contains(there, at) {
			there = append(there, at)
		}
	}
	slices.Sort(there)
	if how.Route > 0 && how.Route <= len(plan.Sets) {
		v.Second = name(plan.Sets[how.Route-1])
	}
	switch {
	case !r.Known:
		v.Title = "Tingkat belum bisa ditentukan"
		switch {
		case how.Expired && how.Staged && how.Route == 0:
			say("Tes berakhir di Bagian 1, jadi Bagian 2 belum dikerjakan.")
		case how.Expired:
			say("Tes berakhir sebelum cukup banyak soal dikerjakan.")
		default:
			say("Soal yang bisa dinilai masih terlalu sedikit.")
		}
	case r.Able < 0:
		v.Title = "Masih berlatih di tingkat " + name(max(0, r.Next))
	default:
		v.Title = "Mampu sampai tingkat " + name(r.Able)
	}
	if r.Known {
		switch {
		case r.Next >= 0 && r.Edge == "some":
			say("Di tingkat %s sudah sebagian yang benar, tetapi belum mantap.", name(r.Next))
		case r.Next >= 0 && r.Edge == "late":
			say("Tingkat %s belum bisa dipastikan, karena tes berakhir lebih dulu.", name(r.Next))
		case r.Next >= 0 && r.Edge == "none":
			say("Soal tingkat %s masih sulit bagi siswa ini.", name(r.Next))
		case r.Next >= 0:
			say("Soal tingkat %s masih terlalu sedikit untuk dipastikan.", name(r.Next))
		case len(there) > 0 && r.Able == there[len(there)-1]:
			say("Ini tingkat tertinggi dalam tes ini.")
		}
		if r.Uneven {
			say("Ada tingkat di bawahnya yang belum mantap.")
		}
	}
	if r.Blank > 0 {
		say("%d soal dikosongkan.", r.Blank)
	}
	for _, at := range there {
		l := abilityLevel{Name: name(at), Here: r.Known && at == r.Able}
		for _, got := range r.Levels {
			if got.Level == at {
				l.Right, l.Of = got.Right, got.Of
			}
		}
		v.Levels = append(v.Levels, l)
	}
	for _, t := range r.Topics {
		l := abilityLevel{Name: t.Name, Right: t.Right, Of: t.Of}
		switch {
		case t.Lean > 0:
			l.Note = "Lebih kuat"
		case t.Lean < 0:
			l.Note = "Perlu latihan"
		case len(r.Topics) > 1:
			l.Note = "Sama dengan materi lain"
		}
		v.Topics = append(v.Topics, l)
	}
	if len(v.Topics) > 0 {
		v.Hint = "Ini petunjuk awal, karena soal tiap materi sedikit."
		if r.Thin > 0 {
			v.Hint += fmt.Sprintf(" %d materi tidak ditampilkan karena soalnya kurang dari %d.", r.Thin, quiz.TopicLeast)
		}
	}
	return v
}

type abilityQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// readAbilities returns the outcome of every result in ids that comes from a test of ability,
// and nothing for the others. Call it when no other rows are open on q.
func readAbilities(ctx context.Context, q abilityQuerier, ids []int) (map[int]*abilityView, error) {
	out := map[int]*abilityView{}
	if len(ids) == 0 {
		return out, nil
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	type result struct {
		id, pkg int
		how     *soal.DetailAbility
		marks   []quiz.Mark
	}
	list, at := []*result{}, map[int]*result{}
	rows, err := q.QueryContext(ctx, `SELECT ht.id,jp.id,COALESCE(ht.detail_xml,'') FROM json_each(?) x JOIN hasil_tes ht ON ht.id=x.value
 LEFT JOIN exam_session js ON js.id=ht.exam_session_id LEFT JOIN exam je ON je.id=js.exam_id
 JOIN soal_package jp ON jp.id=COALESCE(ht.analysis_package_id,je.soal_package_id) WHERE `+abilityPackage("jp"), string(raw))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		r := &result{}
		var detail string
		if err := rows.Scan(&r.id, &r.pkg, &detail); err != nil {
			return nil, err
		}
		r.how = soal.ReadAbility(detail)
		list, at[r.id] = append(list, r), r
	}
	if err := rows.Err(); err != nil || len(list) == 0 {
		return out, err
	}
	rows.Close()
	mine := make([]int, len(list))
	for i, r := range list {
		mine[i] = r.id
	}
	if raw, err = json.Marshal(mine); err != nil {
		return nil, err
	}
	marks, err := q.QueryContext(ctx, `SELECT hasil_tes_id,question_id,COALESCE(status,''),COALESCE(answer_state,'') FROM hasil_tes_detail
 WHERE hasil_tes_id IN (SELECT value FROM json_each(?)) ORDER BY hasil_tes_id,id`, string(raw))
	if err != nil {
		return nil, err
	}
	defer marks.Close()
	for marks.Next() {
		var id int
		var question, status, state string
		if err := marks.Scan(&id, &question, &status, &state); err != nil {
			return nil, err
		}
		at[id].marks = append(at[id].marks, submission.AbilityMark(question, status, state))
	}
	if err := marks.Err(); err != nil {
		return nil, err
	}
	marks.Close()
	keys := map[int]*ispring.AnswerKey{}
	for _, r := range list {
		key, known := keys[r.pkg]
		if !known {
			// An unreadable key leaves the result unread; it must not hide the whole list.
			if key, err = storedKey(ctx, q, r.pkg); err != nil {
				key = &ispring.AnswerKey{}
			}
			keys[r.pkg] = key
		}
		out[r.id] = unreadAbility
		if res := key.Outcome(r.marks, r.how); res != nil {
			out[r.id] = viewAbility(key.Ability, res, r.how)
		}
	}
	return out, ctx.Err()
}

// summary is the outcome in one cell.
func (v *abilityView) summary() string { return strings.Join(v.Lines, " ") }

// exportQuizAbilities is the Excel file of a quiz that is a test of ability.
func exportQuizAbilities(c *fiber.Ctx, book *quizBook) error {
	f := excelize.NewFile()
	defer f.Close()
	const sheet = "Hasil tes kemampuan"
	names := []string{}
	for _, s := range book.scores {
		if s.Ability == nil {
			continue
		}
		for _, l := range s.Ability.Levels {
			if !slices.Contains(names, l.Name) {
				names = append(names, l.Name)
			}
		}
	}
	head := []any{"NOMOR", "NAMA SISWA", "KELAS", "HASIL", "KETERANGAN"}
	widths := []float64{16, 30, 14, 36, 60}
	for _, name := range names {
		head, widths = append(head, "TINGKAT "+SanitizeFormulaField(name)), append(widths, 20)
	}
	rows := [][]any{{SanitizeFormulaField(book.root.Name)}, {SanitizeFormulaField(book.root.Subject)}, {}, head}
	for i := range book.scores {
		s := &book.scores[i]
		row := []any{SanitizeFormulaField(s.Number), SanitizeFormulaField(s.Name), SanitizeFormulaField(s.Class), "", SanitizeFormulaField(s.note())}
		for range names {
			row = append(row, "")
		}
		if s.Ability != nil {
			row[3] = SanitizeFormulaField(s.Ability.Title)
			for _, l := range s.Ability.Levels {
				row[5+slices.Index(names, l.Name)] = l.text()
			}
		}
		rows = append(rows, row)
	}
	err := f.SetSheetName("Sheet1", sheet)
	for i := range rows {
		err = errors.Join(err, f.SetSheetRow(sheet, fmt.Sprintf("A%d", i+1), &rows[i]))
	}
	for i, width := range widths {
		name, _ := excelize.ColumnNumberToName(i + 1)
		err = errors.Join(err, f.SetColWidth(sheet, name, name, width))
	}
	bold, e1 := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 13}})
	top, e2 := f.NewStyle(&excelize.Style{
		Fill: excelize.Fill{Type: "pattern", Color: []string{"0B5D6B"}, Pattern: 1}, Font: &excelize.Font{Bold: true, Color: "FFFFFF"},
	})
	last, _ := excelize.CoordinatesToCellName(len(head), 4)
	var buf bytes.Buffer
	err = errors.Join(err, e1, e2, f.SetCellStyle(sheet, "A1", "A1", bold), f.SetCellStyle(sheet, "A4", last, top),
		f.SetPanes(sheet, &excelize.Panes{Freeze: true, XSplit: 2, YSplit: 4, TopLeftCell: "C5", ActivePane: "bottomRight"}), f.Write(&buf))
	if err != nil {
		return quizError(c, err)
	}
	c.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Set("Content-Disposition", "attachment; filename="+exportFilename("hasil_tes_kemampuan", "xlsx", false))
	return c.Send(buf.Bytes())
}

// exportQuizSheets prints the results of a quiz that is a test of ability, makeups included, for
// one student or for all.
func exportQuizSheets(c *fiber.Ctx) error {
	quiz := c.Locals("quiz").(quizItem)
	book, err := readQuizBook(c, quiz.RootID)
	if err != nil {
		return quizError(c, err)
	}
	ids, student := []int{}, c.QueryInt("student", 0)
	for _, s := range book.scores {
		if s.Ability != nil && (student == 0 || s.ID == student) {
			ids = append(ids, s.resultID)
		}
	}
	if len(ids) == 0 {
		return quizError(c, quizRefuse("Belum ada hasil tes kemampuan yang bisa dicetak."))
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return quizError(c, err)
	}
	tenant, _, _ := teachingActor(c)
	rows, err := db.DB.QueryContext(c.UserContext(), recapQuery+` AND ht.id IN (SELECT value FROM json_each(?)) ORDER BY k.nama_kelas,p.no_id`, tenant, string(raw))
	if err != nil {
		return quizError(c, err)
	}
	defer rows.Close()
	records := []recapRow{}
	for rows.Next() {
		var r recapRow
		if err := r.scan(rows); err != nil {
			return quizError(c, err)
		}
		records = append(records, r)
	}
	if err := rows.Err(); err != nil {
		return quizError(c, err)
	}
	rows.Close()
	if err := fillAbilities(c.UserContext(), records); err != nil {
		return quizError(c, err)
	}
	if !onlyAbility(records) {
		return quizError(c, quizRefuse("Hasil berubah. Muat ulang halaman ini."))
	}
	var school string
	_ = db.DB.QueryRow("SELECT name FROM tenants WHERE id=?", tenant).Scan(&school)
	sheets, err := abilitySheets(records, school, printedAt(tenant))
	if err != nil {
		return quizError(c, err)
	}
	c.Set("Content-Type", "application/pdf")
	c.Set("Content-Disposition", "attachment; filename="+exportFilename("lembar_hasil_tes_kemampuan", "pdf", false))
	return c.Send(sheets)
}

// short lists the right answers of every level in one cell.
func (v *abilityView) short() string {
	out := []string{}
	for _, l := range v.Levels {
		if l.Of > 0 {
			out = append(out, fmt.Sprintf("%s %d/%d", l.Name, l.Right, l.Of))
		}
	}
	return strings.Join(out, ", ")
}

// abilityColumns are the columns of a list of ability results: no score, no passing grade. The
// levels are those of the tests in the list.
func abilityColumns(records []recapRow) []recapColumn {
	keep := []string{"NO_ID", "NAMA PESERTA", "KELAS", "RUANG", "NAMA UJIAN", "GELOMBANG", "MATA PELAJARAN"}
	out := []recapColumn{}
	for _, c := range recapColumns {
		if slices.Contains(keep, c.title) {
			out = append(out, c)
		}
	}
	out = append(out, recapColumn{title: "HASIL", width: 34, typed: true, text: func(r *recapRow) string { return r.scoreCell() }},
		recapColumn{title: "KETERANGAN", width: 60, typed: true, text: func(r *recapRow) string {
			if r.ability == nil {
				return ""
			}
			return r.ability.summary()
		}})
	names := []string{}
	for i := range records {
		if records[i].ability == nil {
			continue
		}
		for _, l := range records[i].ability.Levels {
			if !slices.Contains(names, l.Name) {
				names = append(names, l.Name)
			}
		}
	}
	for _, name := range names {
		out = append(out, recapColumn{title: "TINGKAT " + SanitizeFormulaField(name), width: 20, text: func(r *recapRow) string {
			if r.ability != nil {
				for _, l := range r.ability.Levels {
					if l.Name == name {
						return l.text()
					}
				}
			}
			return "—"
		}})
	}
	for _, c := range recapColumns {
		if c.title == "WAKTU SUBMIT" {
			out = append(out, c)
		}
	}
	return out
}

// onlyAbility tells whether a list holds nothing but results of tests of ability.
func onlyAbility(records []recapRow) bool {
	return len(records) > 0 && !slices.ContainsFunc(records, func(r recapRow) bool { return r.ability == nil })
}

// abilitySheets prints one page for each student, to hand out.
func abilitySheets(records []recapRow, school, printed string) ([]byte, error) {
	pdf := gofpdf.New("P", "mm", "A4", "")
	text := pdfText(pdf)
	pdf.SetMargins(20, 18, 20)
	pdf.SetAutoPageBreak(true, 18)
	const width = 170.0
	pdf.SetFooterFunc(func() {
		pdf.SetY(-13)
		pdf.SetFont("Arial", "", 8)
		pdf.SetTextColor(110, 110, 110)
		pdf.CellFormat(width, 5, text("Dicetak "+printed), "", 0, "L", false, 0, "")
	})
	heading := func(s string) {
		pdf.Ln(5)
		pdf.SetFont("Arial", "B", 12)
		pdf.SetTextColor(11, 93, 107)
		pdf.CellFormat(width, 8, text(s), "", 1, "L", false, 0, "")
	}
	for i := range records {
		r := &records[i]
		v := r.ability
		pdf.AddPage()
		pdf.SetFont("Arial", "B", 11)
		pdf.SetTextColor(90, 90, 90)
		pdf.MultiCell(width, 6, text(school), "", "L", false)
		pdf.SetFont("Arial", "B", 17)
		pdf.SetTextColor(11, 93, 107)
		pdf.CellFormat(width, 10, text("Hasil tes kemampuan"), "", 1, "L", false, 0, "")
		pdf.Ln(2)
		exam := r.exam
		if r.mapel != "—" && r.mapel != r.exam {
			exam += " (" + r.mapel + ")"
		}
		for _, line := range [][2]string{{"Nama", r.nama}, {"Nomor peserta", r.noID}, {"Kelas", r.kelas}, {"Tes", exam}, {"Dikumpulkan", longClock(r.createdAt)}} {
			pdf.SetTextColor(110, 110, 110)
			pdf.SetFont("Arial", "", 10.5)
			pdf.CellFormat(35, 6, text(line[0]), "", 0, "L", false, 0, "")
			pdf.SetTextColor(30, 30, 30)
			pdf.MultiCell(width-35, 6, text(line[1]), "", "L", false)
		}
		pdf.Ln(6)
		pdf.SetFont("Arial", "B", 20)
		pdf.SetTextColor(30, 30, 30)
		pdf.MultiCell(width, 9, text(v.Title), "", "L", false)
		pdf.Ln(1)
		pdf.SetFont("Arial", "", 11)
		lines := v.Lines
		if v.Second != "" {
			lines = append([]string{"Bagian 2 berisi soal tingkat " + v.Second + "."}, lines...)
		}
		for _, line := range lines {
			pdf.MultiCell(width, 6, text(line), "", "L", false)
		}
		if len(v.Levels) > 0 {
			heading("Per tingkat")
			for _, l := range v.Levels {
				note := l.text()
				if l.Here {
					note += ", sampai di sini"
				}
				abilityBar(pdf, width, text(l.Name), text(note), l)
			}
		}
		if len(v.Topics) > 0 {
			heading("Per materi")
			for _, l := range v.Topics {
				note := l.text()
				if l.Note != "" {
					note += ", " + strings.ToLower(l.Note)
				}
				abilityBar(pdf, width, text(l.Name), text(note), l)
			}
			pdf.SetFont("Arial", "", 9.5)
			pdf.SetTextColor(90, 90, 90)
			pdf.MultiCell(width, 5, text(v.Hint), "", "L", false)
		}
	}
	var buf bytes.Buffer
	err := pdf.Output(&buf)
	return buf.Bytes(), err
}

func abilityBar(pdf *gofpdf.Fpdf, width float64, name, note string, l abilityLevel) {
	if pdf.GetY() > 262 {
		pdf.AddPage()
	}
	style := ""
	if l.Here {
		style = "B"
	}
	pdf.SetTextColor(30, 30, 30)
	pdf.SetFont("Arial", style, 11)
	pdf.CellFormat(width-85, 6, fitCell(pdf, name, width-85), "", 0, "L", false, 0, "")
	pdf.SetFont("Arial", style, 10)
	pdf.CellFormat(85, 6, fitCell(pdf, note, 85), "", 1, "R", false, 0, "")
	x, y := pdf.GetX()+1, pdf.GetY()+0.5
	pdf.SetFillColor(226, 232, 234)
	pdf.Rect(x, y, width-2, 2.4, "F")
	if l.Right > 0 {
		pdf.SetFillColor(11, 93, 107)
		pdf.Rect(x, y, (width-2)*float64(l.Right)/float64(l.Of), 2.4, "F")
	}
	pdf.Ln(6)
}
