package handlers

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/blueprint"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// Bind even an offline template to the exact version the teacher downloaded.
// Never reapply an older copy over another editor's work.
func (d *blueprintDocument) fingerprint() string {
	return submission.PayloadHash(fmt.Sprintf("%s:%d", d.Revision, d.Version))
}

var blueprintTypes = map[string]string{
	"multipleChoiceQuestion": "Pilihan ganda", "multipleResponseQuestion": "Pilihan ganda kompleks",
	"trueFalseQuestion": "Benar atau salah", "matchingQuestion": "Menjodohkan",
	"sequenceQuestion": "Mengurutkan", "essayQuestion": "Esai", "numericQuestion": "Angka",
	"wordBankQuestion": "Seret kata", "typeInQuestion": "Isian singkat",
	"fillInTheBlankQuestion": "Melengkapi kalimat", "fillInTheBlankQuestionEx": "Melengkapi kalimat",
	"multipleChoiceTextQuestion": "Pilih kata", "dndQuestion": "Seret dan lepas",
}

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
		items[i] = blueprint.Item{ID: q.ID, Position: q.Position, Text: q.Text, Type: blueprintType(q.Type), Group: q.Group, Material: q.Material, TP: q.TP, Indicator: q.Indicator}
	}
	data, err := blueprint.Template(d.name, d.fingerprint(), items)
	if err != nil {
		return utils.ErrorResponse(c, 422, "Templat tidak dapat dibuat. Gunakan paket dengan maksimal 2.000 soal dan teks singkat.")
	}
	c.Attachment(fmt.Sprintf("Kisi-kisi-%d.xlsx", d.packageID))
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
	rows, err := d.suggest(source)
	if err != nil {
		return utils.ErrorResponse(c, 422, err.Error())
	}
	return utils.SuccessResponse(c, fiber.Map{"revision": d.Revision, "version": d.Version, "rows": rows}, "Pratinjau kisi-kisi")
}

func normalized(s string) string { return strings.Join(strings.Fields(s), " ") }

// Number and text from a teacher's document identify candidates, not matches.
// Only a current template with the original ID AND unchanged visible context
// may be preselected. No suggestion causes a write.
func (d *blueprintDocument) suggest(source []blueprint.Row) ([]blueprintSuggestion, error) {
	fingerprint := d.fingerprint()
	unique := map[string]int{}
	for _, q := range d.Questions {
		if s := normalized(q.Text); s != "" {
			if _, ok := unique[s]; ok {
				unique[s] = 0
			} else {
				unique[s] = q.Position
			}
		}
	}
	var out []blueprintSuggestion
	seen := map[int]int{}
	idCounts := map[string]int{}
	for _, row := range source {
		if row.ID != "" {
			idCounts[row.ID]++
		}
		positions := row.Positions
		if len(positions) == 0 {
			positions = []int{unique[normalized(row.Text)]}
		}
		if len(out)+len(positions) > 2000 {
			return nil, errors.New("Gunakan paling banyak 2.000 nomor soal per berkas.")
		}
		for _, n := range positions {
			seen[n]++
			suggestion := blueprintSuggestion{Row: row.Number, Position: n, Text: blueprint.Preview(row.Text), Status: "unmatched", blueprintLabels: blueprintLabels{row.Material, row.TP, row.Indicator}}
			switch {
			case row.Problem != "":
				suggestion.Reason = row.Problem
			case !suggestion.blueprintLabels.clean() || suggestion.blueprintLabels == (blueprintLabels{}):
				suggestion.Reason = "Periksa isi kolom. Batas materi 200 karakter, tujuan dan indikator masing-masing 500."
			case n <= 0 || n > len(d.Questions):
				suggestion.Reason = "Nomor soal tidak ditemukan atau teksnya tidak unik."
			case (row.ID != "" || row.Fingerprint != "") && (row.Fingerprint != fingerprint || row.ID != d.Questions[n-1].ID || len(row.Positions) != 1):
				suggestion.Reason = "Paket, versi, atau nomor soal berbeda. Unduh templat terbaru."
			default:
				q := d.Questions[n-1]
				suggestion.compare(q, row)
			}
			out = append(out, suggestion)
		}
	}
	for i, s := range out {
		if (seen[s.Position] > 1 || idCounts[s.ID] > 1) && s.Status != "unmatched" {
			out[i].Status, out[i].ID, out[i].Reason = "unmatched", "", "Nomor atau identitas soal muncul di beberapa baris."
		}
	}
	return out, nil
}

func (s *blueprintSuggestion) compare(q blueprintQuestion, row blueprint.Row) {
	bound := row.ID != ""
	kind := strings.ToLower(normalized(row.Type))
	switch kind {
	case "pg":
		kind = "pilihan ganda"
	case "pgk", "pg kompleks":
		kind = "pilihan ganda kompleks"
	case "bs", "benar/salah":
		kind = "benar atau salah"
	case "uraian", "essay":
		kind = "esai"
	}
	text := normalized(q.Text)
	if bound {
		text = blueprint.Preview(q.Text)
	}
	if (bound || row.Text != "") && normalized(row.Text) != text ||
		(bound || row.Group != "") && normalized(row.Group) != normalized(q.Group) ||
		(bound || row.Type != "") && !strings.EqualFold(kind, blueprintType(q.Type)) && !strings.EqualFold(kind, q.Type) {
		s.Reason = "Teks, grup, atau bentuk soal tidak sesuai dengan paket."
		return
	}
	s.ID = q.ID
	if s.Material == "" {
		s.Material = q.Material
	}
	if s.TP == "" {
		s.TP = q.TP
	}
	if s.Indicator == "" {
		s.Indicator = q.Indicator
	}
	switch {
	case q.Material != "" && s.Material != q.Material || q.TP != "" && s.TP != q.TP || q.Indicator != "" && s.Indicator != q.Indicator:
		s.Status, s.Reason = "review", "Mengganti data yang sudah tersimpan."
	case !bound:
		s.Status, s.Reason = "review", "Cocokkan dengan soal di paket."
	default:
		s.Status = "matched"
	}
}
