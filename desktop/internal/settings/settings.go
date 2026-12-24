package settings

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
)

// DesktopConfig stores persisted proctor panel settings on disk.
type DesktopConfig struct {
	Host            string `json:"host"`
	Port            int    `json:"port"`
	DataDir         string `json:"dataDir"`
	SoalDir         string `json:"soalDir"`
	AutoStartServer bool   `json:"autoStartServer"`
	Theme           string `json:"theme"`         // "light", "dark", "system"
	BackupCopyDir   string `json:"backupCopyDir"` // second place for automatic backups, empty when unused
	JWTSecret       string `json:"jwtSecret"`
}

// PublicConfig is the frontend-safe subset of DesktopConfig (never exposes JWTSecret).
type PublicConfig struct {
	Host            string `json:"host"`
	Port            int    `json:"port"`
	DataDir         string `json:"dataDir"`
	SoalDir         string `json:"soalDir"`
	AutoStartServer bool   `json:"autoStartServer"`
	Theme           string `json:"theme"`
	BackupCopyDir   string `json:"backupCopyDir"`
	ConfigPath      string `json:"configPath"`
}

// Store manages reading and atomically persisting DesktopConfig.
type Store struct {
	path string
}

// NewStore opens a Store at a specific file path (useful in tests and portable installs).
func NewStore(path string) *Store {
	return &Store{path: path}
}

// DefaultConfigPath returns the standard OS-specific config file path (or portable sibling file).
func DefaultConfigPath() (string, error) {
	if exe, err := os.Executable(); err == nil {
		portable := filepath.Join(filepath.Dir(exe), "aether-desktop.json")
		if _, statErr := os.Stat(portable); statErr == nil {
			return portable, nil
		}
	}
	baseDir, err := os.UserConfigDir()
	if err != nil {
		return filepath.Join(".", "aether-desktop.json"), nil
	}
	return filepath.Join(baseDir, "AetherCBT", "desktop-config.json"), nil
}

// DefaultDataDir chooses the most helpful initial data directory:
// if running from a repository/folder that already contains data/cbt_aether.db, reuse it;
// otherwise place data in the user's application config directory.
func DefaultDataDir() string {
	for _, candidate := range []string{"./data", "../data"} {
		if _, err := os.Stat(filepath.Join(candidate, "cbt_aether.db")); err == nil {
			if abs, absErr := filepath.Abs(candidate); absErr == nil {
				return abs
			}
			return candidate
		}
	}
	if cfgDir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(cfgDir, "AetherCBT", "data")
	}
	if abs, err := filepath.Abs("./data"); err == nil {
		return abs
	}
	return "data"
}

// ValidatePort ensures port is either 80, 443, or an unprivileged TCP port 1024..65535.
func ValidatePort(port int) error {
	if port == 80 || port == 443 {
		return nil
	}
	if port < 1024 || port > 65535 {
		return errors.New("port harus bernilai 80, 443, atau di antara 1024 hingga 65535")
	}
	return nil
}

// ValidateHost ensures host is empty (all interfaces), "0.0.0.0", "localhost", or a valid IPv4 address.
func ValidateHost(host string) error {
	trimmed := strings.TrimSpace(host)
	if trimmed == "" || trimmed == "0.0.0.0" || trimmed == "localhost" {
		return nil
	}
	addr, err := netip.ParseAddr(trimmed)
	if err != nil || !addr.Is4() {
		return fmt.Errorf("alamat host %q tidak valid (gunakan kosong/0.0.0.0 atau alamat IPv4 valid)", host)
	}
	return nil
}

// ValidateTheme checks that theme is one of "light", "dark", or "system".
func ValidateTheme(theme string) error {
	switch theme {
	case "light", "dark", "system":
		return nil
	default:
		return fmt.Errorf("tema %q tidak dikenal", theme)
	}
}

// Validate validates all fields of DesktopConfig.
func (c DesktopConfig) Validate() error {
	if err := ValidateHost(c.Host); err != nil {
		return err
	}
	if err := ValidatePort(c.Port); err != nil {
		return err
	}
	if strings.TrimSpace(c.DataDir) == "" {
		return errors.New("folder data wajib diisi")
	}
	if strings.TrimSpace(c.SoalDir) == "" {
		return errors.New("folder paket soal wajib diisi")
	}
	if err := ValidateTheme(c.Theme); err != nil {
		return err
	}
	return nil
}

// ToPublic strips secrets for IPC responses.
func (c DesktopConfig) ToPublic(configPath string) PublicConfig {
	return PublicConfig{
		Host:            c.Host,
		Port:            c.Port,
		DataDir:         c.DataDir,
		SoalDir:         c.SoalDir,
		AutoStartServer: c.AutoStartServer,
		Theme:           c.Theme,
		BackupCopyDir:   c.BackupCopyDir,
		ConfigPath:      configPath,
	}
}

// Path returns the underlying config file path.
func (s *Store) Path() string {
	return s.path
}

// Load reads DesktopConfig from disk, applying safe defaults and generating a strong
// persistent JWT secret on first run.
func (s *Store) Load() (DesktopConfig, error) {
	defaultData := DefaultDataDir()
	cfg := DesktopConfig{
		Host:            "",
		Port:            3000,
		DataDir:         defaultData,
		SoalDir:         filepath.Join(defaultData, "soal"),
		AutoStartServer: false,
		Theme:           "system",
	}

	raw, err := os.ReadFile(s.path)
	if err != nil {
		if !os.IsNotExist(err) {
			return cfg, fmt.Errorf("read desktop config: %w", err)
		}
		secret, genErr := generateSecretHex(32)
		if genErr != nil {
			return cfg, fmt.Errorf("generate jwt secret: %w", genErr)
		}
		cfg.JWTSecret = secret
		if saveErr := s.Save(cfg); saveErr != nil {
			return cfg, saveErr
		}
		return cfg, nil
	}

	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("parse desktop config: %w", err)
	}

	changed := false
	if cfg.Port == 0 {
		cfg.Port = 3000
		changed = true
	}
	if strings.TrimSpace(cfg.DataDir) == "" {
		cfg.DataDir = defaultData
		changed = true
	}
	if strings.TrimSpace(cfg.SoalDir) == "" {
		cfg.SoalDir = filepath.Join(cfg.DataDir, "soal")
		changed = true
	}
	if ValidateTheme(cfg.Theme) != nil {
		cfg.Theme = "system"
		changed = true
	}
	if len(strings.TrimSpace(cfg.JWTSecret)) < 32 {
		secret, genErr := generateSecretHex(32)
		if genErr != nil {
			return cfg, fmt.Errorf("generate jwt secret: %w", genErr)
		}
		cfg.JWTSecret = secret
		changed = true
	}

	if changed {
		_ = s.Save(cfg)
	}
	return cfg, nil
}

// Save validates and atomically writes DesktopConfig with restrictive 0600 permissions.
func (s *Store) Save(cfg DesktopConfig) error {
	cfg.Host = strings.TrimSpace(cfg.Host)
	cfg.DataDir = filepath.Clean(strings.TrimSpace(cfg.DataDir))
	cfg.SoalDir = filepath.Clean(strings.TrimSpace(cfg.SoalDir))
	if cfg.Theme == "" {
		cfg.Theme = "system"
	}
	if err := cfg.Validate(); err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}

	encoded, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("encode desktop config: %w", err)
	}

	tmpPath := s.path + ".tmp"
	if err := os.WriteFile(tmpPath, encoded, 0o600); err != nil {
		return fmt.Errorf("write temporary config: %w", err)
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("commit config: %w", err)
	}
	return nil
}

func generateSecretHex(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
