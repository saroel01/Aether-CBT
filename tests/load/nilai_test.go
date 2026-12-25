package main

import (
	"archive/zip"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// Sementara: menjalankan layar ujian dengan paket contoh dan mengambil gambarnya.
func TestNilaiPlayer(t *testing.T) {
	if os.Getenv("AETHER_TEST_CHROME") == "" {
		t.Skip()
	}
	t.Chdir("../..")
	err := runLanReadinessScenario(readinessOptions{concurrency: 1, browserSmoke: func(workDir, baseURL string) error {
		soalDir := filepath.Join(workDir, "data", "soal", "default")
		pk := func(name string) string { return filepath.Join(soalDir, name) }
		if err := unzipTo("docs/bahan-uji/kisi-kisi-ispring/soal-awal-ASLI.zip", pk("pkg-a")); err != nil {
			return err
		}
		for name, src := range map[string]string{"pkg-k": "contoh_soal/KIMIA_XII_UAS_2025 (Published)", "pkg-i": "contoh_soal/INFORMATIKA X (W) (Published)"} {
			b, err := os.ReadFile(filepath.Join(src, "index.html"))
			if err != nil {
				return err
			}
			_ = os.MkdirAll(pk(name), 0o755)
			if err = os.WriteFile(filepath.Join(pk(name), "index.html"), b, 0o644); err != nil {
				return err
			}
			doc, _, err := ispring.ReadDocument(b)
			if err != nil {
				return err
			}
			size := map[string][2]int{}
			for _, q := range doc.Questions {
				for _, m := range q.Media {
					size[doc.Files[m.File]] = [2]int{m.Width, m.Height}
				}
			}
			j, _ := json.Marshal(size)
			c := exec.Command("python3", "tests/nilai/gambar.py", pk(name))
			in, _ := c.StdinPipe()
			c.Stderr = os.Stderr
			if err = c.Start(); err != nil {
				return err
			}
			_, _ = in.Write(j)
			_ = in.Close()
			if err = c.Wait(); err != nil {
				return err
			}
		}
		d, err := sql.Open("sqlite", db.DSN(filepath.Join(workDir, "data", "cbt_aether.db")))
		if err != nil {
			return err
		}
		pw, _ := utils.HashPassword("siswa123")
		now := time.Now().UTC()
		f := "2006-01-02 15:04:05"
		var errs []error
		x := func(q string, a ...any) {
			if _, e := d.Exec(q, a...); e != nil {
				errs = append(errs, fmt.Errorf("%s: %w", q[:40], e))
			}
		}
		id := 1
		for _, e := range []struct {
			pkg, name, token string
			min              int
		}{{"pkg-a", "Air dan perubahan wujud", "AAA357", 90}, {"pkg-k", "Kimia XII", "KKK357", 90}, {"pkg-i", "Informatika X", "JJJ357", 90},
			{"pkg-a", "Ujian 10 menit", "BBB357", 10}, {"pkg-k", "Ujian 5 menit", "CCC357", 5}, {"pkg-a", "Ujian 1 menit", "DDD357", 1}} {
			id++
			b, _ := os.ReadFile(filepath.Join(pk(e.pkg), "index.html"))
			key, _ := ispring.ExtractAnswerKey(b)
			kj, _ := json.Marshal(key)
			gj, _ := json.Marshal(ispring.SummarizeKey(key))
			x(`INSERT OR IGNORE INTO soal_package (id, tenant_id, nama, package_uuid, entry_path, total_size, answer_key, answer_key_status, client_key_exposure, grading_summary_json) VALUES (?, 1, ?, ?, 'index.html', 65536, ?, 'full', 'server_only', ?)`, id, e.name, e.pkg, string(kj), string(gj))
			x(`INSERT INTO exam (id, tenant_id, mapel_id, soal_package_id, nama, durasi_menit) VALUES (?, 1, 1, (SELECT id FROM soal_package WHERE package_uuid=?), ?, ?)`, id, e.pkg, e.name, e.min)
			x(`INSERT INTO exam_session (id, tenant_id, exam_id, nama, waktu_mulai, waktu_selesai, token, status, key_exposure_policy) VALUES (?, 1, ?, ?, ?, ?, ?, 'aktif', 'allow_legacy_embedded')`,
				id, id, e.name, now.Add(-10*time.Minute).Format(f), now.Add(120*time.Minute).Format(f), e.token)
			x(`INSERT OR IGNORE INTO exam_session_kelas (session_id, kelas_id) VALUES (?, 1)`, id)
			x(`INSERT OR IGNORE INTO exam_session_ruang (session_id, ruang_id) VALUES (?, 1)`, id)
		}
		for i := 2; i <= 30; i++ {
			x(`INSERT INTO peserta (tenant_id, no_id, password, nama_peserta, kelas_id, ruang_id) VALUES (1, ?, ?, ?, 1, 1)`, fmt.Sprintf("LT%04d", i), pw, fmt.Sprintf("Siswa Contoh %d", i))
		}
		d.Close()
		for _, e := range errs {
			fmt.Println("SEED", e)
		}
		cmd := exec.CommandContext(t.Context(), "python3", "tests/nilai/nilai.py", baseURL)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		return cmd.Run()
	}})
	if err != nil {
		t.Fatal(err)
	}
}

func unzipTo(src, dst string) error {
	z, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, f := range z.File {
		if f.FileInfo().IsDir() || !filepath.IsLocal(f.Name) {
			continue
		}
		p := filepath.Join(dst, f.Name)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		r, err := f.Open()
		if err != nil {
			return err
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			return err
		}
		if err = os.WriteFile(p, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}
