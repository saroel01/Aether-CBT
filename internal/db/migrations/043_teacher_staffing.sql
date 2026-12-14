CREATE TABLE IF NOT EXISTS teacher_account (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 tenant_id INTEGER NOT NULL REFERENCES tenants(id),
 username TEXT NOT NULL COLLATE NOCASE,
 name TEXT NOT NULL,
 password_hash TEXT NOT NULL,
 active INTEGER NOT NULL DEFAULT 1 CHECK(active IN (0,1)),
 token_version INTEGER NOT NULL DEFAULT 0,
 updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
 deleted_at DATETIME,
 UNIQUE(tenant_id,username)
);

-- Never recycle assignment IDs: each replacement retains its own pair and date.
CREATE TABLE IF NOT EXISTS invigilation (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 tenant_id INTEGER NOT NULL REFERENCES tenants(id),
 session_id INTEGER NOT NULL,
 room_id INTEGER NOT NULL,
 exam_id INTEGER NOT NULL,
 start_at DATETIME NOT NULL,
 end_at DATETIME NOT NULL,
 class_ids TEXT NOT NULL,
 room_ids TEXT NOT NULL,
 room_name TEXT NOT NULL,
 exam_name TEXT NOT NULL,
 subject TEXT NOT NULL,
 wave TEXT NOT NULL,
 teacher1_id INTEGER REFERENCES teacher_account(id),
 teacher2_id INTEGER REFERENCES teacher_account(id),
 teacher1_name TEXT NOT NULL DEFAULT '',
 teacher2_name TEXT NOT NULL DEFAULT '',
 state TEXT NOT NULL CHECK(state IN ('draft','published','replaced')),
 reason TEXT NOT NULL DEFAULT '',
 created_by INTEGER NOT NULL,
 created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
 replaced_at DATETIME,
 replaced_by INTEGER,
 CHECK(teacher1_id IS NULL OR teacher2_id IS NULL OR teacher1_id<>teacher2_id),
 CHECK(state<>'published' OR (teacher1_id IS NOT NULL AND teacher2_id IS NOT NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_staff_live ON invigilation(tenant_id,session_id,room_id) WHERE state<>'replaced';
CREATE INDEX IF NOT EXISTS idx_staff_teachers ON invigilation(tenant_id,state,teacher1_id,teacher2_id);

-- Without an explicit venue list, use the rooms of participants in the wave.
CREATE VIEW IF NOT EXISTS staffing_wave AS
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
 COALESCE(NULLIF(trim(e.nama),''),m.nama_mapel) AS exam_name,
 m.nama_mapel AS subject, COALESCE(NULLIF(trim(s.nama),''),'Gelombang '||s.id) AS wave,
 (SELECT group_concat(k.id,',' ORDER BY k.id) FROM exam_session_kelas sk
 JOIN kelas k ON k.id=sk.kelas_id AND k.tenant_id=t.id AND k.deleted_at IS NULL WHERE sk.session_id=s.id) AS class_ids,
 (SELECT group_concat(x.room_id,',' ORDER BY x.room_id) FROM venues x WHERE x.session_id=s.id) AS room_ids
FROM venues v JOIN tenants t ON t.id=v.tenant_id AND t.deleted_at IS NULL AND t.is_active=1
JOIN exam_session s ON s.id=v.session_id AND s.tenant_id=t.id
JOIN exam e ON e.id=s.exam_id AND e.tenant_id=t.id AND e.deleted_at IS NULL
JOIN mapel m ON m.id=e.mapel_id AND m.tenant_id=t.id AND m.deleted_at IS NULL
WHERE s.status IN ('draft','terjadwal','aktif','selesai') AND e.soal_package_id IS NOT NULL
AND EXISTS(SELECT 1 FROM exam_session_kelas sk JOIN kelas k ON k.id=sk.kelas_id
 WHERE sk.session_id=s.id AND k.tenant_id=t.id AND k.deleted_at IS NULL);

CREATE VIEW IF NOT EXISTS published_staffing AS
SELECT i.*,w.status FROM invigilation i JOIN staffing_wave w
 ON w.tenant_id=i.tenant_id AND w.session_id=i.session_id AND w.room_id=i.room_id
 AND w.exam_id=i.exam_id AND w.class_ids=i.class_ids AND w.room_ids=i.room_ids
 AND w.start_at=i.start_at AND w.end_at=i.end_at
WHERE i.state='published' AND w.status IN ('terjadwal','aktif','selesai');
