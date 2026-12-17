package handlers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/utils"
)

func exportHandoffDocs(h service.HandoffCoordinator) fiber.Handler {
	return func(c *fiber.Ctx) error {
		session, err := c.ParamsInt("id")
		var in struct {
			Peer string `json:"peer_id"`
			Room int64  `json:"room_id"`
		}
		if err != nil || session <= 0 || c.Get("Content-Encoding") != "" || len(c.BodyRaw()) > 4096 ||
			json.Unmarshal(c.BodyRaw(), &in) != nil || !validHandoffHex(in.Peer, 64) || in.Room < 0 {
			return utils.ErrorResponse(c, 400, "Pilih gelombang dan server pasangan.")
		}
		tenant := c.Locals("tenant_id").(int)
		b, err := h.ExportDocuments(c.UserContext(), int64(tenant), int64(session), in.Room, in.Peer)
		if err != nil {
			return handoffTransferError(c, err)
		}
		c.Set("Content-Type", "application/octet-stream")
		c.Set("X-Content-Type-Options", "nosniff")
		c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="Dokumen-ujian-%d.aether"`, session))
		return c.Send(b)
	}
}

func listHandoffDocs(h service.HandoffCoordinator) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, err := c.ParamsInt("id")
		peer := c.Query("peer_id")
		if err != nil || id <= 0 || !validHandoffHex(peer, 64) {
			return utils.ErrorResponse(c, 400, "Pilih gelombang dan server pasangan.")
		}
		tenant := c.Locals("tenant_id").(int)
		list, err := h.ArchivedDocuments(c.UserContext(), int64(tenant), int64(id), peer)
		if err != nil {
			return handoffTransferError(c, err)
		}
		return utils.SuccessResponse(c, list, "Arsip dokumen.")
	}
}

func downloadHandoffDoc(h service.HandoffCoordinator) fiber.Handler {
	return func(c *fiber.Ctx) error {
		session, e := c.ParamsInt("id")
		id, err := c.ParamsInt("archive_id")
		if e != nil || err != nil || session <= 0 || id <= 0 {
			return docMissing(c)
		}
		tenant := c.Locals("tenant_id").(int)
		pdf, err := h.ArchivedDocumentPDF(c.UserContext(), int64(tenant), int64(session), int64(id))
		if errors.Is(err, sql.ErrNoRows) {
			return docMissing(c)
		}
		if err != nil {
			return handoffTransferError(c, err)
		}
		c.Set("Content-Type", "application/pdf")
		c.Set("X-Content-Type-Options", "nosniff")
		c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="Dokumen-ujian-%d.pdf"`, id))
		return c.Send(pdf)
	}
}
