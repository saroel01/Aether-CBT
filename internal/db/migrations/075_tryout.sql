-- A tryout is a series of exams, one per subject, that share classes and a token. Each part
-- is an ordinary exam_session, so entry, monitoring, grading and documents stay the same.
CREATE TABLE IF NOT EXISTS tryout (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id INTEGER NOT NULL REFERENCES tenants(id),
    nama TEXT NOT NULL,
    token TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at DATETIME
);
ALTER TABLE exam_session ADD COLUMN tryout_id INTEGER REFERENCES tryout(id);
-- An elective part admits only the students of its classes who chose the subject.
ALTER TABLE exam_session ADD COLUMN pilihan INTEGER NOT NULL DEFAULT 0 CHECK(pilihan IN (0,1));
CREATE INDEX IF NOT EXISTS idx_exam_session_tryout ON exam_session(tryout_id) WHERE tryout_id IS NOT NULL;

-- The electives of a student, entered once and used by every tryout.
CREATE TABLE IF NOT EXISTS peserta_mapel_pilihan (
    peserta_id INTEGER NOT NULL REFERENCES peserta(id) ON DELETE CASCADE,
    mapel_id INTEGER NOT NULL REFERENCES mapel(id),
    PRIMARY KEY (peserta_id, mapel_id)
) WITHOUT ROWID;

-- Who takes an elective part. Copied from the choices until the part is over, so that a
-- later change of electives never rewrites an old tryout.
CREATE TABLE IF NOT EXISTS exam_session_pilihan (
    session_id INTEGER NOT NULL REFERENCES exam_session(id) ON DELETE CASCADE,
    peserta_id INTEGER NOT NULL REFERENCES peserta(id),
    PRIMARY KEY (session_id, peserta_id)
) WITHOUT ROWID;

-- Students of a linked class who do not take an elective part. Every query that finds the
-- students of a session through its classes leaves these out.
CREATE VIEW IF NOT EXISTS exam_elective_out AS
SELECT s.id AS session_id,p.id AS peserta_id FROM exam_session s
JOIN exam_session_kelas sk ON sk.session_id=s.id
JOIN peserta p ON p.kelas_id=sk.kelas_id
WHERE s.pilihan=1 AND NOT EXISTS(SELECT 1 FROM exam_session_pilihan c WHERE c.session_id=s.id AND c.peserta_id=p.id);

-- Same view as before; a room where nobody takes the elective needs no supervisor.
DROP VIEW IF EXISTS staffing_wave;
CREATE VIEW staffing_wave AS
WITH venues AS (
 SELECT s.tenant_id,s.id AS session_id, r.id AS room_id, r.nama_ruang AS room_name
 FROM exam_session s JOIN ruang r ON r.tenant_id=s.tenant_id AND r.deleted_at IS NULL
 WHERE s.deleted_at IS NULL AND (
 EXISTS(SELECT 1 FROM exam_session_ruang er WHERE er.session_id=s.id AND er.ruang_id=r.id)
 OR (NOT EXISTS(SELECT 1 FROM exam_session_ruang er WHERE er.session_id=s.id)
 AND EXISTS(SELECT 1 FROM exam_session_kelas sk
 JOIN kelas k ON k.id=sk.kelas_id AND k.tenant_id=s.tenant_id AND k.deleted_at IS NULL
 JOIN peserta p ON p.kelas_id=k.id AND p.tenant_id=s.tenant_id AND p.deleted_at IS NULL
 WHERE sk.session_id=s.id AND p.ruang_id=r.id
 AND NOT EXISTS(SELECT 1 FROM exam_elective_out x WHERE x.session_id=s.id AND x.peserta_id=p.id))))
)
SELECT v.tenant_id,v.session_id,v.room_id,v.room_name,
 s.waktu_mulai AS start_at,s.waktu_selesai AS end_at,s.status,s.exam_id,
 CASE WHEN s.susulan_id IS NULL THEN COALESCE(NULLIF(trim(e.nama),''),m.nama_mapel) ELSE 'Ujian susulan' END AS exam_name,
 CASE WHEN s.susulan_id IS NULL THEN m.nama_mapel ELSE
 (SELECT group_concat(x.nama_mapel,', ') FROM (SELECT DISTINCT gm.nama_mapel FROM exam_session g
 JOIN exam ge ON ge.id=g.exam_id JOIN mapel gm ON gm.id=ge.mapel_id
 WHERE g.susulan_id=s.id AND g.deleted_at IS NULL ORDER BY gm.nama_mapel) x) END AS subject,
 COALESCE(NULLIF(trim(s.nama),''),'Gelombang '||s.id) AS wave,
 CASE WHEN s.susulan_id IS NULL THEN (SELECT group_concat(k.id,',' ORDER BY k.id) FROM exam_session_kelas sk
 JOIN kelas k ON k.id=sk.kelas_id AND k.tenant_id=t.id AND k.deleted_at IS NULL WHERE sk.session_id=s.id)
 ELSE 'susulan' END AS class_ids,
 (SELECT group_concat(x.room_id,',' ORDER BY x.room_id) FROM venues x WHERE x.session_id=s.id) AS room_ids
FROM venues v JOIN tenants t ON t.id=v.tenant_id AND t.deleted_at IS NULL AND t.is_active=1
JOIN exam_session s ON s.id=v.session_id AND s.tenant_id=t.id
JOIN exam e ON e.id=s.exam_id AND e.tenant_id=t.id AND e.deleted_at IS NULL
JOIN mapel m ON m.id=e.mapel_id AND m.tenant_id=t.id AND m.deleted_at IS NULL
WHERE s.status IN ('draft','terjadwal','aktif','selesai') AND s.guru_id IS NULL AND e.soal_package_id IS NOT NULL
AND (s.susulan_id=s.id OR (s.susulan_id IS NULL AND
 EXISTS(SELECT 1 FROM exam_session_kelas sk JOIN kelas k ON k.id=sk.kelas_id
 WHERE sk.session_id=s.id AND k.tenant_id=t.id AND k.deleted_at IS NULL)));
