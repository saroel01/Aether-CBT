-- Keep the authenticated snapshot reproducible until results are transferred.
CREATE VIEW IF NOT EXISTS exam_handoff_scope_lock AS
SELECT h.tenant_id,h.session_id,s.exam_id,e.mapel_id,e.soal_package_id
FROM exam_handoff h JOIN exam_session s ON s.id=h.session_id AND s.tenant_id=h.tenant_id
JOIN exam e ON e.id=s.exam_id AND e.tenant_id=s.tenant_id
WHERE h.state IN ('assigned','imported','active','sealed');

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_school_update
BEFORE UPDATE OF slug,name,is_active,deleted_at ON tenants
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock WHERE tenant_id=OLD.id)
AND NOT (NEW.slug=OLD.slug AND NEW.name=OLD.name AND NEW.is_active=OLD.is_active AND NEW.deleted_at IS OLD.deleted_at)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_exam_update
BEFORE UPDATE OF mapel_id,tingkat,soal_package_id,durasi_menit,kkm,shuffle_questions,shuffle_answers,nama,deleted_at,tenant_id ON exam
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.exam_id=OLD.id AND h.tenant_id=OLD.tenant_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_exam_delete
BEFORE DELETE ON exam
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.exam_id=OLD.id AND h.tenant_id=OLD.tenant_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_soal_package_update
BEFORE UPDATE OF package_uuid,entry_path,checksum,answer_key,answer_key_status,client_key_exposure,deleted_at,tenant_id ON soal_package
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.soal_package_id=OLD.id AND h.tenant_id=OLD.tenant_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_soal_package_delete
BEFORE DELETE ON soal_package
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.soal_package_id=OLD.id AND h.tenant_id=OLD.tenant_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_mapel_update
BEFORE UPDATE OF kode_mapel,nama_mapel,deleted_at,tenant_id ON mapel
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.mapel_id=OLD.id AND h.tenant_id=OLD.tenant_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_mapel_delete
BEFORE DELETE ON mapel
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.mapel_id=OLD.id AND h.tenant_id=OLD.tenant_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_kelas_update
BEFORE UPDATE OF nama_kelas,tingkat,deleted_at,tenant_id ON kelas
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h JOIN exam_session_kelas x ON x.session_id=h.session_id WHERE x.kelas_id=OLD.id AND h.tenant_id=OLD.tenant_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_kelas_delete
BEFORE DELETE ON kelas
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h JOIN exam_session_kelas x ON x.session_id=h.session_id WHERE x.kelas_id=OLD.id AND h.tenant_id=OLD.tenant_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_ruang_update
BEFORE UPDATE OF nama_ruang,deleted_at,tenant_id ON ruang
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h JOIN exam_session_ruang x ON x.session_id=h.session_id WHERE x.ruang_id=OLD.id AND h.tenant_id=OLD.tenant_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_ruang_delete
BEFORE DELETE ON ruang
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h JOIN exam_session_ruang x ON x.session_id=h.session_id WHERE x.ruang_id=OLD.id AND h.tenant_id=OLD.tenant_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_roster_update
BEFORE UPDATE OF no_id,nama_peserta,kelas_id,ruang_id,deleted_at,tenant_id ON peserta
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h
 JOIN exam_session_kelas k ON k.session_id=h.session_id AND k.kelas_id=OLD.kelas_id
 WHERE h.tenant_id=OLD.tenant_id AND (coalesce(OLD.ruang_id,0)=0 OR EXISTS
 (SELECT 1 FROM exam_session_ruang x WHERE x.session_id=h.session_id AND x.ruang_id=OLD.ruang_id))) OR EXISTS(SELECT 1 FROM exam_handoff_scope_lock h
 JOIN exam_session_kelas k ON k.session_id=h.session_id AND k.kelas_id=NEW.kelas_id
 WHERE h.tenant_id=NEW.tenant_id AND (coalesce(NEW.ruang_id,0)=0 OR EXISTS
 (SELECT 1 FROM exam_session_ruang x WHERE x.session_id=h.session_id AND x.ruang_id=NEW.ruang_id)))
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_roster_insert
BEFORE INSERT ON peserta
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h
 JOIN exam_session_kelas k ON k.session_id=h.session_id AND k.kelas_id=NEW.kelas_id
 WHERE h.tenant_id=NEW.tenant_id AND (coalesce(NEW.ruang_id,0)=0 OR EXISTS
 (SELECT 1 FROM exam_session_ruang x WHERE x.session_id=h.session_id AND x.ruang_id=NEW.ruang_id)))
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_roster_delete
BEFORE DELETE ON peserta
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h
 JOIN exam_session_kelas k ON k.session_id=h.session_id AND k.kelas_id=OLD.kelas_id
 WHERE h.tenant_id=OLD.tenant_id AND (coalesce(OLD.ruang_id,0)=0 OR EXISTS
 (SELECT 1 FROM exam_session_ruang x WHERE x.session_id=h.session_id AND x.ruang_id=OLD.ruang_id)))
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_question_blueprint_insert
BEFORE INSERT ON question_blueprint
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.soal_package_id=NEW.package_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_question_blueprint_update
BEFORE UPDATE ON question_blueprint
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.soal_package_id=OLD.package_id) OR EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.soal_package_id=NEW.package_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_question_blueprint_delete
BEFORE DELETE ON question_blueprint
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.soal_package_id=OLD.package_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_exam_session_kelas_insert
BEFORE INSERT ON exam_session_kelas
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.session_id=NEW.session_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_exam_session_kelas_update
BEFORE UPDATE ON exam_session_kelas
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.session_id=OLD.session_id) OR EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.session_id=NEW.session_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_exam_session_kelas_delete
BEFORE DELETE ON exam_session_kelas
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.session_id=OLD.session_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_exam_session_ruang_insert
BEFORE INSERT ON exam_session_ruang
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.session_id=NEW.session_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_exam_session_ruang_update
BEFORE UPDATE ON exam_session_ruang
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.session_id=OLD.session_id) OR EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.session_id=NEW.session_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_exam_session_ruang_delete
BEFORE DELETE ON exam_session_ruang
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.session_id=OLD.session_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_signed_exam_documents_insert
BEFORE INSERT ON signed_exam_documents
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.session_id=NEW.session_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_signed_exam_documents_update
BEFORE UPDATE ON signed_exam_documents
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.session_id=OLD.session_id) OR EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.session_id=NEW.session_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_signed_exam_documents_delete
BEFORE DELETE ON signed_exam_documents
WHEN EXISTS(SELECT 1 FROM exam_handoff_scope_lock h WHERE h.session_id=OLD.session_id)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_hasil_tes_detail_insert
BEFORE INSERT ON hasil_tes_detail
WHEN EXISTS(SELECT 1 FROM exam_handoff h JOIN hasil_tes r ON r.exam_session_id=h.session_id AND r.tenant_id=h.tenant_id WHERE r.id=NEW.hasil_tes_id AND h.state IN ('assigned','imported','sealed'))
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_hasil_tes_detail_update
BEFORE UPDATE ON hasil_tes_detail
WHEN EXISTS(SELECT 1 FROM exam_handoff h JOIN hasil_tes r ON r.exam_session_id=h.session_id AND r.tenant_id=h.tenant_id WHERE r.id=OLD.hasil_tes_id AND h.state IN ('assigned','imported','sealed')) OR EXISTS(SELECT 1 FROM exam_handoff h JOIN hasil_tes r ON r.exam_session_id=h.session_id AND r.tenant_id=h.tenant_id WHERE r.id=NEW.hasil_tes_id AND h.state IN ('assigned','imported','sealed'))
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_scope_hasil_tes_detail_delete
BEFORE DELETE ON hasil_tes_detail
WHEN EXISTS(SELECT 1 FROM exam_handoff h JOIN hasil_tes r ON r.exam_session_id=h.session_id AND r.tenant_id=h.tenant_id WHERE r.id=OLD.hasil_tes_id AND h.state IN ('assigned','imported','sealed'))
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_active_session_fixed
BEFORE UPDATE ON exam_session
WHEN EXISTS(SELECT 1 FROM exam_handoff WHERE session_id=OLD.id AND direction='destination' AND state='active')
 AND NOT (NEW.id=OLD.id AND NEW.tenant_id=OLD.tenant_id AND NEW.exam_id=OLD.exam_id AND NEW.nama IS OLD.nama
 AND unixepoch(NEW.waktu_mulai)=unixepoch(OLD.waktu_mulai) AND unixepoch(NEW.waktu_selesai)=unixepoch(OLD.waktu_selesai) AND NEW.deleted_at IS OLD.deleted_at
 AND NEW.key_exposure_policy=OLD.key_exposure_policy AND NEW.created_at IS OLD.created_at)
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS handoff_active_session_delete
BEFORE DELETE ON exam_session
WHEN EXISTS(SELECT 1 FROM exam_handoff WHERE session_id=OLD.id AND direction='destination' AND state='active')
BEGIN
 SELECT RAISE(ABORT,'exam handoff keeps this data fixed until return');
END;
-- +goose StatementEnd
