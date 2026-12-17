-- Link retries to one completed teaching upload, even if its response was lost.
CREATE TABLE IF NOT EXISTS teaching_upload_attempt (
    tenant_id INTEGER NOT NULL REFERENCES tenants(id),
    actor_role TEXT NOT NULL,
    actor_id INTEGER NOT NULL,
    attempt TEXT NOT NULL CHECK(length(attempt)=32),
    fingerprint TEXT NOT NULL CHECK(length(fingerprint)=64),
    package_id INTEGER NOT NULL REFERENCES teaching_package(package_id),
    PRIMARY KEY(tenant_id, actor_role, actor_id, attempt)
);
