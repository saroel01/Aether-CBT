package handlers

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"image"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

func RegisterSchoolRoutes(protected fiber.Router, adminOnly fiber.Handler) {
	protected.Get("/school-timezone", readSchoolTimezone)
	const profile = "/admin/school-profile"
	const schedule = "/admin/supervisor-schedule"
	protected.Get(profile, adminOnly, schoolAccess, schoolSettings)
	protected.Put(profile, adminOnly, schoolAccess, schoolSettings)
	protected.Post(profile+"/:slot", adminOnly, schoolAccess, schoolSettings)
	protected.Delete(profile+"/:slot", adminOnly, schoolAccess, schoolSettings)
	protected.Get(schedule, adminOnly, schoolAccess, schoolSchedule)
	protected.Put(schedule+"/piket", adminOnly, schoolAccess, saveSchoolPiket)
	protected.Get(schedule+"/pdf", adminOnly, schoolAccess, schoolSchedule)
	protected.Post(schedule+"/pdf", adminOnly, schoolAccess, schoolSchedule)
}

// Scheduling staff and students reading their results only need the zone, never profile assets or officer records.
func readSchoolTimezone(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	role, _ := c.Locals("role").(string)
	tenant, _ := c.Locals("tenant_id").(int)
	if tenant < 1 || (role != "admin" && role != "superadmin" && role != "teacher" && role != "student") {
		return utils.ErrorResponse(c, 403, "Zona sekolah hanya tersedia bagi pengguna sekolah.")
	}
	var raw string
	err := db.DB.QueryRow("SELECT COALESCE(timezone,'') FROM school_profiles WHERE tenant_id=?", tenant).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return schoolFailure(c)
	}
	_, zone, _ := schoolLocation(raw)
	return utils.SuccessResponse(c, fiber.Map{"timezone": zone}, "")
}

func schoolAccess(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	c.Set("X-Content-Type-Options", "nosniff")
	role, _ := c.Locals("role").(string)
	tenant, _ := c.Locals("tenant_id").(int)
	user, _ := c.Locals("user_id").(int)
	if (role != "admin" && role != "superadmin") || tenant < 1 || user < 1 {
		return utils.ErrorResponse(c, 403, "Akses khusus administrator sekolah.")
	}
	return c.Next()
}

type schoolOfficer struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type schoolIdentity struct {
	Version       int    `json:"version"`
	Name          string `json:"name"`
	Address       string `json:"address"`
	Timezone      string `json:"timezone"`
	PrincipalID   int    `json:"principal_id"`
	PrincipalName string `json:"principal_name"`
	DeputyID      int    `json:"deputy_id"`
	DeputyName    string `json:"deputy_name"`
}

func normalizeSchoolTimezone(raw string) (string, bool) {
	tz := strings.TrimSpace(raw)
	switch tz {
	case "Asia/Jakarta", "Asia/Makassar", "Asia/Jayapura":
		return tz, true
	default:
		return "", false
	}
}

func schoolLocation(tz string) (*time.Location, string, string) {
	switch strings.TrimSpace(tz) {
	case "Asia/Makassar":
		loc, err := time.LoadLocation("Asia/Makassar")
		if err != nil {
			loc = time.FixedZone("WITA", 8*3600)
		}
		return loc, "Asia/Makassar", "WITA"
	case "Asia/Jayapura":
		loc, err := time.LoadLocation("Asia/Jayapura")
		if err != nil {
			loc = time.FixedZone("WIT", 9*3600)
		}
		return loc, "Asia/Jayapura", "WIT"
	default:
		loc, err := time.LoadLocation("Asia/Jakarta")
		if err != nil {
			loc = time.FixedZone("WIB", 7*3600)
		}
		return loc, "Asia/Jakarta", "WIB"
	}
}

// The four BLOBs have no standalone download routes. Signed images are
// available only in explicitly requested schedules, never in the JSON model.
type schoolProfile struct {
	schoolIdentity
	Assets                         map[string]bool `json:"assets"`
	Teachers                       []schoolOfficer `json:"teachers,omitempty"`
	Outdated                       bool            `json:"outdated"`
	Logo, Principal, Deputy, Stamp []byte          `json:"-"`
}

func (p schoolProfile) ready() bool {
	return p.Name != "" && !strings.EqualFold(p.Name, "Default School") && !p.Outdated && p.PrincipalName != "" && p.DeputyName != "" && len(p.Principal) > 0 && len(p.Deputy) > 0 && len(p.Stamp) > 0
}

func readSchool(tx *sql.Tx, tenant int, teachers bool) (schoolProfile, error) {
	var p schoolProfile
	err := tx.QueryRow(`SELECT t.name,coalesce(p.version,0),coalesce(p.address,''),coalesce(nullif(p.timezone,''),'Asia/Jakarta'),
 coalesce(p.principal_id,0),coalesce(p.principal_name,''),coalesce(p.deputy_id,0),coalesce(p.deputy_name,''),
 p.logo_png,p.principal_png,p.deputy_png,p.stamp_png,
 (p.principal_id IS NOT NULL AND (a.id IS NULL OR a.name<>p.principal_name)) OR
 (p.deputy_id IS NOT NULL AND (b.id IS NULL OR b.name<>p.deputy_name))
 FROM tenants t LEFT JOIN school_profiles p ON p.tenant_id=t.id
 LEFT JOIN teacher_account a ON a.tenant_id=t.id AND a.id=p.principal_id AND a.active=1 AND a.deleted_at IS NULL
 LEFT JOIN teacher_account b ON b.tenant_id=t.id AND b.id=p.deputy_id AND b.active=1 AND b.deleted_at IS NULL
 WHERE t.id=? AND t.deleted_at IS NULL AND t.is_active=1`, tenant).Scan(&p.Name, &p.Version, &p.Address, &p.Timezone, &p.PrincipalID, &p.PrincipalName, &p.DeputyID, &p.DeputyName, &p.Logo, &p.Principal, &p.Deputy, &p.Stamp, &p.Outdated)
	if err != nil {
		return p, err
	}
	if strings.EqualFold(strings.TrimSpace(p.Name), "Default School") {
		p.Name = ""
	}
	p.Assets = map[string]bool{"logo": len(p.Logo) > 0, "principal": len(p.Principal) > 0, "deputy": len(p.Deputy) > 0, "stamp": len(p.Stamp) > 0}
	if teachers {
		rows, err := tx.Query("SELECT id,name FROM teacher_account WHERE active=1 AND deleted_at IS NULL AND tenant_id=? ORDER BY name COLLATE NOCASE,id", tenant)
		if err != nil {
			return p, err
		}
		defer rows.Close()
		for rows.Next() {
			var o schoolOfficer
			if err = rows.Scan(&o.ID, &o.Name); err != nil {
				return p, err
			}
			p.Teachers = append(p.Teachers, o)
		}
		err = rows.Err()
		if err != nil {
			return p, err
		}
	}
	return p, nil
}

func schoolName(s string, max int) bool {
	return validDocumentText(s, max, false) && strings.IndexFunc(s, unicode.IsLetter) >= 0 && schoolPrintable(s)
}

func (p schoolProfile) matches(id int, name string) bool {
	if id == 0 {
		return name == "" || schoolName(name, 120)
	}
	for _, o := range p.Teachers {
		if o.ID == id {
			return o.Name == name && schoolName(name, 120)
		}
	}
	return false
}

const schoolLimit = 2 << 20

var errSchoolRaster = errors.New("Gunakan PNG atau JPEG hingga 2 MB, berukuran 16–2.048 piksel per sisi, dengan gambar yang terlihat.")

func schoolRaster(raw []byte) ([]byte, error) {
	if len(raw) > schoolLimit {
		return nil, errSchoolRaster
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "png" && format != "jpeg") || cfg.Width < 16 || cfg.Height < 16 || cfg.Width > 2048 || cfg.Height > 2048 {
		return nil, errSchoolRaster
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, errSchoolRaster
	}
	// Re-encoding to 8-bit PNG drops metadata, animation, foreign payloads
	// and colour profiles, and leaves one predictable image type for the PDF.
	img := image.NewNRGBA(src.Bounds())
	draw.Draw(img, img.Bounds(), src, image.Point{}, draw.Src)
	visible := 0
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i+3] > 32 && (img.Pix[i] < 235 || img.Pix[i+1] < 235 || img.Pix[i+2] < 235) {
			visible++
			if visible >= 16 {
				break
			}
		}
	}
	if visible < 16 {
		return nil, errSchoolRaster
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil || buf.Len() > schoolLimit {
		return nil, errSchoolRaster
	}
	return buf.Bytes(), nil
}

func schoolUpload(c *fiber.Ctx) ([]byte, error) {
	if len(c.Body()) > schoolLimit+16384 {
		return nil, errSchoolRaster
	}
	file, err := c.FormFile("file")
	if err != nil || file.Size > schoolLimit {
		return nil, errSchoolRaster
	}
	f, err := file.Open()
	if err != nil {
		return nil, errSchoolRaster
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, schoolLimit+1))
	if err != nil {
		return nil, errSchoolRaster
	}
	return schoolRaster(raw)
}

func schoolFailure(c *fiber.Ctx) error {
	return utils.ErrorResponse(c, 500, "Data sekolah tidak dapat diproses. Silakan coba lagi.")
}

func schoolChanged(c *fiber.Ctx) error {
	return utils.ErrorResponse(c, 409, "Data berubah. Muat ulang dan periksa kembali sebelum melanjutkan.")
}

func schoolSettings(c *fiber.Ctx) error {
	tenant := c.Locals("tenant_id").(int)
	var in schoolIdentity
	var version int
	var raw []byte
	var err error
	slot := c.Params("slot")
	switch c.Method() {
	case "PUT":
		// Detect an omitted property separately from an explicitly invalid
		// value. The older client did not send timezone at all.
		request := struct {
			schoolIdentity
			Timezone json.RawMessage `json:"timezone"`
		}{}
		request.Version = -1
		if len(c.Body()) > 8192 || c.BodyParser(&request) != nil || request.Version < 0 {
			return utils.ErrorResponse(c, 400, "Data profil belum lengkap.")
		}
		in = request.schoolIdentity
		version = in.Version
		in.Name = strings.TrimSpace(in.Name)
		in.Address = strings.TrimSpace(in.Address)
		in.PrincipalName = strings.TrimSpace(in.PrincipalName)
		in.DeputyName = strings.TrimSpace(in.DeputyName)
		if request.Timezone != nil {
			var supplied string
			err := json.Unmarshal(request.Timezone, &supplied)
			tz, ok := normalizeSchoolTimezone(supplied)
			if err != nil || !ok {
				return utils.ErrorResponse(c, 422, "Pilih zona waktu resmi sekolah (WIB, WITA, atau WIT).")
			}
			in.Timezone = tz
		}
		if !schoolName(in.Name, 140) || strings.EqualFold(in.Name, "Default School") || !validDocumentText(in.Address, 240, false) || !schoolPrintable(in.Address) {
			return utils.ErrorResponse(c, 422, "Periksa nama dan alamat sekolah.")
		}
	case "POST", "DELETE":
		switch slot {
		case "logo", "principal", "deputy", "stamp":
		default:
			return utils.ErrorResponse(c, 400, "Jenis gambar tidak dikenal.")
		}
		version, err = strconv.Atoi(c.Query("version"))
		if err != nil || version < 0 {
			return utils.ErrorResponse(c, 400, "Muat ulang profil sekolah.")
		}
		if c.Method() == "POST" {
			raw, err = schoolUpload(c)
			if err != nil {
				return utils.ErrorResponse(c, 422, errSchoolRaster.Error())
			}
		}
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return schoolFailure(c)
	}
	defer tx.Rollback()
	p, err := readSchool(tx, tenant, true)
	if err != nil {
		return schoolFailure(c)
	}
	if c.Method() == "GET" || c.Method() == "HEAD" {
		return utils.SuccessResponse(c, p, "")
	}
	if p.Version != version {
		return schoolChanged(c)
	}
	if c.Method() == "PUT" {
		if !p.matches(in.PrincipalID, in.PrincipalName) || !p.matches(in.DeputyID, in.DeputyName) || (in.PrincipalID != 0 && in.PrincipalID == in.DeputyID) || (in.PrincipalName != "" && strings.EqualFold(in.PrincipalName, in.DeputyName)) {
			return utils.ErrorResponse(c, 422, "Periksa nama kepala sekolah dan wakilnya. Pilih dua orang yang berbeda.")
		}
		if p.Name != in.Name {
			p.Principal = nil
			p.Deputy = nil
			p.Stamp = nil
			if _, err = tx.Exec("UPDATE tenants SET name=?,updated_at=CURRENT_TIMESTAMP WHERE id=?", in.Name, tenant); err != nil {
				return schoolFailure(c)
			}
		}
		if p.PrincipalID != in.PrincipalID || p.PrincipalName != in.PrincipalName {
			p.Principal = nil
		}
		if p.DeputyID != in.DeputyID || p.DeputyName != in.DeputyName {
			p.Deputy = nil
		}
		if in.Timezone == "" {
			in.Timezone = p.Timezone
		}
		p.schoolIdentity = in
	} else {
		if c.Method() == "POST" && (p.Name == "" || p.Outdated || (slot == "principal" && p.PrincipalName == "") || (slot == "deputy" && p.DeputyName == "")) {
			return utils.ErrorResponse(c, 422, "Simpan identitas sekolah dan nama penanda tangan terlebih dahulu.")
		}
		switch slot {
		case "logo":
			p.Logo = raw
		case "principal":
			p.Principal = raw
		case "deputy":
			p.Deputy = raw
		case "stamp":
			p.Stamp = raw
		}
	}
	result, err := tx.Exec(`INSERT INTO school_profiles(tenant_id,version,address,timezone,principal_id,principal_name,deputy_id,deputy_name,logo_png,principal_png,deputy_png,stamp_png)
 VALUES(?,?,?,?,nullif(?,0),?,nullif(?,0),?,?,?,?,?)
 ON CONFLICT(tenant_id) DO UPDATE SET version=excluded.version,address=excluded.address,timezone=excluded.timezone,principal_id=excluded.principal_id,
 principal_name=excluded.principal_name,deputy_id=excluded.deputy_id,deputy_name=excluded.deputy_name,logo_png=excluded.logo_png,
 principal_png=excluded.principal_png,deputy_png=excluded.deputy_png,stamp_png=excluded.stamp_png
 WHERE school_profiles.version=?`, tenant, version+1, p.Address, p.Timezone, p.PrincipalID, p.PrincipalName, p.DeputyID, p.DeputyName, p.Logo, p.Principal, p.Deputy, p.Stamp, version)
	if err != nil {
		return schoolFailure(c)
	}
	if changed, err := result.RowsAffected(); err != nil || changed != 1 {
		return schoolChanged(c)
	}
	p, err = readSchool(tx, tenant, true)
	if err != nil || tx.Commit() != nil {
		return schoolFailure(c)
	}
	return utils.SuccessResponse(c, p, "Profil sekolah disimpan.")
}
