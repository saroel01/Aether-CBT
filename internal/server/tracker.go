package server

import (
	"database/sql"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxTrackedDevices  = 500
	deviceRetentionTTL = 10 * time.Minute
)

// LANDevice represents a network device that recently accessed the Aether CBT server.
type LANDevice struct {
	IP           string `json:"ip"`
	ClientLabel  string `json:"clientLabel"`
	LastPath     string `json:"lastPath"`
	LastSeen     string `json:"lastSeen"`
	LastSeenUnix int64  `json:"lastSeenUnix"`
	RequestCount int64  `json:"requestCount"`
}

// ActiveParticipant represents a student currently logged into an exam session.
type ActiveParticipant struct {
	ParticipantID  int    `json:"participantId"`
	NoID           string `json:"noId"`
	FullName       string `json:"fullName"`
	ClassName      string `json:"className"`
	RoomName       string `json:"roomName"`
	SubjectName    string `json:"subjectName"`
	SessionName    string `json:"sessionName"`
	AnsweredCount  int    `json:"answeredCount"`
	TotalQuestions int    `json:"totalQuestions"`
	TabSwitchCount int    `json:"tabSwitchCount"`
	Locked         bool   `json:"locked"`
	LoginTime      string `json:"loginTime"`
	LastActivity   string `json:"lastActivity"`
}

// ConnectedClientsSnapshot summarizes active exam participants and recent LAN devices.
type ConnectedClientsSnapshot struct {
	ActiveSessions []ActiveParticipant `json:"activeSessions"`
	LANDevices     []LANDevice         `json:"lanDevices"`
}

type trackedDevice struct {
	ip           string
	clientLabel  string
	lastPath     string
	lastSeen     time.Time
	requestCount int64
}

// ClientTracker keeps a bounded in-memory view of recent client IPs hitting the server.
type ClientTracker struct {
	mu      sync.RWMutex
	devices map[string]*trackedDevice
	maxSize int
	ttl     time.Duration
}

// NewClientTracker initializes a bounded tracker with default capacity and retention.
func NewClientTracker() *ClientTracker {
	return &ClientTracker{
		devices: make(map[string]*trackedDevice),
		maxSize: maxTrackedDevices,
		ttl:     deviceRetentionTTL,
	}
}

// Record updates the activity entry for a client IP.
func (t *ClientTracker) Record(ip, userAgent, path string, now time.Time) {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return
	}
	label := classifyClientLabel(userAgent)
	cleanPath := classifyEndpointPath(path)

	t.mu.Lock()
	defer t.mu.Unlock()

	if existing, ok := t.devices[ip]; ok {
		existing.lastSeen = now
		existing.lastPath = cleanPath
		existing.requestCount++
		if label != "" && (existing.clientLabel == "" || existing.clientLabel == "Browser") {
			existing.clientLabel = label
		}
		return
	}

	if len(t.devices) >= t.maxSize {
		t.evictLocked(now)
	}

	t.devices[ip] = &trackedDevice{
		ip:           ip,
		clientLabel:  label,
		lastPath:     cleanPath,
		lastSeen:     now,
		requestCount: 1,
	}
}

// Snapshot returns recent devices sorted by most recently active first.
func (t *ClientTracker) Snapshot(now time.Time) []LANDevice {
	t.mu.RLock()
	defer t.mu.RUnlock()

	cutoff := now.Add(-t.ttl)
	out := make([]LANDevice, 0, len(t.devices))
	for _, dev := range t.devices {
		if dev.lastSeen.Before(cutoff) {
			continue
		}
		out = append(out, LANDevice{
			IP:           dev.ip,
			ClientLabel:  dev.clientLabel,
			LastPath:     dev.lastPath,
			LastSeen:     dev.lastSeen.Format(time.RFC3339),
			LastSeenUnix: dev.lastSeen.Unix(),
			RequestCount: dev.requestCount,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].LastSeenUnix != out[j].LastSeenUnix {
			return out[i].LastSeenUnix > out[j].LastSeenUnix
		}
		return out[i].IP < out[j].IP
	})
	return out
}

// Reset clears all tracked devices.
func (t *ClientTracker) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.devices = make(map[string]*trackedDevice)
}

func (t *ClientTracker) evictLocked(now time.Time) {
	cutoff := now.Add(-t.ttl)
	for ip, dev := range t.devices {
		if dev.lastSeen.Before(cutoff) {
			delete(t.devices, ip)
		}
	}
	if len(t.devices) < t.maxSize {
		return
	}
	var oldestIP string
	var oldestTime time.Time
	for ip, dev := range t.devices {
		if oldestIP == "" || dev.lastSeen.Before(oldestTime) {
			oldestIP = ip
			oldestTime = dev.lastSeen
		}
	}
	if oldestIP != "" {
		delete(t.devices, oldestIP)
	}
}

func classifyClientLabel(ua string) string {
	lower := strings.ToLower(ua)
	switch {
	case strings.Contains(lower, "seb/") || strings.Contains(lower, "safeexambrowser"):
		return "Safe Exam Browser"
	case strings.Contains(lower, "android"):
		return "Android"
	case strings.Contains(lower, "iphone") || strings.Contains(lower, "ipad"):
		return "iOS / iPadOS"
	case strings.Contains(lower, "cros"):
		return "Chromebook"
	case strings.Contains(lower, "edg/"):
		return "Microsoft Edge"
	case strings.Contains(lower, "firefox"):
		return "Firefox"
	case strings.Contains(lower, "chrome"):
		return "Chrome"
	case strings.Contains(lower, "safari"):
		return "Safari"
	default:
		return "Browser"
	}
}

func classifyEndpointPath(path string) string {
	switch {
	case strings.HasPrefix(path, "/api/student") || strings.HasPrefix(path, "/student"):
		return "Portal Peserta"
	case strings.HasPrefix(path, "/api/supervisor") || strings.HasPrefix(path, "/supervisor"):
		return "Portal Pengawas"
	case strings.HasPrefix(path, "/api/admin") || strings.HasPrefix(path, "/admin"):
		return "Portal Admin"
	case strings.HasPrefix(path, "/api/exam/content"):
		return "Materi Ujian"
	case strings.HasPrefix(path, "/api/ispring/webhook"):
		return "Pengiriman Jawaban"
	default:
		return "Akses Umum"
	}
}

// QueryActiveExamSessions lists active exam sessions from cek_login joined with participant details.
func QueryActiveExamSessions(database *sql.DB) ([]ActiveParticipant, error) {
	if database == nil {
		return []ActiveParticipant{}, nil
	}

	const query = `
		SELECT
			cl.peserta_id,
			COALESCE(p.no_id, ''),
			COALESCE(p.nama_peserta, 'Peserta'),
			COALESCE(k.nama_kelas, '-'),
			COALESCE(r.nama_ruang, '-'),
			COALESCE(m.nama_mapel, em.nama_mapel, '-'),
			COALESCE(es.nama, '-'),
			COALESCE(cl.answered_count, 0),
			COALESCE(cl.total_questions, 0),
			COALESCE(cl.tab_switch_count, 0),
			COALESCE(cl.locked, 0),
			COALESCE(CAST(cl.login_time AS TEXT), ''),
			COALESCE(CAST(cl.last_activity AS TEXT), '')
		FROM cek_login cl
		LEFT JOIN peserta p ON p.id = cl.peserta_id
		LEFT JOIN kelas k ON k.id = p.kelas_id
		LEFT JOIN ruang r ON r.id = COALESCE(cl.ruang_id, p.ruang_id)
		LEFT JOIN mapel m ON m.id = cl.mapel_id
		LEFT JOIN exam_session es ON es.id = cl.session_id
		LEFT JOIN exam e ON e.id = es.exam_id
		LEFT JOIN mapel em ON em.id = e.mapel_id
		ORDER BY COALESCE(cl.last_activity, cl.login_time) DESC
		LIMIT 200
	`

	rows, err := database.Query(query)
	if err != nil {
		return []ActiveParticipant{}, err
	}
	defer rows.Close()

	sessions := make([]ActiveParticipant, 0)
	for rows.Next() {
		var item ActiveParticipant
		var lockedInt int
		if err := rows.Scan(
			&item.ParticipantID,
			&item.NoID,
			&item.FullName,
			&item.ClassName,
			&item.RoomName,
			&item.SubjectName,
			&item.SessionName,
			&item.AnsweredCount,
			&item.TotalQuestions,
			&item.TabSwitchCount,
			&lockedInt,
			&item.LoginTime,
			&item.LastActivity,
		); err != nil {
			return sessions, err
		}
		item.Locked = lockedInt != 0
		sessions = append(sessions, item)
	}
	if err := rows.Err(); err != nil {
		return sessions, err
	}
	return sessions, nil
}
