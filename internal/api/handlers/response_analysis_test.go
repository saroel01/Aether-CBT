package handlers

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/submission"
)

func TestResponseAnalysisRandomPoolsAndSnapshots(t *testing.T) {
	d := seedScopeFixture(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := d.Exec(sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Same two-pupil draw pattern as the actual pilot; generated IDs and options only.
	key := ispring.AnswerKey{Version: 1, Groups: []ispring.KeyGroup{{Title: "Uji", Selection: "randomSelection", RandomCount: 50}}}
	for i := 0; i < 70; i++ {
		id := fmt.Sprintf("q%02d", i)
		key.Groups[0].QuestionIDs = append(key.Groups[0].QuestionIDs, id)
		key.Questions = append(key.Questions, ispring.KeyQuestion{ID: id, Type: "MultipleChoice", Text: "Teks " + id, Choices: []string{"a;b", "C"}, Correct: []string{"never-public"}})
	}
	data, _ := json.Marshal(key)
	exec("UPDATE soal_package SET answer_key=? WHERE id=10", string(data))
	exec("UPDATE hasil_tes SET analysis_package_id=10,analysis_class_id=1,analysis_key_hash=?", submission.PayloadHash(string(data)))
	exec("DELETE FROM hasil_tes_detail")
	for n := 1; n <= 2; n++ {
		for i := 15 * (n - 1); i < 50+15*(n-1); i++ {
			state, status := "answered", "correct"
			if i == 15 && n == 1 {
				state, status = "empty", "incorrect"
			}
			if i == 16 && n == 1 {
				state, status = "unknown", "incorrect"
			}
			if i == 17 && n == 2 {
				status = "partially"
			}
			if i == 18 && n == 2 {
				status = "incorrect"
			}
			exec(`INSERT INTO hasil_tes_detail (hasil_tes_id,question_id,question_text,question_type,status,answer_state,response_json) VALUES(?,?,?,'multipleChoiceQuestion',?,?,?)`, n, fmt.Sprintf("q%02d", i), fmt.Sprint("Report ", n), status, state, `{"choices":["a;b"]}`)
		}
	}
	exec("UPDATE exam SET soal_package_id=20")
	exec("INSERT INTO kelas(id,tenant_id,nama_kelas) VALUES(2,1,'Kelas Baru')")
	exec("UPDATE peserta SET kelas_id=2")
	const path = "/item-analysis?view=responses"
	if resp, _ := getRaw(t, scopeApp("supervisor", 1), path); resp.StatusCode != 403 {
		t.Fatal("retired room role allowed")
	}
	check := func(role, extra string) []map[string]any {
		t.Helper()
		resp, body := getRaw(t, scopeApp(role, 1), path+extra)
		if resp.StatusCode != 200 || strings.Contains(body, "never-public") || strings.Contains(body, "Kelas Baru") || strings.Contains(body, "Paket B") || strings.Contains(body, "response_json") {
			t.Fatalf("bad status/metadata: %d %s", resp.StatusCode, body[:min(300, len(body))])
		}
		var out struct {
			Data struct{ Items []map[string]any }
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatal(err)
		}
		return out.Data.Items
	}
	items := check("admin", "&class_id=1&package_id=10")
	byID := map[string]map[string]any{}
	total, unseen, shared := 0, 0, 0
	for idx, item := range items {
		if item["bank_position"] != float64(idx+1) {
			t.Fatal("missing stable bank order")
		}
		byID[item["question_id"].(string)] = item
		n := int(item["total_attempts"].(float64))
		total += n
		if n == 2 {
			shared++
		}
		if n == 0 {
			unseen++
			if item["success_rate"] != nil {
				t.Fatal("unseen implies no rate")
			}
		}
		if item["not_drawn_count"] != float64(2-n) || item["group_name"] != "Uji" {
			t.Fatalf("bad draw: %+v", item)
		}
	}
	if len(items) != 70 || total != 100 || unseen != 5 || shared != 35 {
		t.Fatalf("wrong counts: items=%d total=%d unseen=%d shared=%d", len(items), total, unseen, shared)
	}
	for i, name := range []string{"empty_count", "unknown_count", "partial_count", "incorrect_count"} {
		item := byID[fmt.Sprintf("q%02d", 15+i)]
		if item[name] != 1.0 || item["success_rate"] != 50.0 {
			t.Errorf("wrong counts for %s: %+v", name, item)
		}
	}
	if opts := byID["q15"]["choices"].([]any); len(opts) != 2 || opts[0].(map[string]any)["count"] != 1.0 || opts[1].(map[string]any)["count"] != 0.0 {
		t.Fatalf("choices=%+v", opts)
	}
	if len(check("admin", "&class_id=2")) != 0 || len(check("admin", "&session_id=1")) != 70 {
		t.Fatal("filter or role scope failure")
	}
	exec("DELETE FROM hasil_tes_detail WHERE hasil_tes_id=2 AND question_id='q60'")
	for _, item := range check("admin", "") {
		if item["not_drawn_count"] != nil || item["total_attempts"] == 0.0 {
			t.Fatal("incomplete set reported as complete")
		}
	}
	exec("UPDATE soal_package SET answer_key=replace(answer_key,'Uji','Changed') WHERE id=10")
	for _, item := range check("admin", "") {
		if item["not_drawn_count"] != nil || item["group_name"] != "" || item["bank_position"] != nil {
			t.Fatal("mutated key trusted")
		}
	}
}
func TestResponseAnalysisLegacyAndAccess(t *testing.T) {
	seedScopeFixture(t)
	const path = "/item-analysis?view=responses"
	for _, f := range []string{"&package_id=oops", "&session_id=-1", "&class_id=0"} {
		if resp, _ := getRaw(t, scopeApp("admin", 1), path+f); resp.StatusCode != 400 {
			t.Fatalf("invalid filter %s", f)
		}
	}
	if resp, _ := getRaw(t, scopeApp("student", 1), path); resp.StatusCode != 403 {
		t.Fatal("student access")
	}
	_, body := getRaw(t, scopeApp("admin", 1), path)
	if !strings.Contains(body, `"unknown_count":1`) || !strings.Contains(body, `"success_rate":null`) || strings.Contains(body, "Paket A") || strings.Contains(body, "Paket B") {
		t.Fatalf("unsafe historical response: %s", body)
	}
}

func TestResponseAnalysisPoolLimits(t *testing.T) {
	key := ispring.AnswerKey{Version: 1, Groups: []ispring.KeyGroup{
		{Selection: "randomSelection", RandomCount: 2, QuestionIDs: []string{"a"}},
		{Selection: "randomSelection", RandomCount: 1, QuestionIDs: []string{"b", "c"}},
	}}
	for _, id := range []string{"a", "b", "c"} {
		key.Questions = append(key.Questions, ispring.KeyQuestion{ID: id, Type: "MultipleResponse", Choices: []string{"A", "B", "C"}})
	}
	b := newResponseBank(1, "", key)
	(drawEvidence{bank: b, counts: []int{1, 1}}).finish()
	if !b.complete {
		t.Fatal("request exceeding bank size should draw the whole group")
	}
	(drawEvidence{bank: b, counts: []int{0, 2}}).finish()
	if b.complete {
		t.Fatal("a correct total is not sufficient, counts must match per group")
	}
	item := b.items["a"]
	item.add(answerRow{state: "answered", status: "partially", payload: `{"choices":["B","A"]}`})
	item.add(answerRow{state: "empty", status: "incorrect", payload: `{"choices":["C"]}`})
	item.add(answerRow{state: "unknown", status: "incorrect", payload: `{"choices":["C"]}`})
	if item.Choices[0].Count != 1 || item.Choices[1].Count != 1 || item.Choices[2].Count != 0 {
		t.Fatal("incorrect multiple response counts")
	}
	item.add(answerRow{state: "answered", status: "incorrect", payload: `{"choices":["C","missing"]}`})
	if item.Choices != nil {
		t.Fatal("ambiguous histogram published")
	}
	key.Groups[1].QuestionIDs[1] = "a"
	if newResponseBank(1, "", key) != nil {
		t.Fatal("question with two memberships accepted")
	}
}

func TestResponseAnalysisLimitProvidesScopedFilters(t *testing.T) {
	d := seedScopeFixture(t)
	key := ispring.AnswerKey{Version: 1, Questions: make([]ispring.KeyQuestion, maxAnalysisItems+1)}
	data, _ := json.Marshal(key)
	if _, err := d.Exec("UPDATE soal_package SET answer_key=? WHERE id=10", string(data)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("UPDATE hasil_tes SET analysis_package_id=id*10,analysis_class_id=1,analysis_key_hash=?", submission.PayloadHash(string(data))); err != nil {
		t.Fatal(err)
	}
	resp, body := getRaw(t, scopeApp("admin", 1), "/item-analysis?view=responses&package_id=10")
	if resp.StatusCode != 422 || !strings.Contains(body, `"items":[]`) || !strings.Contains(body, "Paket A") {
		t.Fatalf("scoped fallback missing: %s", body[:min(300, len(body))])
	}
}
