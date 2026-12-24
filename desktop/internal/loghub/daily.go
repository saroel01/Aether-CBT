package loghub

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	dailyKeep     = 30
	dailyMaxBytes = 20 << 20
)

var dailyName = regexp.MustCompile(`^catatan-\d{4}-\d{2}-\d{2}\.log$`)

// Daily keeps the notes of each day in a file, so what happened during an exam can still be
// read after the app was closed. Trouble with the file never disturbs the server.
type Daily struct {
	mu   sync.Mutex
	dir  func() string
	file *os.File
	path string
	size int64
}

// NewDaily writes into dir(), which may change while the app runs.
func NewDaily(dir func() string) *Daily { return &Daily{dir: dir} }

// Path is today's file.
func (d *Daily) Path(now time.Time) string {
	return filepath.Join(d.dir(), "catatan-"+now.Format(time.DateOnly)+".log")
}

func (d *Daily) write(entry Entry, now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if path := d.Path(now); path != d.path || d.file == nil {
		d.closeLocked()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		d.file, d.path, d.size = file, path, 0
		if info, err := file.Stat(); err == nil {
			d.size = info.Size()
		}
		pruneDaily(filepath.Dir(path))
	}
	if d.size >= dailyMaxBytes {
		return
	}
	message := strings.NewReplacer("\r", " ", "\n", " ").Replace(entry.Message)
	n, err := fmt.Fprintf(d.file, "%s %s [%s] %s: %s\n", now.Format(time.DateOnly), entry.Timestamp, entry.Level, entry.Source, message)
	d.size += int64(n)
	if err != nil {
		d.closeLocked() // the next note tries again
	}
}

// Close releases the file. A later note opens it again.
func (d *Daily) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closeLocked()
}

func (d *Daily) closeLocked() {
	if d.file != nil {
		_ = d.file.Close()
	}
	d.file, d.path = nil, ""
}

func pruneDaily(dir string) {
	entries, err := os.ReadDir(dir) // sorted by name, so the oldest day comes first
	if err != nil {
		return
	}
	var names []string
	for _, entry := range entries {
		if entry.Type().IsRegular() && dailyName.MatchString(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	for _, name := range names[:max(0, len(names)-dailyKeep)] {
		_ = os.Remove(filepath.Join(dir, name))
	}
}
