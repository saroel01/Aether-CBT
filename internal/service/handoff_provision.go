package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/saroel01/aether-cbt/internal/handoff"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/models"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// WavePackage is sent only in an authenticated, encrypted Exam envelope.
// Metadata binds package, key, optional blueprint and roster; the media
// digest separately binds the exact bytes served to students.
type WavePackage struct {
	Snapshot     WaveSnapshot      `json:"snapshot"`
	Media        *handoff.Media    `json:"media"`
	DocumentPlan *WaveDocumentPlan `json:"document_plan,omitempty"`
}

func (p *WavePackage) Digest() (string, error) {
	if p == nil || p.Media == nil || !validHandoffDigest(p.Media.Digest) {
		return "", ErrHandoffConflict
	}
	d, err := p.Snapshot.Digest()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte("AETHER-CBT/WAVE/1\x00" + d + p.Media.Digest))
	return hex.EncodeToString(sum[:]), nil
}

// SnapshotWavePackage creates a transport value from the selected local wave.
// The caller must use this inside a write transaction and compare its digest
// again when acknowledging the peer, not just sign a user-supplied hash.
func SnapshotWavePackage(ctx context.Context, tx *sql.Tx, root string, tenantID, sessionID int64) (*WavePackage, SnapshotLocalIDs, error) {
	s, ids, err := ReadWaveSnapshot(ctx, tx, tenantID, sessionID)
	if err != nil {
		return nil, ids, err
	}
	m, err := handoff.CaptureMedia(root, s.School, ids.PackageUUID)
	if err != nil {
		return nil, ids, err
	}
	p := &WavePackage{Snapshot: s, Media: m}
	if _, _, err := p.checkedKey(); err != nil {
		return nil, ids, err
	}
	return p, ids, nil
}

// checkedKey reads the key from the media again and names the entry file of the package.
func (p *WavePackage) checkedKey() (*ispring.AnswerKey, string, error) {
	if p == nil || p.Media == nil {
		return nil, "", ErrHandoffConflict
	}
	s := p.Snapshot
	if s.Version != snapshotVersion || s.Start >= s.End || s.Minutes <= 0 || !validHandoffDigest(s.PackageChecksum) ||
		(len(s.Classes) == 0 || len(s.Classes) > 5000) || (len(s.Rooms) == 0 || len(s.Rooms) > 5000) || (len(s.Students) == 0 || len(s.Students) > 5000) {
		return nil, "", ErrHandoffConflict
	}
	// Essay maxima entered by a teacher are part of the key but not of the package.
	key, entry, err := soalpkg.ReadKey(p.Media.File, s.EssayPoints)
	if err != nil {
		return nil, "", err
	}
	raw, err := json.Marshal(key)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(raw)
	if s.KeyHash != hex.EncodeToString(sum[:]) || s.PackageAssurance != key.Status ||
		(key.Status != ispring.AnswerKeyFull && key.Status != ispring.AnswerKeyPartial) ||
		(s.KeyExposure != models.ClientKeyExposureEmbeddedInPackage && s.KeyExposure != models.ClientKeyExposureServerOnly) {
		return nil, "", ErrHandoffConflict
	}
	labels, err := normalizeHandoffBlueprint(s.Blueprint, key)
	if err != nil || !bytes.Equal(labels, s.Blueprint) {
		return nil, "", ErrHandoffConflict
	}
	return key, entry, nil
}

// StageWavePackage provisions a new local exam/schedule and installs its quiz
// without requiring the teacher to upload it twice. It never imports account
// secrets or changes the local roster; admins must first provision matching
// student logins/class/room records on the destination. If the roster or IDs
// are ambiguous, the staged files and atomic DB writes are rolled back.
func (s HandoffLifecycle) StageWavePackage(ctx context.Context, h Handoff, root string, p *WavePackage) (int64, error) {
	digest, err := p.Digest()
	if err != nil {
		return 0, err
	}
	if digest != h.SnapshotDigest {
		return 0, ErrHandoffConflict
	}
	if err := validateDocumentPlan(p.DocumentPlan, p.Snapshot); err != nil {
		return 0, err
	}
	key, entry, err := p.checkedKey()
	if err != nil {
		return 0, err
	}
	var installed string
	w := p.Snapshot
	id, err := s.StageProvisioned(ctx, h, func(ctx context.Context, tx *sql.Tx) (int64, error) {
		var slug, name string
		err := tx.QueryRowContext(ctx, `SELECT slug,name FROM tenants WHERE id=? AND is_active=1 AND deleted_at IS NULL`, h.TenantID).Scan(&slug, &name)
		if err != nil {
			return 0, err
		}
		if slug != w.School || name != w.SchoolName {
			return 0, fmt.Errorf("%w: identitas sekolah berbeda", ErrHandoffConflict)
		}
		classes := make([]int64, 0, len(w.Classes))
		rooms := make([]int64, 0, len(w.Rooms))
		var subject int64
		err = tx.QueryRowContext(ctx, `SELECT id FROM mapel WHERE tenant_id=? AND nama_mapel=? AND coalesce(kode_mapel,'')=? AND deleted_at IS NULL`,
			h.TenantID, w.Subject, w.SubjectCode).Scan(&subject)
		if errors.Is(err, sql.ErrNoRows) {
			subject, err = handoffInsert(ctx, tx, `INSERT INTO mapel(tenant_id,nama_mapel,kode_mapel) VALUES(?,?,nullif(?,''))`, h.TenantID, w.Subject, w.SubjectCode)
		}
		if err != nil {
			return 0, err
		}
		for _, class := range w.Classes {
			var id int64
			if err := tx.QueryRowContext(ctx, `SELECT id FROM kelas WHERE tenant_id=? AND nama_kelas=? AND coalesce(tingkat,'')=? AND deleted_at IS NULL`,
				h.TenantID, class.Name, class.Level).Scan(&id); err != nil {
				return 0, localRosterError(err)
			}
			classes = append(classes, id)
		}
		for _, room := range w.Rooms {
			var id int64
			if err := tx.QueryRowContext(ctx, `SELECT id FROM ruang WHERE tenant_id=? AND nama_ruang=? AND deleted_at IS NULL`, h.TenantID, room).Scan(&id); err != nil {
				return 0, localRosterError(err)
			}
			rooms = append(rooms, id)
		}
		installed, err = handoff.InstallMedia(root, slug, p.Media)
		if err != nil {
			return 0, err
		}
		raw, _ := json.Marshal(key)
		summary, _ := json.Marshal(ispring.SummarizeKey(key))
		label := strings.TrimSpace(w.Exam)
		if label == "" {
			label = w.Subject
		}
		pkg, err := repository.CreateSoalPackageTx(tx, int(h.TenantID), repository.SoalPackageInput{
			Nama: label, PackageUUID: installed, EntryPath: entry, TotalSize: int64(len(p.Media.Payload)),
			Checksum: &w.PackageChecksum, AnswerKeyJSON: string(raw), AnswerKeyStatus: key.Status,
			ClientKeyExposure: w.KeyExposure, GradingSummaryJSON: string(summary),
		})
		if err != nil {
			return 0, err
		}
		if len(w.Blueprint) > 0 {
			_, err = tx.ExecContext(ctx, `INSERT INTO question_blueprint(package_id,tenant_id,revision,version,labels) VALUES(?,?,?,1,?)`,
				pkg.ID, h.TenantID, handoffBlueprintRevision(h.TenantID, int64(pkg.ID), installed, w.PackageChecksum, w.KeyHash), string(w.Blueprint))
			if err != nil {
				return 0, err
			}
		}
		screen := models.ExamScreen{Layar: w.Screen, Animasi: w.Animate}.Clean()
		exam, err := handoffInsert(ctx, tx, `INSERT INTO exam(tenant_id,mapel_id,tingkat,soal_package_id,durasi_menit,kkm,shuffle_questions,shuffle_answers,nama,layar,layar_animasi,masuk_nilai)
			VALUES(?,?,nullif(?,''),?,?,?,?,?,nullif(?,''),?,?,?)`, h.TenantID, subject, w.Level, pkg.ID, w.Minutes, w.Minimum, w.ShuffleQuestions, w.ShuffleAnswers, w.Exam, screen.Layar, screen.Animasi, w.Counted)
		if err != nil {
			return 0, err
		}
		token, err := utils.GenerateExamToken(7, "mixed")
		if err != nil {
			return 0, err
		}
		session, err := handoffInsert(ctx, tx, `INSERT INTO exam_session(tenant_id,exam_id,nama,waktu_mulai,waktu_selesai,token,key_exposure_policy,status)
			VALUES(?,?,nullif(?,''),?,?,?,?,'draft')`, h.TenantID, exam, w.Wave, time.Unix(w.Start, 0).UTC().Format(time.DateTime),
			time.Unix(w.End, 0).UTC().Format(time.DateTime), token, w.KeyPolicy)
		if err != nil {
			return 0, err
		}
		for _, id := range classes {
			if _, err := tx.ExecContext(ctx, `INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,?)`, session, id); err != nil {
				return 0, err
			}
		}
		for _, id := range rooms {
			if _, err := tx.ExecContext(ctx, `INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,?)`, session, id); err != nil {
				return 0, err
			}
		}
		local, _, err := ReadWaveSnapshot(ctx, tx, h.TenantID, session)
		if err != nil {
			return 0, err
		}
		a, err := local.Digest()
		if err != nil {
			return 0, err
		}
		b, err := w.Digest()
		if err != nil {
			return 0, err
		}
		if a != b {
			return 0, localRosterError(sql.ErrNoRows)
		}
		localHandoff := h
		localHandoff.SessionID = session
		if err := placeDocumentPlan(ctx, tx, localHandoff, w, p.DocumentPlan, true); err != nil {
			return 0, err
		}
		return session, nil
	})
	if err != nil && installed != "" {
		err = errors.Join(err, handoff.RemoveMedia(root, w.School, installed))
	}
	return id, err
}

func localRosterError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: kelas, ruang, atau daftar peserta di server tujuan belum cocok", ErrHandoffConflict)
	}
	return err
}

func handoffInsert(ctx context.Context, tx *sql.Tx, q string, args ...any) (int64, error) {
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}
