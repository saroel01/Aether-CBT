package db

import "testing"

func TestSplitSQLTriggerBlock(t *testing.T) {
	content := `CREATE TABLE foo (n TEXT);
-- +goose StatementBegin
CREATE TRIGGER setfoo AFTER INSERT ON foo BEGIN
 UPDATE foo SET n='x;--';
 UPDATE foo SET n=n;
END;
-- +goose StatementEnd
UPDATE foo SET n='ok';`
	got := splitSQLStatements(content)
	if len(got) != 3 {
		t.Fatalf("want 3 statements, got %q", got)
	}
}
