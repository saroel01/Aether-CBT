-- Students named for a quiz have no room.
CREATE TABLE exam_session_peserta_new (
    session_id INTEGER NOT NULL REFERENCES exam_session(id) ON DELETE CASCADE,
    peserta_id INTEGER NOT NULL REFERENCES peserta(id),
    ruang_id INTEGER REFERENCES ruang(id),
    source_session_id INTEGER NOT NULL REFERENCES exam_session(id),
    PRIMARY KEY (session_id, peserta_id)
) WITHOUT ROWID;
INSERT INTO exam_session_peserta_new(session_id,peserta_id,ruang_id,source_session_id)
 SELECT session_id,peserta_id,ruang_id,source_session_id FROM exam_session_peserta;
DROP TABLE exam_session_peserta;
ALTER TABLE exam_session_peserta_new RENAME TO exam_session_peserta;
CREATE INDEX idx_exam_session_peserta_student ON exam_session_peserta(peserta_id);
CREATE INDEX idx_exam_session_peserta_room ON exam_session_peserta(ruang_id);
CREATE INDEX idx_exam_session_peserta_source ON exam_session_peserta(source_session_id);
