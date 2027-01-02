package handlers

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/xuri/excelize/v2"
)

// quizScore is one student's line across a quiz, its makeups and its remedials.
type quizScore struct {
	ID       int      `json:"id"`
	Number   string   `json:"number"`
	Name     string   `json:"name"`
	ClassID  int      `json:"class_id"`
	Class    string   `json:"class"`
	State    string   `json:"state"` // absent, scheduled, working, grading, essay or scored
	Makeup   bool     `json:"makeup,omitempty"`
	Original *float64 `json:"original,omitempty"`
	// Provisional is the score without essays while an essay waits for correction.
	Provisional *float64 `json:"provisional,omitempty"`
	Remedial    *float64 `json:"remedial,omitempty"`
	// RemedialState tells about a remedial without a score yet: scheduled, working or grading.
	RemedialState string   `json:"remedial_state,omitempty"`
	Final         *float64 `json:"final,omitempty"`
	Passed        *bool    `json:"passed,omitempty"`
	// Ability is the result of a test of ability, in the place of every score.
	Ability  *abilityView `json:"ability,omitempty"`
	resultID int
}

type quizBook struct {
	root   quizItem
	family []quizItem // the quiz, then its follow-ups by time
	live   map[int][]LiveStudentStatus
	scores []quizScore
}

// remedialScore is the score that counts after a remedial: at most the passing grade, and
// never below what the student already had.
func remedialScore(original, remedial *float64, kkm float64) *float64 {
	if original == nil || remedial == nil || kkm <= 0 || *original >= kkm {
		return original
	}
	score := math.Max(*original, math.Min(*remedial, kkm))
	return &score
}

func readQuizBook(c *fiber.Ctx, rootID int) (*quizBook, error) {
	tenant, actor, _ := teachingActor(c)
	family, err := readQuizzes(c.UserContext(), " AND (s.id=? OR s.asal_id=?) ORDER BY s.asal_id IS NOT NULL,s.waktu_mulai,s.id", tenant, actor, rootID, rootID)
	if err != nil {
		return nil, err
	}
	if len(family) == 0 || family[0].ID != rootID {
		return nil, fmt.Errorf("quiz %d has no root", rootID)
	}
	book := &quizBook{root: family[0], family: family, live: map[int][]LiveStudentStatus{}}
	at := map[int]int{}
	for _, quiz := range family {
		students, err := fetchSessionStatus(tenant, quiz.ID)
		if err != nil {
			return nil, err
		}
		if students == nil {
			students = []LiveStudentStatus{}
		}
		book.live[quiz.ID] = students
		for i := range students {
			s := &students[i]
			row, known := at[s.ID]
			if !known {
				row = len(book.scores)
				at[s.ID] = row
				book.scores = append(book.scores, quizScore{ID: s.ID, Number: s.NoID, Name: s.NamaPeserta, ClassID: s.KelasID, Class: s.NamaKelas, State: "absent"})
			}
			book.scores[row].add(quiz, s)
		}
	}
	for i := range book.scores {
		s := &book.scores[i]
		s.Final = remedialScore(s.Original, s.Remedial, book.root.KKM)
		s.Passed = passed(s.Final, book.root.KKM)
	}
	slices.SortStableFunc(book.scores, func(a, b quizScore) int {
		if a.Class != b.Class {
			return compareLabels(a.Class, b.Class)
		}
		return compareLabels(a.Number, b.Number)
	})
	return book, nil
}

// compareLabels orders classes and student numbers with their digits read as numbers.
func compareLabels(a, b string) int {
	switch {
	case schoolRoomLess(a, b):
		return -1
	case schoolRoomLess(b, a):
		return 1
	}
	return 0
}

// attemptState is how far one student is in one exam that ends at end.
func attemptState(over bool, end time.Time, s *LiveStudentStatus) string {
	switch {
	case s.Status == "submitted" && (s.Nilai != nil || s.Ability != nil):
		return "scored"
	case s.Status == "submitted" && s.AwaitingCorrection:
		return "essay"
	case s.Status == "submitted":
		return "grading"
	case over && (!s.IsLoggedIn || time.Since(end) > lateAnswers):
		return "absent"
	case s.IsLoggedIn:
		return "working"
	default:
		return "scheduled"
	}
}

func (q *quizScore) add(quiz quizItem, s *LiveStudentStatus) {
	state := attemptState(quiz.State == "over", quiz.EndAt, s)
	if quiz.Kind == quizRemedial {
		if s.Nilai != nil && (q.Remedial == nil || *s.Nilai > *q.Remedial) {
			q.Remedial = s.Nilai
		}
		q.RemedialState = ""
		if state != "scored" && state != "absent" {
			q.RemedialState = state
		}
		return
	}
	if q.State != "absent" && state == "absent" {
		return // A makeup nobody came to never hides an earlier result.
	}
	q.State, q.Original, q.Provisional = state, s.Nilai, s.NilaiSementara
	q.Ability, q.resultID = s.Ability, s.resultID
	q.Makeup = quiz.Kind == quizMakeup && s.Status == "submitted"
}

// due lists who needs the follow-up: students without a result, or below the passing grade.
// Someone whose essay still waits for correction has no final score and is not listed.
func (b *quizBook) due(kind string) []quizScore {
	out := []quizScore{}
	if b.root.State != "over" {
		return out
	}
	for _, s := range b.scores {
		switch kind {
		case quizMakeup:
			if s.State == "absent" {
				out = append(out, s)
			}
		case quizRemedial:
			if s.Passed != nil && !*s.Passed && s.RemedialState == "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// waiting counts the students whose essays must be corrected before remedials are known.
func (b *quizBook) waiting() int {
	n := 0
	for _, s := range b.scores {
		if s.State == "essay" || s.RemedialState == "essay" {
			n++
		}
	}
	return n
}

func (s *quizScore) note() string {
	switch s.State {
	case "absent":
		return "Belum ikut"
	case "scheduled":
		return "Belum mulai"
	case "working":
		return "Sedang mengerjakan"
	case "grading":
		return "Sedang dinilai"
	case "essay":
		return "Esai belum dikoreksi"
	}
	if s.Ability != nil {
		if s.Makeup {
			return s.Ability.summary() + " Ikut susulan."
		}
		return s.Ability.summary()
	}
	if s.Remedial != nil {
		return passedLabel(s.Passed) + ", sudah remedial"
	}
	if s.Makeup {
		return passedLabel(s.Passed) + ", ikut susulan"
	}
	return passedLabel(s.Passed)
}

func exportQuizScores(c *fiber.Ctx) error {
	quiz := c.Locals("quiz").(quizItem)
	book, err := readQuizBook(c, quiz.RootID)
	if err != nil {
		return quizError(c, err)
	}
	if book.root.Ability {
		return exportQuizAbilities(c, book)
	}
	f := excelize.NewFile()
	defer f.Close()
	const sheet = "Nilai ulangan"
	bold, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 13}})
	if err != nil {
		return quizError(c, err)
	}
	head, err := f.NewStyle(&excelize.Style{
		Fill: excelize.Fill{Type: "pattern", Color: []string{"0B5D6B"}, Pattern: 1}, Font: &excelize.Font{Bold: true, Color: "FFFFFF"},
	})
	if err != nil {
		return quizError(c, err)
	}
	oneDecimal := "0.0"
	score, err := f.NewStyle(&excelize.Style{CustomNumFmt: &oneDecimal, Alignment: &excelize.Alignment{Horizontal: "right"}})
	if err != nil {
		return quizError(c, err)
	}
	cell := func(v *float64) any {
		if v == nil {
			return ""
		}
		return *v
	}
	rows := [][]any{
		{SanitizeFormulaField(book.root.Name)},
		{SanitizeFormulaField(fmt.Sprintf("%s, KKM %s", book.root.Subject, scoreText(book.root.KKM)))},
		{},
		{"NOMOR", "NAMA SISWA", "KELAS", "NILAI ASLI", "NILAI REMEDIAL", "NILAI AKHIR", "KETERANGAN"},
	}
	for i := range book.scores {
		s := &book.scores[i]
		rows = append(rows, []any{SanitizeFormulaField(s.Number), SanitizeFormulaField(s.Name), SanitizeFormulaField(s.Class),
			cell(s.Original), cell(s.Remedial), cell(s.Final), s.note()})
	}
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return quizError(c, err)
	}
	for i := range rows {
		if err := f.SetSheetRow(sheet, fmt.Sprintf("A%d", i+1), &rows[i]); err != nil {
			return quizError(c, err)
		}
	}
	for i, width := range []float64{16, 30, 14, 14, 18, 14, 30} {
		name, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetColWidth(sheet, name, name, width)
	}
	_ = f.SetCellStyle(sheet, "A1", "A1", bold)
	_ = f.SetCellStyle(sheet, "A4", "G4", head)
	if len(rows) > 4 {
		_ = f.SetCellStyle(sheet, "D5", fmt.Sprintf("F%d", len(rows)), score)
	}
	_ = f.SetPanes(sheet, &excelize.Panes{Freeze: true, XSplit: 2, YSplit: 4, TopLeftCell: "C5", ActivePane: "bottomRight"})
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return quizError(c, err)
	}
	c.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Set("Content-Disposition", "attachment; filename="+exportFilename("nilai_ulangan", "xlsx", false))
	return c.Send(buf.Bytes())
}
