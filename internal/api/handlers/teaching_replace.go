package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"path/filepath"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/blueprint"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/utils"
)

var errPackageStarted = errors.New("package already used in an exam")
var errPackageTransfer = errors.New("package is part of an offline transfer")

// packageForChange returns the maker of a package the caller may change.
func packageForChange(c *fiber.Ctx, tx *sql.Tx, id int) (int, error) {
	a, err := readPackageAccess(c, tx, id)
	switch {
	case err != nil:
		return 0, err
	case a.Owner == 0:
		return 0, sql.ErrNoRows
	case a.Viewer:
		return 0, errTeachingViewer
	}
	var replaced, missing bool
	if err := tx.QueryRowContext(c.UserContext(), `SELECT `+packageReplaced+`,`+missingOwnerGrant+` FROM soal_package p JOIN teaching_package tp ON tp.package_id=p.id WHERE p.id=?`, id).Scan(&replaced, &missing); err != nil {
		return 0, err
	}
	if _, _, role := teachingActor(c); replaced || (role == "teacher" && missing) {
		return 0, errTeachingLock
	}
	return a.Owner, nil
}

// packageForReplacement also requires that no student has worked on the package.
func packageForReplacement(c *fiber.Ctx, tx *sql.Tx, id int) (int, error) {
	owner, err := packageForChange(c, tx, id)
	if err != nil {
		return 0, err
	}
	a, err := readPackageAccess(c, tx, id)
	switch {
	case err != nil:
		return 0, err
	case a.Started:
		return 0, errPackageStarted
	case a.Transferring:
		return 0, errPackageTransfer
	}
	return owner, nil
}

var errAbilitySwap = errors.New("a test of ability and other questions cannot take each other's place")
var errPracticeSwap = errors.New("practice and other questions cannot take each other's place")

// checkPracticeSwap refuses practice in place of other questions, or the other way round, for
// an exam that was planned: it runs in another way and counts differently.
func checkPracticeSwap(ctx context.Context, tx *sql.Tx, id int, summaryJSON string) error {
	var was, measured, used bool
	if err := tx.QueryRowContext(ctx, `SELECT `+practicePackage("p")+`,`+abilityPackage("p")+`,EXISTS(SELECT 1 FROM exam e WHERE e.soal_package_id=p.id AND e.deleted_at IS NULL) FROM soal_package p WHERE p.id=?`, id).Scan(&was, &measured, &used); err != nil {
		return err
	}
	var is struct {
		Steps   bool
		Ability *struct{}
	}
	if summaryJSON != "" {
		if err := json.Unmarshal([]byte(summaryJSON), &is); err != nil {
			return err
		}
	}
	if used && was != is.Steps {
		return errPracticeSwap
	}
	if used && measured != (is.Ability != nil) {
		return errAbilitySwap
	}
	return nil
}

func packageChangeError(c *fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return utils.ErrorResponse(c, 404, "Soal tidak ditemukan.")
	case errors.Is(err, errTeachingViewer):
		return utils.ErrorResponse(c, 403, "Hanya guru pembuat soal dan admin yang bisa mengubah soal ini.")
	case errors.Is(err, errPackageStarted):
		return utils.ErrorResponse(c, 409, "Ujian dengan soal ini sudah dimulai, jadi soalnya tidak bisa diganti lagi. Setelah ujian selesai, soal yang salah bisa dikoreksi nilainya di Analisis soal.")
	case errors.Is(err, errAbilitySwap):
		return utils.ErrorResponse(c, 409, "Soal ini sudah dipakai di jadwal. Tes kemampuan dan soal biasa tidak bisa saling menggantikan. Unggah sebagai soal baru.")
	case errors.Is(err, errPracticeSwap):
		return utils.ErrorResponse(c, 409, "Soal ini sudah dijadwalkan. Kuis latihan dan soal biasa tidak bisa saling menggantikan. Unggah sebagai soal baru, lalu buat jadwal baru.")
	case errors.Is(err, errPackageTransfer):
		return utils.ErrorResponse(c, 409, "Soal ini sedang disiapkan untuk ujian tanpa internet. Batalkan dulu serah terimanya sebelum mengganti soal.")
	case errors.Is(err, errTeachingLock):
		return utils.ErrorResponse(c, 409, "Soal atau tugas mengajar sudah berubah. Muat ulang halaman ini.")
	}
	return teachingError(c)
}

type replacementSummary struct {
	Same    int `json:"same"`
	Changed int `json:"changed"`
	New     int `json:"new"`
	Removed int `json:"removed"`
	// Kisi-kisi that moves over by itself, and that waits for review.
	Carried   int `json:"carried"`
	Suggested int `json:"suggested"`
	Exams     int `json:"exams"`
}

type packageReplacement struct {
	ID        int64                   `json:"id"`
	Name      string                  `json:"nama"`
	Warnings  int                     `json:"check_warnings"`
	Summary   replacementSummary      `json:"summary"`
	Questions []soalpkg.QuestionMatch `json:"questions"`
}

// storedMetadata keeps the answer key, which SoalPackageInput never serializes.
type storedMetadata struct {
	repository.SoalPackageInput
	AnswerKey string `json:"answer_key"`
}

// stagePackageReplacement stores a corrected export and reports what would change. The
// exams keep the old questions until the caller confirms.
func stagePackageReplacement(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	tenant, actor, role := teachingActor(c)
	id, _ := c.ParamsInt("id")
	check := func() (uuid, name string, err error) {
		tx, err := db.DB.BeginTx(c.UserContext(), &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return "", "", err
		}
		defer tx.Rollback()
		if _, err := packageForReplacement(c, tx, id); err != nil {
			return "", "", err
		}
		err = tx.QueryRowContext(c.UserContext(), `SELECT package_uuid,nama FROM soal_package WHERE id=?`, id).Scan(&uuid, &name)
		return uuid, name, err
	}
	oldUUID, oldName, err := check()
	if err != nil {
		return packageChangeError(c, err)
	}
	file, err := c.FormFile("file")
	if err != nil || !strings.EqualFold(filepath.Ext(file.Filename), ".zip") {
		return utils.ErrorResponse(c, 400, "Pilih berkas ZIP dari iSpring.")
	}
	if soalUploadLimits.MaxBytes > 0 && file.Size > soalUploadLimits.MaxBytes {
		return utils.ErrorResponse(c, fiber.StatusRequestEntityTooLarge, "Ukuran berkas terlalu besar.")
	}
	in, slug, handled := receiveSoalPackage(c, file, "")
	if in == nil {
		return handled
	}
	keep := false
	defer func() {
		if !keep {
			_ = soalpkg.RemovePackage(soalStorageDir, slug, in.PackageUUID)
		}
	}()
	if strings.TrimSpace(c.FormValue("nama")) == "" {
		in.Nama = oldName // schedules and reports keep the name people know
	}
	if role != "teacher" {
		in.UploadedBy = &actor
	}
	questions, err := soalpkg.ComparePackages(filepath.Join(soalStorageDir, slug, oldUUID), filepath.Join(soalStorageDir, slug, in.PackageUUID))
	if err != nil {
		return utils.ErrorResponse(c, 422, "Soal lama dan soal baru tidak bisa dibandingkan. Unggah sebagai soal baru.")
	}
	metadata, err := json.Marshal(storedMetadata{*in, in.AnswerKeyJSON})
	if err != nil {
		return teachingError(c)
	}
	for i := range questions {
		questions[i].Text = blueprint.Preview(questions[i].Text)
	}
	report, err := json.Marshal(questions)
	if err != nil {
		return teachingError(c)
	}

	ctx := c.UserContext()
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return teachingError(c)
	}
	defer tx.Rollback()
	if _, err := packageForReplacement(c, tx, id); err != nil {
		return packageChangeError(c, err)
	}
	if err := checkPracticeSwap(ctx, tx, id, in.GradingSummaryJSON); err != nil {
		return packageChangeError(c, err)
	}
	// Someone may close the page without deciding. Drop what they left behind.
	stale, err := closePending(ctx, tx, `tenant_id=? AND (old_package_id=? OR created_at<datetime('now','-1 day'))`, tenant, id)
	if err != nil {
		return teachingError(c)
	}
	name, err := teachingActorName(ctx, tx, tenant, actor, role)
	if err != nil {
		return teachingError(c)
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO teaching_replacement(tenant_id,old_package_id,package_uuid,metadata,report,actor_role,actor_id,actor_name) VALUES(?,?,?,?,?,?,?,?)`,
		tenant, id, in.PackageUUID, string(metadata), string(report), role, actor, name)
	if err != nil {
		return teachingError(c)
	}
	out := packageReplacement{Name: in.Nama, Warnings: *in.CheckWarnings, Questions: questions}
	if out.ID, err = res.LastInsertId(); err != nil {
		return teachingError(c)
	}
	_, _, out.Summary, err = carryBlueprint(ctx, tx, id, questions, in.Labels)
	if err == nil {
		err = tx.QueryRowContext(ctx, `SELECT count(*) FROM exam WHERE tenant_id=? AND soal_package_id=? AND deleted_at IS NULL`, tenant, id).Scan(&out.Summary.Exams)
	}
	if err != nil || tx.Commit() != nil {
		return teachingError(c)
	}
	keep = true
	removePackageFiles(slug, stale)
	return utils.SuccessResponse(c, out, "Soal baru sudah diperiksa.")
}

// closePending cancels undecided replacements and returns the folders to delete.
func closePending(ctx context.Context, tx *sql.Tx, where string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `UPDATE teaching_replacement SET status='cancelled',finished_at=CURRENT_TIMESTAMP,metadata=''
 WHERE status='pending' AND `+where+` RETURNING package_uuid`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var uuid string
		if err := rows.Scan(&uuid); err != nil {
			return nil, err
		}
		out = append(out, uuid)
	}
	return out, rows.Err()
}

func removePackageFiles(slug string, uuids []string) {
	for _, uuid := range uuids {
		if err := soalpkg.RemovePackage(soalStorageDir, slug, uuid); err != nil {
			log.Printf("[SOAL] remove unused package %s: %v", uuid, err)
		}
	}
}

func teachingActorName(ctx context.Context, tx *sql.Tx, tenant, actor int, role string) (string, error) {
	q := `SELECT COALESCE(NULLIF(trim(full_name),''),username) FROM users WHERE id=? AND (tenant_id=? OR role='superadmin')`
	if role == "teacher" {
		q = `SELECT name FROM teacher_account WHERE id=? AND tenant_id=?`
	}
	var name string
	err := tx.QueryRowContext(ctx, q, actor, tenant).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "Admin", nil
	}
	return name, err
}

// carryBlueprint moves the labels of unchanged questions. Labels of edited questions are
// only suggested, because the edit may have changed what the question measures.
func carryBlueprint(ctx context.Context, tx *sql.Tx, oldID int, questions []soalpkg.QuestionMatch, fresh map[string]blueprintLabels) (labels map[string]blueprint.Record, suggestions map[string]blueprintLabels, sum replacementSummary, err error) {
	labels, suggestions = map[string]blueprint.Record{}, map[string]blueprintLabels{}
	old := map[string]blueprint.Record{}
	var raw string
	err = tx.QueryRowContext(ctx, `SELECT labels FROM question_blueprint WHERE package_id=? ORDER BY rowid DESC LIMIT 1`, oldID).Scan(&raw)
	if err == nil {
		err = json.Unmarshal([]byte(raw), &old)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return
	}
	waiting, err := readSuggestions(ctx, tx, oldID)
	if err != nil {
		return
	}
	for _, q := range questions {
		label, known := old[q.OldID]
		if !known {
			label.Labels = waiting[q.OldID] // still not reviewed after an earlier replacement
		}
		filled, own := label.Labels != (blueprintLabels{}), fresh[q.ID]
		switch q.Status {
		case soalpkg.QuestionSame:
			sum.Same++
			if filled && known {
				// What a teacher wrote here wins; the new file only fills what is blank.
				label.Fill(own)
				labels[q.ID] = label
				sum.Carried++
				own = blueprintLabels{}
			} else if fills(label.Labels, own) {
				suggestions[q.ID] = label.Labels
			}
		case soalpkg.QuestionChanged:
			sum.Changed++
			if fills(label.Labels, own) {
				suggestions[q.ID] = label.Labels
			}
		case soalpkg.QuestionNew:
			sum.New++
		case soalpkg.QuestionRemoved:
			sum.Removed++
		}
		if own != (blueprintLabels{}) {
			labels[q.ID] = blueprint.Record{Labels: own}
		}
	}
	sum.Suggested = len(suggestions)
	return
}

// fills tells whether old labels say something where the current ones are blank.
func fills(old, current blueprintLabels) bool {
	more := current
	more.Fill(old)
	return more != current
}

func readSuggestions(ctx context.Context, tx *sql.Tx, packageID int) (map[string]blueprintLabels, error) {
	var raw string
	out := map[string]blueprintLabels{}
	err := tx.QueryRowContext(ctx, `SELECT suggestions FROM teaching_replacement WHERE new_package_id=? AND status='done'`, packageID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	return out, json.Unmarshal([]byte(raw), &out)
}

// confirmPackageReplacement moves every exam to the new questions at once, or none.
func confirmPackageReplacement(c *fiber.Ctx) error {
	tenant, _, _ := teachingActor(c)
	id, _ := c.ParamsInt("id")
	replacement, _ := c.ParamsInt("replacement")
	ctx := c.UserContext()
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return teachingError(c)
	}
	defer tx.Rollback()
	if _, err := packageForReplacement(c, tx, id); err != nil {
		return packageChangeError(c, err)
	}
	var metadata, report string
	err = tx.QueryRowContext(ctx, `SELECT metadata,report FROM teaching_replacement WHERE id=? AND tenant_id=? AND old_package_id=? AND status='pending'`, replacement, tenant, id).Scan(&metadata, &report)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, 409, "Unggahan ini sudah tidak berlaku. Unggah lagi soal barunya.")
	}
	var in storedMetadata
	var questions []soalpkg.QuestionMatch
	if err != nil || json.Unmarshal([]byte(metadata), &in) != nil || json.Unmarshal([]byte(report), &questions) != nil {
		return teachingError(c)
	}
	in.AnswerKeyJSON = in.AnswerKey
	if err := checkPracticeSwap(ctx, tx, id, in.GradingSummaryJSON); err != nil {
		return packageChangeError(c, err)
	}
	labels, suggestions, summary, err := carryBlueprint(ctx, tx, id, questions, in.Labels)
	if err != nil {
		return teachingError(c)
	}
	in.Labels = nil // merged above
	pkg, err := repository.CreateSoalPackageTx(tx, tenant, in.SoalPackageInput)
	if err != nil {
		return teachingError(c)
	}
	waiting, err := json.Marshal(suggestions)
	if err != nil {
		return teachingError(c)
	}
	type step struct {
		query string
		args  []any
	}
	steps := []step{
		{`INSERT INTO teaching_package(package_id,tenant_id,teacher_id,subject_id,academic_year,semester)
 SELECT ?,tenant_id,teacher_id,subject_id,academic_year,semester FROM teaching_package WHERE package_id=?`, []any{pkg.ID, id}},
		{`INSERT INTO teaching_package_class(package_id,class_id,assignment_id) SELECT ?,class_id,assignment_id FROM teaching_package_class WHERE package_id=?`, []any{pkg.ID, id}},
		{`UPDATE teaching_replacement SET status='done',new_package_id=?,suggestions=?,metadata='',finished_at=CURRENT_TIMESTAMP WHERE id=?`, []any{pkg.ID, string(waiting), replacement}},
		{`UPDATE exam SET soal_package_id=?,updated_at=CURRENT_TIMESTAMP WHERE tenant_id=? AND soal_package_id=?`, []any{pkg.ID, tenant, id}},
		// Open requests to swap invigilators name the questions of their exam.
		{`UPDATE staffing_change SET package_id=? WHERE tenant_id=? AND package_id=? AND status IN ('pending_teacher','pending_admin')`, []any{pkg.ID, tenant, id}},
		{`UPDATE staffing_change_exchange SET package_id=? WHERE package_id=? AND change_id IN (SELECT id FROM staffing_change WHERE tenant_id=? AND status IN ('pending_teacher','pending_admin'))`, []any{pkg.ID, id, tenant}},
	}
	if len(labels) > 0 {
		raw, err := json.Marshal(labels)
		if err != nil {
			return teachingError(c)
		}
		revision := blueprintRevision(tenant, pkg.ID, in.PackageUUID, *in.Checksum, submission.PayloadHash(in.AnswerKeyJSON))
		steps = append(steps, step{`INSERT INTO question_blueprint(package_id,tenant_id,revision,version,labels) VALUES(?,?,?,1,?)`, []any{pkg.ID, tenant, revision, string(raw)}})
	}
	for _, s := range steps {
		if _, err := tx.ExecContext(ctx, s.query, s.args...); err != nil {
			if handled, response := teachingScheduleError(c, err); handled {
				return response
			}
			log.Printf("[SOAL] replace package %d: %v", id, err)
			return teachingError(c)
		}
	}
	if err := tx.Commit(); err != nil {
		return teachingError(c)
	}
	return utils.SuccessResponse(c, fiber.Map{"id": pkg.ID, "nama": pkg.Nama, "summary": summary}, "Soal sudah diganti.")
}

func cancelPackageReplacement(c *fiber.Ctx) error {
	tenant, _, _ := teachingActor(c)
	id, _ := c.ParamsInt("id")
	replacement, _ := c.ParamsInt("replacement")
	ctx := c.UserContext()
	slug, err := tenantSlug(tenant)
	if err != nil {
		return teachingError(c)
	}
	tx, err := db.DB.BeginTx(ctx, nil)
	if err != nil {
		return teachingError(c)
	}
	defer tx.Rollback()
	if _, err := packageForChange(c, tx, id); err != nil {
		return packageChangeError(c, err)
	}
	removed, err := closePending(ctx, tx, `tenant_id=? AND old_package_id=? AND id=?`, tenant, id, replacement)
	if err != nil || tx.Commit() != nil {
		return teachingError(c)
	}
	removePackageFiles(slug, removed)
	return utils.SuccessResponse(c, nil, "Penggantian soal dibatalkan.")
}
