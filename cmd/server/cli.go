package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/migratepasswords"
	"github.com/saroel01/aether-cbt/internal/ops"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// AppVersion can be overridden at link time with:
//
//	-ldflags="-X main.AppVersion=2.0.0"
var AppVersion = "2.0.0-dev"

// loadDotEnv loads .env from the current working directory (or beside the executable)
// without overriding existing environment variables. Handles both LF and CRLF.
func loadDotEnv() {
	candidates := []string{".env"}
	if exePath, err := os.Executable(); err == nil {
		exeEnv := filepath.Join(filepath.Dir(exePath), ".env")
		if exeEnv != ".env" {
			candidates = append(candidates, exeEnv)
		}
	}
	for _, path := range candidates {
		envBytes, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		lines := strings.Split(string(envBytes), "\n")
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.SplitN(line, "=", 2)
			if len(parts) == 2 {
				key := strings.TrimSpace(parts[0])
				val := strings.TrimSpace(parts[1])
				val = strings.Trim(val, `"'`)
				if os.Getenv(key) == "" {
					_ = os.Setenv(key, val)
				}
			}
		}
		return
	}
}

func defaultDBPath() string {
	if v := strings.TrimSpace(os.Getenv("DATABASE_URL")); v != "" {
		return v
	}
	if v := strings.TrimSpace(os.Getenv("DATA_DIR")); v != "" {
		return filepath.Join(v, "cbt_aether.db")
	}
	return "data/cbt_aether.db"
}

// dispatchCLI executes subcommands (backup, restore, create-admin, migrate-passwords,
// doctor, version, help). It returns (shouldServe, exitCode): when shouldServe is true,
// main proceeds to launch the HTTP server with any serve flags already applied to env.
func dispatchCLI(args []string) (bool, int) {
	if len(args) == 0 {
		return true, 0
	}

	cmd := args[0]
	rest := args[1:]

	// If flags are passed directly (e.g. `aether-cbt --port 8080`), treat as `serve`.
	if strings.HasPrefix(cmd, "-") && cmd != "-h" && cmd != "--help" && cmd != "-v" && cmd != "--version" {
		rest = args
		cmd = "serve"
	}

	switch cmd {
	case "serve":
		return handleServeFlags(rest)
	case "backup-instance":
		return false, runInstanceBackupCLI(rest)
	case "restore-instance":
		return false, runInstanceRestoreCLI(rest)
	case "backup":
		return false, runBackupCLI(rest)
	case "restore":
		return false, runRestoreCLI(rest)
	case "create-admin":
		return false, runCreateAdminCLI(rest)
	case "migrate-passwords":
		return false, runMigratePasswordsCLI(rest)
	case "doctor":
		return false, runDoctorCLI(rest)
	case "version", "-v", "--version":
		fmt.Printf("Aether CBT %s (%s/%s)\n", AppVersion, runtime.GOOS, runtime.GOARCH)
		return false, 0
	case "help", "-h", "--help":
		printCLIUsage()
		return false, 0
	default:
		fmt.Fprintf(os.Stderr, "Perintah tidak dikenal: %q\n\n", cmd)
		printCLIUsage()
		return false, 2
	}
}

func handleServeFlags(args []string) (bool, int) {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	dataDir := fs.String("data-dir", "", "Base data directory for database, queue, and soal packages")
	host := fs.String("host", "", "Bind host/IP address (default: all interfaces)")
	port := fs.String("port", "", "HTTP listen port (default: 3000)")
	if err := fs.Parse(args); err != nil {
		return false, 2
	}
	if strings.TrimSpace(*dataDir) != "" {
		_ = os.Setenv("DATA_DIR", strings.TrimSpace(*dataDir))
	}
	if strings.TrimSpace(*host) != "" {
		_ = os.Setenv("HOST", strings.TrimSpace(*host))
	}
	if strings.TrimSpace(*port) != "" {
		_ = os.Setenv("PORT", strings.TrimSpace(*port))
	}
	return true, 0
}

func runBackupCLI(args []string) int {
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	dbPath := fs.String("db", defaultDBPath(), "Path to source SQLite database")
	output := fs.String("output", "", "Destination backup file path (default: <db-dir>/backups/cbt_aether_<timestamp>.db)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	res, err := ops.BackupDatabase(*dbPath, *output)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Backup gagal: %v\n", err)
		return 1
	}
	fmt.Printf("Backup selesai & terverifikasi: %s (%d bytes)\n", res.BackupPath, res.SizeBytes)
	return 0
}

func runRestoreCLI(args []string) int {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	from := fs.String("from", "", "Path to verified backup .db file (wajib)")
	dbPath := fs.String("db", defaultDBPath(), "Target SQLite database path")
	yes := fs.Bool("yes", false, "Confirm overwriting the target database (pastikan server berhenti)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*from) == "" {
		fmt.Fprintln(os.Stderr, "Error: flag --from wajib diisi (contoh: aether-cbt restore --from data/backups/file.db --yes)")
		return 2
	}
	if !*yes {
		fmt.Fprintln(os.Stderr, "Konfirmasi dibutuhkan: hentikan server Aether CBT terlebih dahulu lalu jalankan ulang dengan flag --yes.")
		return 2
	}
	res, err := ops.RestoreDatabase(*from, *dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Restore gagal: %v\n", err)
		return 1
	}
	if res.SafetyBackup != "" {
		fmt.Printf("Backup keamanan pra-restore tersimpan di: %s\n", res.SafetyBackup)
	}
	fmt.Printf("Restore berhasil & terverifikasi: %s -> %s\n", res.RestoredFrom, res.TargetPath)
	return 0
}

func runCreateAdminCLI(args []string) int {
	fs := flag.NewFlagSet("create-admin", flag.ContinueOnError)
	dbPath := fs.String("db", defaultDBPath(), "Path to SQLite database")
	username := fs.String("username", "admin", "Admin username")
	password := fs.String("password", "", "Admin password (min 8 karakter)")
	fullName := fs.String("name", "Administrator Sekolah", "Admin full name")
	role := fs.String("role", "admin", "Role (admin atau superadmin)")
	tenantID := fs.Int("tenant", 1, "Tenant ID")
	force := fs.Bool("force", false, "Update password jika username sudah ada")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if len(strings.TrimSpace(*password)) < 8 {
		fmt.Fprintln(os.Stderr, "Error: --password wajib diisi minimal 8 karakter.")
		return 2
	}
	if *role != "admin" && *role != "superadmin" {
		fmt.Fprintln(os.Stderr, "Error: --role harus 'admin' atau 'superadmin'.")
		return 2
	}

	if err := db.Connect(*dbPath, db.DefaultPoolConfig()); err != nil {
		fmt.Fprintf(os.Stderr, "Gagal membuka database: %v\n", err)
		return 1
	}
	defer db.Close()

	if err := db.RunMigrations(db.DB, os.Getenv("MIGRATIONS_DIR")); err != nil {
		fmt.Fprintf(os.Stderr, "Gagal menjalankan migrasi: %v\n", err)
		return 1
	}

	hash, err := utils.HashPassword(*password)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Gagal hashing password: %v\n", err)
		return 1
	}

	var existingID int
	err = db.DB.QueryRow(`SELECT id FROM users WHERE tenant_id = ? AND username = ? AND deleted_at IS NULL`, *tenantID, *username).Scan(&existingID)
	if err == nil {
		if !*force {
			fmt.Fprintf(os.Stderr, "User %q sudah ada di tenant %d. Gunakan --force untuk mereset password.\n", *username, *tenantID)
			return 1
		}
		if _, err := db.DB.Exec(`UPDATE users SET password_hash = ?, role = ?, full_name = ?, is_active = TRUE, token_version = token_version + 1, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, hash, *role, *fullName, existingID); err != nil {
			fmt.Fprintf(os.Stderr, "Gagal memperbarui akun: %v\n", err)
			return 1
		}
		fmt.Printf("Password akun %q (%s, tenant %d) berhasil diperbarui.\n", *username, *role, *tenantID)
		return 0
	}

	if _, err := db.DB.Exec(`INSERT INTO users (tenant_id, username, password_hash, role, full_name, is_active) VALUES (?, ?, ?, ?, ?, TRUE)`, *tenantID, *username, hash, *role, *fullName); err != nil {
		fmt.Fprintf(os.Stderr, "Gagal membuat akun admin: %v\n", err)
		return 1
	}
	fmt.Printf("Akun %q (%s, tenant %d) berhasil dibuat.\n", *username, *role, *tenantID)
	return 0
}

func runMigratePasswordsCLI(args []string) int {
	fs := flag.NewFlagSet("migrate-passwords", flag.ContinueOnError)
	dbPath := fs.String("db", defaultDBPath(), "Path to SQLite database")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := db.Connect(*dbPath, db.DefaultPoolConfig()); err != nil {
		fmt.Fprintf(os.Stderr, "Gagal membuka database: %v\n", err)
		return 1
	}
	defer db.Close()

	if err := db.RunMigrations(db.DB, os.Getenv("MIGRATIONS_DIR")); err != nil {
		fmt.Fprintf(os.Stderr, "Gagal menjalankan migrasi: %v\n", err)
		return 1
	}

	stats, err := migratepasswords.Migrate(db.DB)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Migrasi password gagal: %v\n", err)
		return 1
	}
	fmt.Printf("Migrasi password selesai: %d di-hash, %d sudah bcrypt, %d kosong.\n",
		stats.Hashed, stats.Skipped, stats.Empty)
	return 0
}

func runDoctorCLI(args []string) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	dataDir := fs.String("data-dir", strings.TrimSpace(os.Getenv("DATA_DIR")), "Base data directory")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	dbPath := defaultDBPath()
	queueDir := getEnvString("QUEUE_DIR", "data/queue")
	soalDir := getEnvString("SOAL_DIR", "data/soal")
	if *dataDir != "" {
		if strings.TrimSpace(os.Getenv("DATABASE_URL")) == "" {
			dbPath = filepath.Join(*dataDir, "cbt_aether.db")
		}
		if strings.TrimSpace(os.Getenv("QUEUE_DIR")) == "" {
			queueDir = filepath.Join(*dataDir, "queue")
		}
		if strings.TrimSpace(os.Getenv("SOAL_DIR")) == "" {
			soalDir = filepath.Join(*dataDir, "soal")
		}
	}

	checks := ops.RunDoctor(dbPath, queueDir, soalDir)
	failed := false
	fmt.Printf("Aether CBT Doctor (%s)\n", AppVersion)
	for _, ch := range checks {
		mark := "OK"
		if !ch.OK {
			mark = "FAIL"
			failed = true
		}
		fmt.Printf("  [%s] %-24s %s\n", mark, ch.Name+":", ch.Detail)
	}
	if failed {
		return 1
	}
	return 0
}

func printCLIUsage() {
	fmt.Printf(`Aether CBT %s - Platform Ujian Sekolah Lintas Sistem Operasi

Penggunaan:
  aether-cbt [perintah] [opsi]

Perintah:
  serve               Menjalankan server web & API (default jika tanpa perintah)
                      Opsi: --data-dir PATH, --host ADDR, --port PORT
  backup              Membuat salinan backup SQLite atomik dan terverifikasi
                      Opsi: --db PATH, --output FILE
  backup-instance     Cadangkan SQLite, antrean, dan paket sekaligus (server berhenti)
                      Opsi wajib: --offline --data-dir PATH --output FILE.tar.gz
  restore-instance    Pulihkan ke folder baru tanpa menimpa data lama
                      Opsi wajib: --from FILE.tar.gz --data-dir NEW_PATH
  restore             Memulihkan database dari file backup terverifikasi
                      Opsi: --from FILE, --db PATH, --yes
  create-admin        Membuat atau mereset akun admin / superadmin
                      Opsi: --username NAME, --password PASS, --role admin|superadmin, --force
  migrate-passwords   Migrasi hash bcrypt idempoten untuk password peserta lama
  doctor              Memeriksa kesehatan database, izin folder, dan alamat IP LAN
  version             Menampilkan versi dan platform biner
  help                Menampilkan panduan ini
`, AppVersion)
}
