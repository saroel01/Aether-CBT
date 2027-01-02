package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/saroel01/aether-cbt/internal/crafter/preview"
	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
	"github.com/saroel01/aether-cbt/internal/db"
)

// 200 students write an essay near the end of practice, where the server plays most again, and
// every one of them sends it every ten seconds. Limits: 95 of 100 replies within 250 ms, 99 within
// a second, and none lost. Set AETHER_TEST_STEP_LOAD=1 to run it; it takes half a minute.
func TestStepsOfAWholeSchool(t *testing.T) {
	if os.Getenv("AETHER_TEST_STEP_LOAD") == "" {
		t.Skip("set AETHER_TEST_STEP_LOAD=1")
	}
	const students, rounds, every = 200, 3, 10 * time.Second
	s := newStepSchool(t)
	a := s.start("dev-A")
	s.load(a)
	s.step(a, "begin", -1)
	s.step(a, "next", 0, s.rightAnswer(0))
	s.step(a, "continue", 0)
	essay := slices.IndexFunc(s.draft.Items, func(q *quiz.Question) bool { return q.Type == "essay" })
	for at := 2; at < essay; at++ {
		if s.step(a, "next", at, s.rightAnswer(at), 0).Reply.Progress.AwaitContinue {
			s.step(a, "continue", at)
		}
	}
	first := s.n
	var key string
	if err := db.DB.QueryRow(`SELECT COALESCE(NULLIF(attempt_id,''),attempt_token) FROM cek_login`).Scan(&key); err != nil {
		t.Fatal(err)
	}
	// The other students are as far as this one.
	clone := func(table string, change map[string]string) {
		var cols []string
		var list string
		if err := db.DB.QueryRow(`SELECT group_concat(name) FROM pragma_table_info('` + table + `')`).Scan(&list); err != nil {
			t.Fatal(err)
		}
		values := []string{}
		for _, c := range strings.Split(list, ",") {
			if v, ok := change[c]; ok && v == "" {
				continue
			} else if ok {
				values = append(values, v)
			} else {
				values = append(values, "x."+c)
			}
			cols = append(cols, c)
		}
		s.exec(fmt.Sprintf(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<%d) INSERT INTO %s(%s) SELECT %s FROM %s x JOIN n`,
			students-1, table, strings.Join(cols, ","), strings.Join(values, ","), table))
	}
	clone("peserta", map[string]string{"id": "1000+n.i", "no_id": "'L'||n.i"})
	clone("cek_login", map[string]string{"id": "", "peserta_id": "1000+n.i", "attempt_id": "'load-'||n.i", "attempt_token": "'token-'||n.i", "content_token": "'content-'||n.i"})
	for _, table := range []string{"exam_paper", "exam_answer_copy", "exam_step"} {
		clone(table, map[string]string{"attempt_id": "'load-'||n.i", "peserta_id": "1000+n.i"})
	}

	id := s.draft.Items[essay].ID
	took := make([]time.Duration, 0, students*rounds)
	failed := map[int]int{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	began := time.Now()
	for i := range students {
		wg.Go(func() {
			token := a.token
			if i > 0 {
				token = fmt.Sprintf("token-%d", i)
			}
			for r := range rounds {
				time.Sleep(time.Until(began.Add(time.Duration(r)*every + every*time.Duration(i)/students)))
				text := strings.Repeat("Tumbuhan menyimpan energi dari cahaya. ", 10*(r+1))
				body, _ := json.Marshal(map[string]any{"n": first + int64(r), "event": map[string]any{"action": "save", "id": id, "answers": map[string]any{id: preview.Answer{Text: text}}}})
				req := httptest.NewRequest(http.MethodPost, "/api/exam/steps", strings.NewReader(string(body)))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Aether-Attempt", token)
				at := time.Now()
				res, err := s.app.Test(req, -1)
				d := time.Since(at)
				mu.Lock()
				took = append(took, d)
				if err != nil {
					failed[0]++
				} else if res.StatusCode != 200 {
					failed[res.StatusCode]++
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	slices.Sort(took)
	p95, p99 := took[len(took)*95/100], took[len(took)*99/100]
	t.Logf("%d steps before; half %v, p95 %v, p99 %v, longest %v", first, took[len(took)/2], p95, p99, took[len(took)-1])
	if len(failed) > 0 || p95 > 250*time.Millisecond || p99 > time.Second {
		t.Fatalf("too slow or lost: %v", failed)
	}
	if n := s.count(`SELECT count(*) FROM exam_step WHERE saved AND instr(event,?)>0`, strings.Repeat("Tumbuhan menyimpan energi dari cahaya. ", 10*rounds)); n != students {
		t.Fatalf("%d essays kept", n)
	}
}
