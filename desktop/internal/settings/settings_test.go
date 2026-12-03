package settings

import (
	"path/filepath"
	"testing"
)

func TestValidatePort(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		port    int
		wantErr bool
	}{
		{name: "standard 3000", port: 3000, wantErr: false},
		{name: "http 80", port: 80, wantErr: false},
		{name: "https 443", port: 443, wantErr: false},
		{name: "high valid 65535", port: 65535, wantErr: false},
		{name: "zero rejected", port: 0, wantErr: true},
		{name: "privileged 22 rejected", port: 22, wantErr: true},
		{name: "above 65535 rejected", port: 70000, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := ValidatePort(tt.port)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidatePort(%d) err = %v, wantErr = %v", tt.port, err, tt.wantErr)
			}
		})
	}
}

func TestValidateHost(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		host    string
		wantErr bool
	}{
		{name: "empty all interfaces", host: "", wantErr: false},
		{name: "0.0.0.0", host: "0.0.0.0", wantErr: false},
		{name: "localhost", host: "localhost", wantErr: false},
		{name: "valid ipv4", host: "192.168.1.10", wantErr: false},
		{name: "invalid hostname", host: "bad;host", wantErr: true},
		{name: "ipv6 not accepted for lan ipv4 host", host: "::1", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateHost(tt.host)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateHost(%q) err = %v, wantErr = %v", tt.host, err, tt.wantErr)
			}
		})
	}
}

func TestStore_LoadSaveRoundTrip(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	store := NewStore(cfgPath)

	cfg, err := store.Load()
	if err != nil {
		t.Fatalf("initial Load failed: %v", err)
	}
	if cfg.Port != 3000 {
		t.Fatalf("default Port = %d, want 3000", cfg.Port)
	}
	if len(cfg.JWTSecret) < 64 {
		t.Fatalf("expected auto-generated 64-char hex secret, got len=%d", len(cfg.JWTSecret))
	}

	secretBefore := cfg.JWTSecret
	cfg.Port = 8080
	cfg.Host = "127.0.0.1"
	cfg.DataDir = filepath.Join(tmp, "custom-data")
	cfg.SoalDir = filepath.Join(tmp, "custom-soal")
	cfg.Theme = "dark"
	cfg.AutoStartServer = true

	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	reloaded, err := store.Load()
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if reloaded.Port != 8080 || reloaded.Host != "127.0.0.1" || reloaded.Theme != "dark" || !reloaded.AutoStartServer {
		t.Fatalf("reloaded mismatch: %+v", reloaded)
	}
	if reloaded.JWTSecret != secretBefore {
		t.Fatalf("JWTSecret changed unexpectedly across save/load")
	}
}
