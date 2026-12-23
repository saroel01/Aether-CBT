package soalpkg

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/saroel01/aether-cbt/internal/ispring"
)

// CheckPackage inspects an extracted package for defects that would disturb an exam:
// questions without a key or points and files that are missing, empty or damaged.
func CheckPackage(packageDir string) (ispring.CheckReport, error) {
	html, err := os.ReadFile(filepath.Join(packageDir, "index.html"))
	if err != nil {
		return ispring.CheckReport{}, fmt.Errorf("soalpkg: read package entry: %w", err)
	}
	// Without a readable player the report says that the exam settings cannot be applied.
	player, _ := os.ReadFile(filepath.Join(packageDir, "data", "player.js"))
	return ispring.CheckPackage(html, player, func(rel string) string { return assetProblem(packageDir, rel) }), nil
}

// assetProblem uses the same lookup as content serving, so a file is only reported when a
// participant would not receive it either.
func assetProblem(packageDir, rel string) string {
	f, info, err := OpenAsset(packageDir, filepath.FromSlash(rel))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "tidak ada di dalam ZIP"
		}
		return "tidak dapat dibuka"
	}
	defer f.Close()
	if info.Size() == 0 {
		return "rusak (filenya kosong)"
	}
	switch strings.ToLower(filepath.Ext(rel)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
	default:
		return ""
	}
	head := make([]byte, 512)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "tidak dapat dibuka"
	}
	kind := http.DetectContentType(head[:n])
	if !strings.HasPrefix(kind, "image/") {
		return "rusak"
	}
	// PNG closes with an IEND chunk; without it the picture was cut short. JPEG files in the
	// wild may omit their end marker or carry trailing data, so they are not judged here.
	tail := make([]byte, min(info.Size(), 64))
	if _, err := f.ReadAt(tail, info.Size()-int64(len(tail))); err != nil && !errors.Is(err, io.EOF) {
		return "tidak dapat dibuka"
	}
	if kind == "image/png" && !bytes.Contains(tail, []byte("IEND")) {
		return "rusak (terpotong)"
	}
	return ""
}
