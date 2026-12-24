-- A room has one supervisor or two. The only supervisor always sits in the first seat, so
-- teacher2_id is NULL there and an empty first seat never hides behind a filled second one.
CREATE TABLE invigilation_072 (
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
 teacher1_code TEXT NOT NULL DEFAULT '',
 teacher2_code TEXT NOT NULL DEFAULT '',
 CHECK(teacher1_id IS NULL OR teacher2_id IS NULL OR teacher1_id<>teacher2_id),
 CHECK(state<>'published' OR teacher1_id IS NOT NULL)
);
INSERT INTO invigilation_072(id,tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,teacher1_id,teacher2_id,teacher1_name,teacher2_name,state,reason,created_by,created_at,replaced_at,replaced_by,teacher1_code,teacher2_code)
 SELECT id,tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,teacher1_id,teacher2_id,teacher1_name,teacher2_name,state,reason,created_by,created_at,replaced_at,replaced_by,teacher1_code,teacher2_code FROM invigilation;
-- Never recycle an assignment ID that a signed document may still name.
UPDATE sqlite_sequence SET seq=max(seq, coalesce((SELECT seq FROM sqlite_sequence WHERE name='invigilation'),0))
 WHERE name='invigilation_072';
DROP TABLE invigilation;
ALTER TABLE invigilation_072 RENAME TO invigilation;
CREATE UNIQUE INDEX idx_staff_live ON invigilation(tenant_id,session_id,room_id) WHERE state<>'replaced';
CREATE INDEX idx_staff_teachers ON invigilation(tenant_id,state,teacher1_id,teacher2_id);

CREATE TABLE handoff_document_room_072 (
 handoff_id TEXT NOT NULL REFERENCES exam_handoff_document_plan(handoff_id),
 room_key TEXT NOT NULL,
 room_id INTEGER NOT NULL REFERENCES ruang(id),
 staffing_id INTEGER NOT NULL REFERENCES invigilation(id),
 teacher1_id INTEGER NOT NULL REFERENCES teacher_account(id),
 teacher2_id INTEGER REFERENCES teacher_account(id),
 PRIMARY KEY(handoff_id,room_key),
 UNIQUE(handoff_id,room_id),
 CHECK(teacher1_id<>teacher2_id)
);
INSERT INTO handoff_document_room_072(handoff_id,room_key,room_id,staffing_id,teacher1_id,teacher2_id)
 SELECT handoff_id,room_key,room_id,staffing_id,teacher1_id,teacher2_id FROM exam_handoff_document_room;
DROP TABLE exam_handoff_document_room;
ALTER TABLE handoff_document_room_072 RENAME TO exam_handoff_document_room;

-- A lone supervisor may ask for a replacement too.
DROP VIEW staffing_change_slots;
CREATE VIEW staffing_change_slots AS
SELECT i.id,i.tenant_id,i.teacher1_id,COALESCE(i.teacher2_id,0) AS teacher2_id,i.start_at,i.end_at,e.soal_package_id,e.mapel_id,
       c.id AS open_request_id,w.room_name,w.exam_name,w.subject,w.wave
FROM published_staffing i
JOIN staffing_wave w ON w.tenant_id=i.tenant_id AND w.session_id=i.session_id AND w.room_id=i.room_id
JOIN exam e ON e.id=i.exam_id AND e.tenant_id=i.tenant_id
JOIN soal_package p ON p.tenant_id=i.tenant_id AND p.id=e.soal_package_id AND p.deleted_at IS NULL
JOIN teacher_account a ON a.id=i.teacher1_id AND a.tenant_id=i.tenant_id AND a.active=1 AND a.deleted_at IS NULL
LEFT JOIN teacher_account b ON b.id=i.teacher2_id AND b.tenant_id=i.tenant_id AND b.active=1 AND b.deleted_at IS NULL
LEFT JOIN staffing_change c ON c.assignment_id=i.id AND c.tenant_id=i.tenant_id AND c.status IN ('pending_teacher','pending_admin')
WHERE i.status='terjadwal' AND (i.teacher2_id IS NULL OR b.id IS NOT NULL)
AND NOT EXISTS(SELECT 1 FROM exam_handoff h WHERE h.tenant_id=i.tenant_id AND h.session_id=i.session_id AND h.state<>'abandoned')
AND NOT EXISTS(SELECT 1 FROM cek_login l WHERE l.tenant_id=i.tenant_id AND l.session_id=i.session_id)
AND NOT EXISTS(SELECT 1 FROM cek_login_history l WHERE l.tenant_id=i.tenant_id AND l.session_id=i.session_id)
AND NOT EXISTS(SELECT 1 FROM submission_intake s WHERE s.tenant_id=i.tenant_id AND s.session_id=i.session_id)
AND NOT EXISTS(SELECT 1 FROM hasil_tes r WHERE r.tenant_id=i.tenant_id AND r.exam_session_id=i.session_id);
