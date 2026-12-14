package handlers

import (
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/api/middleware"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// Serialize staffing changes with in-flight delegated operations in this process.
// Database transactions also acquire the SQLite write lock before checking overlaps.
var staffLock sync.RWMutex

func RegisterStaffingRoutes(api fiber.Router, admin fiber.Handler) {
	api.Get("/admin/teachers", admin, ListTeachers)
	api.Post("/admin/teachers", admin, SaveTeacher)
	api.Put("/admin/teachers/:id", admin, SaveTeacher)
	api.Get("/admin/staffing", admin, AdminStaffing)
	api.Put("/admin/staffing", admin, SaveStaffing)
	api.Get("/teacher/schedule", middleware.RequireRoles("teacher"), MySchedule)
}

func staffError(c *fiber.Ctx) error {
	return utils.ErrorResponse(c, 500, "Jadwal dan data guru belum bisa diproses. Silakan coba lagi.")
}

func TeacherLogin(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	var req LoginRequest
	if err := c.BodyParser(&req); err != nil {
		return utils.ErrorResponse(c, 400, "Masukkan nama pengguna dan kata sandi.")
	}
	tenant := c.Locals("tenant_id").(int)
	var id, version int
	var name, user, hash string
	err := db.DB.QueryRow(`SELECT a.id,a.name,a.username,a.password_hash,a.token_version
 FROM teacher_account a JOIN tenants t ON t.id=a.tenant_id AND t.is_active=1 AND t.deleted_at IS NULL
 WHERE a.tenant_id=? AND a.username=? AND a.active=1 AND a.deleted_at IS NULL`, tenant, strings.TrimSpace(req.Username)).Scan(&id, &name, &user, &hash, &version)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return staffError(c)
	}
	if err != nil || !utils.CheckPasswordHash(req.Password, hash) {
		return utils.ErrorResponse(c, 401, "Akun guru atau kata sandi tidak sesuai.")
	}
	token, err := utils.GenerateTokenWithVersion(id, tenant, "teacher", version)
	if err != nil {
		return staffError(c)
	}
	return utils.SuccessResponse(c, fiber.Map{"token": token, "user": fiber.Map{"id": id, "role": "teacher", "tenant_id": tenant, "username": user, "full_name": name}}, "Berhasil masuk.")
}

type teacherAccount struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Active   bool   `json:"active"`
	Version  int    `json:"version"`
}

func ListTeachers(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	rows, err := db.DB.Query("SELECT id,username,name,active,token_version FROM teacher_account WHERE tenant_id=? AND deleted_at IS NULL ORDER BY name COLLATE NOCASE,username", c.Locals("tenant_id"))
	if err != nil {
		return staffError(c)
	}
	defer rows.Close()
	ts := []teacherAccount{}
	for rows.Next() {
		var t teacherAccount
		if rows.Scan(&t.ID, &t.Username, &t.Name, &t.Active, &t.Version) != nil {
			return staffError(c)
		}
		ts = append(ts, t)
	}
	if rows.Err() != nil {
		return staffError(c)
	}
	return utils.SuccessResponse(c, ts, "OK")
}

var teacherLoginPattern = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9@._+-]{1,79}$")

func SaveTeacher(c *fiber.Ctx) error {
	var in struct {
		Name     string `json:"name"`
		Username string `json:"username"`
		Password string `json:"password"`
		Active   *bool  `json:"active"`
		Version  int    `json:"version"`
	}
	if c.BodyParser(&in) != nil {
		return utils.ErrorResponse(c, 400, "Data guru tidak lengkap.")
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Username = strings.TrimSpace(in.Username)
	if !teacherLoginPattern.MatchString(in.Username) || in.Name == "" || utf8.RuneCountInString(in.Name) > 120 || strings.IndexFunc(in.Name, unicode.IsControl) >= 0 {
		return utils.ErrorResponse(c, 400, "Periksa nama guru dan nama pengguna (2–80 karakter tanpa spasi).")
	}
	creating := c.Method() == "POST"
	var hash string
	if creating || in.Password != "" {
		if utf8.RuneCountInString(strings.TrimSpace(in.Password)) < 8 || len(in.Password) > 72 {
			return utils.ErrorResponse(c, 400, "Gunakan kata sandi minimal 8 karakter dan maksimal 72 bita.")
		}
		h, err := utils.HashPassword(in.Password)
		if err != nil {
			return staffError(c)
		}
		hash = h
	}
	active := in.Active == nil || *in.Active
	tenant := c.Locals("tenant_id").(int)
	staffLock.Lock()
	defer staffLock.Unlock()
	var res sql.Result
	var err error
	id, _ := c.ParamsInt("id")
	if creating {
		res, err = db.DB.Exec(`INSERT INTO teacher_account(tenant_id,name,username,password_hash,active)
  SELECT id,?,?,?,? FROM tenants WHERE id=? AND is_active=1 AND deleted_at IS NULL`, in.Name, in.Username, hash, active, tenant)
	} else {
		if id <= 0 || in.Active == nil {
			return utils.ErrorResponse(c, 400, "Pilih guru dan status akunnya.")
		}
		res, err = db.DB.Exec(`UPDATE teacher_account SET name=?, username=?, active=?,
 password_hash=COALESCE(NULLIF(?,''),password_hash),updated_at=CURRENT_TIMESTAMP,token_version=token_version+1
 WHERE id=? AND tenant_id=? AND token_version=? AND deleted_at IS NULL`, in.Name, in.Username, active, hash, id, tenant, in.Version)
	}
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint") {
			return utils.ErrorResponse(c, 409, "Nama pengguna sudah terdaftar.")
		}
		return staffError(c)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return utils.ErrorResponse(c, 409, "Data akun berubah. Muat ulang daftar guru.")
	}
	if creating {
		key, _ := res.LastInsertId()
		id = int(key)
	}
	return utils.SuccessResponse(c, fiber.Map{"id": id}, "Akun guru tersimpan.")
}
