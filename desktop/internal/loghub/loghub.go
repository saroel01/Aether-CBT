package loghub

import (
	"bytes"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const DefaultCapacity = 500

// Entry represents a single log line stored in the bounded ring buffer.
type Entry struct {
	ID        int64  `json:"id"`
	Timestamp string `json:"timestamp"`
	Level     string `json:"level"` // "info", "warn", "error", "http"
	Source    string `json:"source"`
	Message   string `json:"message"`
}

// Hub maintains a bounded thread-safe ring buffer of log entries and pushes each new entry
// to an optional listener callback (e.g. Wails EventsEmit).
type Hub struct {
	mu       sync.RWMutex
	entries  []Entry
	capacity int
	seq      atomic.Int64
	listener func(Entry)
	daily    *Daily
}

// New creates a Hub with the specified maximum ring-buffer capacity.
func New(capacity int) *Hub {
	if capacity <= 0 {
		capacity = DefaultCapacity
	}
	return &Hub{
		entries:  make([]Entry, 0, capacity),
		capacity: capacity,
	}
}

// SetListener registers a callback invoked asynchronously or immediately on new entries.
func (h *Hub) SetListener(fn func(Entry)) {
	h.mu.Lock()
	h.listener = fn
	h.mu.Unlock()
}

// KeepDaily also writes every note to a file per day.
func (h *Hub) KeepDaily(daily *Daily) {
	h.mu.Lock()
	h.daily = daily
	h.mu.Unlock()
}

// Add appends a structured log entry and emits it to the active listener.
func (h *Hub) Add(level, source, message string) Entry {
	msg := strings.TrimSpace(message)
	if msg == "" {
		return Entry{}
	}
	if level == "" {
		level = "info"
	}
	if source == "" {
		source = "system"
	}

	now := time.Now()
	entry := Entry{
		ID:        h.seq.Add(1),
		Timestamp: now.Format("15:04:05"),
		Level:     level,
		Source:    source,
		Message:   msg,
	}

	h.mu.Lock()
	if len(h.entries) >= h.capacity {
		copy(h.entries, h.entries[1:])
		h.entries[len(h.entries)-1] = entry
	} else {
		h.entries = append(h.entries, entry)
	}
	cb, daily := h.listener, h.daily
	h.mu.Unlock()

	if daily != nil {
		daily.write(entry, now)
	}
	if cb != nil {
		cb(entry)
	}
	return entry
}

// List returns a copy of all buffered entries in chronological order.
func (h *Hub) List() []Entry {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]Entry, len(h.entries))
	copy(out, h.entries)
	return out
}

// Clear empties the ring buffer.
func (h *Hub) Clear() {
	h.mu.Lock()
	h.entries = h.entries[:0]
	h.mu.Unlock()
}

// StdLogWriter returns an io.Writer suitable for log.SetOutput that forwards output to
// mirror (e.g. os.Stderr) while ingesting lines into the Hub.
func (h *Hub) StdLogWriter(mirror io.Writer) io.Writer {
	return &stdWriter{
		hub:    h,
		mirror: mirror,
	}
}

type stdWriter struct {
	hub    *Hub
	mirror io.Writer
}

func (w *stdWriter) Write(p []byte) (int, error) {
	if w.mirror != nil {
		_, _ = w.mirror.Write(p)
	}
	for _, rawLine := range bytes.Split(p, []byte{'\n'}) {
		line := strings.TrimSpace(string(rawLine))
		if line == "" {
			continue
		}
		// Strip standard Go log prefix "2006/01/02 15:04:05 " if present.
		if len(line) > 20 && line[4] == '/' && line[7] == '/' && line[10] == ' ' && line[19] == ' ' {
			line = strings.TrimSpace(line[20:])
		}
		level, source := classifyLine(line)
		w.hub.Add(level, source, line)
	}
	return len(p), nil
}

func classifyLine(line string) (string, string) {
	lower := strings.ToLower(line)
	source := "server"
	switch {
	case strings.Contains(lower, "[worker]"):
		source = "worker"
	case strings.Contains(lower, "[queue]"):
		source = "queue"
	case strings.Contains(lower, "database") || strings.Contains(lower, "migration"):
		source = "database"
	}

	switch {
	case strings.Contains(lower, "error") || strings.Contains(lower, "fatal") || strings.Contains(lower, "panic") || strings.Contains(lower, "gagal"):
		return "error", source
	case strings.Contains(lower, "warn") || strings.Contains(lower, "peringatan"):
		return "warn", source
	default:
		return "info", source
	}
}
