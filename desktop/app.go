package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/saroel01/aether-cbt/desktop/internal/loghub"
	"github.com/saroel01/aether-cbt/desktop/internal/settings"
	"github.com/saroel01/aether-cbt/desktop/internal/sysops"
	"github.com/saroel01/aether-cbt/internal/config"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ops"
	"github.com/saroel01/aether-cbt/internal/server"
)

// AppVersion can be overridden at link time with -ldflags="-X main.AppVersion=2.0.0".
var AppVersion = "2.1.0-dev"

// PortCheckResult describes TCP port availability before starting the server.
type PortCheckResult struct {
	Port          int    `json:"port"`
	Available     bool   `json:"available"`
	UsedBySelf    bool   `json:"usedBySelf"`
	SuggestedPort int    `json:"suggestedPort"`
	Message       string `json:"message"`
}

// NetworkOverview bundles detected adapters, privilege status, and firewall status.
type NetworkOverview struct {
	Interfaces []sysops.NetworkInterface `json:"interfaces"`
	Privilege  sysops.PrivilegeStatus    `json:"privilege"`
	Firewall   sysops.FirewallStatus     `json:"firewall"`
	PrimaryURL string                    `json:"primaryUrl"`
}

// SaveConfigInput holds user-editable settings sent from the frontend.
type SaveConfigInput struct {
	Host    string `json:"host"`
	Port    int    `json:"port"`
	DataDir string `json:"dataDir"`
	SoalDir string `json:"soalDir"`
	Theme   string `json:"theme"`
}

// App is the Wails v2 bound controller exposing proctor operations to the Svelte frontend.
type App struct {
	ctx        context.Context
	mu         sync.RWMutex
	operations sync.RWMutex // serialize storage changes and server transitions
	store      *settings.Store
	cfg        settings.DesktopConfig
	engine     *server.Engine
	logs       *loghub.Hub
	stopTicker chan struct{}
	tickerOnce sync.Once
	tickerWG   sync.WaitGroup

	awake            sysops.KeepAwake
	awakeFailed      atomic.Bool
	quitConfirmed    atomic.Bool
	autoBackupFailed atomic.Bool
	backupCopy       atomic.Value // one of the copy… constants
	otherDeviceSeen  atomic.Bool
	openedPort       atomic.Int64 // the port that Izinkan opened in this session
	provenSince      atomic.Int64 // only devices seen from this moment count
	addresses        *[]string    // used only by the heartbeat goroutine
	daily            *loghub.Daily

	background   sync.WaitGroup // backups and copies that nobody waits for
	backupMu     sync.Mutex     // taken after operations, never before it
	backedUpDB   string         // the rest is guarded by backupMu
	backedUp     dataMark
	newestBackup string
}

// NewApp constructs the Wails App with persistent local settings, bounded log hub,
// and an in-process Aether CBT server engine.
func NewApp() *App {
	cfgPath, err := settings.DefaultConfigPath()
	if err != nil {
		cfgPath = "aether-desktop.json"
	}
	store := settings.NewStore(cfgPath)
	cfg, err := store.Load()
	if err != nil {
		log.Printf("desktop settings load warning: %v", err)
	}

	hub := loghub.New(loghub.DefaultCapacity)
	log.SetOutput(hub.StdLogWriter(os.Stderr))

	app := &App{
		store:      store,
		cfg:        cfg,
		engine:     server.NewEngine(),
		logs:       hub,
		stopTicker: make(chan struct{}),
	}
	app.daily = loghub.NewDaily(app.logDir)
	hub.KeepDaily(app.daily)
	if cfg.BackupCopyDir != "" {
		app.setCopyState(copyWaiting)
	}
	return app
}

func (a *App) logDir() string {
	dbPath, _, _ := a.storagePaths()
	return filepath.Join(filepath.Dir(dbPath), "logs")
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	a.logs.SetListener(func(entry loghub.Entry) {
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "server:log", entry)
		}
	})

	a.logs.Add("info", "desktop", fmt.Sprintf("Aether CBT Proctor %s siap digunakan.", AppVersion))

	// Emit lightweight 2-second heartbeat while running so uptime stays live without aggressive polling.
	a.tickerWG.Add(1)
	go func() {
		defer a.tickerWG.Done()
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for beat := 0; ; beat++ {
			select {
			case <-a.stopTicker:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.keepAwake()
				a.noteOtherDevices()
				if beat%3 == 0 {
					a.watchNetwork(ctx)
				}
				if a.engine.IsRunning() {
					wailsRuntime.EventsEmit(ctx, "server:status", a.GetServerStatus())
				}
			}
		}
	}()

	go a.runAutoBackups(ctx)

	a.mu.RLock()
	autoStart := a.cfg.AutoStartServer
	a.mu.RUnlock()

	if autoStart {
		go func() {
			if _, err := a.StartServer(); err != nil {
				a.logs.Add("error", "desktop", fmt.Sprintf("Server tidak menyala sendiri: %v", err))
			}
		}()
	}
}

func (a *App) shutdown(ctx context.Context) {
	a.tickerOnce.Do(func() {
		close(a.stopTicker)
	})
	a.tickerWG.Wait()
	_ = a.awake.Set(false)

	if a.engine.IsRunning() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := a.engine.Stop(stopCtx); err != nil {
			log.Printf("shutdown stop server warning: %v", err)
		}
	}
	a.waitForBackup(time.Minute)
	if a.daily != nil {
		a.daily.Close()
	}
}

// --- 1. Server Lifecycle & Quick Portal Launch ---

func (a *App) GetServerStatus() server.StatusSnapshot {
	snap := a.engine.Status()
	a.mu.RLock()
	cfg := a.cfg
	a.mu.RUnlock()

	// A running wildcard host ("") is intentional. A stopped engine may
	// retain its previous configuration; show what will be used on Start.
	if snap.State == server.StateStopped || snap.State == server.StateError || snap.Port == 0 {
		snap.Port = cfg.Port
		snap.Host = cfg.Host
		snap.DatabaseBytes = 0
		snap.DatabasePath = ""
	}
	if snap.DatabasePath == "" {
		snap.DatabasePath = filepath.Join(cfg.DataDir, "cbt_aether.db")
		if info, err := os.Stat(snap.DatabasePath); err == nil {
			snap.DatabaseBytes = info.Size()
		}
	}
	if snap.AppVersion == "" {
		snap.AppVersion = AppVersion
	}
	return snap
}

func (a *App) StartServer() (server.StatusSnapshot, error) {
	a.operations.Lock()
	defer a.operations.Unlock()
	return a.startServerLocked(a.engine.Start)
}

func (a *App) RestartServer() (server.StatusSnapshot, error) {
	a.operations.Lock()
	defer a.operations.Unlock()
	return a.startServerLocked(a.engine.Restart)
}

func (a *App) startServerLocked(start func(context.Context, server.Options) error) (server.StatusSnapshot, error) {
	a.forgetOtherDevices(time.Now())
	err := start(context.Background(), a.buildEngineOptions())
	status := a.GetServerStatus()
	if err != nil && status.LastError != "" {
		err = errors.New(status.LastError) // the same words as on the status card
	}
	return status, err
}

// StopServer also makes a backup in the background: an exam has usually just ended.
func (a *App) StopServer() (server.StatusSnapshot, error) {
	status, err := a.stopServer()
	if err == nil {
		a.backupSoon()
	}
	return status, err
}

func (a *App) stopServer() (server.StatusSnapshot, error) {
	a.operations.Lock()
	defer a.operations.Unlock()
	err := a.stopServerLocked()
	return a.GetServerStatus(), err
}

// stopServerLocked reports only a server that is still on. Trouble on the way down is for the log.
func (a *App) stopServerLocked() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := a.engine.Stop(ctx)
	if err != nil && a.engine.Status().State == server.StateStopped {
		a.logs.Add("warn", "server", fmt.Sprintf("Server sudah mati, dengan kendala: %v", err))
		return nil
	}
	return err
}

func (a *App) OpenPortal(role string) error {
	status := a.GetServerStatus()
	if status.State != server.StateRunning {
		return errors.New("nyalakan server sebelum membuka portal")
	}
	port := status.Port
	if port <= 0 {
		port = 3000
	}
	host := "localhost"
	if status.Host != "" && status.Host != "0.0.0.0" {
		host = status.Host
	}

	target := fmt.Sprintf("http://%s:%d%s", host, port, portalPath(role))
	if a.ctx != nil {
		wailsRuntime.BrowserOpenURL(a.ctx, target)
	}
	return nil
}

func portalPath(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "admin":
		return "/admin"
	case "teacher", "guru":
		return "/teacher/login"
	case "student", "peserta":
		return "/student/login"
	default:
		return "/"
	}
}

// --- 2. Config, Storage & Port Conflict Detection ---

func (a *App) GetConfig() settings.PublicConfig {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.cfg.ToPublic(a.store.Path())
}

func (a *App) SaveConfig(input SaveConfigInput) (settings.PublicConfig, error) {
	a.operations.Lock()
	defer a.operations.Unlock()
	running := a.engine.IsRunning()
	a.mu.RLock()
	moves := strings.TrimSpace(input.DataDir) != a.cfg.DataDir || strings.TrimSpace(input.SoalDir) != a.cfg.SoalDir
	a.mu.RUnlock()
	if moves && !running {
		// Let a running backup finish with the folders that it started with.
		a.backupMu.Lock()
		defer a.backupMu.Unlock()
	}
	a.mu.Lock()
	next := a.cfg
	next.Host = strings.TrimSpace(input.Host)
	next.Port = input.Port
	next.DataDir = strings.TrimSpace(input.DataDir)
	next.SoalDir = strings.TrimSpace(input.SoalDir)
	if running && (next.DataDir != a.cfg.DataDir || next.SoalDir != a.cfg.SoalDir) {
		a.mu.Unlock()
		return settings.PublicConfig{}, errors.New("hentikan server sebelum mengganti folder")
	}
	if input.Theme != "" {
		next.Theme = input.Theme
	}
	if err := a.store.Save(next); err != nil {
		a.mu.Unlock()
		return settings.PublicConfig{}, err
	}
	a.cfg = next
	pub := a.cfg.ToPublic(a.store.Path())
	a.mu.Unlock()

	a.logs.Add("info", "config", fmt.Sprintf("Konfigurasi disimpan (host=%q, port=%d, data=%s)", pub.Host, pub.Port, pub.DataDir))
	return pub, nil
}

func (a *App) CheckPort(host string, port int) PortCheckResult {
	if err := settings.ValidatePort(port); err != nil {
		return PortCheckResult{
			Port:      port,
			Available: false,
			Message:   err.Error(),
		}
	}

	snap := a.engine.Status()
	if snap.State == server.StateRunning && snap.Port == port {
		return PortCheckResult{
			Port:       port,
			Available:  true,
			UsedBySelf: true,
			Message:    fmt.Sprintf("Port %d sedang dipakai server ini.", port),
		}
	}

	if err := server.CheckPortAvailable(host, port); err != nil {
		if errors.Is(err, server.ErrAddressGone) {
			// Another port does not help here.
			return PortCheckResult{Port: port, Message: fmt.Sprintf("Alamat %s tidak ada lagi di komputer ini.", host)}
		}
		suggested := server.SuggestAvailablePort(host, port)
		msg := fmt.Sprintf("Port %d sedang dipakai aplikasi lain.", port)
		if errors.Is(err, server.ErrPortNotAllowed) {
			suggested = 3000
			if server.CheckPortAvailable(host, suggested) != nil {
				suggested = server.SuggestAvailablePort(host, suggested)
			}
			msg = fmt.Sprintf("Port %d tidak boleh dipakai di komputer ini.", port)
		}
		if suggested > 0 {
			msg += fmt.Sprintf(" Port %d bisa dipakai.", suggested)
		}
		return PortCheckResult{
			Port:          port,
			Available:     false,
			SuggestedPort: suggested,
			Message:       msg,
		}
	}

	return PortCheckResult{
		Port:      port,
		Available: true,
		Message:   fmt.Sprintf("Port %d bisa dipakai.", port),
	}
}

func (a *App) PickDirectory(title string, defaultDir string) (string, error) {
	if a.ctx == nil {
		return "", errors.New("desktop window context not initialized")
	}
	if strings.TrimSpace(title) == "" {
		title = "Pilih Folder"
	}
	dir, err := wailsRuntime.OpenDirectoryDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title:                title,
		DefaultDirectory:     defaultDir,
		CanCreateDirectories: true,
	})
	if err != nil {
		return "", fmt.Errorf("open directory dialog: %w", err)
	}
	return dir, nil
}

// --- 3. Network Diagnostics, QR Code & Connected Clients ---

func (a *App) GetNetworkOverview() NetworkOverview {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	a.mu.RLock()
	port := a.cfg.Port
	a.mu.RUnlock()
	if snap := a.engine.Status(); snap.State == server.StateRunning && snap.Port > 0 {
		port = snap.Port
	}

	ifaces, err := sysops.ListNetworkInterfaces(ctx)
	if err != nil {
		ifaces = []sysops.NetworkInterface{}
	}

	primaryURL := fmt.Sprintf("http://localhost:%d", port)
	if len(ifaces) > 0 {
		primaryURL = fmt.Sprintf("http://%s:%d", ifaces[0].IPv4, port)
	}

	firewall := sysops.GetFirewallStatus(ctx, port)
	if firewall.Backend == "ufw" && !firewall.Open && a.openedPort.Load() == int64(port) {
		// UFW hides its rules from a standard user, but this one was just made here.
		firewall.Open, firewall.RuleExists = true, true
		firewall.Detail = "HP dan komputer lain di jaringan ini boleh membuka ujian."
	}
	return NetworkOverview{
		Interfaces: ifaces,
		Privilege:  sysops.GetPrivilegeStatus(),
		Firewall:   firewall,
		PrimaryURL: primaryURL,
	}
}

func (a *App) TestRouter(gatewayIP string) sysops.RouterTestResult {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	res := sysops.TestRouterReachability(ctx, gatewayIP)
	level := "info"
	if !res.Reachable {
		level = "warn"
	}
	a.logs.Add(level, "network", res.Message)
	return res
}

func (a *App) GenerateQRDataURL(rawURL string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", errors.New("URL tidak valid untuk pembuatan QR Code")
	}
	return qrDataURL(trimmed)
}

func (a *App) GetConnectedClients() server.ConnectedClientsSnapshot {
	return a.engine.ConnectedClients()
}

// --- 4. Firewall & OS Privileges ---

func (a *App) OpenFirewallPort(port int) sysops.ActionResult {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	res := sysops.OpenFirewallPort(ctx, port)
	if res.Success {
		a.openedPort.Store(int64(port))
	}
	level := "info"
	if !res.Success {
		level = "warn"
	}
	a.logs.Add(level, "firewall", res.Message)
	return res
}

func (a *App) CloseFirewallPort(port int) sysops.ActionResult {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	res := sysops.CloseFirewallPort(ctx, port)
	if res.Success {
		a.openedPort.Store(0)
		a.forgetOtherDevices(time.Now())
	}
	level := "info"
	if !res.Success {
		level = "warn"
	}
	a.logs.Add(level, "firewall", res.Message)
	return res
}

// --- 5. Safe Static IP & Revert to DHCP ---

func (a *App) ApplyStaticIP(cfg sysops.StaticIPConfig) sysops.ActionResult {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	res := sysops.ApplyStaticIP(ctx, cfg)
	level := "info"
	if !res.Success {
		level = "warn"
	}
	a.logs.Add(level, "network", res.Message)
	return res
}

func (a *App) RevertToDHCP(ifaceName string) sysops.ActionResult {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	res := sysops.RevertToDHCP(ctx, ifaceName)
	level := "info"
	if !res.Success {
		level = "warn"
	}
	a.logs.Add(level, "network", res.Message)
	return res
}

// --- 6. Start by itself ---

// GetStartsItself tells whether the exam comes back on its own after the computer was restarted:
// the app opens with the computer, and turns the server on.
func (a *App) GetStartsItself() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.cfg.AutoStartServer && sysops.GetAutostartStatus().Enabled
}

func (a *App) SetStartsItself(on bool) (bool, error) {
	if _, err := sysops.SetAutostart(on); err != nil {
		a.logs.Add("error", "system", fmt.Sprintf("Menyala sendiri tidak dapat diubah: %v", err))
		return a.GetStartsItself(), errors.New("komputer ini menolak perubahan itu")
	}
	a.mu.Lock()
	next := a.cfg
	next.AutoStartServer = on
	err := a.store.Save(next)
	if err == nil {
		a.cfg = next
	}
	a.mu.Unlock()
	if err != nil {
		_, _ = sysops.SetAutostart(!on) // both or neither
		return a.GetStartsItself(), err
	}
	if on {
		a.logs.Add("info", "system", "Aplikasi dan server menyala sendiri saat komputer dihidupkan.")
	} else {
		a.logs.Add("info", "system", "Aplikasi dan server tidak lagi menyala sendiri.")
	}
	return on, nil
}

// --- 7. Maintenance (Doctor, Admin Account, Backup/Restore .tar.gz) & Logs ---

func (a *App) RunDoctor() []ops.DoctorCheck {
	a.operations.RLock()
	defer a.operations.RUnlock()
	dbPath, queueDir, soalDir := a.storagePaths()
	return ops.RunDoctor(dbPath, queueDir, soalDir)
}

func (a *App) GetAdminStatus() (*ops.AdminStatus, error) {
	a.operations.RLock()
	defer a.operations.RUnlock()
	dbPath, _, _ := a.storagePaths()
	return ops.CheckAdminStatus(dbPath)
}

func (a *App) SaveAdminAccount(input ops.AdminAccountInput) (*ops.AdminAccountResult, error) {
	a.operations.Lock()
	defer a.operations.Unlock()
	dbPath, _, _ := a.storagePaths()
	res, err := ops.UpsertAdminAccount(dbPath, input)
	if err != nil {
		return nil, err
	}
	action := "dibuat"
	if res.Updated {
		action = "diperbarui"
	}
	a.logs.Add("info", "security", fmt.Sprintf("Akun %s %q berhasil %s.", res.Role, res.Username, action))
	return res, nil
}

func (a *App) BackupArchiveDialog() (*ops.ArchiveBackupResult, error) {
	a.operations.Lock()
	defer a.operations.Unlock()
	if a.ctx == nil {
		return nil, errors.New("desktop window context not initialized")
	}
	dbPath, _, soalDir := a.storagePaths()
	defaultDir := filepath.Join(filepath.Dir(dbPath), "backups")
	_ = os.MkdirAll(defaultDir, 0o755)
	defaultFile := fmt.Sprintf("aether-cbt-backup-%s.tar.gz", time.Now().Format("20060102-150405"))

	destPath, err := wailsRuntime.SaveFileDialog(a.ctx, wailsRuntime.SaveDialogOptions{
		Title:            "Simpan Arsip Backup Aether CBT (.tar.gz)",
		DefaultDirectory: defaultDir,
		DefaultFilename:  defaultFile,
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "Arsip Backup Aether CBT (*.tar.gz)", Pattern: "*.tar.gz"},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("open save dialog: %w", err)
	}
	if strings.TrimSpace(destPath) == "" {
		return nil, nil // User cancelled dialog.
	}
	if !strings.HasSuffix(strings.ToLower(destPath), ".tar.gz") {
		destPath += ".tar.gz"
	}

	res, err := ops.BackupArchive(dbPath, soalDir, destPath, AppVersion)
	if err != nil {
		a.logs.Add("error", "backup", fmt.Sprintf("Backup arsip gagal: %v", err))
		return nil, err
	}
	a.logs.Add("info", "backup", fmt.Sprintf("Backup arsip selesai (%d file soal): %s", res.SoalFileCount, res.ArchivePath))
	return res, nil
}

func (a *App) RestoreArchiveDialog() (*ops.ArchiveRestoreResult, error) {
	a.operations.Lock()
	defer a.operations.Unlock()
	if a.ctx == nil {
		return nil, errors.New("desktop window context not initialized")
	}
	dbPath, _, soalDir := a.storagePaths()
	defaultDir := filepath.Join(filepath.Dir(dbPath), "backups")

	srcPath, err := wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title:            "Pilih File Backup Aether CBT untuk Dipulihkan",
		DefaultDirectory: defaultDir,
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "Arsip & Database Backup (*.tar.gz, *.db)", Pattern: "*.tar.gz;*.db"},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("open file dialog: %w", err)
	}
	if strings.TrimSpace(srcPath) == "" {
		return nil, nil // User cancelled dialog.
	}

	wasRunning := a.engine.IsRunning()
	if wasRunning {
		a.logs.Add("info", "restore", "Menghentikan server sementara sebelum proses restore...")
		if err := a.stopServerLocked(); err != nil {
			return nil, fmt.Errorf("server belum bisa dimatikan, jadi data tidak diubah: %w", err)
		}
	}
	a.backupMu.Lock()
	defer a.backupMu.Unlock()

	res, err := ops.RestoreArchive(srcPath, dbPath, soalDir)
	if err != nil {
		a.logs.Add("error", "restore", fmt.Sprintf("Restore gagal: %v", err))
		// Even if the database rollback succeeded, the package rollback may
		// have failed. Restart only after an entirely successful restore.
		return nil, fmt.Errorf("server tetap berhenti; periksa cadangan dan pemulihan: %w", err)
	}

	a.logs.Add("info", "restore", fmt.Sprintf("Restore berhasil dari %s (backup keamanan: %s)", res.RestoredFrom, res.SafetyBackup))

	if wasRunning {
		if startErr := a.engine.Start(context.Background(), a.buildEngineOptions()); startErr != nil {
			a.logs.Add("error", "restore", fmt.Sprintf("Restore berhasil tetapi server gagal menyala ulang: %v", startErr))
			return res, fmt.Errorf("restore berhasil tetapi gagal menyalakan server ulang: %w", startErr)
		}
	}
	return res, nil
}

func (a *App) GetLogs() []loghub.Entry {
	return a.logs.List()
}

func (a *App) ClearLogs() {
	a.logs.Clear()
}

func (a *App) storagePaths() (dbPath, queueDir, soalDir string) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	dbPath = filepath.Join(a.cfg.DataDir, "cbt_aether.db")
	queueDir = filepath.Join(a.cfg.DataDir, "queue")
	soalDir = a.cfg.SoalDir
	if strings.TrimSpace(soalDir) == "" {
		soalDir = filepath.Join(a.cfg.DataDir, "soal")
	}
	return dbPath, queueDir, soalDir
}

func (a *App) buildEngineOptions() server.Options {
	a.mu.RLock()
	cfg := a.cfg
	a.mu.RUnlock()

	dbPath, queueDir, soalDir := a.storagePaths()
	pool := db.DefaultPoolConfig()

	srvCfg := &config.Config{
		Host:                   cfg.Host,
		Port:                   strconv.Itoa(cfg.Port),
		DataDir:                cfg.DataDir,
		DatabaseURL:            dbPath,
		QueueDir:               queueDir,
		SoalDir:                soalDir,
		Environment:            "development",
		JWTSecret:              cfg.JWTSecret,
		DBMaxOpenConns:         pool.MaxOpenConns,
		DBMaxIdleConns:         pool.MaxIdleConns,
		DBConnMaxLifetime:      pool.ConnMaxLifetime,
		SoalUploadMaxBytes:     100 * 1024 * 1024,
		SoalPackageMaxFiles:    5000,
		AntiCheatLockThreshold: 3,
		ContentCookieSecure:    "auto",
	}

	return server.Options{
		Config:      srvCfg,
		AppVersion:  AppVersion,
		DesktopMode: true,
		OnLog: func(ev server.LogEvent) {
			if ev.Level == "http" {
				return // successful visits would push out what matters within seconds
			}
			a.logs.Add(ev.Level, ev.Source, ev.Message)
		},
		OnStatusChange: func(snap server.StatusSnapshot) {
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "server:status", snap)
			}
		},
	}
}
