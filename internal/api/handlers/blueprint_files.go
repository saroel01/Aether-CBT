package handlers

import (
	"io"
	"path/filepath"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/blueprint"
	"github.com/saroel01/aether-cbt/internal/utils"
)

var blueprintTypes = map[string]string{
	"multipleChoiceQuestion": "Pilihan ganda", "multipleResponseQuestion": "Pilihan ganda kompleks",
	"trueFalseQuestion": "Benar atau salah", "matchingQuestion": "Menjodohkan",
	"sequenceQuestion": "Mengurutkan", "essayQuestion": "Esai", "numericQuestion": "Angka",
	"wordBankQuestion": "Seret kata", "typeInQuestion": "Isian singkat",
	"fillInTheBlankQuestion": "Melengkapi kalimat", "fillInTheBlankQuestionEx": "Melengkapi kalimat",
	"multipleChoiceTextQuestion": "Pilih kata", "dndQuestion": "Seret ke kotak", "hotspotQuestion": "Klik gambar",
	"statementTableQuestion": "Tabel pernyataan",
}

// Names used by templates that teachers may still have.
var oldBlueprintTypes = map[string]string{"dndQuestion": "Jenis lain", "hotspotQuestion": "Jenis lain"}

func blueprintType(kind string) string {
	if label := blueprintTypes[kind]; label != "" {
		return label
	}
	return "Jenis lain"
}

func templateBlueprint(c *fiber.Ctx) error {
	d := c.Locals("question_blueprint").(*blueprintDocument)
	items := make([]blueprint.Item, len(d.Questions))
	for i, q := range d.Questions {
		items[i] = blueprint.Item{ID: q.ID, Position: q.Position, Text: q.Text, Type: blueprintType(q.Type), Group: q.Group, Material: q.Material, TP: q.TP, Indicator: q.Indicator, Level: q.Level, Difficulty: q.Difficulty}
	}
	data, err := blueprint.Template(d.name, d.Revision, items)
	if err != nil {
		return utils.ErrorResponse(c, 422, "Lembar isian tidak bisa dibuat untuk soal ini.")
	}
	attachNamed(c, "RAHASIA - Lembar isian guru - "+d.name, ".xlsx")
	c.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	return c.Send(data)
}

type blueprintSuggestion struct {
	Row      int    `json:"row"`
	Position int    `json:"bank_position"`
	ID       string `json:"question_id"`
	Text     string `json:"question_text"`
	Status   string `json:"status"`
	Reason   string `json:"reason"`
	blueprintLabels
}

func previewBlueprint(c *fiber.Ctx) error {
	d := c.Locals("question_blueprint").(*blueprintDocument)
	const capBytes = 5 << 20
	form, err := c.MultipartForm()
	if err != nil || len(form.File) != 1 || len(form.File["file"]) != 1 {
		return utils.ErrorResponse(c, 400, "Pilih satu berkas Excel (.xlsx).")
	}
	header := form.File["file"][0]
	if !strings.EqualFold(filepath.Ext(header.Filename), ".xlsx") {
		return utils.ErrorResponse(c, 415, "Gunakan berkas Excel (.xlsx).")
	}
	if header.Size > capBytes {
		return utils.ErrorResponse(c, 413, "Ukuran berkas Excel maksimum 5 MB.")
	}
	file, err := header.Open()
	if err != nil {
		return utils.ErrorResponse(c, 400, "Berkas tidak bisa dibuka.")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, capBytes+1))
	if err != nil || len(data) > capBytes {
		return utils.ErrorResponse(c, 400, "Berkas tidak bisa dibaca.")
	}
	source, err := blueprint.Parse(header.Filename, data)
	if err != nil {
		return utils.ErrorResponse(c, 422, err.Error())
	}
	return utils.SuccessResponse(c, fiber.Map{"revision": d.Revision, "version": d.Version, "rows": d.suggest(source)}, "Pratinjau kisi-kisi")
}

func normalized(s string) string { return strings.Join(strings.Fields(s), " ") }

// suggest compares each filled row with the current questions. A row is only preselected
// when its question is certain and nothing saved in the app would be lost. Rows from an
// older template are still offered, one by one. No suggestion causes a write.
func (d *blueprintDocument) suggest(source []blueprint.Row) []blueprintSuggestion {
	// The digest or, in an older template, the excerpt finds a question whose ID changed.
	byText := map[string]int{}
	for i, q := range d.Questions {
		for _, text := range []string{normalized(blueprint.Preview(q.Text)), "#" + blueprint.Digest(q.Text)} {
			if normalized(q.Text) == "" {
				continue
			}
			if _, twice := byText[text]; twice {
				byText[text] = -1
			} else {
				byText[text] = i
			}
		}
	}
	out := make([]blueprintSuggestion, 0, len(source))
	uses := map[string]int{}
	for _, row := range source {
		s := blueprintSuggestion{Row: row.Number, Position: row.Position, Text: row.Text, Status: "unmatched",
			blueprintLabels: blueprintLabels{Material: row.Material, TP: row.TP, Indicator: row.Indicator, Level: row.Level, Difficulty: row.Difficulty}}
		i, known := d.byID[row.ID]
		known = known && sameQuestion(d.Questions[i], row)
		current := known && row.Fingerprint == d.Revision
		if !known {
			text := normalized(row.Text)
			if row.Digest != "" {
				text = "#" + row.Digest
			}
			if j, ok := byText[text]; ok && j >= 0 && sameQuestion(d.Questions[j], row) {
				i, known = j, true
			}
		}
		switch {
		case row.Problem != "":
			s.Reason = row.Problem
		case !s.blueprintLabels.Clean():
			s.Reason = blueprintProblem(s.blueprintLabels)
		case !known:
			s.Reason = "Soal ini tidak ada, atau isinya sudah berbeda dari soal yang sekarang."
		default:
			s.fill(d.Questions[i], current)
			uses[s.ID]++
		}
		out = append(out, s)
	}
	for i, s := range out {
		if uses[s.ID] > 1 {
			out[i].Status, out[i].ID, out[i].Reason = "unmatched", "", "Soal ini muncul di beberapa baris."
		}
	}
	return out
}

// blueprintProblem says why labels cannot be stored.
func blueprintProblem(l blueprintLabels) string {
	if _, ok := blueprint.Level(l.Level); !ok {
		return "Level kognitif harus dipilih dari daftar, yaitu L1 sampai L3 atau C1 sampai C6."
	}
	if _, ok := blueprint.Difficulty(l.Difficulty); !ok {
		return "Kesulitan harus Mudah, Sedang, atau Sukar."
	}
	return "Isian terlalu panjang. Materi paling banyak 200 huruf, tujuan dan indikator 2.000 huruf."
}

func sameQuestion(q blueprintQuestion, row blueprint.Row) bool {
	kind := normalized(row.Type)
	return row.Describes(q.Text) && (strings.EqualFold(kind, blueprintType(q.Type)) || kind != "" && strings.EqualFold(kind, oldBlueprintTypes[q.Type]))
}

// fill keeps what is already saved where the file is blank.
func (s *blueprintSuggestion) fill(q blueprintQuestion, current bool) {
	s.ID, s.Position = q.ID, q.Position
	s.Solo = q.Solo // not in the workbook
	replaces := false
	for _, v := range []struct {
		in    *string
		saved string
	}{{&s.Material, q.Material}, {&s.TP, q.TP}, {&s.Indicator, q.Indicator}, {&s.Level, q.Level}, {&s.Difficulty, q.Difficulty}} {
		if *v.in == "" {
			*v.in = v.saved
		} else if v.saved != "" && *v.in != v.saved {
			replaces = true
		}
	}
	switch {
	case replaces:
		s.Status, s.Reason = "review", "Mengganti isian yang sudah tersimpan."
	case !current:
		s.Status, s.Reason = "review", "Berasal dari lembar isian lama. Pastikan soalnya sama."
	default:
		s.Status = "matched"
	}
}
