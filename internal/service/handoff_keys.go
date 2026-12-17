package service

import (
	"context"
	"database/sql"
	"errors"

	"github.com/saroel01/aether-cbt/internal/handoff"
)

// HandoffKeys loads only a locally pinned peer; never use a sender selected by
// the file. An empty peerID is the explicit local identity bootstrap path.
// Once a pairing exists, a missing private key requires recovery, not rotation.
func HandoffKeys(ctx context.Context, conn *sql.DB, tenantID int64, peerID string) ([]byte, string, error) {
	if tenantID <= 0 {
		return nil, "", errors.New("missing handoff tenant")
	}
	const lookup = "SELECT secret FROM exam_handoff_identity WHERE tenant_id=?"
	var secret []byte
	err := conn.QueryRowContext(ctx, lookup, tenantID).Scan(&secret)
	if errors.Is(err, sql.ErrNoRows) && peerID == "" {
		key, err := handoff.GenerateKey()
		if err != nil {
			return nil, "", err
		}
		// Concurrent first requests must all observe the same winning key.
		_, err = conn.ExecContext(ctx, `INSERT INTO exam_handoff_identity(tenant_id,secret)
			SELECT id,? FROM tenants WHERE id=? AND is_active=1 AND deleted_at IS NULL
			AND NOT EXISTS(SELECT 1 FROM exam_handoff_peer WHERE tenant_id=?)
			ON CONFLICT(tenant_id) DO NOTHING`, key, tenantID, tenantID)
		if err != nil {
			return nil, "", err
		}
		if err = conn.QueryRowContext(ctx, lookup, tenantID).Scan(&secret); err != nil {
			return nil, "", err
		}
	} else if err != nil {
		return nil, "", err
	}
	local, err := handoff.PublicKey(secret)
	if err != nil {
		return nil, "", err
	}
	if peerID == "" {
		return secret, "", nil
	}
	var pub string
	if err = conn.QueryRowContext(ctx, "SELECT public_key FROM exam_handoff_peer WHERE tenant_id=? AND id=?", tenantID, peerID).Scan(&pub); err != nil {
		return nil, "", err
	}
	hash, err := handoff.Fingerprint(pub)
	if err != nil || hash != peerID || local == pub {
		return nil, "", errors.New("invalid handoff peer pin")
	}
	return secret, pub, nil
}
