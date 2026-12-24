package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
)

const (
	retireRoomLogin  = "055_retire_room_login.sql"
	flexibleStaffing = "072_single_supervisor.sql"
	roomlessStudents = "074_named_students_without_room.sql"
)

// SQLite's DROP TABLE invokes ON DELETE cascades when foreign keys are
// enabled. Both pragmas must be set outside BEGIN, on this connection only.
// legacy_alter_table lets views reference the temporarily absent room table.
func rebuildRooms(database *sql.DB, mf migrationFile) error {
	ctx := context.Background()
	cols, err := tableColumns(ctx, database, "ruang")
	if err != nil {
		return err
	}
	_, extra := diffColumnSet(cols, []string{"id", "tenant_id", "nama_ruang", "username", "password_hash", "token_version", "created_at", "updated_at", "deleted_at"})
	if len(extra) > 0 {
		return fmt.Errorf("unexpected room columns: %v", extra)
	}
	users, err := tableColumns(ctx, database, "users")
	if err != nil {
		return err
	}
	_, extra = diffColumnSet(users, []string{"id", "tenant_id", "username", "password_hash", "role", "ruang_id", "full_name", "is_active", "last_login", "created_at", "updated_at", "deleted_at", "token_version"})
	if len(extra) > 0 {
		return fmt.Errorf("unexpected users columns: %v", extra)
	}
	return rebuildTables(database, mf, func(tx *sql.Tx) error {
		// Early, unversioned installs did not always track timestamps.
		for _, col := range []string{"created_at", "updated_at", "deleted_at"} {
			if _, ok := cols[col]; !ok {
				if _, err := tx.Exec("ALTER TABLE ruang ADD COLUMN " + col + " DATETIME"); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// rebuildTables runs a file that replaces referenced tables. SQLite cannot change a CHECK or
// a UNIQUE in place, and dropping a parent table fires its foreign keys, so the connection is
// pinned with enforcement off and the file commits only if it breaks no reference.
func rebuildTables(database *sql.DB, mf migrationFile, prepare func(*sql.Tx) error) (err error) {
	ctx := context.Background()
	conn, err := database.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var fk, legacy int
	if err = conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil {
		return err
	}
	if err = conn.QueryRowContext(ctx, "PRAGMA legacy_alter_table").Scan(&legacy); err != nil {
		return err
	}
	defer func() {
		if _, e := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA foreign_keys=%d; PRAGMA legacy_alter_table=%d", fk, legacy)); e != nil {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			if err == nil {
				err = e
			}
		}
	}()
	if _, err = conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF; PRAGMA legacy_alter_table=ON"); err != nil {
		return err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Preserve existing diagnostics on pre-versioning installations, but do
	// not commit a migration that creates even one new broken reference.
	if _, err = tx.Exec("CREATE TEMP TABLE fk_before_rebuild AS SELECT * FROM pragma_foreign_key_check"); err != nil {
		return err
	}
	if prepare != nil {
		if err = prepare(tx); err != nil {
			return err
		}
	}
	// Do not silently skip any failed rebuild statement, even a name collision.
	for _, statement := range splitSQLStatements(string(mf.content)) {
		if _, err = tx.Exec(statement); err != nil {
			return fmt.Errorf("%.60s: %w", statement, err)
		}
	}
	var newViolations int
	if err = tx.QueryRow("SELECT count(*) FROM (SELECT * FROM pragma_foreign_key_check EXCEPT SELECT * FROM temp.fk_before_rebuild)").Scan(&newViolations); err != nil {
		return err
	}
	if newViolations > 0 {
		return fmt.Errorf("new foreign key violations after rebuilding tables: %d", newViolations)
	}
	if _, err = tx.Exec("DROP TABLE temp.fk_before_rebuild"); err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT INTO schema_migrations(version) VALUES (?)", mf.name); err != nil {
		return err
	}
	return tx.Commit()
}
