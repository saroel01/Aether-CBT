package handlers

import (
	"encoding/csv"
	"io"
	"strings"
	"testing"
)

func TestStudentCSVTemplateOnlyContainsImportHeaders(t *testing.T) {
	seedScopeFixture(t)
	app := scopeApp("admin", 1)
	app.Get("/download-template", DownloadStudentsCSVTemplate)
	r, raw := getRaw(t, app, "/download-template")
	if r.StatusCode != 200 || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/csv") {
		t.Fatalf("template response: status %d, type %q", r.StatusCode, r.Header.Get("Content-Type"))
	}
	payload, hasBOM := strings.CutPrefix(raw, "\ufeff")
	if !hasBOM {
		t.Fatal("missing UTF-8 marker for spreadsheets")
	}
	reader := csv.NewReader(strings.NewReader(payload))
	header, err := reader.Read()
	if err != nil || strings.Join(header, ",") != "no_id,nama_peserta,kelas,ruang,jenis_kelamin,password" {
		t.Fatal("template columns do not match the import format")
	}
	if _, err := reader.Read(); err != io.EOF {
		t.Fatal("template must end after the header, without prefilled rows")
	}
}
