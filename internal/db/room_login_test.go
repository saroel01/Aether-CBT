package db

import (
	"strings"
	"testing"
)

func TestRetireRoomLoginMigration(t *testing.T) {
	d, cleanup := newTestDB(t)
	defer cleanup()
	d.SetMaxOpenConns(1)
	exec := func(q string) {
		t.Helper()
		if _, err := d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE TABLE schema_migrations(version TEXT PRIMARY KEY)")
	files, err := loadMigrationFiles("")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.name >= "055" {
			break
		}
		if err := applyMigrationFile(d, f); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT OR IGNORE INTO tenants(id,slug,name) VALUES(1,'demo','Test')")
	exec("INSERT INTO ruang(id,tenant_id,nama_ruang,username,password_hash) VALUES(7,1,'A','r','-'),(8,1,'B','q','-'),(20,1,'C','p','-')")
	exec("DELETE FROM ruang WHERE id=20")
	exec("UPDATE ruang SET deleted_at=CURRENT_TIMESTAMP WHERE id=8")
	exec("INSERT INTO peserta(id,tenant_id,no_id,nama_peserta,password,ruang_id) VALUES(1,1,'test','Test','-',7)")
	exec("INSERT INTO users(tenant_id,username,role,password_hash) VALUES(1,'old','supervisor','-'),(1,'staff','admin','-')")
	exec("INSERT INTO teacher_account(id,tenant_id,username,name,password_hash) VALUES(7,1,'teacher','A','-')")
	// A faulty upgrade must roll back data, table definitions, version and PRAGMAs.
	for _, mf := range files {
		if mf.name != retireRoomLogin {
			continue
		}
		mf.content = append(mf.content, []byte("; UPDATE peserta SET ruang_id=999999 WHERE id=1;")...)
		if err := applyMigrationFile(d, mf); err == nil || !strings.Contains(err.Error(), "new foreign key violations") {
			t.Fatalf("expected reference check failure, got: %v", err)
		}
		if !tableHasColumn(t, d, "ruang", "username") || !tableHasColumn(t, d, "users", "ruang_id") {
			t.Fatal("schema not rolled back")
		}
		var n int
		if err := d.QueryRow("SELECT COUNT(*) FROM schema_migrations WHERE version=?", mf.name).Scan(&n); err != nil || n != 0 {
			t.Fatal("failed migration recorded", err)
		}
		if err := d.QueryRow("PRAGMA legacy_alter_table").Scan(&n); err != nil || n != 0 {
			t.Fatal("legacy_alter_table not restored", err)
		}
		if err := VerifyPragmas(d); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := RunMigrations(d, ""); err != nil {
			t.Fatal(err)
		}
		if err := VerifyPragmas(d); err != nil {
			t.Fatal(err)
		}
	}
	for _, col := range []string{"username", "password_hash", "token_version"} {
		if tableHasColumn(t, d, "ruang", col) {
			t.Fatalf("room column %s remains", col)
		}
	}
	exec("INSERT INTO ruang(tenant_id,nama_ruang) VALUES(1,'D')")
	for _, q := range []string{
		"SELECT COUNT(*) FROM ruang WHERE nama_ruang='D' AND id>20",
		"SELECT COUNT(*) FROM ruang WHERE nama_ruang='B' AND id=8 AND deleted_at IS NOT NULL",
		"SELECT COUNT(*) FROM peserta p JOIN ruang r ON r.id=p.ruang_id WHERE r.id=7 AND r.nama_ruang='A'",
		"SELECT COUNT(*) FROM users WHERE username='staff' AND is_active=1 AND deleted_at IS NULL",
		"SELECT COUNT(*) FROM users WHERE username='old' AND is_active=0 AND deleted_at IS NOT NULL AND password_hash=''",
		"SELECT COUNT(*) FROM teacher_account WHERE id=7 AND active=1",
		"SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name='handoff_scope_ruang_update'",
		"SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name='handoff_scope_ruang_delete'",
	} {
		var n int
		if err := d.QueryRow(q).Scan(&n); err != nil || n != 1 {
			t.Fatalf("%s: got %d (%v)", q, n, err)
		}
	}
	exec("SELECT * FROM published_staffing LIMIT 0")
	if _, err := d.Exec("UPDATE users SET is_active=1 WHERE username='old'"); err == nil {
		t.Fatal("reactivated a retired account")
	}
	if bad := foreignKeyCheckViolations(t, d); len(bad) > 0 {
		t.Fatal(bad)
	}
}
