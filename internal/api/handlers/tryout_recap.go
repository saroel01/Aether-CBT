package handlers

import (
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/xuri/excelize/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// tryoutScore is one student in one part. A part the student does not take is left out.
type tryoutScore struct {
	SessionID int    `json:"session_id"`
	State     string `json:"state"` // absent, scheduled, working, grading, essay or scored
	// Score is final; Provisional counts everything but essays that wait for correction.
	Score       *float64 `json:"score,omitempty"`
	Provisional *float64 `json:"provisional,omitempty"`
	IRT         *int     `json:"irt,omitempty"` // for practice, once calculated
}

type tryoutStudent struct {
	ID      int           `json:"id"`
	Number  string        `json:"number"`
	Name    string        `json:"name"`
	ClassID int           `json:"class_id"`
	Class   string        `json:"class"`
	Scores  []tryoutScore `json:"scores"`
	Taken   int           `json:"taken"` // parts with a final score
	// Average and the ranks exist only once every part of the student has a final score.
	Average   *float64 `json:"average,omitempty"`
	ClassRank int      `json:"class_rank,omitempty"`
	Rank      int      `json:"rank,omitempty"`
	IRT       *int     `json:"irt,omitempty"` // average of the parts, once each has a score
}

type tryoutBook struct {
	Now      time.Time       `json:"now"`
	Tryout   tryoutItem      `json:"tryout"`
	Students []tryoutStudent `json:"students"`
	// Ranked students took different electives, so their averages are not quite alike.
	MixedElectives bool `json:"mixed_electives"`
	Ranked         int  `json:"ranked"`

	Results tryoutResults `json:"results"`
}

func readTryoutBook(ctx context.Context, tenant, teacher, id int) (*tryoutBook, error) {
	tryout, err := readTryout(ctx, db.DB, tenant, teacher, id)
	if err != nil {
		return nil, err
	}
	book := &tryoutBook{Now: time.Now().UTC(), Tryout: tryout, Students: []tryoutStudent{}}
	at := map[int]int{}
	for _, part := range tryout.Parts {
		students, err := fetchSessionStatus(tenant, part.SessionID)
		if err != nil {
			return nil, err
		}
		for i := range students {
			s := &students[i]
			row, known := at[s.ID]
			if !known {
				row = len(book.Students)
				at[s.ID] = row
				book.Students = append(book.Students, tryoutStudent{ID: s.ID, Number: s.NoID, Name: s.NamaPeserta, ClassID: s.KelasID, Class: s.NamaKelas})
			}
			book.Students[row].Scores = append(book.Students[row].Scores, tryoutScore{
				SessionID: part.SessionID, State: attemptState(part.State == "over", part.EndAt, s), Score: s.Nilai, Provisional: s.NilaiSementara,
			})
		}
	}
	rankTryout(book)
	if err := book.addResults(ctx); err != nil {
		return nil, err
	}
	if teacher != 0 {
		if err := book.limit(ctx, tenant, teacher); err != nil {
			return nil, err
		}
	}
	return book, nil
}

// limit keeps the students of the classes the teacher teaches. Their ranks stay those among
// everyone who took the tryout.
func (b *tryoutBook) limit(ctx context.Context, tenant, teacher int) error {
	rows, err := db.DB.QueryContext(ctx, `SELECT DISTINCT a.class_id`+teachingAssignmentTables+` WHERE a.tenant_id=? AND a.teacher_id=? AND a.revoked_at IS NULL`, tenant, teacher)
	if err != nil {
		return err
	}
	defer rows.Close()
	mine := map[int]bool{}
	for rows.Next() {
		var class int
		if err := rows.Scan(&class); err != nil {
			return err
		}
		mine[class] = true
	}
	b.Students = slices.DeleteFunc(b.Students, func(s tryoutStudent) bool { return !mine[s.ClassID] })
	b.Tryout.Classes = slices.DeleteFunc(b.Tryout.Classes, func(k tryoutClass) bool { return !mine[k.ID] })
	return rows.Err()
}

// rankTryout ranks only the students who finished every part they take. An empty score is
// not zero: it leaves the student without a rank. Equal averages share a rank.
func rankTryout(b *tryoutBook) {
	elective := map[int]bool{}
	for _, p := range b.Tryout.Parts {
		elective[p.SessionID] = p.Elective
	}
	var chosen []int
	for i := range b.Students {
		s := &b.Students[i]
		sum, mine := 0.0, []int{}
		for _, score := range s.Scores {
			if elective[score.SessionID] {
				mine = append(mine, score.SessionID)
			}
			if score.Score != nil {
				s.Taken++
				sum += *score.Score
			}
		}
		if s.Taken == 0 || s.Taken != len(s.Scores) {
			continue
		}
		average := math.Round(sum/float64(s.Taken)*10) / 10 // as shown, so that a visible tie is a tie
		s.Average = &average
		if b.Ranked == 0 {
			chosen = mine
		} else if !slices.Equal(chosen, mine) {
			b.MixedElectives = true
		}
		b.Ranked++
	}
	slices.SortStableFunc(b.Students, func(x, y tryoutStudent) int {
		switch {
		case x.Average != nil && y.Average != nil && *x.Average != *y.Average:
			if *x.Average > *y.Average {
				return -1
			}
			return 1
		case (x.Average == nil) != (y.Average == nil):
			if x.Average != nil {
				return -1
			}
			return 1
		case x.Class != y.Class:
			return compareLabels(x.Class, y.Class)
		}
		return compareLabels(x.Number, y.Number)
	})
	type tally struct {
		count, rank int
		last        float64
	}
	place := func(t *tally, average float64) int {
		t.count++
		if t.count == 1 || average != t.last {
			t.rank, t.last = t.count, average
		}
		return t.rank
	}
	all, classes := &tally{}, map[int]*tally{}
	for i := range b.Students {
		s := &b.Students[i]
		if s.Average == nil {
			break
		}
		if classes[s.ClassID] == nil {
			classes[s.ClassID] = &tally{}
		}
		s.Rank, s.ClassRank = place(all, *s.Average), place(classes[s.ClassID], *s.Average)
	}
}

func tryoutRecap(c *fiber.Ctx) error {
	id, _ := c.ParamsInt("id")
	tenant, teacher := tryoutReader(c)
	book, err := readTryoutBook(c.UserContext(), tenant, teacher, id)
	if err != nil {
		return tryoutError(c, err)
	}
	return utils.SuccessResponse(c, book, "Rekap tryout")
}

func exportTryoutScores(c *fiber.Ctx) error {
	id, _ := c.ParamsInt("id")
	tenant, teacher := tryoutReader(c)
	book, err := readTryoutBook(c.UserContext(), tenant, teacher, id)
	if err != nil {
		return tryoutError(c, err)
	}
	head := []any{"NOMOR", "NAMA SISWA", "KELAS"}
	column := map[int]int{}
	for _, p := range book.Tryout.Parts {
		column[p.SessionID] = len(head)
		head = append(head, SanitizeFormulaField(p.Subject))
	}
	head = append(head, "RATA-RATA", "PERINGKAT KELAS", "PERINGKAT SEMUA PESERTA", "KETERANGAN")
	ordinary := len(head)
	irtColumn := map[int]int{}
	for _, calculated := range book.Results.Calculations {
		if calculated.State != irtReady {
			continue
		}
		i := slices.IndexFunc(book.Tryout.Parts, func(p tryoutPart) bool { return p.SessionID == calculated.SessionID })
		if i >= 0 {
			irtColumn[calculated.SessionID] = len(head)
			head = append(head, SanitizeFormulaField("SKOR IRT LATIHAN "+book.Tryout.Parts[i].Subject))
		}
	}
	if len(irtColumn) > 1 {
		head = append(head, "RATA-RATA SKOR IRT LATIHAN")
	}
	about := "Peringkat hanya untuk siswa yang nilainya lengkap di semua " + partWord(book.Tryout.Sequential) + "nya."
	if book.MixedElectives {
		about += " Mapel pilihan siswa berbeda-beda, jadi rata-ratanya tidak sepenuhnya sebanding."
	}
	if len(irtColumn) > 0 {
		about += " Skor IRT latihan (200 sampai 800, rata-rata peserta 500) bukan perkiraan nilai TKA atau UTBK, dan tidak dipakai untuk peringkat."
	}
	rows := [][]any{{SanitizeFormulaField(book.Tryout.Name)}, {about}, {}, head}
	states := map[string]string{"absent": "Tidak ikut", "scheduled": "Belum mulai", "working": "Mengerjakan", "grading": "Sedang dinilai", "essay": "Esai belum dikoreksi"}
	for _, s := range book.Students {
		row := make([]any, len(head))
		for i := range row {
			row[i] = ""
		}
		row[0], row[1], row[2] = SanitizeFormulaField(s.Number), SanitizeFormulaField(s.Name), SanitizeFormulaField(s.Class)
		for _, p := range book.Tryout.Parts {
			row[column[p.SessionID]] = "-"
		}
		for _, score := range s.Scores {
			if score.Score != nil {
				row[column[score.SessionID]] = *score.Score
			} else {
				row[column[score.SessionID]] = states[score.State]
			}
			if at, ok := irtColumn[score.SessionID]; ok && score.IRT != nil {
				row[at] = *score.IRT
			}
		}
		if len(irtColumn) > 1 && s.IRT != nil {
			row[len(head)-1] = *s.IRT
		}
		n := ordinary
		if s.Average != nil {
			row[n-4], row[n-3], row[n-2] = *s.Average, s.ClassRank, s.Rank
		} else {
			row[n-1] = fmt.Sprintf("Belum lengkap, %d dari %d %s", s.Taken, len(s.Scores), partWord(book.Tryout.Sequential))
		}
		rows = append(rows, row)
	}
	f := excelize.NewFile()
	defer f.Close()
	const sheet = "Rekap tryout"
	widths := []float64{14, 30, 14}
	for range book.Tryout.Parts {
		widths = append(widths, 18)
	}
	widths = append(widths, 12, 18, 26, 30)
	for range len(head) - ordinary {
		widths = append(widths, 30)
	}
	if err := writeSheet(f, "Sheet1", sheet, rows, widths, 4); err != nil {
		return tryoutError(c, err)
	}
	title, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 13}})
	if err != nil {
		return tryoutError(c, err)
	}
	_ = f.SetCellStyle(sheet, "A1", "A1", title)
	if len(rows) > 4 && len(book.Tryout.Parts) > 0 {
		one := "0.0"
		scores, err := f.NewStyle(&excelize.Style{CustomNumFmt: &one, Alignment: &excelize.Alignment{Horizontal: "right"}})
		if err != nil {
			return tryoutError(c, err)
		}
		last, _ := excelize.ColumnNumberToName(ordinary - 3)
		_ = f.SetCellStyle(sheet, "D5", fmt.Sprintf("%s%d", last, len(rows)), scores)
	}
	return sendWorkbook(c, f, "rekap_tryout")
}
