-- What a student did in a quiz that is given question by question, in order. Played again with
-- the same paper it always leads to the same place, so the server needs nothing else to go on.
CREATE TABLE IF NOT EXISTS exam_step (
    attempt_id TEXT NOT NULL,
    seq INTEGER NOT NULL,
    peserta_id INTEGER NOT NULL REFERENCES peserta(id) ON DELETE CASCADE,
    n INTEGER NOT NULL DEFAULT 0, -- the number the page gave it; 0 for what the server adds
    saved INTEGER NOT NULL DEFAULT 0, -- an answer on the screen, replaced by the next one
    at_ms INTEGER NOT NULL,
    event TEXT NOT NULL CHECK(json_valid(event)),
    PRIMARY KEY(attempt_id, seq)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS idx_exam_step_peserta ON exam_step(peserta_id);

-- Times in which a student could not go on and was not the cause: locked until a supervisor
-- decided, moving to another device, or the server was off. The question gets them back.
CREATE TABLE IF NOT EXISTS exam_step_pause (
    id INTEGER PRIMARY KEY,
    attempt_id TEXT NOT NULL,
    peserta_id INTEGER NOT NULL REFERENCES peserta(id) ON DELETE CASCADE,
    from_ms INTEGER NOT NULL,
    to_ms INTEGER, -- still going on
    used INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_exam_step_pause ON exam_step_pause(attempt_id) WHERE used=0;
CREATE INDEX IF NOT EXISTS idx_exam_step_pause_peserta ON exam_step_pause(peserta_id);

CREATE TABLE IF NOT EXISTS server_beat (id INTEGER PRIMARY KEY CHECK(id=1), at_ms INTEGER NOT NULL);

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS exam_step_held AFTER UPDATE OF locked,transfer_pending ON cek_login
WHEN COALESCE(OLD.locked,0)+COALESCE(OLD.transfer_pending,0)=0 AND COALESCE(NEW.locked,0)+COALESCE(NEW.transfer_pending,0)>0
 AND EXISTS(SELECT 1 FROM exam_step WHERE attempt_id=NEW.attempt_id)
BEGIN
 INSERT INTO exam_step_pause(attempt_id,peserta_id,from_ms) VALUES(NEW.attempt_id,NEW.peserta_id,CAST((julianday('now')-2440587.5)*86400000 AS INTEGER));
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS exam_step_released AFTER UPDATE OF locked,transfer_pending ON cek_login
WHEN COALESCE(OLD.locked,0)+COALESCE(OLD.transfer_pending,0)>0 AND COALESCE(NEW.locked,0)+COALESCE(NEW.transfer_pending,0)=0
BEGIN
 UPDATE exam_step_pause SET to_ms=CAST((julianday('now')-2440587.5)*86400000 AS INTEGER) WHERE attempt_id=NEW.attempt_id AND to_ms IS NULL;
END;
-- +goose StatementEnd
