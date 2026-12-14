-- Archived evidence survives changes to students, rooms and exam schedules.
-- Signature strokes are neither a profile attribute nor an independent file.
CREATE TABLE IF NOT EXISTS signed_exam_documents (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id INTEGER NOT NULL REFERENCES tenants(id),
    room_id INTEGER NOT NULL,
    session_id INTEGER NOT NULL,
    kind TEXT NOT NULL CHECK(kind IN ('attendance','report')),
    version INTEGER NOT NULL CHECK(version >= 1),
    attendance_version INTEGER NOT NULL,
    signer TEXT NOT NULL,
    signed_at TEXT NOT NULL,
    request_id TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    wave TEXT NOT NULL,
    snapshot TEXT NOT NULL,
    pdf BLOB NOT NULL,
    UNIQUE(tenant_id, room_id, session_id, kind, version),
    UNIQUE(tenant_id, room_id, request_id)
);
