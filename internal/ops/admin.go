package ops

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/saroel01/aether-cbt/internal/config"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// AdminStatus summarizes admin/superadmin account availability in the database.
type AdminStatus struct {
	DatabaseExists bool     `json:"databaseExists"`
	HasAdmin       bool     `json:"hasAdmin"`
	AdminCount     int      `json:"adminCount"`
	Usernames      []string `json:"usernames"`
}

// AdminAccountInput carries fields for creating or resetting an admin account. With an empty
// Role a new account becomes an admin, and an existing admin or superadmin keeps its role.
type AdminAccountInput struct {
	Username string `json:"username"`
	Password string `json:"password"`
	FullName string `json:"fullName"`
	Role     string `json:"role"`
	TenantID int    `json:"tenantId"`
	Force    bool   `json:"force"`
}

// AdminAccountResult describes the outcome of UpsertAdminAccount.
type AdminAccountResult struct {
	Username string `json:"username"`
	Role     string `json:"role"`
	Updated  bool   `json:"updated"`
}

// ValidateAdminPassword rejects short or known-weak admin passwords.
func ValidateAdminPassword(password string) error {
	trimmed := strings.TrimSpace(password)
	if len(trimmed) < 8 {
		return errors.New("kata sandi admin minimal 8 karakter")
	}
	lower := strings.ToLower(trimmed)
	if _, bad := config.InsecureJWTSecrets[lower]; bad {
		return errors.New("kata sandi terlalu lemah atau merupakan sandi default")
	}
	switch lower {
	case "adminadmin", "password123", "administrator", "123456789", "qwertyui", "admin2026":
		return errors.New("kata sandi terlalu umum; pilih kombinasi huruf dan angka yang lebih kuat")
	}
	return nil
}

// CheckAdminStatus inspects active admin/superadmin accounts in dbPath.
func CheckAdminStatus(dbPath string) (*AdminStatus, error) {
	status := &AdminStatus{
		Usernames: []string{},
	}
	if strings.TrimSpace(dbPath) == "" {
		return status, errors.New("database path is required")
	}
	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		return status, nil
	} else if err != nil {
		return status, fmt.Errorf("stat database %q: %w", dbPath, err)
	}
	status.DatabaseExists = true

	conn, err := sql.Open("sqlite", db.DSN(dbPath))
	if err != nil {
		return status, fmt.Errorf("open database: %w", err)
	}
	defer conn.Close()

	rows, err := conn.Query(`
		SELECT username
		FROM users
		WHERE role IN ('admin', 'superadmin')
		  AND is_active = 1
		  AND deleted_at IS NULL
		ORDER BY username ASC
	`)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no such table") {
			return status, nil
		}
		return status, fmt.Errorf("query admin users: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var username string
		if scanErr := rows.Scan(&username); scanErr != nil {
			return status, fmt.Errorf("scan admin username: %w", scanErr)
		}
		status.Usernames = append(status.Usernames, username)
	}
	if err := rows.Err(); err != nil {
		return status, fmt.Errorf("iterate admin rows: %w", err)
	}

	status.AdminCount = len(status.Usernames)
	status.HasAdmin = status.AdminCount > 0
	return status, nil
}

// UpsertAdminAccount creates a new admin/superadmin account or resets its password when Force is true.
func UpsertAdminAccount(dbPath string, input AdminAccountInput) (*AdminAccountResult, error) {
	username := strings.TrimSpace(input.Username)
	if username == "" {
		return nil, errors.New("username admin wajib diisi")
	}
	if len(username) < 3 || len(username) > 64 {
		return nil, errors.New("panjang username harus 3 hingga 64 karakter")
	}
	if strings.ContainsAny(username, " \t\r\n") {
		return nil, errors.New("username tidak boleh mengandung spasi")
	}

	role := strings.TrimSpace(strings.ToLower(input.Role))
	keepRole := role == ""
	if keepRole {
		role = "admin"
	}
	if role != "admin" && role != "superadmin" {
		return nil, errors.New("peran harus 'admin' atau 'superadmin'")
	}

	fullName := strings.TrimSpace(input.FullName)
	if fullName == "" {
		fullName = "Administrator Sekolah"
	}

	tenantID := input.TenantID
	if tenantID <= 0 {
		tenantID = 1
	}

	if err := ValidateAdminPassword(input.Password); err != nil {
		return nil, err
	}

	hash, err := utils.HashPassword(input.Password)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	if strings.TrimSpace(dbPath) == "" {
		return nil, errors.New("database path is required")
	}
	if dir := strings.TrimSpace(dbPath); dir != ":memory:" {
		if err := os.MkdirAll(filepathDirSafe(dbPath), 0o755); err != nil {
			return nil, fmt.Errorf("create database directory: %w", err)
		}
	}

	conn, err := sql.Open("sqlite", db.DSN(dbPath))
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	defer conn.Close()

	if err := db.RunMigrations(conn, ""); err != nil {
		return nil, fmt.Errorf("run migrations: %w", err)
	}

	var existingID int
	var existingRole string
	err = conn.QueryRow(
		`SELECT id, role FROM users WHERE tenant_id = ? AND username = ?`,
		tenantID,
		username,
	).Scan(&existingID, &existingRole)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("check existing user: %w", err)
	}

	if err == nil {
		if !input.Force {
			return nil, fmt.Errorf("akun %q sudah ada; centang opsi reset password untuk memperbarui kata sandi", username)
		}
		if keepRole && existingRole == "superadmin" {
			role = existingRole
		}
		_, execErr := conn.Exec(
			`UPDATE users
			 SET password_hash = ?, role = ?, full_name = ?, is_active = 1, deleted_at = NULL,
			     token_version = token_version + 1, updated_at = CURRENT_TIMESTAMP
			 WHERE id = ?`,
			hash,
			role,
			fullName,
			existingID,
		)
		if execErr != nil {
			return nil, fmt.Errorf("update admin account: %w", execErr)
		}
		return &AdminAccountResult{
			Username: username,
			Role:     role,
			Updated:  true,
		}, nil
	}

	_, execErr := conn.Exec(
		`INSERT INTO users (tenant_id, username, password_hash, role, full_name, is_active)
		 VALUES (?, ?, ?, ?, ?, 1)`,
		tenantID,
		username,
		hash,
		role,
		fullName,
	)
	if execErr != nil {
		return nil, fmt.Errorf("insert admin account: %w", execErr)
	}
	return &AdminAccountResult{
		Username: username,
		Role:     role,
		Updated:  false,
	}, nil
}

func filepathDirSafe(p string) string {
	idx := strings.LastIndexAny(p, `/\`)
	if idx <= 0 {
		return "."
	}
	return p[:idx]
}
