package handlers

import (
	"bytes"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/handoff"
	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/utils"
)

func validHandoffHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	b, err := hex.DecodeString(s)
	return err == nil && hex.EncodeToString(b) == s
}

func abandonPreparation(c *fiber.Ctx) error {
	sid, err := c.ParamsInt("id")
	var req struct {
		Peer     string `json:"peer_id"`
		Transfer string `json:"transfer_id"`
	}
	if err != nil || sid <= 0 || c.Get("Content-Encoding") != "" || len(c.BodyRaw()) > 4096 || json.Unmarshal(c.BodyRaw(), &req) != nil || !validHandoffHex(req.Peer, 64) || !validHandoffHex(req.Transfer, 32) {
		return utils.ErrorResponse(c, 400, "Pilih persiapan yang akan dibatalkan.")
	}
	tenant := c.Locals("tenant_id").(int)
	ctx := c.UserContext()
	h := service.Handoff{ID: req.Transfer, SessionID: int64(sid), TenantID: int64(tenant), PeerID: req.Peer}
	err = db.DB.QueryRowContext(ctx, `SELECT snapshot_digest FROM exam_handoff
  WHERE id=? AND tenant_id=? AND session_id=? AND peer_id=? AND direction='source' AND state='prepared'`, req.Transfer, tenant, sid, req.Peer).Scan(&h.SnapshotDigest)
	// The lifecycle checks the state and exact identity again atomically in
	// case a competing acknowledgement committed after our first read.
	if err == nil {
		err = (service.HandoffLifecycle{DB: db.DB}).Abandon(ctx, h)
	}
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, service.ErrHandoffConflict) {
		return utils.ErrorResponse(c, 409, "Persiapan sudah berubah atau izin telah diterbitkan. Muat ulang gelombang.")
	}
	if err != nil {
		return handoffIdentityError(c)
	}
	return utils.SuccessResponse(c, fiber.Map{"status": "abandoned", "session_id": sid}, "Persiapan dibatalkan.")
}

type handoffUpload struct {
	kind, peer string
	session    int64
	wire       []byte
}

var invalidHandoffUpload = errors.New("invalid handoff upload")

// Parse the only binary field directly from the bounded stream. Reject repeated
// and unknown fields, missing local scopes, or attempts to let a file choose
// its own peer, session or operation. Never accept form/query fallbacks.
func readHandoffUpload(c *fiber.Ctx) (handoffUpload, error) {
	var x handoffUpload
	if c.Request().IsBodyStream() {
		c.Context().SetConnectionClose()
	}
	header := &c.Request().Header
	length := header.ContentLength()
	media, params, err := mime.ParseMediaType(c.Get("Content-Type"))
	if length <= 0 || length > handoff.MaxEnvelope+(64<<10) || err != nil || media != "multipart/form-data" ||
		params["boundary"] == "" || c.Get("Content-Encoding") != "" {
		return x, invalidHandoffUpload
	}
	stream := c.Request().BodyStream()
	if stream == nil {
		stream = bytes.NewReader(c.BodyRaw())
	}
	reader := multipart.NewReader(io.LimitReader(stream, int64(length)), params["boundary"])
	seen := map[string]bool{}
	for {
		p, err := reader.NextRawPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return x, invalidHandoffUpload
		}
		key := p.FormName()
		if seen[key] || p.Header.Get("Content-Transfer-Encoding") != "" {
			return x, invalidHandoffUpload
		}
		seen[key] = true
		if key == "file" {
			if p.FileName() == "" {
				return x, invalidHandoffUpload
			}
			x.wire, err = io.ReadAll(io.LimitReader(p, int64(handoff.MaxEnvelope)+1))
			if err != nil || len(x.wire) == 0 || len(x.wire) > handoff.MaxEnvelope {
				return x, invalidHandoffUpload
			}
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(p, 65))
		if err != nil || len(raw) == 0 || len(raw) > 64 || p.FileName() != "" {
			return x, invalidHandoffUpload
		}
		switch key {
		case "kind":
			x.kind = string(raw)
		case "peer_id":
			x.peer = string(raw)
		case "session_id":
			x.session, err = strconv.ParseInt(string(raw), 10, 64)
			if err != nil || x.session <= 0 {
				return x, invalidHandoffUpload
			}
		default:
			return x, invalidHandoffUpload
		}
	}
	if !seen["file"] || !validHandoffHex(x.peer, 64) {
		return x, invalidHandoffUpload
	}
	switch x.kind {
	case handoff.Exam:
		if x.session != 0 {
			return x, invalidHandoffUpload
		}
	case handoff.Acknowledgement, handoff.Activation, handoff.Results, handoff.Documents:
		if x.session == 0 {
			return x, invalidHandoffUpload
		}
	default:
		return x, invalidHandoffUpload
	}
	return x, nil
}

func handoffTransferError(c *fiber.Ctx, err error) error {
	if errors.Is(err, service.ErrHandoffConflict) {
		msg := "Berkas tidak sesuai dengan server, gelombang, atau tahap yang dipilih."
		if reason, ok := strings.CutPrefix(err.Error(), service.ErrHandoffConflict.Error()+": "); ok && reason != "cannot transition authority" && !strings.ContainsAny(reason, "\n\r") {
			msg = "Serah terima tertahan: " + reason + "."
		}
		return utils.ErrorResponse(c, 409, msg)
	}
	return utils.ErrorResponse(c, 422, "Berkas belum dapat diproses. Periksa server pasangan, gelombang, dan berkas yang dipilih.")
}

func exportHandoff(coordinator service.HandoffCoordinator, action string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		sid, err := c.ParamsInt("id")
		var req struct {
			Peer string `json:"peer_id"`
		}
		if err != nil || sid <= 0 || c.Get("Content-Encoding") != "" || len(c.BodyRaw()) > 4096 || json.Unmarshal(c.BodyRaw(), &req) != nil || !validHandoffHex(req.Peer, 64) {
			return utils.ErrorResponse(c, 400, "Pilih gelombang dan server pasangan.")
		}
		tenant := c.Locals("tenant_id").(int)
		wire, err := coordinator.Export(c.UserContext(), int64(tenant), int64(sid), req.Peer, action)
		if err != nil {
			return handoffTransferError(c, err)
		}
		prefix := map[string]string{"prepare": "Ujian", "receipt": "Bukti", "activate": "Izin", "return": "Hasil"}
		filename := prefix[action] + "-" + strconv.Itoa(sid) + "-" + req.Peer[:8] + ".aether"
		c.Set("Content-Type", "application/octet-stream")
		c.Set("X-Content-Type-Options", "nosniff")
		c.Set("Content-Disposition", `attachment; filename="`+filename+`"`)
		return c.Send(wire)
	}
}

func importHandoff(coordinator service.HandoffCoordinator) fiber.Handler {
	return func(c *fiber.Ctx) error {
		upload, err := readHandoffUpload(c)
		if err != nil {
			return utils.ErrorResponse(c, 400, "Pilih satu berkas serah terima untuk tahap dan server yang sesuai.")
		}
		tenant := c.Locals("tenant_id").(int)
		var result service.HandoffImportResult
		if upload.kind == handoff.Documents {
			actor := c.Locals("user_id").(int)
			result, err = coordinator.ImportDocuments(c.UserContext(), int64(tenant), upload.session, int64(actor), upload.peer, upload.wire)
		} else {
			result, err = coordinator.Import(c.UserContext(), int64(tenant), upload.session, upload.peer, upload.kind, upload.wire)
		}
		if err != nil {
			return handoffTransferError(c, err)
		}
		return utils.SuccessResponse(c, result, "Serah terima diperiksa.")
	}
}
