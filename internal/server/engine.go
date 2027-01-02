package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/compress"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/filesystem"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"github.com/gofiber/fiber/v2/middleware/recover"

	"github.com/saroel01/aether-cbt/internal/api/handlers"
	"github.com/saroel01/aether-cbt/internal/api/middleware"
	"github.com/saroel01/aether-cbt/internal/config"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ops"
	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/service"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/utils"
	"github.com/saroel01/aether-cbt/internal/webui"
)

// State describes the current lifecycle state of the in-process server engine.
type State string

const (
	StateStopped  State = "stopped"
	StateStarting State = "starting"
	StateRunning  State = "running"
	StateStopping State = "stopping"
	StateError    State = "error"
)

// ErrAlreadyRunning is returned when Start is invoked on a running engine.
var ErrAlreadyRunning = errors.New("server is already running")

// ErrPortInUse is returned when the configured listen address is already occupied.
var ErrPortInUse = errors.New("port is already in use")

// LogEvent is emitted by the engine for structured log consumers (e.g. Desktop Log Viewer).
type LogEvent struct {
	Timestamp string `json:"timestamp"`
	Level     string `json:"level"`
	Source    string `json:"source"`
	Message   string `json:"message"`
}

// StatusSnapshot is a safe, JSON-serializable view of the engine's runtime status.
type StatusSnapshot struct {
	State          State  `json:"state"`
	Host           string `json:"host"`
	Port           int    `json:"port"`
	ListenAddr     string `json:"listenAddr"`
	StartedAt      string `json:"startedAt"`
	UptimeSeconds  int64  `json:"uptimeSeconds"`
	DatabasePath   string `json:"databasePath"`
	DatabaseOK     bool   `json:"databaseOk"`
	DatabaseBytes  int64  `json:"databaseBytes"`
	ActiveStudents int    `json:"activeStudents"`
	LANDevices     int    `json:"lanDevices"`
	LastError      string `json:"lastError"`
	AppVersion     string `json:"appVersion"`
}

// desktopStudentLoginsPerMinute lets a whole wave sign in at once when the school Wi-Fi gives all
// phones one address. The limit per account stays, so guessing one password is still slowed down.
const desktopStudentLoginsPerMinute = 500

// Options configures an Engine instance.
type Options struct {
	Config         *config.Config
	AppVersion     string
	WebBuildDir    string
	MigrationsDir  string
	DesktopMode    bool
	OnLog          func(LogEvent)
	OnStatusChange func(StatusSnapshot)
}

// Engine manages an in-process Aether CBT server lifecycle (Fiber + SQLite + Submission Worker).
type Engine struct {
	mu             sync.Mutex
	state          State
	startedAt      time.Time
	lastError      string
	opts           Options
	listenAddr     string
	boundPort      int
	app            *fiber.App
	subQueue       *submission.FilesystemQueue
	worker         *submission.Worker
	intakeWorker   *submission.IntakeWorker
	workerCancel   context.CancelFunc
	wg             sync.WaitGroup
	tracker        *ClientTracker
	conns          *openConns
	onLog          func(LogEvent)
	onStatusChange func(StatusSnapshot)
}

// NewEngine constructs a stopped server Engine ready to be started.
func NewEngine() *Engine {
	return &Engine{
		state:   StateStopped,
		tracker: NewClientTracker(),
	}
}

// CheckPortAvailable tests whether the given TCP host:port can be bound right now.
func CheckPortAvailable(host string, port int) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("invalid port %d", port)
	}
	addr := net.JoinHostPort(strings.TrimSpace(host), strconv.Itoa(port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return listenError(port, err)
	}
	_ = ln.Close()
	return nil
}

// SuggestAvailablePort returns the first free TCP port starting from preferred+1.
func SuggestAvailablePort(host string, preferred int) int {
	candidates := []int{preferred + 1, preferred + 2, 3001, 3002, 8080, 8081, 8888}
	seen := make(map[int]struct{}, len(candidates))
	for _, p := range candidates {
		if p < 1024 || p > 65535 || p == preferred {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		if CheckPortAvailable(host, p) == nil {
			return p
		}
	}
	return 0
}

// Start boots SQLite, runs migrations, launches the submission worker, binds the TCP port,
// and starts serving HTTP traffic in-process.
func (e *Engine) Start(ctx context.Context, opts Options) error {
	if opts.Config == nil {
		return errors.New("server config is required")
	}

	e.mu.Lock()
	if e.state == StateRunning || e.state == StateStarting {
		e.mu.Unlock()
		return ErrAlreadyRunning
	}
	e.state = StateStarting
	e.lastError = ""
	e.opts = opts
	e.onLog = opts.OnLog
	e.onStatusChange = opts.OnStatusChange
	e.mu.Unlock()
	e.notifyStatus()

	failStart := func(err error) error {
		e.mu.Lock()
		e.state = StateError
		e.lastError = StartErrorMessage(err, opts.Config)
		e.mu.Unlock()
		e.emitLog("error", "server", err.Error())
		e.notifyStatus()
		return err
	}

	cfg := opts.Config
	if err := cfg.Validate(); err != nil {
		return failStart(fmt.Errorf("validate config: %w", err))
	}

	portNum, err := strconv.Atoi(strings.TrimSpace(cfg.Port))
	if err != nil || portNum < 0 || portNum > 65535 {
		return failStart(fmt.Errorf("invalid port %q", cfg.Port))
	}

	// Pre-bind listener to detect port conflicts before mutating DB/worker state.
	bindAddr := net.JoinHostPort(strings.TrimSpace(cfg.Host), strconv.Itoa(portNum))
	ln, err := net.Listen("tcp", bindAddr)
	if err != nil {
		return failStart(listenError(portNum, err))
	}
	actualPort := portNum
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		actualPort = tcpAddr.Port
	}

	// Ensure resources are rolled back if any initialization step below fails.
	cleanupListener := true
	defer func() {
		if cleanupListener {
			_ = ln.Close()
		}
	}()

	if err := os.MkdirAll(cfg.SoalDir, 0o755); err != nil {
		return failStart(fmt.Errorf("initialize exam package storage: %w", err))
	}

	utils.SetJWTSecret(cfg.JWTSecret)
	handlers.SetSoalStorageDir(cfg.SoalDir)
	handlers.SetSoalUploadLimits(cfg.SoalUploadMaxBytes, cfg.SoalPackageMaxFiles)
	handlers.SetContentCookieSecureMode(cfg.ContentCookieSecure)
	handlers.SetAntiCheatLockThreshold(cfg.AntiCheatLockThreshold)

	if err := db.Connect(cfg.DatabaseURL, db.PoolConfig{
		MaxOpenConns:    cfg.DBMaxOpenConns,
		MaxIdleConns:    cfg.DBMaxIdleConns,
		ConnMaxLifetime: cfg.DBConnMaxLifetime,
	}); err != nil {
		return failStart(fmt.Errorf("connect database: %w", err))
	}
	cleanupDB := true
	defer func() {
		if cleanupDB {
			_ = db.Close()
		}
	}()

	if err := db.RunMigrations(db.DB, opts.MigrationsDir); err != nil {
		return failStart(fmt.Errorf("run migrations: %w", err))
	}

	if err := bootstrapInitialAdmin(db.DB, cfg, e.emitLog); err != nil {
		return failStart(err)
	}

	legacyMigrator := service.NewLegacyMigrator(
		repository.NewExamRepository(db.DB),
		repository.NewExamSessionRepository(db.DB),
	)
	if err := legacyMigrator.Migrate(db.DB); err != nil {
		return failStart(fmt.Errorf("run legacy data migration: %w", err))
	}

	if changed, err := service.RefreshPackageKeys(context.Background(), db.DB, cfg.SoalDir); err != nil {
		e.emitLog("warn", "soal", fmt.Sprintf("Kunci jawaban soal lama belum bisa diperbarui: %v", err))
	} else if changed > 0 {
		e.emitLog("info", "soal", fmt.Sprintf("Kunci jawaban %d soal diperbarui", changed))
	}

	queueCfg := submission.FilesystemQueueConfig{
		MaxRetries:     getEnvInt("QUEUE_MAX_RETRIES", 5),
		StuckThreshold: time.Duration(getEnvInt("QUEUE_STUCK_THRESHOLD_MIN", 5)) * time.Minute,
		DoneRetention:  time.Duration(getEnvInt("QUEUE_DONE_RETENTION_DAYS", 7)) * 24 * time.Hour,
		OnDeadLetter:   submission.DeadLetterRecorder(db.DB),
	}
	subQueue, err := submission.NewFilesystemQueueWithConfig(cfg.QueueDir, queueCfg)
	if err != nil {
		return failStart(fmt.Errorf("initialize submission queue: %w", err))
	}
	cleanupQueue := true
	defer func() {
		if cleanupQueue {
			_ = subQueue.Close()
		}
	}()

	workerCtx, workerCancel := context.WithCancel(context.Background())
	forceAll := strings.EqualFold(strings.TrimSpace(getEnvString("QUEUE_RECOVER_FORCE_ALL", "false")), "true")
	if err := subQueue.RecoverStartup(workerCtx, forceAll); err != nil {
		workerCancel()
		return failStart(fmt.Errorf("recover filesystem queue: %w", err))
	}
	if err := subQueue.MigrateLegacyTable(workerCtx, db.DB); err != nil {
		workerCancel()
		return failStart(fmt.Errorf("migrate legacy submission queue: %w", err))
	}

	processor := submission.NewProcessor(db.DB)
	worker := submission.NewWorkerWithConfig(
		subQueue,
		processor.ProcessBatch,
		getEnvInt("QUEUE_BATCH_SIZE", 5),
		time.Duration(getEnvInt("QUEUE_BATCH_TIMEOUT_MS", 100))*time.Millisecond,
	)
	handlers.SetSubmissionQueue(subQueue)

	retentionDays := getEnvInt("SUBMISSION_QUARANTINE_RETENTION_DAYS", submission.DefaultQuarantineRetentionDays)
	intakeSvc := submission.NewIntakeService(db.DB, submission.IntakeConfig{
		MaxRetries:      getEnvInt("QUEUE_MAX_RETRIES", 5),
		RetentionWindow: time.Duration(retentionDays) * 24 * time.Hour,
	})
	if recovered, err := intakeSvc.RecoverStartup(workerCtx); err != nil {
		workerCancel()
		return failStart(fmt.Errorf("recover durable submission intake: %w", err))
	} else if recovered > 0 {
		e.emitLog("warn", "queue", fmt.Sprintf("Memulihkan %d kiriman ujian tertunda pasca restart server", recovered))
	}
	if err := submission.Resume(workerCtx, db.DB, time.Now()); err != nil {
		workerCancel()
		return failStart(err)
	}
	intakeWorker := submission.NewIntakeWorker(
		intakeSvc,
		getEnvInt("QUEUE_BATCH_SIZE", 5),
		time.Duration(getEnvInt("QUEUE_BATCH_TIMEOUT_MS", 100))*time.Millisecond,
	)
	handlers.SetSubmissionIntake(intakeSvc, intakeWorker.Notify)

	e.tracker.Reset()
	app, err := buildFiberApp(cfg, actualPort, subQueue, opts, e.tracker, e.emitLog)
	if err != nil {
		handlers.SetSubmissionIntake(nil, nil)
		workerCancel()
		return failStart(err)
	}

	conns := newOpenConns()
	app.Server().ConnState = conns.track

	// Commit ownership before starting goroutines.
	cleanupListener = false
	cleanupDB = false
	cleanupQueue = false

	e.mu.Lock()
	e.app = app
	e.conns = conns
	e.subQueue = subQueue
	e.worker = worker
	e.intakeWorker = intakeWorker
	e.workerCancel = workerCancel
	e.boundPort = actualPort
	e.listenAddr = ln.Addr().String()
	e.startedAt = time.Now()
	e.state = StateRunning
	e.lastError = ""
	e.mu.Unlock()

	conn := db.DB
	e.wg.Add(5)
	go func() {
		defer e.wg.Done()
		submission.RunBeat(workerCtx, conn)
	}()
	go func() {
		defer e.wg.Done()
		service.RunSessionCloser(workerCtx, conn)
	}()
	go func() {
		defer e.wg.Done()
		handlers.RunCopyCollector(workerCtx)
	}()
	go func() {
		defer e.wg.Done()
		worker.Run(workerCtx)
	}()
	go func() {
		defer e.wg.Done()
		intakeWorker.Run(workerCtx)
	}()

	listenReady := make(chan struct{})
	var readyOnce sync.Once
	app.Hooks().OnListen(func(_ fiber.ListenData) error {
		readyOnce.Do(func() { close(listenReady) })
		return nil
	})
	listenDone := make(chan error, 1)

	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		serveErr := app.Listener(ln)
		readyOnce.Do(func() { close(listenReady) })
		listenDone <- serveErr
		if serveErr != nil {
			e.mu.Lock()
			wasStopping := e.state == StateStopping || e.state == StateStopped
			if !wasStopping {
				e.state = StateError
				e.lastError = "Server berhenti sendiri. Nyalakan lagi, lalu lihat Catatan server di Bantuan teknis."
			}
			e.mu.Unlock()
			if !wasStopping {
				e.emitLog("error", "server", fmt.Sprintf("Server berhenti sendiri: %v", serveErr))
				e.notifyStatus()
			}
		}
	}()

	select {
	case <-listenReady:
	case <-time.After(2 * time.Second):
	}
	select {
	case err := <-listenDone:
		if err != nil {
			workerCancel()
			e.wg.Wait()
			_ = subQueue.Close()
			_ = db.Close()
			return failStart(fmt.Errorf("serve HTTP listener: %w", err))
		}
	default:
	}

	version := opts.AppVersion
	if version == "" {
		version = "2.0.0"
	}
	e.emitLog("info", "server", fmt.Sprintf("Aether CBT %s (%s/%s) berjalan di http://localhost:%d", version, runtime.GOOS, runtime.GOARCH, actualPort))
	if cfg.Host == "" || cfg.Host == "0.0.0.0" || cfg.Host == "::" {
		for _, ip := range ops.LANIPv4Addresses() {
			e.emitLog("info", "network", fmt.Sprintf("Akses LAN siap: http://%s:%d", ip, actualPort))
		}
	} else {
		e.emitLog("info", "network", fmt.Sprintf("Bind khusus: http://%s:%d", cfg.Host, actualPort))
	}

	e.notifyStatus()
	return nil
}

// Stop gracefully shuts down HTTP serving (releasing the TCP port immediately), drains
// the submission worker, closes the filesystem queue and SQLite database, and waits for
// all engine goroutines to exit.
func (e *Engine) Stop(ctx context.Context) error {
	e.mu.Lock()
	if e.state == StateStopped {
		e.mu.Unlock()
		return nil
	}
	e.state = StateStopping
	app := e.app
	conns := e.conns
	worker := e.worker
	intakeWorker := e.intakeWorker
	workerCancel := e.workerCancel
	subQueue := e.subQueue
	e.app = nil
	e.conns = nil
	e.worker = nil
	e.intakeWorker = nil
	e.workerCancel = nil
	e.subQueue = nil
	e.mu.Unlock()

	e.notifyStatus()
	e.emitLog("info", "server", "Menghentikan server Aether CBT secara aman...")

	var errs []error
	if app != nil {
		endDrain := conns.drain()
		err := app.ShutdownWithContext(ctx)
		endDrain()
		if err != nil {
			errs = append(errs, fmt.Errorf("shutdown fiber: %w", err))
		}
	}
	if workerCancel != nil {
		workerCancel()
	}
	// Wait for both HTTP listener and worker goroutines to exit before closing queue & DB.
	// This avoids racing worker.Stop()'s internal WaitGroup against worker.Run()'s Add(1).
	e.wg.Wait()
	if worker != nil {
		worker.Stop()
	}
	if intakeWorker != nil {
		intakeWorker.Stop()
	}
	handlers.SetSubmissionIntake(nil, nil)
	if subQueue != nil {
		if err := subQueue.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close submission queue: %w", err))
		}
	}

	if err := db.Close(); err != nil {
		errs = append(errs, fmt.Errorf("close database: %w", err))
	}

	e.mu.Lock()
	e.state = StateStopped
	e.startedAt = time.Time{}
	e.listenAddr = ""
	e.boundPort = 0
	e.mu.Unlock()

	e.emitLog("info", "server", "Server Aether CBT berhenti dan port telah dilepas.")
	e.notifyStatus()
	return errors.Join(errs...)
}

// Restart stops the server (if running) and starts it again with new options. Stop always ends
// with a free port and closed storage, so trouble on the way is logged and never leaves an exam
// without a server.
func (e *Engine) Restart(ctx context.Context, opts Options) error {
	stopCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := e.Stop(stopCtx); err != nil {
		e.emitLog("warn", "server", fmt.Sprintf("Server dimatikan dengan kendala, lalu dinyalakan lagi: %v", err))
	}
	return e.Start(ctx, opts)
}

// Status returns a snapshot of the engine state, uptime, database health, and client counts.
func (e *Engine) Status() StatusSnapshot {
	e.mu.Lock()
	snap := StatusSnapshot{
		State:      e.state,
		Host:       "",
		Port:       e.boundPort,
		ListenAddr: e.listenAddr,
		LastError:  e.lastError,
		AppVersion: e.opts.AppVersion,
	}
	if e.opts.Config != nil {
		snap.Host = e.opts.Config.Host
		snap.DatabasePath = e.opts.Config.DatabaseURL
		if snap.Port == 0 {
			if p, err := strconv.Atoi(strings.TrimSpace(e.opts.Config.Port)); err == nil {
				snap.Port = p
			}
		}
	}
	// Snapshot the handle while the engine is still running. Stop may
	// detach the global DB while the desktop is rendering this heartbeat.
	var database *sql.DB
	if e.state == StateRunning {
		database = db.DB
	}
	if e.state == StateRunning && !e.startedAt.IsZero() {
		snap.StartedAt = e.startedAt.Format(time.RFC3339)
		snap.UptimeSeconds = int64(time.Since(e.startedAt).Seconds())
	}
	e.mu.Unlock()

	if snap.DatabasePath != "" {
		if info, err := os.Stat(snap.DatabasePath); err == nil {
			snap.DatabaseBytes = info.Size()
		}
	}

	if database != nil {
		// The heartbeat only needs a count, not the entire roster. A successful query also checks health.
		ids, err := activeStudentIDs(database)
		snap.DatabaseOK = err == nil
		snap.ActiveStudents = e.tracker.connectedStudents(ids, time.Now())
	}

	snap.LANDevices = len(e.tracker.Snapshot(time.Now()))
	return snap
}

// ConnectedClients returns active exam sessions and recent LAN devices.
func (e *Engine) ConnectedClients() ConnectedClientsSnapshot {
	sessions := []ActiveParticipant{}
	e.mu.Lock()
	var database *sql.DB
	if e.state == StateRunning {
		database = db.DB
	}
	e.mu.Unlock()

	if database != nil {
		if queried, err := QueryActiveExamSessions(database); err == nil {
			sessions = queried
			e.tracker.markConnected(sessions, time.Now())
		}
	}

	return ConnectedClientsSnapshot{
		ActiveSessions: sessions,
		LANDevices:     e.tracker.Snapshot(time.Now()),
	}
}

// LANDevices returns the devices that opened the server recently, without asking the database.
func (e *Engine) LANDevices() []LANDevice { return e.tracker.Snapshot(time.Now()) }

// IsRunning reports whether the engine is currently serving requests.
func (e *Engine) IsRunning() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.state == StateRunning
}

// Wait blocks until all engine goroutines terminate.
func (e *Engine) Wait() {
	e.wg.Wait()
}

func (e *Engine) emitLog(level, source, msg string) {
	e.mu.Lock()
	cb := e.onLog
	e.mu.Unlock()

	if cb != nil {
		cb(LogEvent{
			Timestamp: time.Now().Format("15:04:05"),
			Level:     level,
			Source:    source,
			Message:   msg,
		})
		return
	}
	log.Printf("[%s] %s", strings.ToUpper(source), msg)
}

func (e *Engine) notifyStatus() {
	e.mu.Lock()
	cb := e.onStatusChange
	e.mu.Unlock()
	if cb != nil {
		cb(e.Status())
	}
}

func bootstrapInitialAdmin(database *sql.DB, cfg *config.Config, emit func(level, source, msg string)) error {
	var adminCount int
	if err := database.QueryRow(`SELECT COUNT(*) FROM users WHERE role IN ('admin', 'superadmin') AND deleted_at IS NULL`).Scan(&adminCount); err != nil || adminCount > 0 {
		return nil
	}

	setupPW := strings.TrimSpace(os.Getenv("SETUP_ADMIN_PASSWORD"))
	if setupPW == "" {
		emit("warn", "security", "Belum ada akun admin di database. Buat akun admin pertama di menu Data dan akun, atau dengan perintah create-admin.")
		return nil
	}

	isProd := cfg.Environment == "production" || cfg.Environment == "prod"
	if isProd && (setupPW == "admin123" || setupPW == "admin" || setupPW == "password" || len(setupPW) < 8) {
		return errors.New("SETUP_ADMIN_PASSWORD terlalu lemah untuk environment production (minimal 8 karakter dan bukan password default)")
	}
	hash, err := utils.HashPassword(setupPW)
	if err != nil {
		return fmt.Errorf("hash SETUP_ADMIN_PASSWORD: %w", err)
	}
	_, err = database.Exec(`
		INSERT INTO users (tenant_id, username, password_hash, role, full_name, is_active)
		VALUES (1, 'admin', ?, 'admin', 'System Administrator', TRUE)
	`, hash)
	if err != nil {
		return fmt.Errorf("bootstrap initial admin user: %w", err)
	}
	emit("info", "security", "Akun admin awal berhasil dibuat dari SETUP_ADMIN_PASSWORD (username: admin)")
	return nil
}

func buildLocalCORSOrigins(port int) string {
	origins := []string{
		fmt.Sprintf("http://localhost:%d", port),
		fmt.Sprintf("http://127.0.0.1:%d", port),
		"http://localhost:5173",
		"http://127.0.0.1:5173",
	}
	for _, ip := range ops.LANIPv4Addresses() {
		origins = append(origins, fmt.Sprintf("http://%s:%d", ip, port))
	}
	return strings.Join(origins, ",")
}

func buildFiberApp(
	cfg *config.Config,
	port int,
	subQueue *submission.FilesystemQueue,
	opts Options,
	tracker *ClientTracker,
	emit func(level, source, msg string),
) (*fiber.App, error) {
	app := fiber.New(NewFiberConfig())

	app.Use(recover.New())

	// Lightweight request tracker + optional HTTP log emitter.
	app.Use(func(c *fiber.Ctx) error {
		start := time.Now()
		err := c.Next()
		path := c.Path()
		tracker.Record(c.IP(), c.Get("User-Agent"), path, time.Now())
		if id, ok := c.Locals("user_id").(int); ok && c.Locals("role") == "student" {
			tracker.RecordStudent(id, time.Now())
		}

		if strings.HasPrefix(path, "/api/") && path != "/api/health" && (path != "/api/ready" || c.Response().StatusCode() != fiber.StatusOK) {
			status := c.Response().StatusCode()
			level := "http"
			if status >= 500 {
				level = "error"
			} else if status >= 400 {
				level = "warn"
			}
			emit(level, "http", fmt.Sprintf("%s %s -> %d (%s, %s)", c.Method(), path, status, c.IP(), time.Since(start).Round(time.Millisecond)))
		}
		return err
	})

	app.Use(compress.New(compress.Config{Next: func(c *fiber.Ctx) bool {
		return strings.HasPrefix(c.Path(), "/api/exam/content/files/")
	}}))

	app.Use(BodyLimitGuard(cfg.SoalUploadMaxBytes))

	corsOrigins := cfg.CORSAllowedOrigins
	if corsOrigins == "" {
		if opts.DesktopMode || cfg.Environment == "development" || cfg.Environment == "dev" {
			corsOrigins = buildLocalCORSOrigins(port)
		} else {
			return nil, errors.New("CORS_ALLOWED_ORIGINS wajib diisi di production")
		}
	}

	app.Use(cors.New(cors.Config{
		AllowOrigins: corsOrigins,
		AllowHeaders: "Origin, Content-Type, Accept, Authorization, X-Tenant-ID, X-Tenant-Slug, X-Staffing-ID",
		AllowMethods: "GET,POST,PUT,DELETE,OPTIONS",
	}))

	app.Use(middleware.SecurityHeaders())

	api := app.Group("/api")
	api.Use(middleware.TenantMiddleware())

	api.Get("/health", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"status": "ok"})
	})

	api.Get("/ready", readinessProbe(db.DB, cfg.SoalDir, cfg.QueueDir))

	auth := api.Group("/auth")

	loginMax := getEnvInt("AUTH_RATE_LIMIT_PER_MIN", 10)
	loginLimiter := newLoginLimiter(loginMax, middleware.LoginRateLimitKey)
	loginIPMax := getEnvInt("AUTH_IP_RATE_LIMIT_PER_MIN", loginMax*10)
	loginIPLimiter := newLoginLimiter(loginIPMax, middleware.LoginIPRateLimitKey)

	// A school may share one IP across an entire wave. An explicitly configured
	// student budget still counts every request and is independent of staff logins.
	// Without that setting, preserve the existing combined budget for compatibility.
	studentLoginIPLimiter := loginIPLimiter
	defaultStudentMax := 0
	if opts.DesktopMode {
		defaultStudentMax = desktopStudentLoginsPerMinute
	}
	if studentMax := getEnvInt("STUDENT_AUTH_IP_RATE_LIMIT_PER_MIN", defaultStudentMax); studentMax > 0 {
		studentLoginIPLimiter = newLoginLimiter(studentMax, middleware.LoginIPRateLimitKey)
	}

	sebGuard := middleware.SEBGuard(cfg.SEBRequiredConfigKeyHash)

	auth.Post("/login", loginIPLimiter, loginLimiter, handlers.Login)
	auth.Post("/student-login", sebGuard, studentLoginIPLimiter, loginLimiter, handlers.StudentLogin)
	auth.Post("/student-results-login", studentLoginIPLimiter, loginLimiter, handlers.StudentResultsLogin)
	auth.Post("/teacher-login", loginIPLimiter, loginLimiter, handlers.TeacherLogin)

	api.Get("/qrcode", handlers.GetTokenQRCode)

	webhookMax := getEnvInt("WEBHOOK_RATE_LIMIT_PER_MIN", 1000)
	webhookLimiter := limiter.New(limiter.Config{
		Max:        webhookMax,
		Expiration: 1 * time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			token := c.FormValue("attempt_token")
			if token == "" {
				token = c.FormValue("AETHER_ATTEMPT_TOKEN")
			}
			if token == "" {
				token = c.Query("attempt_token")
			}
			if token != "" {
				return "tok:" + token
			}
			tenant := fmt.Sprint(c.Locals("tenant_id"))
			return "ip:" + c.IP() + ":" + tenant
		},
		LimitReached: func(c *fiber.Ctx) error {
			return c.Status(fiber.StatusTooManyRequests).SendString("Too many submissions. Please try again later.")
		},
	})
	api.Post("/exam/submit", webhookLimiter, handlers.SubmitExamAnswers)
	// A device saves about six times a minute. The attempt is the key, because a whole school
	// can share one address.
	copyLimiter := limiter.New(limiter.Config{
		Max:        60,
		Expiration: 1 * time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			if token := c.Get(handlers.AttemptHeader); token != "" {
				return "answers:" + token
			}
			return "answers-ip:" + c.IP()
		},
	})
	api.Post("/exam/answers", copyLimiter, handlers.SaveExamAnswers)
	stepLimiter := limiter.New(limiter.Config{
		Max:        150,
		Expiration: 1 * time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			if token := c.Get(handlers.AttemptHeader); token != "" {
				return "steps:" + token
			}
			return "steps-ip:" + c.IP()
		},
	})
	api.Post("/exam/steps", stepLimiter, sebGuard, handlers.TakeExamStep)
	api.Post("/exam/part", stepLimiter, sebGuard, handlers.CloseExamPart)
	// Results of attempts that were open in the iSpring player during an update.
	api.Post("/ispring/webhook", webhookLimiter, handlers.ISpringWebhook)

	api.Get("/exam/content/questions", sebGuard, handlers.GetExamQuestions)
	api.Get("/exam/content/files/:file", sebGuard, handlers.GetExamFile)

	protected := api.Group("", middleware.AuthMiddleware())

	examStaff := middleware.RequireRoles("admin", "teacher")
	scoped := handlers.StaffingAccess(false)
	adminOnly := middleware.RequireRoles("admin", "superadmin")
	superadminOnly := middleware.RequireRoles("superadmin")

	protected.Get("/supervisor/room-status", examStaff, scoped, handlers.GetRoomStatus)
	protected.Get("/supervisor/cockpit", examStaff, scoped, handlers.GetSupervisorCockpit)
	protected.Get("/supervisor/settings", middleware.RequireRoles("admin"), handlers.GetSupervisorSettings)
	protected.Post("/supervisor/reset", examStaff, scoped, handlers.ResetStudentSession)
	protected.Post("/supervisor/unlock", examStaff, scoped, handlers.UnlockStudentSession)
	protected.Post("/supervisor/transfer-device", examStaff, scoped, handlers.TransferStudentDevice)
	protected.Post("/supervisor/force-submit", examStaff, scoped, handlers.ForceSubmitStudentSession)
	protected.Get("/supervisor/submission-failures", examStaff, scoped, handlers.GetSubmissionFailures)
	protected.Get("/supervisor/submission-reviews", examStaff, scoped, handlers.ListSubmissionReviews)
	protected.Post("/supervisor/submission-reviews/:receipt_id/decision", examStaff, scoped, handlers.DecideSubmissionReview)

	protected.Get("/debug/queue", adminOnly, handlers.GetQueueStatus(subQueue))

	authenticatedExamUsers := middleware.RequireRoles("student", "admin")
	studentOnly := middleware.RequireRoles("student")
	protected.Get("/student/active-info", authenticatedExamUsers, handlers.GetActiveExamInfo)
	protected.Get("/student/mapels", authenticatedExamUsers, handlers.GetAvailableMapels)
	protected.Post("/student/start", sebGuard, studentOnly, handlers.StartExamSession)
	protected.Get("/student/my-sessions", sebGuard, studentOnly, handlers.MySessions)
	protected.Get("/student/submission-status", sebGuard, studentOnly, handlers.GetStudentSubmissionStatus)
	protected.Post("/student/infraction", authenticatedExamUsers, handlers.RecordInfraction)
	protected.Post("/student/progress", sebGuard, studentOnly, handlers.UpdateStudentProgress)
	protected.Get("/student/remaining-time", authenticatedExamUsers, handlers.GetRemainingTime)

	handlers.RegisterStaffingRoutes(protected, adminOnly)
	handlers.RegisterTeachingRoutes(protected, adminOnly)
	handlers.RegisterQuizRoutes(protected)
	handlers.RegisterTryoutRoutes(protected)
	handlers.RegisterStudentResultRoutes(protected)
	handlers.RegisterSchoolRoutes(protected, adminOnly)
	handlers.RegisterHandoffRoutes(protected, adminOnly, true, service.HandoffCoordinator{
		DB: db.DB, PackageRoot: cfg.SoalDir, QueueRoot: cfg.QueueDir,
	})
	protected.Get("/admin/settings", adminOnly, handlers.GetSettings)
	protected.Post("/admin/settings", adminOnly, handlers.UpdateSettings)
	protected.Post("/admin/curriculum/link", adminOnly, handlers.LinkClassSubject)
	protected.Post("/admin/curriculum/unlink", adminOnly, handlers.UnlinkClassSubject)
	protected.Get("/admin/curriculum/class/:kelas_id", adminOnly, handlers.GetClassSubjects)

	docRead := middleware.RequireRoles("teacher", "admin", "superadmin")
	docWrite := middleware.RequireRoles("teacher")
	docAccess := handlers.StaffingAccess(true)
	protected.Get("/exam-documents/attendance-form", docRead, docAccess, handlers.ExamDocumentAttendanceForm)
	protected.Get("/exam-documents/report-form", docRead, docAccess, handlers.ExamDocumentReportForm)
	protected.Get("/exam-documents", docRead, docAccess, handlers.ListExamDocuments)
	protected.Get("/exam-documents/roster", docWrite, docAccess, handlers.ExamDocumentRoster)
	protected.Post("/exam-documents/preview", docWrite, docAccess, handlers.PreviewExamDocument)
	protected.Post("/exam-documents/sign", docWrite, docAccess, handlers.SignExamDocument)
	protected.Get("/exam-documents/:id/pdf", docRead, docAccess, handlers.DownloadExamDocument)
	protected.Post("/admin/students/import-csv", adminOnly, handlers.ImportStudentsCSV)
	protected.Get("/admin/students/import-template", adminOnly, handlers.DownloadStudentsCSVTemplate)
	protected.Get("/admin/results", adminOnly, handlers.ListExamResults)
	protected.Get("/admin/results/progress", adminOnly, handlers.ResultProgress)
	protected.Get("/admin/results/export/:format", adminOnly, handlers.ExportResultsByFormat)
	protected.Get("/admin/results/export-csv", adminOnly, handlers.ExportResultsCSV)
	protected.Get("/admin/results/export-essay/:format", adminOnly, handlers.ExportEssayResults)
	protected.Get("/admin/results/analysis", adminOnly, handlers.GetEducationalAnalysis)
	protected.Get("/admin/results/essays", adminOnly, handlers.GetEssayAnswers)
	protected.Post("/admin/results/essays/grade", adminOnly, handlers.GradeEssayAnswer)
	protected.Get("/admin/results/item-analysis", adminOnly, handlers.GetItemAnalysis)

	protected.Put("/students/:id", adminOnly, handlers.UpdateStudent)
	protected.Delete("/students/:id", adminOnly, handlers.DeleteStudent)
	protected.Post("/students/:id/restore", adminOnly, handlers.RestoreStudent)
	protected.Put("/classes/:id", adminOnly, handlers.UpdateClass)
	protected.Delete("/classes/:id", adminOnly, handlers.DeleteClass)
	protected.Put("/mapel/:id", adminOnly, handlers.UpdateMapel)
	protected.Delete("/mapel/:id", adminOnly, handlers.DeleteMapel)
	protected.Put("/rooms/:id", adminOnly, handlers.UpdateRoom)
	protected.Delete("/rooms/:id", adminOnly, handlers.DeleteRoom)

	protected.Get("/tenants", superadminOnly, handlers.GetAllTenants)
	protected.Post("/tenants", superadminOnly, handlers.CreateTenant)
	protected.Post("/tenants/:id/admin", superadminOnly, handlers.CreateTenantAdmin)

	protected.Get("/users", adminOnly, handlers.GetUsers)
	protected.Post("/users", adminOnly, handlers.CreateUser)

	protected.Get("/me", handlers.Me)
	protected.Put("/me", middleware.RequireRoles("admin", "superadmin", "teacher"), handlers.UpdateMyProfile)

	protected.Get("/students", adminOnly, handlers.GetStudents)
	protected.Post("/students", adminOnly, handlers.CreateStudent)

	protected.Get("/classes", adminOnly, handlers.GetClasses)
	protected.Post("/classes", adminOnly, handlers.CreateClass)
	protected.Get("/mapel", adminOnly, handlers.GetMapel)
	protected.Post("/mapel", adminOnly, handlers.CreateMapel)

	protected.Get("/rooms", adminOnly, handlers.GetRooms)
	protected.Post("/rooms", adminOnly, handlers.CreateRoom)

	protected.Put("/classes/:id/tingkat", adminOnly, handlers.SetClassTingkat)
	protected.Get("/admin/soal-packages", adminOnly, handlers.ListSoalPackages)
	handlers.RegisterBlueprintRoutes(protected, adminOnly)
	protected.Post("/admin/soal-packages/upload", adminOnly, handlers.UploadSoalPackage)
	protected.Post("/admin/soal-packages/:id/check", adminOnly, handlers.CheckSoalPackage)
	protected.Delete("/admin/soal-packages/:id", adminOnly, handlers.DeleteSoalPackage)
	protected.Get("/admin/exams", adminOnly, handlers.ListExams)
	protected.Post("/admin/exams", adminOnly, handlers.CreateExam)
	protected.Put("/admin/exams/:id", adminOnly, handlers.UpdateExam)
	protected.Delete("/admin/exams/:id", adminOnly, handlers.DeleteExam)
	protected.Get("/admin/exam-sessions", adminOnly, handlers.ListExamSessions)
	protected.Post("/admin/exam-sessions", adminOnly, handlers.CreateExamSession)
	protected.Get("/admin/exam-sessions/:id/live", adminOnly, handlers.GetSessionLive)
	protected.Put("/admin/exam-sessions/:id", adminOnly, handlers.RegularSessionOnly, handlers.UpdateExamSession)
	protected.Put("/admin/exam-sessions/:id/participants", adminOnly, handlers.RegularSessionOnly, handlers.ReplaceSessionParticipants)
	protected.Delete("/admin/exam-sessions/:id", adminOnly, handlers.RegularSessionOnly, handlers.DeleteExamSession)
	protected.Post("/admin/exam-sessions/:id/classes", adminOnly, handlers.RegularSessionOnly, handlers.LinkSessionClasses)
	protected.Put("/admin/exam-sessions/:id/classes", adminOnly, handlers.RegularSessionOnly, handlers.ReplaceSessionClasses)
	protected.Post("/admin/exam-sessions/:id/rooms", adminOnly, handlers.RegularSessionOnly, handlers.LinkSessionRooms)
	protected.Put("/admin/exam-sessions/:id/rooms", adminOnly, handlers.RegularSessionOnly, handlers.ReplaceSessionRooms)
	protected.Post("/admin/exam-sessions/:id/rotate-token", adminOnly, handlers.RotateSessionToken)
	protected.Get("/admin/makeup", adminOnly, handlers.GetMakeup)
	protected.Post("/admin/makeup/plan", adminOnly, handlers.PlanMakeup)
	protected.Post("/admin/makeup", adminOnly, handlers.CreateMakeup)
	protected.Delete("/admin/makeup/:id", adminOnly, handlers.CancelMakeup)

	mountWebFrontend(app, opts.WebBuildDir)
	return app, nil
}

func mountWebFrontend(app *fiber.App, customBuildDir string) {
	app.Use(StaticCacheControl())
	if embeddedFS := webui.DistFS(); embeddedFS != nil {
		indexHTML, _ := fs.ReadFile(embeddedFS, "index.html")
		app.Use("/", filesystem.New(filesystem.Config{
			Root:         http.FS(embeddedFS),
			Browse:       false,
			Index:        "index.html",
			NotFoundFile: "",
		}))
		app.Get("/*", func(c *fiber.Ctx) error {
			path := strings.ToLower(c.Path())
			if path == "/api" || strings.HasPrefix(path, "/api/") {
				return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
					"error": "API route not found",
				})
			}
			if len(indexHTML) == 0 {
				return c.Status(fiber.StatusNotFound).SendString("Embedded frontend build not found")
			}
			c.Set("Content-Type", "text/html; charset=utf-8")
			return c.Status(fiber.StatusOK).Send(indexHTML)
		})
		return
	}

	webBuildDir := resolveWebBuildDir(customBuildDir)
	app.Static("/", webBuildDir)
	app.Get("/*", func(c *fiber.Ctx) error {
		path := strings.ToLower(c.Path())
		if path == "/api" || strings.HasPrefix(path, "/api/") {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "API route not found",
			})
		}
		indexPath := filepath.Join(webBuildDir, "index.html")
		if _, err := os.Stat(indexPath); os.IsNotExist(err) {
			return c.Status(fiber.StatusNotFound).SendString("Frontend build not found")
		}
		return c.SendFile(indexPath)
	})
}

func resolveWebBuildDir(custom string) string {
	candidates := []string{}
	if strings.TrimSpace(custom) != "" {
		candidates = append(candidates, strings.TrimSpace(custom))
	}
	candidates = append(candidates, "./web/build", "../web/build")
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		candidates = append(
			candidates,
			filepath.Join(exeDir, "web", "build"),
			filepath.Join(exeDir, "..", "..", "..", "web", "build"),
		)
	}
	for _, dir := range candidates {
		if _, err := os.Stat(filepath.Join(dir, "index.html")); err == nil {
			if abs, absErr := filepath.Abs(dir); absErr == nil {
				return abs
			}
			return dir
		}
	}
	if abs, err := filepath.Abs("./web/build"); err == nil {
		return abs
	}
	return "./web/build"
}

func getEnvString(key, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}

func getEnvInt(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}
