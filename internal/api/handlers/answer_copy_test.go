package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/submission"
)

// copySchool is one student in one running exam, seen through the real routes.
type copySchool struct {
	t      *testing.T
	app    *fiber.App
	intake *submission.IntakeService
}

func newCopySchool(t *testing.T) *copySchool {
	t.Helper()
	app, intake, cleanup := setupAttemptLifecycleEnv(t)
	t.Cleanup(cleanup)
	as := func(role string, user int, h fiber.Handler) fiber.Handler {
		return func(c *fiber.Ctx) error {
			c.Locals("tenant_id", 1)
			c.Locals("role", role)
			c.Locals("user_id", user)
			if role == "teacher" {
				c.Locals("room_id", 1)
				c.Locals("session_id", 1)
			}
			return h(c)
		}
	}
	app.Post("/api/exam/answers", SaveExamAnswers)
	app.Get("/api/exam/content/questions", GetExamQuestions)
	app.Get("/api/student/submission-status", as("student", 101, GetStudentSubmissionStatus))
	app.Get("/api/supervisor/submission-reviews", as("teacher", 7, ListSubmissionReviews))
	app.Post("/api/supervisor/submission-reviews/:receipt_id/decision", as("teacher", 7, DecideSubmissionReview))
	return &copySchool{t, app, intake}
}

func (s *copySchool) call(method, path, body string, header ...string) (int, map[string]any, *http.Response) {
	s.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := s.app.Test(req, -1)
	if err != nil {
		s.t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	var out struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out.Data, resp
}

type copyDevice struct{ token, cookie string }

func (s *copySchool) start(device string) copyDevice {
	s.t.Helper()
	code, data, resp := s.call("POST", "/api/student/start", `{"peserta_id":101,"session_id":1,"token":"KIM26A","device_id":"`+device+`"}`)
	if code != 200 {
		s.t.Fatalf("start on %s: %d", device, code)
	}
	d := copyDevice{token: data["attempt_token"].(string)}
	for _, c := range resp.Cookies() {
		if c.Name == "aether_exam" {
			d.cookie = c.Value
		}
	}
	return d
}

func (s *copySchool) save(d copyDevice, rev, pick int) (int, float64) {
	s.t.Helper()
	code, data, _ := s.call("POST", "/api/exam/answers",
		fmt.Sprintf(`{"rev":%d,"answers":[{"picks":[%d]},{}],"unsure":[true,false],"index":1,"answered":1,"total":2}`, rev, pick), "X-Aether-Attempt", d.token)
	stored, _ := data["rev"].(float64)
	return code, stored
}

// saved returns what a device receives together with its questions.
func (s *copySchool) saved(d copyDevice) (pick int, epoch float64, ok bool) {
	s.t.Helper()
	code, data, _ := s.call("GET", "/api/exam/content/questions", "", "Cookie", "aether_exam="+d.cookie)
	if code != 200 {
		s.t.Fatalf("questions: %d", code)
	}
	epoch, _ = data["epoch"].(float64)
	copied, ok := data["saved"].(map[string]any)
	if !ok {
		return 0, epoch, false
	}
	first := copied["answers"].([]any)[0].(map[string]any)
	return int(first["picks"].([]any)[0].(float64)), epoch, true
}

func (s *copySchool) supervise(action, body string) (int, map[string]any) {
	s.t.Helper()
	code, data, _ := s.call("POST", "/api/supervisor/"+action, body)
	return code, data
}

func (s *copySchool) exec(q string, args ...any) {
	s.t.Helper()
	if _, err := db.DB.Exec(q, args...); err != nil {
		s.t.Fatal(err)
	}
}

func (s *copySchool) count(q string, args ...any) (n int) {
	s.t.Helper()
	if err := db.DB.QueryRow(q, args...).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

// expire moves the start of the attempt back, so that its time and the grace are over.
func (s *copySchool) expire() {
	s.exec(`UPDATE cek_login SET login_time=?`, time.Now().UTC().Add(-70*time.Minute).Format("2006-01-02 15:04:05"))
}

func (s *copySchool) collect() int {
	s.t.Helper()
	n, err := CollectUnsentCopies(context.Background(), time.Now())
	if err != nil {
		s.t.Fatal(err)
	}
	return n
}

// right is the position of the right option on this student's screen.
func (s *copySchool) right(d copyDevice) int {
	s.t.Helper()
	code, data, _ := s.call("GET", "/api/exam/content/questions", "", "Cookie", "aether_exam="+d.cookie)
	if code != 200 {
		s.t.Fatalf("questions: %d", code)
	}
	options := data["sheet"].(map[string]any)["questions"].([]any)[0].(map[string]any)["options"].([]any)
	for i, o := range options {
		if strings.Contains(fmt.Sprint(o), "Jakarta") {
			return i
		}
	}
	s.t.Fatal("no right option")
	return 0
}

func TestAnswerCopyFollowsTheStudentToAnotherDevice(t *testing.T) {
	s := newCopySchool(t)
	a := s.start("dev-A")
	if _, _, ok := s.saved(a); ok {
		t.Fatal("a new exam starts empty")
	}
	if code, rev := s.save(a, 4, 1); code != 200 || rev != 4 {
		t.Fatalf("save: %d, rev %v", code, rev)
	}
	if code, _ := s.supervise("transfer-device", `{"peserta_id":101,"session_id":1,"reason":"HP mati"}`); code != 200 {
		t.Fatalf("transfer: %d", code)
	}
	b := s.start("dev-B")
	if pick, epoch, ok := s.saved(b); !ok || pick != 1 || epoch != 2 {
		t.Fatalf("new device got pick %d, epoch %v, %v", pick, epoch, ok)
	}
}

func TestOldAnswerCopyNeverReplacesANewerOne(t *testing.T) {
	s := newCopySchool(t)
	a := s.start("dev-A")
	s.save(a, 9, 1)
	if code, rev := s.save(a, 8, 0); code != 200 || rev != 9 {
		t.Fatalf("a delayed copy: %d, rev %v", code, rev)
	}
	if pick, _, _ := s.saved(a); pick != 1 {
		t.Fatalf("a delayed copy replaced the newer one: %d", pick)
	}
	s.supervise("transfer-device", `{"peserta_id":101,"session_id":1,"reason":"HP mati"}`)
	if code, _ := s.save(a, 20, 0); code != http.StatusConflict {
		t.Fatalf("the old device still saves: %d", code)
	}
	b := s.start("dev-B")
	if code, _ := s.save(a, 21, 0); code != http.StatusConflict {
		t.Fatalf("the old device still saves after the move: %d", code)
	}
	// The new device counts for itself; its lower number is newer all the same.
	if code, rev := s.save(b, 3, 0); code != 200 || rev != 3 {
		t.Fatalf("new device: %d, rev %v", code, rev)
	}
	if pick, _, _ := s.saved(b); pick != 0 {
		t.Fatalf("the new device did not replace the copy: %d", pick)
	}
}

func TestAnswerCopyIsRefusedAfterTheTimeAndForStrangers(t *testing.T) {
	s := newCopySchool(t)
	a := s.start("dev-A")
	s.save(a, 1, 1)
	s.expire()
	if code, _ := s.save(a, 2, 0); code != http.StatusForbidden {
		t.Fatalf("after the time: %d", code)
	}
	if code, _ := s.save(copyDevice{token: "unknown"}, 2, 0); code != http.StatusConflict {
		t.Fatalf("unknown attempt: %d", code)
	}
	if code, _, _ := s.call("POST", "/api/exam/answers", `{"rev":1,"answers":[]}`); code != http.StatusConflict {
		t.Fatalf("no attempt: %d", code)
	}
	if code, _, _ := s.call("POST", "/api/exam/answers", `{"rev":0,"answers":[]}`, "X-Aether-Attempt", a.token); code != http.StatusBadRequest {
		t.Fatalf("no revision: %d", code)
	}
	if code, _, _ := s.call("POST", "/api/exam/answers", `{"rev":2`, "X-Aether-Attempt", a.token); code != http.StatusBadRequest {
		t.Fatalf("broken body: %d", code)
	}
}

func TestResetStartsWithoutTheOldCopy(t *testing.T) {
	s := newCopySchool(t)
	s.save(s.start("dev-A"), 1, 1)
	s.supervise("reset", `{"peserta_id":101,"session_id":1,"reason":"ulang"}`)
	if _, _, ok := s.saved(s.start("dev-A")); ok {
		t.Fatal("a restarted exam must be empty")
	}
}

func TestSupervisorSeesWhatIsSaved(t *testing.T) {
	s := newCopySchool(t)
	a := s.start("dev-A")
	row := func() LiveStudentStatus {
		list, err := fetchRoomStatus(1, 1, 1)
		if err != nil || len(list) != 1 {
			t.Fatalf("room: %v, %d students", err, len(list))
		}
		return list[0]
	}
	if r := row(); r.AnswersSavedAt != nil {
		t.Fatalf("nothing is saved yet: %+v", r)
	}
	s.save(a, 1, 1)
	if r := row(); r.AnswersSavedAt == nil || time.Since(*r.AnswersSavedAt) > time.Minute || r.AnsweredCount != 1 || r.TotalQuestions != 2 {
		t.Fatalf("saved %v, %d of %d", r.AnswersSavedAt, r.AnsweredCount, r.TotalQuestions)
	}
}

func TestSupervisorHandsInTheSavedAnswersOfADeadDevice(t *testing.T) {
	for _, late := range []bool{false, true} {
		t.Run(fmt.Sprintf("just after the time %v", late), func(t *testing.T) {
			s := newCopySchool(t)
			a := s.start("dev-A")
			body := `{"peserta_id":101,"session_id":1,"mode":"saved"}`
			if code, _ := s.supervise("force-submit", body); code != http.StatusConflict {
				t.Fatalf("nothing saved: %d", code)
			}
			s.save(a, 1, s.right(a))
			if late {
				s.left(2)
			}
			if code, data := s.supervise("force-submit", body); code != 200 || data["receipt_id"] == "" {
				t.Fatalf("hand in: %d %v", code, data)
			}
			if n := s.count(`SELECT count(*) FROM hasil_tes WHERE peserta_id=101 AND status='submitted' AND detail_xml LIKE '%Jakarta%'`); n != 1 {
				t.Fatalf("%d results", n)
			}
			if n := s.count(`SELECT count(*) FROM cek_login`) + s.count(`SELECT count(*) FROM exam_answer_copy`) + s.count(`SELECT count(*) FROM submission_intake WHERE status='pending_review'`); n != 0 {
				t.Fatalf("%d rows left behind", n)
			}
			if n := s.count(`SELECT count(*) FROM submission_review_audit WHERE actor_id=7 AND action='quarantine_approve'`); n != 1 {
				t.Fatalf("%d audit rows", n)
			}
			if code, _ := s.supervise("force-submit", body); code == 200 {
				t.Fatal("handed in twice")
			}
		})
	}
}

// grade does what the worker does in the background.
func (s *copySchool) grade() {
	s.t.Helper()
	batch, err := s.intake.ClaimBatch(context.Background(), 50)
	if err == nil {
		err = s.intake.ProcessClaimedBatch(context.Background(), batch)
	}
	if err != nil {
		s.t.Fatal(err)
	}
}

// left moves the start of the attempt, so that its time ran out this many minutes ago.
func (s *copySchool) left(minutes int) {
	s.exec(`UPDATE cek_login SET login_time=?`, time.Now().UTC().Add(-time.Duration(60+minutes)*time.Minute).Format("2006-01-02 15:04:05"))
}

func (s *copySchool) results(text string) int {
	s.t.Helper()
	return s.count(`SELECT count(*) FROM hasil_tes WHERE status='submitted' AND detail_xml LIKE ?`, "%"+text+"%")
}

func (s *copySchool) submit(d copyDevice, option string) (int, map[string]any) {
	s.t.Helper()
	req := answersRequest(s.t, "2026101", d.token, option)
	req.Header.Set("X-Aether-Client-Protocol", "2")
	resp, err := s.app.Test(req, -1)
	if err != nil {
		s.t.Fatal(err)
	}
	var out struct {
		Data map[string]any `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out.Data
}

func (s *copySchool) decide(receipt any, action string) int {
	s.t.Helper()
	code, _, _ := s.call("POST", fmt.Sprintf("/api/supervisor/submission-reviews/%v/decision", receipt), `{"action":"`+action+`","reason":"HP mati"}`)
	return code
}

func TestSavedAnswersAreHandedInWhenTheTimeIsOver(t *testing.T) {
	s := newCopySchool(t)
	a := s.start("dev-A")
	s.save(a, 1, s.right(a))
	s.left(4)
	if n := s.collect(); n != 0 {
		t.Fatalf("collected %d while the device may still hand in", n)
	}
	s.left(6)
	s.exec(`UPDATE cek_login SET locked=1`)
	if n := s.collect(); n != 1 {
		t.Fatalf("collected %d", n)
	}
	if n := s.collect(); n != 0 {
		t.Fatalf("collected again: %d", n)
	}
	s.grade()
	if n := s.results("Jakarta"); n != 1 {
		t.Fatalf("%d results, nobody has to decide", n)
	}
	// It is an ordinary result, so a wave can still be sent back to another server.
	if n := s.count(`SELECT count(*) FROM submission_intake WHERE status='graded' AND reviewed_by IS NULL AND quarantine_reason=''`); n != 1 {
		t.Fatalf("%d ordinary submissions", n)
	}
	if n := s.count(`SELECT count(*) FROM submission_failure`) + s.count(`SELECT count(*) FROM submission_review_audit`); n != 0 {
		t.Fatal("nothing failed and nobody reviewed")
	}
	list, err := fetchRoomStatus(1, 1, 1)
	if err != nil || len(list) != 1 || !list[0].AutoCollected || list[0].AnsweredCount != 1 || list[0].TotalQuestions != 2 || list[0].Status != "submitted" {
		t.Fatalf("the supervisor sees %+v, %v", list, err)
	}
	if _, data, _ := s.call("GET", "/api/student/submission-status?attempt_token="+a.token, ""); data["submission_status"] != "graded" || data["saved_copy"] != true {
		t.Fatalf("the student sees %v", data)
	}
}

func TestSavedAnswersAreHandedInAfterTheServerWasOff(t *testing.T) {
	s := newCopySchool(t)
	s.save(s.start("dev-A"), 1, 1)
	// The next morning the schedule is long closed.
	s.left(14 * 60)
	s.exec(`UPDATE exam_session SET waktu_mulai=datetime('now','-16 hours'),waktu_selesai=datetime('now','-14 hours'),status='selesai'`)
	if n := s.collect(); n != 1 {
		t.Fatalf("collected %d", n)
	}
}

func TestTheScheduleEndsTheTimeOfAStudentWhoCameLate(t *testing.T) {
	s := newCopySchool(t)
	a := s.start("dev-A")
	s.save(a, 1, s.right(a))
	// Half an hour of the duration is left, but the exam closed six minutes ago.
	s.left(-30)
	s.exec(`UPDATE exam_session SET waktu_selesai=datetime('now','-6 minutes')`)
	if n := s.collect(); n != 1 {
		t.Fatalf("collected %d", n)
	}
	if code, _ := s.submit(a, "Bandung"); code != http.StatusAccepted {
		t.Fatalf("answers from after the end: %d", code)
	}
}

func TestLateDeviceWithTheSameAnswersIsDone(t *testing.T) {
	for _, collected := range []bool{true, false} {
		t.Run(fmt.Sprintf("collected before %v", collected), func(t *testing.T) {
			s := newCopySchool(t)
			a := s.start("dev-A")
			s.save(a, 1, s.right(a))
			s.left(30)
			if collected {
				s.collect()
				s.grade()
			}
			code, data := s.submit(a, "Jakarta")
			s.grade()
			if code != 200 || s.results("Jakarta") != 1 || s.count(`SELECT count(*) FROM submission_intake`) != 1 {
				t.Fatalf("%d %v", code, data)
			}
		})
	}
}

func TestLateDeviceWithOtherAnswersWaitsForADecision(t *testing.T) {
	for _, action := range []string{"approve", "reject"} {
		t.Run(action, func(t *testing.T) {
			s := newCopySchool(t)
			a := s.start("dev-A")
			s.save(a, 1, 1-s.right(a))
			s.left(30)
			code, data := s.submit(a, "Jakarta")
			s.grade()
			if code != http.StatusAccepted || data["quarantine_reason"] != submission.LaterAnswersReason {
				t.Fatalf("other answers: %d %v", code, data)
			}
			if s.results("Bandung") != 1 {
				t.Fatal("the answers from before the end must count meanwhile")
			}
			if code := s.decide(data["receipt_id"], action); code != 200 {
				t.Fatalf("%s: %d", action, code)
			}
			want := map[string]string{"approve": "Jakarta", "reject": "Bandung"}[action]
			if s.results(want) != 1 || s.count(`SELECT count(*) FROM hasil_tes`) != 1 {
				t.Fatalf("after %s the result is not %s", action, want)
			}
			if n := s.count(`SELECT count(*) FROM submission_intake WHERE status IN ('graded','approved')`); n != 1 {
				t.Fatalf("%d submissions count", n)
			}
		})
	}
}

func TestLateAnswersNeverReplaceAGradedEssay(t *testing.T) {
	s := newCopySchool(t)
	a := s.start("dev-A")
	s.save(a, 1, 1-s.right(a))
	s.left(30)
	_, data := s.submit(a, "Jakarta")
	s.grade()
	s.exec(`CREATE TRIGGER graded_by_the_teacher BEFORE DELETE ON hasil_tes_detail BEGIN SELECT RAISE(ABORT,'graded essay response cannot be replaced'); END`)
	if code := s.decide(data["receipt_id"], "approve"); code != http.StatusConflict {
		t.Fatalf("approve: %d", code)
	}
	if s.results("Bandung") != 1 {
		t.Fatal("the result must stay")
	}
}

func TestLateDeviceWithoutACopyWaitsForADecision(t *testing.T) {
	s := newCopySchool(t)
	a := s.start("dev-A")
	s.left(30)
	if code, data := s.submit(a, "Jakarta"); code != http.StatusAccepted || data["quarantine_reason"] != "grace period exceeded" {
		t.Fatalf("answers nobody saw in time: %d %v", code, data)
	}
}

func TestMoreTimeOpensACollectedExamAgain(t *testing.T) {
	s := newCopySchool(t)
	a := s.start("dev-A")
	s.save(a, 7, 1)
	s.left(10)
	s.collect()
	s.grade()
	reopen := func() int {
		n, err := s.intake.ReopenExtended(context.Background(), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := reopen(); n != 0 {
		t.Fatalf("reopened %d without more time", n)
	}
	// After a power cut the committee gives everybody 30 minutes more.
	s.exec(`UPDATE exam_session SET durasi_menit=90`)
	if n := reopen(); n != 1 {
		t.Fatalf("reopened %d", n)
	}
	if n := s.count(`SELECT count(*) FROM hasil_tes`) + s.count(`SELECT count(*) FROM submission_intake`) + s.count(`SELECT count(*) FROM cek_login_history`); n != 0 {
		t.Fatalf("%d rows of the collected result are left", n)
	}
	b := s.start("dev-A")
	if b.token != a.token {
		t.Fatal("the student must continue the same attempt")
	}
	if pick, _, ok := s.saved(b); !ok || pick != 1 {
		t.Fatalf("the answers are gone: %d %v", pick, ok)
	}
	if code, _ := s.save(b, 8, 0); code != 200 {
		t.Fatalf("save: %d", code)
	}
	if n := s.collect(); n != 0 {
		t.Fatal("collected although there is time")
	}
	s.left(40)
	if n := s.collect(); n != 1 {
		t.Fatalf("collected %d after the extra time", n)
	}
}

// The server only saw a page without answers, then the clock handed in what the device had. With
// more time that must not get lost when the student has already left.
func TestMoreTimeAfterTheClockKeepsTheAnswers(t *testing.T) {
	s := newCopySchool(t)
	a := s.start("dev-A")
	right := s.right(a)
	s.save(a, 1, 1-right)
	s.exec(`UPDATE exam_answer_copy SET answers='[{},{}]',answered=0`)
	s.left(0)
	if code, _, _ := s.call("POST", "/api/exam/submit", fmt.Sprintf(`{"attempt_token":%q,"no_id":"2026101","answers":[{"picks":[%d]},{}],"time_over":true}`, a.token, right), "X-Aether-Client-Protocol", "2"); code != 200 {
		t.Fatalf("hand in: %d", code)
	}
	s.grade()
	s.exec(`UPDATE exam_session SET durasi_menit=90`)
	if n, err := s.intake.ReopenExtended(context.Background(), time.Now()); err != nil || n != 1 {
		t.Fatalf("reopened %d, %v", n, err)
	}
	s.left(40)
	if n := s.collect(); n != 1 {
		t.Fatalf("collected %d", n)
	}
	s.grade()
	if n := s.results("Jakarta"); n != 1 {
		t.Fatal("the answers are gone")
	}
	// Two days after the end nothing is kept any more, and the result stays.
	if err := s.intake.DropOldCopies(context.Background(), time.Now()); err != nil || s.count(`SELECT count(*) FROM exam_answer_copy`) != 1 {
		t.Fatal("dropped too early", err)
	}
	s.exec(`UPDATE exam_session SET waktu_mulai=datetime('now','-4 days'),waktu_selesai=datetime('now','-3 days')`)
	if err := s.intake.DropOldCopies(context.Background(), time.Now()); err != nil || s.count(`SELECT count(*) FROM exam_answer_copy`) != 0 || s.count(`SELECT count(*) FROM hasil_tes`) != 1 {
		t.Fatal("old answers stay", err)
	}
}

// After a long power cut the devices kept working while the server was off.
func TestMoreTimeGoesOnFromTheLaterAnswersOfTheDevice(t *testing.T) {
	s := newCopySchool(t)
	a := s.start("dev-A")
	right := s.right(a)
	s.save(a, 1, 1-right)
	s.left(10)
	s.submit(a, "Jakarta")
	s.grade()
	s.exec(`UPDATE exam_session SET durasi_menit=90`)
	if n, err := s.intake.ReopenExtended(context.Background(), time.Now()); err != nil || n != 1 {
		t.Fatalf("reopened %d, %v", n, err)
	}
	if n := s.count(`SELECT count(*) FROM submission_intake`) + s.count(`SELECT count(*) FROM submission_failure`); n != 0 {
		t.Fatalf("%d old submissions are left to decide", n)
	}
	if pick, _, ok := s.saved(s.start("dev-A")); !ok || pick != right {
		t.Fatalf("the later answers are gone: %d %v", pick, ok)
	}
}

func TestMoreTimeKeepsADecisionThatWasMade(t *testing.T) {
	s := newCopySchool(t)
	a := s.start("dev-A")
	s.save(a, 1, 1-s.right(a))
	s.left(10)
	_, data := s.submit(a, "Jakarta")
	s.grade()
	if code := s.decide(data["receipt_id"], "reject"); code != 200 {
		t.Fatalf("reject: %d", code)
	}
	s.exec(`UPDATE exam_session SET durasi_menit=90`)
	if n, err := s.intake.ReopenExtended(context.Background(), time.Now()); err != nil || n != 0 {
		t.Fatalf("reopened %d, %v", n, err)
	}
}

func TestNextExamHandsInTheAnswersOfTheLastOne(t *testing.T) {
	s := newCopySchool(t)
	a := s.start("dev-A")
	s.save(a, 1, s.right(a))
	s.exec(`UPDATE exam_session SET waktu_mulai=datetime('now','-3 hours'),waktu_selesai=datetime('now','-10 minutes')`)
	if err := releaseEndedAttempt(context.Background(), 1, 101, 2); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM cek_login`); n != 0 {
		t.Fatal("the last exam still blocks the next one")
	}
	s.grade()
	if n := s.results("Jakarta"); n != 1 {
		t.Fatalf("%d results", n)
	}
}

func TestDeviceWithNewerAnswersAfterTheSupervisorCollected(t *testing.T) {
	s := newCopySchool(t)
	a := s.start("dev-A")
	s.save(a, 1, 1-s.right(a))
	s.supervise("force-submit", `{"peserta_id":101,"session_id":1,"mode":"saved"}`)
	if code, data := s.submit(a, "Jakarta"); code != http.StatusAccepted || data["quarantine_reason"] != submission.LaterAnswersReason {
		t.Fatalf("newer answers: %d %v", code, data)
	}
}

func TestClosingKeepsTheSavedAnswersForADecision(t *testing.T) {
	s := newCopySchool(t)
	s.save(s.start("dev-A"), 1, 1)
	if code, _ := s.supervise("force-submit", `{"peserta_id":101,"session_id":1,"mode":"close","reason":"HP mati"}`); code != 200 {
		t.Fatalf("close: %d", code)
	}
	if n := s.count(`SELECT count(*) FROM submission_intake WHERE status='pending_review' AND quarantine_reason=?`, submission.ServerCopyReason); n != 1 {
		t.Fatalf("%d copies wait", n)
	}
}

func TestUnreadableCopyIsNotTakenForAnEmptyOne(t *testing.T) {
	s := newCopySchool(t)
	a := s.start("dev-A")
	s.save(a, 5, 1)
	// The device would start with an empty sheet and replace the copy with it.
	s.exec(`UPDATE exam_answer_copy SET answers='{"not":"a list"}'`)
	if code, _, _ := s.call("GET", "/api/exam/content/questions", "", "Cookie", "aether_exam="+a.cookie); code < 500 {
		t.Fatalf("questions without the saved answers: %d", code)
	}
}

func TestLostQuestionsOfTheLastExamDoNotBlockTheNextOne(t *testing.T) {
	s := newCopySchool(t)
	s.save(s.start("dev-A"), 1, 1)
	SetSoalStorageDir(t.TempDir())
	s.exec(`UPDATE exam_session SET waktu_mulai=datetime('now','-3 hours'),waktu_selesai=datetime('now','-10 minutes')`)
	if err := releaseEndedAttempt(context.Background(), 1, 101, 2); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM cek_login`); n != 0 {
		t.Fatal("the last exam still blocks the next one")
	}
	if n := s.count(`SELECT count(*) FROM exam_answer_copy`); n != 1 {
		t.Fatal("the answers must stay on the server")
	}
}

// A recording that was played stays played, on another device and after a cleared browser.
func TestPlaysAreNeverGivenBack(t *testing.T) {
	s := newCopySchool(t)
	d := s.start("dev-1")
	send := func(rev int, plays string) int {
		code, _, _ := s.call("POST", "/api/exam/answers",
			fmt.Sprintf(`{"rev":%d,"answers":[{"picks":[0]},{}],"unsure":[],"answered":1,"total":2,"plays":%s}`, rev, plays), "X-Aether-Attempt", d.token)
		return code
	}
	for i, plays := range []string{`{"3:7":{"times":2,"at":1.5}}`, `{"3:7":{"times":1,"at":0},"4:8":{"times":1,"at":0}}`, `{}`} {
		if code := send(i+1, plays); code != 200 {
			t.Fatal(code)
		}
	}
	_, data, _ := s.call("GET", "/api/exam/content/questions", "", "Cookie", "aether_exam="+d.cookie)
	plays := fmt.Sprint(data["saved"].(map[string]any)["plays"])
	if plays != "map[3:7:map[at:1.5 times:2] 4:8:map[at:0 times:1]]" {
		t.Fatal(plays)
	}
	if code := send(9, `{"3:7":{"times":-1,"at":0}}`); code != 400 {
		t.Fatal("nonsense was accepted", code)
	}
}
