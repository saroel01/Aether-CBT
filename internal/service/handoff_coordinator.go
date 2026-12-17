package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/saroel01/aether-cbt/internal/handoff"
)

type HandoffCoordinator struct {
	DB                     *sql.DB
	PackageRoot, QueueRoot string
}

type HandoffImportResult struct {
	Status       string `json:"status"`
	SessionID    int64  `json:"session_id"`
	Deduplicated bool   `json:"deduplicated"`
}

type waveMessage struct {
	Version    int
	ID, Digest string
	Wave       *WavePackage `json:",omitempty"`
	Results    *WaveResults `json:",omitempty"`
}

func (h HandoffCoordinator) Export(ctx context.Context, tenantID, sessionID int64, peerID, action string) ([]byte, error) {
	if !validHandoffDigest(peerID) || tenantID <= 0 || sessionID <= 0 {
		return nil, ErrHandoffConflict
	}
	secret, peer, err := HandoffKeys(ctx, h.DB, tenantID, peerID)
	if err != nil {
		return nil, err
	}
	lifecycle := HandoffLifecycle{DB: h.DB}
	local, step, err := readLocalTransfer(ctx, h.DB, tenantID, sessionID, peerID, "")
	if err != nil && (!errors.Is(err, sql.ErrNoRows) || action != "prepare") {
		return nil, err
	}
	msg := waveMessage{Version: 1, ID: local.ID, Digest: local.SnapshotDigest}
	kind := ""
	switch action {
	case "prepare":
		kind = handoff.Exam
		if step != "" && step != "prepared" {
			return nil, ErrHandoffConflict
		}
		err = h.inspect(ctx, func(tx *sql.Tx) error {
			var err error
			msg.Wave, _, err = SnapshotWavePackage(ctx, tx, h.PackageRoot, tenantID, sessionID)
			if err != nil {
				return err
			}
			msg.Digest, err = msg.Wave.Digest()
			if err == nil && msg.Wave.Snapshot.Start <= time.Now().Unix() {
				return fmt.Errorf("%w: jadwal ujian sudah dimulai", ErrHandoffConflict)
			}
			return err
		})
		if err != nil {
			return nil, err
		}
		if step == "" {
			nonce := make([]byte, 16)
			if _, err := rand.Read(nonce); err != nil {
				return nil, err
			}
			local = Handoff{ID: hex.EncodeToString(nonce), PeerID: peerID, SnapshotDigest: msg.Digest, TenantID: tenantID, SessionID: sessionID}
			msg.ID = local.ID
		}
		if local.SnapshotDigest != msg.Digest {
			return nil, ErrHandoffConflict
		}
		// Finish envelope generation before applying any lasting change.
		wire, err := sealWaveMessage(secret, peer, kind, msg)
		if err != nil {
			return nil, err
		}
		err = lifecycle.Prepare(ctx, local, h.verifyWave(local, true))
		if err != nil {
			return nil, err
		}
		return wire, nil
	case "receipt":
		kind = handoff.Acknowledgement
		if step != "imported" {
			return nil, ErrHandoffConflict
		}
		err = h.inspect(ctx, func(tx *sql.Tx) error { return h.verifyWave(local, true)(ctx, tx) })
	case "activate":
		kind = handoff.Activation
		if step != "assigned" {
			return nil, ErrHandoffConflict
		}
		err = h.inspect(ctx, func(tx *sql.Tx) error { return h.verifyWave(local, false)(ctx, tx) })
	case "return":
		kind = handoff.Results
		if step != "active" && step != "sealed" {
			return nil, ErrHandoffConflict
		}
		if step == "sealed" {
			var archive []byte
			err := h.DB.QueryRowContext(ctx, `SELECT envelope FROM exam_handoff_return_archive WHERE handoff_id=?`, local.ID).Scan(&archive)
			if err == nil {
				return archive, nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
		}
		if err := h.filesDrained(); err != nil {
			return nil, err
		}
		err = h.inspect(ctx, func(tx *sql.Tx) error {
			ids, err := h.currentIDs(ctx, tx, local, false)
			if err != nil {
				return err
			}
			msg.Results, err = ReadWaveResults(ctx, tx, local, ids)
			return err
		})
		if err != nil {
			return nil, err
		}
		d, err := msg.Results.Digest()
		if err != nil {
			return nil, err
		}
		wire, err := sealWaveMessage(secret, peer, kind, msg)
		if err != nil {
			return nil, err
		}
		err = lifecycle.Seal(ctx, local, d, func(ctx context.Context, tx *sql.Tx) error {
			if err := h.filesDrained(); err != nil {
				return err
			}
			ids, err := h.currentIDs(ctx, tx, local, false)
			if err != nil {
				return err
			}
			current, err := ReadWaveResults(ctx, tx, local, ids)
			if err != nil {
				return err
			}
			digest, err := current.Digest()
			if err != nil {
				return err
			}
			if digest != d {
				return ErrHandoffConflict
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO exam_handoff_return_archive(handoff_id,envelope) VALUES(?,?)`, local.ID, wire)
			return err
		})
		if err != nil {
			return nil, err
		}
		// A concurrent retry must return the exact winner rather than another
		// randomized encryption of the same results.
		var archived []byte
		err = h.DB.QueryRowContext(ctx, `SELECT envelope FROM exam_handoff_return_archive WHERE handoff_id=?`, local.ID).Scan(&archived)
		if errors.Is(err, sql.ErrNoRows) && step == "sealed" {
			// Recovery for development waves sealed before archive support.
			// Seal has already proved that the original digest matches.
			_, err = h.DB.ExecContext(ctx, `INSERT INTO exam_handoff_return_archive(handoff_id,envelope)
				VALUES(?,?) ON CONFLICT(handoff_id) DO NOTHING`, local.ID, wire)
			if err != nil {
				return nil, err
			}
			err = h.DB.QueryRowContext(ctx, `SELECT envelope FROM exam_handoff_return_archive WHERE handoff_id=?`, local.ID).Scan(&archived)
		}
		return archived, err
	default:
		return nil, ErrHandoffConflict
	}
	if err != nil {
		return nil, err
	}
	return sealWaveMessage(secret, peer, kind, msg)
}

func (h HandoffCoordinator) Import(ctx context.Context, tenantID, sessionID int64, peerID, kind string, wire []byte) (HandoffImportResult, error) {
	var out HandoffImportResult
	if !validHandoffDigest(peerID) || tenantID <= 0 || len(wire) > handoff.MaxEnvelope ||
		(kind == handoff.Exam && sessionID != 0) || (kind != handoff.Exam && sessionID <= 0) {
		return out, ErrHandoffConflict
	}
	secret, peer, err := HandoffKeys(ctx, h.DB, tenantID, peerID)
	if err != nil {
		return out, err
	}
	plain, err := handoff.Open(secret, peer, kind, wire)
	if err != nil {
		return out, ErrHandoffConflict
	}
	dec := json.NewDecoder(bytes.NewReader(plain))
	dec.DisallowUnknownFields()
	var msg waveMessage
	if err := dec.Decode(&msg); err != nil || dec.Decode(new(any)) != io.EOF || msg.Version != 1 || !validHandoffDigest(msg.Digest) {
		return out, ErrHandoffConflict
	}
	msgID, err := hex.DecodeString(msg.ID)
	if err != nil || len(msgID) != 16 || hex.EncodeToString(msgID) != msg.ID {
		return out, ErrHandoffConflict
	}
	if (kind == handoff.Exam) != (msg.Wave != nil) || (kind == handoff.Results) != (msg.Results != nil) {
		return out, ErrHandoffConflict
	}
	lifecycle := HandoffLifecycle{DB: h.DB}
	local := Handoff{ID: msg.ID, PeerID: peerID, SnapshotDigest: msg.Digest, TenantID: tenantID, SessionID: sessionID}
	if kind == handoff.Exam {
		existing, phase, foundErr := readLocalTransfer(ctx, h.DB, tenantID, 0, peerID, msg.ID)
		if foundErr == nil && phase == "imported" && existing.SnapshotDigest == msg.Digest {
			digest, err := msg.Wave.Digest()
			if err != nil || digest != msg.Digest {
				return out, ErrHandoffConflict
			}
			if _, err := msg.Wave.checkedKey(); err != nil {
				return out, err
			}
			return HandoffImportResult{Status: phase, SessionID: existing.SessionID, Deduplicated: true}, nil
		}
		if !errors.Is(foundErr, sql.ErrNoRows) {
			return out, ErrHandoffConflict
		}
		if msg.Wave.Snapshot.Start <= time.Now().Unix() {
			return out, ErrHandoffConflict
		}
		id, err := lifecycle.StageWavePackage(ctx, local, h.PackageRoot, msg.Wave)
		return HandoffImportResult{Status: "imported", SessionID: id}, err
	}
	existing, phase, err := readLocalTransfer(ctx, h.DB, tenantID, sessionID, peerID, msg.ID)
	if err != nil || existing != local {
		return out, ErrHandoffConflict
	}
	out.SessionID = sessionID
	switch kind {
	case handoff.Acknowledgement:
		out.Status, out.Deduplicated = "assigned", phase == "assigned"
		err = lifecycle.Assign(ctx, local, h.verifyWave(local, true))
	case handoff.Activation:
		out.Status, out.Deduplicated = "active", phase == "active"
		err = lifecycle.Activate(ctx, local, h.verifyWave(local, false))
	case handoff.Results:
		out.Status, out.Deduplicated = "returned", phase == "returned"
		digest, e := msg.Results.Digest()
		if e != nil {
			return out, e
		}
		err = lifecycle.AcceptReturn(ctx, local, digest, func(ctx context.Context, tx *sql.Tx) error {
			if err := h.filesDrained(); err != nil {
				return err
			}
			ids, err := h.currentIDs(ctx, tx, local, false)
			if err != nil {
				return err
			}
			return AcceptWaveResults(ctx, tx, local, ids, msg.Results)
		})
	default:
		return out, ErrHandoffConflict
	}
	return out, err
}

func readLocalTransfer(ctx context.Context, database *sql.DB, tenantID, sessionID int64, peerID, id string) (Handoff, string, error) {
	var h Handoff
	var state string
	err := database.QueryRowContext(ctx, `SELECT id,peer_id,snapshot_digest,tenant_id,session_id,state
		FROM exam_handoff WHERE tenant_id=? AND peer_id=? AND state<>'abandoned'
		AND (?=0 OR session_id=?) AND (?='' OR id=?)`, tenantID, peerID, sessionID, sessionID, id, id).Scan(
		&h.ID, &h.PeerID, &h.SnapshotDigest, &h.TenantID, &h.SessionID, &state)
	return h, state, err
}

func (h HandoffCoordinator) inspect(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	return f(tx)
}

func (h HandoffCoordinator) verifyWave(local Handoff, before bool) HandoffHook {
	return func(ctx context.Context, tx *sql.Tx) error {
		_, err := h.currentIDs(ctx, tx, local, before)
		return err
	}
}

func (h HandoffCoordinator) currentIDs(ctx context.Context, tx *sql.Tx, local Handoff, before bool) (SnapshotLocalIDs, error) {
	p, ids, err := SnapshotWavePackage(ctx, tx, h.PackageRoot, local.TenantID, local.SessionID)
	if err != nil {
		return ids, err
	}
	d, err := p.Digest()
	if err != nil {
		return ids, err
	}
	if d != local.SnapshotDigest || (before && p.Snapshot.Start <= time.Now().Unix()) {
		return ids, fmt.Errorf("%w: jadwal, paket, atau daftar peserta telah berubah", ErrHandoffConflict)
	}
	return ids, nil
}

func sealWaveMessage(secret []byte, peer, kind string, msg waveMessage) ([]byte, error) {
	plain, err := json.Marshal(msg)
	if err != nil {
		return nil, err
	}
	return handoff.Seal(secret, peer, kind, plain)
}

func (h HandoffCoordinator) filesDrained() error {
	if h.QueueRoot == "" {
		return ErrHandoffConflict
	}
	for _, child := range []string{"pending", "processing", "failed"} {
		entries, err := os.ReadDir(filepath.Join(h.QueueRoot, child))
		if err != nil {
			return err
		}
		if len(entries) > 0 {
			return fmt.Errorf("%w: antrean server belum kosong", ErrHandoffConflict)
		}
	}
	return nil
}
