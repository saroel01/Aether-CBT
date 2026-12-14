package server

import (
	"context"
	"github.com/saroel01/aether-cbt/internal/db"
	"testing"
)

// Synthetic database rows only: this verifies totals, not concurrent user capacity.
func TestDesktopTracksAll350Participants(t *testing.T) {
	engine := NewEngine()
	if err := engine.Start(t.Context(), Options{Config: testServerConfig(t, "0"), DesktopMode: true}); err != nil {
		t.Fatal(err)
	}
	defer engine.Stop(context.Background())
	for _, statement := range []string{
		"INSERT INTO kelas (id, tenant_id, nama_kelas, tingkat) VALUES (1,1,'XI 1','XI')",
		"INSERT INTO ruang (id, tenant_id, nama_ruang, username, password_hash) VALUES (1,1,'Lab','lab','hash')",
		"INSERT INTO mapel (id,tenant_id,nama_mapel,kode_mapel) VALUES (1,1,'Kimia','KIM')",
		"WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<350) INSERT INTO peserta (id, tenant_id, no_id, password, nama_peserta, kelas_id, ruang_id) SELECT i,1,printf('%06d',i),'hash','Peserta '||i,1,1 FROM n",
		"INSERT INTO cek_login (tenant_id,peserta_id,mapel_id) SELECT 1,id,1 FROM peserta ORDER BY id",
	} {
		if _, err := db.DB.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if count := engine.Status().ActiveStudents; count != 350 {
		t.Errorf("status count = %d, want 350", count)
	}
	list := engine.ConnectedClients().ActiveSessions
	if len(list) != 350 || list[349].ParticipantID != 350 {
		t.Errorf("incomplete client list: got %d rows", len(list))
	}
}
