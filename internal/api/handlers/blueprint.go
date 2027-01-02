package handlers

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/blueprint"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// Keep the package editor behind the same gate as access to the question bank.
// The separate results endpoint only enriches already authorized items.
func RegisterBlueprintRoutes(r fiber.Router, adminOnly fiber.Handler) {
	const path = "/admin/soal-packages/:id/blueprint"
	r.Get(path, adminOnly, loadBlueprint, getBlueprint)
	r.Put(path, adminOnly, saveBlueprint)
	r.Get(path+"/template", adminOnly, loadBlueprint, templateBlueprint)
	r.Get(path+"/document", adminOnly, loadBlueprint, documentBlueprint)
	r.Post(path+"/preview", adminOnly, loadBlueprint, previewBlueprint)
}

type blueprintLabels = blueprint.Labels

type blueprintQuestion struct {
	ID       string `json:"question_id"`
	Position int    `json:"bank_position"`
	Text     string `json:"question_text"`
	Group    string `json:"group_name"`
	Type     string `json:"question_type"`
	blueprintLabels
	// What a teacher answered to the last suggestion from results.
	Decision *blueprint.Decision `json:"decision,omitempty"`
	// Labels of this question before it was edited in a replacement, until reviewed.
	Suggestion *blueprintLabels `json:"suggestion,omitempty"`
}

type blueprintDocument struct {
	Revision            string              `json:"revision"`
	Version             int                 `json:"version"`
	BlueprintLocked     bool                `json:"blueprint_locked,omitempty"`
	Viewer              bool                `json:"viewer,omitempty"`
	Questions           []blueprintQuestion `json:"questions"`
	byID                map[string]int
	tenantID, packageID int
	name                string
}

func blueprintRevision(tenantID, id int, uuid, checksum, hash string) string {
	return blueprint.Revision(int64(tenantID), int64(id), uuid, checksum, hash)
}

var errBlueprintUnavailable = errors.New("bank unavailable")
var errBlueprintPackage = errors.New("bad package")

func readBlueprint(c *fiber.Ctx, tx *sql.Tx) (*blueprintDocument, error) {
	c.Set("Cache-Control", "no-store")
	tenantID, _ := c.Locals("tenant_id").(int)
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 || tenantID <= 0 {
		return nil, errBlueprintPackage
	}
	access, err := readPackageAccess(c, tx, id)
	if err != nil {
		return nil, err
	}
	d := &blueprintDocument{tenantID: tenantID, packageID: id, byID: map[string]int{}, BlueprintLocked: access.Locked || access.Viewer, Viewer: access.Viewer}
	var key, uuid, checksum string
	ctx := c.UserContext()
	err = tx.QueryRowContext(ctx, `SELECT nama,package_uuid,COALESCE(checksum,''),COALESCE(answer_key,'') FROM soal_package WHERE tenant_id=? AND id=? AND deleted_at IS NULL`, tenantID, id).Scan(&d.name, &uuid, &checksum, &key)
	if err != nil {
		return nil, err
	}
	if len(key) > maxAnalysisKeyBytes {
		return nil, errBlueprintUnavailable
	}
	source, err := ispring.ReadKey(key)
	if err != nil || source == nil || len(source.Questions) == 0 || len(source.Questions) > maxAnalysisItems {
		return nil, errBlueprintUnavailable
	}
	bank := newResponseBank(id, d.name, *source)
	if bank == nil {
		return nil, errBlueprintUnavailable
	}
	d.Revision = blueprintRevision(tenantID, id, uuid, checksum, submission.PayloadHash(key))
	var raw string
	var labels map[string]blueprint.Record
	err = tx.QueryRowContext(ctx, `SELECT version,labels FROM question_blueprint WHERE tenant_id=? AND package_id=? AND revision=?`, tenantID, id, d.Revision).Scan(&d.Version, &raw)
	if err == nil {
		if err := json.Unmarshal([]byte(raw), &labels); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	suggestions, err := readSuggestions(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	for i, q := range source.Questions {
		item := bank.items[q.ID]
		d.byID[q.ID] = i
		d.Questions = append(d.Questions, blueprintQuestion{ID: q.ID, Position: i + 1, Text: item.Text, Type: item.QuestionType, Group: item.GroupName, blueprintLabels: labels[q.ID].Labels, Decision: labels[q.ID].Decision})
		if old, ok := suggestions[q.ID]; ok && fills(old, labels[q.ID].Labels) {
			d.Questions[i].Suggestion = &old
		}
	}
	return d, nil
}

func blueprintFailure(c *fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, errTeachingViewer):
		return utils.ErrorResponse(c, 403, "Kisi-kisi hanya bisa diubah oleh guru pembuat soal dan admin.")
	case errors.Is(err, errTeachingLock):
		return utils.ErrorResponse(c, 409, "Kisi-kisi belum bisa diubah selama ujian berlangsung atau tugas mengajar berubah.")
	case errors.Is(err, errBlueprintPackage):
		return utils.ErrorResponse(c, 400, "Paket tidak valid.")
	case errors.Is(err, sql.ErrNoRows):
		return utils.ErrorResponse(c, 404, "Paket tidak ditemukan.")
	case errors.Is(err, errBlueprintUnavailable):
		return utils.ErrorResponse(c, 422, "Daftar soal paket ini tidak dapat dipastikan.")
	case errors.Is(err, errBlueprintSize):
		return utils.ErrorResponse(c, 413, "Kisi-kisi terlalu besar untuk satu paket.")
	default:
		return utils.ErrorResponse(c, 500, "Kisi-kisi tidak dapat diproses.")
	}
}

// Release the read transaction before processing any uploaded file or generating Excel.
func loadBlueprint(c *fiber.Ctx) error {
	tx, err := db.DB.BeginTx(c.UserContext(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return blueprintFailure(c, err)
	}
	defer tx.Rollback()
	d, err := readBlueprint(c, tx)
	if err != nil {
		return blueprintFailure(c, err)
	}
	if err := tx.Commit(); err != nil {
		return blueprintFailure(c, err)
	}
	c.Locals("question_blueprint", d)
	return c.Next()
}

func getBlueprint(c *fiber.Ctx) error {
	return utils.SuccessResponse(c, c.Locals("question_blueprint"), "Kisi-kisi")
}

type blueprintEdit struct {
	Revision string `json:"revision"`
	Version  *int   `json:"version"`
	Changes  []struct {
		ID        string  `json:"question_id"`
		Material  *string `json:"material"`
		TP        *string `json:"tp"`
		Indicator *string `json:"indicator"`
		// What is absent stays as it is.
		Level      *string `json:"level"`
		Difficulty *string `json:"difficulty"`
		Solo       *string `json:"solo"`
	} `json:"changes"`
}

// Manual, bulk and approved import edits have exactly the same semantics: only
// listed IDs are replaced, and deliberately empty values clear one ID.
func saveBlueprint(c *fiber.Ctx) error {
	var edit blueprintEdit
	dec := json.NewDecoder(bytes.NewReader(c.Body()))
	dec.DisallowUnknownFields()
	if dec.Decode(&edit) != nil || dec.Decode(new(any)) != io.EOF || edit.Version == nil || edit.Revision == "" || len(edit.Changes) == 0 || len(edit.Changes) > maxAnalysisItems {
		return utils.ErrorResponse(c, 400, "Periksa kembali perubahan kisi-kisi.")
	}
	ctx := c.UserContext()
	tx, err := db.DB.BeginTx(ctx, nil)
	if err != nil {
		return blueprintFailure(c, err)
	}
	defer tx.Rollback()
	d, err := readBlueprint(c, tx)
	if err != nil {
		return blueprintFailure(c, err)
	}
	conflict := func() error {
		return utils.ErrorResponse(c, 409, "Paket atau kisi-kisi sudah berubah. Muat ulang sebelum menyimpan.")
	}
	owner, err := teachingBlueprintCheck(c, tx, d.packageID, true)
	if err != nil {
		return blueprintFailure(c, err)
	}
	if d.Revision != edit.Revision || d.Version != *edit.Version {
		return conflict()
	}
	suggestions, err := readSuggestions(ctx, tx, d.packageID)
	if err != nil {
		return blueprintFailure(c, err)
	}
	seen := map[string]bool{}
	dirty, reviewed := false, false
	for _, change := range edit.Changes {
		i, ok := d.byID[change.ID]
		if !ok || seen[change.ID] || change.Material == nil || change.TP == nil || change.Indicator == nil {
			return utils.ErrorResponse(c, 400, "Ada soal yang tidak dikenal, berulang, atau belum lengkap.")
		}
		seen[change.ID] = true
		labels := d.Questions[i].blueprintLabels
		labels.Material, labels.TP, labels.Indicator = *change.Material, *change.TP, *change.Indicator
		for _, v := range []struct{ to, from *string }{{&labels.Level, change.Level}, {&labels.Difficulty, change.Difficulty}, {&labels.Solo, change.Solo}} {
			if v.from != nil {
				*v.to = *v.from
			}
		}
		if !labels.Clean() {
			return utils.ErrorResponse(c, 400, blueprintProblem(labels))
		}
		if d.Questions[i].blueprintLabels != labels {
			if labels.Difficulty != d.Questions[i].Difficulty {
				d.Questions[i].Decision = nil // the answer was about another label
			}
			d.Questions[i].blueprintLabels = labels
			dirty = true
			// Whoever edits one question has seen its old labels: what stays blank is blank on purpose.
			if old, waiting := suggestions[change.ID]; waiting && (len(edit.Changes) == 1 || !fills(old, labels)) {
				delete(suggestions, change.ID)
				d.Questions[i].Suggestion, reviewed = nil, true
			}
		}
	}
	if dirty {
		if err := d.store(c, tx, owner); errors.Is(err, errBlueprintChanged) {
			return conflict()
		} else if err != nil {
			return blueprintFailure(c, err)
		}
	}
	if reviewed {
		raw, err := json.Marshal(suggestions)
		if err == nil {
			_, err = tx.ExecContext(ctx, `UPDATE teaching_replacement SET suggestions=? WHERE new_package_id=? AND status='done'`, string(raw), d.packageID)
		}
		if err != nil {
			return blueprintFailure(c, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return blueprintFailure(c, err)
	}
	return utils.SuccessResponse(c, d, "Kisi-kisi tersimpan.")
}

var errBlueprintChanged = errors.New("blueprint changed")
var errBlueprintSize = errors.New("blueprint too large")

// store writes every label as the next version and tells the owner when an admin did it.
func (d *blueprintDocument) store(c *fiber.Ctx, tx *sql.Tx, owner int) error {
	ctx := c.UserContext()
	labels := map[string]blueprint.Record{}
	for _, q := range d.Questions {
		if q.blueprintLabels != (blueprintLabels{}) || q.Decision != nil {
			labels[q.ID] = blueprint.Record{Labels: q.blueprintLabels, Decision: q.Decision}
		}
	}
	raw, err := json.Marshal(labels)
	if err != nil {
		return err
	}
	if len(raw) > maxAnalysisKeyBytes {
		return errBlueprintSize
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO question_blueprint(package_id,tenant_id,revision,version,labels) VALUES(?,?,?,?,?)
  ON CONFLICT(package_id,tenant_id,revision) DO UPDATE SET labels=excluded.labels, version=excluded.version
  WHERE question_blueprint.version=?`, d.packageID, d.tenantID, d.Revision, d.Version+1, string(raw), d.Version)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.Join(errBlueprintChanged, err)
	}
	d.Version++
	if owner != 0 {
		return teachingEvent(ctx, tx, c, owner, "blueprint", nil, d.packageID, d.Version)
	}
	return nil
}
