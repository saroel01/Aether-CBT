package repository

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/saroel01/aether-cbt/internal/models"
)

// SoalPackageInput carries the caller-supplied metadata for a new soal package. Nullable
// fields use pointers so the caller can express "unknown" (e.g. iSpring version not
// detected, Requirements 3.6, 3.6a).
type SoalPackageInput struct {
	Nama           string
	PackageUUID    string
	EntryPath      string // defaults to "index.html" when empty
	IspringVersion *string
	TotalSize      int64
	Checksum       *string
	UploadedBy     *int
	// AnswerKeyJSON is the serialized ispring.AnswerKey (audit C1, D1); empty stores NULL.
	// It is written here but never read back into models.SoalPackage, so it cannot leak to
	// clients through package listings.
	AnswerKeyJSON      string `json:"-"`
	AnswerKeyStatus    string // full|partial|none; defaults to "none" when empty
	ClientKeyExposure  string // embedded_in_package|server_only|unknown; defaults to embedded_in_package
	GradingSummaryJSON string
	CheckErrors        *int // nil when the package has not been checked
	CheckWarnings      *int
}

// SoalPackageRepository manages metadata for uploaded iSpring packages. The package
// files live on disk (data/soal/{tenant_slug}/{uuid}) and are handled by the storage
// layer; this repository owns only the DB metadata. All access is tenant-scoped
// (Requirement 15.2).
type SoalPackageRepository struct {
	db *sql.DB
}

func NewSoalPackageRepository(db *sql.DB) *SoalPackageRepository {
	return &SoalPackageRepository{db: db}
}

const soalPackageColumns = `id, tenant_id, nama, package_uuid, entry_path, ispring_version, total_size, checksum, uploaded_by, answer_key_status, COALESCE(client_key_exposure, 'embedded_in_package'), grading_summary_json, check_errors, check_warnings, created_at, updated_at, deleted_at`

func scanSoalPackage(s scanner) (*models.SoalPackage, error) {
	p := &models.SoalPackage{}
	var ispringVersion, checksum, summaryRaw sql.NullString
	var uploadedBy sql.NullInt64
	var deletedAt sql.NullTime
	if err := s.Scan(
		&p.ID, &p.TenantID, &p.Nama, &p.PackageUUID, &p.EntryPath,
		&ispringVersion, &p.TotalSize, &checksum, &uploadedBy, &p.AnswerKeyStatus,
		&p.ClientKeyExposure, &summaryRaw, &p.CheckErrors, &p.CheckWarnings,
		&p.CreatedAt, &p.UpdatedAt, &deletedAt,
	); err != nil {
		return nil, err
	}
	p.IspringVersion = nullString(ispringVersion)
	p.Checksum = nullString(checksum)
	p.UploadedBy = nullInt(uploadedBy)
	p.DeletedAt = nullTime(deletedAt)
	if summaryRaw.Valid && summaryRaw.String != "" {
		var gs models.PackageGradingSummary
		if err := json.Unmarshal([]byte(summaryRaw.String), &gs); err == nil {
			p.GradingSummary = &gs
		}
	}
	return p, nil
}

// Create inserts a new package metadata row and returns the created record (Requirement 3.6).
func (r *SoalPackageRepository) Create(tenantID int, in SoalPackageInput) (*models.SoalPackage, error) {
	return createSoalPackage(r.db, tenantID, in)
}

// CreateSoalPackageTx allows callers to persist package metadata and its ownership atomically.
func CreateSoalPackageTx(tx *sql.Tx, tenantID int, in SoalPackageInput) (*models.SoalPackage, error) {
	return createSoalPackage(tx, tenantID, in)
}

func createSoalPackage(db interface {
	Exec(string, ...any) (sql.Result, error)
	QueryRow(string, ...any) *sql.Row
}, tenantID int, in SoalPackageInput) (*models.SoalPackage, error) {
	entryPath := in.EntryPath
	if entryPath == "" {
		entryPath = "index.html"
	}
	keyStatus := in.AnswerKeyStatus
	if keyStatus == "" {
		keyStatus = "none"
	}
	keyExposure := in.ClientKeyExposure
	if keyExposure == "" {
		keyExposure = models.ClientKeyExposureEmbeddedInPackage
	}
	var answerKey any // NULL when no key was extracted
	if in.AnswerKeyJSON != "" {
		answerKey = in.AnswerKeyJSON
	}
	var summaryJSON any
	if in.GradingSummaryJSON != "" {
		summaryJSON = in.GradingSummaryJSON
	}
	res, err := db.Exec(`
		INSERT INTO soal_package (tenant_id, nama, package_uuid, entry_path, ispring_version, total_size, checksum, uploaded_by, answer_key, answer_key_status, client_key_exposure, grading_summary_json, check_errors, check_warnings)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, tenantID, in.Nama, in.PackageUUID, entryPath, in.IspringVersion, in.TotalSize, in.Checksum, in.UploadedBy, answerKey, keyStatus, keyExposure, summaryJSON, in.CheckErrors, in.CheckWarnings)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return scanSoalPackage(db.QueryRow(`SELECT `+soalPackageColumns+` FROM soal_package WHERE id=? AND tenant_id=? AND deleted_at IS NULL`, id, tenantID))
}

// CopySoalPackageTx stores the metadata of package source again under a new name, for files
// that were copied to packageUUID.
func CopySoalPackageTx(tx *sql.Tx, tenantID, source int, packageUUID, name string, uploadedBy *int) (*models.SoalPackage, error) {
	res, err := tx.Exec(`
		INSERT INTO soal_package (tenant_id, nama, package_uuid, uploaded_by, salinan_dari, entry_path, ispring_version, total_size, checksum, answer_key, answer_key_status, client_key_exposure, grading_summary_json, check_errors, check_warnings)
		SELECT tenant_id, ?, ?, ?, id, entry_path, ispring_version, total_size, checksum, answer_key, answer_key_status, client_key_exposure, grading_summary_json, check_errors, check_warnings
		FROM soal_package WHERE id=? AND tenant_id=? AND deleted_at IS NULL`, name, packageUUID, uploadedBy, source, tenantID)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return nil, errors.Join(ErrNotFound, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return scanSoalPackage(tx.QueryRow(`SELECT `+soalPackageColumns+` FROM soal_package WHERE id=?`, id))
}

// GetByID returns the package for the tenant, or ErrNotFound (Requirement 3.9, 15.2).
func (r *SoalPackageRepository) GetByID(tenantID, id int) (*models.SoalPackage, error) {
	p, err := scanSoalPackage(r.db.QueryRow(
		`SELECT `+soalPackageColumns+` FROM soal_package WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL`,
		id, tenantID,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return p, nil
}

// List returns every package in use in the tenant (Requirement 3.9), newest first. A package
// that was replaced by a corrected one is kept for history only.
func (r *SoalPackageRepository) List(tenantID int) ([]models.SoalPackage, error) {
	rows, err := r.db.Query(
		`SELECT `+soalPackageColumns+` FROM soal_package WHERE tenant_id = ? AND deleted_at IS NULL
		 AND NOT EXISTS(SELECT 1 FROM teaching_replacement r WHERE r.old_package_id=soal_package.id AND r.status='done')
		 ORDER BY created_at DESC`,
		tenantID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var packages []models.SoalPackage
	for rows.Next() {
		p, err := scanSoalPackage(rows)
		if err != nil {
			return nil, err
		}
		packages = append(packages, *p)
	}
	return packages, rows.Err()
}

// Delete soft-deletes the package metadata row (sets deleted_at) so audit attribution is
// preserved consistently with other soft-deletable entities (review data finding #15, Task 36).
// It returns ErrConflict if any non-deleted exam still links this package, and ErrNotFound if
// no such package belongs to the tenant. The package files on disk are removed separately by
// the storage layer once the metadata row is soft-deleted.
func (r *SoalPackageRepository) Delete(tenantID, id int) error {
	if _, err := r.GetByID(tenantID, id); err != nil {
		return err // ErrNotFound
	}
	var linked int
	if err := r.db.QueryRow(
		`SELECT COUNT(*) FROM exam WHERE soal_package_id = ? AND tenant_id = ? AND deleted_at IS NULL`,
		id, tenantID,
	).Scan(&linked); err != nil {
		return err
	}
	if linked > 0 {
		return ErrConflict
	}
	_, err := r.db.Exec(
		`UPDATE soal_package SET deleted_at = CURRENT_TIMESTAMP WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL`,
		id, tenantID,
	)
	return err
}
