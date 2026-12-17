-- Keep both immutable assignment IDs: accepting a request is not a publication.
CREATE TABLE IF NOT EXISTS staffing_change (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id INTEGER NOT NULL REFERENCES tenants(id),
    assignment_id INTEGER NOT NULL REFERENCES invigilation(id),
    requester_teacher_id INTEGER NOT NULL REFERENCES teacher_account(id),
    replacement_teacher_id INTEGER NOT NULL REFERENCES teacher_account(id),
    package_id INTEGER NOT NULL,
    mapel_id INTEGER NOT NULL,
    room_name TEXT NOT NULL,
    exam_name TEXT NOT NULL,
    subject TEXT NOT NULL,
    wave TEXT NOT NULL,
    replacement_name TEXT NOT NULL,
    replacement_code TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '' CHECK(length(reason)<=250),
    status TEXT NOT NULL DEFAULT 'pending_teacher' CHECK(status IN
        ('pending_teacher','pending_admin','approved','rejected','declined','cancelled')),
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    teacher_decided_at DATETIME,
    admin_id INTEGER,
    resolved_at DATETIME,
    new_assignment_id INTEGER UNIQUE REFERENCES invigilation(id),
    CHECK(requester_teacher_id<>replacement_teacher_id),
    CHECK((status='approved')=(new_assignment_id IS NOT NULL)),
    CHECK((status IN ('approved','rejected'))=(admin_id IS NOT NULL)),
    CHECK((status NOT IN ('pending_teacher','pending_admin'))=(resolved_at IS NOT NULL)),
    CHECK(status IN ('pending_teacher','cancelled') OR teacher_decided_at IS NOT NULL)
);

-- The assignment represents both seats; replacing either gives both a new ID.
CREATE UNIQUE INDEX IF NOT EXISTS idx_staffing_change_open ON staffing_change(tenant_id,assignment_id)
    WHERE status IN ('pending_teacher','pending_admin');
CREATE INDEX IF NOT EXISTS idx_staffing_change_requester ON staffing_change(tenant_id,requester_teacher_id,id);
CREATE INDEX IF NOT EXISTS idx_staffing_change_replacement ON staffing_change(tenant_id,replacement_teacher_id,id);

-- published_staffing already enforces the original time, classes, rooms and exam.
-- A prepared transfer, even before a LAN server takes over, seals this workflow.
CREATE VIEW IF NOT EXISTS staffing_change_slots AS
SELECT i.id,i.tenant_id,i.teacher1_id,i.teacher2_id,i.start_at,i.end_at,e.soal_package_id,e.mapel_id,
       c.id AS open_request_id,w.room_name,w.exam_name,w.subject,w.wave
FROM published_staffing i
JOIN staffing_wave w ON w.tenant_id=i.tenant_id AND w.session_id=i.session_id AND w.room_id=i.room_id
JOIN exam e ON e.id=i.exam_id AND e.tenant_id=i.tenant_id
JOIN soal_package p ON p.tenant_id=i.tenant_id AND p.id=e.soal_package_id AND p.deleted_at IS NULL
JOIN teacher_account a ON a.id=i.teacher1_id AND a.tenant_id=i.tenant_id AND a.active=1 AND a.deleted_at IS NULL
JOIN teacher_account b ON b.id=i.teacher2_id AND b.tenant_id=i.tenant_id AND b.active=1 AND b.deleted_at IS NULL
LEFT JOIN staffing_change c ON c.assignment_id=i.id AND c.tenant_id=i.tenant_id AND c.status IN ('pending_teacher','pending_admin')
WHERE i.status='terjadwal'
AND NOT EXISTS(SELECT 1 FROM exam_handoff h WHERE h.tenant_id=i.tenant_id AND h.session_id=i.session_id AND h.state<>'abandoned')
AND NOT EXISTS(SELECT 1 FROM cek_login l WHERE l.tenant_id=i.tenant_id AND l.session_id=i.session_id)
AND NOT EXISTS(SELECT 1 FROM cek_login_history l WHERE l.tenant_id=i.tenant_id AND l.session_id=i.session_id)
AND NOT EXISTS(SELECT 1 FROM submission_intake s WHERE s.tenant_id=i.tenant_id AND s.session_id=i.session_id)
AND NOT EXISTS(SELECT 1 FROM hasil_tes r WHERE r.tenant_id=i.tenant_id AND r.exam_session_id=i.session_id);
