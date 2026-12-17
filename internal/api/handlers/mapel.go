package handlers

import (
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// GetMapel returns all subjects in current tenant along with how many active classes
// do not yet have this subject linked in their curriculum.
func GetMapel(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)

	rows, err := db.DB.Query(`
		SELECT m.id,
		       m.nama_mapel,
		       COALESCE(m.kode_mapel,''),
		       m.created_at,
		       (
		           SELECT COUNT(*)
		           FROM kelas k
		           WHERE k.tenant_id = m.tenant_id
		             AND k.deleted_at IS NULL
		             AND NOT EXISTS (
		                 SELECT 1 FROM kelas_mapel km
		                 WHERE km.kelas_id = k.id
		                   AND km.mapel_id = m.id
		                   AND km.is_active = TRUE
		             )
		       ) AS unlinked_class_count
		FROM mapel m
		WHERE m.tenant_id = ? AND m.deleted_at IS NULL
	`, tenantID)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to fetch subjects")
	}
	defer rows.Close()

	type Mapel struct {
		ID                 int    `json:"id"`
		NamaMapel          string `json:"nama_mapel"`
		KodeMapel          string `json:"kode_mapel"`
		UnlinkedClassCount int    `json:"unlinked_class_count"`
		CreatedAt          string `json:"created_at"`
	}

	mapels := []Mapel{}
	for rows.Next() {
		var m Mapel
		if err := rows.Scan(&m.ID, &m.NamaMapel, &m.KodeMapel, &m.CreatedAt, &m.UnlinkedClassCount); err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to read subject")
		}
		mapels = append(mapels, m)
	}
	if err := rows.Err(); err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to iterate subjects")
	}

	return utils.SuccessResponse(c, mapels, "Subjects retrieved")
}

// CreateMapel creates a new subject
func CreateMapel(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)

	var req struct {
		NamaMapel string `json:"nama_mapel"`
		KodeMapel string `json:"kode_mapel"`
	}
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request")
	}

	_, err := db.DB.Exec(`
		INSERT INTO mapel (tenant_id, nama_mapel, kode_mapel) VALUES (?, ?, ?)
	`, tenantID, strings.TrimSpace(req.NamaMapel), strings.ToUpper(strings.TrimSpace(req.KodeMapel)))

	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return utils.ErrorResponse(c, fiber.StatusConflict, "Mata pelajaran sudah terdaftar")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to create subject")
	}

	return utils.SuccessResponse(c, nil, "Subject created successfully")
}

// UpdateMapel updates a subject's name and code.
func UpdateMapel(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid subject ID")
	}

	var req struct {
		NamaMapel string `json:"nama_mapel"`
		KodeMapel string `json:"kode_mapel"`
	}
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request")
	}
	nama := strings.TrimSpace(req.NamaMapel)
	kode := strings.ToUpper(strings.TrimSpace(req.KodeMapel))
	if nama == "" || kode == "" {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Nama dan kode mata pelajaran wajib diisi")
	}

	res, err := db.DB.Exec(`
		UPDATE mapel
		SET nama_mapel = ?, kode_mapel = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL
	`, nama, kode, id, tenantID)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return utils.ErrorResponse(c, fiber.StatusConflict, "Nama mata pelajaran sudah digunakan")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to update subject")
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return utils.ErrorResponse(c, fiber.StatusNotFound, "Subject not found")
	}
	return utils.SuccessResponse(c, nil, "Subject updated successfully")
}

// DeleteMapel soft-deletes a subject
func DeleteMapel(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)

	// Clause 2.18, 2.19: validate ID int, require deleted_at IS NULL, check RowsAffected
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid subject ID")
	}

	res, err := db.DB.Exec(`
		UPDATE mapel 
		SET deleted_at = CURRENT_TIMESTAMP 
		WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL
	`, id, tenantID)

	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to delete subject")
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to check subject deletion")
	}
	if affected == 0 {
		return utils.ErrorResponse(c, fiber.StatusNotFound, "Subject not found")
	}

	return utils.SuccessResponse(c, nil, "Subject deleted successfully")
}
