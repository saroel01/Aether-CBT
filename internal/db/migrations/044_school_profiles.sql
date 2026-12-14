-- Kept inside the tenant database and its backups, never the public upload tree.
-- Officer names are snapshots. A change of person or name invalidates their ink.
CREATE TABLE IF NOT EXISTS school_profiles (
    tenant_id INTEGER PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
    version INTEGER NOT NULL DEFAULT 0,
    address TEXT NOT NULL DEFAULT '',
    principal_id INTEGER REFERENCES teacher_account(id),
    principal_name TEXT NOT NULL DEFAULT '',
    deputy_id INTEGER REFERENCES teacher_account(id),
    deputy_name TEXT NOT NULL DEFAULT '',
    logo_png BLOB,
    principal_png BLOB,
    deputy_png BLOB,
    stamp_png BLOB,
    CHECK (principal_id IS NULL OR deputy_id IS NULL OR principal_id <> deputy_id)
);
