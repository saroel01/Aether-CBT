package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// GetRooms returns all rooms in current tenant
func GetRooms(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)

	rows, err := db.DB.Query(`
		SELECT id, nama_ruang, created_at
		FROM ruang
		WHERE tenant_id = ? AND deleted_at IS NULL
	`, tenantID)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to fetch rooms")
	}
	defer rows.Close()

	type Room struct {
		ID        int    `json:"id"`
		NamaRuang string `json:"nama_ruang"`
		CreatedAt string `json:"created_at"`
	}

	var rooms []Room
	for rows.Next() {
		var r Room
		if err := rows.Scan(&r.ID, &r.NamaRuang, &r.CreatedAt); err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to read room")
		}
		rooms = append(rooms, r)
	}
	if err := rows.Err(); err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to iterate rooms")
	}

	return utils.SuccessResponse(c, rooms, "Rooms retrieved")
}

// Reject old clients explicitly: a room no longer creates a login.
func roomName(c *fiber.Ctx) string {
	var input struct {
		Name string `json:"nama_ruang"`
	}
	dec := json.NewDecoder(bytes.NewReader(c.Body()))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
		return ""
	}
	return strings.TrimSpace(input.Name)
}

func CreateRoom(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	nama := roomName(c)
	if nama == "" {
		return utils.ErrorResponse(c, 400, "Isi nama ruang saja.")
	}
	_, err := db.DB.Exec("INSERT INTO ruang (tenant_id,nama_ruang) VALUES (?,?)", tenantID, nama)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return utils.ErrorResponse(c, fiber.StatusConflict, "Nama ruang sudah digunakan.")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to create room")
	}

	return utils.SuccessResponse(c, nil, "Room created successfully")
}

func UpdateRoom(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid room ID")
	}

	nama := roomName(c)
	if nama == "" {
		return utils.ErrorResponse(c, 400, "Isi nama ruang saja.")
	}
	res, err := db.DB.Exec(`
		UPDATE ruang
		SET nama_ruang = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL
	`, nama, id, tenantID)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return utils.ErrorResponse(c, fiber.StatusConflict, "Nama ruang sudah digunakan.")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to update room")
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return utils.ErrorResponse(c, fiber.StatusNotFound, "Room not found")
	}
	return utils.SuccessResponse(c, nil, "Room updated successfully")
}

// DeleteRoom soft-deletes an exam room
func DeleteRoom(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)

	// Clause 2.18, 2.19: validate ID int, require deleted_at IS NULL, check RowsAffected
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid room ID")
	}

	res, err := db.DB.Exec(`
		UPDATE ruang 
		SET deleted_at = CURRENT_TIMESTAMP 
		WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL
	`, id, tenantID)

	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to delete room")
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to check room deletion")
	}
	if affected == 0 {
		return utils.ErrorResponse(c, fiber.StatusNotFound, "Room not found")
	}

	return utils.SuccessResponse(c, nil, "Room deleted successfully")
}
