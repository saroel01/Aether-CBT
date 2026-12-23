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
		for _, req := range [][2]string{{"GET", ""}, {"PUT", ""}, {"GET", "/template"}, {"GET", "/document"}, {"POST", "/preview"}} {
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
	if r, b := getRaw(t, planApp("supervisor"), detail); r.StatusCode != 403 || strings.Contains(b, "q2") {
		t.Fatal("retired room access", r.StatusCode)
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
	for cell, value := range map[string]string{"D6": "Termokimia", "E8": "Daya", "B8": "Soal lain", "I8": "bukan-id"} {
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

func planDocument(questions ...blueprintQuestion) *blueprintDocument {
	d := &blueprintDocument{Revision: "rev", Questions: questions, byID: map[string]int{}}
	for i, q := range questions {
		d.byID[q.ID] = i
	}
	return d
}

func TestBlueprintSuggestHonorsEvidence(t *testing.T) {
	d := planDocument(
		blueprintQuestion{ID: "a", Position: 1, Text: "Pertanyaan", Type: "essayQuestion", blueprintLabels: blueprintLabels{TP: "Lama"}},
		blueprintQuestion{ID: "b", Position: 2, Text: "Sama", Type: "multipleChoiceQuestion"},
		blueprintQuestion{ID: "c", Position: 3, Text: "Sama", Type: "multipleChoiceQuestion"},
	)
	for name, tc := range map[string]struct {
		row      blueprint.Row
		want, id string
	}{
		"new label":            {blueprint.Row{ID: "a", Fingerprint: "rev", Text: "Pertanyaan", Type: "Esai", Material: "M", Level: "L2 Menerapkan"}, "matched", "a"},
		"replaces saved label": {blueprint.Row{ID: "a", Fingerprint: "rev", Text: "Pertanyaan", Type: "Esai", TP: "Baru"}, "review", "a"},
		"same text, own ID":    {blueprint.Row{ID: "c", Fingerprint: "rev", Text: "Sama", Type: "Pilihan ganda", TP: "A"}, "matched", "c"},
		"moved excerpt":        {blueprint.Row{ID: "b", Fingerprint: "rev", Text: "Lain", Type: "Pilihan ganda", TP: "A"}, "unmatched", ""},
		"other type":           {blueprint.Row{ID: "b", Fingerprint: "rev", Text: "Sama", Type: "Esai", TP: "A"}, "unmatched", ""},
		"older template":       {blueprint.Row{ID: "a", Fingerprint: "old", Text: "Pertanyaan", Type: "Esai", TP: "Lama"}, "review", "a"},
		"new ID, unique text":  {blueprint.Row{ID: "zz", Fingerprint: "old", Text: "Pertanyaan", Type: "Esai", Material: "M"}, "review", "a"},
		"new ID, shared text":  {blueprint.Row{ID: "zz", Fingerprint: "old", Text: "Sama", Type: "Pilihan ganda", Material: "M"}, "unmatched", ""},
		"unknown level":        {blueprint.Row{ID: "b", Fingerprint: "rev", Text: "Sama", Type: "Pilihan ganda", Level: "C9"}, "unmatched", ""},
		"formula":              {blueprint.Row{ID: "b", Fingerprint: "rev", Text: "Sama", Type: "Pilihan ganda", Problem: "Sel D7 berisi rumus."}, "unmatched", ""},
	} {
		rows := d.suggest([]blueprint.Row{tc.row})
		if len(rows) != 1 || rows[0].Status != tc.want || rows[0].ID != tc.id || (tc.want != "matched" && rows[0].Reason == "") {
			t.Errorf("%s: %+v", name, rows)
		}
	}
}

func TestBlueprintDuplicateIdentityRejected(t *testing.T) {
	d := planDocument(blueprintQuestion{ID: "x", Position: 1, Text: "Soal A", Type: "essayQuestion"})
	row := blueprint.Row{Number: 6, ID: "x", Fingerprint: "rev", Text: "Soal A", Type: "Esai", TP: "TP-1"}
	rows := d.suggest([]blueprint.Row{row, row})
	if len(rows) != 2 || rows[0].Status != "unmatched" || rows[1].Status != "unmatched" {
		t.Fatal(rows)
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
	// A template downloaded before that edit still works; only real changes need a look.
	var reloaded blueprintDocument = *planDocument(other.Questions...)
	reloaded.Revision = other.Revision
	rows := reloaded.suggest([]blueprint.Row{
		{Number: 6, ID: "q1", Fingerprint: d.Revision, Text: "Pertanyaan", Type: "Esai", Material: "C"},
		{Number: 7, ID: "q2", Fingerprint: d.Revision, Text: "Sama", Type: "Pilihan ganda", Material: "B", Level: "L1"},
	})
	if len(rows) != 2 || rows[0].Status != "review" || rows[0].Material != "C" || rows[0].TP != "T1" || rows[0].Indicator != "I1" || rows[1].Status != "matched" || rows[1].TP != "T2" || rows[1].Level != "L1" {
		t.Fatal(rows)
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

func TestBlueprintDocumentHoldsNoQuestions(t *testing.T) {
	app := seedPlan(t)
	_, body := getRaw(t, app, planURL)
	var got struct{ Data blueprintDocument }
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB.Exec(`UPDATE soal_package SET nama='Kimia XII/IPA: "akhir"' WHERE id=10`); err != nil {
		t.Fatal(err)
	}
	patch := fmt.Sprintf(`{"revision":%q,"version":0,"changes":[{"question_id":"q1","material":"Termokimia","tp":"Entalpi","indicator":"Hukum H₂O","level":"L2"}]}`, got.Data.Revision)
	if r := doJSON(t, app, "PUT", planURL, strings.NewReader(patch)); r.StatusCode != 200 {
		t.Fatal(r.StatusCode)
	}
	resp, raw := getRaw(t, app, planURL+"/document")
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/pdf" {
		t.Fatal(resp.StatusCode, raw)
	}
	if name := resp.Header.Get("Content-Disposition"); !strings.Contains(name, `filename="Kisi-kisi Kimia XII IPA akhir.pdf"`) {
		t.Fatal(name)
	}
	for _, want := range []string{"Termokimia", "Entalpi", "L2 Menerapkan", "Indikator soal"} {
		if !testPDFContains(t, []byte(raw), want) {
			t.Errorf("%q is missing", want)
		}
	}
	for _, secret := range []string{"Pertanyaan", "Sama", "Rahasia"} {
		if testPDFContains(t, []byte(raw), secret) {
			t.Errorf("the document shows %q", secret)
		}
	}
	resp, _ = getRaw(t, app, planURL+"/template")
	if name := resp.Header.Get("Content-Disposition"); !strings.Contains(name, `filename="RAHASIA - Lembar isian guru - Kimia XII IPA akhir.xlsx"`) {
		t.Fatal(name)
	}
}

func TestShortExcerptsStillFindTheirQuestion(t *testing.T) {
	text := "Perubahan wujud gas menjadi cair disebut apa?"
	d := planDocument(
		blueprintQuestion{ID: "a", Position: 1, Text: text, Type: "hotspotQuestion"},
		blueprintQuestion{ID: "b", Position: 2, Text: "Perubahan wujud gas menjadi padat disebut apa?", Type: "hotspotQuestion"},
	)
	row := func(id, revision, text, kind string) blueprint.Row {
		return blueprint.Row{ID: id, Fingerprint: revision, Text: blueprint.Excerpt(text, false), Digest: blueprint.Digest(text), Type: kind, Material: "M"}
	}
	for name, tc := range map[string]struct {
		row      blueprint.Row
		want, id string
	}{
		"same question":           {row("a", "rev", text, "Klik gambar"), "matched", "a"},
		"type name used before":   {row("a", "rev", text, "Jenis lain"), "matched", "a"},
		"new ID, same wording":    {row("zz", "old", text, "Klik gambar"), "review", "a"},
		"same ID, edited wording": {row("a", "old", "Perubahan wujud gas menjadi embun disebut apa?", "Klik gambar"), "unmatched", ""},
		"template from before":    {blueprint.Row{ID: "a", Fingerprint: "rev", Text: text, Type: "Jenis lain", Material: "M"}, "matched", "a"},
	} {
		if got := d.suggest([]blueprint.Row{tc.row}); got[0].Status != tc.want || got[0].ID != tc.id {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
