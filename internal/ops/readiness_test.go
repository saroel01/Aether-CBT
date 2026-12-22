package ops

import (
	"path/filepath"
	"testing"

	"github.com/saroel01/aether-cbt/internal/db"
)

func TestCheckExamReadiness(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cbt_aether.db")

	// Before DB exists.
	r, err := CheckExamReadiness(dbPath)
	if err != nil {
		t.Fatalf("CheckExamReadiness missing db: %v", err)
	}
	if r.DatabaseExists || r.StudentCount != 0 || len(r.Sessions) != 0 {
		t.Fatalf("expected empty readiness for missing db, got %+v", r)
	}

	if err := db.Connect(dbPath, db.DefaultPoolConfig()); err != nil {
		t.Fatalf("db.Connect: %v", err)
	}
	if err := db.RunMigrations(db.DB, ""); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	for _, stmt := range []string{
		`INSERT INTO kelas (id, tenant_id, nama_kelas, tingkat) VALUES (1, 1, 'XII IPA 1', 'XII')`,
		`INSERT INTO ruang (id, tenant_id, nama_ruang) VALUES (1, 1, 'Lab 1')`,
		`INSERT INTO mapel (id, tenant_id, nama_mapel, kode_mapel) VALUES (1, 1, 'Fisika', 'FIS')`,
		`INSERT INTO peserta (id, tenant_id, no_id, password, nama_peserta, kelas_id, ruang_id) VALUES (1, 1, '2026001', 'hash', 'Budi', 1, 1)`,
		`INSERT INTO soal_package (id, tenant_id, nama, package_uuid, entry_path) VALUES (1, 1, 'Paket Fisika', 'uuid-1', 'index.html')`,
		`INSERT INTO exam (id, tenant_id, mapel_id, soal_package_id, nama) VALUES (1, 1, 1, 1, 'UAS Fisika')`,
		`INSERT INTO exam_session (id, tenant_id, exam_id, nama, waktu_mulai, waktu_selesai, token, status) VALUES (1, 1, 1, 'Sesi 1', '2026-12-03 08:00:00', '2026-12-03 10:00:00', 'ABCDEF', 'aktif')`,
	} {
		if _, err := db.DB.Exec(stmt); err != nil {
			t.Fatalf("seed %q: %v", stmt, err)
		}
	}
	_ = db.Close()

	r, err = CheckExamReadiness(dbPath)
	if err != nil {
		t.Fatalf("CheckExamReadiness seeded: %v", err)
	}
	if !r.DatabaseExists || r.StudentCount != 1 || r.SoalPackageCount != 1 || r.ActiveCount != 1 {
		t.Fatalf("unexpected readiness counts: %+v", r)
	}
	if len(r.Sessions) != 1 || r.Sessions[0].Token != "ABCDEF" || r.Sessions[0].SubjectName != "Fisika" {
		t.Fatalf("unexpected sessions: %+v", r.Sessions)
	}
	// Session 1 has no linked classes yet, so ReadyActiveCount must be 0 and blockingReasons populated.
	if r.SessionsMissingClasses != 1 || r.ReadyActiveCount != 0 {
		t.Fatalf("expected missing classes detected, got %+v", r)
	}
}

func TestCheckExamReadiness_DetectsUnlinkedPackageAndClasses(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cbt_aether.db")
	if err := db.Connect(dbPath, db.DefaultPoolConfig()); err != nil {
		t.Fatalf("db.Connect: %v", err)
	}
	if err := db.RunMigrations(db.DB, ""); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	for _, stmt := range []string{
		`INSERT INTO kelas (id, tenant_id, nama_kelas, tingkat) VALUES (1, 1, 'XII IPA 1', 'XII')`,
		`INSERT INTO ruang (id, tenant_id, nama_ruang) VALUES (1, 1, 'Lab 1')`,
		`INSERT INTO mapel (id, tenant_id, nama_mapel, kode_mapel) VALUES (1, 1, 'Matematika', 'MTK')`,
		`INSERT INTO peserta (id, tenant_id, no_id, password, nama_peserta, kelas_id, ruang_id) VALUES (1, 1, '2026001', 'hash', 'Budi', 1, 1)`,
		`INSERT INTO soal_package (id, tenant_id, nama, package_uuid, entry_path) VALUES (1, 1, 'Paket MTK', 'uuid-mtk', 'index.html')`,
		// Exam 1 has NO package
		`INSERT INTO exam (id, tenant_id, mapel_id, soal_package_id, nama) VALUES (1, 1, 1, NULL, 'UAS Tanpa Paket')`,
		`INSERT INTO exam_session (id, tenant_id, exam_id, nama, waktu_mulai, waktu_selesai, token, status) VALUES (1, 1, 1, 'Sesi A', '2026-12-03 08:00:00', '2026-12-03 10:00:00', 'ABCDEF', 'aktif')`,
		// Exam 2 has package + linked class
		`INSERT INTO exam (id, tenant_id, mapel_id, soal_package_id, nama) VALUES (2, 1, 1, 1, 'UAS Matematika')`,
		`INSERT INTO exam_session (id, tenant_id, exam_id, nama, waktu_mulai, waktu_selesai, token, status) VALUES (2, 1, 2, 'Sesi B', '2026-12-03 10:30:00', '2026-12-03 12:30:00', 'GHJKLM', 'aktif')`,
		`INSERT INTO exam_session_kelas (session_id, kelas_id) VALUES (2, 1)`,
	} {
		if _, err := db.DB.Exec(stmt); err != nil {
			t.Fatalf("seed %q: %v", stmt, err)
		}
	}
	_ = db.Close()

	r, err := CheckExamReadiness(dbPath)
	if err != nil {
		t.Fatalf("CheckExamReadiness: %v", err)
	}
	if r.SessionsMissingPackage != 1 {
		t.Errorf("SessionsMissingPackage = %d, want 1", r.SessionsMissingPackage)
	}
	if r.SessionsMissingClasses != 1 {
		t.Errorf("SessionsMissingClasses = %d, want 1", r.SessionsMissingClasses)
	}
	if r.ReadyActiveCount != 1 {
		t.Errorf("ReadyActiveCount = %d, want 1", r.ReadyActiveCount)
	}
	if len(r.BlockingReasons) < 2 {
		t.Errorf("expected >= 2 blocking reasons, got %v", r.BlockingReasons)
	}
}

func TestReadinessCountsEverySessionAndExcludesArchivedLinks(t *testing.T) {
	p := filepath.Join(t.TempDir(), "exam.db")
	if err := db.Connect(p, db.DefaultPoolConfig()); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.RunMigrations(db.DB, ""); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"INSERT INTO kelas (id, tenant_id, nama_kelas, tingkat) VALUES (1, 1, 'XI 1', 'XI')",
		"INSERT INTO mapel (id, tenant_id, nama_mapel, kode_mapel) VALUES (1, 1, 'Kimia', 'KIM')",
		"INSERT INTO soal_package (id, tenant_id, nama, package_uuid, entry_path) VALUES (1, 1, 'Paket Kimia', 'uuid-1', 'index.html')",
		"INSERT INTO exam (id, tenant_id, mapel_id, soal_package_id, nama) VALUES (1, 1, 1, 1, 'Kimia')",
		"WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<21) INSERT INTO exam_session (id, tenant_id, exam_id, nama, waktu_mulai, waktu_selesai, token, status) SELECT i, 1, 1, 'Sesi '||i, '2026-12-03 08:00:00', '2026-12-03 10:00:00', printf('%06d', i), 'aktif' FROM n",
		"INSERT INTO exam_session_kelas (session_id, kelas_id) SELECT id, 1 FROM exam_session WHERE id < 21",
	} {
		if _, err := db.DB.Exec(sql); err != nil {
			t.Fatal(err)
		}
	}
	r, err := CheckExamReadiness(p)
	if err != nil || r.SessionsMissingClasses != 1 || r.ReadyActiveCount != 20 || len(r.Sessions) != 21 {
		t.Fatalf("incomplete session totals: %+v, %v", r, err)
	}
	if _, err := db.DB.Exec("UPDATE kelas SET deleted_at=CURRENT_TIMESTAMP; UPDATE soal_package SET deleted_at=CURRENT_TIMESTAMP"); err != nil {
		t.Fatal(err)
	}
	r, err = CheckExamReadiness(p)
	if err != nil || r.SessionsMissingClasses != 21 || r.SessionsMissingPackage != 21 || r.ReadyActiveCount != 0 {
		t.Fatalf("archived links counted as active: %+v, %v", r, err)
	}
}

func TestReadinessListsMakeupSittingOnce(t *testing.T) {
	p := filepath.Join(t.TempDir(), "exam.db")
	if err := db.Connect(p, db.DefaultPoolConfig()); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.RunMigrations(db.DB, ""); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"INSERT INTO mapel (id, tenant_id, nama_mapel, kode_mapel) VALUES (1, 1, 'Kimia', 'KIM')",
		"INSERT INTO exam (id, tenant_id, mapel_id, nama) VALUES (1, 1, 1, 'Kimia XII')",
		// The first session of the sitting is already finished; the other two are still open.
		"INSERT INTO exam_session (id, tenant_id, exam_id, nama, waktu_mulai, waktu_selesai, token, status, susulan_id) VALUES (1, 1, 1, 'Susulan', '2026-12-03 08:00:00', '2026-12-03 10:00:00', 'ABCDEF', 'selesai', 1)",
		"INSERT INTO exam_session (id, tenant_id, exam_id, nama, waktu_mulai, waktu_selesai, token, status, susulan_id) VALUES (2, 1, 1, 'Susulan', '2026-12-03 08:00:00', '2026-12-03 10:00:00', 'ABCDEF', 'aktif', 1), (3, 1, 1, 'Susulan', '2026-12-03 08:00:00', '2026-12-03 10:00:00', 'ABCDEF', 'aktif', 1)",
	} {
		if _, err := db.DB.Exec(sql); err != nil {
			t.Fatal(err)
		}
	}
	r, err := CheckExamReadiness(p)
	if err != nil || len(r.Sessions) != 1 || r.Sessions[0].ExamName != "Ujian susulan" || r.Sessions[0].Token != "ABCDEF" {
		t.Fatalf("makeup sitting not listed once: %+v, %v", r.Sessions, err)
	}
}
