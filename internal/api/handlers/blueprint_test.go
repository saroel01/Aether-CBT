package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/api/middleware"
	"github.com/saroel01/aether-cbt/internal/blueprint"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/testutil"
	"github.com/xuri/excelize/v2"
)

const planURL = "/api/admin/soal-packages/10/blueprint"

func planApp(role string) *fiber.App {
	app := scopeApp(role, 1)
	RegisterBlueprintRoutes(app.Group("/api"), middleware.RequireRoles("admin", "superadmin"))
	return app
}

func seedPlan(t *testing.T) *fiber.App {
	d := seedScopeFixture(t)
	testutil.SeedTenant(t, d, 2, "other", "Other")
	testutil.SeedSoalPackage(t, d, 30, 2, "Other quiz", "uc")
	key := ispring.AnswerKey{Version: 1, Groups: []ispring.KeyGroup{{Title: "Kelompok", Selection: "randomSelection", RandomCount: 1, QuestionIDs: []string{"q1", "q2", "q3"}}},
		Questions: []ispring.KeyQuestion{{ID: "q1", Type: "Essay", Text: "Pertanyaan", Correct: []string{"Rahasia"}}, {ID: "q2", Type: "MultipleChoice", Text: "Sama", Choices: []string{"A", "B"}}, {ID: "q3", Type: "MultipleChoice", Text: "Sama"}}}
	encoded, _ := json.Marshal(key)
	if _, err := d.Exec("UPDATE soal_package SET answer_key=? WHERE id IN(10,30)", string(encoded)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("UPDATE hasil_tes SET analysis_package_id=10,analysis_class_id=1,analysis_key_hash=? WHERE id=1", submission.PayloadHash(string(encoded))); err != nil {
		t.Fatal(err)
	}
	return planApp("admin")
}

func TestBlueprintScopeAndPartialUpdates(t *testing.T) {
	app := seedPlan(t)
	for _, role := range []string{"student", "teacher", "supervisor"} {
		scoped := planApp(role)
		for _, req := range [][2]string{{"GET", ""}, {"PUT", ""}, {"GET", "/template"}, {"POST", "/preview"}} {
			if r := doJSON(t, scoped, req[0], planURL+req[1], nil); r.StatusCode != 403 {
				t.Fatalf("%s %v: %d", role, req, r.StatusCode)
			}
		}
	}
	for id, want := range map[string]int{"30": 404, "20": 422, "-1": 400} {
		if r, _ := getRaw(t, app, strings.Replace(planURL, "10", id, 1)); r.StatusCode != want {
			t.Fatalf("%s: %d", id, r.StatusCode)
		}
	}
	resp, body := getRaw(t, planApp("superadmin"), planURL)
	var got struct {
		Data struct {
			Revision  string
			Version   int
			Questions []map[string]any
		}
	}
	if resp.StatusCode != 200 || strings.Contains(body, "Rahasia") || json.Unmarshal([]byte(body), &got) != nil || got.Data.Revision == "" || got.Data.Version != 0 || len(got.Data.Questions) != 3 || got.Data.Questions[1]["question_id"] != "q2" {
		t.Fatal(body)
	}
	_, before := getRaw(t, app, "/item-analysis")
	send := func(v int, want int, rows string) {
		t.Helper()
		b := fmt.Sprintf(`{"version":%d,"revision":%q,"changes":[%s]}`, v, got.Data.Revision, rows)
		r := doJSON(t, app, "PUT", planURL, strings.NewReader(b))
		msg, _ := io.ReadAll(r.Body)
		if r.StatusCode != want {
			t.Fatalf("status=%d want %d: %s", r.StatusCode, want, msg)
		}
	}
	one := `{"question_id":"q1","material":"Atom","tp":"Ion","indicator":"Positif"}`
	two := `{"question_id":"q2","material":"Atom","tp":"Ion","indicator":""}`
	for _, bad := range []string{one + "," + one, one + "," + strings.Replace(two, "q2", "missing", 1), one + ",{}", strings.Replace(one, "Ion", strings.Repeat("a", 501), 1)} {
		send(0, 400, bad)
	}
	send(0, 200, one)
	send(0, 409, two)
	send(1, 200, two)
	_, after := getRaw(t, app, "/item-analysis")
	if before != after {
		t.Fatal("old analysis changed")
	}
	const detail = "/item-analysis?view=responses"
	_, body = getRaw(t, app, detail)
	var data struct {
		Data struct {
			Items    []map[string]any
			Coverage []map[string]any `json:"tp_coverage"`
		}
	}
	if json.Unmarshal([]byte(body), &data) != nil || len(data.Data.Items) != 4 || len(data.Data.Coverage) != 1 {
		t.Fatal(body)
	}
	for _, q := range data.Data.Items {
		mapped := q["soal_package_id"] == 10.0 && q["question_id"] != "q3"
		if mapped != (q["material"] == "Atom" && q["tp"] == "Ion") {
			t.Fatal(q)
		}
	}
	if row := data.Data.Coverage[0]; row["mapped_questions"] != 2.0 || row["observed_questions"] != 1.0 || row["presentations"] != 1.0 || row["bank_complete"] != true {
		t.Fatal(row)
	}
	_, body = getRaw(t, planApp("supervisor"), detail)
	if strings.Contains(body, "q2") || !strings.Contains(body, `"mapped_questions":1`) || !strings.Contains(body, `"bank_complete":false`) {
		t.Fatal(body)
	}
	send(2, 200, `{"question_id":"q1","material":"","tp":"","indicator":""}`)
	_, body = getRaw(t, app, detail)
	if strings.Contains(body, "Positif") || !strings.Contains(body, "Atom") {
		t.Fatal(body)
	}
	if _, err := db.DB.Exec("UPDATE soal_package SET answer_key=replace(answer_key,'Pertanyaan','Baru') WHERE id=10"); err != nil {
		t.Fatal(err)
	}
	send(3, 409, one)
	for _, path := range []string{detail, planURL} {
		_, body = getRaw(t, app, path)
		if strings.Contains(body, "Atom") {
			t.Fatal(body)
		}
	}
}

func TestBlueprintFilePreviewNeverWrites(t *testing.T) {
	app := seedPlan(t)
	r, original := getRaw(t, app, planURL+"/template")
	if r.StatusCode != 200 {
		t.Fatal(original)
	}
	f, err := excelize.OpenReader(strings.NewReader(original))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for cell, value := range map[string]string{"E4": "Termokimia", "F6": "Daya", "I6": "wrong-version"} {
		if err := f.SetCellStr("Kisi-kisi", cell, value); err != nil {
			t.Fatal(err)
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	r = newMultipartUpload(t, app, planURL+"/preview", "test.xlsx", buf.Bytes())
	b, _ := io.ReadAll(r.Body)
	if r.StatusCode != 200 || !bytes.Contains(b, []byte(`"status":"matched"`)) || !bytes.Contains(b, []byte(`"status":"unmatched"`)) || !bytes.Contains(b, []byte("Termokimia")) {
		t.Fatalf("%d: %s", r.StatusCode, b)
	}
	_, body := getRaw(t, app, planURL)
	if strings.Contains(body, "Termokimia") || !strings.Contains(body, `"version":0`) {
		t.Fatal(body)
	}
}

func TestBlueprintSuggestHonorsEvidence(t *testing.T) {
	d := &blueprintDocument{Revision: "rev", Version: 1, Questions: []blueprintQuestion{
		{ID: "a", Position: 1, Text: "Pertanyaan", Group: "Satu", Type: "essayQuestion", blueprintLabels: blueprintLabels{TP: "Lama"}},
		{ID: "b", Position: 2, Text: "Sama", Type: "multipleChoiceQuestion"},
		{ID: "c", Position: 3, Text: "Sama", Type: "multipleChoiceQuestion"},
	}}
	for _, tc := range []struct {
		row  blueprint.Row
		want string
	}{
		{blueprint.Row{Positions: []int{1}, Material: "Baru"}, "review"},
		{blueprint.Row{Text: "Sama", Material: "A"}, "unmatched"},
		{blueprint.Row{Text: "Pertanyaan", Material: "A"}, "review"},
		{blueprint.Row{Positions: []int{4}, TP: "A"}, "unmatched"},
		{blueprint.Row{Positions: []int{2}, TP: "A", Group: "Kedua"}, "unmatched"},
		{blueprint.Row{Positions: []int{2}, TP: "A", Type: "PG"}, "review"},
		{blueprint.Row{Positions: []int{2}, TP: "A", Type: "Esai"}, "unmatched"},
		{blueprint.Row{Positions: []int{2}, ID: "a", Fingerprint: d.fingerprint(), TP: "A"}, "unmatched"},
		{blueprint.Row{Positions: []int{1}, ID: "a", Fingerprint: d.fingerprint(), Text: "Pertanyaan", Group: "Satu", Type: "Esai", TP: "Baru"}, "review"},
		{blueprint.Row{Positions: []int{1}, ID: "a", Fingerprint: "old", TP: "A"}, "unmatched"},
		{blueprint.Row{Positions: []int{1}, Text: "Lain", TP: "A"}, "unmatched"},
	} {
		rows, err := d.suggest([]blueprint.Row{tc.row})
		if err != nil || len(rows) != 1 || rows[0].Status != tc.want {
			t.Errorf("source=%+v want %s got %+v %v", tc.row, tc.want, rows, err)
		}
	}
	rows, err := d.suggest([]blueprint.Row{{Positions: []int{1, 2}, TP: "New"}, {Positions: []int{2}, Material: "Overwrite"}})
	if err != nil || len(rows) != 3 || rows[0].Status != "review" || rows[1].Status != "unmatched" || rows[2].Status != "unmatched" {
		t.Fatal(rows, err)
	}
}

func TestBlueprintDuplicateIdentityRejectedEvenIfOtherRowChanged(t *testing.T) {
	d := &blueprintDocument{Revision: "old", Questions: []blueprintQuestion{
		{ID: "x", Position: 1, Text: "Soal A", Type: "essayQuestion"},
		{ID: "y", Position: 2, Text: "Soal B", Type: "essayQuestion"},
	}}
	first := blueprint.Row{Number: 4, ID: "x", Fingerprint: d.fingerprint(), Positions: []int{1}, Text: "Soal A", Type: "Esai", TP: "TP-1"}
	second := first
	second.Number, second.Text, second.Positions = 5, "Soal B", []int{2}
	rows, err := d.suggest([]blueprint.Row{first, second})
	if err != nil || len(rows) != 2 || rows[0].Status != "unmatched" || rows[1].Status != "unmatched" {
		t.Fatal(rows, err)
	}
}

func TestBlueprintBulkConflictKeepsOriginalScores(t *testing.T) {
	app := seedPlan(t)
	_, body := getRaw(t, app, planURL)
	var initial struct{ Data blueprintDocument }
	if err := json.Unmarshal([]byte(body), &initial); err != nil {
		t.Fatal(err)
	}
	d := initial.Data
	original := d.fingerprint()
	patch := fmt.Sprintf(`{"revision":%q,"version":0,"changes":[{"question_id":"q1","material":"A","tp":"T1","indicator":"I1"},{"question_id":"q2","material":"B","tp":"T2","indicator":"I2"}]}`, d.Revision)
	if r := doJSON(t, app, "PUT", planURL, strings.NewReader(patch)); r.StatusCode != 200 {
		t.Fatal(r.StatusCode)
	}
	_, body = getRaw(t, app, planURL)
	var updated struct{ Data blueprintDocument }
	if err := json.Unmarshal([]byte(body), &updated); err != nil {
		t.Fatal(err)
	}
	other := updated.Data
	if other.Version != 1 || other.Questions[0].Material != "A" || other.Questions[1].Indicator != "I2" || other.Questions[2].TP != "" {
		t.Fatal(body)
	}
	rows, err := other.suggest([]blueprint.Row{{Number: 4, ID: "q1", Fingerprint: original, Positions: []int{1}, Text: "Pertanyaan", Group: "Kelompok", Type: "Esai", Material: "B"}})
	if err != nil || len(rows) != 1 || rows[0].Status != "unmatched" {
		t.Fatal(rows, err)
	}
	rows, err = other.suggest([]blueprint.Row{{Number: 1, Positions: []int{1}, Material: "C"}})
	if err != nil || len(rows) != 1 || rows[0].Status != "review" || rows[0].Material != "C" || rows[0].TP != "T1" || rows[0].Indicator != "I1" {
		t.Fatal(rows, err)
	}
	var n int
	if err := db.DB.QueryRow(`SELECT COUNT(*) FROM hasil_tes h JOIN hasil_tes_detail hd ON h.id=hd.hasil_tes_id WHERE (h.id=1 AND h.skor=10 AND hd.awarded_points=10 AND hd.user_answer='jawab A') OR (h.id=2 AND h.skor=0 AND hd.awarded_points=0 AND hd.user_answer='jawab B')`).Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}

func TestBlueprintRejectsNonExcelBeforeParsing(t *testing.T) {
	app := seedPlan(t)
	for _, ext := range []string{".docx", ".xls", ".xlsm", ".zip"} {
		resp := newMultipartUpload(t, app, planURL+"/preview", "kisi-kisi"+ext, []byte("not a workbook"))
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 415 || !bytes.Contains(b, []byte(".xlsx")) {
			t.Fatalf("invalid format %s: %d %s", ext, resp.StatusCode, b)
		}
	}
}
