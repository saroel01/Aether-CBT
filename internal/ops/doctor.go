package ops

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	diskWarnBytes = 500 << 20 // 500 MiB
	diskFailBytes = 100 << 20 // 100 MiB
)

// DoctorCheck represents one environment diagnostic check.
type DoctorCheck struct {
	Name     string `json:"name"`
	OK       bool   `json:"ok"`
	Severity string `json:"severity"` // "ok", "warn", "error"
	Detail   string `json:"detail"`
}

// RunDoctor checks cross-OS runtime health: OS/arch, disk free space, writable data
// directories, SQLite integrity, first admin account status, and active LAN IPv4 addresses.
func RunDoctor(dbPath, queueDir, soalDir string) []DoctorCheck {
	checks := []DoctorCheck{
		{
			Name:     "Platform",
			OK:       true,
			Severity: "ok",
			Detail:   fmt.Sprintf("%s/%s (Go %s)", runtime.GOOS, runtime.GOARCH, runtime.Version()),
		},
	}

	if freeBytes, totalBytes, err := DiskSpace(filepath.Dir(dbPath)); err == nil && totalBytes > 0 {
		detail := fmt.Sprintf("Tersisa %s dari %s", formatBytes(freeBytes), formatBytes(totalBytes))
		switch {
		case freeBytes < diskFailBytes:
			checks = append(checks, DoctorCheck{
				Name:     "Ruang disk",
				OK:       false,
				Severity: "error",
				Detail:   detail + " (sangat rendah, minimal 100 MB)",
			})
		case freeBytes < diskWarnBytes:
			checks = append(checks, DoctorCheck{
				Name:     "Ruang disk",
				OK:       true,
				Severity: "warn",
				Detail:   detail + " (disarankan minimal 500 MB bebas)",
			})
		default:
			checks = append(checks, DoctorCheck{
				Name:     "Ruang disk",
				OK:       true,
				Severity: "ok",
				Detail:   detail,
			})
		}
	}

	for _, dir := range []struct {
		label string
		path  string
	}{
		{"Direktori basis data", filepath.Dir(dbPath)},
		{"Direktori antrean", queueDir},
		{"Direktori paket soal", soalDir},
	} {
		if err := checkDirWritable(dir.path); err != nil {
			checks = append(checks, DoctorCheck{
				Name:     dir.label,
				OK:       false,
				Severity: "error",
				Detail:   err.Error(),
			})
		} else {
			abs, _ := filepath.Abs(dir.path)
			checks = append(checks, DoctorCheck{
				Name:     dir.label,
				OK:       true,
				Severity: "ok",
				Detail:   abs,
			})
		}
	}

	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		checks = append(checks, DoctorCheck{
			Name:     "Basis data SQLite",
			OK:       true,
			Severity: "warn",
			Detail:   fmt.Sprintf("belum dibuat (%s) - akan dibuat otomatis saat server dijalankan", dbPath),
		})
	} else if err != nil {
		checks = append(checks, DoctorCheck{
			Name:     "Basis data SQLite",
			OK:       false,
			Severity: "error",
			Detail:   err.Error(),
		})
	} else if err := VerifySQLiteFile(dbPath); err != nil {
		checks = append(checks, DoctorCheck{
			Name:     "Basis data SQLite",
			OK:       false,
			Severity: "error",
			Detail:   err.Error(),
		})
	} else {
		checks = append(checks, DoctorCheck{
			Name:     "Basis data SQLite",
			OK:       true,
			Severity: "ok",
			Detail:   fmt.Sprintf("OK (WAL + FK + pemeriksaan integritas lulus: %s)", dbPath),
		})
	}

	adminStatus, adminErr := CheckAdminStatus(dbPath)
	switch {
	case adminErr != nil:
		checks = append(checks, DoctorCheck{
			Name:     "Akun admin",
			OK:       false,
			Severity: "error",
			Detail:   adminErr.Error(),
		})
	case adminStatus.HasAdmin:
		checks = append(checks, DoctorCheck{
			Name:     "Akun admin",
			OK:       true,
			Severity: "ok",
			Detail:   fmt.Sprintf("%d akun aktif (%s)", adminStatus.AdminCount, strings.Join(adminStatus.Usernames, ", ")),
		})
	default:
		checks = append(checks, DoctorCheck{
			Name:     "Akun admin",
			OK:       true,
			Severity: "warn",
			Detail:   "Belum ada akun admin. Buat akun admin pertama di panel Pemeliharaan.",
		})
	}

	ips := LANIPv4Addresses()
	if len(ips) == 0 {
		checks = append(checks, DoctorCheck{
			Name:     "LAN IPv4",
			OK:       true,
			Severity: "warn",
			Detail:   "tidak ada interface LAN aktif (hanya localhost)",
		})
	} else {
		checks = append(checks, DoctorCheck{
			Name:     "LAN IPv4",
			OK:       true,
			Severity: "ok",
			Detail:   strings.Join(ips, ", "),
		})
	}

	return checks
}

func checkDirWritable(dir string) error {
	if dir == "" || dir == "." {
		dir = "."
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("gagal membuat direktori %s: %w", dir, err)
	}
	probe := filepath.Join(dir, ".aether_write_probe")
	if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
		return fmt.Errorf("direktori %s tidak dapat ditulisi: %w", dir, err)
	}
	_ = os.Remove(probe)
	return nil
}

func formatBytes(b uint64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case b >= gb:
		return fmt.Sprintf("%.1f GB", float64(b)/float64(gb))
	case b >= mb:
		return fmt.Sprintf("%.1f MB", float64(b)/float64(mb))
	case b >= kb:
		return fmt.Sprintf("%.1f KB", float64(b)/float64(kb))
	default:
		return fmt.Sprintf("%d B", b)
	}
}
