package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/saroel01/aether-cbt/internal/repository"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

// Stage is for fixtures with an existing destination session. Production uses
// StageProvisioned to create the session and its authority in one transaction.
func (s HandoffLifecycle) Stage(ctx context.Context, h Handoff, hook HandoffHook) error {
	return s.create(ctx, h, "destination", "imported", hook)
}

func handoffExec(t *testing.T, conn *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := conn.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func handoffFixture(t *testing.T, n int64) (*sql.DB, Handoff) {
	t.Helper()
	conn, cleanup := testutil.NewMigratedDB(t)
	t.Cleanup(cleanup)
	peer := strings.Repeat("a", 64)
	digest := strings.Repeat("b", 64)
	handoffExec(t, conn, `INSERT INTO exam_handoff_peer(tenant_id,id,name,public_key,paired_by)
		VALUES(1,?,'Demo','synthetic-test-key',1)`, peer)
	handoffExec(t, conn, `INSERT INTO mapel(id,tenant_id,nama_mapel) VALUES(?,1,'Kimia')`, n)
	handoffExec(t, conn, `INSERT INTO exam(id,tenant_id,mapel_id) VALUES(?,1,?)`, n, n)
	handoffExec(t, conn, `INSERT INTO exam_session(id,tenant_id,exam_id,nama,waktu_mulai,waktu_selesai,token,status)
		VALUES(?,1,?,'Gelombang 1','2030-01-01T01:00:00Z','2030-01-01T03:00:00Z','DEMO','terjadwal')`, n, n)
	return conn, Handoff{ID: strings.Repeat("1", 32), PeerID: peer, SnapshotDigest: digest, TenantID: 1, SessionID: n}
}

func TestHandoffLifecycleDifferentLocalIDsAndReturnIsIdempotent(t *testing.T) {
	ctx := context.Background()
	source, hS := handoffFixture(t, 8)
	dest, hD := handoffFixture(t, 18)
	s, d := HandoffLifecycle{source}, HandoffLifecycle{dest}
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	conflict := func(err error) {
		t.Helper()
		if !errors.Is(err, ErrHandoffConflict) {
			t.Fatalf("want conflict, got %v", err)
		}
	}
	noOperation := func(context.Context, *sql.Tx) error { return nil }
	ok(s.Prepare(ctx, hS, nil))
	other := hS
	other.ID = strings.Repeat("2", 32)
	conflict(s.Prepare(ctx, other, nil))
	conflict(d.Activate(ctx, hD, noOperation)) // cannot activate before staging
	ok(d.Stage(ctx, hD, nil))
	conflict(s.Assign(ctx, hS, nil))
	changed := hS
	changed.SnapshotDigest = strings.Repeat("f", 64)
	conflict(s.Assign(ctx, changed, noOperation))
	ok(s.Assign(ctx, hS, noOperation))
	if sessions, err := repository.NewExamSessionRepository(source).FindByToken(1, "DEMO"); !errors.Is(err, repository.ErrNotFound) || len(sessions) != 0 {
		t.Fatalf("source token must no longer resolve: %v %v", sessions, err)
	}
	if _, err := source.Exec(`UPDATE exam_session SET status='aktif' WHERE id=?`, hS.SessionID); err == nil {
		t.Fatal("legacy source session write was not blocked")
	}
	if _, err := source.Exec(`UPDATE mapel SET nama_mapel='Mapel lain' WHERE id=?`, hS.SessionID); err == nil {
		t.Fatal("source subject could change before return")
	}
	handoffExec(t, source, `INSERT INTO exam_session(id,tenant_id,exam_id,waktu_mulai,waktu_selesai,token,status)
		VALUES(90,1,?,'2030-01-02T01:00:00Z','2030-01-02T03:00:00Z','DEMO2','aktif')`, hS.SessionID)
	if sessions, err := repository.NewExamSessionRepository(source).FindByToken(1, "DEMO2"); err != nil || len(sessions) != 1 {
		t.Fatalf("unrelated session changed: %v %v", sessions, err)
	}
	conflict(s.Abandon(ctx, hS))       // source cannot reclaim authority once issued
	ok(s.Assign(ctx, hS, noOperation)) // replay can recover a lost activation download
	ok(d.Activate(ctx, hD, noOperation))
	digest := strings.Repeat("c", 64)
	conflict(d.Seal(ctx, hD, digest, noOperation)) // not closed
	handoffExec(t, dest, `UPDATE exam_session SET status='selesai' WHERE id=?`, hD.SessionID)
	ok(d.Seal(ctx, hD, digest, noOperation))
	interrupted := errors.New("interrupted")
	write := func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO exam_handoff_entity(handoff_id,kind,portable_id,local_id)
			VALUES (?,'session','student-exam',?)`, hS.ID, hS.SessionID)
		return err
	}
	if err := s.AcceptReturn(ctx, hS, digest, func(ctx context.Context, tx *sql.Tx) error {
		if err := write(ctx, tx); err != nil {
			return err
		}
		return interrupted
	}); !errors.Is(err, interrupted) {
		t.Fatalf("want rollback, got %v", err)
	}
	ok(s.AcceptReturn(ctx, hS, digest, write))
	var state string
	if err := source.QueryRow(`SELECT status FROM exam_session WHERE id=?`, hS.SessionID).Scan(&state); err != nil || state != "selesai" {
		t.Fatalf("return did not close original session: %q %v", state, err)
	}
	ok(s.AcceptReturn(ctx, hS, digest, func(context.Context, *sql.Tx) error { return fmt.Errorf("must not write twice") }))
	conflict(s.AcceptReturn(ctx, hS, strings.Repeat("d", 64), noOperation))
	handoffExec(t, source, `UPDATE mapel SET nama_mapel='Mapel lain' WHERE id=?`, hS.SessionID)
}
