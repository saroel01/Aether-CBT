-- Optional metadata. One versioned document per immutable bank revision;
-- the mapping object is keyed by original iSpring question IDs, never draw order.
CREATE TABLE IF NOT EXISTS question_blueprint (
    package_id INTEGER NOT NULL REFERENCES soal_package(id) ON DELETE CASCADE,
    tenant_id INTEGER NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    revision TEXT NOT NULL,
    version INTEGER NOT NULL CHECK (version > 0),
    labels TEXT NOT NULL CHECK(json_valid(labels) AND json_type(labels)='object'),
    PRIMARY KEY(package_id, tenant_id, revision)
);
