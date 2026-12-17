-- Optional return leg for the existing request, with its own immutable old/new
-- staffing IDs and the exact labels each teacher confirmed.
CREATE TABLE IF NOT EXISTS staffing_change_exchange (
    change_id INTEGER PRIMARY KEY REFERENCES staffing_change(id),
    assignment_id INTEGER NOT NULL REFERENCES invigilation(id),
    new_assignment_id INTEGER UNIQUE REFERENCES invigilation(id),
    package_id INTEGER NOT NULL,
    mapel_id INTEGER NOT NULL,
    room_name TEXT NOT NULL,
    exam_name TEXT NOT NULL,
    subject TEXT NOT NULL,
    wave TEXT NOT NULL,
    requester_name TEXT NOT NULL,
    requester_code TEXT NOT NULL
);

-- A room assignment may belong to at most one open request, as either leg.
CREATE TABLE IF NOT EXISTS staffing_change_reservation (
    tenant_id INTEGER NOT NULL REFERENCES tenants(id),
    assignment_id INTEGER NOT NULL REFERENCES invigilation(id),
    change_id INTEGER NOT NULL REFERENCES staffing_change(id),
    PRIMARY KEY (tenant_id, assignment_id)
);
CREATE INDEX IF NOT EXISTS idx_staff_change_reservation_change ON staffing_change_reservation(tenant_id,change_id);
INSERT OR IGNORE INTO staffing_change_reservation(tenant_id,assignment_id,change_id)
 SELECT tenant_id,assignment_id,id FROM staffing_change WHERE status IN ('pending_teacher','pending_admin');
