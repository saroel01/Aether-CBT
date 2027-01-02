package handlers

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"log"
	"mime/multipart"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/crafter"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// soalUploadLimits holds the upload caps injected at startup (Requirement 3.2, 10.6).
var soalUploadLimits = struct {
	MaxBytes int64
	MaxFiles int
}{
	MaxBytes: 100 * 1024 * 1024,
	MaxFiles: 5000,
}

// SetSoalUploadLimits configures the upload caps from the loaded configuration.
func SetSoalUploadLimits(maxBytes int64, maxFiles int) {
	soalUploadLimits.MaxBytes = maxBytes
	soalUploadLimits.MaxFiles = maxFiles
}

// soalStorageDir is the on-disk root for extracted packages (data/soal). It is a package
// variable so tests can redirect it to a temp directory.
var soalStorageDir = "data/soal"

// SetSoalStorageDir overrides the package storage root (primarily for tests).
func SetSoalStorageDir(dir string) { soalStorageDir = dir }

// UploadSoalPackage accepts a ZIP multipart upload, stores it safely, and records its
// metadata (Requirement 3.1, 3.8).
func UploadSoalPackage(c *fiber.Ctx) error {
	tenantID, uploadedBy, role := teachingActor(c)
	delegated := c.Locals("teaching_upload") == true

	file, err := c.FormFile("file")
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Missing 'file' field in upload")
	}
	if !strings.HasSuffix(strings.ToLower(file.Filename), ".zip") {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Only .zip packages are accepted")
	}
	// The body is streamed past the global buffer limit (M2), so the file size is checked
	// here as well as by the route guard's Content-Length check.
	if soalUploadLimits.MaxBytes > 0 && file.Size > soalUploadLimits.MaxBytes {
		return utils.ErrorResponse(c, fiber.StatusRequestEntityTooLarge, "Package exceeds the configured size limit")
	}

	var ids []int
	var maker int
	var attempt, defaultName string
	if delegated {
		attempt = c.FormValue("attempt")
		if attempt != "" && !validTeachingUploadAttempt(attempt) {
			return utils.ErrorResponse(c, 400, "Unggahan tidak valid.")
		}
		raw := c.FormValue("assignment_ids")
		if len(raw) > 4096 || json.Unmarshal([]byte(raw), &ids) != nil || len(ids) == 0 || len(ids) > 128 {
			return utils.ErrorResponse(c, 400, "Pilih satu atau beberapa kelas untuk soal ini.")
		}
		if raw := c.FormValue("teacher_id"); raw != "" {
			if maker, err = strconv.Atoi(raw); err != nil || maker < 1 {
				return utils.ErrorResponse(c, 400, "Guru tidak valid.")
			}
		}
		grants, err := teachingUploadGrants(c.UserContext(), db.DB, tenantID, ids)
		if err == nil {
			_, err = packageMaker(grants, uploadedBy, role, maker)
		}
		if err != nil {
			if errors.Is(err, errTeachingGrant) {
				return utils.ErrorResponse(c, 403, "Pilih kelas aktif dengan mata pelajaran, tingkat, dan semester yang sama.")
			}
			return teachingError(c)
		}
		// A copied quiz file often keeps a colleague's file name; the assignment is certain.
		defaultName = strings.TrimSpace(grants[0].SubjectName + " " + grants[0].Grade)
	}
	received, slug, handled := receiveSoalPackage(c, file, defaultName)
	if received == nil {
		return handled
	}
	in := *received
	in.UploadedBy = &uploadedBy
	var pkg any
	if delegated {
		// teacher_account IDs and users IDs occupy different namespaces.
		if role == "teacher" {
			in.UploadedBy = nil
		}
		pkg, err = persistTeachingPackage(c, in, ids, maker, attempt)
	} else {
		pkg, err = repository.NewSoalPackageRepository(db.DB).Create(tenantID, in)
	}
	if err != nil {
		// Best-effort cleanup of orphaned files if metadata insert fails (Property 3).
		_ = soalpkg.RemovePackage(soalStorageDir, slug, in.PackageUUID)
		if errors.Is(err, errTeachingReplay) {
			p := pkg.(*teachingPackage)
			return utils.SuccessResponse(c, teachingUploadResult{ID: p.ID, Nama: p.Nama}, "Paket sudah tersimpan.")
		}
		if errors.Is(err, errTeachingUploadChanged) {
			return utils.ErrorResponse(c, 409, "Unggahan ini sudah digunakan untuk paket berbeda.")
		}
		if errors.Is(err, errTeachingGrant) {
			return utils.ErrorResponse(c, 403, "Tugas mengajar sudah berubah. Pilih kembali kelasnya.")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to record package metadata")
	}
	return utils.SuccessResponse(c, pkg, "Package uploaded")
}

// receiveSoalPackage extracts and checks an uploaded ZIP. When it returns nil, the
// response is already written and nothing is left on disk.
func receiveSoalPackage(c *fiber.Ctx, file *multipart.FileHeader, defaultName string) (*repository.SoalPackageInput, string, error) {
	fail := func(err error) (*repository.SoalPackageInput, string, error) { return nil, "", err }
	slug, err := tenantSlug(c.Locals("tenant_id").(int))
	if err != nil {
		return fail(utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to resolve tenant"))
	}

	src, err := file.Open()
	if err != nil {
		return fail(utils.ErrorResponse(c, fiber.StatusBadRequest, "Failed to read uploaded file"))
	}
	defer src.Close()

	res, err := soalpkg.Store(src, soalStorageDir, soalpkg.StoreOptions{
		TenantSlug: slug,
		MaxBytes:   soalUploadLimits.MaxBytes,
		MaxFiles:   soalUploadLimits.MaxFiles,
	})
	if err != nil {
		if code, msg, ok := soalStoreErrorToHTTP(err); ok {
			return fail(utils.ErrorResponse(c, code, msg))
		}
		return fail(utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to store package"))
	}

	// A package that would break an exam is discarded, never listed. The teacher fixes it
	// in the program it was made with and uploads a new export.
	check, err := soalpkg.CheckPackage(filepath.Join(soalStorageDir, slug, res.PackageUUID), nil)
	if err != nil {
		_ = soalpkg.RemovePackage(soalStorageDir, slug, res.PackageUUID)
		return fail(utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to check package"))
	}
	if check.ErrorCount > 0 {
		if err := soalpkg.RemovePackage(soalStorageDir, slug, res.PackageUUID); err != nil {
			log.Printf("[SOAL] remove rejected package %s: %v", res.PackageUUID, err)
		}
		maker := "iSpring"
		if soalpkg.MadeInCrafter(res.EntryPath) {
			maker = "Quiz Crafter"
		}
		return fail(c.Status(fiber.StatusUnprocessableEntity).JSON(utils.Response{
			Error: "Soal belum tersimpan karena ada yang perlu diperbaiki. Perbaiki di " + maker + ", ekspor ulang, lalu unggah lagi.",
			Data:  check,
		}))
	}

	nama := strings.TrimSpace(c.FormValue("nama"))
	if nama == "" {
		nama = defaultName
	}
	if nama == "" {
		ext := filepath.Ext(file.Filename)
		nama = file.Filename
		if strings.EqualFold(ext, ".zip") {
			nama = file.Filename[:len(file.Filename)-len(ext)]
		}
	}
	if nama == "" {
		nama = res.PackageUUID
	}
	checksum := res.Checksum
	return &repository.SoalPackageInput{
		Nama:               nama,
		PackageUUID:        res.PackageUUID,
		EntryPath:          res.EntryPath,
		IspringVersion:     res.IspringVersion,
		TotalSize:          res.TotalSize,
		Checksum:           &checksum,
		AnswerKeyJSON:      res.AnswerKeyJSON,
		AnswerKeyStatus:    res.AnswerKeyStatus,
		ClientKeyExposure:  res.ClientKeyExposure,
		GradingSummaryJSON: res.GradingSummaryJSON,
		Labels:             res.Labels,
		CheckErrors:        &check.ErrorCount,
		CheckWarnings:      &check.WarningCount,
	}, slug, nil
}

// ListSoalPackages returns the tenant's packages (Requirement 3.9).
func ListSoalPackages(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	packages, err := repository.NewSoalPackageRepository(db.DB).List(tenantID)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to list packages")
	}
	return utils.SuccessResponse(c, packages, "Packages retrieved")
}

// DeleteSoalPackage removes an unlinked package's metadata and disk files (Requirement 3.10).
func DeleteSoalPackage(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid package id")
	}

	repo := repository.NewSoalPackageRepository(db.DB)
	pkg, err := repo.GetByID(tenantID, id)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return utils.ErrorResponse(c, fiber.StatusNotFound, "Package not found")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to find package")
	}
	if err := repo.Delete(tenantID, id); err != nil {
		if errors.Is(err, repository.ErrConflict) {
			return utils.ErrorResponse(c, fiber.StatusConflict, "Package is linked to an exam; unlink it first")
		}
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to delete package")
	}
	slug, _ := tenantSlug(tenantID)
	_ = soalpkg.RemovePackage(soalStorageDir, slug, pkg.PackageUUID)
	return utils.SuccessResponse(c, nil, "Package deleted")
}

// tenantSlug resolves the tenant's slug for filesystem isolation paths.
func tenantSlug(tenantID int) (string, error) {
	var slug string
	err := db.DB.QueryRow(`SELECT slug FROM tenants WHERE id = ?`, tenantID).Scan(&slug)
	return slug, err
}

// soalStoreErrorToHTTP maps soalpkg extraction errors to HTTP statuses (design Error Handling).
func soalStoreErrorToHTTP(err error) (int, string, bool) {
	switch {
	case errors.Is(err, soalpkg.ErrTooLarge):
		return fiber.StatusRequestEntityTooLarge, "Package exceeds the configured size limit", true
	case errors.Is(err, soalpkg.ErrNotZip), errors.Is(err, zip.ErrChecksum), errors.Is(err, zip.ErrFormat):
		return fiber.StatusBadRequest, "Uploaded file is not a valid ZIP archive", true
	case errors.Is(err, soalpkg.ErrMissingIndex):
		return fiber.StatusBadRequest, "ZIP ini bukan soal dari iSpring atau Quiz Crafter. Ekspor soalnya lagi dari aplikasi itu, lalu unggah ZIP-nya apa adanya.", true
	case errors.Is(err, crafter.ErrUpdate):
		return fiber.StatusUnprocessableEntity, "Soal ini dibuat dengan Quiz Crafter yang lebih baru. Perbarui Aether CBT, lalu unggah lagi.", true
	case errors.Is(err, crafter.ErrDamaged):
		return fiber.StatusUnprocessableEntity, "ZIP dari Quiz Crafter ini rusak atau sudah diubah. Ekspor soalnya lagi, lalu unggah ZIP-nya apa adanya.", true
	case errors.Is(err, soalpkg.ErrTooManyFiles):
		return fiber.StatusBadRequest, "Package exceeds the configured file-count limit", true
	case errors.Is(err, soalpkg.ErrZipSlip):
		return fiber.StatusBadRequest, "Package contains an unsafe path entry (zip-slip)", true
	}
	return 0, "", false
}
