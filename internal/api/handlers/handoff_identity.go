package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/handoff"
	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/utils"
)

type handoffCard struct {
	ID       string `json:"id"`
	Identity string `json:"identity,omitempty"`
	Name     string `json:"name"`
}

// ready must only be set when the complete transfer route set and authority
// guards are enabled. A single-server deployment creates no keys when disabled.
func RegisterHandoffRoutes(r fiber.Router, adminOnly fiber.Handler, ready bool, coordinator service.HandoffCoordinator) {
	gate := func(c *fiber.Ctx) error {
		c.Set("Cache-Control", "private, no-store")
		tenant, _ := c.Locals("tenant_id").(int)
		actor, _ := c.Locals("user_id").(int)
		if tenant <= 0 || actor <= 0 {
			return utils.ErrorResponse(c, 403, "Akun admin tidak tersedia.")
		}
		if !ready {
			if c.Method() == fiber.MethodGet {
				return utils.SuccessResponse(c, fiber.Map{"ready": false}, "Serah terima tidak aktif.")
			}
			c.Context().SetConnectionClose()
			return utils.ErrorResponse(c, 503, "Serah terima tidak aktif.")
		}
		return c.Next()
	}
	r.Get("/admin/handoff/identity", adminOnly, gate, getHandoffIdentity)
	r.Post("/admin/handoff/peers", adminOnly, gate, pairHandoffPeer)
	r.Post("/admin/handoff/sessions/:id/abandon", adminOnly, gate, abandonPreparation)
	r.Post("/admin/handoff/import", adminOnly, gate, importHandoff(coordinator))
	r.Post("/admin/handoff/sessions/:id/documents", adminOnly, gate, exportHandoffDocs(coordinator))
	r.Get("/admin/handoff/sessions/:id/documents", adminOnly, gate, listHandoffDocs(coordinator))
	r.Get("/admin/handoff/sessions/:id/documents/:archive_id", adminOnly, gate, downloadHandoffDoc(coordinator))
	for _, action := range []string{"prepare", "receipt", "activate", "return"} {
		r.Post("/admin/handoff/sessions/:id/"+action, adminOnly, gate, exportHandoff(coordinator, action))
	}
}

func handoffIdentityError(c *fiber.Ctx) error {
	return utils.ErrorResponse(c, 500, "Identitas server belum dapat dipastikan. Periksa konfigurasi server.")
}

func localHandoffCard(c *fiber.Ctx, tenant int) (handoffCard, error) {
	secret, _, err := service.HandoffKeys(c.UserContext(), db.DB, int64(tenant), "")
	if err != nil {
		return handoffCard{}, err
	}
	pub, err := handoff.PublicKey(secret)
	if err != nil {
		return handoffCard{}, err
	}
	id, err := handoff.Fingerprint(pub)
	return handoffCard{ID: id, Identity: pub, Name: c.Hostname()}, err
}

func getHandoffIdentity(c *fiber.Ctx) error {
	tenant := c.Locals("tenant_id").(int)
	card, err := localHandoffCard(c, tenant)
	if err != nil {
		return handoffIdentityError(c)
	}
	ctx := c.UserContext()
	tx, err := db.DB.BeginTx(ctx, nil)
	if err != nil {
		return handoffIdentityError(c)
	}
	defer tx.Rollback()

	peers := []handoffCard{}
	rows, err := tx.QueryContext(ctx, "SELECT id,name,public_key FROM exam_handoff_peer WHERE tenant_id=? ORDER BY name,id", tenant)
	if err != nil {
		return handoffIdentityError(c)
	}
	defer rows.Close()
	for rows.Next() {
		var peer handoffCard
		var pub string
		if err = rows.Scan(&peer.ID, &peer.Name, &pub); err != nil {
			return handoffIdentityError(c)
		}
		if hash, e := handoff.Fingerprint(pub); e != nil || hash != peer.ID || hash == card.ID {
			return handoffIdentityError(c)
		}
		peers = append(peers, peer)
	}
	if rows.Err() != nil {
		return handoffIdentityError(c)
	}
	sessions := []fiber.Map{}
	actions := map[string]string{"prepared": "prepare", "imported": "receipt", "assigned": "activate", "active": "return", "sealed": "return", "returned": ""}
	rows, err = tx.QueryContext(ctx, `SELECT session_id,peer_id,state,id,EXISTS(
		SELECT 1 FROM exam_handoff_document_plan p WHERE p.handoff_id=exam_handoff.id)
		FROM exam_handoff WHERE tenant_id=? AND state<>'abandoned' ORDER BY session_id`, tenant)
	if err != nil {
		return handoffIdentityError(c)
	}
	defer rows.Close()
	for rows.Next() {
		var sid int64
		var peerID, state, transferID string
		var docs bool
		if err = rows.Scan(&sid, &peerID, &state, &transferID, &docs); err != nil {
			return handoffIdentityError(c)
		}
		action, ok := actions[state]
		if !ok {
			return handoffIdentityError(c)
		}
		sessions = append(sessions, fiber.Map{"transfer_id": transferID, "session_id": sid, "peer_id": peerID, "state": state, "action": action, "documents_available": docs})
	}
	if rows.Err() != nil {
		return handoffIdentityError(c)
	}
	return utils.SuccessResponse(c, fiber.Map{
		"ready": true, "documents_ready": true, "essay_return_ready": true, "local_corrections_ready": true,
		"identity": card, "peers": peers, "sessions": sessions,
	}, "Identitas server")
}

func pairHandoffPeer(c *fiber.Ctx) error {
	tenant := c.Locals("tenant_id").(int)
	actor := c.Locals("user_id").(int)
	if c.Get("Content-Encoding") != "" {
		return utils.ErrorResponse(c, 415, "Gunakan berkas identitas tanpa kompresi.")
	}
	if len(c.BodyRaw()) > 4096 {
		return utils.ErrorResponse(c, 413, "Identitas terlalu besar.")
	}
	var peer handoffCard
	decoder := json.NewDecoder(bytes.NewReader(c.BodyRaw()))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&peer) != nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		return utils.ErrorResponse(c, 400, "Periksa kembali berkas identitas.")
	}
	peer.Name = strings.TrimSpace(peer.Name)
	if len(peer.Name) == 0 || utf8.RuneCountInString(peer.Name) > 64 || strings.IndexFunc(peer.Name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 {
		return utils.ErrorResponse(c, 400, "Isi nama server maksimal 64 karakter.")
	}
	if id, err := handoff.Fingerprint(peer.Identity); err != nil || peer.ID != id {
		return utils.ErrorResponse(c, 400, "Kode tidak cocok dengan identitas server.")
	}
	local, err := localHandoffCard(c, tenant)
	if err != nil {
		return handoffIdentityError(c)
	}
	if local.ID == peer.ID {
		return utils.ErrorResponse(c, 400, "Pilih identitas milik server lain.")
	}

	// One statement serializes pinning even across concurrent admin requests.
	// The same name and fingerprint may be retried, never silently replaced.
	ctx := c.UserContext()
	res, err := db.DB.ExecContext(ctx, `INSERT INTO exam_handoff_peer(tenant_id,id,name,public_key,paired_by)
		SELECT ?,?,?,?,? WHERE NOT EXISTS(
			SELECT 1 FROM exam_handoff_peer WHERE tenant_id=? AND name=? COLLATE NOCASE)
		ON CONFLICT DO NOTHING`, tenant, peer.ID, peer.Name, peer.Identity, actor, tenant, peer.Name)
	if err != nil {
		return handoffIdentityError(c)
	}
	if n, e := res.RowsAffected(); e != nil || n == 0 {
		var found bool
		if err = db.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM exam_handoff_peer WHERE tenant_id=? AND id=? AND name=? AND public_key=?)`, tenant, peer.ID, peer.Name, peer.Identity).Scan(&found); err != nil {
			return handoffIdentityError(c)
		}
		if !found {
			return utils.ErrorResponse(c, 409, "Nama atau identitas sudah dipakai pasangan lain.")
		}
	}
	return utils.SuccessResponse(c, handoffCard{ID: peer.ID, Name: peer.Name}, "Server dipasangkan.")
}
