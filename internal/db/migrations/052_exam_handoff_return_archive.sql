-- The exact encrypted return is retained on the LAN server. It is committed
-- with sealing, so a lost download can be repeated without mutable master data.
CREATE TABLE IF NOT EXISTS exam_handoff_return_archive (
  handoff_id TEXT PRIMARY KEY REFERENCES exam_handoff(id),
  envelope BLOB NOT NULL CHECK(length(envelope)>0),
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

DROP VIEW IF EXISTS exam_handoff_scope_lock;
CREATE VIEW exam_handoff_scope_lock AS
SELECT h.tenant_id,h.session_id,s.exam_id,e.mapel_id,e.soal_package_id
FROM exam_handoff h JOIN exam_session s ON s.id=h.session_id AND s.tenant_id=h.tenant_id
JOIN exam e ON e.id=s.exam_id AND e.tenant_id=s.tenant_id
WHERE h.state IN ('assigned','active')
 OR (h.state='sealed' AND NOT EXISTS(SELECT 1 FROM exam_handoff_return_archive a WHERE a.handoff_id=h.id));
