package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/models"
	"github.com/saroel01/aether-cbt/internal/submission"
)

// RefreshPackageKeys reads the answer keys of stored packages again after an update that can
// grade more question types. Only packages whose key or summary really differs are written, and those in
// an offline transfer are left alone until it ends. A package that cannot be read keeps
// what it has.
func RefreshPackageKeys(ctx context.Context, database *sql.DB, soalDir string) (int, error) {
	type stored struct {
		id, tenant          int
		uuid, slug, current string
		exposure, summary   string
	}
	rows, err := database.QueryContext(ctx, `SELECT p.id,p.tenant_id,p.package_uuid,t.slug,COALESCE(p.answer_key,''),COALESCE(p.client_key_exposure,''),COALESCE(p.grading_summary_json,'')
 FROM soal_package p JOIN tenants t ON t.id=p.tenant_id
 WHERE p.deleted_at IS NULL AND NOT EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.soal_package_id=p.id AND h.tenant_id=p.tenant_id)`)
	if err != nil {
		return 0, fmt.Errorf("list packages: %w", err)
	}
	var packages []stored
	for rows.Next() {
		var p stored
		if err := rows.Scan(&p.id, &p.tenant, &p.uuid, &p.slug, &p.current, &p.exposure, &p.summary); err != nil {
			rows.Close()
			return 0, err
		}
		packages = append(packages, p)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	rows.Close()
	changed := 0
	for _, p := range packages {
		html, err := os.ReadFile(filepath.Join(soalDir, p.slug, p.uuid, "index.html"))
		if err != nil {
			continue
		}
		var old ispring.AnswerKey
		if p.current != "" && json.Unmarshal([]byte(p.current), &old) != nil {
			continue
		}
		key, err := ispring.ExtractAnswerKeyWith(html, old.EssayPoints())
		if err != nil || key.Status == ispring.AnswerKeyNone {
			continue
		}
		raw, err := json.Marshal(key)
		if err != nil {
			return changed, err
		}
		summary, err := json.Marshal(ispring.SummarizeKey(key))
		if err != nil {
			return changed, err
		}
		if string(raw) == p.current && string(summary) == p.summary && p.exposure == models.ClientKeyExposureServerOnly {
			continue
		}
		tx, err := database.BeginTx(ctx, nil)
		if err != nil {
			return changed, err
		}
		if err := SetPackageKey(ctx, tx, p.tenant, p.id, key); err != nil {
			_ = tx.Rollback()
			log.Printf("[SOAL] refresh key of package %d: %v", p.id, err)
			continue
		}
		if err := tx.Commit(); err != nil {
			return changed, err
		}
		changed++
	}
	return changed, nil
}

// SetPackageKey stores a new reading of the same package's key. The blueprint and earlier
// results name the key by its hash, so both move along. Results keep their scores.
func SetPackageKey(ctx context.Context, tx *sql.Tx, tenantID, packageID int, key *ispring.AnswerKey) error {
	var uuid, checksum, current string
	if err := tx.QueryRowContext(ctx, `SELECT package_uuid,COALESCE(checksum,''),COALESCE(answer_key,'') FROM soal_package WHERE id=? AND tenant_id=? AND deleted_at IS NULL`,
		packageID, tenantID).Scan(&uuid, &checksum, &current); err != nil {
		return err
	}
	raw, err := json.Marshal(key)
	if err != nil {
		return err
	}
	summary, err := json.Marshal(ispring.SummarizeKey(key))
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE soal_package SET answer_key=?,answer_key_status=?,grading_summary_json=?,client_key_exposure=? WHERE id=? AND tenant_id=?`,
		string(raw), key.Status, string(summary), models.ClientKeyExposureServerOnly, packageID, tenantID); err != nil {
		return fmt.Errorf("store key: %w", err)
	}
	if strings.TrimSpace(current) == "" || current == string(raw) {
		return nil
	}
	before, after := submission.PayloadHash(current), submission.PayloadHash(string(raw))
	if _, err := tx.ExecContext(ctx, `UPDATE question_blueprint SET revision=? WHERE package_id=? AND tenant_id=? AND revision=?`,
		handoffBlueprintRevision(int64(tenantID), int64(packageID), uuid, checksum, after), packageID, tenantID,
		handoffBlueprintRevision(int64(tenantID), int64(packageID), uuid, checksum, before)); err != nil {
		return fmt.Errorf("move blueprint: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE hasil_tes SET analysis_key_hash=? WHERE tenant_id=? AND analysis_package_id=? AND analysis_key_hash=?`,
		after, tenantID, packageID, before); err != nil {
		return fmt.Errorf("move results: %w", err)
	}
	return nil
}
