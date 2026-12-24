package server

import (
	"context"
	"github.com/saroel01/aether-cbt/internal/db"
	"testing"
	"time"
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
		"INSERT INTO ruang (id, tenant_id, nama_ruang) VALUES (1,1,'Lab')",
		"INSERT INTO mapel (id,tenant_id,nama_mapel,kode_mapel) VALUES (1,1,'Kimia','KIM')",
		"WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<350) INSERT INTO peserta (id, tenant_id, no_id, password, nama_peserta, kelas_id, ruang_id) SELECT i,1,printf('%06d',i),'hash','Peserta '||i,1,1 FROM n",
		"INSERT INTO cek_login (tenant_id,peserta_id,mapel_id) SELECT 1,id,1 FROM peserta ORDER BY id",
	} {
		if _, err := db.DB.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if count := engine.Status().ActiveStudents; count != 0 {
		t.Errorf("status count = %d before any page reached the server, want 0", count)
	}
	now := time.Now()
	for id := 1; id <= 350; id++ {
		seen := now
		if id > 340 {
			seen = now.Add(-studentConnectedFor)
		}
		engine.tracker.RecordStudent(id, seen)
	}
	if count := engine.Status().ActiveStudents; count != 340 {
		t.Errorf("status count = %d, want the 340 connected students", count)
	}
	list := engine.ConnectedClients().ActiveSessions
	if len(list) != 350 || list[349].ParticipantID != 350 {
		t.Fatalf("incomplete client list: got %d rows", len(list))
	}
	if !list[0].Connected || list[349].Connected || list[349].LastSeenUnix == 0 {
		t.Errorf("connection state: first %+v, last %+v", list[0], list[349])
	}

	// Once the exam is closed, students who never handed in are no longer working on it.
	for _, statement := range []string{
		"INSERT INTO exam (id,tenant_id,mapel_id,nama,durasi_menit) VALUES (1,1,1,'Kimia',90)",
		"INSERT INTO exam_session (id,tenant_id,exam_id,nama,waktu_mulai,waktu_selesai,token,status) VALUES (1,1,1,'Pagi','2026-12-01 01:00:00','2026-12-01 03:00:00','KMA357','selesai')",
		"UPDATE cek_login SET session_id=1 WHERE peserta_id<=300",
	} {
		if _, err := db.DB.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if count, rows := engine.Status().ActiveStudents, len(engine.ConnectedClients().ActiveSessions); count != 40 || rows != 50 {
		t.Errorf("after closing: count %d, rows %d, want 40 and 50", count, rows)
	}
}
