-- Ujian susulan. One sitting is a group of exam_session rows, one per exam, that
-- share a time, token and rooms. susulan_id is the ID of the group's first session;
-- that session carries the supervisors and documents for the whole sitting.
ALTER TABLE exam_session ADD COLUMN susulan_id INTEGER REFERENCES exam_session(id);
CREATE INDEX IF NOT EXISTS idx_exam_session_susulan ON exam_session(susulan_id) WHERE susulan_id IS NOT NULL;

-- A makeup session never links classes. Only the students named here may enter it.
CREATE TABLE IF NOT EXISTS exam_session_peserta (
    session_id INTEGER NOT NULL REFERENCES exam_session(id) ON DELETE CASCADE,
    peserta_id INTEGER NOT NULL REFERENCES peserta(id),
    ruang_id INTEGER NOT NULL REFERENCES ruang(id),
    source_session_id INTEGER NOT NULL REFERENCES exam_session(id),
    PRIMARY KEY (session_id, peserta_id)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS idx_exam_session_peserta_student ON exam_session_peserta(peserta_id);
CREATE INDEX IF NOT EXISTS idx_exam_session_peserta_room ON exam_session_peserta(ruang_id);
CREATE INDEX IF NOT EXISTS idx_exam_session_peserta_source ON exam_session_peserta(source_session_id);

-- Same view as before, plus one entry per room for each makeup sitting.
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
 WHERE sk.session_id=s.id AND p.ruang_id=r.id)))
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
WHERE s.status IN ('draft','terjadwal','aktif','selesai') AND e.soal_package_id IS NOT NULL
AND (s.susulan_id=s.id OR (s.susulan_id IS NULL AND
 EXISTS(SELECT 1 FROM exam_session_kelas sk JOIN kelas k ON k.id=sk.kelas_id
 WHERE sk.session_id=s.id AND k.tenant_id=t.id AND k.deleted_at IS NULL)));
