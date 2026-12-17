package service

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/saroel01/aether-cbt/internal/handoff"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
)

func TestHandoffCoordinatorCanReissueReturnAfterRosterChanges(t *testing.T) {
	source, original, _ := resultWave(t, 10)
	local, _, _ := resultWave(t, 20)
	ctx := t.Context()
	prepare := func(conn *sql.DB) (HandoffCoordinator, string, string) {
		t.Helper()
		handoffExec(t, conn, `DELETE FROM exam_handoff_peer WHERE tenant_id=1`)
		sec, _, err := HandoffKeys(ctx, conn, 1, "")
		if err != nil {
			t.Fatal(err)
		}
		pub, err := handoff.PublicKey(sec)
		if err != nil {
			t.Fatal(err)
		}
		id, err := handoff.Fingerprint(pub)
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		for _, part := range []string{"pending", "processing", "failed"} {
			if err := os.Mkdir(filepath.Join(root, part), 0700); err != nil {
				t.Fatal(err)
			}
		}
		return HandoffCoordinator{DB: conn, QueueRoot: root, PackageRoot: t.TempDir()}, id, pub
	}
	s, sourceID, sourceKey := prepare(source)
	d, localID, localKey := prepare(local)
	handoffExec(t, source, `INSERT INTO exam_handoff_peer(tenant_id,id,name,public_key,paired_by) VALUES(1,?,'LAN',?,1)`, localID, localKey)
	handoffExec(t, local, `INSERT INTO exam_handoff_peer(tenant_id,id,name,public_key,paired_by) VALUES(1,?,'VPS',?,1)`, sourceID, sourceKey)
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	file, err := z.Create("index.html")
	if err != nil {
		t.Fatal(err)
	}
	const sample = `{"d":{"sl":{"g":[{"T":"G","s":{"st":"allQuestions"},"S":[{"i":"q1","tp":"MultipleChoice","D":{"d":["2 + 2 = ?"]},"s":{"e":{"t":"byQuestion","pt":10}},"C":{"chs":[{"c":true,"t":{"d":["4"]}},{"c":false,"t":{"d":["5"]}}]}}]}]}}}`
	_, err = file.Write([]byte(`<script>var data = "` + base64.StdEncoding.EncodeToString([]byte(sample)) + `";</script>`))
	if err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	pkg, err := soalpkg.Store(bytes.NewReader(b.Bytes()), s.PackageRoot, soalpkg.StoreOptions{TenantSlug: "default", MaxFiles: 4, MaxBytes: 32 << 10})
	if err != nil {
		t.Fatal(err)
	}
	handoffExec(t, source, `UPDATE soal_package SET package_uuid=?,checksum=?,answer_key=?,answer_key_status=? WHERE id=?`,
		pkg.PackageUUID, pkg.Checksum, pkg.AnswerKeyJSON, pkg.AnswerKeyStatus, original.SessionID)
	send := func(c HandoffCoordinator, session int64, peer, action string) []byte {
		t.Helper()
		wire, err := c.Export(ctx, 1, session, peer, action)
		if err != nil {
			t.Fatal(err)
		}
		return wire
	}
	receive := func(c HandoffCoordinator, session int64, peer, kind string, wire []byte) HandoffImportResult {
		t.Helper()
		result, err := c.Import(ctx, 1, session, peer, kind, wire)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	prep := send(s, original.SessionID, localID, "prepare")
	scheduled := receive(d, 0, sourceID, handoff.Exam, prep).SessionID
	if scheduled == original.SessionID || scheduled <= 20 {
		t.Fatalf("session was not reprovisioned: %d", scheduled)
	}
	if got := receive(d, 0, sourceID, handoff.Exam, prep); !got.Deduplicated || got.SessionID != scheduled {
		t.Fatal("repeat preparation duplicated a session")
	}
	ack := send(d, scheduled, sourceID, "receipt")
	receive(s, original.SessionID, localID, handoff.Acknowledgement, ack)
	receive(d, scheduled, sourceID, handoff.Activation, send(s, original.SessionID, localID, "activate"))
	handoffExec(t, local, `UPDATE exam_session SET status='selesai' WHERE id=?`, scheduled)
	wire := send(d, scheduled, sourceID, "return")
	handoffExec(t, local, `UPDATE kelas SET nama_kelas='Arsip XII' WHERE id=20`)
	if next := send(d, scheduled, sourceID, "return"); !bytes.Equal(wire, next) {
		t.Fatal("sealed export changed")
	}
	receive(s, original.SessionID, localID, handoff.Results, wire)
	if got := receive(s, original.SessionID, localID, handoff.Results, wire); !got.Deduplicated {
		t.Fatal("return was not deduplicated")
	}
}
