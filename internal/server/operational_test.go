package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/utils"
)

func startOperationalTest(t *testing.T) (*Engine, string, string) {
	t.Helper()
	t.Setenv("ENV", "production")
	t.Setenv("DEFAULT_TENANT_ID", "")
	cfg := testServerConfig(t, "0")
	cfg.Environment = "production"
	cfg.CORSAllowedOrigins = "https://exam.example.test"
	e := NewEngine()
	if err := e.Start(t.Context(), Options{Config: cfg}); err != nil {
		t.Fatalf("start operational engine: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := e.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	return e, fmt.Sprintf("http://127.0.0.1:%d", e.Status().Port), cfg.SoalDir
}

func TestReadinessDetectsUnavailablePackageStorage(t *testing.T) {
	_, base, soalDir := startOperationalTest(t)
	client := &http.Client{Timeout: 2 * time.Second}
	expect := func(path string, code int, status string) {
		t.Helper()
		resp, err := client.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var body map[string]string
		err = json.NewDecoder(resp.Body).Decode(&body)
		if resp.StatusCode != code || err != nil || len(body) != 1 || body["status"] != status {
			t.Fatalf("GET %s: status %d body %v error %v; want %d %s", path, resp.StatusCode, body, err, code, status)
		}
		if path == "/api/ready" && resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatal("readiness must not be cached")
		}
	}
	expect("/api/ready", 200, "ready")
	if err := os.Rename(soalDir, soalDir+"-unavailable"); err != nil {
		t.Fatal(err)
	}
	expect("/api/ready", 503, "not_ready")
	expect("/api/health", 200, "ok")
	if err := os.Rename(soalDir+"-unavailable", soalDir); err != nil {
		t.Fatal(err)
	}
	expect("/api/ready", 200, "ready")
}

func TestSharedNATStudentAllowancePreservesStaffAndAccountLimits(t *testing.T) {
	for _, tc := range []struct {
		name      string
		setting   string
		studentOK int
	}{
		{"existing shared bucket", "", 1},
		{"separate student bucket", "5", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AUTH_RATE_LIMIT_PER_MIN", "2")
			t.Setenv("AUTH_IP_RATE_LIMIT_PER_MIN", "2")
			t.Setenv("STUDENT_AUTH_IP_RATE_LIMIT_PER_MIN", tc.setting)
			t.Setenv("TRUSTED_PROXIES", "127.0.0.1")
			_, base, _ := startOperationalTest(t)

			pw, err := utils.HashPassword("Synthetic-only-1000")
			if err != nil {
				t.Fatal(err)
			}
			seed := func(q string, args ...any) {
				t.Helper()
				if _, err := db.DB.Exec(q, args...); err != nil {
					t.Fatal(err)
				}
			}
			seed(`INSERT INTO users (tenant_id, username, password_hash, full_name, role, is_active) VALUES (1, 'testadmin', ?, 'Synthetic Admin', 'admin', 1)`, pw)
			seed(`INSERT INTO mapel (tenant_id, nama_mapel, kode_mapel, durasi_menit) VALUES (1, 'Capacity Test', 'CAP', 90)`)
			seed(`INSERT INTO exam (tenant_id, mapel_id, nama, durasi_menit) SELECT 1, id, 'Capacity Exam', 90 FROM mapel WHERE kode_mapel='CAP'`)
			seed(`INSERT INTO exam_session (tenant_id, exam_id, nama, waktu_mulai, waktu_selesai, token, status)
				SELECT 1, id, 'Capacity Session', datetime('now', '-10 minutes'), datetime('now', '+90 minutes'), 'TEST1', 'aktif' FROM exam WHERE nama='Capacity Exam'`)
			for i := 0; i < 4; i++ {
				seed(`INSERT INTO peserta (tenant_id, no_id, password, nama_peserta) VALUES (1, ?, ?, ?)`, fmt.Sprintf("TEST-%d", i), pw, fmt.Sprintf("Synthetic %d", i))
			}
			seed(`UPDATE settings SET is_exam_active=1 WHERE tenant_id=1`)
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				req, err := http.NewRequestWithContext(r.Context(), r.Method, base+r.URL.Path, r.Body)
				if err != nil {
					t.Error(err)
					w.WriteHeader(500)
					return
				}
				req.Header = r.Header.Clone()
				req.Header.Set("X-Forwarded-For", "192.0.2.40") // one synthetic school NAT
				res, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Error(err)
					w.WriteHeader(500)
					return
				}
				defer res.Body.Close()
				for key, vals := range res.Header {
					for _, val := range vals {
						w.Header().Add(key, val)
					}
				}
				w.WriteHeader(res.StatusCode)
			}))
			defer proxy.Close()
			client := &http.Client{Timeout: 3 * time.Second}
			post := func(path, field, user string, expected int) {
				t.Helper()
				raw, _ := json.Marshal(map[string]string{field: user, "password": "Synthetic-only-1000", "token": "TEST1"})
				req, err := http.NewRequest(http.MethodPost, proxy.URL+"/api/auth/"+path, bytes.NewReader(raw))
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Tenant-ID", "1")
				resp, err := client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				if resp.StatusCode != expected || (expected == 429 && strings.TrimSpace(resp.Header.Get("Retry-After")) == "") {
					t.Fatalf("%s %s: got %d (Retry-After %q), want %d", path, user, resp.StatusCode, resp.Header.Get("Retry-After"), expected)
				}
			}
			post("login", "username", "testadmin", 200)
			for i := 0; i < tc.studentOK; i++ {
				post("student-login", "no_id", fmt.Sprintf("TEST-%d", i), 200)
			}
			if tc.setting == "" {
				post("student-login", "no_id", "TEST-1", 429)
				post("login", "username", "testadmin", 429)
				return
			}
			post("student-login", "no_id", "TEST-0", 200)
			post("student-login", "no_id", "TEST-0", 429)
			post("student-login", "no_id", "TEST-3", 429)
			post("login", "username", "testadmin", 200)
			post("login", "username", "testadmin", 429)
		})
	}
}
