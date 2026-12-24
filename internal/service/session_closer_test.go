package service

import (
	"testing"
	"time"
)

func TestEndedSessionsCloseThemselves(t *testing.T) {
	conn, h := handoffFixture(t, 8) // ends 2030-01-01T03:00Z
	end := time.Date(2030, 1, 1, 3, 0, 0, 0, time.UTC)
	add := func(id int, status, finish string) {
		handoffExec(t, conn, `INSERT INTO exam_session(id,tenant_id,exam_id,nama,waktu_mulai,waktu_selesai,token,status)
			VALUES(?,1,8,'','2029-12-31T01:00:00Z',?,'T'||?,?)`, id, finish, id, status)
	}
	add(20, "aktif", "2030-01-01T10:00:00+07:00") // the same moment, written in school time
	add(21, "draft", "2029-12-31T03:00:00Z")
	add(22, "dibatalkan", "2029-12-31T03:00:00Z")
	add(23, "aktif", "2030-01-01T04:00:00Z")
	add(24, "terjadwal", "2029-12-31T03:00:00Z")
	moved := h
	moved.SessionID = 24
	if err := (HandoffLifecycle{conn}).Prepare(t.Context(), moved, nil); err != nil {
		t.Fatal(err)
	}
	status := func(id int) (s string) {
		t.Helper()
		if err := conn.QueryRow(`SELECT status FROM exam_session WHERE id=?`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if n, err := CloseEndedSessions(t.Context(), conn, end.Add(SessionGrace-time.Second)); err != nil || n != 0 {
		t.Fatalf("closed too early: %d %v", n, err)
	}
	if n, err := CloseEndedSessions(t.Context(), conn, end.Add(SessionGrace)); err != nil || n != 2 {
		t.Fatalf("want 2 closed, got %d %v", n, err)
	}
	for id, want := range map[int]string{8: "selesai", 20: "selesai", 21: "draft", 22: "dibatalkan", 23: "aktif", 24: "terjadwal"} {
		if got := status(id); got != want {
			t.Errorf("session %d: want %s, got %s", id, want, got)
		}
	}
}
