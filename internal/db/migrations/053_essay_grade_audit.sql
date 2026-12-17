-- Capture the original server/client score exactly once at the first correction.
-- Audit survives ordinary result removal. IDs are SQLite AUTOINCREMENT evidence,
-- not portable identifiers; handoffs associate events with receipt/question IDs.
CREATE TABLE essay_grade_result_baseline (
  result_id INTEGER PRIMARY KEY,
  tenant_id INTEGER NOT NULL,
  automatic_score REAL NOT NULL
);
CREATE TABLE essay_grade_baseline (
  detail_id INTEGER PRIMARY KEY,
  result_id INTEGER NOT NULL REFERENCES essay_grade_result_baseline(result_id),
  question_id TEXT NOT NULL,
  points REAL NOT NULL,
  max_points REAL NOT NULL,
  status TEXT NOT NULL,
  UNIQUE(result_id,question_id)
);
CREATE TABLE essay_grade_revision (
  detail_id INTEGER NOT NULL REFERENCES essay_grade_baseline(detail_id),
  version INTEGER NOT NULL CHECK(version>0),
  points REAL NOT NULL CHECK(points>=0),
  reason TEXT NOT NULL CHECK(length(reason)<=500),
  actor_role TEXT NOT NULL CHECK(actor_role IN ('admin','superadmin','teacher')),
  actor_ref TEXT NOT NULL,
  actor_name TEXT NOT NULL CHECK(length(actor_name) BETWEEN 1 AND 160),
  actor_instance TEXT NOT NULL CHECK(length(actor_instance)=64),
  at TEXT NOT NULL,
  PRIMARY KEY(detail_id,version)
);
CREATE VIEW essay_grade_current AS
SELECT d.id AS detail_id,d.hasil_tes_id AS result_id,
  CASE WHEN g.version IS NOT NULL THEN 'graded'
       WHEN d.answer_state='answered' AND lower(trim(d.status)) IN ('answered','pending','ungraded') THEN 'pending'
       WHEN d.answer_state='empty' AND COALESCE(d.awarded_points,0)=0 AND lower(trim(d.status)) IN ('unanswered','notanswered','notattempted','skipped') THEN 'blank'
       ELSE 'legacy' END AS grading_state,
  COALESCE(g.version,0) AS grade_version,COALESCE(b.points,d.awarded_points,0) AS automatic_points,
  g.points,g.reason,g.actor_role,g.actor_ref,g.actor_name,g.actor_instance,g.at
FROM hasil_tes_detail d LEFT JOIN essay_grade_baseline b ON b.detail_id=d.id
LEFT JOIN essay_grade_revision g ON g.detail_id=d.id AND g.version=(SELECT max(x.version) FROM essay_grade_revision x WHERE x.detail_id=d.id)
WHERE d.question_type='essayQuestion';

-- +goose StatementBegin
CREATE TRIGGER essay_result_baseline_no_update BEFORE UPDATE ON essay_grade_result_baseline
BEGIN SELECT RAISE(ABORT,'essay score baseline is immutable'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER essay_result_baseline_no_delete BEFORE DELETE ON essay_grade_result_baseline
BEGIN SELECT RAISE(ABORT,'essay score baseline is immutable'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER essay_baseline_no_update BEFORE UPDATE ON essay_grade_baseline
BEGIN SELECT RAISE(ABORT,'essay answer baseline is immutable'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER essay_baseline_no_delete BEFORE DELETE ON essay_grade_baseline
BEGIN SELECT RAISE(ABORT,'essay answer baseline is immutable'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER essay_revision_no_update BEFORE UPDATE ON essay_grade_revision
BEGIN SELECT RAISE(ABORT,'essay correction is append-only'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER essay_revision_no_delete BEFORE DELETE ON essay_grade_revision
BEGIN SELECT RAISE(ABORT,'essay correction is append-only'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER essay_revision_monotonic BEFORE INSERT ON essay_grade_revision
WHEN NEW.version <> COALESCE((SELECT max(version) FROM essay_grade_revision WHERE detail_id=NEW.detail_id),0)+1
 OR NEW.points > (SELECT max_points FROM essay_grade_baseline WHERE detail_id=NEW.detail_id)
BEGIN SELECT RAISE(ABORT,'essay correction version or points are invalid'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER essay_original_response_no_update
BEFORE UPDATE OF hasil_tes_id,question_id,question_type,question_text,user_answer,correct_answer,answer_state,response_json,max_points ON hasil_tes_detail
WHEN EXISTS(SELECT 1 FROM essay_grade_baseline b WHERE b.detail_id=OLD.id)
BEGIN SELECT RAISE(ABORT,'graded essay response is immutable'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER essay_original_response_no_replace BEFORE DELETE ON hasil_tes_detail
WHEN EXISTS(SELECT 1 FROM essay_grade_baseline b WHERE b.detail_id=OLD.id)
 AND EXISTS(SELECT 1 FROM hasil_tes h WHERE h.id=OLD.hasil_tes_id)
BEGIN SELECT RAISE(ABORT,'graded essay response cannot be replaced'); END;
-- +goose StatementEnd
