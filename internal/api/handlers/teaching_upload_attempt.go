package handlers

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/utils"
)

type teachingUploadResult struct {
	ID   int    `json:"id"`
	Nama string `json:"nama"`
}

var errTeachingReplay = errors.New("teaching upload previously stored")
var errTeachingUploadChanged = errors.New("teaching upload already used for different input")

func validTeachingUploadAttempt(raw string) bool {
	if len(raw) != 32 {
		return false
	}
	key, err := hex.DecodeString(raw)
	return err == nil && hex.EncodeToString(key) == raw
}

func teachingUploadFingerprint(ids []int, name, checksum string) string {
	sorted := slices.Clone(ids)
	slices.Sort(sorted)
	input, _ := json.Marshal(struct {
		IDs      []int
		Name     string
		Checksum string
	}{sorted, name, checksum})
	return submission.PayloadHash(string(input))
}

func readTeachingUploadAttempt(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, tenant, actor int, role, attempt string) (teachingUploadResult, string, error) {
	query := `SELECT p.id,COALESCE(p.nama,''),u.fingerprint FROM teaching_upload_attempt u
	 JOIN teaching_package tp ON tp.package_id=u.package_id AND tp.tenant_id=u.tenant_id
	 JOIN soal_package p ON p.id=u.package_id AND p.tenant_id=u.tenant_id AND p.deleted_at IS NULL
	 WHERE u.tenant_id=? AND u.actor_id=? AND u.actor_role=? AND u.attempt=?`
	if role == "teacher" {
		query += " AND tp.teacher_id=u.actor_id AND NOT " + missingOwnerGrant
	}
	var result teachingUploadResult
	var fingerprint string
	err := q.QueryRowContext(ctx, query, tenant, actor, role, attempt).Scan(&result.ID, &result.Nama, &fingerprint)
	return result, fingerprint, err
}

func getTeachingUploadAttempt(c *fiber.Ctx) error {
	tenant, actor, role := teachingActor(c)
	key := c.Params("attempt")
	c.Set("Cache-Control", "private, no-store")
	if !validTeachingUploadAttempt(key) {
		return utils.ErrorResponse(c, 400, "Unggahan tidak valid.")
	}
	result, _, err := readTeachingUploadAttempt(c.UserContext(), db.DB, tenant, actor, role, key)
	if errors.Is(err, sql.ErrNoRows) {
		return utils.SuccessResponse(c, fiber.Map{"stored": false}, "Belum ada paket tersimpan untuk unggahan ini.")
	}
	if err != nil {
		return teachingError(c)
	}
	return utils.SuccessResponse(c, fiber.Map{"stored": true, "id": result.ID, "nama": result.Nama}, "Paket sudah tersimpan.")
}
