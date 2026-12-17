-- Teaching authorization is separate from room/session invigilation.
CREATE TABLE teaching_assignment (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id INTEGER NOT NULL REFERENCES tenants(id),
    teacher_id INTEGER NOT NULL REFERENCES teacher_account(id),
    class_id INTEGER NOT NULL REFERENCES kelas(id),
    subject_id INTEGER NOT NULL REFERENCES mapel(id),
    academic_year TEXT NOT NULL CHECK(length(academic_year)=9),
    semester INTEGER NOT NULL CHECK(semester IN (1,2)),
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    revoked_at DATETIME
);
CREATE UNIQUE INDEX idx_teaching_assignment_active ON teaching_assignment(tenant_id,teacher_id,class_id,subject_id,academic_year,semester)
 WHERE revoked_at IS NULL;

CREATE TABLE teaching_package (
    package_id INTEGER PRIMARY KEY REFERENCES soal_package(id),
    tenant_id INTEGER NOT NULL REFERENCES tenants(id),
    teacher_id INTEGER NOT NULL REFERENCES teacher_account(id),
    subject_id INTEGER NOT NULL REFERENCES mapel(id),
    academic_year TEXT NOT NULL CHECK(length(academic_year)=9),
    semester INTEGER NOT NULL CHECK(semester IN (1,2))
);
CREATE INDEX idx_teaching_packages_owner ON teaching_package(tenant_id,teacher_id,package_id);

CREATE TABLE teaching_package_class (
    package_id INTEGER NOT NULL REFERENCES teaching_package(package_id),
    class_id INTEGER NOT NULL REFERENCES kelas(id),
    assignment_id INTEGER NOT NULL REFERENCES teaching_assignment(id),
    PRIMARY KEY(package_id,class_id)
);

CREATE TABLE teaching_event (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id INTEGER NOT NULL REFERENCES tenants(id),
    actor_role TEXT NOT NULL,
    actor_id INTEGER NOT NULL,
    teacher_id INTEGER NOT NULL REFERENCES teacher_account(id),
    action TEXT NOT NULL CHECK(action IN ('assign','revoke','upload','blueprint')),
    assignment_id INTEGER REFERENCES teaching_assignment(id),
    package_id INTEGER REFERENCES teaching_package(package_id),
    version INTEGER,
    occurred_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- The package owner selected class/subject at upload. Schedule writes must
-- preserve that match regardless of the order used by the admin UI.
-- +goose StatementBegin
CREATE TRIGGER teaching_package_exam_scope_insert BEFORE INSERT ON exam
WHEN EXISTS(SELECT 1 FROM teaching_package tp WHERE tp.tenant_id=NEW.tenant_id
  AND tp.package_id=NEW.soal_package_id AND tp.subject_id<>NEW.mapel_id)
BEGIN
 SELECT RAISE(ABORT, 'teaching subject mismatch');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER teaching_package_exam_scope_update BEFORE UPDATE OF mapel_id,soal_package_id ON exam
WHEN EXISTS(SELECT 1 FROM teaching_package tp WHERE tp.tenant_id=NEW.tenant_id
  AND tp.package_id=NEW.soal_package_id AND tp.subject_id<>NEW.mapel_id)
BEGIN
 SELECT RAISE(ABORT, 'teaching subject mismatch');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER teaching_package_exam_frozen BEFORE UPDATE OF mapel_id,soal_package_id ON exam
WHEN (NEW.soal_package_id IS NOT OLD.soal_package_id OR NEW.mapel_id<>OLD.mapel_id)
 AND EXISTS(SELECT 1 FROM teaching_package tp WHERE tp.tenant_id=NEW.tenant_id
   AND tp.package_id IN (NEW.soal_package_id,OLD.soal_package_id))
 AND EXISTS(SELECT 1 FROM exam_session s WHERE s.tenant_id=NEW.tenant_id AND s.exam_id=NEW.id
   AND s.status IN ('terjadwal','aktif','selesai') AND s.deleted_at IS NULL)
BEGIN
 SELECT RAISE(ABORT, 'teaching revision frozen');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER teaching_package_scope_existing_classes BEFORE UPDATE OF soal_package_id ON exam
WHEN EXISTS(SELECT 1 FROM teaching_package tp JOIN exam_session s ON s.tenant_id=tp.tenant_id AND s.exam_id=NEW.id
   JOIN exam_session_kelas sk ON sk.session_id=s.id
   WHERE tp.tenant_id=NEW.tenant_id AND tp.package_id=NEW.soal_package_id AND s.deleted_at IS NULL
   AND NOT EXISTS(SELECT 1 FROM teaching_package_class pc WHERE pc.package_id=tp.package_id AND pc.class_id=sk.kelas_id))
BEGIN
 SELECT RAISE(ABORT, 'teaching class mismatch');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER teaching_package_scope_session_update BEFORE UPDATE OF exam_id ON exam_session
WHEN EXISTS(SELECT 1 FROM teaching_package tp JOIN exam e ON e.tenant_id=tp.tenant_id AND e.id=NEW.exam_id
   JOIN exam_session_kelas sk ON sk.session_id=NEW.id
   WHERE tp.tenant_id=NEW.tenant_id AND tp.package_id=e.soal_package_id
   AND NOT EXISTS(SELECT 1 FROM teaching_package_class pc WHERE pc.package_id=tp.package_id AND pc.class_id=sk.kelas_id))
BEGIN
 SELECT RAISE(ABORT, 'teaching class mismatch');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER teaching_package_scope_session_frozen BEFORE UPDATE OF exam_id ON exam_session
WHEN NEW.exam_id<>OLD.exam_id AND OLD.status IN ('terjadwal','aktif','selesai')
 AND EXISTS(SELECT 1 FROM teaching_package tp JOIN exam e ON e.soal_package_id=tp.package_id AND e.tenant_id=tp.tenant_id
   WHERE tp.tenant_id=NEW.tenant_id AND e.id IN (NEW.exam_id,OLD.exam_id))
BEGIN
 SELECT RAISE(ABORT, 'teaching revision frozen');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER teaching_package_scope_add_class BEFORE INSERT ON exam_session_kelas
WHEN EXISTS(SELECT 1 FROM teaching_package tp JOIN exam e ON e.soal_package_id=tp.package_id AND e.tenant_id=tp.tenant_id
   JOIN exam_session s ON s.exam_id=e.id AND s.tenant_id=e.tenant_id
   WHERE s.id=NEW.session_id
   AND NOT EXISTS(SELECT 1 FROM teaching_package_class pc WHERE pc.package_id=tp.package_id AND pc.class_id=NEW.kelas_id))
BEGIN
 SELECT RAISE(ABORT, 'teaching class mismatch');
END;
-- +goose StatementEnd
