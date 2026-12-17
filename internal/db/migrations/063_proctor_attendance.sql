-- One explicit decision per event. An untouched teacher never implies absence.
-- A room assignment is immutable; piket has no room or separate assignment ID.
-- Preserve the original seat and name even if a pair is replaced mid-session.
CREATE TABLE IF NOT EXISTS proctor_attendance_event (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 tenant_id INTEGER NOT NULL REFERENCES tenants(id),
 session_id INTEGER NOT NULL REFERENCES exam_session(id),
 exam_id INTEGER NOT NULL,
 start_at TEXT NOT NULL,
 role TEXT NOT NULL CHECK(role IN ('room','piket')),
 room_id INTEGER NOT NULL,
 room_name TEXT NOT NULL,
 assignment_id INTEGER REFERENCES invigilation(id),
 teacher_id INTEGER NOT NULL REFERENCES teacher_account(id),
 teacher_name TEXT NOT NULL,
 teacher_code TEXT NOT NULL,
 status TEXT NOT NULL CHECK(status IN ('present','absent')),
 recorded_by INTEGER NOT NULL CHECK(recorded_by>0),
 recorded_role TEXT NOT NULL CHECK(recorded_role IN ('admin','superadmin','teacher')),
 recorded_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
 CHECK((role='room' AND room_id>0 AND assignment_id IS NOT NULL)
    OR (role='piket' AND room_id=0 AND assignment_id IS NULL AND recorded_role<>'teacher'))
);
CREATE INDEX IF NOT EXISTS idx_proctor_attendance_latest
 ON proctor_attendance_event(tenant_id,session_id,exam_id,start_at,role,teacher_id,id DESC);

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS proctor_attendance_no_update BEFORE UPDATE ON proctor_attendance_event
BEGIN
 SELECT RAISE(ABORT,'Attendance history is append-only');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS proctor_attendance_no_delete BEFORE DELETE ON proctor_attendance_event
BEGIN
 SELECT RAISE(ABORT,'Attendance history is append-only');
END;
-- +goose StatementEnd
