package handoff

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/saroel01/aether-cbt/internal/crafter"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
)

const (
	// Leave space in the encrypted JSON for base64 expansion and wave metadata.
	MaxMediaBytes = 88 << 20
	maxMediaFiles = 5000
	maxMediaPath  = 1024
)

var (
	ErrInvalidMedia = errors.New("handoff: invalid exam media")
	errStorage      = errors.New("handoff: cannot access exam media")
	tenantSlug      = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
	reserved        = regexp.MustCompile(`(?i)^(CON|PRN|AUX|NUL|COM[1-9¹²³]|LPT[1-9¹²³]|CONIN\$|CONOUT\$)$`)
)

// Media contains exactly the extracted, unmodified assets served by soalpkg.
// Payload is a sorted sequence of (path length, slash path, data length, data)
// with uint64 big-endian lengths. It has no symlink, permissions, or compression
// metadata. The media digest is NOT the checksum of the teacher's uploaded ZIP.
// Send this only inside an authenticated and encrypted Exam envelope.
type Media struct {
	Digest  string `json:"digest"`
	Payload []byte `json:"payload"`
}

func mediaDigest(data []byte) string {
	h := sha256.New()
	h.Write([]byte("AETHER-CBT/SOAL/1\x00"))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// Require a path that can be served unchanged on Linux and Windows.
func portable(name string) bool {
	if name == "." || len(name) > maxMediaPath || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:\x00<>\"|?*") || strings.Count(name, "/") > 32 {
		return false
	}
	for _, r := range name {
		if r < 32 {
			return false
		}
	}
	for _, part := range strings.Split(name, "/") {
		stem, _, _ := strings.Cut(part, ".")
		if len(part) > 255 || strings.TrimRight(part, " .") != part || reserved.MatchString(strings.TrimRight(stem, " ")) {
			return false
		}
	}
	_, err := soalpkg.ResolvePath("package", filepath.FromSlash(name))
	return err == nil
}

func validID(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed.String() == id && parsed != uuid.Nil
}

func subdir(parent *os.Root, name string) (*os.Root, error) {
	fi, err := parent.Lstat(name)
	if err != nil || !fi.IsDir() {
		return nil, errStorage
	}
	dir, err := parent.OpenRoot(name)
	if err != nil {
		return nil, errStorage
	}
	return dir, nil
}

func openTenant(root, slug string, create bool) (*os.Root, error) {
	if root == "" || !tenantSlug.MatchString(slug) || !portable(slug) {
		return nil, ErrInvalidMedia
	}
	if create {
		if err := os.MkdirAll(root, 0700); err != nil {
			return nil, errStorage
		}
	}
	base, err := os.OpenRoot(root)
	if err != nil {
		return nil, errStorage
	}
	defer base.Close()
	if create {
		if err := base.Mkdir(slug, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, errStorage
		}
	}
	return subdir(base, slug)
}

// CaptureMedia scopes reads to the local, tenant-owned package selected by
// the DB. No uploaded archive or session token is copied.
func CaptureMedia(root, slug, packageUUID string) (*Media, error) {
	if !validID(packageUUID) {
		return nil, ErrInvalidMedia
	}
	tenant, err := openTenant(root, slug, false)
	if err != nil {
		return nil, err
	}
	defer tenant.Close()
	dir, err := subdir(tenant, packageUUID)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	sizes := make(map[string]int)
	var names []string
	total, entries := 0, 0
	err = fs.WalkDir(dir.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return errStorage
		}
		if name == "." {
			return nil
		}
		entries++
		if entries > maxMediaFiles {
			return soalpkg.ErrTooManyFiles
		}
		if !portable(name) {
			return ErrInvalidMedia
		}
		if d.IsDir() {
			return nil
		}
		fi, err := d.Info()
		if err != nil || !fi.Mode().IsRegular() || fi.Size() < 0 {
			return ErrInvalidMedia
		}
		if fi.Size() > int64(MaxMediaBytes-total-16-len(name)) {
			return soalpkg.ErrTooLarge
		}
		sizes[name] = int(fi.Size())
		total += 16 + len(name) + sizes[name]
		names = append(names, name)
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	payload := make([]byte, 0, total)
	for _, name := range names {
		payload = binary.BigEndian.AppendUint64(payload, uint64(len(name)))
		payload = append(payload, name...)
		payload = binary.BigEndian.AppendUint64(payload, uint64(sizes[name]))
		start := len(payload)
		payload = payload[:start+sizes[name]]
		f, err := dir.Open(filepath.FromSlash(name))
		if err != nil {
			return nil, errStorage
		}
		_, readErr := io.ReadFull(f, payload[start:])
		var extra [1]byte
		_, endErr := f.Read(extra[:])
		closeErr := f.Close()
		if readErr != nil || endErr != io.EOF || closeErr != nil {
			return nil, errStorage
		}
	}
	m := &Media{Digest: mediaDigest(payload), Payload: payload}
	if _, _, err := m.assets(); err != nil {
		return nil, err
	}
	return m, nil
}

type asset struct {
	name string
	data []byte
}

func readField(buf *bytes.Buffer) ([]byte, error) {
	if buf.Len() < 8 {
		return nil, ErrInvalidMedia
	}
	n := binary.BigEndian.Uint64(buf.Next(8))
	if n > uint64(buf.Len()) {
		return nil, ErrInvalidMedia
	}
	return buf.Next(int(n))[:n:n], nil
}

// assets lists the files and reports the one with the questions, which every package has.
func (m *Media) assets() ([]asset, []byte, error) {
	if m == nil || len(m.Payload) > MaxMediaBytes || mediaDigest(m.Payload) != m.Digest {
		return nil, nil, ErrInvalidMedia
	}
	buf := bytes.NewBuffer(m.Payload)
	files := []asset{}
	var index []byte
	// A file maps to the empty string; a directory retains its exact spelling.
	seen := make(map[string]string)
	var previous string
	for buf.Len() > 0 {
		if len(files) >= maxMediaFiles {
			return nil, nil, soalpkg.ErrTooManyFiles
		}
		path, err := readField(buf)
		if err != nil || len(path) > maxMediaPath {
			return nil, nil, ErrInvalidMedia
		}
		name := string(path)
		folded := strings.ToUpper(name)
		if _, found := seen[folded]; !portable(name) || name <= previous || found {
			return nil, nil, ErrInvalidMedia
		}
		previous = name
		seen[folded] = ""
		for i, c := range name {
			if c != '/' {
				continue
			}
			dir := name[:i]
			key := strings.ToUpper(dir)
			if previousDir, exists := seen[key]; exists && previousDir != dir {
				return nil, nil, ErrInvalidMedia
			}
			seen[key] = dir
		}
		if len(seen) > maxMediaFiles {
			return nil, nil, soalpkg.ErrTooManyFiles
		}
		content, err := readField(buf)
		if err != nil {
			return nil, nil, err
		}
		if name == "index.html" || name == crafter.Entry {
			index = content
		}
		files = append(files, asset{name, content})
	}
	if len(index) == 0 {
		return nil, nil, soalpkg.ErrMissingIndex
	}
	return files, index, nil
}

// File returns one file by its name, for reading the answer key again. The bytes alias the
// snapshot and must not be modified.
func (m *Media) File(name string) ([]byte, error) {
	files, _, err := m.assets()
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		if f.name == name {
			return f.data, nil
		}
	}
	return nil, fs.ErrNotExist
}

// InstallMedia validates all records before touching disk, writes to a private
// staging directory, then publishes under a new local UUID in one rename.
// Call RemoveMedia with the returned UUID if the surrounding SQL work fails.
func InstallMedia(root, slug string, m *Media) (string, error) {
	files, _, err := m.assets()
	if err != nil {
		return "", err
	}
	tenant, err := openTenant(root, slug, true)
	if err != nil {
		return "", err
	}
	defer tenant.Close()
	id := uuid.NewString()
	tmp := ".incoming-" + id
	if err := tenant.Mkdir(tmp, 0700); err != nil {
		return "", errStorage
	}
	defer tenant.RemoveAll(tmp)
	stage, err := tenant.OpenRoot(tmp)
	if err != nil {
		return "", errStorage
	}
	for _, file := range files {
		if err = writeAsset(stage, file); err != nil {
			break
		}
	}
	if closeErr := stage.Close(); err != nil || closeErr != nil {
		return "", errStorage
	}
	if err = tenant.Rename(tmp, id); err != nil {
		return "", errStorage
	}
	return id, nil
}

func writeAsset(stage *os.Root, file asset) error {
	path := filepath.FromSlash(file.name)
	if err := stage.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return errStorage
	}
	f, err := stage.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errStorage
	}
	_, writeErr := f.Write(file.data)
	if err = f.Close(); err != nil || writeErr != nil {
		return errStorage
	}
	return nil
}

// RemoveMedia compensates for a failed DB import. The UUID must be the local
// value returned by InstallMedia, never an identifier supplied by a peer.
func RemoveMedia(root, slug, packageUUID string) error {
	if !validID(packageUUID) {
		return ErrInvalidMedia
	}
	tenant, err := openTenant(root, slug, false)
	if err != nil {
		return err
	}
	defer tenant.Close()
	if err = tenant.RemoveAll(packageUUID); err != nil {
		return errStorage
	}
	return nil
}
