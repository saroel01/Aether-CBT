package db

import "testing"

// The rebuild keeps every assignment, its ID and what refers to it, and then accepts a room
// with one supervisor.
func TestSingleSupervisorMigration(t *testing.T) {
	d, cleanup := newTestDB(t)
	defer cleanup()
	d.SetMaxOpenConns(1)
	exec := func(q string) {
		t.Helper()
		if _, err := d.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	files, err := loadMigrationFiles("")
	if err != nil {
		t.Fatal(err)
	}
	exec("CREATE TABLE schema_migrations(version TEXT PRIMARY KEY)")
	for _, f := range files {
		if f.name >= flexibleStaffing {
			break
		}
		if err := applyMigrationFile(d, f); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT OR IGNORE INTO tenants(id,slug,name) VALUES(1,'demo','Test')")
	exec("INSERT INTO teacher_account(id,tenant_id,username,name,password_hash) VALUES(7,1,'a','A','-'),(8,1,'b','B','-')")
	const columns = `INSERT INTO invigilation(id,tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,
 teacher1_id,teacher2_id,teacher1_name,teacher2_name,teacher1_code,teacher2_code,state,created_by) VALUES`
	exec(columns + "(5,1,1,1,1,'x','y','1','1','R','E','S','W',7,8,'A','B','AA','BB','published',1),(40,1,2,1,1,'x','y','1','1','R','E','S','W',7,8,'A','B','','','replaced',1)")
	exec("DELETE FROM invigilation WHERE id=40")
	lone := columns + "(NULL,1,3,1,1,'x','y','1','1','R','E','S','W',7,NULL,'A','','','','published',1)"
	if _, err := d.Exec(lone); err == nil {
		t.Fatal("the old schema should require two supervisors")
	}
	if err := RunMigrations(d, ""); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPragmas(d); err != nil {
		t.Fatal(err)
	}
	exec(lone)
	for _, q := range []string{
		"SELECT count(*) FROM invigilation WHERE id=5 AND teacher1_id=7 AND teacher2_id=8 AND teacher2_code='BB' AND state='published'",
		"SELECT count(*) FROM invigilation WHERE id=41 AND teacher2_id IS NULL",
	} {
		var n int
		if err := d.QueryRow(q).Scan(&n); err != nil || n != 1 {
			t.Fatalf("%s: %d %v", q, n, err)
		}
	}
	exec("SELECT * FROM staffing_change_slots LIMIT 0")
	if _, err := d.Exec(columns + "(NULL,1,4,1,1,'x','y','1','1','R','E','S','W',NULL,8,'','B','','','published',1)"); err == nil {
		t.Fatal("a published room needs its first supervisor")
	}
}
