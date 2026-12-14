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
	for _, route := range []string{"GET /admin/school-profile", "PUT /admin/school-profile", "POST /admin/school-profile/stamp", "DELETE /admin/school-profile/stamp", "GET /admin/supervisor-schedule", "GET /admin/supervisor-schedule/pdf", "POST /admin/supervisor-schedule/pdf"} {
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
		b, err := renderSchoolSchedule(p, rows, signed)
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
	b, err := renderSchoolSchedule(p, rows, false)
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(b, []byte("/Type /Page\n")); n != 1 {
		t.Fatalf("five short rows should fit one page, got %d", n)
	}
}
