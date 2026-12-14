package ops

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"
)

const (
	instanceManifestName       = "instance-manifest.json"
	instanceFormat             = "aether-cbt-instance-v1"
	instanceMaxEntries         = 100000
	instanceMaxBytes     int64 = 16 << 30
	instanceManifestMax        = 32 << 20
	instanceDiskSlack          = 64 << 20
)

type instanceEntry struct {
	Size      int64  `json:"bytes"`
	SHA256    string `json:"sha256,omitempty"`
	Directory bool   `json:"directory,omitempty"`
}

type InstanceManifest struct {
	Format     string                   `json:"format"`
	CreatedAt  string                   `json:"createdAt"`
	AppVersion string                   `json:"appVersion"`
	Entries    map[string]instanceEntry `json:"entries"`
}

// BackupInstance is an OFFLINE operation. Stopping every process using this
// data directory is a prerequisite: SQLite consistency alone cannot freeze
// both the filesystem queue and the exam packages.
func BackupInstance(dataDir, output, appVersion string) (*InstanceManifest, error) {
	if dataDir == "" || output == "" {
		return nil, errors.New("folder data dan tujuan cadangan wajib diisi")
	}
	real, err := filepath.EvalSymlinks(dataDir)
	if err != nil {
		return nil, err
	}
	dataDir, err = filepath.Abs(real)
	if err != nil {
		return nil, err
	}
	output, err = instanceDestination(output)
	if err != nil {
		return nil, err
	}
	if ensureWithinBase(dataDir, output) == nil {
		return nil, errors.New("simpan arsip di luar folder data")
	}
	if err = absentInstancePath(output); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dataDir, archiveDBEntryName)
	info, err := os.Lstat(dbPath)
	if err != nil {
		return nil, fmt.Errorf("basis data sumber: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 {
		return nil, errors.New("basis data sumber harus berkas SQLite biasa dan tidak kosong")
	}

	var paths []string
	var filesBytes int64
	for _, area := range []string{"queue", "soal"} {
		folder := filepath.Join(dataDir, area)
		root, err := os.Lstat(folder)
		if err != nil {
			return nil, fmt.Errorf("folder %s wajib ada: %w", area, err)
		}
		if !root.IsDir() {
			return nil, fmt.Errorf("folder %s bukan direktori biasa", area)
		}
		if err = filepath.WalkDir(folder, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if len(paths) >= instanceMaxEntries-1 {
				return errors.New("jumlah entri cadangan melebihi batas")
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			if !info.IsDir() && !info.Mode().IsRegular() {
				return fmt.Errorf("hanya berkas/direktori biasa boleh dicadangkan: %s", p)
			}
			if !info.IsDir() {
				if info.Size() > instanceMaxBytes-filesBytes {
					return errors.New("isi cadangan melebihi 16 GiB")
				}
				filesBytes += info.Size()
			}
			paths = append(paths, p)
			return nil
		}); err != nil {
			return nil, err
		}
	}

	walBytes := int64(0)
	if wal, e := os.Lstat(dbPath + "-wal"); e == nil {
		if !wal.Mode().IsRegular() || wal.Size() > instanceMaxBytes {
			return nil, errors.New("WAL sumber bukan berkas biasa atau terlalu besar")
		}
		walBytes = wal.Size()
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	if info.Size() > instanceMaxBytes-filesBytes {
		return nil, errors.New("isi cadangan melebihi 16 GiB")
	}
	// Both the compressed archive and a verified SQLite snapshot need space.
	if err = instanceFree(filepath.Dir(output), filesBytes+2*(info.Size()+walBytes)+instanceDiskSlack); err != nil {
		return nil, err
	}
	staging, err := os.MkdirTemp(filepath.Dir(output), ".aether-instance-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(staging)
	snapshot := filepath.Join(staging, archiveDBEntryName)
	if _, err = BackupDatabase(dbPath, snapshot); err != nil {
		return nil, fmt.Errorf("snapshot SQLite: %w", err)
	}

	f, err := os.OpenFile(filepath.Join(staging, "instance.tar.gz"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	z := gzip.NewWriter(f)
	tw := tar.NewWriter(z)
	manifest := &InstanceManifest{Format: instanceFormat, CreatedAt: time.Now().UTC().Format(time.RFC3339), AppVersion: appVersion, Entries: map[string]instanceEntry{}}
	var total int64
	add := func(filename, name string) error {
		entry, err := writeInstanceEntry(tw, filename, name, instanceMaxBytes-total)
		if err != nil {
			return err
		}
		total += entry.Size
		manifest.Entries[name] = entry
		return nil
	}
	if err = add(snapshot, archiveDBEntryName); err != nil {
		return nil, err
	}
	for _, p := range paths {
		rel, err := filepath.Rel(dataDir, p)
		if err != nil {
			return nil, err
		}
		name := filepath.ToSlash(rel)
		if !(strings.HasPrefix(name, "queue/") || strings.HasPrefix(name, "soal/") || name == "queue" || name == "soal") {
			return nil, errors.New("folder sumber berubah selama cadangan")
		}
		if err = add(p, name); err != nil {
			return nil, err
		}
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}
	if len(raw) > instanceManifestMax {
		return nil, errors.New("manifest cadangan terlalu besar")
	}
	if err = writeBytesToTar(tw, instanceManifestName, raw); err != nil {
		return nil, err
	}
	if err = tw.Close(); err != nil {
		return nil, err
	}
	if err = z.Close(); err != nil {
		return nil, err
	}
	if err = f.Sync(); err != nil {
		return nil, err
	}
	if err = f.Close(); err != nil {
		return nil, err
	}
	// Re-read the bytes before publishing. This also runs outside the live volume.
	if _, err = readInstance(f.Name(), ""); err != nil {
		return nil, fmt.Errorf("verifikasi arsip: %w", err)
	}
	// Publish with an atomic no-replace operation on the same local volume.
	if err = os.Link(f.Name(), output); err != nil {
		return nil, fmt.Errorf("simpan arsip baru: %w", err)
	}
	if err = syncInstanceDir(filepath.Dir(output)); err != nil {
		return nil, err
	}
	return manifest, nil
}

// RestoreInstance reconstructs and verifies a cold backup in a staging
// directory. It only publishes a new data directory; never overwrite the
// existing one or merge two queue histories.
func RestoreInstance(archive, destination string) (*InstanceManifest, error) {
	if archive == "" || destination == "" {
		return nil, errors.New("sumber arsip dan folder pemulihan wajib diisi")
	}
	destination, err := instanceDestination(destination)
	if err != nil {
		return nil, err
	}
	if err = absentInstancePath(destination); err != nil {
		return nil, err
	}
	before, err := readInstance(archive, "")
	if err != nil {
		return nil, err
	}
	var size int64
	for _, entry := range before.Entries {
		size += entry.Size
	}
	if err = instanceFree(filepath.Dir(destination), size+instanceDiskSlack); err != nil {
		return nil, err
	}
	staging, err := os.MkdirTemp(filepath.Dir(destination), ".aether-restore-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(staging)
	restored, err := readInstance(archive, staging)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(before, restored) {
		return nil, errors.New("arsip berubah ketika dipulihkan")
	}
	if err = VerifySQLiteFile(filepath.Join(staging, archiveDBEntryName)); err != nil {
		return nil, fmt.Errorf("uji basis data arsip: %w", err)
	}
	dirs, err := instanceDirs(staging)
	if err != nil {
		return nil, err
	}
	for _, d := range dirs {
		if err = syncInstanceDir(d); err != nil {
			return nil, err
		}
	}
	if err = absentInstancePath(destination); err != nil {
		return nil, err
	}
	if err = publishInstanceDir(staging, destination); err != nil {
		return nil, fmt.Errorf("simpan hasil pemulihan: %w", err)
	}
	if err = syncInstanceDir(filepath.Dir(destination)); err != nil {
		return nil, err
	}
	return restored, nil
}

func instanceDirs(root string) ([]string, error) {
	// Sync nested directories before the root, not just file contents. The
	// inventory includes all source dirs including empty ones.
	dirs := []string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() {
			dirs = append(dirs, p)
		}
		return nil
	})
	for i, j := 0, len(dirs)-1; i < j; i, j = i+1, j-1 {
		dirs[i], dirs[j] = dirs[j], dirs[i]
	}
	return dirs, err
}

func syncInstanceDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	} // directory Fsync is not portable on Windows
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func instanceFree(p string, bytes int64) error {
	free, _, err := DiskSpace(p)
	if err != nil {
		return err
	}
	if free < uint64(bytes) {
		return fmt.Errorf("ruang penyimpanan tidak cukup: perlu %d byte kosong di %s", bytes, p)
	}
	return nil
}

func instanceDestination(candidate string) (string, error) {
	a, err := filepath.Abs(candidate)
	if err != nil {
		return "", err
	}
	if a == filepath.Dir(a) {
		return "", errors.New("tujuan tidak boleh berupa root filesystem")
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(a))
	if err != nil {
		return "", fmt.Errorf("buat direktori induk tujuan lebih dahulu: %w", err)
	}
	return filepath.Join(dir, filepath.Base(a)), nil
}

func absentInstancePath(dest string) error {
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("tujuan sudah ada, pemulihan/cadangan tidak akan menimpa: %s", dest)
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}

func instancePath(name string) bool {
	if name == "" || len(name) > 2048 || strings.ContainsAny(name, ":\\\x00") || strings.HasPrefix(name, "/") || path.Clean(name) != name {
		return false
	}
	return name == archiveDBEntryName || name == "queue" || name == "soal" || strings.HasPrefix(name, "queue/") || strings.HasPrefix(name, "soal/")
}

func writeInstanceEntry(tw *tar.Writer, filename, name string, remaining int64) (instanceEntry, error) {
	if !instancePath(name) {
		return instanceEntry{}, fmt.Errorf("nama path tidak dapat dicadangkan: %s", name)
	}
	i, err := os.Lstat(filename)
	if err != nil {
		return instanceEntry{}, err
	}
	if i.IsDir() {
		return instanceEntry{Directory: true}, tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeDir, Mode: 0700})
	}
	if !i.Mode().IsRegular() || i.Size() > remaining {
		return instanceEntry{}, fmt.Errorf("berkas bukan biasa atau melebihi ukuran cadangan: %s", name)
	}
	f, err := os.Open(filename)
	if err != nil {
		return instanceEntry{}, err
	}
	defer f.Close()
	now, err := f.Stat()
	if err != nil {
		return instanceEntry{}, err
	}
	if !os.SameFile(i, now) || i.Size() != now.Size() {
		return instanceEntry{}, fmt.Errorf("%s berubah saat cadangan; hentikan aplikasi", name)
	}
	if err = tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Typeflag: tar.TypeReg, Size: i.Size()}); err != nil {
		return instanceEntry{}, err
	}
	sum := sha256.New()
	if _, err = io.CopyN(io.MultiWriter(tw, sum), f, i.Size()); err != nil {
		return instanceEntry{}, err
	}
	after, err := f.Stat()
	if err != nil {
		return instanceEntry{}, err
	}
	if after.Size() != i.Size() || !after.ModTime().Equal(i.ModTime()) {
		return instanceEntry{}, fmt.Errorf("%s berubah saat cadangan; hentikan aplikasi", name)
	}
	return instanceEntry{Size: i.Size(), SHA256: hex.EncodeToString(sum.Sum(nil))}, nil
}

func readInstance(archive, dest string) (*InstanceManifest, error) {
	info, err := os.Lstat(archive)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("arsip harus berupa berkas biasa")
	}
	f, err := os.Open(archive)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	compressed := bufio.NewReader(f)
	z, err := gzip.NewReader(compressed)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	z.Multistream(false)
	// Bound all decompressed bytes, including header and padding overhead.
	read := &io.LimitedReader{R: z, N: instanceMaxBytes + (640 << 20)}
	tr := tar.NewReader(read)
	actual := map[string]instanceEntry{}
	var manifest *InstanceManifest
	var total int64
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		name := strings.TrimSuffix(h.Name, "/")
		if manifest != nil {
			return nil, errors.New("manifest arsip harus berada di entri terakhir")
		}
		if name == instanceManifestName {
			if h.Typeflag != tar.TypeReg || h.Size < 1 || h.Size > instanceManifestMax {
				return nil, errors.New("manifest arsip tidak valid")
			}
			raw, err := io.ReadAll(tr)
			if err != nil {
				return nil, err
			}
			manifest = new(InstanceManifest)
			if err = json.Unmarshal(raw, manifest); err != nil {
				return nil, err
			}
			continue
		}
		if !instancePath(name) || len(actual) >= instanceMaxEntries {
			return nil, errors.New("skema path atau jumlah entri arsip tidak valid")
		}
		if _, dup := actual[name]; dup {
			return nil, fmt.Errorf("entri arsip ganda: %s", name)
		}
		if h.Typeflag != tar.TypeDir && h.Typeflag != tar.TypeReg {
			return nil, fmt.Errorf("jenis entri arsip tidak didukung: %s", name)
		}
		if (name == "queue" || name == "soal") && h.Typeflag != tar.TypeDir {
			return nil, errors.New("queue dan soal harus berupa folder")
		}
		if parent := path.Dir(name); parent != "." && !actual[parent].Directory {
			return nil, fmt.Errorf("direktori induk tidak ada sebelum %s", name)
		}
		var target string
		if dest != "" {
			target = filepath.Join(dest, filepath.FromSlash(name))
			if err = ensureWithinBase(dest, target); err != nil {
				return nil, err
			}
		}
		if h.Typeflag == tar.TypeDir {
			if h.Size != 0 || name == archiveDBEntryName {
				return nil, errors.New("entri folder arsip tidak valid")
			}
			if target != "" {
				if err = os.Mkdir(target, 0700); err != nil {
					return nil, err
				}
			}
			actual[name] = instanceEntry{Directory: true}
			continue
		}
		if h.Size < 0 || h.Size > instanceMaxBytes-total {
			return nil, errors.New("ukuran arsip melebihi batas pemulihan")
		}
		sum := sha256.New()
		if target != "" {
			out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if err != nil {
				return nil, err
			}
			_, err = io.CopyN(io.MultiWriter(out, sum), tr, h.Size)
			if err == nil {
				err = out.Sync()
			}
			closeErr := out.Close()
			if err != nil || closeErr != nil {
				return nil, errors.Join(err, closeErr)
			}
		} else if _, err = io.CopyN(sum, tr, h.Size); err != nil {
			return nil, err
		}
		actual[name] = instanceEntry{Size: h.Size, SHA256: hex.EncodeToString(sum.Sum(nil))}
		total += h.Size
	}
	var b [1]byte
	if n, endErr := z.Read(b[:]); n != 0 || endErr != io.EOF {
		return nil, fmt.Errorf("arsip tidak selesai atau rusak: %w", endErr)
	}
	if _, endErr := compressed.Peek(1); endErr != io.EOF {
		return nil, errors.New("terdapat data tambahan setelah arsip")
	}
	if manifest == nil || manifest.Format != instanceFormat || actual[archiveDBEntryName].Size == 0 || !actual["queue"].Directory || !actual["soal"].Directory || !reflect.DeepEqual(manifest.Entries, actual) {
		return nil, errors.New("manifest atau jumlah/isi berkas tidak cocok; pemulihan dibatalkan")
	}
	return manifest, nil
}
