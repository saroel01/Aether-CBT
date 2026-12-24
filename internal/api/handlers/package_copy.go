package handlers

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/models"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// packageCopy is a set of questions whose files are already copied. It becomes a package
// of its own with insert. Until that is committed, discard removes the files.
type packageCopy struct {
	tenant, source int
	slug, uuid     string
	kept           bool
}

// copyPackageFiles does the slow part, outside any write transaction.
func copyPackageFiles(ctx context.Context, tenant, source int) (*packageCopy, error) {
	p := &packageCopy{tenant: tenant, source: source}
	var original string
	err := db.DB.QueryRowContext(ctx, `SELECT t.slug,p.package_uuid FROM soal_package p JOIN tenants t ON t.id=p.tenant_id
 WHERE p.id=? AND p.tenant_id=? AND p.deleted_at IS NULL`, source, tenant).Scan(&p.slug, &original)
	if err != nil {
		return nil, err
	}
	p.uuid, err = soalpkg.CopyPackage(soalStorageDir, p.slug, original)
	return p, err
}

// insert stores the copy with the grading rules and the kisi-kisi of the original.
func (p *packageCopy) insert(ctx context.Context, tx *sql.Tx, name string, uploadedBy *int) (*models.SoalPackage, error) {
	pkg, err := repository.CopySoalPackageTx(tx, p.tenant, p.source, p.uuid, name, uploadedBy)
	if err != nil {
		return nil, err
	}
	var labels, checksum, key string
	err = tx.QueryRowContext(ctx, `SELECT b.labels,COALESCE(p.checksum,''),COALESCE(p.answer_key,'') FROM question_blueprint b JOIN soal_package p ON p.id=b.package_id
 WHERE b.package_id=? ORDER BY b.rowid DESC LIMIT 1`, p.source).Scan(&labels, &checksum, &key)
	if errors.Is(err, sql.ErrNoRows) {
		return pkg, nil
	}
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO question_blueprint(package_id,tenant_id,revision,version,labels) VALUES(?,?,?,1,?)`,
		pkg.ID, p.tenant, blueprintRevision(p.tenant, pkg.ID, p.uuid, checksum, submission.PayloadHash(key)), labels)
	return pkg, err
}

func (p *packageCopy) discard() {
	if p == nil || p.kept {
		return
	}
	if err := soalpkg.RemovePackage(soalStorageDir, p.slug, p.uuid); err != nil {
		log.Printf("[SOAL] remove unused copy %s: %v", p.uuid, err)
	}
}

// copyTeachingPackage gives a teacher their own copy of questions they may see, for other
// classes or another semester. The original and its results stay as they are.
func copyTeachingPackage(c *fiber.Ctx) error {
	var in struct {
		AssignmentIDs []int  `json:"assignment_ids"`
		Name          string `json:"name"`
	}
	if c.BodyParser(&in) != nil {
		return utils.ErrorResponse(c, 400, "Periksa kembali nama dan kelasnya.")
	}
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	switch {
	case in.Name == "" || len([]rune(in.Name)) > 120:
		return utils.ErrorResponse(c, 400, "Isi nama soal, paling panjang 120 huruf.")
	case len(in.AssignmentIDs) == 0:
		return utils.ErrorResponse(c, 400, "Pilih kelas yang akan memakai salinan ini.")
	}
	id, _ := c.ParamsInt("id")
	tenant, actor, role := teachingActor(c)
	ctx := c.UserContext()
	// Looked at before the files are copied, and again when the copy is stored.
	allowed := func(tx *sql.Tx) (maker teachingAssignment, grants []teachingAssignment, err error) {
		if _, err = readPackageAccess(c, tx, id); err != nil {
			return
		}
		if grants, err = teachingUploadGrants(ctx, tx, tenant, in.AssignmentIDs); err != nil {
			return
		}
		if maker, err = packageMaker(grants, actor, role, 0); err != nil {
			return
		}
		var subject int
		if err = tx.QueryRowContext(ctx, `SELECT subject_id FROM teaching_package WHERE package_id=?`, id).Scan(&subject); err == nil && subject != maker.SubjectID {
			err = errTeachingGrant
		}
		return
	}
	refuse := func(err error) error {
		switch {
		case errors.Is(err, sql.ErrNoRows), errors.Is(err, repository.ErrNotFound):
			return utils.ErrorResponse(c, 404, "Soal tidak ditemukan.")
		case errors.Is(err, errTeachingGrant):
			return utils.ErrorResponse(c, 403, "Pilih kelas yang Anda ajar dengan mata pelajaran dan semester yang sama.")
		}
		return teachingError(c)
	}
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return teachingError(c)
	}
	_, _, err = allowed(tx)
	_ = tx.Rollback()
	if err != nil {
		return refuse(err)
	}
	files, err := copyPackageFiles(ctx, tenant, id)
	if err != nil {
		log.Printf("[SOAL] copy package %d: %v", id, err)
		return refuse(err)
	}
	defer files.discard()
	if tx, err = db.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable}); err != nil {
		return teachingError(c)
	}
	defer tx.Rollback()
	maker, grants, err := allowed(tx)
	if err != nil {
		return refuse(err)
	}
	var admin *int
	if role != "teacher" {
		admin = &actor
	}
	pkg, err := files.insert(ctx, tx, in.Name, admin)
	if err != nil {
		return refuse(err)
	}
	if assignPackage(ctx, tx, c, pkg.ID, maker, grants) != nil || tx.Commit() != nil {
		return teachingError(c)
	}
	files.kept = true
	return utils.SuccessResponse(c, fiber.Map{"id": pkg.ID, "nama": pkg.Nama}, "Soal disalin.")
}
