package db

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPlacementUpgradeDoesNotBackfill(t *testing.T) {
	db, closeDB := newTestDB(t)
	defer closeDB()
	before := t.TempDir()
	files, err := loadMigrationFiles("")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file.name >= "056_" {
			break
		}
		if err := os.WriteFile(filepath.Join(before, file.name), file.content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := RunMigrations(db, before); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
        INSERT INTO kelas(id,tenant_id,nama_kelas) VALUES(1,1,'CLASS-NOW');
        INSERT INTO peserta(id,tenant_id,no_id,password,nama_peserta,kelas_id)
          VALUES(1,1,'fixture-upgrade','unused','FIXTURE-UPGRADE',1);
        INSERT INTO cek_login(tenant_id,peserta_id) VALUES(1,1);
        INSERT INTO hasil_tes(tenant_id,peserta_id,analysis_class_id) VALUES(1,1,NULL),(1,1,2);`); err != nil {
		t.Fatal(err)
	}
	if err := RunMigrations(db, ""); err != nil {
		t.Fatal(err)
	}
	// Resuming an old attempt is not evidence of assignment at start.
	if _, err := db.Exec("UPDATE cek_login SET last_activity=CURRENT_TIMESTAMP"); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if err := db.QueryRow(`SELECT
        (SELECT count(*) FROM hasil_tes WHERE analysis_room_id IS NULL)=2 AND
        (SELECT count(*) FROM hasil_tes WHERE analysis_class_id IS NULL)=1 AND
        (SELECT count(*) FROM hasil_tes WHERE analysis_class_id=2)=1 AND
        (SELECT count(*) FROM cek_login WHERE analysis_class_id IS NULL AND ruang_id IS NULL)=1`).Scan(&ok); err != nil || !ok {
		t.Fatalf("upgrade changed prior placement evidence: %v", err)
	}
}
