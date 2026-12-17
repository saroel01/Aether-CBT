package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

func schoolImage(t *testing.T, width int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, 72))
	for x := 0; x < width; x++ {
		for y := 0; y < 72; y++ {
			if y == x%72 || y == 71-x%72 {
				img.SetNRGBA(x, y, color.NRGBA{20, 65, 150, 255})
			}
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestSchoolImagePolicy(t *testing.T) {
	good := schoolImage(t, 140)
	source, err := png.Decode(bytes.NewReader(good))
	if err != nil {
		t.Fatal(err)
	}
	var j bytes.Buffer
	if err := jpeg.Encode(&j, source, nil); err != nil {
		t.Fatal(err)
	}
	for _, raw := range [][]byte{good, j.Bytes()} {
		normalized, err := schoolRaster(raw)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = png.Decode(bytes.NewReader(normalized)); err != nil {
			t.Fatal(err)
		}
	}
	for _, raw := range [][]byte{nil, []byte("<svg></svg>"), good[:64], schoolImage(t, 8), schoolImage(t, 2049), append(good, make([]byte, 2<<20)...)} {
		if _, err := schoolRaster(raw); err == nil {
			t.Fatalf("accepted invalid image (%d bytes)", len(raw))
		}
	}
}

func TestSchoolProfile(t *testing.T) {
	app, admin, db, cleanup := newAdminTestApp(t, "admin")
	defer cleanup()
	tenant := 1
	app.Use(func(c *fiber.Ctx) error { c.Locals("tenant_id", tenant); return c.Next() })
	RegisterSchoolRoutes(app, admin)
	const path = "/admin/school-profile"
	request := func(method, url string, body string, status int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, url, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if method == "POST" {
			var b bytes.Buffer
			w := multipart.NewWriter(&b)
			f, _ := w.CreateFormFile("file", "input.png")
			_, _ = io.WriteString(f, body)
			_ = w.Close()
			req = httptest.NewRequest(method, url, &b)
			req.Header.Set("Content-Type", w.FormDataContentType())
		}
		r, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		p, _ := io.ReadAll(r.Body)
		if r.StatusCode != status || !strings.Contains(r.Header.Get("Cache-Control"), "no-store") {
			t.Fatalf("%d %s: %.160s", r.StatusCode, url, p)
		}
		return p
	}
	if _, err := db.Exec("INSERT INTO tenants(id,slug,name) VALUES(2,'separate','Sekolah Kedua')"); err != nil {
		t.Fatal(err)
	}
	request("GET", path, "", 200)
	request("POST", path+"/principal?version=0", string(schoolImage(t, 80)), 422)
	initial := `{"name":"Sekolah Contoh","principal_name":"Ketua Uji","deputy_name":"Wakil Uji","version":0}`
	request("PUT", path, initial, 200)
	request("PUT", path, initial, 409)
	request("POST", path+"/stamp?version=1", "file", 422)
	request("POST", path+"/principal?version=1", string(schoolImage(t, 120)), 200)
	request("DELETE", path+"/principal?version=1", "", 409)
	check := func(want bool) {
		t.Helper()
		raw := request("GET", path, "", 200)
		var d struct {
			Data struct{ Assets map[string]bool }
		}
		if json.Unmarshal(raw, &d) != nil || d.Data.Assets["principal"] != want || bytes.Contains(raw, []byte("iVBOR")) {
			t.Fatalf("unexpected public profile: %.400s", raw)
		}
	}
	check(true)
	tenant = 2
	check(false)
	tenant = 1
	request("PUT", path, `{"name":"Sekolah Contoh","principal_name":"Pengganti","deputy_name":"Wakil Uji","version":2}`, 200)
	check(false)
	request("GET", "/admin/supervisor-schedule/pdf", "", 422)
	request("GET", "/admin/supervisor-schedule?from=2026-01-02&to=2026-01-01", "", 400)
}

func TestSchoolRoutesProtected(t *testing.T) {
	app, admin, _, cleanup := newAdminTestApp(t, "supervisor")
	defer cleanup()
	RegisterSchoolRoutes(app, admin)
	for _, route := range []string{"GET /admin/school-profile", "PUT /admin/school-profile", "POST /admin/school-profile/stamp", "DELETE /admin/school-profile/stamp", "GET /admin/supervisor-schedule", "PUT /admin/supervisor-schedule/piket", "GET /admin/supervisor-schedule/pdf", "POST /admin/supervisor-schedule/pdf"} {
		method, path, _ := strings.Cut(route, " ")
		res := doJSON(t, app, method, path, nil)
		res.Body.Close()
		if res.StatusCode != 403 {
			t.Fatal(route, res.StatusCode)
		}
	}
}

func TestSchoolSchedulePDF(t *testing.T) {
	p := schoolProfile{schoolIdentity: schoolIdentity{Name: "Sekolah Percontohan", Address: "Jalan Pendidikan", PrincipalName: "Kepala Uji", DeputyName: "Wakil Uji"}}
	p.Logo = schoolImage(t, 72)
	p.Principal = schoolImage(t, 128)
	p.Deputy = schoolImage(t, 150)
	p.Stamp = schoolImage(t, 72)
	start := time.Date(2026, 12, 15, 8, 0, 0, 0, time.FixedZone("WIB", 7*3600))
	rows := []schoolDuty{}
	for i := 1; i <= 32; i++ {
		rows = append(rows, schoolDuty{Start: start, End: start.Add(time.Hour), Wave: "Sesi 1", Exam: "Matematika", Room: fmt.Sprintf("Ruang %02d", i), First: strings.Repeat("Nama Panjang ", 7), Second: "Pengawas Kedua"})
	}
	for _, signed := range []bool{false, true} {
		b, err := renderSchoolSchedule(p, rows, nil, signed)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(b, []byte("%PDF-")) || bytes.Count(b, []byte("/Type /Page\n")) < 2 {
			t.Fatal("missing multipage schedule")
		}
	}
}

func TestSchoolOfficerBindingsAndPublishedCopy(t *testing.T) {
	app, admin, db, cleanup := newAdminTestApp(t, "admin")
	defer cleanup()
	RegisterSchoolRoutes(app, admin)
	session := seedContentGraph(t, db, defaultTenant1Seed("school-duty"))
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	const profile = "/admin/school-profile"
	const list = "/admin/supervisor-schedule"
	const pdf = list + "/pdf"
	request := func(method, path, body string, status int) []byte {
		t.Helper()
		res := doJSON(t, app, method, path, strings.NewReader(body))
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode != status {
			t.Fatalf("got %d want %d: %.150s", res.StatusCode, status, raw)
		}
		return raw
	}
	exec("INSERT INTO tenants(id,slug,name) VALUES(2,'other','Another School')")
	exec(`INSERT INTO teacher_account(id,tenant_id,username,name,password_hash)
 VALUES(1,1,'a','Guru Satu','-'),(2,1,'b','Guru Dua','-'),(3,2,'c','Sekolah Lain','-')`)
	request("PUT", profile, `{"version":0,"name":"Contoh","principal_id":3,"principal_name":"Sekolah Lain"}`, 422)
	request("PUT", profile, `{"version":0,"name":"Contoh","principal_id":1,"principal_name":"Nama salah"}`, 422)
	request("PUT", profile, `{"version":0,"name":"Contoh","principal_id":1,"principal_name":"Guru Satu","deputy_id":2,"deputy_name":"Guru Dua"}`, 200)
	exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", session)
	exec(`INSERT INTO invigilation(tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,teacher1_id,teacher2_id,teacher1_name,teacher2_name,state,created_by)
 SELECT tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,1,2,'Pengawas Pertama','Pengawas Kedua','draft',1 FROM staffing_wave WHERE session_id=?`, session)
	request("GET", pdf, "", 422)
	exec("UPDATE invigilation SET state='published'")
	exec("UPDATE ruang SET nama_ruang='Ruang Pembaruan' WHERE id=1")
	if !bytes.Contains(request("GET", list, "", 200), []byte("Ruang Pembaruan")) {
		t.Fatal("room label must match Jadwal Saya after rename")
	}
	if !bytes.HasPrefix(request("GET", pdf, "", 200), []byte("%PDF-")) {
		t.Fatal("missing unsigned schedule")
	}
	request("POST", pdf, `{"approval":"sign"}`, 422)
	exec("UPDATE school_profiles SET principal_png=?,deputy_png=?,stamp_png=?,version=2 WHERE tenant_id=1", schoolImage(t, 144), schoolImage(t, 132), schoolImage(t, 72))
	var out struct {
		Data struct {
			Revision string
			Duties   []schoolDuty
		}
	}
	const zone = "?zone=Asia%2FJakarta"
	if err := json.Unmarshal(request("GET", list+zone, "", 200), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Data.Duties) != 1 || out.Data.Duties[0].First != "Pengawas Pertama" {
		t.Fatal("incorrect published roster")
	}
	request("POST", pdf+zone, `{"approval":"sign","revision":"stale"}`, 409)
	body := fmt.Sprintf(`{"approval":"sign","revision":%q}`, out.Data.Revision)
	if !bytes.HasPrefix(request("POST", pdf+zone, body, 200), []byte("%PDF-")) {
		t.Fatal("missing signed schedule")
	}
	exec("UPDATE teacher_account SET name='Nama Baru' WHERE id=1")
	request("POST", pdf+zone, body, 422)
	request("PUT", profile, `{"version":2,"name":"Contoh","principal_id":1,"principal_name":"Nama Baru","deputy_id":2,"deputy_name":"Guru Dua"}`, 200)
	var ok bool
	if err := db.QueryRow("SELECT principal_png IS NULL AND deputy_png IS NOT NULL FROM school_profiles WHERE tenant_id=1").Scan(&ok); err != nil || !ok {
		t.Fatal("officer ink did not follow changed binding", err)
	}
	exec("INSERT INTO teacher_account(id,tenant_id,username,name,password_hash,active) VALUES(4,1,'retired','Pengawas Kedua','-',0)")
	exec("UPDATE invigilation SET teacher2_id=4")
	if !bytes.Contains(request("GET", list, "", 200), []byte(`"needs_replacement":true`)) {
		t.Fatal("current room has an inactive teacher")
	}
	request("GET", pdf, "", 422)
	exec("UPDATE exam_session SET status='selesai' WHERE id=?", session)
	request("GET", pdf, "", 200)
	exec("UPDATE invigilation SET state='replaced'")
	request("GET", pdf, "", 422)
}

func TestSchoolCompactSchedule(t *testing.T) {
	p := schoolProfile{schoolIdentity: schoolIdentity{Name: "Sekolah Contoh", Address: "Jalan Pelajar No. 12", PrincipalName: "Kepala Sekolah Contoh", DeputyName: "Wakil Kepala Sekolah Contoh"}}
	rows := []schoolDuty{}
	for i, session := range []int{1, 1, 2, 3, 4} {
		start := time.Date(2026, 12, 14+session, 8, 0, 0, 0, time.FixedZone("WIB", 7*3600))
		rows = append(rows, schoolDuty{Session: session, Start: start, End: start.Add(90 * time.Minute), Wave: "Gelombang Semua Ruang", Exam: "Ujian Akhir Semester", Subject: "Matematika", Room: fmt.Sprintf("Ruang %02d", i+1), First: "Pengawas Pertama, S.Pd.", Second: "Pengawas Kedua, M.Pd."})
	}
	b, err := renderSchoolSchedule(p, rows, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(b, []byte("/Type /Page\n")); n != 1 {
		t.Fatalf("five short rows should fit one page, got %d", n)
	}
}

func TestTeacherCodeRulesAndPublishedSnapshot(t *testing.T) {
	app, admin, database, cleanup := newAdminTestApp(t, "admin")
	defer cleanup()
	tenant := 1
	app.Use(func(c *fiber.Ctx) error { c.Locals("tenant_id", tenant); return c.Next() })
	RegisterStaffingRoutes(app, admin)
	RegisterSchoolRoutes(app, admin)
	if _, err := database.Exec("INSERT INTO tenants(id,slug,name) VALUES(2,'other-school','Sekolah Lain')"); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body string, want int) []byte {
		t.Helper()
		res := doJSON(t, app, method, path, strings.NewReader(body))
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("%s %s got %d want %d: %s", method, path, res.StatusCode, want, raw)
		}
		return raw
	}
	// Lowercase code is normalized to uppercase; same initials can use distinct codes.
	raw1 := call("POST", "/admin/teachers", `{"name":"Budi Santoso","username":"budi.s","code":"bs1","password":"password123"}`, 200)
	if !bytes.Contains(raw1, []byte(`"code":"BS1"`)) {
		t.Fatalf("expected normalized BS1, got %s", raw1)
	}
	call("POST", "/admin/teachers", `{"name":"Bambang Susilo","username":"bambang.s","code":"BS2","password":"password123"}`, 200)
	// Case-insensitive collision within the same school must fail with 409.
	call("POST", "/admin/teachers", `{"name":"Bagas Saputra","username":"bagas.s","code":"bs1","password":"password123"}`, 409)
	// Invalid code lengths / symbols must fail with 400.
	call("POST", "/admin/teachers", `{"name":"Bagas Saputra","username":"bagas.s","code":"A","password":"password123"}`, 400)
	call("POST", "/admin/teachers", `{"name":"Bagas Saputra","username":"bagas.s","code":"AB-1","password":"password123"}`, 400)
	// Legacy/uncoded teacher account is allowed and remains usable.
	call("POST", "/admin/teachers", `{"name":"Guru Lama Tanpa Kode","username":"guru.lama","password":"password123"}`, 200)
	// Another school (tenant 2) may use the same code BS1 without conflict.
	tenant = 2
	call("POST", "/admin/teachers", `{"name":"Budi Sekolah Lain","username":"budi.s","code":"bs1","password":"password123"}`, 200)
	tenant = 1

	// Publish a schedule with BS1 and BS2, then edit BS1's code to NX1 -> published snapshot stays BS1.
	seed := defaultTenant1Seed("code-snap")
	sid := seedContentGraph(t, database, seed)
	if _, err := database.Exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sid); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec("UPDATE exam_session SET waktu_mulai=datetime('now','+1 day'),waktu_selesai=datetime('now','+1 day','+2 hours'),status='terjadwal' WHERE id=?", sid); err != nil {
		t.Fatal(err)
	}
	call("PUT", "/admin/staffing", fmt.Sprintf(`{"session_id":%d,"publish":true,"rooms":[{"room_id":1,"teacher1_id":1,"teacher2_id":2}]}`, sid), 200)
	// Assign guru 3 (uncoded) as piket; assigning guru 1 (already supervising room) must fail 409.
	call("PUT", "/admin/supervisor-schedule/piket", fmt.Sprintf(`{"session_id":%d,"teacher1_id":1}`, sid), 409)
	call("PUT", "/admin/supervisor-schedule/piket", fmt.Sprintf(`{"session_id":%d,"teacher1_id":3}`, sid), 200)

	// Change teacher 1 code from BS1 -> NX1 after publication.
	call("PUT", "/admin/teachers/1", `{"name":"Budi Santoso","username":"budi.s","code":"NX1","active":true,"version":0}`, 200)
	schedRaw := call("GET", "/admin/supervisor-schedule", "", 200)
	if !bytes.Contains(schedRaw, []byte(`"first_code":"BS1"`)) || bytes.Contains(schedRaw, []byte(`"first_code":"NX1"`)) {
		t.Fatalf("published snapshot code must remain BS1 after teacher edit: %s", schedRaw)
	}
	if !bytes.Contains(schedRaw, []byte(`"missing_codes":["Guru Lama Tanpa Kode"]`)) {
		t.Fatalf("uncoded piket teacher must be flagged in missing_codes: %s", schedRaw)
	}
	// Reserved published code BS1 cannot be claimed by another teacher in the same school,
	// even after teacher 1 changed code to NX1 or became inactive.
	call("POST", "/admin/teachers", `{"name":"Guru Baru","username":"guru.baru","code":"BS1","password":"password123"}`, 409)
	call("PUT", "/admin/teachers/1", `{"name":"Budi Santoso","username":"budi.s","code":"NX1","active":false,"version":1}`, 200)
	call("POST", "/admin/teachers", `{"name":"Guru Baru","username":"guru.baru","code":"bs1","password":"password123"}`, 409)
	// Same teacher (id=1) IS allowed to reclaim their own previously published code BS1.
	call("PUT", "/admin/teachers/1", `{"name":"Budi Santoso","username":"budi.s","code":"BS1","active":true,"version":2}`, 200)
	// Another school (tenant 2) is unaffected and can still use codes independently.
	tenant = 2
	call("POST", "/admin/teachers", `{"name":"Guru Sekolah Lain","username":"guru.lain2","code":"NX1","password":"password123"}`, 200)
	tenant = 1

	extractID := func(raw []byte) int {
		t.Helper()
		var env struct {
			Data struct {
				ID int `json:"id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &env); err != nil || env.Data.ID <= 0 {
			t.Fatalf("failed to extract teacher id from %s: %v", raw, err)
		}
		return env.Data.ID
	}

	// Piket code reservation: assign a coded teacher (PK9) as piket, change their code to PK8,
	// then ensure another teacher in tenant 1 cannot steal PK9.
	piketTeacherID := extractID(call("POST", "/admin/teachers", `{"name":"Petugas Piket","username":"piket.a","code":"PK9","password":"password123"}`, 200))
	call("PUT", "/admin/supervisor-schedule/piket", fmt.Sprintf(`{"session_id":%d,"teacher1_id":%d}`, sid, piketTeacherID), 200)
	call("PUT", fmt.Sprintf("/admin/teachers/%d", piketTeacherID), `{"name":"Petugas Piket","username":"piket.a","code":"PK8","active":true,"version":0}`, 200)
	call("POST", "/admin/teachers", `{"name":"Pencuri Kode Piket","username":"piket.b","code":"PK9","password":"password123"}`, 409)

	// Clear piket cleanly.
	call("PUT", "/admin/supervisor-schedule/piket", fmt.Sprintf(`{"session_id":%d,"teacher1_id":0,"teacher2_id":0}`, sid), 200)

	// Manual staffing replacement consistency across PDF preview and Jadwal Saya (readStaffing).
	subTeacherID := extractID(call("POST", "/admin/teachers", `{"name":"Pengganti Resmi","username":"pengganti.a","code":"PG1","password":"password123"}`, 200))
	var oldInvID int
	if err := database.QueryRow("SELECT id FROM invigilation WHERE session_id=? AND room_id=1 AND state='published'", sid).Scan(&oldInvID); err != nil {
		t.Fatal(err)
	}
	call("PUT", "/admin/staffing", fmt.Sprintf(`{"session_id":%d,"publish":true,"reason":"Penggantian manual","rooms":[{"id":%d,"room_id":1,"teacher1_id":%d,"teacher2_id":2}]}`, sid, oldInvID, subTeacherID), 200)
	// Teacher 1 no longer has the duty in Jadwal Saya; subTeacherID now has it.
	t1Rooms, err := readStaffing(database, 1, 0, 1)
	if err != nil || len(t1Rooms) != 0 {
		t.Fatalf("replaced teacher 1 must not see room in Jadwal Saya, got %+v %v", t1Rooms, err)
	}
	tSubRooms, err := readStaffing(database, 1, 0, subTeacherID)
	if err != nil || len(tSubRooms) != 1 || tSubRooms[0].Code1 != "PG1" {
		t.Fatalf("new teacher %d must see room in Jadwal Saya with PG1, got %+v %v", subTeacherID, tSubRooms, err)
	}
	updatedSched := call("GET", "/admin/supervisor-schedule", "", 200)
	if !bytes.Contains(updatedSched, []byte(`"first_code":"PG1"`)) || !bytes.Contains(updatedSched, []byte(`"Pengganti Resmi"`)) {
		t.Fatalf("schedule preview must reflect published manual change: %s", updatedSched)
	}
}

func TestSchoolOfficialTimezonesAndDayCrossover(t *testing.T) {
	app, admin, database, cleanup := newAdminTestApp(t, "admin")
	defer cleanup()
	RegisterSchoolRoutes(app, admin)
	RegisterStaffingRoutes(app, admin)

	call := func(method, path, body string, want int) []byte {
		t.Helper()
		res := doJSON(t, app, method, path, strings.NewReader(body))
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("%s %s got %d want %d: %s", method, path, res.StatusCode, want, raw)
		}
		return raw
	}

	// Reject unsupported timezone.
	call("PUT", "/admin/school-profile", `{"version":0,"name":"SMA Zona Uji","timezone":"America/New_York"}`, 422)

	// Force process local timezone to UTC during test to prove output depends ONLY
	// on the official school timezone, never on host/device local settings.
	origLocal := time.Local
	time.Local = time.UTC
	defer func() { time.Local = origLocal }()

	// 2026-12-16T16:30:00Z -> 23:30 WIB (16 Dec) / 00:30 WITA (17 Dec) / 01:30 WIT (17 Dec).
	utcStart := time.Date(2026, 12, 16, 16, 30, 0, 0, time.UTC)
	utcEnd := utcStart.Add(90 * time.Minute) // 18:00Z -> 01:00 WIB (17 Dec) / 02:00 WITA (17 Dec) / 03:00 WIT (17 Dec).

	if got := documentScheduleIn(utcStart, utcEnd, "Asia/Jakarta"); !strings.Contains(got, "16 Desember 2026 23.30 WIB") || !strings.Contains(got, "17 Desember 2026 01.00 WIB") {
		t.Fatalf("WIB crossover mismatch: %q", got)
	}
	if got := documentScheduleIn(utcStart, utcEnd, "Asia/Makassar"); !strings.Contains(got, "17 Desember 2026") || !strings.Contains(got, "00.30–02.00 WITA") {
		t.Fatalf("WITA conversion mismatch: %q", got)
	}
	if got := documentScheduleIn(utcStart, utcEnd, "Asia/Jayapura"); !strings.Contains(got, "17 Desember 2026") || !strings.Contains(got, "01.30–03.00 WIT") {
		t.Fatalf("WIT conversion mismatch: %q", got)
	}

	// Publishing requires an unexpired wave. Repeat the same midnight crossover
	// next year, keeping the fixed 2026 document examples independent of today.
	waveYear := time.Now().UTC().Year() + 1
	waveStart := time.Date(waveYear, time.December, 16, 16, 30, 0, 0, time.UTC)
	waveEnd := waveStart.Add(90 * time.Minute)
	seed := defaultTenant1Seed("tz-crossover")
	sid := seedContentGraph(t, database, seed)
	if _, err := database.Exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sid); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec("UPDATE ruang SET nama_ruang='Ruang 1' WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec("INSERT INTO ruang(id,tenant_id,nama_ruang) VALUES(2,1,'Ruang 2'),(10,1,'Ruang 10')"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,1),(?,2),(?,10)", sid, sid, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec("UPDATE exam_session SET waktu_mulai=?,waktu_selesai=?,status='terjadwal' WHERE id=?", waveStart.Format(time.RFC3339), waveEnd.Format(time.RFC3339), sid); err != nil {
		t.Fatal(err)
	}
	// Verify natural room ordering in GET /admin/staffing: Ruang 1, Ruang 2, Ruang 10 (not Ruang 1, Ruang 10, Ruang 2).
	staffingRaw := call("GET", "/admin/staffing", "", 200)
	idx1 := bytes.Index(staffingRaw, []byte(`"Ruang 1"`))
	idx2 := bytes.Index(staffingRaw, []byte(`"Ruang 2"`))
	idx10 := bytes.Index(staffingRaw, []byte(`"Ruang 10"`))
	if !(idx1 > 0 && idx2 > idx1 && idx10 > idx2) {
		t.Fatalf("rooms in /admin/staffing must sort naturally (1, 2, 10), got indices %d %d %d", idx1, idx2, idx10)
	}

	for i := 1; i <= 6; i++ {
		call("POST", "/admin/teachers", fmt.Sprintf(`{"name":"Guru Z%d","username":"gz%d","code":"Z%02d","password":"password123"}`, i, i, i), 200)
	}
	call("PUT", "/admin/staffing", fmt.Sprintf(`{"session_id":%d,"publish":true,"rooms":[{"room_id":1,"teacher1_id":1,"teacher2_id":2},{"room_id":2,"teacher1_id":3,"teacher2_id":4},{"room_id":10,"teacher1_id":5,"teacher2_id":6}]}`, sid), 200)

	// Switch school official timezone across WIB -> WITA -> WIT and verify default /admin/supervisor-schedule date follows school timezone (no ?zone query).
	cases := []struct {
		ver      int
		tz       string
		wantDate string
		wantZone string
	}{
		{0, "Asia/Jakarta", fmt.Sprintf("%04d-12-16", waveYear), "WIB"},
		{1, "Asia/Makassar", fmt.Sprintf("%04d-12-17", waveYear), "WITA"},
		{2, "Asia/Jayapura", fmt.Sprintf("%04d-12-17", waveYear), "WIT"},
	}
	for _, tc := range cases {
		call("PUT", "/admin/school-profile", fmt.Sprintf(`{"version":%d,"name":"SMA Zona Uji","timezone":%q}`, tc.ver, tc.tz), 200)
		raw := call("GET", "/admin/supervisor-schedule", "", 200)
		if !bytes.Contains(raw, []byte(`"date":"`+tc.wantDate+`"`)) {
			t.Fatalf("tz=%s expected converted date %s, got %s", tc.tz, tc.wantDate, raw)
		}
		if pdf := call("GET", "/admin/supervisor-schedule/pdf", "", 200); !bytes.HasPrefix(pdf, []byte("%PDF-")) {
			t.Fatalf("tz=%s expected PDF", tc.tz)
		}
		// Paper Berita Acara must carry single school zone (never combined WIB/WITA/WIT).
		snap := documentSnapshot{
			documentWave: documentWave{School: "SMA Zona Uji", Room: "Ruang 1", Wave: "Sesi 1", Exam: "PAS", Subject: "MTK", Start: utcStart, End: utcEnd},
			Timezone:     tc.tz,
			Schedule:     documentScheduleIn(utcStart, utcEnd, tc.tz),
			Kind:         "report",
			paper:        true,
		}
		if b, err := renderExamDocument(snap, utcStart, nil, nil); err != nil || !bytes.HasPrefix(b, []byte("%PDF-")) {
			t.Fatalf("tz=%s paper report PDF failed: %v", tc.tz, err)
		}
	}
}

func TestTeacherScheduleIncludesPiketWithoutRoomAssignment(t *testing.T) {
	app, admin, database, cleanup := newAdminTestApp(t, "teacher")
	defer cleanup()
	user := 3
	app.Use(func(c *fiber.Ctx) error { c.Locals("user_id", user); return c.Next() })
	app.Get("/teacher/schedule", MySchedule)
	app.Get("/supervisor/cockpit", StaffingAccess(false), GetSupervisorCockpit)
	RegisterSchoolRoutes(app, admin)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := database.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	sid := seedContentGraph(t, database, defaultTenant1Seed("piket-personal"))
	exec("INSERT INTO exam_session_kelas(session_id,kelas_id) VALUES(?,1)", sid)
	exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,1)", sid)
	exec("INSERT INTO teacher_account(id,tenant_id,username,password_hash,name) VALUES(3,1,'piket.a','-','Guru Piket A'),(4,1,'piket.b','-','Guru Piket B')")
	exec("INSERT INTO invigilation_piket(tenant_id,session_id,teacher1_id,teacher2_id,teacher1_name,teacher2_name,updated_by) VALUES(1,?,3,4,'Guru Piket A','Guru Piket B',1)", sid)
	fetch := func(expected int) {
		t.Helper()
		r := doJSON(t, app, "GET", "/teacher/schedule", nil)
		defer r.Body.Close()
		var out struct {
			Data struct {
				Rooms []staffRoom `json:"rooms"`
				Piket []struct {
					Session int    `json:"session_id"`
					Name1   string `json:"teacher1_name"`
				} `json:"piket"`
			} `json:"data"`
		}
		if err := json.NewDecoder(r.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		if r.StatusCode != 200 || len(out.Data.Rooms) != 0 || len(out.Data.Piket) != expected {
			t.Fatalf("unexpected personal duties: %+v, status %d", out.Data, r.StatusCode)
		}
		if expected > 0 && out.Data.Piket[0].Session != sid {
			t.Fatal("wrong session")
		}
	}
	// Twenty rooms from the same wave must not duplicate the personal piket row.
	for room := 2; room <= 20; room++ {
		exec("INSERT INTO ruang(id,tenant_id,nama_ruang) VALUES(?,1,?)", room, fmt.Sprintf("Ruang %d", room))
		exec("INSERT INTO exam_session_ruang(session_id,ruang_id) VALUES(?,?)", sid, room)
		for slot := 0; slot < 2; slot++ {
			id := 100 + room*2 + slot
			name := fmt.Sprintf("Pengawas %d", id)
			exec("INSERT INTO teacher_account(id,tenant_id,username,password_hash,name) VALUES(?,1,?,'-',?)", id, fmt.Sprintf("guru.%d", id), name)
		}
	}
	fetch(0)
	publishTestDuty(t, database, sid)
	exec(`INSERT INTO invigilation(tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,teacher1_id,teacher2_id,teacher1_name,teacher2_name,state,created_by)
 SELECT tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,
        100+room_id*2,101+room_id*2,'Guru 1','Guru 2','published',1
 FROM staffing_wave WHERE room_id>1 AND session_id=?`, sid)
	fetch(1)
	r := doJSON(t, app, "GET", "/supervisor/cockpit", nil)
	r.Body.Close()
	if r.StatusCode != 403 {
		t.Fatalf("piket is not a room assignment: %d", r.StatusCode)
	}
	exec("UPDATE invigilation_piket SET teacher1_id=4, teacher2_id=NULL, teacher1_name='Guru Piket B', teacher2_name='' WHERE tenant_id=1 AND session_id=?", sid)
	fetch(0)
	user = 4
	fetch(1)
}
