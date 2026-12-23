package soalpkg

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ErrPathTraversal is returned when a requested content path resolves outside the package
// directory (Requirement 8.3, Property 4).
var ErrPathTraversal = errors.New("soalpkg: requested path escapes the package directory")

// ResolvePath joins relPath onto packageDir and rejects any result that escapes the
// package directory (Requirement 8.3, Property 4).
func ResolvePath(packageDir, relPath string) (string, error) {
	target := filepath.Join(packageDir, relPath)
	if !isWithin(packageDir, target) {
		return "", ErrPathTraversal
	}
	return target, nil
}

// resolveCaseInsensitive walks relPath segment-by-segment inside packageDir using
// case-insensitive matching so Windows-authored iSpring packages with inconsistent asset
// casing continue to serve cleanly on case-sensitive Linux filesystems.
func resolveCaseInsensitive(packageDir, relPath string) (string, bool) {
	cleanRel := filepath.Clean(relPath)
	if cleanRel == "." || cleanRel == "" {
		return "", false
	}
	parts := strings.Split(filepath.ToSlash(cleanRel), "/")
	cur := filepath.Clean(packageDir)
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", false
		}
		entries, err := os.ReadDir(cur)
		if err != nil {
			return "", false
		}
		matched := ""
		for _, e := range entries {
			if strings.EqualFold(e.Name(), seg) {
				matched = e.Name()
				break
			}
		}
		if matched == "" {
			return "", false
		}
		cur = filepath.Join(cur, matched)
		if !isWithin(packageDir, cur) {
			return "", false
		}
	}
	return cur, true
}

// OpenAsset resolves relPath safely inside packageDir (with case-insensitive fallback on
// Linux for Windows-authored iSpring packages) and returns the opened regular file and its
// FileInfo. Callers own closing the returned file.
func OpenAsset(packageDir, relPath string) (*os.File, os.FileInfo, error) {
	target, err := ResolvePath(packageDir, relPath)
	if err != nil {
		return nil, nil, err
	}
	f, err := os.Open(target)
	if err != nil {
		if os.IsNotExist(err) {
			if alt, ok := resolveCaseInsensitive(packageDir, relPath); ok {
				if altFile, altErr := os.Open(alt); altErr == nil {
					f = altFile
					err = nil
				}
			}
		}
		if err != nil {
			return nil, nil, err
		}
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	if info.IsDir() {
		_ = f.Close()
		return nil, nil, &os.PathError{Op: "open", Path: relPath, Err: os.ErrNotExist}
	}
	return f, info, nil
}

// ServeContent streams the resolved file to w without loading it fully into memory
// (Requirement 8.6, 13.3). A missing file surfaces as an os.PathError for the caller to
// map to HTTP 404.
func ServeContent(w io.Writer, packageDir, relPath string) error {
	f, _, err := OpenAsset(packageDir, relPath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}
