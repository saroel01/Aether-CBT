package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/ops"
	"github.com/saroel01/aether-cbt/internal/soal"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
	"github.com/saroel01/aether-cbt/internal/submission"
)

// saveLimit is what 95 of 100 savings have to stay under while the server runs.
const saveLimit = 250 * time.Millisecond

// loadSchool is the running server with its students, for an exam of its own.
type loadSchool struct {
	dbPath, soalDir, baseURL, adminToken string
	client                               *http.Client
	metrics                              *lanMetrics
	students                             []lanAttemptExpectation
	crash                                func(meanwhile func() error) error // kills the server without warning and starts it again
}

// crafterStudent is a student with what the server has confirmed to them.
type crafterStudent struct {
	*lanAttemptExpectation
	paper   *soal.Paper
	right   int // how many questions of each part this student can do
	rev     int64
	acked   []soal.Answer
	ackRev  int64
	points  float64
	route   int
	offline bool // the device dies before the hand-in, so the server has to collect
}

// runCrafterExam holds an exam with a package of Aether Quiz Crafter and its screen. The server
// is killed while everybody saves, while Part 1 is handed in, and while the answers come in.
func runCrafterExam(s *loadSchool, sample string) error {
	ctx := context.Background()
	store, err := sql.Open("sqlite", db.DSN(s.dbPath))
	if err != nil {
		return err
	}
	defer func() { store.Close() }()
	zip, err := os.ReadFile(filepath.Join("internal", "crafter", "testdata", sample+".zip"))
	if err != nil {
		return err
	}
	if err := s.upload(zip); err != nil {
		return err
	}
	var pkg int
	var uuid, slug, raw string
	if err := store.QueryRow(`SELECT p.id,p.package_uuid,t.slug,p.answer_key FROM soal_package p JOIN tenants t ON t.id=p.tenant_id ORDER BY p.id DESC LIMIT 1`).Scan(&pkg, &uuid, &slug, &raw); err != nil {
		return err
	}
	if _, err := store.Exec(`UPDATE exam SET soal_package_id=?,layar='crafter' WHERE id=1`, pkg); err != nil {
		return err
	}
	doc, err := soalpkg.LoadDocument(filepath.Join(s.soalDir, slug, uuid))
	if err != nil {
		return err
	}
	key, err := ispring.ReadKey(raw)
	if err != nil || key == nil {
		return fmt.Errorf("no answer key: %v", err)
	}
	students := make([]*crafterStudent, len(s.students))
	for i := range students {
		students[i] = &crafterStudent{lanAttemptExpectation: &s.students[i], right: i % 10, offline: i%4 == 3}
	}
	each := func(do func(i int, st *crafterStudent) error) error {
		errs := make([]error, len(students))
		var wg sync.WaitGroup
		for i, st := range students {
			wg.Go(func() {
				if err := do(i, st); err != nil {
					errs[i] = fmt.Errorf("%s: %w", st.NoID, err)
				}
			})
		}
		wg.Wait()
		return errors.Join(errs...)
	}

	fmt.Printf("  [Crafter %s] %d students log in and load the questions and files...\n", sample, len(students))
	gate := make(chan struct{}, 32)
	if err := each(func(_ int, st *crafterStudent) error {
		gate <- struct{}{}
		token, ok := doStudentLogin(s.client, s.baseURL, st.NoID, "siswa123", "LAN357")
		<-gate
		if !ok {
			return errors.New("login")
		}
		if st.AttemptToken, st.ContentToken, ok = doStudentStart(s.client, s.baseURL, token, st.PesertaID, 1, "LAN357", st.DeviceID); !ok {
			return errors.New("start")
		}
		return s.load(st)
	}); err != nil {
		return err
	}
	read := func(st *crafterStudent) error {
		found, err := submission.PaperByToken(ctx, store, st.AttemptToken)
		if err == nil {
			st.paper = found.Paper
		}
		return err
	}
	for _, st := range students {
		if err := read(st); err != nil {
			return err
		}
	}

	// What was confirmed is in the database, before any device sends it again.
	kept := func() error {
		for _, st := range students {
			held, err := submission.CopyByToken(ctx, store, st.AttemptToken)
			if err != nil {
				return fmt.Errorf("%s: %w", st.NoID, err)
			}
			if held.Rev < st.ackRev || held.Rev == st.ackRev && !reflect.DeepEqual(held.Answers, st.paper.Settled(st.acked)) {
				return fmt.Errorf("%s: confirmed answers are lost: %d held, %d confirmed", st.NoID, held.Rev, st.ackRev)
			}
		}
		return nil
	}
	// Everybody answers one question after the other and saves each time.
	crashes := 0
	work := func() error {
		stop := make(chan error, 1)
		go func() {
			time.Sleep(1500 * time.Millisecond)
			// The students stop for a moment, so that what they know and what is stored can be compared.
			pause.Lock()
			defer pause.Unlock()
			stop <- errors.Join(s.crash(nil), kept())
		}()
		crashes++
		err := each(func(i int, st *crafterStudent) error {
			full := st.answers(doc, key)
			steps := 6
			time.Sleep(time.Duration(i) * 500 * time.Millisecond / time.Duration(len(students)))
			for n := 1; n <= steps; n++ {
				part := slices.Clone(full)
				for at := len(full) * n / steps; at < len(full); at++ {
					if at >= first(st.paper) {
						part[at] = soal.Answer{}
					}
				}
				if err := s.save(st, part); err != nil {
					return err
				}
				time.Sleep(500 * time.Millisecond)
			}
			return nil
		})
		return errors.Join(err, <-stop)
	}
	fmt.Println("  [Crafter] everybody answers and saves, the server is killed meanwhile...")
	if err := work(); err != nil {
		return err
	}
	// The computer is lost, and the exam goes on from the newest backup.
	fmt.Println("  [Crafter] the data are lost and come back from a backup...")
	archive := filepath.Join(filepath.Dir(s.dbPath), "backups", "exam.tar.gz")
	if _, err := ops.BackupArchive(s.dbPath, s.soalDir, archive, "test"); err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	store.Close()
	if err := s.crash(func() error {
		for _, path := range []string{s.dbPath, s.dbPath + "-wal", s.dbPath + "-shm", s.soalDir} {
			if err := os.RemoveAll(path); err != nil {
				return err
			}
		}
		_, err := ops.RestoreArchive(archive, s.dbPath, s.soalDir)
		return err
	}); err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	if store, err = sql.Open("sqlite", db.DSN(s.dbPath)); err != nil {
		return err
	}
	if err := kept(); err != nil {
		return err
	}
	if key.Ability != nil {
		fmt.Println("  [Crafter] everybody hands in Part 1 at once, the server is killed meanwhile...")
		stop := make(chan error, 1)
		go func() {
			time.Sleep(15 * time.Millisecond)
			stop <- s.crash(nil)
		}()
		crashes++
		err := each(func(_ int, st *crafterStudent) error {
			st.route = key.Ability.Route(st.right)
			st.rev++
			body := st.copyBody(st.acked)
			if err := s.until(st, "close_part", "/api/exam/part", body); err != nil {
				return err
			}
			st.rev++
			if err := s.load(st); err != nil {
				return err
			}
			return read(st)
		})
		if err := errors.Join(err, <-stop); err != nil {
			return err
		}
		for _, st := range students {
			if st.paper.Part() != 2 || st.paper.Stage.Route != st.route {
				return fmt.Errorf("%s: %d right leads to set %d, got %+v", st.NoID, st.right, st.route, st.paper.Stage)
			}
		}
		if err := work(); err != nil {
			return err
		}
	}

	fmt.Println("  [Crafter] three of four hand in at once, the server is killed meanwhile; the others are gone...")
	stop := make(chan error, 1)
	go func() {
		time.Sleep(15 * time.Millisecond)
		stop <- s.crash(nil)
	}()
	crashes++
	err = each(func(_ int, st *crafterStudent) error {
		if st.offline {
			return nil
		}
		body, _ := json.Marshal(map[string]any{"attempt_token": st.AttemptToken, "no_id": st.NoID, "answers": st.acked, "part": st.paper.Part()})
		return s.until(st, "final_submit", "/api/exam/submit", body)
	})
	if err := errors.Join(err, <-stop); err != nil {
		return err
	}
	if _, err := store.Exec(`UPDATE exam_session SET waktu_mulai=datetime('now','-100 minutes'),waktu_selesai=datetime('now','-10 minutes') WHERE id=1;
 UPDATE cek_login SET login_time=datetime('now','-95 minutes')`); err != nil {
		return err
	}
	results := 0
	for until := time.Now().Add(60 * time.Second); results < len(students) && time.Now().Before(until); time.Sleep(200 * time.Millisecond) {
		if err := store.QueryRow(`SELECT count(*) FROM hasil_tes WHERE exam_session_id=1`).Scan(&results); err != nil {
			return err
		}
	}
	var intake, collected int
	if err := store.QueryRow(`SELECT count(*),COALESCE(sum(collected='auto'),0) FROM submission_intake WHERE status='graded'`).Scan(&intake, &collected); err != nil {
		return err
	}
	gone := 0
	for _, st := range students {
		if st.offline {
			gone++
		}
	}
	if results != len(students) || intake != len(students) || collected != gone {
		return fmt.Errorf("%d results and %d hand-ins of %d students, %d of %d collected", results, intake, len(students), collected, gone)
	}
	for _, st := range students {
		var id int64
		var detail string
		var score float64
		if err := store.QueryRow(`SELECT id,skor,detail_xml FROM hasil_tes WHERE peserta_id=?`, st.PesertaID).Scan(&id, &score, &detail); err != nil {
			return fmt.Errorf("%s: %w", st.NoID, err)
		}
		if math.Abs(score-st.points) > 0.001 {
			return fmt.Errorf("%s: %v points, want %v", st.NoID, score, st.points)
		}
		if key.Ability == nil {
			continue
		}
		if how := soal.ReadAbility(detail); how == nil || how.Route != st.route {
			return fmt.Errorf("%s: %+v, want set %d", st.NoID, how, st.route)
		}
		if out, err := submission.AbilityOf(ctx, store, key, id, detail); err != nil || out == nil {
			return fmt.Errorf("%s: no outcome: %v", st.NoID, err)
		}
	}
	names := []string{"load", "answer_copy", "close_part", "final_submit"}
	for _, m := range s.metrics.summarize(names) {
		fmt.Printf("  %-12s %5d, %d sent again while the server was down; p50 %v, p95 %v, p99 %v, longest %v\n", m.Name, m.Count, m.Errors,
			m.P50.Round(time.Millisecond), m.P95.Round(time.Millisecond), m.P99.Round(time.Millisecond), m.Max.Round(time.Millisecond))
		if m.Name == "answer_copy" && m.P95 > saveLimit {
			return fmt.Errorf("saving takes %v for 95 of 100, more than %v", m.P95, saveLimit)
		}
	}
	fmt.Printf("  %d students, %d kills: every confirmed answer was kept, and every score is right; %d were collected by the server.\n", len(students), crashes, collected)
	return nil
}

// pause holds the students still while their confirmed answers are compared with the database.
var pause sync.RWMutex

func first(p *soal.Paper) int {
	if p.Part() == 2 {
		return p.Stage.First
	}
	return 0
}

// answers does st.right questions of the open part rightly, leaves the other ones empty and
// writes every essay. It adds up what that is worth.
func (st *crafterStudent) answers(doc *soal.Document, key *ispring.AnswerKey) []soal.Answer {
	out := make([]soal.Answer, len(st.paper.Items))
	copy(out, st.acked[:min(first(st.paper), len(st.acked))])
	left := st.right
	for i, item := range st.paper.Items {
		q := &doc.Questions[item.Question]
		if i < first(st.paper) || q.Type == soal.TypeInfo {
			continue
		}
		if q.Type == soal.TypeEssay {
			out[i].Text = strings.Repeat("alasan ", 40)
			continue
		}
		if k, ok := key.Question(q.ID); ok && left > 0 {
			out[i] = solved(q, k, item)
			st.points += k.Points
			left--
		}
	}
	return out
}

func solved(q *soal.Question, k ispring.KeyQuestion, item soal.PaperItem) soal.Answer {
	a := ispring.Solve(q, k).Shown(item, q).Answer
	switch q.Type {
	case soal.TypeText:
		a.Text = k.Correct[0]
	case soal.TypeNumber:
		a.Text, a.Unit = k.Crafter.Interaction.Low, k.Crafter.Interaction.Unit
	case soal.TypeHotspot:
		for _, z := range k.Areas {
			if z.Correct && len(a.Points) < max(1, q.Limit) {
				a.Points = append(a.Points, [2]float64{z.Box[0] + z.Box[2]/2, z.Box[1] + z.Box[3]/2})
			}
		}
	}
	return a
}

func (st *crafterStudent) copyBody(answers []soal.Answer) []byte {
	body, _ := json.Marshal(map[string]any{"rev": st.rev, "part": st.paper.Part(), "answers": answers, "unsure": make([]bool, len(answers)),
		"index": 0, "answered": 1, "total": len(answers)})
	return body
}

func (s *loadSchool) save(st *crafterStudent, answers []soal.Answer) error {
	st.rev++
	if err := s.until(st, "answer_copy", "/api/exam/answers", st.copyBody(answers)); err != nil {
		return err
	}
	pause.RLock()
	defer pause.RUnlock()
	st.acked, st.ackRev = answers, st.rev
	return nil
}

// until sends the same body until the server takes it, as the page does.
func (s *loadSchool) until(st *crafterStudent, name, path string, body []byte) error {
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		req, _ := http.NewRequest(http.MethodPost, s.baseURL+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Aether-Attempt", st.AttemptToken)
		req.Header.Set("X-Aether-Client-Protocol", "2")
		began := time.Now()
		res, err := s.client.Do(req)
		took, code := time.Since(began), 0
		var said []byte
		if err == nil {
			said, _ = io.ReadAll(res.Body)
			res.Body.Close()
			code = res.StatusCode
		}
		s.metrics.add(name, took, code == http.StatusOK)
		if code == http.StatusOK {
			return nil
		}
		if code != 0 && code < 500 || time.Now().After(deadline) {
			return fmt.Errorf("%s: %d %s %v", path, code, said, err)
		}
	}
}

// load gets the questions with everything the student page shows.
func (s *loadSchool) load(st *crafterStudent) error {
	get := func(path string) (raw []byte, err error) {
		for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(200 * time.Millisecond) {
			req, _ := http.NewRequest(http.MethodGet, s.baseURL+"/api/exam/content/"+path, nil)
			req.Header.Set("Cookie", "aether_exam="+st.ContentToken)
			began := time.Now()
			res, err := s.client.Do(req)
			code := 0
			if err == nil {
				raw, err = io.ReadAll(res.Body)
				res.Body.Close()
				code = res.StatusCode
			}
			s.metrics.add("load", time.Since(began), code == http.StatusOK && err == nil)
			if code == http.StatusOK && err == nil {
				return raw, nil
			}
			if code != 0 && code < 500 || time.Now().After(deadline) {
				return nil, fmt.Errorf("%s: %d %v", path, code, err)
			}
		}
	}
	raw, err := get("questions")
	if err != nil {
		return err
	}
	var out struct {
		Data struct {
			Crafter *struct {
				Files []int `json:"files"`
			} `json:"crafter"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.Data.Crafter == nil {
		return fmt.Errorf("the questions come without the Crafter screen: %v", err)
	}
	for _, file := range out.Data.Crafter.Files {
		if _, err := get(fmt.Sprintf("files/%d", file)); err != nil {
			return err
		}
	}
	return nil
}

func (s *loadSchool) upload(zip []byte) error {
	var form bytes.Buffer
	w := multipart.NewWriter(&form)
	_ = w.WriteField("nama", "Paket Crafter")
	f, err := w.CreateFormFile("file", "kuis.zip")
	if err != nil {
		return err
	}
	_, _ = f.Write(zip)
	w.Close()
	req, _ := http.NewRequest(http.MethodPost, s.baseURL+"/api/admin/soal-packages/upload", &form)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+s.adminToken)
	req.Header.Set("X-Tenant-ID", "1")
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if said, _ := io.ReadAll(res.Body); res.StatusCode/100 != 2 {
		return fmt.Errorf("upload: %d %s", res.StatusCode, said)
	}
	return nil
}
