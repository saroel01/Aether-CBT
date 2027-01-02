package main

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/soal"
	"github.com/saroel01/aether-cbt/internal/utils"
)

type lanEndpointStats struct {
	Name   string
	Count  int
	Errors int
	P50    time.Duration
	P95    time.Duration
	P99    time.Duration
	Max    time.Duration
}

type lanMetrics struct {
	mu      sync.Mutex
	samples map[string][]time.Duration
	errors  map[string]int
}

func newLanMetrics() *lanMetrics {
	return &lanMetrics{
		samples: make(map[string][]time.Duration),
		errors:  make(map[string]int),
	}
}

func (m *lanMetrics) add(name string, d time.Duration, ok bool) {
	m.mu.Lock()
	m.samples[name] = append(m.samples[name], d)
	if !ok {
		m.errors[name]++
	}
	m.mu.Unlock()
}

func (m *lanMetrics) summarize(order []string) []lanEndpointStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]lanEndpointStats, 0, len(order))
	for _, name := range order {
		s := append([]time.Duration(nil), m.samples[name]...)
		if len(s) == 0 {
			continue
		}
		sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
		pct := func(p float64) time.Duration {
			idx := int(float64(len(s)-1) * p)
			if idx < 0 {
				idx = 0
			}
			if idx >= len(s) {
				idx = len(s) - 1
			}
			return s[idx]
		}
		out = append(out, lanEndpointStats{
			Name:   name,
			Count:  len(s),
			Errors: m.errors[name],
			P50:    pct(0.50),
			P95:    pct(0.95),
			P99:    pct(0.99),
			Max:    s[len(s)-1],
		})
	}
	return out
}

type lanAttemptExpectation struct {
	PesertaID    int
	NoID         string
	DeviceID     string
	JWTToken     string
	ContentToken string
	AttemptToken string
	Right        []soal.Answer // every question answered, the way this student sees them
	ReceiptID    string
	PayloadHash  string
	ACKed        bool
}

func pickFreePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

// The exam of the simulation. The browser test keeps to one question.
const (
	loadChoices = 60
	loadEssays  = 5
	essayLength = 1000
)

func buildMockISpringHTMLWithKey(choices, essays int) (string, string) {
	points := func(n float64) map[string]any { return map[string]any{"t": "byQuestion", "pt": n} }
	option := func(text string, right bool) map[string]any {
		return map[string]any{"t": map[string]any{"d": []any{text}}, "c": right}
	}
	questions := []any{}
	for i := 1; i <= choices; i++ {
		q := map[string]any{
			"i":  fmt.Sprintf("q%d", i),
			"tp": "MultipleChoice",
			"D":  map[string]any{"d": []any{fmt.Sprintf("Soal %d: ibu kota Indonesia?", i)}},
			"s":  map[string]any{"s": true, "e": points(10)},
			"C":  map[string]any{"chs": []any{option("Jakarta", true), option("Bandung", false)}},
		}
		if i == 1 {
			q["D"] = map[string]any{"d": []any{"Ibu kota Indonesia?"}}
			q["at"] = map[string]any{"a": map[string]any{"a": "storage://sounds/a.mp3"}}
		}
		questions = append(questions, q)
	}
	for i := 1; i <= essays; i++ {
		questions = append(questions, map[string]any{
			"i": fmt.Sprintf("e%d", i), "tp": "Essay", "v": true,
			"s": map[string]any{"ee": true, "e": points(10)},
			"D": map[string]any{"d": []any{fmt.Sprintf("Esai %d: jelaskan alasannya.", i)}},
		})
	}
	playerData := map[string]any{
		"rs": map[string]any{"a": map[string]any{"storage://sounds/a.mp3": map[string]any{"s": "data/listening.mp3"}}},
		"d": map[string]any{"sl": map[string]any{"g": []any{map[string]any{
			"T": "Bagian 1",
			"s": map[string]any{"st": "allQuestions"},
			"S": questions,
		}}}},
	}
	rawJSON, _ := json.Marshal(playerData)
	b64 := base64.StdEncoding.EncodeToString(rawJSON)
	html := `<!doctype html><html><head><title>Load Test</title></head><body><script>var data = "` + b64 + `";</script></body></html>`
	key, _ := ispring.ExtractAnswerKey([]byte(html))
	keyJSON, _ := json.Marshal(key)
	return html, string(keyJSON)
}

func runLanReadinessScenario(cfg readinessOptions) error {
	concurrency := cfg.concurrency
	workDir, err := os.MkdirTemp("", "aether-lan-readiness-*")
	if err != nil {
		return fmt.Errorf("mkdirtemp: %w", err)
	}
	defer os.RemoveAll(workDir)

	serverBin := strings.TrimSpace(cfg.serverBin)
	if serverBin == "" {
		serverBin = filepath.Join(workDir, "aether-cbt-server")
		fmt.Printf("  Building server binary at %s...\n", serverBin)
		buildCmd := exec.Command("go", "build", "-o", serverBin, "./cmd/server")
		buildCmd.Stdout = os.Stdout
		buildCmd.Stderr = os.Stderr
		if err := buildCmd.Run(); err != nil {
			return fmt.Errorf("build server binary: %w", err)
		}
	}

	serverBin, err = filepath.Abs(serverBin)
	if err != nil {
		return err
	}
	if cfg.browserSmoke != nil {
		buildDir, err := filepath.Abs("web/build")
		if err != nil {
			return err
		}
		if err = os.Mkdir(filepath.Join(workDir, "web"), 0755); err != nil {
			return err
		}
		if err = os.Symlink(buildDir, filepath.Join(workDir, "web", "build")); err != nil {
			return err
		}
	}
	port, err := pickFreePort()
	if err != nil {
		return fmt.Errorf("pick free port: %w", err)
	}
	localURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	target, err := url.Parse(localURL)
	if err != nil {
		return err
	}
	// TLS terminates at a loopback-only proxy. It overwrites, not appends to,
	// forwarded headers, so every valid participant is seen as one school NAT.
	proxy := httptest.NewTLSServer(&httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.SetXForwarded()
			r.Out.Header.Set("X-Forwarded-For", "192.0.2.55")
		},
		Transport: &http.Transport{MaxIdleConns: 64, MaxIdleConnsPerHost: 64},
	})
	defer proxy.Close()
	baseURL := proxy.URL
	dbPath := filepath.Join(workDir, "data", "cbt_aether.db")
	queueDir := filepath.Join(workDir, "data", "queue")
	soalDir := filepath.Join(workDir, "data", "soal")
	if err := os.MkdirAll(filepath.Join(soalDir, "default", "pkg-load-1", "data"), 0o755); err != nil {
		return err
	}

	choices, essays := loadChoices, loadEssays
	if cfg.browserSmoke != nil {
		choices, essays = 1, 0
	}
	indexHTML, keyJSON := buildMockISpringHTMLWithKey(choices, essays)
	if err := os.WriteFile(filepath.Join(soalDir, "default", "pkg-load-1", "index.html"), []byte(indexHTML), 0o644); err != nil {
		return err
	}
	mediaBytes := make([]byte, 1024*1024)
	if _, err := rand.Read(mediaBytes); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(soalDir, "default", "pkg-load-1", "data", "listening.mp3"), mediaBytes, 0o644); err != nil {
		return err
	}

	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return err
	}
	jwtSecret := hex.EncodeToString(secret[:])
	startServer := func() (*exec.Cmd, error) {
		cmd := exec.Command(serverBin)
		cmd.Dir = workDir
		cmd.Env = []string{
			fmt.Sprintf("PORT=%d", port),
			"HOST=127.0.0.1",
			"ENV=production",
			"TZ=UTC",
			"JWT_SECRET=" + jwtSecret,
			"DATA_DIR=" + filepath.Join(workDir, "data"),
			"DATABASE_URL=" + dbPath,
			"QUEUE_DIR=" + queueDir,
			"SOAL_DIR=" + soalDir,
			"DEFAULT_TENANT_ID=1",
			"CORS_ALLOWED_ORIGINS=" + baseURL,
			"CONTENT_COOKIE_SECURE=auto",
			"TRUSTED_PROXIES=127.0.0.1",
			"STUDENT_AUTH_IP_RATE_LIMIT_PER_MIN=500",
		}
		// Preserve the test's explicit CPU budget, not ambient app configuration.
		if procs := os.Getenv("GOMAXPROCS"); procs != "" {
			cmd.Env = append(cmd.Env, "GOMAXPROCS="+procs)
		}
		serverLog, err := os.CreateTemp(workDir, "server-*.log")
		if err != nil {
			return nil, err
		}
		defer serverLog.Close()
		cmd.Stdout = serverLog
		cmd.Stderr = serverLog
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		deadline := time.Now().Add(15 * time.Second)
		hc := &http.Client{Timeout: 1 * time.Second}
		for time.Now().Before(deadline) {
			resp, err := hc.Get(localURL + "/api/ready")
			if err == nil {
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					return cmd, nil
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		output, _ := os.ReadFile(serverLog.Name())
		return nil, fmt.Errorf("server failed readiness probe: %s", output)
	}

	// 1. Boot once so migrations run, then seed N students + rooms + active session.
	srvCmd, err := startServer()
	if err != nil {
		return fmt.Errorf("initial server start: %w", err)
	}
	defer func() {
		if srvCmd != nil && srvCmd.Process != nil {
			_ = srvCmd.Process.Kill()
			_ = srvCmd.Wait()
		}
	}()

	seedDB, err := sql.Open("sqlite", db.DSN(dbPath))
	if err != nil {
		return fmt.Errorf("open seed db: %w", err)
	}
	seedDB.SetMaxOpenConns(1)

	pwHash, err := utils.HashPassword("siswa123")
	if err != nil {
		seedDB.Close()
		return err
	}
	adminHash, err := utils.HashPassword("adminpass123")
	if err != nil {
		seedDB.Close()
		return err
	}

	numRooms := (concurrency + 34) / 35
	if numRooms < 1 {
		numRooms = 1
	}
	now := time.Now().UTC()
	tx, err := seedDB.Begin()
	if err != nil {
		seedDB.Close()
		return err
	}
	_, _ = tx.Exec(`INSERT OR IGNORE INTO tenants (id, slug, name) VALUES (1, 'default', 'Sekolah Load Test')`)
	_, _ = tx.Exec(`INSERT OR REPLACE INTO users (id, tenant_id, username, password_hash, full_name, role, is_active) VALUES (900, 1, 'ltadmin', ?, 'Load Admin', 'admin', 1)`, adminHash)
	_, _ = tx.Exec(`INSERT OR IGNORE INTO kelas (id, tenant_id, nama_kelas) VALUES (1, 1, 'XII-LT')`)
	_, _ = tx.Exec(`INSERT OR IGNORE INTO mapel (id, tenant_id, nama_mapel, kode_mapel, durasi_menit) VALUES (1, 1, 'Informatika', 'INF', 90)`)
	_, _ = tx.Exec(`INSERT OR REPLACE INTO soal_package (id, tenant_id, nama, package_uuid, entry_path, total_size, answer_key, answer_key_status, client_key_exposure) VALUES (1, 1, 'Paket LT', 'pkg-load-1', 'index.html', 65536, ?, 'full', 'server_only')`, keyJSON)
	_, _ = tx.Exec(`INSERT OR REPLACE INTO exam (id, tenant_id, mapel_id, soal_package_id, nama, durasi_menit) VALUES (1, 1, 1, 1, 'Ujian LAN Readiness', 90)`)
	status := "aktif"
	if cfg.browserSmoke != nil {
		status = "terjadwal"
	}
	_, _ = tx.Exec(`INSERT OR REPLACE INTO exam_session (id, tenant_id, exam_id, nama, waktu_mulai, waktu_selesai, token, status, key_exposure_policy) VALUES (1, 1, 1, 'Gelombang LT', ?, ?, 'LAN357', ?, 'allow_legacy_embedded')`,
		now.Add(-10*time.Minute).Format("2006-01-02 15:04:05"),
		now.Add(90*time.Minute).Format("2006-01-02 15:04:05"), status,
	)
	_, _ = tx.Exec(`INSERT OR IGNORE INTO exam_session_kelas (session_id, kelas_id) VALUES (1, 1)`)
	_, _ = tx.Exec(`UPDATE settings SET is_exam_active = 1 WHERE tenant_id = 1`)

	for r := 1; r <= numRooms; r++ {
		_, err = tx.Exec(`INSERT OR REPLACE INTO ruang (id, tenant_id, nama_ruang) VALUES (?, 1, ?)`,
			r, fmt.Sprintf("Ruang %d", r))
		if err != nil {
			_ = tx.Rollback()
			seedDB.Close()
			return fmt.Errorf("seed ruang %d: %w", r, err)
		}
		_, _ = tx.Exec(`INSERT OR IGNORE INTO exam_session_ruang (session_id, ruang_id) VALUES (1, ?)`, r)
	}

	// Publish after creating every venue: each assignment snapshots the entire room list.
	for r := 1; r <= numRooms; r++ {
		for _, id := range []int{2*r - 1, 2 * r} {
			user := fmt.Sprintf("lt-teacher-%d", id)
			if _, err = tx.Exec("INSERT INTO teacher_account(id,tenant_id,username,name,password_hash) VALUES(?,1,?,?,?)", id, user, user, pwHash); err != nil {
				_ = tx.Rollback()
				seedDB.Close()
				return fmt.Errorf("seed teacher %d: %w", id, err)
			}
		}
		if _, err = tx.Exec(`INSERT INTO invigilation(id,tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,teacher1_id,teacher2_id,teacher1_name,teacher2_name,state,created_by)
    SELECT w.room_id,w.tenant_id,w.session_id,w.room_id,w.exam_id,w.start_at,w.end_at,w.class_ids,w.room_ids,w.room_name,w.exam_name,w.subject,w.wave,a.id,b.id,a.name,b.name,'published',900
    FROM staffing_wave w JOIN teacher_account a ON a.id=? JOIN teacher_account b ON b.id=?
    WHERE w.tenant_id=1 AND w.session_id=1 AND w.room_id=?`, 2*r-1, 2*r, r); err != nil {
			_ = tx.Rollback()
			seedDB.Close()
			return fmt.Errorf("seed assignment %d: %w", r, err)
		}
	}
	if cfg.browserSmoke != nil {
		// The first teacher teaches the class with this package, so that teacher can hold a quiz.
		for _, q := range []string{
			`INSERT INTO kelas_mapel(tenant_id,kelas_id,mapel_id,is_active) VALUES(1,1,1,1)`,
			`INSERT INTO teaching_assignment(id,tenant_id,teacher_id,class_id,subject_id,academic_year,semester) VALUES(1,1,1,1,1,'2026/2027',1)`,
			`INSERT INTO teaching_package(package_id,tenant_id,teacher_id,subject_id,academic_year,semester) VALUES(1,1,1,1,'2026/2027',1)`,
			`INSERT INTO teaching_package_class(package_id,class_id,assignment_id) VALUES(1,1,1)`,
		} {
			if _, err = tx.Exec(q); err != nil {
				_ = tx.Rollback()
				seedDB.Close()
				return fmt.Errorf("seed teaching: %w", err)
			}
		}
	}
	students := make([]lanAttemptExpectation, concurrency)
	for i := 0; i < concurrency; i++ {
		noID := fmt.Sprintf("LT%04d", i+1)
		ruangID := (i % numRooms) + 1
		res, err := tx.Exec(`INSERT INTO peserta (tenant_id, no_id, password, nama_peserta, kelas_id, ruang_id) VALUES (1, ?, ?, ?, 1, ?)`,
			noID, pwHash, fmt.Sprintf("Peserta %04d", i+1), ruangID)
		if err != nil {
			_ = tx.Rollback()
			seedDB.Close()
			return fmt.Errorf("seed peserta %d: %w", i, err)
		}
		pid, _ := res.LastInsertId()
		students[i] = lanAttemptExpectation{
			PesertaID: int(pid),
			NoID:      noID,
			DeviceID:  fmt.Sprintf("dev-lt-%04d", i+1),
		}
	}
	if err := tx.Commit(); err != nil {
		seedDB.Close()
		return fmt.Errorf("commit seed: %w", err)
	}
	seedDB.Close()

	if cfg.browserSmoke != nil {
		return cfg.browserSmoke(workDir, baseURL)
	}
	httpClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       15 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig:     proxy.Client().Transport.(*http.Transport).TLSClientConfig.Clone(),
			MaxIdleConns:        concurrency + numRooms + 32,
			MaxIdleConnsPerHost: concurrency + numRooms + 32,
			MaxConnsPerHost:     concurrency + numRooms + 32,
		},
	}

	metrics := newLanMetrics()

	// Admin login for queue status checks.
	adminToken, err := loginAdminToken(httpClient, baseURL, "ltadmin", "adminpass123")
	if err != nil {
		return fmt.Errorf("admin login: %w", err)
	}

	if cfg.crafter != "" {
		return runCrafterExam(&loadSchool{dbPath: dbPath, soalDir: soalDir, baseURL: baseURL, adminToken: adminToken, client: httpClient, metrics: metrics, students: students,
			crash: func(meanwhile func() error) error {
				if err := srvCmd.Process.Kill(); err != nil {
					return err
				}
				_ = srvCmd.Wait()
				srvCmd = nil
				if meanwhile != nil {
					if err := meanwhile(); err != nil {
						return err
					}
				}
				srvCmd, err = startServer()
				return err
			}}, cfg.crafter)
	}

	// Supervisor logins.
	supTokens := make([]string, numRooms)
	for r := 0; r < numRooms; r++ {
		tok, err := loginTeacherToken(httpClient, baseURL, fmt.Sprintf("lt-teacher-%d", 2*r+1), "siswa123")
		if err != nil {
			return fmt.Errorf("supervisor %d login: %w", r+1, err)
		}
		supTokens[r] = tok
	}

	fmt.Printf("  [Phase 1] %d concurrent student logins + start + questions/Range media download...\n", concurrency)
	// Bound bcrypt CPU parallelism to realistic arrival waves (32 concurrent login workers) while
	// keeping all N students completing login + start + download simultaneously.
	loginSem := make(chan struct{}, 32)
	phase1Start := time.Now()
	var wg sync.WaitGroup
	wg.Add(concurrency)
	for i := 0; i < concurrency; i++ {
		go func(idx int) {
			defer wg.Done()
			st := &students[idx]

			loginSem <- struct{}{}
			t0 := time.Now()
			jwtTok, ok := doStudentLogin(httpClient, baseURL, st.NoID, "siswa123", "LAN357")
			metrics.add("student_login", time.Since(t0), ok)
			<-loginSem
			if !ok {
				return
			}
			st.JWTToken = jwtTok

			t1 := time.Now()
			attTok, contentTok, okStart := doStudentStart(httpClient, baseURL, st.JWTToken, st.PesertaID, 1, "LAN357", st.DeviceID)
			metrics.add("student_start", time.Since(t1), okStart)
			if !okStart {
				return
			}
			st.AttemptToken = attTok
			st.ContentToken = contentTok

			t2 := time.Now()
			right, okQuestions := doQuestions(httpClient, baseURL, st.ContentToken)
			metrics.add("questions", time.Since(t2), okQuestions)
			st.Right = right

			t3 := time.Now()
			okRange := doContentGet(httpClient, baseURL+"/api/exam/content/files/0", st.ContentToken, "bytes=0-16383", http.StatusPartialContent)
			metrics.add("media_range_206", time.Since(t3), okRange)
			t4 := time.Now()
			okMedia := doContentGet(httpClient, baseURL+"/api/exam/content/files/0", st.ContentToken, "", http.StatusOK)
			metrics.add("media_full_1MiB", time.Since(t4), okMedia)
		}(i)
	}
	wg.Wait()
	phase1 := time.Since(phase1Start)

	fmt.Printf("  [Phase 2] Concurrent polling (%d students + %d supervisors) + 30%% mass reconnect wave...\n", concurrency, numRooms)
	var pollWG sync.WaitGroup
	// Supervisor cockpit polls (3 rounds across all rooms).
	for r := 0; r < numRooms; r++ {
		pollWG.Add(1)
		go func(roomIdx int) {
			defer pollWG.Done()
			for round := 0; round < 3; round++ {
				t0 := time.Now()
				ok := doSupervisorCockpit(httpClient, baseURL, supTokens[roomIdx], roomIdx+1)
				metrics.add("supervisor_cockpit", time.Since(t0), ok)
				time.Sleep(300 * time.Millisecond)
			}
		}(r)
	}
	// Student remaining-time polls + 30% same-device reconnect burst.
	reconnectCutoff := (concurrency * 30) / 100
	for i := 0; i < concurrency; i++ {
		pollWG.Add(1)
		go func(idx int) {
			defer pollWG.Done()
			st := &students[idx]
			if st.JWTToken == "" || st.AttemptToken == "" {
				return
			}
			t0 := time.Now()
			ok := doRemainingTime(httpClient, baseURL, st.JWTToken, st.PesertaID, 1, st.AttemptToken, st.DeviceID)
			metrics.add("student_poll", time.Since(t0), ok)

			if idx < reconnectCutoff {
				t1 := time.Now()
				resumedTok, contentTok, okRes := doStudentStart(httpClient, baseURL, st.JWTToken, st.PesertaID, 1, "LAN357", st.DeviceID)
				metrics.add("reconnect_resume", time.Since(t1), okRes && resumedTok == st.AttemptToken)
				if okRes {
					st.ContentToken = contentTok // a new login gets a new cookie
				}
			}
		}(i)
	}
	pollWG.Wait()

	// Every device sends all its answers about every ten seconds. A small class goes faster,
	// so that the check in CI stays short; the load per second is that of the real pace.
	period := min(10*time.Second, time.Duration(concurrency)*30*time.Millisecond)
	fmt.Printf("  [Phase 3] %d students save full answers: two rounds of %v, then all at once...\n", concurrency, period)
	saveCopies := func(name string, rev int, spread time.Duration) {
		var saveWG sync.WaitGroup
		for i := range students {
			saveWG.Add(1)
			go func(idx int) {
				defer saveWG.Done()
				st := &students[idx]
				time.Sleep(spread * time.Duration(idx) / time.Duration(concurrency))
				t0 := time.Now()
				ok := doSaveCopy(httpClient, baseURL, st.AttemptToken, rev, st.Right)
				metrics.add(name, time.Since(t0), ok)
			}(i)
		}
		saveWG.Wait()
	}
	saveCopies("answer_copy_paced", 1, period)
	saveCopies("answer_copy_paced", 2, period)
	saveCopies("answer_copy_burst", 3, 0)
	// What another device would get: the full copy, with the newest revision.
	for i := range students {
		if i%35 != 0 {
			continue
		}
		t0 := time.Now()
		complete := copyIsComplete(httpClient, baseURL, &students[i], 3)
		metrics.add("answer_copy_read", time.Since(t0), complete)
	}

	fmt.Printf("  [Phase 4] %d concurrent final submissions + duplicate/conflict checks + SIGKILL restart mid-drain...\n", concurrency)

	var ackedCount int64
	var dupOKCount int64
	var conflictRejectedCount int64
	var subWG sync.WaitGroup
	subWG.Add(concurrency)
	for i := 0; i < concurrency; i++ {
		go func(idx int) {
			defer subWG.Done()
			st := &students[idx]
			if st.AttemptToken == "" {
				return
			}
			t0 := time.Now()
			code, receipt, hash := doSubmit(httpClient, baseURL, st.NoID, st.AttemptToken, st.Right)
			ok := code == http.StatusOK && receipt != "" && hash != ""
			metrics.add("final_submit", time.Since(t0), ok)
			if ok {
				st.ReceiptID = receipt
				st.PayloadHash = hash
				st.ACKed = true
				atomic.AddInt64(&ackedCount, 1)
			}

			// 10% identical retry (must return exact same receipt_id).
			if ok && idx%10 == 0 {
				t1 := time.Now()
				dCode, dReceipt, dHash := doSubmit(httpClient, baseURL, st.NoID, st.AttemptToken, st.Right)
				dOK := dCode == http.StatusOK && dReceipt == receipt && dHash == hash
				metrics.add("idempotent_retry", time.Since(t1), dOK)
				if dOK {
					atomic.AddInt64(&dupOKCount, 1)
				}
			}

			// 5% conflicting overwrite attempt (must return 409).
			if ok && idx%20 == 1 {
				t2 := time.Now()
				cCode, _, _ := doSubmit(httpClient, baseURL, st.NoID, st.AttemptToken, wrongAnswers(st.Right))
				cOK := cCode == http.StatusConflict
				metrics.add("conflict_overwrite_409", time.Since(t2), cOK)
				if cOK {
					atomic.AddInt64(&conflictRejectedCount, 1)
				}
			}
		}(i)
	}
	subWG.Wait()

	prePending, preProcessing, _, preDone, err := fetchDebugQueue(httpClient, baseURL, adminToken)
	if err != nil {
		return fmt.Errorf("check queue before restart: %w", err)
	}
	// Capture WAL size right after peak burst and kill server process immediately (SIGKILL).
	peakWALBytes := statFileSize(dbPath + "-wal")
	peakRSS := peakRSSKiB(srvCmd.Process.Pid)
	if err := srvCmd.Process.Kill(); err != nil {
		return fmt.Errorf("kill server for crash test: %w", err)
	}
	_ = srvCmd.Wait()
	srvCmd = nil

	// Restart server against the exact same SQLite DB & queue dir, then measure drain time.
	restartStart := time.Now()
	srvCmd, err = startServer()
	if err != nil {
		return fmt.Errorf("restart server after SIGKILL: %w", err)
	}

	drainStart := time.Now()
	var finalPending, finalProcessing, finalFailed, finalDone int
	drained := false
	drainDeadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(drainDeadline) {
		p, pr, f, d, qErr := fetchDebugQueue(httpClient, baseURL, adminToken)
		if qErr == nil {
			finalPending, finalProcessing, finalFailed, finalDone = p, pr, f, d
			if walNow := statFileSize(dbPath + "-wal"); walNow > peakWALBytes {
				peakWALBytes = walNow
			}
			if p == 0 && pr == 0 && d == int(ackedCount) {
				drained = true
				break
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	drainDuration := time.Since(drainStart)
	restartTotal := time.Since(restartStart)

	peakRSS = max(peakRSS, peakRSSKiB(srvCmd.Process.Pid))
	// Stop accepting requests before final SQLite audit. Preserve the database
	// even if graceful shutdown is slower than the benchmark allows.
	if err := srvCmd.Process.Signal(os.Interrupt); err != nil {
		return fmt.Errorf("interrupt test server: %w", err)
	}
	stopped := make(chan error, 1)
	go func(cmd *exec.Cmd) { stopped <- cmd.Wait() }(srvCmd)
	select {
	case err := <-stopped:
		srvCmd = nil
		if err != nil {
			return fmt.Errorf("stop test server: %w", err)
		}
	case <-time.After(12 * time.Second):
		_ = srvCmd.Process.Kill()
		<-stopped
		srvCmd = nil
		return fmt.Errorf("timed out stopping test server")
	}

	// Phase 5: Strict per-attempt reconciliation directly on SQLite.
	auditDB, err := sql.Open("sqlite", db.DSN(dbPath))
	if err != nil {
		return fmt.Errorf("open audit db: %w", err)
	}
	defer auditDB.Close()

	var totalHasil, distinctValidasi, failedIntake, totalIntake, distinctReceipt int
	if err := auditDB.QueryRow(`SELECT COUNT(*), COUNT(DISTINCT validasi) FROM hasil_tes WHERE tenant_id = 1`).Scan(&totalHasil, &distinctValidasi); err != nil {
		return err
	}
	if err := auditDB.QueryRow(`SELECT COUNT(*), COUNT(DISTINCT receipt_id), COUNT(CASE WHEN status='failed' THEN 1 END) FROM submission_intake WHERE tenant_id = 1`).Scan(&totalIntake, &distinctReceipt, &failedIntake); err != nil {
		return err
	}

	missingACK := 0
	hashMismatch := 0
	scoreMismatch := 0
	for _, st := range students {
		if !st.ACKed {
			continue
		}
		validasi := fmt.Sprintf("1_%s_1", st.NoID)
		var storedReceipt, storedHash, storedSource, storedStatus string
		var storedScore float64
		err := auditDB.QueryRow(`
			SELECT COALESCE(receipt_id, ''), COALESCE(payload_sha256, ''), score_source, status, skor
			FROM hasil_tes WHERE tenant_id = 1 AND validasi = ?
		`, validasi).Scan(&storedReceipt, &storedHash, &storedSource, &storedStatus, &storedScore)
		if err != nil {
			missingACK++
			continue
		}
		if storedReceipt != st.ReceiptID || storedHash != st.PayloadHash {
			hashMismatch++
		}
		if storedStatus != "submitted" || storedSource != ispring.ScoreSourceMixed || storedScore != 10*loadChoices {
			scoreMismatch++
		}
	}

	duplicateRows := totalHasil - distinctValidasi
	// The copies are gone once the answers are graded.
	var leftCopies int
	if err := auditDB.QueryRow(`SELECT COUNT(*) FROM exam_answer_copy`).Scan(&leftCopies); err != nil {
		return err
	}
	summary := metrics.summarize([]string{
		"student_login", "student_start", "questions", "media_range_206", "media_full_1MiB",
		"supervisor_cockpit", "student_poll", "reconnect_resume",
		"answer_copy_paced", "answer_copy_burst", "answer_copy_read",
		"final_submit", "idempotent_retry", "conflict_overwrite_409",
	})

	var report strings.Builder
	fmt.Fprintf(&report, "## Simulasi kesiapan Aether CBT — %d peserta, %d ruang\n\n", concurrency, numRooms)
	fmt.Fprintf(&report, "> Server produksi sementara dengan SQLite baru, proksi TLS loopback dan satu IP NAT sintetik. Kuota login siswa 500/menit; pembatas akun, staf, dan pengiriman jawaban tetap bawaan. Paket, akun, dan jawaban sintetik; bukan hasil uji VPS, Wi-Fi fisik, atau 350 peramban.\n\n")
	fmt.Fprintf(&report, "- **Timestamp UTC**: %s\n", time.Now().UTC().Format(time.RFC3339))
	procs := os.Getenv("GOMAXPROCS")
	if procs == "" {
		procs = "bawaan runtime (tidak diatur)"
	}
	fmt.Fprintf(&report, "- **Host uji**: %s/%s; GOMAXPROCS proses server=%s (bukan kuota CPU); %d CPU logis terlihat oleh proses penguji.\n", runtime.GOOS, runtime.GOARCH, procs, runtime.NumCPU())
	if peakRSS > 0 {
		fmt.Fprintf(&report, "- **RSS puncak proses server**: %.1f MiB (Linux VmHWM, tidak termasuk proksi dan penguji).\n", float64(peakRSS)/1024)
	}
	fmt.Fprintf(&report, "- **Fase masuk, mulai, memuat paket dan media**: %v (maks. 32 login bersamaan; masing-masing memuat soal, 16 KiB range, 1 MiB audio).\n", phase1.Round(time.Millisecond))
	fmt.Fprintf(&report, "- **Isi ujian**: %d pilihan ganda dan %d esai @%d huruf, semua dijawab; salinan jawaban %.1f KB per kiriman, dua putaran masing-masing %v lalu sekali serentak.\n",
		loadChoices, loadEssays, essayLength, float64(len(copyBody(3, students[0].Right)))/1000, period)
	fmt.Fprintf(&report, "- **ACKed final submissions**: %d / %d\n", ackedCount, concurrency)
	fmt.Fprintf(&report, "- **Identical retry verified**: %d\n", dupOKCount)
	fmt.Fprintf(&report, "- **Conflicting overwrite rejected (409)**: %d\n", conflictRejectedCount)
	fmt.Fprintf(&report, "- **Sebelum proses dihentikan paksa**: pending=%d processing=%d done=%d\n", prePending, preProcessing, preDone)
	fmt.Fprintf(&report, "- **Post-SIGKILL restart + drain**: restart+drain=%v, drain=%v (pending=%d processing=%d failed=%d done=%d)\n",
		restartTotal.Round(time.Millisecond), drainDuration.Round(time.Millisecond), finalPending, finalProcessing, finalFailed, finalDone)
	fmt.Fprintf(&report, "- **Peak SQLite WAL size**: %.2f MB\n", float64(peakWALBytes)/(1024*1024))
	fmt.Fprintf(&report, "- **Per-attempt reconciliation**: lost_acked=%d, duplicate_rows=%d, receipt_or_hash_mismatch=%d, score_or_source_mismatch=%d, failed_intake=%d, leftover_copies=%d\n\n",
		missingACK, duplicateRows, hashMismatch, scoreMismatch, failedIntake, leftCopies)
	fmt.Fprintf(&report, "| Endpoint | Count | Errors | P50 | P95 | P99 | Max |\n")
	fmt.Fprintf(&report, "|---|---:|---:|---:|---:|---:|---:|\n")
	for _, s := range summary {
		fmt.Fprintf(&report, "| `%s` | %d | %d | %v | %v | %v | %v |\n",
			s.Name, s.Count, s.Errors,
			s.P50.Round(time.Millisecond), s.P95.Round(time.Millisecond),
			s.P99.Round(time.Millisecond), s.Max.Round(time.Millisecond))
	}

	fmt.Println("\n" + report.String())
	if outPath := strings.TrimSpace(cfg.reportOut); outPath != "" {
		f, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return fmt.Errorf("write report %s: %w", outPath, err)
		}
		_, _ = f.WriteString(report.String() + "\n")
		_ = f.Close()
	}

	expected := map[string]int{
		"student_login": concurrency, "student_start": concurrency, "questions": concurrency,
		"media_range_206": concurrency, "media_full_1MiB": concurrency, "student_poll": concurrency,
		"supervisor_cockpit": numRooms * 3, "reconnect_resume": reconnectCutoff,
		"answer_copy_paced": 2 * concurrency, "answer_copy_burst": concurrency, "answer_copy_read": (concurrency + 34) / 35,
		"final_submit": concurrency, "idempotent_retry": (concurrency + 9) / 10, "conflict_overwrite_409": (concurrency + 18) / 20,
	}
	for _, row := range summary {
		if row.Errors != 0 || row.Count != expected[row.Name] {
			return fmt.Errorf("%s: got %d requests, %d errors; expected %d requests without errors", row.Name, row.Count, row.Errors, expected[row.Name])
		}
		delete(expected, row.Name)
	}
	for phase, required := range expected {
		if required > 0 {
			return fmt.Errorf("missing %d requests for %s", required, phase)
		}
	}
	if int(ackedCount) != concurrency || !drained || finalFailed > 0 || finalDone != concurrency ||
		totalHasil != concurrency || totalIntake != concurrency || distinctReceipt != concurrency ||
		missingACK > 0 || duplicateRows > 0 || hashMismatch > 0 || scoreMismatch > 0 || failedIntake > 0 || leftCopies > 0 {
		return fmt.Errorf("reconciliation failed: acked=%d/%d results=%d intake=%d unique_receipts=%d lost=%d dup=%d hash_err=%d score_err=%d failed=%d leftover_copies=%d drained=%v",
			ackedCount, concurrency, totalHasil, totalIntake, distinctReceipt, missingACK, duplicateRows, hashMismatch, scoreMismatch, failedIntake+finalFailed, leftCopies, drained)
	}
	return nil
}

// Linux exposes process lifetime high-water RSS without adding a sampler or an
// external dependency. Other systems simply omit the observation.
func peakRSSKiB(pid int) int {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		if fields := strings.Fields(line); len(fields) == 3 && fields[0] == "VmHWM:" && fields[2] == "kB" {
			kib, _ := strconv.Atoi(fields[1])
			return kib
		}
	}
	return 0
}

func statFileSize(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return fi.Size()
}

func loginAdminToken(c *http.Client, baseURL, username, password string) (string, error) {
	body, _ := json.Marshal(map[string]string{"username": username, "password": password})
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/api/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "1")
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status=%d body=%s", resp.StatusCode, string(raw))
	}
	var parsed struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &parsed)
	return parsed.Data.Token, nil
}

func loginTeacherToken(c *http.Client, baseURL, username, password string) (string, error) {
	body, _ := json.Marshal(map[string]string{"username": username, "password": password})
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/api/auth/teacher-login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "1")
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status=%d body=%s", resp.StatusCode, string(raw))
	}
	var parsed struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &parsed)
	return parsed.Data.Token, nil
}

func doStudentLogin(c *http.Client, baseURL, noID, password, token string) (string, bool) {
	body, _ := json.Marshal(map[string]string{"no_id": noID, "password": password, "token": token})
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/api/auth/student-login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "1")
	resp, err := c.Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", false
	}
	var parsed struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &parsed)
	return parsed.Data.Token, parsed.Data.Token != ""
}

func doStudentStart(c *http.Client, baseURL, jwtTok string, pesertaID, sessionID int, examToken, deviceID string) (string, string, bool) {
	body, _ := json.Marshal(map[string]any{
		"peserta_id": pesertaID,
		"session_id": sessionID,
		"token":      examToken,
		"device_id":  deviceID,
	})
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/api/student/start", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+jwtTok)
	req.Header.Set("X-Tenant-ID", "1")
	resp, err := c.Do(req)
	if err != nil {
		return "", "", false
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", "", false
	}
	var parsed struct {
		Data struct {
			AttemptToken string `json:"attempt_token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &parsed)
	contentTok := ""
	for _, ck := range resp.Cookies() {
		if ck.Name == "aether_exam" && ck.Secure && ck.HttpOnly {
			contentTok = ck.Value
		}
	}
	return parsed.Data.AttemptToken, contentTok, parsed.Data.AttemptToken != "" && contentTok != ""
}

func doContentGet(c *http.Client, targetURL, contentTok, rangeHdr string, wantStatus int) bool {
	req, _ := http.NewRequest(http.MethodGet, targetURL, nil)
	req.Header.Set("Cookie", "aether_exam="+contentTok)
	if rangeHdr != "" {
		req.Header.Set("Range", rangeHdr)
	}
	resp, err := c.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	n, err := io.Copy(io.Discard, resp.Body)
	if err != nil || resp.StatusCode != wantStatus || n <= 0 {
		return false
	}
	if rangeHdr != "" {
		return n == 16384 && resp.Header.Get("Content-Range") == "bytes 0-16383/1048576"
	}
	return !strings.Contains(targetURL, "/files/") || n == 1048576
}

func doSupervisorCockpit(c *http.Client, baseURL, supTok string, staffingID int) bool {
	req, _ := http.NewRequest(http.MethodGet, baseURL+"/api/supervisor/cockpit", nil)
	req.Header.Set("Authorization", "Bearer "+supTok)
	req.Header.Set("X-Staffing-ID", strconv.Itoa(staffingID))
	req.Header.Set("X-Tenant-ID", "1")
	resp, err := c.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode == http.StatusOK
}

func doRemainingTime(c *http.Client, baseURL, jwtTok string, pesertaID, sessionID int, attemptToken, deviceID string) bool {
	u := fmt.Sprintf("%s/api/student/remaining-time?peserta_id=%d&session_id=%d&attempt_token=%s&device_id=%s",
		baseURL, pesertaID, sessionID, attemptToken, deviceID)
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	req.Header.Set("Authorization", "Bearer "+jwtTok)
	req.Header.Set("X-Tenant-ID", "1")
	resp, err := c.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode == http.StatusOK
}

type loadedSheet struct {
	Data struct {
		Sheet soal.Sheet `json:"sheet"`
		Saved *struct {
			Rev     int           `json:"rev"`
			Answers []soal.Answer `json:"answers"`
		} `json:"saved"`
	} `json:"data"`
}

func readSheet(c *http.Client, baseURL, contentTok string) (*loadedSheet, bool) {
	req, _ := http.NewRequest(http.MethodGet, baseURL+"/api/exam/content/questions", nil)
	req.Header.Set("Cookie", "aether_exam="+contentTok)
	resp, err := c.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	var out loadedSheet
	ok := resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&out) == nil
	return &out, ok
}

// doQuestions loads the exam sheet and answers every question on it, the choices rightly.
func doQuestions(c *http.Client, baseURL, contentTok string) ([]soal.Answer, bool) {
	out, ok := readSheet(c, baseURL, contentTok)
	if !ok || len(out.Data.Sheet.Questions) != loadChoices+loadEssays {
		return nil, false
	}
	answers := make([]soal.Answer, len(out.Data.Sheet.Questions))
	for i, q := range out.Data.Sheet.Questions {
		if q.Type == soal.TypeEssay {
			answers[i].Text = strings.Repeat("alasan ", essayLength/7+1)[:essayLength]
			continue
		}
		for n, option := range q.Options {
			if strings.Contains(option.HTML, "Jakarta") {
				answers[i].Picks = []int{n}
			}
		}
		if answers[i].Picks == nil {
			return nil, false
		}
	}
	return answers, true
}

func wrongAnswers(right []soal.Answer) []soal.Answer {
	wrong := append([]soal.Answer(nil), right...)
	for i := range wrong {
		if len(wrong[i].Picks) == 1 {
			wrong[i].Picks = []int{1 - wrong[i].Picks[0]}
		}
	}
	return wrong
}

func copyBody(rev int, answers []soal.Answer) []byte {
	body, _ := json.Marshal(map[string]any{
		"rev": rev, "answers": answers, "unsure": make([]bool, len(answers)), "index": len(answers) - 1, "answered": len(answers), "total": len(answers),
	})
	return body
}

// doSaveCopy sends the answers of a running exam, as the device does every few seconds.
func doSaveCopy(c *http.Client, baseURL, attemptToken string, rev int, answers []soal.Answer) bool {
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/api/exam/answers", bytes.NewReader(copyBody(rev, answers)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Aether-Attempt", attemptToken)
	resp, err := c.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode == http.StatusOK
}

func copyIsComplete(c *http.Client, baseURL string, st *lanAttemptExpectation, rev int) bool {
	out, ok := readSheet(c, baseURL, st.ContentToken)
	if !ok || out.Data.Saved == nil || out.Data.Saved.Rev != rev {
		return false
	}
	got, _ := json.Marshal(out.Data.Saved.Answers)
	want, _ := json.Marshal(st.Right)
	return bytes.Equal(got, want)
}

func doSubmit(c *http.Client, baseURL, noID, attemptToken string, answers []soal.Answer) (int, string, string) {
	body, _ := json.Marshal(map[string]any{
		"attempt_token": attemptToken, "no_id": noID, "answers": answers,
	})
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/api/exam/submit", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Aether-Client-Protocol", "2")
	resp, err := c.Do(req)
	if err != nil {
		return 0, "", ""
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, resp.Header.Get("X-Aether-Receipt-Id"), resp.Header.Get("X-Aether-Payload-Hash")
}

func fetchDebugQueue(c *http.Client, baseURL, adminTok string) (pending, processing, failed, done int, err error) {
	req, _ := http.NewRequest(http.MethodGet, baseURL+"/api/debug/queue", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("X-Tenant-ID", "1")
	resp, err := c.Do(req)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return 0, 0, 0, 0, fmt.Errorf("status %d", resp.StatusCode)
	}
	var parsed struct {
		Data struct {
			PendingCount    int `json:"pending_count"`
			ProcessingCount int `json:"processing_count"`
			FailedCount     int `json:"failed_count"`
			DoneCount       int `json:"done_count"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return 0, 0, 0, 0, err
	}
	return parsed.Data.PendingCount, parsed.Data.ProcessingCount, parsed.Data.FailedCount, parsed.Data.DoneCount, nil
}
