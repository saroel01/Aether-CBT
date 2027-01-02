package soalpkg

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/saroel01/aether-cbt/internal/blueprint"
	"github.com/saroel01/aether-cbt/internal/crafter"
	"github.com/saroel01/aether-cbt/internal/ispring"
)

// StoreOptions controls package extraction limits and tenant placement.
type StoreOptions struct {
	TenantSlug string // isolates packages under baseDir/{tenant_slug}/{uuid}
	MaxBytes   int64  // maximum uploaded archive size in bytes (Req 3.2)
	MaxFiles   int    // maximum number of entries in the archive (anti zip-bomb, Req 3.2)
}

// StoreResult describes an extracted package.
type StoreResult struct {
	PackageUUID    string  // the uuid folder name under data/soal/{slug}/
	EntryPath      string  // file with the questions: "index.html" or "quiz.json"
	IspringVersion *string // best-effort iSpring version from index.html (Req 3.6a), nil if unknown
	TotalSize      int64   // uploaded archive size in bytes
	Checksum       string  // sha256 hex of the uploaded archive (audit/dedup)
	// AnswerKeyJSON is the serialized ispring.AnswerKey extracted from index.html ("" when
	// none); AnswerKeyStatus is full|partial|none (audit C1, D1). Server-only data.
	AnswerKeyJSON      string
	AnswerKeyStatus    string
	ClientKeyExposure  string // server_only: students receive questions without the key
	GradingSummaryJSON string
	Labels             map[string]blueprint.Labels // of a quiz made in Crafter
}

// Extraction errors. Handlers map them to the HTTP statuses described in the design's
// Error Handling section.
var (
	ErrNotZip       = errors.New("soalpkg: uploaded file is not a valid ZIP archive")
	ErrMissingIndex = errors.New("soalpkg: package has no index.html or quiz.json at its root")
	ErrTooLarge     = errors.New("soalpkg: package exceeds the configured size limit")
	ErrTooManyFiles = errors.New("soalpkg: package exceeds the configured file-count limit")
	ErrZipSlip      = errors.New("soalpkg: package entry escapes the package directory (zip-slip)")
)

// decompressedBombFactor caps total decompressed size as a multiple of the archive limit,
// defending against zip bombs (a small archive that decompresses enormously).
const decompressedBombFactor = 10

// versionRe matches the iSpring version comment emitted by QuizMaker exports, e.g.
// `<!--version 11.9.0.4 -->`. Best-effort: absence is not an error (Req 3.6a).
var versionRe = regexp.MustCompile(`(?i)<!--version\s+([^>\s]+)\s*-->`)

// Store reads an uploaded iSpring ZIP, validates it, and extracts it under
// baseDir/{tenant_slug}/{uuid}/. It enforces size/count limits, rejects zip-slip and
// archives without a root index.html, computes a checksum, and detects the iSpring
// version best-effort. On any failure it removes the partial package so no corrupt
// package is left on disk (Requirements 3.1-3.7, 15.3; Properties 2, 3).
func Store(r io.Reader, baseDir string, opts StoreOptions) (*StoreResult, error) {
	if opts.MaxBytes <= 0 || opts.MaxBytes > math.MaxInt64/decompressedBombFactor {
		return nil, ErrTooLarge
	}
	// Multipart files already provide random access. Hash once without a
	// second archive-sized buffer. Spool only non-seekable readers to disk.
	hash := sha256.New()
	var dest io.Writer = hash
	var archive io.ReaderAt
	var offset int64
	if src, ok := r.(interface {
		io.ReaderAt
		io.Seeker
	}); ok {
		pos, err := src.Seek(0, io.SeekCurrent)
		if err != nil {
			return nil, fmt.Errorf("soalpkg: locate upload: %w", err)
		}
		archive, offset = src, pos
	} else {
		tmp, err := os.CreateTemp("", "aether-soal-*.zip")
		if err != nil {
			return nil, fmt.Errorf("soalpkg: stage upload: %w", err)
		}
		defer os.Remove(tmp.Name())
		defer tmp.Close()
		archive = tmp
		dest = io.MultiWriter(tmp, hash)
	}
	n, err := io.Copy(dest, io.LimitReader(r, opts.MaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("soalpkg: read upload: %w", err)
	}
	if n > opts.MaxBytes {
		return nil, ErrTooLarge
	}
	checksum := hex.EncodeToString(hash.Sum(nil))
	zipReader, err := zip.NewReader(io.NewSectionReader(archive, offset, n), n)
	if err != nil {
		return nil, ErrNotZip
	}

	if opts.MaxFiles > 0 && len(zipReader.File) > opts.MaxFiles {
		return nil, ErrTooManyFiles
	}
	stripPrefix, ok := detectRootPrefix(zipReader)
	if !ok {
		return nil, ErrMissingIndex
	}
	budget := opts.MaxBytes * decompressedBombFactor
	if exceedsExtractionBudget(zipReader, budget) {
		return nil, ErrTooLarge
	}

	version := detectVersion(zipReader, stripPrefix)

	packageUUID := uuid.NewString()
	destDir := filepath.Join(baseDir, opts.TenantSlug, packageUUID)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, fmt.Errorf("soalpkg: create package dir: %w", err)
	}
	// Any failure after the directory exists triggers cleanup (Property 3).
	if err := extractZip(zipReader, destDir, stripPrefix, budget); err != nil {
		_ = os.RemoveAll(destDir)
		return nil, err
	}

	res := &StoreResult{PackageUUID: packageUUID, EntryPath: entryIspring, IspringVersion: version, TotalSize: n, Checksum: checksum, ClientKeyExposure: "server_only"}
	if _, err := os.Stat(filepath.Join(destDir, entryIspring)); errors.Is(err, os.ErrNotExist) {
		// A quiz of Crafter says itself what belongs to it, so nothing is guessed.
		quiz, err := crafter.Open(destDir)
		if err == nil {
			err = quiz.Verify(destDir)
		}
		if err != nil {
			_ = os.RemoveAll(destDir)
			return nil, err
		}
		res.EntryPath, res.Labels = crafter.Entry, quiz.Labels()
	}
	res.AnswerKeyJSON, res.AnswerKeyStatus, res.GradingSummaryJSON = extractAnswerKey(destDir)
	return res, nil
}

// extractAnswerKey reads the answer key of the extracted package (audit C1, D1). Extraction is
// best-effort: any failure yields ("", "none", "") and never fails the upload; the check that
// follows tells the teacher what is wrong.
func extractAnswerKey(destDir string) (string, string, string) {
	key, err := ReadStoredKey(destDir, nil)
	if err != nil {
		return "", ispring.AnswerKeyNone, ""
	}
	summary := ispring.SummarizeKey(key)
	summaryRaw, _ := json.Marshal(summary)
	if key.Status == ispring.AnswerKeyNone {
		return "", ispring.AnswerKeyNone, string(summaryRaw)
	}
	raw, err := json.Marshal(key)
	if err != nil {
		return "", ispring.AnswerKeyNone, string(summaryRaw)
	}
	return string(raw), key.Status, string(summaryRaw)
}

// entryName returns the archive entry name with backslashes normalised to forward
// slashes (Windows Compress-Archive writes "data\player.js", audit H2).
func entryName(f *zip.File) string {
	return strings.ReplaceAll(f.Name, "\\", "/")
}

// isIgnoredArchiveMeta reports whether an entry is macOS/OS archive noise (__MACOSX,
// .DS_Store, AppleDouble resource forks) that should be skipped during extraction.
func isIgnoredArchiveMeta(name string) bool {
	trimmed := strings.TrimPrefix(name, "./")
	if trimmed == "" {
		return true
	}
	if strings.HasPrefix(trimmed, "__MACOSX/") || trimmed == "__MACOSX" {
		return true
	}
	base := trimmed
	if idx := strings.LastIndex(trimmed, "/"); idx >= 0 {
		base = trimmed[idx+1:]
	}
	return base == ".DS_Store" || strings.HasPrefix(base, "._")
}

// normalizedEntry strips an optional single-folder wrapper prefix (from macOS Finder /
// Windows Explorer "Compress folder") and leading "./".
func normalizedEntry(f *zip.File, stripPrefix string) string {
	name := strings.TrimPrefix(entryName(f), "./")
	if stripPrefix != "" {
		name = strings.TrimPrefix(name, stripPrefix)
	}
	return name
}

// isRootIndex reports whether the entry is the package's root index.html (after optional
// single-folder unwrapping).
func isRootIndex(f *zip.File, stripPrefix string) bool {
	name := normalizedEntry(f, stripPrefix)
	return strings.EqualFold(name, "index.html")
}

// detectRootPrefix locates index.html, or the quiz of Crafter, either at archive root ("") or inside a single
// top-level wrapper directory ("<Folder>/", common when zipped via macOS Finder or Windows
// Explorer). Returns ("", false) if no valid root index.html exists.
func detectRootPrefix(zr *zip.Reader) (string, bool) {
	if prefix, ok := rootPrefix(zr, entryIspring); ok {
		return prefix, true
	}
	return rootPrefix(zr, crafter.Entry)
}

func rootPrefix(zr *zip.Reader, entry string) (string, bool) {
	// 1. Direct root index.html takes precedence.
	for _, f := range zr.File {
		name := strings.TrimPrefix(entryName(f), "./")
		if isIgnoredArchiveMeta(name) {
			continue
		}
		if strings.EqualFold(name, entry) {
			return "", true
		}
	}

	// 2. Check if all non-metadata entries share a single safe top-level directory containing index.html.
	var singleTop string
	hasIndexInTop := false
	for _, f := range zr.File {
		name := strings.TrimPrefix(entryName(f), "./")
		if isIgnoredArchiveMeta(name) {
			continue
		}
		// Any traversal entry will be rejected later during extraction; never unwrap unsafe prefixes.
		if strings.HasPrefix(name, "/") || strings.HasPrefix(name, "..") {
			return "", false
		}
		slash := strings.IndexByte(name, '/')
		if slash <= 0 {
			// A top-level file other than index.html means there is no single wrapper folder.
			return "", false
		}
		top := name[:slash+1]
		if singleTop == "" {
			singleTop = top
		} else if singleTop != top {
			return "", false
		}
		if strings.EqualFold(name[slash+1:], entry) {
			hasIndexInTop = true
		}
	}
	if singleTop != "" && hasIndexInTop {
		return singleTop, true
	}
	return "", false
}

// Compare before converting or adding unsigned ZIP sizes, then enforce
// the same budget on actual bytes written during extraction.
func exceedsExtractionBudget(zr *zip.Reader, remaining int64) bool {
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || strings.HasSuffix(entryName(f), "/") {
			continue
		}
		if f.UncompressedSize64 > uint64(min(remaining, perEntrySizeLimit)) {
			return true
		}
		remaining -= int64(f.UncompressedSize64)
	}
	return false
}

// detectVersion reads the head of index.html and returns the iSpring version if the
// marker comment is present, else nil. Never errors (best-effort, Req 3.6a).
func detectVersion(zr *zip.Reader, stripPrefix string) *string {
	for _, f := range zr.File {
		if !isRootIndex(f, stripPrefix) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil
		}
		head := make([]byte, 4096)
		n, _ := io.ReadFull(rc, head)
		_ = rc.Close()
		m := versionRe.FindSubmatch(head[:n])
		if m == nil {
			return nil
		}
		v := string(m[1])
		return &v
	}
	return nil
}

// extractZip writes every entry under destDir, rejecting any entry that resolves outside
// it (anti zip-slip, Req 3.3).
func extractZip(zr *zip.Reader, destDir, stripPrefix string, remaining int64) error {
	cleanDest := filepath.Clean(destDir)
	for _, f := range zr.File {
		// Windows Compress-Archive (PowerShell 5.1) writes "data\player.js"; on Linux that
		// would become a flat file literally named "data\player.js" and break index.html
		// (audit H2). Normalise to forward slashes before any path handling.
		rawName := entryName(f)
		if isIgnoredArchiveMeta(rawName) {
			continue
		}
		name := normalizedEntry(f, stripPrefix)
		if name == "" {
			continue
		}
		// Normalize root Index.html -> index.html so case-sensitive Linux servers always find it.
		if strings.EqualFold(name, "index.html") {
			name = "index.html"
		}
		mode := f.FileInfo().Mode()
		// Reject symlinks so an archive cannot plant a link that escapes the package dir on
		// extraction (review iSpring F6, Task 30).
		if mode&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to extract non-regular entry: %s", f.Name)
		}
		target := filepath.Join(destDir, filepath.FromSlash(name))
		if !isWithin(cleanDest, target) {
			return fmt.Errorf("%w: %s", ErrZipSlip, f.Name)
		}
		// Directory entries ("data/") are legitimate in most ZIP tools; they used to be
		// rejected by the IsRegular check below (audit H2).
		if f.FileInfo().IsDir() || strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		// Reject remaining non-regular entries (devices, pipes, sockets).
		if !mode.IsRegular() {
			return fmt.Errorf("refusing to extract non-regular entry: %s", f.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		n, err := copyZipEntry(f, target, min(remaining, perEntrySizeLimit))
		if err != nil {
			return err
		}
		remaining -= n
	}
	return nil
}

// perEntrySizeLimit caps the decompressed size of a single zip entry (256 MiB). A zip bomb
// inflates a tiny compressed entry into gigabytes; the cap aborts the copy before that
// exhausts disk/memory (review iSpring F6, Task 30).
const perEntrySizeLimit = 256 * 1024 * 1024

func copyZipEntry(f *zip.File, target string, limit int64) (int64, error) {
	rc, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer rc.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, err
	}
	n, copyErr := io.Copy(out, io.LimitReader(rc, limit+1))
	closeErr := out.Close()
	if n > limit {
		return 0, ErrTooLarge
	}
	if copyErr != nil {
		return 0, copyErr
	}
	return n, closeErr
}

// isWithin reports whether target resolves inside baseDir. It is the anti-traversal guard
// for both extraction (zip-slip) and serving.
func isWithin(baseDir, target string) bool {
	rel, err := filepath.Rel(baseDir, filepath.Clean(target))
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)
}

// CopyPackage copies the files of a package to a new folder and returns its uuid.
func CopyPackage(baseDir, tenantSlug, packageUUID string) (string, error) {
	id := uuid.NewString()
	if err := os.CopyFS(filepath.Join(baseDir, tenantSlug, id), os.DirFS(filepath.Join(baseDir, tenantSlug, packageUUID))); err != nil {
		return "", errors.Join(err, RemovePackage(baseDir, tenantSlug, id))
	}
	return id, nil
}

// RemovePackage deletes a package directory from disk (Requirement 3.10). It is a no-op
// (returns nil) when the directory is already gone, so callers can invoke it
// unconditionally after removing the metadata row.
func RemovePackage(baseDir, tenantSlug, packageUUID string) error {
	return os.RemoveAll(filepath.Join(baseDir, tenantSlug, packageUUID))
}
