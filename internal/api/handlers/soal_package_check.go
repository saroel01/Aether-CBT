package handlers

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// CheckSoalPackage checks any stored package of the tenant (admin).
func CheckSoalPackage(c *fiber.Ctx) error { return checkStoredPackage(c) }

// checkStoredPackage checks an already uploaded package again and records the counts. It
// never deletes: an older package may already belong to an exam. Access follows the
// blueprint rules, so a teacher only reaches packages of an active teaching assignment.
func checkStoredPackage(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	tenant, _, _ := teachingActor(c)
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Paket tidak valid.")
	}
	uuid, err := storedPackageUUID(c, tenant, id)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, fiber.StatusNotFound, "Paket tidak ditemukan.")
	}
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Paket belum dapat diperiksa. Coba lagi.")
	}
	slug, err := tenantSlug(tenant)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Paket belum dapat diperiksa. Coba lagi.")
	}
	key, err := storedKey(c.UserContext(), db.DB, id)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Paket belum dapat diperiksa. Coba lagi.")
	}
	report, err := soalpkg.CheckPackage(filepath.Join(soalStorageDir, slug, uuid), key.EssayPoints())
	if errors.Is(err, os.ErrNotExist) {
		return utils.ErrorResponse(c, fiber.StatusNotFound, "Berkas paket tidak ada di server. Unggah ulang paket ini.")
	}
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Paket belum dapat diperiksa. Coba lagi.")
	}
	if _, err := db.DB.ExecContext(c.UserContext(), `UPDATE soal_package SET check_errors=?,check_warnings=? WHERE id=? AND tenant_id=?`,
		report.ErrorCount, report.WarningCount, id, tenant); err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Hasil pengecekan belum dapat disimpan. Coba lagi.")
	}
	return utils.SuccessResponse(c, report, "Paket selesai diperiksa.")
}

func storedPackageUUID(c *fiber.Ctx, tenant, id int) (string, error) {
	tx, err := db.DB.BeginTx(c.UserContext(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := teachingBlueprintCheck(c, tx, id, false); err != nil {
		return "", err
	}
	var uuid string
	err = tx.QueryRowContext(c.UserContext(), `SELECT package_uuid FROM soal_package WHERE id=? AND tenant_id=? AND deleted_at IS NULL`, id, tenant).Scan(&uuid)
	return uuid, err
}
