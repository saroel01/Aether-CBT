package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/saroel01/aether-cbt/internal/config"
	"github.com/saroel01/aether-cbt/internal/db"
)

func testServerConfig(t *testing.T, port string) *config.Config {
	t.Helper()
	dir := t.TempDir()
	pool := db.DefaultPoolConfig()
	return &config.Config{
		Host:                   "127.0.0.1",
		Port:                   port,
		DataDir:                dir,
		DatabaseURL:            filepath.Join(dir, "cbt_aether.db"),
		QueueDir:               filepath.Join(dir, "queue"),
		SoalDir:                filepath.Join(dir, "soal"),
		Environment:            "development",
		JWTSecret:              "test-jwt-secret-key-with-sufficient-length-32-chars",
		DBMaxOpenConns:         pool.MaxOpenConns,
		DBMaxIdleConns:         pool.MaxIdleConns,
		DBConnMaxLifetime:      pool.ConnMaxLifetime,
		SoalUploadMaxBytes:     100 * 1024 * 1024,
		SoalPackageMaxFiles:    5000,
		AntiCheatLockThreshold: 3,
		ContentCookieSecure:    "auto",
	}
}

func TestEngine_StartStopRestart(t *testing.T) {
	eng := NewEngine()
	cfg := testServerConfig(t, "0")

	opts := Options{
		Config:      cfg,
		AppVersion:  "test-1.0",
		DesktopMode: true,
	}

	if err := eng.Start(t.Context(), opts); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	snap := eng.Status()
	if snap.State != StateRunning {
		t.Fatalf("state = %q, want %q", snap.State, StateRunning)
	}
	if snap.Port <= 0 {
		t.Fatalf("expected non-zero bound port, got %d", snap.Port)
	}
	if !snap.DatabaseOK {
		t.Fatalf("expected DatabaseOK=true")
	}

	// Verify /api/health responds over live HTTP socket.
	healthURL := fmt.Sprintf("http://127.0.0.1:%d/api/health", snap.Port)
	resp, err := http.Get(healthURL)
	if err != nil {
		t.Fatalf("GET %s failed: %v", healthURL, err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d, want 200", resp.StatusCode)
	}

	// Starting again while running must return ErrAlreadyRunning.
	if err := eng.Start(t.Context(), opts); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("second Start error = %v, want ErrAlreadyRunning", err)
	}

	// Stop must release the bound port immediately.
	stopCtx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := eng.Stop(stopCtx); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}

	if err := CheckPortAvailable("127.0.0.1", snap.Port); err != nil {
		t.Fatalf("port %d should be released after Stop: %v", snap.Port, err)
	}

	// Restart on the same port must succeed cleanly.
	cfg.Port = strconv.Itoa(snap.Port)
	if err := eng.Restart(t.Context(), opts); err != nil {
		t.Fatalf("Restart failed: %v", err)
	}
	defer func() {
		ctx, c := context.WithTimeout(context.Background(), 5*time.Second)
		defer c()
		_ = eng.Stop(ctx)
	}()

	if !eng.IsRunning() {
		t.Fatalf("expected engine to be running after Restart")
	}
}

func TestEngine_PortConflict(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen occupied port: %v", err)
	}
	defer ln.Close()

	occupiedPort := ln.Addr().(*net.TCPAddr).Port
	if err := CheckPortAvailable("127.0.0.1", occupiedPort); !errors.Is(err, ErrPortInUse) {
		t.Fatalf("CheckPortAvailable error = %v, want ErrPortInUse", err)
	}

	eng := NewEngine()
	cfg := testServerConfig(t, strconv.Itoa(occupiedPort))
	err = eng.Start(t.Context(), Options{
		Config:      cfg,
		DesktopMode: true,
	})
	if !errors.Is(err, ErrPortInUse) {
		t.Fatalf("Start on occupied port error = %v, want ErrPortInUse", err)
	}
	if eng.Status().State != StateError {
		t.Fatalf("state = %q, want %q", eng.Status().State, StateError)
	}
}

func TestClientTracker(t *testing.T) {
	t.Parallel()

	tracker := NewClientTracker()
	now := time.Now()

	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ip := fmt.Sprintf("192.168.1.%d", 10+idx)
			tracker.Record(ip, "Mozilla/5.0 Chrome/125.0", "/api/student/active-info", now)
			tracker.Record(ip, "Mozilla/5.0 SEB/3.7", "/api/exam/content/1", now.Add(time.Second))
		}(i)
	}
	wg.Wait()

	devices := tracker.Snapshot(now.Add(2 * time.Second))
	if len(devices) != 20 {
		t.Fatalf("len(devices) = %d, want 20", len(devices))
	}
	for _, d := range devices {
		if d.RequestCount != 2 {
			t.Errorf("device %s RequestCount = %d, want 2", d.IP, d.RequestCount)
		}
	}

	// Expired entries are excluded from snapshots.
	afterTTL := tracker.Snapshot(now.Add(deviceRetentionTTL + time.Minute))
	if len(afterTTL) != 0 {
		t.Fatalf("expected 0 devices after TTL, got %d", len(afterTTL))
	}
}
