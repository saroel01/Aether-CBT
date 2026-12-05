package soalpkg

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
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

// headOpenRe matches the opening <head ...> tag, case-insensitive. The shim is injected
// immediately after it so the network-layer overrides are installed before the player
// loads (Requirement 9.1, AD-3).
var headOpenRe = regexp.MustCompile(`(?i)<head[^>]*>`)

// ServeIndexWithShim streams the package's entry HTML with the shim injected right after
// the opening <head> tag. The file on disk is never modified - the injection exists only
// in the response stream (Requirement 9.5, Property 12).
//
// Note: the entry HTML is read fully so the injection point can be located. At very large
// scale this can be made streaming (scan for <head> then io.Copy the tail) - tracked as a
// follow-up to AD-4.
func ServeIndexWithShim(w io.Writer, packageDir, entryPath string, ctx ShimContext) error {
	target, err := ResolvePath(packageDir, entryPath)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	// Strip iSpring's mobile-launcher redirect BEFORE injecting the shim. Published packages
	// redirect to ismplayer.html on iOS/Android, which would break the inline exam iframe. Doing
	// it here (server-side) is layer 1 of the defense-in-depth; the shim's client-side
	// location.replace/assign override is layer 3 and catches any future redirect variant the
	// regex might miss (Requirement: P1).
	data = StripMobileLauncherRedirect(data)
	_, err = w.Write(injectShim(data, ctx))
	return err
}

func injectShim(html []byte, ctx ShimContext) []byte {
	block := []byte(InjectionHTML(ctx))
	loc := headOpenRe.FindIndex(html)
	if loc == nil {
		// No <head> tag: prepend the shim so it still runs before any body script.
		return append(block, html...)
	}
	out := make([]byte, 0, len(html)+len(block))
	out = append(out, html[:loc[1]]...) // through the end of <head...>
	out = append(out, block...)
	out = append(out, html[loc[1]:]...)
	return out
}
