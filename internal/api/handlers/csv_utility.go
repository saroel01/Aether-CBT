package handlers

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"fmt"
	"io"
	"log"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jung-kurt/gofpdf"
	"github.com/xuri/excelize/v2"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/goregular"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// MaxCSVImportRows defines the maximum number of data rows allowed in a single CSV import (P2-23).
const MaxCSVImportRows = 5000

// MaxUniquePasswordsPerImport defines the maximum number of unique passwords allowed per import (P2-23)
// to prevent CPU exhaustion and prolonged SQLite database lock times from bcrypt hashing.
const MaxUniquePasswordsPerImport = 500

// SanitizeFormulaField neutralizes CSV/formula injection for spreadsheet cells (P2-29).
func SanitizeFormulaField(s string) string {
	return utils.SanitizeFormulaField(s)
}

// CSVImportRowError describes a single row failure during CSV student import.
type CSVImportRowError struct {
	Row    int    `json:"row"`
	NoID   string `json:"no_id,omitempty"`
	Reason string `json:"reason"`
}

// DownloadStudentsCSVTemplate returns only the required column headers. Schools
// fill their own records; the template never supplies identities or credentials.
func DownloadStudentsCSVTemplate(c *fiber.Ctx) error {
	var buf bytes.Buffer
	// Write UTF-8 BOM so Microsoft Excel on Windows opens Indonesian text cleanly.
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"no_id", "nama_peserta", "kelas", "ruang", "jenis_kelamin", "password"})
	w.Flush()

	c.Set("Content-Type", "text/csv; charset=utf-8")
	c.Set("Content-Disposition", `attachment; filename="contoh_impor_peserta.csv"`)
	return c.Send(buf.Bytes())
}

// ImportStudentsCSV parses a multipart CSV upload and imports students into the database.
// Supports both class/room names (case-insensitive) and numeric IDs, auto-detects ',' or ';'
// delimiters, and collects all row validation errors so admins see every problematic row.
func ImportStudentsCSV(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)

	file, err := c.FormFile("file")
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "No file uploaded")
	}

	src, err := file.Open()
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to open uploaded file")
	}
	defer src.Close()

	// Read all bytes so we can strip a UTF-8 BOM (Excel exports prepend one) before parsing.
	raw, err := io.ReadAll(src)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to read uploaded file")
	}
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		raw = raw[3:] // strip UTF-8 BOM so the header parses correctly (review H16, Task 25)
	}

	// Phase 1 (no transaction): load existing students, class/room lookups, validate all rows,
	// and bcrypt-hash every password up front so the write lock is never held during hashing (M10).
	existing, archived := map[string]bool{}, map[string]bool{}
	exRows, err := db.DB.QueryContext(c.Context(), `SELECT no_id, deleted_at IS NOT NULL FROM peserta WHERE tenant_id = ?`, tenantID)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load existing students")
	}
	for exRows.Next() {
		var n string
		var inactive bool
		if err := exRows.Scan(&n, &inactive); err != nil {
			exRows.Close()
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load existing students")
		}
		if inactive {
			archived[n] = true
		} else {
			existing[n] = true
		}
	}
	exRows.Close()
	if err := exRows.Err(); err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load existing students")
	}

	kelasByName := map[string]int64{}
	kelasByID := map[int64]bool{}
	kRows, err := db.DB.QueryContext(c.Context(), `SELECT id, nama_kelas FROM kelas WHERE tenant_id = ? AND deleted_at IS NULL`, tenantID)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load classes")
	}
	for kRows.Next() {
		var id int64
		var name string
		if err := kRows.Scan(&id, &name); err == nil {
			kelasByID[id] = true
			kelasByName[strings.ToLower(strings.TrimSpace(name))] = id
		}
	}
	kRows.Close()

	ruangByName := map[string]int64{}
	ruangByID := map[int64]bool{}
	rRows, err := db.DB.QueryContext(c.Context(), `SELECT id, nama_ruang FROM ruang WHERE tenant_id = ? AND deleted_at IS NULL`, tenantID)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load rooms")
	}
	for rRows.Next() {
		var id int64
		var name string
		if err := rRows.Scan(&id, &name); err == nil {
			ruangByID[id] = true
			ruangByName[strings.ToLower(strings.TrimSpace(name))] = id
		}
	}
	rRows.Close()

	students, rowErrors, ierr := prepareCSVImportWithLookups(raw, existing, archived, kelasByName, kelasByID, ruangByName, ruangByID)
	if ierr != nil {
		return utils.ErrorResponse(c, ierr.status, ierr.msg)
	}
	if len(rowErrors) > 0 {
		first := rowErrors[0]
		summary := fmt.Sprintf("Baris %d: %s", first.Row, first.Reason)
		if len(rowErrors) > 1 {
			summary = fmt.Sprintf("Ditemukan %d baris bermasalah (pertama di baris %d: %s)", len(rowErrors), first.Row, first.Reason)
		}
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"error":   summary,
			"data": fiber.Map{
				"imported":     0,
				"failed_count": len(rowErrors),
				"errors":       rowErrors,
			},
		})
	}

	// Phase 2: all-or-nothing write inside a single transaction.
	tx, err := db.DB.BeginTx(c.Context(), nil)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to begin import transaction")
	}
	defer tx.Rollback() //nolint:errcheck

	for _, s := range students {
		rowIdx, kelasRef, ruangRef := s.row, s.kelas, s.ruang
		hasExplicitPassword := 0
		if s.passwordHash != "" {
			hasExplicitPassword = 1
		}
		res, err := tx.ExecContext(c.Context(), `
			INSERT INTO peserta (tenant_id, no_id, password, nama_peserta, kelas_id, ruang_id, jenis_kelamin)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(tenant_id, no_id) DO UPDATE SET
				nama_peserta = excluded.nama_peserta,
				kelas_id = excluded.kelas_id,
				ruang_id = excluded.ruang_id,
				jenis_kelamin = excluded.jenis_kelamin,
				password = CASE
					WHEN ? = 1 THEN excluded.password
					ELSE peserta.password
				END,
				token_version = CASE
					WHEN ? = 1 THEN peserta.token_version + 1
					ELSE peserta.token_version
				END
			WHERE peserta.deleted_at IS NULL
		`, tenantID, s.noID, s.passwordHash, s.nama, kelasRef, ruangRef, s.jenisKelamin, hasExplicitPassword, hasExplicitPassword)
		if err != nil {
			return utils.ErrorResponse(c, fiber.StatusBadRequest, fmt.Sprintf("Baris %d: peserta gagal disimpan", rowIdx))
		}
		if affected, err := res.RowsAffected(); err != nil || affected != 1 {
			return utils.ErrorResponse(c, fiber.StatusConflict, fmt.Sprintf("Baris %d: status peserta berubah. Periksa daftar Nonaktif lalu coba lagi.", rowIdx))
		}
	}

	if err := tx.Commit(); err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to commit import")
	}

	return utils.SuccessResponse(c, fiber.Map{
		"imported":     len(students),
		"failed_count": 0,
		"errors":       []CSVImportRowError{},
	}, "Import succeeded")
}

// csvStudentRow is one validated CSV row with its password already hashed (M10).
type csvStudentRow struct {
	row                      int
	noID, nama, jenisKelamin string
	kelas, ruang             sql.NullInt64
	passwordHash             string // "" = keep the existing student's password
}

type csvImportError struct {
	status int
	msg    string
}

func badCSV(format string, args ...any) *csvImportError {
	return &csvImportError{status: fiber.StatusBadRequest, msg: fmt.Sprintf(format, args...)}
}

func detectCSVDelimiter(raw []byte) rune {
	firstLine := raw
	if idx := bytes.IndexByte(raw, '\n'); idx >= 0 {
		firstLine = raw[:idx]
	}
	if bytes.Count(firstLine, []byte(";")) > bytes.Count(firstLine, []byte(",")) {
		return ';'
	}
	return ','
}

func normalizeGenderCell(cell string) (string, bool) {
	v := strings.ToUpper(strings.TrimSpace(cell))
	switch v {
	case "L", "LAKI-LAKI", "LAKI LAKI", "PRIA", "M":
		return "L", true
	case "P", "PEREMPUAN", "WANITA", "F":
		return "P", true
	default:
		return "", false
	}
}

func resolveCSVEntityRef(cell string, byName map[string]int64, byID map[int64]bool, label string) (sql.NullInt64, error) {
	trimmed := strings.TrimSpace(cell)
	if trimmed == "" || trimmed == "0" {
		return sql.NullInt64{}, nil
	}
	if id, ok := byName[strings.ToLower(trimmed)]; ok {
		return db.NullableFK(id), nil
	}
	if id, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		if id < 0 {
			return sql.NullInt64{}, fmt.Errorf("%s %q tidak valid", label, trimmed)
		}
		if id == 0 {
			return sql.NullInt64{}, nil
		}
		if byID != nil && !byID[id] {
			return sql.NullInt64{}, fmt.Errorf("%s %q tidak ditemukan", label, trimmed)
		}
		return db.NullableFK(id), nil
	}
	return sql.NullInt64{}, fmt.Errorf("%s %q tidak ditemukan", label, trimmed)
}

func prepareCSVImportWithLookups(
	raw []byte,
	existing map[string]bool,
	archived map[string]bool,
	kelasByName map[string]int64,
	kelasByID map[int64]bool,
	ruangByName map[string]int64,
	ruangByID map[int64]bool,
) ([]csvStudentRow, []CSVImportRowError, *csvImportError) {
	reader := csv.NewReader(bytes.NewReader(raw))
	reader.Comma = detectCSVDelimiter(raw)
	reader.FieldsPerRecord = -1

	header, err := reader.Read()
	if err != nil {
		return nil, nil, badCSV("Gagal membaca baris judul CSV")
	}
	if len(header) < 5 {
		return nil, nil, badCSV("Format CSV tidak valid. Kolom wajib: no_id, nama_peserta, kelas, ruang, jenis_kelamin")
	}

	out := []csvStudentRow{}
	rowErrors := []CSVImportRowError{}
	passwordCache := make(map[string]string)
	seenNoIDs := make(map[string]int)
	rowIdx := 1 // header is row 1 in spreadsheet tools, data starts at row 2
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		rowIdx++
		if err != nil {
			rowErrors = append(rowErrors, CSVImportRowError{Row: rowIdx, Reason: "Format kolom CSV rusak"})
			continue
		}
		if (rowIdx - 2) >= MaxCSVImportRows {
			return nil, nil, badCSV("Jumlah baris CSV melebihi batas maksimum (%d baris)", MaxCSVImportRows)
		}
		if len(record) < 5 {
			rowErrors = append(rowErrors, CSVImportRowError{Row: rowIdx, Reason: "Jumlah kolom kurang dari 5"})
			continue
		}

		rawNoID := strings.TrimSpace(record[0])
		rawNamaPeserta := strings.TrimSpace(record[1])
		kelasCell := strings.TrimSpace(record[2])
		ruangCell := strings.TrimSpace(record[3])
		genderCell := strings.TrimSpace(record[4])

		if rawNoID == "" && rawNamaPeserta == "" && kelasCell == "" && ruangCell == "" && genderCell == "" {
			continue
		}
		if rawNoID == "" || rawNamaPeserta == "" {
			rowErrors = append(rowErrors, CSVImportRowError{Row: rowIdx, NoID: rawNoID, Reason: "Nomor peserta dan nama wajib diisi"})
			continue
		}

		noID := SanitizeFormulaField(rawNoID)
		namaPeserta := SanitizeFormulaField(rawNamaPeserta)
		if archived[noID] {
			rowErrors = append(rowErrors, CSVImportRowError{Row: rowIdx, NoID: rawNoID, Reason: "Peserta nonaktif. Pulihkan dari daftar Nonaktif sebelum mengimpor ulang."})
			continue
		}

		if prevRow, exists := seenNoIDs[noID]; exists {
			rowErrors = append(rowErrors, CSVImportRowError{
				Row:    rowIdx,
				NoID:   rawNoID,
				Reason: fmt.Sprintf("duplikat nomor peserta '%s' dalam berkas CSV (sebelumnya di baris %d)", rawNoID, prevRow),
			})
			continue
		}
		seenNoIDs[noID] = rowIdx

		jenisKelamin, okGender := normalizeGenderCell(genderCell)
		if !okGender {
			rowErrors = append(rowErrors, CSVImportRowError{
				Row:    rowIdx,
				NoID:   rawNoID,
				Reason: fmt.Sprintf("Jenis kelamin %q tidak valid (isi L atau P)", genderCell),
			})
			continue
		}

		kelasRef, kErr := resolveCSVEntityRef(kelasCell, kelasByName, kelasByID, "kelas")
		if kErr != nil {
			rowErrors = append(rowErrors, CSVImportRowError{Row: rowIdx, NoID: rawNoID, Reason: kErr.Error()})
			continue
		}
		ruangRef, rErr := resolveCSVEntityRef(ruangCell, ruangByName, ruangByID, "ruang")
		if rErr != nil {
			rowErrors = append(rowErrors, CSVImportRowError{Row: rowIdx, NoID: rawNoID, Reason: rErr.Error()})
			continue
		}

		password := ""
		if len(record) > 5 {
			if p := strings.TrimSpace(record[5]); p != "siswa123" {
				password = p
			}
		}
		if password == "" && !existing[noID] {
			rowErrors = append(rowErrors, CSVImportRowError{Row: rowIdx, NoID: rawNoID, Reason: "password wajib untuk siswa baru"})
			continue
		}
		if password != "" && len(password) < 6 {
			rowErrors = append(rowErrors, CSVImportRowError{Row: rowIdx, NoID: rawNoID, Reason: "Kata sandi minimal 6 karakter"})
			continue
		}

		var passwordHash string
		if password != "" {
			var cached bool
			passwordHash, cached = passwordCache[password]
			if !cached {
				if len(passwordCache) >= MaxUniquePasswordsPerImport {
					return nil, nil, badCSV("Jumlah password unik dalam satu berkas CSV melebihi batas maksimum (%d)", MaxUniquePasswordsPerImport)
				}
				var hashErr error
				passwordHash, hashErr = utils.HashPassword(password)
				if hashErr != nil {
					return nil, nil, &csvImportError{status: fiber.StatusInternalServerError, msg: fmt.Sprintf("Row %d: failed to hash password", rowIdx)}
				}
				passwordCache[password] = passwordHash
			}
		}

		out = append(out, csvStudentRow{
			row: rowIdx, noID: noID, nama: namaPeserta, jenisKelamin: jenisKelamin,
			kelas: kelasRef, ruang: ruangRef, passwordHash: passwordHash,
		})
	}
	return out, rowErrors, nil
}

// scoreSourceLabel renders hasil_tes.score_source for the SUMBER_SKOR column (audit C1, D5).
func scoreSourceLabel(source string) string {
	switch source {
	case "server":
		return "server"
	case "mixed":
		return "campuran"
	case "unmatched":
		return "kunci tidak cocok"
	default:
		return "dilaporkan klien"
	}
}

// Export/list caps (L4). Queries fetch cap+1 rows to detect truncation. Variables so
// tests can lower them.
var (
	maxExportRows    = 20000
	maxEssayListRows = 2000
)

// Updated callers opt out of partial files; older clients keep their existing contract.
func partialExport(c *fiber.Ctx, truncated bool) bool {
	return truncated && c.Query("complete_only") == "1"
}

func rejectPartialExport(c *fiber.Ctx) error {
	return utils.ErrorResponse(c, 422, "Berkas melebihi batas unduhan. Persempit filter lalu coba lagi.")
}

// exportFilename appends _TERPOTONG when the export hit maxExportRows.
func exportFilename(base, ext string, truncated bool) string {
	if truncated {
		base += "_TERPOTONG"
	}
	return base + "." + ext
}

// ExamResultRow represents one submitted exam result row for the unified admin results table.
type ExamResultRow struct {
	ID            int     `json:"id"`
	PesertaID     int     `json:"peserta_id"`
	NoID          string  `json:"no_id"`
	NamaPeserta   string  `json:"nama_peserta"`
	KelasID       int     `json:"kelas_id"`
	NamaKelas     string  `json:"nama_kelas"`
	RuangID       int     `json:"ruang_id"`
	NamaRuang     string  `json:"nama_ruang"`
	ExamSessionID *int    `json:"exam_session_id,omitempty"`
	SessionNama   string  `json:"session_nama"`
	ExamNama      string  `json:"exam_nama"`
	Jenis         string  `json:"jenis"`
	NamaMapel     string  `json:"nama_mapel"`
	Skor          float64 `json:"skor"`
	SkorMaks      float64 `json:"skor_maks"`
	// Nilai is the final score out of 100; absent while an essay waits for correction.
	Nilai *float64 `json:"nilai,omitempty"`
	// NilaiSementara is the score without the essays, only while one waits for correction.
	NilaiSementara     *float64 `json:"nilai_sementara,omitempty"`
	KKM                float64  `json:"kkm,omitempty"`
	Tuntas             *bool    `json:"tuntas,omitempty"`
	AwaitingCorrection bool     `json:"awaiting_correction"`
	Status             string   `json:"status"`
	ScoreSource        string   `json:"score_source"`
	HasEssays          bool     `json:"has_essays"`
	PendingEssayCount  int      `json:"pending_essay_count"`
	WaktuSelesai       string   `json:"waktu_selesai"`
	// Ability is the result of a test of ability, which has no score.
	Ability *abilityView `json:"ability,omitempty"`
}

// A result belongs to the attempt's placement, not the participant's
// current roster. NULL is unknown and must not match a specific filter.
func resultsFilterClauses(c *fiber.Ctx) (string, []any) {
	var b strings.Builder
	var args []any

	// A link to one exam must not expand to all other exams if malformed.
	if raw := strings.TrimSpace(c.Query("hasil_tes_id")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return " AND 0", nil
		}
		b.WriteString(" AND ht.id = ?")
		args = append(args, id)
	}
	if noID := strings.TrimSpace(c.Query("no_id")); noID != "" {
		b.WriteString(" AND p.no_id = ?")
		args = append(args, noID)
	}
	if sessionID := c.QueryInt("session_id", 0); sessionID > 0 {
		b.WriteString(" AND ht.exam_session_id = ?")
		args = append(args, sessionID)
	}
	if jenis := strings.TrimSpace(c.Query("jenis")); jenis == kindAbility {
		b.WriteString(" AND " + abilityResult)
	} else if jenis == kindPractice {
		b.WriteString(" AND " + practiceResult + " AND NOT " + abilityResult)
	} else if jenis != "" {
		b.WriteString(" AND EXISTS(SELECT 1 FROM exam_session js JOIN exam je ON je.id=js.exam_id WHERE js.id=ht.exam_session_id AND je.jenis = ? AND NOT " + practiceOnly("je", "ht.analysis_package_id") + " AND NOT " + abilityOnly("je", "ht.analysis_package_id") + ")")
		args = append(args, jenis)
	}
	if kelasID := c.QueryInt("kelas_id", 0); kelasID > 0 {
		b.WriteString(" AND ht.analysis_class_id = ?")
		args = append(args, kelasID)
	}
	if ruangID := c.QueryInt("ruang_id", 0); ruangID > 0 {
		b.WriteString(" AND ht.analysis_room_id = ?")
		args = append(args, ruangID)
	}
	// A scoped package link must not fall back to other exams or infer a
	// historical package from the exam's current configuration.
	if raw := strings.TrimSpace(c.Query("package_id")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return " AND 0", nil
		}
		b.WriteString(" AND ht.analysis_package_id = ?")
		args = append(args, id)
	}
	if mapelID := c.QueryInt("mapel_id", 0); mapelID > 0 {
		b.WriteString(" AND ht.mapel_id = ?")
		args = append(args, mapelID)
	}
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		b.WriteString(" AND (LOWER(p.no_id) LIKE ? OR LOWER(p.nama_peserta) LIKE ?)")
		args = append(args, like, like)
	}
	return b.String(), args
}

// resultSelection keeps lists and all export formats on the same tenant,
// authorized room, pupil and wave. The extra row detects truncation.
func resultSelection(c *fiber.Ctx, tenantID, limit int) (string, []any, error) {
	scope, scopeArgs, err := classResultScope(c)
	if err != nil {
		return "", nil, err
	}
	filter, filterArgs := resultsFilterClauses(c)
	args := append([]any{tenantID}, scopeArgs...)
	args = append(args, filterArgs...)
	// Practice and tests of ability show when they are asked for, never among the scores.
	if jenis := c.Query("jenis"); jenis != kindPractice && jenis != kindAbility && c.QueryInt("session_id", 0) <= 0 && c.Query("hasil_tes_id") == "" {
		filter += " AND NOT " + practiceResult + " AND NOT " + abilityResult
	}
	return scope + filter, append(args, limit+1), nil
}

// ListExamResults returns exam results for the unified /admin/results table with optional filters.
func ListExamResults(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)

	page, err := readResultPage(c)
	if err != nil {
		return utils.ErrorResponse(c, 400, "Nomor atau ukuran halaman tidak valid.")
	}
	selection, args, err := resultSelection(c, tenantID, maxEssayListRows)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Unauthorized access")
	}
	args = args[:len(args)-1] // Remove the legacy export limit before counting.
	ctx := c.UserContext()
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return utils.ErrorResponse(c, 500, "Gagal memuat daftar hasil ujian.")
	}
	defer tx.Rollback()
	from := `
		FROM hasil_tes ht
		JOIN peserta p ON ht.peserta_id = p.id AND p.tenant_id = ht.tenant_id
		LEFT JOIN kelas k ON ht.analysis_class_id = k.id AND k.tenant_id = ht.tenant_id
		LEFT JOIN ruang r ON ht.analysis_room_id = r.id AND r.tenant_id = ht.tenant_id
		LEFT JOIN exam_session es ON ht.exam_session_id = es.id AND es.tenant_id = ht.tenant_id
		LEFT JOIN exam e ON es.exam_id = e.id AND e.tenant_id = ht.tenant_id
		LEFT JOIN mapel m ON ht.mapel_id = m.id AND m.tenant_id = ht.tenant_id
		WHERE ht.tenant_id = ?` + selection
	limit, offset, err := page.queryLimit(ctx, tx, from, args, false)
	if err != nil {
		return utils.ErrorResponse(c, 500, "Gagal menghitung hasil ujian.")
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT ht.id, ht.peserta_id, p.no_id, p.nama_peserta,
		       COALESCE(ht.analysis_class_id, 0), COALESCE(k.nama_kelas, '—'),
		       COALESCE(ht.analysis_room_id, 0), COALESCE(r.nama_ruang, '—'),
		       ht.exam_session_id,
		       COALESCE(es.nama, ''), COALESCE(e.nama, ''), `+examKind("ht")+`, COALESCE(m.nama_mapel, '—'),
		       ht.skor, ht.skor_maks,
		       COALESCE(ht.status, ''), COALESCE(ht.score_source, 'client'),
		       EXISTS (
		           SELECT 1 FROM hasil_tes_detail htd
		           WHERE htd.hasil_tes_id = ht.id AND htd.question_type = 'essayQuestion'
		       ) AS has_essays,
       COALESCE(e.kkm, 0), `+essayColumns+`,
		       COALESCE(ht.waktu_selesai, ht.created_at, '')`+from+`
		ORDER BY COALESCE(ht.waktu_selesai, ht.created_at) DESC, k.nama_kelas ASC, p.no_id ASC, ht.id DESC
		LIMIT ? OFFSET ?
	`, append(args, limit, offset)...)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load exam results")
	}
	defer rows.Close()

	list, abilities := make([]ExamResultRow, 0), []int{}
	truncated := false
	for rows.Next() {
		if page == nil && len(list) >= maxEssayListRows {
			truncated = true
			break
		}
		var r ExamResultRow
		var sessionID sql.NullInt64
		var hasEssaysInt int
		var points, max sql.NullFloat64
		var essays essayShare
		if err := rows.Scan(
			&r.ID, &r.PesertaID, &r.NoID, &r.NamaPeserta,
			&r.KelasID, &r.NamaKelas,
			&r.RuangID, &r.NamaRuang,
			&sessionID,
			&r.SessionNama, &r.ExamNama, &r.Jenis, &r.NamaMapel,
			&points, &max,
			&r.Status, &r.ScoreSource,
			&hasEssaysInt, &r.KKM, &essays.pending, &essays.points, &essays.max,
			&r.WaktuSelesai,
		); err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to read exam result")
		}
		if sessionID.Valid {
			sid := int(sessionID.Int64)
			r.ExamSessionID = &sid
		}
		r.HasEssays = hasEssaysInt != 0
		r.Skor, r.SkorMaks = points.Float64, max.Float64
		r.PendingEssayCount, r.AwaitingCorrection = essays.pending, essays.pending > 0
		r.Nilai = finalScore(points, max, r.AwaitingCorrection)
		r.NilaiSementara = provisionalScore(points, max, essays)
		r.Tuntas = passed(r.Nilai, r.KKM)
		if r.Jenis == kindAbility {
			r.Ability, r.Skor, r.SkorMaks, r.KKM, r.Nilai, r.NilaiSementara, r.Tuntas = unreadAbility, 0, 0, 0, nil, nil, nil
			abilities = append(abilities, r.ID)
		}
		list = append(list, r)
	}
	if err := rows.Err(); err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to iterate exam results")
	}
	rows.Close()
	views, err := readAbilities(ctx, tx, abilities)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Hasil tes kemampuan belum bisa dibaca. Coba lagi.")
	}
	for i := range list {
		if v := views[list[i].ID]; v != nil {
			list[i].Ability = v
		}
	}

	if truncated {
		c.Set("X-Result-Truncated", "true")
	}
	return resultListResponse(c, list, "Exam results retrieved successfully", page)
}

// ExportResultsByFormat exports exam score recaps in CSV, XLSX, or PDF format with optional filters.
func ExportResultsByFormat(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	format := strings.ToLower(strings.TrimSpace(c.Params("format")))

	selection, args, err := resultSelection(c, tenantID, maxExportRows)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Unauthorized access")
	}

	rows, err := db.DB.QueryContext(c.Context(), recapQuery+selection+`
		ORDER BY k.nama_kelas ASC, p.no_id ASC
		LIMIT ?
	`, args...)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load exam results")
	}
	defer rows.Close()

	records := make([]recapRow, 0)
	truncated := false
	for rows.Next() {
		if len(records) >= maxExportRows {
			truncated = true
			break
		}
		var rec recapRow
		if err := rec.scan(rows); err != nil {
			log.Printf("[export-results] scan error: %v", err)
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Ekspor dibatalkan karena ada hasil yang tidak dapat dibaca.")
		}
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		log.Printf("[export-results] row iteration error: %v", err)
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Ekspor dibatalkan karena data tidak terbaca lengkap.")
	}

	if partialExport(c, truncated) {
		return rejectPartialExport(c)
	}

	markTruncated := func() {
		if truncated {
			c.Set("X-Export-Truncated", "true")
			log.Printf("[export-results] tenant=%d format=%s: export truncated at %d rows", tenantID, format, maxExportRows)
		}
	}

	rows.Close() // Free the connection before querying the institution.
	if err := fillAbilities(c.UserContext(), records); err != nil {
		log.Printf("[export-results] ability: %v", err)
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Ekspor dibatalkan karena hasil tes kemampuan tidak terbaca.")
	}
	columns, scoreColumn, title, fileName := recapColumns, recapScoreColumn, "REKAPITULASI NILAI UJIAN PESERTA", "rekap_hasil_ujian"
	ability := onlyAbility(records) || len(records) == 0 && c.Query("jenis") == kindAbility
	if ability {
		columns, scoreColumn, title, fileName = abilityColumns(records), -1, "HASIL TES KEMAMPUAN", "hasil_tes_kemampuan"
	}
	var tenantName string
	_ = db.DB.QueryRow("SELECT name FROM tenants WHERE id = ?", tenantID).Scan(&tenantName)
	if tenantName == "" {
		tenantName = "Aether CBT"
	}

	switch format {
	case "lembar":
		if !onlyAbility(records) {
			return utils.ErrorResponse(c, fiber.StatusBadRequest, "Lembar hasil hanya ada untuk tes kemampuan yang sudah dikerjakan.")
		}
		sheets, err := abilitySheets(records, tenantName, printedAt(tenantID))
		if err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Lembar hasil gagal dibuat.")
		}
		c.Set("Content-Type", "application/pdf")
		markTruncated()
		c.Set("Content-Disposition", "attachment; filename="+exportFilename("lembar_hasil_tes_kemampuan", "pdf", truncated))
		return c.Send(sheets)

	case "csv":
		var buf bytes.Buffer
		buf.WriteString("\xEF\xBB\xBF")
		writer := csv.NewWriter(&buf)
		header := make([]string, len(columns))
		for i, col := range columns {
			header[i] = strings.ReplaceAll(col.title, " ", "_")
		}
		_ = writer.Write(header)
		for i := range records {
			line := make([]string, len(columns))
			for j, col := range columns {
				line[j] = col.csvText(&records[i])
			}
			_ = writer.Write(line)
		}
		writer.Flush()
		c.Set("Content-Type", "text/csv; charset=utf-8")
		markTruncated()
		c.Set("Content-Disposition", "attachment; filename="+exportFilename(fileName, "csv", truncated))
		return c.Send(buf.Bytes())

	case "xlsx":
		f := excelize.NewFile()
		defer f.Close()

		sheetName := "Rekap Nilai Ujian"
		if ability {
			sheetName = "Hasil Tes Kemampuan"
		}
		f.SetSheetName("Sheet1", sheetName)

		for i, col := range columns {
			cell, _ := excelize.CoordinatesToCellName(i+1, 1)
			_ = f.SetCellValue(sheetName, cell, col.title)
			name, _ := excelize.ColumnNumberToName(i + 1)
			_ = f.SetColWidth(sheetName, name, name, col.width)
		}
		headerStyle, _ := f.NewStyle(&excelize.Style{
			Fill:      excelize.Fill{Type: "pattern", Color: []string{"0B5D6B"}, Pattern: 1},
			Font:      &excelize.Font{Bold: true, Color: "FFFFFF"},
			Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		})
		_ = f.SetRowStyle(sheetName, 1, 1, headerStyle)

		for i := range records {
			for j, col := range columns {
				cell, _ := excelize.CoordinatesToCellName(j+1, i+2)
				_ = f.SetCellValue(sheetName, cell, col.cell(&records[i]))
			}
		}

		border := []excelize.Border{
			{Type: "top", Color: "D3D3D3", Style: 1},
			{Type: "bottom", Color: "D3D3D3", Style: 1},
			{Type: "left", Color: "D3D3D3", Style: 1},
			{Type: "right", Color: "D3D3D3", Style: 1},
		}
		dataStyle, _ := f.NewStyle(&excelize.Style{Border: border})
		oneDecimal := "0.0"
		scoreStyle, _ := f.NewStyle(&excelize.Style{Border: border, CustomNumFmt: &oneDecimal, Alignment: &excelize.Alignment{Horizontal: "right"}})
		if last := len(records) + 1; last > 1 {
			lastColumn, _ := excelize.ColumnNumberToName(len(columns))
			_ = f.SetCellStyle(sheetName, "A2", fmt.Sprintf("%s%d", lastColumn, last), dataStyle)
			if scoreColumn >= 0 {
				score, _ := excelize.ColumnNumberToName(scoreColumn + 1)
				_ = f.SetCellStyle(sheetName, score+"2", fmt.Sprintf("%s%d", score, last), scoreStyle)
			}
		}
		_ = f.SetPanes(sheetName, &excelize.Panes{Freeze: true, XSplit: 2, YSplit: 1, TopLeftCell: "C2", ActivePane: "bottomRight"})

		var buf bytes.Buffer
		if err := f.Write(&buf); err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to build Excel sheet")
		}
		c.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		markTruncated()
		c.Set("Content-Disposition", "attachment; filename="+exportFilename(fileName, "xlsx", truncated))
		return c.Send(buf.Bytes())

	case "pdf":
		pdf := gofpdf.New("L", "mm", "A4", "")
		pdfText := pdfText(pdf)
		pdf.SetMargins(12, 12, 12)
		pdf.AliasNbPages("")
		pdf.AddPage()

		pdf.SetFont("Arial", "B", 15)
		pdf.SetTextColor(11, 93, 107)
		pdf.CellFormat(273, 7, pdfText(strings.ToUpper(tenantName)), "", 1, "C", false, 0, "")
		pdf.SetTextColor(50, 50, 50)
		pdf.SetFont("Arial", "B", 11)
		pdf.CellFormat(273, 6, pdfText(title), "", 1, "C", false, 0, "")
		pdf.SetFont("Arial", "I", 8.5)
		pdf.SetTextColor(120, 120, 120)
		pdf.CellFormat(273, 5, pdfText(fmt.Sprintf("Dicetak otomatis pada: %s", printedAt(tenantID))), "", 1, "C", false, 0, "")
		pdf.Ln(4)

		colWidths := []float64{20, 40, 21, 21, 36, 25, 28, 24, 10, 19, 29}
		colLabels := []string{"No. Peserta", "Nama Peserta", "Kelas", "Ruang", "Ujian", "Gelombang", "Mata Pelajaran", "Nilai", "KKM", "Ketuntasan", "Waktu Kirim"}
		if ability {
			colWidths = []float64{20, 38, 18, 32, 24, 46, 60, 35}
			colLabels = []string{"No. Peserta", "Nama Peserta", "Kelas", "Ujian", "Mata Pelajaran", "Hasil", "Benar per Tingkat", "Waktu Kirim"}
		}

		renderHeader := func() {
			pdf.SetFont("Arial", "B", 8.5)
			pdf.SetTextColor(255, 255, 255)
			pdf.SetFillColor(11, 93, 107)
			pdf.SetDrawColor(180, 190, 195)
			for i, w := range colWidths {
				pdf.CellFormat(w, 7, pdfText(colLabels[i]), "1", 0, "C", true, 0, "")
			}
			pdf.Ln(-1)
		}
		renderHeader()

		pdf.SetFont("Arial", "", 8)
		pdf.SetTextColor(30, 30, 30)
		if len(records) == 0 {
			pdf.SetFont("Arial", "I", 9.5)
			pdf.SetTextColor(120, 120, 120)
			pdf.CellFormat(273, 14, pdfText("Belum ada data hasil ujian yang sesuai dengan filter."), "1", 1, "C", false, 0, "")
		} else {
			for idx, rec := range records {
				if pdf.GetY() > 182 {
					pdf.AddPage()
					renderHeader()
					pdf.SetFont("Arial", "", 8)
					pdf.SetTextColor(30, 30, 30)
				}
				fill := idx%2 == 1
				if fill {
					pdf.SetFillColor(246, 248, 250)
				}
				vals := []string{
					rec.noID, rec.nama, rec.kelas, rec.ruang, rec.exam, rec.session, rec.mapel, rec.scoreCell(), rec.kkmCell(),
					passedLabel(passed(rec.score(), rec.kkm)), rec.createdAt,
				}
				aligns := []string{"L", "L", "L", "L", "L", "L", "L", "R", "R", "C", "L"}
				if ability {
					vals = []string{rec.noID, rec.nama, rec.kelas, rec.exam, rec.mapel, rec.scoreCell(), rec.ability.short(), rec.createdAt}
					aligns = []string{"L", "L", "L", "L", "L", "L", "L", "L"}
				}
				for i, v := range vals {
					pdf.CellFormat(colWidths[i], 6.5, fitCell(pdf, pdfText(v), colWidths[i]), "1", 0, aligns[i], fill, 0, "")
				}
				pdf.Ln(-1)
			}
		}

		pdf.SetFooterFunc(func() {
			pdf.SetY(-12)
			pdf.SetFont("Arial", "I", 8)
			pdf.SetTextColor(120, 120, 120)
			pdf.CellFormat(273, 8, pdfText(fmt.Sprintf("Halaman %d/{nb}  |  Aether CBT", pdf.PageNo())), "", 0, "C", false, 0, "")
		})

		var buf bytes.Buffer
		if err := pdf.Output(&buf); err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to render PDF document")
		}
		c.Set("Content-Type", "application/pdf")
		markTruncated()
		c.Set("Content-Disposition", "attachment; filename="+exportFilename(fileName, "pdf", truncated))
		return c.Send(buf.Bytes())

	default:
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid export format. Supported formats: csv, xlsx, pdf")
	}
}

// pdfText turns text into the one-byte encoding of the font.
func pdfText(pdf *gofpdf.Fpdf) func(string) string {
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	replacer := strings.NewReplacer(
		"—", "-", "–", "-", "‘", "'", "’", "'", "“", `"`, "”", `"`, "…", "...",
		"≤", "<=", "≥", ">=", "≠", "!=", "×", "x", "÷", "/", "•", "*",
	)
	return func(s string) string { return tr(replacer.Replace(s)) }
}

// fitCell shortens text that is already in the font's one-byte encoding until it fits the cell.
func fitCell(pdf *gofpdf.Fpdf, text string, width float64) string {
	room := width - 2*pdf.GetCellMargin()
	if pdf.GetStringWidth(text) <= room {
		return text
	}
	for len(text) > 0 && pdf.GetStringWidth(text+"...") > room {
		text = text[:len(text)-1]
	}
	return text + "..."
}

// ExportResultsCSV queries results and streams them back as a downloadable CSV sheet
func ExportResultsCSV(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)

	selection, args, err := resultSelection(c, tenantID, maxExportRows)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Unauthorized access")
	}

	rows, err := db.DB.QueryContext(c.Context(), recapQuery+selection+`
		ORDER BY k.nama_kelas ASC, p.no_id ASC
		LIMIT ?
	`, args...)

	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load exam results")
	}
	defer rows.Close()

	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF")
	writer := csv.NewWriter(&buf)

	// Write CSV headers
	writer.Write([]string{"NO_ID", "NAMA_PESERTA", "KELAS", "MATA_PELAJARAN", "NILAI", "KKM", "KETUNTASAN", "STATUS", "WAKTU_SUBMIT", "SUMBER_SKOR", "SKOR_MENTAH"})

	records, truncated := []recapRow{}, false
	for rows.Next() {
		if len(records) >= maxExportRows {
			truncated = true
			break
		}
		var rec recapRow
		if err := rec.scan(rows); err != nil {
			log.Printf("[export-csv] scan error: %v", err)
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Ekspor dibatalkan karena ada hasil yang tidak dapat dibaca.")
		}
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		log.Printf("[export-csv] row iteration error: %v", err)
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Ekspor dibatalkan karena data tidak terbaca lengkap.")
	}
	rows.Close()
	if err := fillAbilities(c.UserContext(), records); err != nil {
		log.Printf("[export-csv] ability: %v", err)
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Ekspor dibatalkan karena hasil tes kemampuan tidak terbaca.")
	}
	for i := range records {
		rec := &records[i]
		writer.Write([]string{
			SanitizeFormulaField(rec.noID),
			SanitizeFormulaField(rec.nama),
			SanitizeFormulaField(rec.kelas),
			SanitizeFormulaField(rec.mapel),
			rec.csvScore(),
			rec.kkmCell(),
			passedLabel(passed(rec.score(), rec.kkm)),
			rec.statusLabel(),
			rec.createdAt,
			scoreSourceLabel(rec.scoreSource),
			rec.points(),
		})
	}
	writer.Flush()

	c.Set("Content-Type", "text/csv")
	c.Set("Content-Disposition", "attachment; filename="+exportFilename("rekap_hasil_ujian", "csv", truncated))
	if truncated {
		c.Set("X-Export-Truncated", "true")
		log.Printf("[export-csv] tenant=%d: export truncated at %d rows", tenantID, maxExportRows)
	}
	return c.Send(buf.Bytes())
}

// ExportEssayResults exports student essay responses in CSV, XLSX, or PDF formats.
// Features a dynamic, robust layout with senior-developer visual quality.
func ExportEssayResults(c *fiber.Ctx) error {
	tenantID := c.Locals("tenant_id").(int)
	format := strings.ToLower(c.Params("format"))

	scope, scopeArgs, err := resultScope(c)
	if err != nil {
		return utils.ErrorResponse(c, fiber.StatusForbidden, "Unauthorized access")
	}

	selection, args, ok := essaySelection(c, tenantID, scope, scopeArgs)
	if !ok {
		return utils.ErrorResponse(c, 400, "Filter koreksi esai tidak valid.")
	}
	args = append(args, maxExportRows+1)

	// Get Tenant Name for headers
	var tenantName string
	db.DB.QueryRow("SELECT name FROM tenants WHERE id = ?", tenantID).Scan(&tenantName)
	if tenantName == "" {
		tenantName = "Aether CBT Platform"
	}
	printed := printedAt(tenantID) // before the rows below hold the connection

	rows, err := db.DB.QueryContext(c.Context(), `
		SELECT p.no_id, p.nama_peserta, COALESCE(k.nama_kelas, '—'), COALESCE(m.nama_mapel, '—'),
		       hd.question_id, COALESCE(hd.question_text, ''), COALESCE(hd.user_answer, ''), COALESCE(hd.awarded_points, 0), COALESCE(hd.max_points, 0),v.grading_state
		FROM hasil_tes_detail hd
 JOIN essay_grade_current v ON v.detail_id=hd.id
		JOIN hasil_tes ht ON hd.hasil_tes_id = ht.id
		JOIN peserta p ON ht.peserta_id = p.id AND p.tenant_id = ht.tenant_id
		LEFT JOIN kelas k ON ht.analysis_class_id = k.id AND k.tenant_id = ht.tenant_id
		LEFT JOIN mapel m ON ht.mapel_id = m.id AND m.tenant_id = ht.tenant_id
		WHERE ht.tenant_id = ? AND hd.question_type = 'essayQuestion'`+selection+`
		ORDER BY k.nama_kelas ASC, p.no_id ASC
		LIMIT ?
	`, args...)

	if err != nil {
		log.Printf("Failed to query essay answers: %v", err)
		return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to load essay results")
	}
	defer rows.Close()

	// next caps iteration at maxExportRows and records whether rows were cut off (L4).
	n, truncated := 0, false
	next := func() bool {
		if !rows.Next() {
			return false
		}
		if n++; n > maxExportRows {
			truncated = true
			return false
		}
		return true
	}
	markTruncated := func() {
		if truncated {
			c.Set("X-Export-Truncated", "true")
			log.Printf("[export-essay] tenant=%d: export truncated at %d rows", tenantID, maxExportRows)
		}
	}

	switch format {
	case "csv":
		var buf bytes.Buffer
		writer := csv.NewWriter(&buf)
		writer.Write([]string{"NIS", "NAMA SISWA", "KELAS", "MATA PELAJARAN", "ID SOAL", "PERTANYAAN ESAI", "JAWABAN SISWA", "PENILAIAN", "SKOR MAKSIMAL"})

		for next() {
			var noID, name, className, mapelName, qID, qText, userAns string
			var score, maxScore float64
			var gradeState string
			if err := rows.Scan(&noID, &name, &className, &mapelName, &qID, &qText, &userAns, &score, &maxScore, &gradeState); err != nil {
				log.Printf("[export-essay-csv] scan error: %v", err)
				return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Ekspor dibatalkan karena ada hasil yang tidak dapat dibaca.")
			}

			writer.Write([]string{
				SanitizeFormulaField(noID),
				SanitizeFormulaField(name),
				SanitizeFormulaField(className),
				SanitizeFormulaField(mapelName),
				SanitizeFormulaField(qID),
				SanitizeFormulaField(qText),
				SanitizeFormulaField(userAns),
				essayExportPointsText(gradeState, score, 2),
				strconv.FormatFloat(maxScore, 'f', 2, 64),
			})
		}
		if err := rows.Err(); err != nil {
			log.Printf("[export-essay-csv] iteration error: %v", err)
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Ekspor dibatalkan karena data tidak terbaca lengkap.")
		}
		if partialExport(c, truncated) {
			return rejectPartialExport(c)
		}

		writer.Flush()

		c.Set("Content-Type", "text/csv")
		markTruncated()
		c.Set("Content-Disposition", "attachment; filename="+exportFilename("rekap_essai_siswa", "csv", truncated))
		return c.Send(buf.Bytes())

	case "xlsx":
		f := excelize.NewFile()
		defer f.Close()

		sheetName := "Rekap Esai Siswa"
		f.SetSheetName("Sheet1", sheetName)

		// Set column headers
		headers := []string{"NIS", "NAMA SISWA", "KELAS", "MATA PELAJARAN", "ID SOAL", "PERTANYAAN ESAI", "JAWABAN ESAI SISWA", "PENILAIAN", "SKOR MAKSIMAL"}
		for colIdx, val := range headers {
			cell, _ := excelize.CoordinatesToCellName(colIdx+1, 1)
			f.SetCellValue(sheetName, cell, val)
		}

		// Header Style (Steel Blue Hex 4682B4, White, Bold, Centered)
		headerStyle, _ := f.NewStyle(&excelize.Style{
			Fill:      excelize.Fill{Type: "pattern", Color: []string{"4682B4"}, Pattern: 1},
			Font:      &excelize.Font{Bold: true, Color: "FFFFFF"},
			Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		})
		f.SetRowStyle(sheetName, 1, 1, headerStyle)

		rowIdx := 2
		for next() {
			var noID, name, className, mapelName, qID, qText, userAns string
			var score, maxScore float64
			var gradeState string
			if err := rows.Scan(&noID, &name, &className, &mapelName, &qID, &qText, &userAns, &score, &maxScore, &gradeState); err != nil {
				log.Printf("[export-essay-xlsx] scan error: %v", err)
				return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Ekspor dibatalkan karena ada hasil yang tidak dapat dibaca.")
			}

			f.SetCellValue(sheetName, fmt.Sprintf("A%d", rowIdx), SanitizeFormulaField(noID))
			f.SetCellValue(sheetName, fmt.Sprintf("B%d", rowIdx), SanitizeFormulaField(name))
			f.SetCellValue(sheetName, fmt.Sprintf("C%d", rowIdx), SanitizeFormulaField(className))
			f.SetCellValue(sheetName, fmt.Sprintf("D%d", rowIdx), SanitizeFormulaField(mapelName))
			f.SetCellValue(sheetName, fmt.Sprintf("E%d", rowIdx), SanitizeFormulaField(qID))
			f.SetCellValue(sheetName, fmt.Sprintf("F%d", rowIdx), SanitizeFormulaField(qText))
			f.SetCellValue(sheetName, fmt.Sprintf("G%d", rowIdx), SanitizeFormulaField(userAns))
			f.SetCellValue(sheetName, fmt.Sprintf("H%d", rowIdx), essayExportPoints(gradeState, score))
			f.SetCellValue(sheetName, fmt.Sprintf("I%d", rowIdx), maxScore)

			rowIdx++
		}
		if err := rows.Err(); err != nil {
			log.Printf("[export-essay-xlsx] iteration error: %v", err)
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Ekspor dibatalkan karena data tidak terbaca lengkap.")
		}

		// Apply grid borders and auto wrap on long columns
		dataStyle, _ := f.NewStyle(&excelize.Style{
			Border: []excelize.Border{
				{Type: "top", Color: "D3D3D3", Style: 1},
				{Type: "bottom", Color: "D3D3D3", Style: 1},
				{Type: "left", Color: "D3D3D3", Style: 1},
				{Type: "right", Color: "D3D3D3", Style: 1},
			},
		})
		wrapStyle, _ := f.NewStyle(&excelize.Style{
			Alignment: &excelize.Alignment{WrapText: true, Vertical: "top"},
			Border: []excelize.Border{
				{Type: "top", Color: "D3D3D3", Style: 1},
				{Type: "bottom", Color: "D3D3D3", Style: 1},
				{Type: "left", Color: "D3D3D3", Style: 1},
				{Type: "right", Color: "D3D3D3", Style: 1},
			},
		})

		if rowIdx > 2 {
			f.SetCellStyle(sheetName, "A2", fmt.Sprintf("I%d", rowIdx-1), dataStyle)
			f.SetCellStyle(sheetName, "F2", fmt.Sprintf("G%d", rowIdx-1), wrapStyle)
		}

		// Set deliberate, spacious column widths for readability
		f.SetColWidth(sheetName, "A", "A", 15) // NIS
		f.SetColWidth(sheetName, "B", "B", 25) // Nama
		f.SetColWidth(sheetName, "C", "C", 12) // Kelas
		f.SetColWidth(sheetName, "D", "D", 25) // Mapel
		f.SetColWidth(sheetName, "E", "E", 12) // ID Soal
		f.SetColWidth(sheetName, "F", "F", 40) // Soal
		f.SetColWidth(sheetName, "G", "G", 60) // Jawaban
		f.SetColWidth(sheetName, "H", "I", 18) // Skor

		if partialExport(c, truncated) {
			return rejectPartialExport(c)
		}

		var buf bytes.Buffer
		if err := f.Write(&buf); err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to build Excel sheet")
		}

		c.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		markTruncated()
		c.Set("Content-Disposition", "attachment; filename="+exportFilename("rekap_essai_siswa", "xlsx", truncated))
		return c.Send(buf.Bytes())

	case "pdf":
		pdf := gofpdf.New("P", "mm", "A4", "")
		// Embed the same open Go font family used in the exam and schedule
		// documents. CP1252 conversion loses science notation even before print.
		pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
		pdf.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
		pdf.AddUTF8FontFromBytes("Go", "I", goitalic.TTF)
		pdf.SetMargins(15, 15, 15)
		pdf.AliasNbPages("")
		pdf.AddPage()

		// Kop Surat / Header Dokumen Formal
		pdf.SetFont("Go", "B", 16)
		pdf.SetTextColor(11, 93, 107) // Aegean Petrol
		pdf.CellFormat(180, 8, strings.ToUpper(tenantName), "", 1, "C", false, 0, "")

		pdf.SetTextColor(50, 50, 50)
		pdf.SetFont("Go", "B", 12)
		pdf.CellFormat(180, 6, "REKAPITULASI JAWABAN ESAI SISWA", "", 1, "C", false, 0, "")

		pdf.SetFont("Go", "I", 9)
		pdf.SetTextColor(120, 120, 120)
		pdf.CellFormat(180, 5, fmt.Sprintf("Dicetak otomatis pada: %s", printed), "", 1, "C", false, 0, "")

		// Double Line Divider
		pdf.SetDrawColor(11, 93, 107)
		pdf.SetLineWidth(0.8)
		pdf.Line(15, 36, 195, 36)
		pdf.SetLineWidth(0.2)
		pdf.Line(15, 37.2, 195, 37.2)
		pdf.Ln(8)

		var hasData bool

		for next() {
			var noID, name, className, mapelName, qID, qText, userAns string
			var score, maxScore float64
			var gradeState string
			if err := rows.Scan(&noID, &name, &className, &mapelName, &qID, &qText, &userAns, &score, &maxScore, &gradeState); err != nil {
				log.Printf("[export-essay-pdf] scan error: %v", err)
				return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Ekspor dibatalkan karena ada hasil yang tidak dapat dibaca.")
			}
			hasData = true

			// 1. Bar Identitas Siswa (Aegean Petrol fill, Bold text)
			pdf.SetFont("Go", "B", 9)
			pdf.SetTextColor(255, 255, 255)
			pdf.SetFillColor(11, 93, 107)
			pdf.CellFormat(180, 7, fmt.Sprintf("  %s (%s) - Kelas: %s", name, noID, className), "1", 1, "L", true, 0, "")

			// 2. Bar Info Kuis (White background, light gray text)
			pdf.SetFont("Go", "B", 8)
			pdf.SetTextColor(100, 100, 100)
			pdf.SetDrawColor(200, 200, 200)
			pdf.CellFormat(180, 5, fmt.Sprintf("  MATA PELAJARAN: %s   |   KODE SOAL: %s", strings.ToUpper(mapelName), qID), "LR", 1, "L", false, 0, "")

			// 3. Panel Pertanyaan (Soft Gray background)
			pdf.SetFont("Go", "B", 8.5)
			pdf.SetTextColor(60, 60, 60)
			pdf.SetFillColor(245, 245, 245)
			pdf.CellFormat(180, 5, "  Pertanyaan Soal:", "LR", 1, "L", true, 0, "")

			pdf.SetFont("Go", "", 9)
			pdf.MultiCell(180, 5.5, "  "+qText, "LR", "L", true)

			// 4. Panel Jawaban Siswa (White background, Dark Ink text)
			pdf.SetFont("Go", "B", 8.5)
			pdf.SetTextColor(60, 60, 60)
			pdf.CellFormat(180, 5, "  Lembar Jawaban Siswa:", "LR", 1, "L", false, 0, "")

			pdf.SetFont("Go", "I", 9.5)
			pdf.SetTextColor(20, 22, 25)
			if userAns == "" {
				if gradeState == "blank" {
					userAns = "[Jawaban kosong]"
				} else {
					userAns = "[Teks jawaban tidak tersedia]"
				}
			}
			pdf.MultiCell(180, 5.5, "  "+userAns, "LR", "L", false)

			// 5. Panel Penilaian Korektor (Soft neutral tint, clean boxes)
			pdf.SetFont("Go", "B", 8.5)
			pdf.SetTextColor(60, 60, 60)
			pdf.SetFillColor(244, 246, 248)
			pdf.CellFormat(110, 8, fmt.Sprintf("  Penilaian: %v   |   Maksimum: %.1f", essayExportPointsText(gradeState, score, 1), maxScore), "1", 0, "L", true, 0, "")
			pdf.CellFormat(70, 8, "Nilai Akhir Guru:  ________  (Paraf: ____)  ", "1", 1, "R", true, 0, "")

			// Spacing between cards
			pdf.Ln(6)
		}
		if err := rows.Err(); err != nil {
			log.Printf("[export-essay-pdf] iteration error: %v", err)
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Ekspor dibatalkan karena data tidak terbaca lengkap.")
		}

		if !hasData {
			pdf.SetFont("Go", "I", 10)
			pdf.SetTextColor(120, 120, 120)
			pdf.CellFormat(180, 20, "Tidak ada data jawaban esai siswa yang terekam pada tenant ini.", "", 1, "C", false, 0, "")
		}

		// Footer - Page Number (Halaman X dari Y)
		pdf.SetFooterFunc(func() {
			pdf.SetY(-15)
			pdf.SetFont("Go", "I", 8)
			pdf.SetTextColor(120, 120, 120)
			pdf.CellFormat(180, 10, fmt.Sprintf("Halaman %d/{nb}  |  Aether CBT Multi-Tenant", pdf.PageNo()), "", 0, "C", false, 0, "")
		})

		if partialExport(c, truncated) {
			return rejectPartialExport(c)
		}

		var buf bytes.Buffer
		if err := pdf.Output(&buf); err != nil {
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to render PDF document")
		}

		c.Set("Content-Type", "application/pdf")
		markTruncated()
		c.Set("Content-Disposition", "attachment; filename="+exportFilename("rekap_essai_siswa", "pdf", truncated))
		return c.Send(buf.Bytes())

	default:
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid export format. Supported formats: csv, xlsx, pdf")
	}
}

func essayExportPoints(state string, score float64) any {
	switch state {
	case "pending":
		return "Perlu dikoreksi"
	case "blank":
		return "Jawaban kosong"
	default:
		return score
	}
}

func essayExportPointsText(state string, score float64, precision int) string {
	if label, ok := essayExportPoints(state, score).(string); ok {
		return label
	}
	return strconv.FormatFloat(score, 'f', precision, 64)
}
