-- A teacher can hold a quiz without an admin. guru_id owns the session: that teacher watches
-- it, so it needs no room, no supervisor duty and no signed documents.
ALTER TABLE exam_session ADD COLUMN guru_id INTEGER REFERENCES teacher_account(id);
-- A follow-up admits only the students named for it. asal_id is the quiz it follows.
ALTER TABLE exam_session ADD COLUMN asal_id INTEGER REFERENCES exam_session(id);
ALTER TABLE exam_session ADD COLUMN tindak TEXT CHECK(tindak IN ('susulan','remedial'));
CREATE INDEX IF NOT EXISTS idx_exam_session_guru ON exam_session(tenant_id,guru_id) WHERE guru_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_exam_session_asal ON exam_session(asal_id) WHERE asal_id IS NOT NULL;

-- Same view as before, without the quizzes teachers hold themselves.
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
WHERE s.status IN ('draft','terjadwal','aktif','selesai') AND s.guru_id IS NULL AND e.soal_package_id IS NOT NULL
AND (s.susulan_id=s.id OR (s.susulan_id IS NULL AND
 EXISTS(SELECT 1 FROM exam_session_kelas sk JOIN kelas k ON k.id=sk.kelas_id
 WHERE sk.session_id=s.id AND k.tenant_id=t.id AND k.deleted_at IS NULL)));
