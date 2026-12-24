package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/xuri/excelize/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

const maxElectives = 6

type electiveStudent struct {
	ID       int    `json:"id"`
	Number   string `json:"number"`
	Name     string `json:"name"`
	ClassID  int    `json:"class_id"`
	Class    string `json:"class"`
	Subjects []int  `json:"subject_ids"`
}

func readElectives(ctx context.Context, tenant int) ([]electiveStudent, error) {
	rows, err := db.DB.QueryContext(ctx, `SELECT p.id,p.no_id,p.nama_peserta,COALESCE(k.id,0),COALESCE(k.nama_kelas,''),
 COALESCE((SELECT json_group_array(w.mapel_id) FROM peserta_mapel_pilihan w WHERE w.peserta_id=p.id),'[]')
 FROM peserta p LEFT JOIN kelas k ON k.id=p.kelas_id AND k.deleted_at IS NULL WHERE p.tenant_id=? AND p.deleted_at IS NULL`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []electiveStudent{}
	for rows.Next() {
		var s electiveStudent
		var subjects string
		if err := rows.Scan(&s.ID, &s.Number, &s.Name, &s.ClassID, &s.Class, &subjects); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(subjects), &s.Subjects); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	slices.SortStableFunc(out, func(a, b electiveStudent) int {
		if a.Class != b.Class {
			return compareLabels(a.Class, b.Class)
		}
		return compareLabels(a.Number, b.Number)
	})
	return out, rows.Err()
}

func listElectives(c *fiber.Ctx) error {
	tenant, _, _ := teachingActor(c)
	list, err := readElectives(c.UserContext(), tenant)
	if err != nil {
		return tryoutError(c, err)
	}
	return utils.SuccessResponse(c, list, "Mapel pilihan siswa")
}

type electiveChange struct {
	StudentID int   `json:"student_id"`
	Subjects  []int `json:"subject_ids"`
}

func saveElectives(c *fiber.Ctx) error {
	var in struct {
		Changes []electiveChange `json:"changes"`
	}
	if c.BodyParser(&in) != nil || len(in.Changes) == 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Tidak ada perubahan yang bisa disimpan.")
	}
	tenant, _, _ := teachingActor(c)
	if err := storeElectives(c.UserContext(), tenant, in.Changes); err != nil {
		return tryoutError(c, err)
	}
	return utils.SuccessResponse(c, nil, "Mapel pilihan disimpan.")
}

// storeElectives replaces the choices of the given students and updates the tryouts ahead.
func storeElectives(ctx context.Context, tenant int, changes []electiveChange) error {
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, change := range changes {
		if len(change.Subjects) > maxElectives {
			return quizRefuse(fmt.Sprintf("Satu siswa paling banyak %d mapel pilihan.", maxElectives))
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM peserta_mapel_pilihan WHERE peserta_id IN (SELECT id FROM peserta WHERE id=? AND tenant_id=?)`, change.StudentID, tenant); err != nil {
			return err
		}
		for _, subject := range change.Subjects {
			res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO peserta_mapel_pilihan(peserta_id,mapel_id)
 SELECT p.id,m.id FROM peserta p JOIN mapel m ON m.tenant_id=p.tenant_id AND m.deleted_at IS NULL WHERE p.id=? AND p.tenant_id=? AND p.deleted_at IS NULL AND m.id=?`,
				change.StudentID, tenant, subject)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil {
				return err
			} else if n == 0 {
				return quizRefuse("Ada siswa atau mapel yang sudah tidak tersedia. Muat ulang halamannya.")
			}
		}
	}
	if err := syncElectives(ctx, tx, tenant); err != nil {
		return err
	}
	return tx.Commit()
}

const electiveSheet = "Mapel pilihan"

// electiveColumns is where the choices start in the sheet: number, name and class come first.
const electiveColumns = 3

func readSubjectNames(ctx context.Context, tenant int) (map[int]string, error) {
	rows, err := db.DB.QueryContext(ctx, `SELECT id,nama_mapel FROM mapel WHERE tenant_id=? AND deleted_at IS NULL`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]string{}
	for rows.Next() {
		var id int
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rows.Err()
}

// exportElectives is both the list and the form to fill in: Excel offers the subject names.
func exportElectives(c *fiber.Ctx) error {
	tenant, _, _ := teachingActor(c)
	list, err := readElectives(c.UserContext(), tenant)
	if err != nil {
		return tryoutError(c, err)
	}
	names, err := readSubjectNames(c.UserContext(), tenant)
	if err != nil {
		return tryoutError(c, err)
	}
	f := excelize.NewFile()
	defer f.Close()
	head := []any{"NOMOR", "NAMA SISWA", "KELAS", "PILIHAN 1", "PILIHAN 2", "PILIHAN 3"}
	for _, s := range list {
		for len(head) < electiveColumns+len(s.Subjects) {
			head = append(head, fmt.Sprintf("PILIHAN %d", len(head)-electiveColumns+1))
		}
	}
	rows := [][]any{head}
	for _, s := range list {
		row := []any{SanitizeFormulaField(s.Number), SanitizeFormulaField(s.Name), SanitizeFormulaField(s.Class)}
		for _, id := range s.Subjects {
			if name, ok := names[id]; ok {
				row = append(row, SanitizeFormulaField(name))
			}
		}
		rows = append(rows, row)
	}
	if err := writeSheet(f, "Sheet1", electiveSheet, rows, []float64{14, 30, 16, 24, 24, 24}, 1); err != nil {
		return tryoutError(c, err)
	}
	subjects := make([]string, 0, len(names))
	for _, name := range names {
		subjects = append(subjects, name)
	}
	slices.SortFunc(subjects, compareLabels)
	if _, err := f.NewSheet("Daftar mapel"); err != nil {
		return tryoutError(c, err)
	}
	for i, name := range subjects {
		if err := f.SetCellStr("Daftar mapel", fmt.Sprintf("A%d", i+1), SanitizeFormulaField(name)); err != nil {
			return tryoutError(c, err)
		}
	}
	if len(subjects) > 0 && len(rows) > 1 {
		last, _ := excelize.ColumnNumberToName(len(head))
		choice := excelize.NewDataValidation(true)
		choice.SetSqref(fmt.Sprintf("D2:%s%d", last, len(rows)))
		choice.SetSqrefDropList(fmt.Sprintf("'Daftar mapel'!$A$1:$A$%d", len(subjects)))
		if err := f.AddDataValidation(electiveSheet, choice); err != nil {
			return tryoutError(c, err)
		}
	}
	return sendWorkbook(c, f, "mapel_pilihan")
}

// writeSheet fills a sheet whose first head rows are titles; the last of them is the header.
func writeSheet(f *excelize.File, from, name string, rows [][]any, widths []float64, head int) error {
	if err := f.SetSheetName(from, name); err != nil {
		return err
	}
	style, err := f.NewStyle(&excelize.Style{
		Fill: excelize.Fill{Type: "pattern", Color: []string{"0B5D6B"}, Pattern: 1}, Font: &excelize.Font{Bold: true, Color: "FFFFFF"},
	})
	if err != nil {
		return err
	}
	for i := range rows {
		if err := f.SetSheetRow(name, fmt.Sprintf("A%d", i+1), &rows[i]); err != nil {
			return err
		}
	}
	for i := range rows[head-1] {
		column, _ := excelize.ColumnNumberToName(i + 1)
		width := 14.0
		if i < len(widths) {
			width = widths[i]
		}
		if err := f.SetColWidth(name, column, column, width); err != nil {
			return err
		}
	}
	last, _ := excelize.CoordinatesToCellName(len(rows[head-1]), head)
	if err := f.SetCellStyle(name, fmt.Sprintf("A%d", head), last, style); err != nil {
		return err
	}
	return f.SetPanes(name, &excelize.Panes{Freeze: true, XSplit: 2, YSplit: head, TopLeftCell: fmt.Sprintf("C%d", head+1), ActivePane: "bottomRight"})
}

func sendWorkbook(c *fiber.Ctx, f *excelize.File, name string) error {
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return tryoutError(c, err)
	}
	c.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Set("Content-Disposition", "attachment; filename="+exportFilename(name, "xlsx", false))
	return c.Send(buf.Bytes())
}

// importElectives reads the filled form. Nothing is stored unless every row is right.
func importElectives(c *fiber.Ctx) error {
	header, err := c.FormFile("file")
	if err != nil || header.Size == 0 || header.Size > 5<<20 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Pilih berkas Excel (.xlsx) paling besar 5 MB.")
	}
	file, err := header.Open()
	if err != nil {
		return tryoutError(c, err)
	}
	defer file.Close()
	book, err := excelize.OpenReader(file, excelize.Options{UnzipSizeLimit: 64 << 20, UnzipXMLSizeLimit: 16 << 20})
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusUnprocessableEntity, "Berkas ini bukan Excel (.xlsx) yang bisa dibaca.")
	}
	defer book.Close()
	sheet := electiveSheet
	if at, err := book.GetSheetIndex(sheet); err != nil || at < 0 {
		sheet = book.GetSheetName(0)
	}
	rows, err := book.GetRows(sheet)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusUnprocessableEntity, "Berkas ini bukan Excel (.xlsx) yang bisa dibaca.")
	}
	tenant, _, _ := teachingActor(c)
	ctx := c.UserContext()
	list, err := readElectives(ctx, tenant)
	if err != nil {
		return tryoutError(c, err)
	}
	names, err := readSubjectNames(ctx, tenant)
	if err != nil {
		return tryoutError(c, err)
	}
	changes, err := parseElectives(rows, list, names)
	if err != nil {
		return tryoutError(c, err)
	}
	if err := storeElectives(ctx, tenant, changes); err != nil {
		return tryoutError(c, err)
	}
	return utils.SuccessResponse(c, fiber.Map{"students": len(changes)}, fmt.Sprintf("Mapel pilihan %d siswa disimpan.", len(changes)))
}

func parseElectives(rows [][]string, list []electiveStudent, names map[int]string) ([]electiveChange, error) {
	if len(rows) == 0 || len(rows[0]) <= electiveColumns || !strings.EqualFold(strings.TrimSpace(rows[0][0]), "NOMOR") {
		return nil, quizRefuse("Pakai berkas dari tombol Unduh Excel, lalu isi kolom PILIHAN.")
	}
	plain := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	// The file carries the same protection against formulas as the names in the database lack.
	students, subjects := map[string]int{}, map[string]int{}
	for _, s := range list {
		students[plain(s.Number)], students[plain(SanitizeFormulaField(s.Number))] = s.ID, s.ID
	}
	for id, name := range names {
		subjects[plain(name)], subjects[plain(SanitizeFormulaField(name))] = id, id
	}
	changes, seen, problems := []electiveChange{}, map[int]bool{}, []string{}
	for i, row := range rows[1:] {
		if strings.TrimSpace(strings.Join(row, "")) == "" {
			continue
		}
		id, ok := students[plain(row[0])]
		if !ok {
			problems = append(problems, fmt.Sprintf("baris %d: nomor siswa %q tidak ditemukan", i+2, strings.TrimSpace(row[0])))
			continue
		}
		if seen[id] {
			problems = append(problems, fmt.Sprintf("baris %d: nomor siswa %s tertulis dua kali", i+2, strings.TrimSpace(row[0])))
			continue
		}
		seen[id] = true
		change := electiveChange{StudentID: id, Subjects: []int{}}
		for _, cell := range row[min(electiveColumns, len(row)):] {
			if plain(cell) == "" {
				continue
			}
			subject, ok := subjects[plain(cell)]
			if !ok {
				problems = append(problems, fmt.Sprintf("baris %d: mapel %q tidak ada di daftar mapel", i+2, strings.TrimSpace(cell)))
				continue
			}
			if !slices.Contains(change.Subjects, subject) {
				change.Subjects = append(change.Subjects, subject)
			}
		}
		changes = append(changes, change)
	}
	if n := len(problems); n > 0 {
		text := strings.Join(problems[:min(n, 5)], "; ")
		if n > 5 {
			text += fmt.Sprintf("; dan %d lagi", n-5)
		}
		return nil, quizRefuse("Belum ada yang disimpan. Perbaiki " + text + ".")
	}
	if len(changes) == 0 {
		return nil, quizRefuse("Berkas ini tidak berisi siswa.")
	}
	return changes, nil
}
