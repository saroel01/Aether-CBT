package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/utils"
)

var (
	errExamRunning        = errors.New("an exam with this package is running")
	errNoResults          = errors.New("no results for this question")
	errCorrectionInvalid  = errors.New("invalid correction")
	errCorrectionConflict = errors.New("correction changed")
)

type itemCorrectionVersion struct {
	Version   int      `json:"version"`
	Mode      string   `json:"mode"`
	Correct   []string `json:"correct"`
	Reason    string   `json:"reason"`
	ActorName string   `json:"actor_name"`
	At        string   `json:"at"`
}

type itemCorrectionView struct {
	QuestionID string                  `json:"question_id"`
	Text       string                  `json:"question_text"`
	Type       string                  `json:"question_type"`
	Choices    []string                `json:"choices"` // empty when only full points can be given
	Correct    []string                `json:"correct"` // the key of the package itself
	Multiple   bool                    `json:"multiple"`
	Students   int                     `json:"students"`
	Blocked    string                  `json:"blocked"` // running or transfer
	History    []itemCorrectionVersion `json:"history"`
}

// readItemCorrection is limited to the maker of the package and admin: a correction
// changes scores in every class that used it.
func readItemCorrection(c *fiber.Ctx, tx *sql.Tx, id int, question string) (*itemCorrectionView, error) {
	ctx := c.UserContext()
	if a, err := readPackageAccess(c, tx, id); err != nil {
		return nil, err
	} else if a.Viewer {
		return nil, errTeachingViewer
	}
	var raw string
	var running, transfer bool
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(p.answer_key,''),EXISTS(SELECT 1 FROM exam e JOIN exam_session s ON s.exam_id=e.id AND s.tenant_id=e.tenant_id
 WHERE e.soal_package_id=p.id AND s.deleted_at IS NULL AND unixepoch(s.waktu_selesai)>unixepoch('now') AND `+sessionBegun+`),`+packageTransfer+` FROM soal_package p WHERE p.id=?`, id).Scan(&raw, &running, &transfer); err != nil {
		return nil, err
	}
	key, err := ispring.ReadKey(raw)
	if err != nil || key == nil {
		return nil, sql.ErrNoRows
	}
	v := &itemCorrectionView{QuestionID: question, History: []itemCorrectionVersion{}, Choices: []string{}, Correct: []string{}}
	for _, q := range key.Questions {
		if q.ID != question {
			continue
		}
		v.Text, v.Type = q.Text, ispring.ResultType(q.Type)
		if submission.CanCorrectKey(q) {
			v.Choices, v.Correct, v.Multiple = q.Choices, q.Correct, q.Type == ispring.KeyTypeMultipleResponse
		}
	}
	if v.Type == "" || v.Type == "essayQuestion" {
		return nil, sql.ErrNoRows
	}
	switch {
	case transfer:
		v.Blocked = "transfer"
	case running:
		v.Blocked = "running"
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(DISTINCT h.id) FROM hasil_tes h JOIN hasil_tes_detail d ON d.hasil_tes_id=h.id
 WHERE h.analysis_package_id=? AND h.status='submitted' AND d.question_id=?`, id, question).Scan(&v.Students); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT version,mode,correct,reason,actor_name,strftime('%Y-%m-%dT%H:%M:%SZ',created_at) FROM item_correction
 WHERE package_id=? AND question_id=? ORDER BY version DESC`, id, question)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h itemCorrectionVersion
		var correct string
		if err := rows.Scan(&h.Version, &h.Mode, &correct, &h.Reason, &h.ActorName, &h.At); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(correct), &h.Correct); err != nil {
			return nil, err
		}
		v.History = append(v.History, h)
	}
	return v, rows.Err()
}

func correctionTarget(c *fiber.Ctx) (int, string) {
	id, _ := c.ParamsInt("id")
	question, err := url.PathUnescape(c.Params("question"))
	if err != nil {
		return 0, ""
	}
	return id, question
}

func getItemCorrection(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	tx, err := db.DB.BeginTx(c.UserContext(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return teachingError(c)
	}
	defer tx.Rollback()
	id, question := correctionTarget(c)
	v, err := readItemCorrection(c, tx, id, question)
	if err != nil {
		return itemCorrectionError(c, err)
	}
	return utils.SuccessResponse(c, v, "Koreksi soal")
}

type itemCorrectionInput struct {
	Version int      `json:"version"` // latest version the caller has seen
	Mode    string   `json:"mode"`
	Correct []string `json:"correct"`
	Reason  string   `json:"reason"`
}

type itemCorrectionEffect struct {
	Version  int `json:"version"`
	Students int `json:"students"`
	Raised   int `json:"raised"`
	Lowered  int `json:"lowered"`
	// Ability marks a test of ability, where Changed counts the students whose level changes.
	Ability bool `json:"ability,omitempty"`
	Changed int  `json:"changed,omitempty"`
}

// previewItemCorrection works out the effect and keeps nothing.
func previewItemCorrection(c *fiber.Ctx) error { return correctItem(c, false) }

func saveItemCorrection(c *fiber.Ctx) error { return correctItem(c, true) }

func correctItem(c *fiber.Ctx, keep bool) error {
	c.Set("Cache-Control", "private, no-store")
	var in itemCorrectionInput
	if json.Unmarshal(c.Body(), &in) != nil {
		return itemCorrectionError(c, errCorrectionInvalid)
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if !keep {
		in.Reason = "Pratinjau"
	}
	if n := utf8.RuneCountInString(in.Reason); n == 0 || n > 500 {
		return utils.ErrorResponse(c, 400, "Tulis alasan koreksi, paling banyak 500 huruf.")
	}
	tx, err := db.DB.BeginTx(c.UserContext(), &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return teachingError(c)
	}
	defer tx.Rollback()
	id, question := correctionTarget(c)
	effect, err := applyItemCorrection(c, tx, id, question, in)
	if err != nil {
		return itemCorrectionError(c, err)
	}
	if keep && tx.Commit() != nil {
		return teachingError(c)
	}
	return utils.SuccessResponse(c, effect, "Nilai sudah dikoreksi.")
}

func applyItemCorrection(c *fiber.Ctx, tx *sql.Tx, id int, question string, in itemCorrectionInput) (*itemCorrectionEffect, error) {
	ctx := c.UserContext()
	tenant, actor, role := teachingActor(c)
	v, err := readItemCorrection(c, tx, id, question)
	switch {
	case err != nil:
		return nil, err
	case v.Blocked == "transfer":
		return nil, errPackageTransfer
	case v.Blocked != "":
		return nil, errExamRunning
	case v.Students == 0:
		return nil, errNoResults
	}
	version, current := 0, submission.CorrectionNone
	if len(v.History) > 0 {
		version, current = v.History[0].Version, v.History[0].Mode
	}
	if in.Version != version {
		return nil, errCorrectionConflict
	}
	correct := []string{}
	switch in.Mode {
	case submission.CorrectionAll:
	case submission.CorrectionNone:
		if current == submission.CorrectionNone {
			return nil, errCorrectionInvalid
		}
	case submission.CorrectionKey:
		// Keep the package's own spelling and order; ignore anything that is not an option.
		for _, choice := range v.Choices {
			for _, picked := range in.Correct {
				if ispring.NormalizeText(choice) == ispring.NormalizeText(picked) {
					correct = append(correct, choice)
					break
				}
			}
		}
		if len(correct) == 0 || len(correct) != len(in.Correct) || len(correct) > 1 && v.Type != "multipleResponseQuestion" {
			return nil, errCorrectionInvalid
		}
	default:
		return nil, errCorrectionInvalid
	}
	name, err := teachingActorName(ctx, tx, tenant, actor, role)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(correct)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO item_correction(tenant_id,package_id,question_id,version,mode,correct,reason,actor_role,actor_id,actor_name) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		tenant, id, question, version+1, in.Mode, string(raw), in.Reason, role, actor, name); err != nil {
		return nil, err
	}
	results, err := resultsWithQuestion(ctx, tx, id, question)
	if err != nil {
		return nil, err
	}
	effect := &itemCorrectionEffect{Version: version + 1, Students: len(results)}
	ids := make([]int, len(results))
	for i, result := range results {
		ids[i] = int(result)
	}
	before, err := readAbilities(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	for _, result := range results {
		change, err := submission.ApplyItemCorrections(ctx, tx, result)
		switch {
		case err != nil:
			return nil, err
		case change > 1e-9:
			effect.Raised++
		case change < -1e-9:
			effect.Lowered++
		}
	}
	after, err := readAbilities(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	effect.Ability = len(after) > 0
	for id, v := range after {
		if before[id] == nil || before[id].Title != v.Title {
			effect.Changed++
		}
	}
	return effect, nil
}

func resultsWithQuestion(ctx context.Context, tx *sql.Tx, packageID int, question string) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT h.id FROM hasil_tes h JOIN hasil_tes_detail d ON d.hasil_tes_id=h.id
 WHERE h.analysis_package_id=? AND h.status='submitted' AND d.question_id=? ORDER BY h.id`, packageID, question)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func itemCorrectionError(c *fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, errExamRunning):
		return utils.ErrorResponse(c, 409, "Ujian dengan soal ini sedang berlangsung. Koreksi nilai setelah ujian selesai.")
	case errors.Is(err, errPackageTransfer):
		return utils.ErrorResponse(c, 409, "Hasil ujian ini masih di server lain. Kembalikan hasilnya dulu, lalu koreksi nilainya di sini.")
	case errors.Is(err, errNoResults):
		return utils.ErrorResponse(c, 409, "Belum ada siswa yang mengerjakan soal ini.")
	case errors.Is(err, errCorrectionInvalid):
		return utils.ErrorResponse(c, 400, "Pilih jawaban yang benar dari pilihan yang ada.")
	case errors.Is(err, errCorrectionConflict):
		return utils.ErrorResponse(c, 409, "Soal ini baru saja dikoreksi orang lain. Muat ulang sebelum menyimpan.")
	case errors.Is(err, submission.ErrCorrectionEvidence):
		return utils.ErrorResponse(c, 422, "Pilihan jawaban sebagian siswa tidak tercatat lengkap, jadi kuncinya tidak bisa diganti. Gunakan pilihan Benar untuk semua siswa.")
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, errTeachingViewer), errors.Is(err, errTeachingLock):
		return packageChangeError(c, err)
	}
	log.Printf("[KOREKSI] %v", err)
	return teachingError(c)
}

// markCorrectable tells the page which questions the caller may correct.
func markCorrectable(c *fiber.Ctx, tx *sql.Tx, items []*responseItem, banks map[int]*responseBank) error {
	allowed, running := map[int]bool{}, map[int]bool{}
	for id := range banks {
		a, err := readPackageAccess(c, tx, id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		allowed[id], running[id] = err == nil && !a.Viewer, err == nil && a.Locked
	}
	for _, item := range items {
		item.CanLabel = allowed[item.PackageID] && !running[item.PackageID] && item.BankPosition > 0
		if !item.CanLabel {
			item.Suggestion = ""
		}
		item.CanCorrect = allowed[item.PackageID] && item.BankPosition > 0 && item.QuestionType != "essayQuestion" && item.Total > 0
	}
	return nil
}
