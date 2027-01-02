package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/api/middleware"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/itemstats"
	"github.com/saroel01/aether-cbt/internal/soal"
	"github.com/saroel01/aether-cbt/internal/soalpkg"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/utils"
)

// RegisterStudentResultRoutes adds the pages on which students read their tryout results.
// They are open to any browser: the exam itself is over.
func RegisterStudentResultRoutes(r fiber.Router) {
	g := r.Group("/student/results", middleware.RequireRoles("student"), func(c *fiber.Ctx) error {
		c.Set("Cache-Control", "private, no-store")
		return c.Next()
	})
	g.Get("", listStudentResults)
	g.Get("/:id", studentResult)
	g.Get("/:id/pdf", studentResultSheet)
	g.Get("/:id/parts/:session", studentReview)
	g.Get("/:id/parts/:session/files/:file", studentReviewFile)
}

// StudentResultsLogin lets a student in without an exam token. Only the results are open to
// such a session: starting an exam always asks for its token.
func StudentResultsLogin(c *fiber.Ctx) error {
	tenant := c.Locals("tenant_id").(int)
	var in struct {
		NoID     string `json:"no_id"`
		Password string `json:"password"`
	}
	if c.BodyParser(&in) != nil {
		return utils.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request")
	}
	s, status, message := checkStudent(tenant, in.NoID, in.Password)
	if message != "" {
		return utils.ErrorResponse(c, status, message)
	}
	return s.enter(c, fiber.Map{})
}

type difficultyCount struct {
	Right int `json:"right"`
	Of    int `json:"of"`
}

// studentPart is what one student achieved in one subject.
type studentPart struct {
	SessionID   int       `json:"session_id"`
	Subject     string    `json:"subject"`
	StartAt     time.Time `json:"start_at"`
	Taken       bool      `json:"taken"`
	Score       *float64  `json:"score,omitempty"`
	Provisional *float64  `json:"provisional,omitempty"`
	IRT         *int      `json:"irt,omitempty"`
	IRTState    string    `json:"irt_state,omitempty"`
	// Counts of the questions the student received.
	Questions int `json:"questions"`
	Right     int `json:"right"`
	Partial   int `json:"partial"`
	Wrong     int `json:"wrong"`
	Empty     int `json:"empty"`
	Essays    int `json:"essays"`
	// Varied means that not every participant received the same questions.
	Varied bool `json:"varied"`
	// Fully right answers by how the participants did on the question. Empty when too few
	// participants took part to say what is difficult.
	Easy   *difficultyCount `json:"easy,omitempty"`
	Medium *difficultyCount `json:"medium,omitempty"`
	Hard   *difficultyCount `json:"hard,omitempty"`
	// Guessable questions are left out of these counts.
	Guessable int `json:"guessable,omitempty"`
	// Review tells whether questions and keys may be read: open, off, busy or missing.
	Review string `json:"review"`

	resultID, packageID int
}

type studentTryout struct {
	ID         int           `json:"id"`
	Name       string        `json:"name"`
	Sequential bool          `json:"sequential"`
	StartAt    time.Time     `json:"start_at"`
	EndAt      time.Time     `json:"end_at"`
	Parts      []studentPart `json:"parts"`
	Average    *float64      `json:"average,omitempty"`
	IRT        *int          `json:"irt,omitempty"`
}

const (
	reviewOpen    = "open"
	reviewOff     = "off"     // the committee keeps it closed
	reviewBusy    = "busy"    // another exam still uses these questions
	reviewMissing = "missing" // the student handed nothing in

	// With fewer participants a percentage would tell who was right.
	minForShare = 10
)

// sameQuestions matches package o with package k when both came from the same iSpring file.
const sameQuestions = `(o.id=k.id OR (o.tenant_id=k.tenant_id AND o.checksum<>'' AND o.checksum=k.checksum))`

// packageInUse tells whether an exam that is not over yet uses the questions of package k.
// Their key must not go round before everybody has taken it.
const packageInUse = `EXISTS(SELECT 1 FROM exam_session u JOIN exam ue ON ue.id=u.exam_id JOIN soal_package o ON o.id=ue.soal_package_id WHERE ` + sameQuestions + ` AND u.deleted_at IS NULL
 AND u.status NOT IN ('selesai','dibatalkan') AND unixepoch(u.waktu_selesai)>unixepoch('now'))`

// readStudentTryout reads the result of one student. It does not look at whether the
// committee shows it yet.
func readStudentTryout(ctx context.Context, tenant, student int, t *tryoutItem, r *tryoutResults) (*studentTryout, error) {
	out := &studentTryout{ID: t.ID, Name: t.Name, Sequential: t.Sequential, Parts: []studentPart{}}
	states := map[int]string{}
	for _, c := range r.Calculations {
		states[c.SessionID] = c.State
	}
	for _, p := range t.Parts {
		s := studentPart{SessionID: p.SessionID, Subject: p.Subject, StartAt: p.StartAt, packageID: p.PackageID, IRTState: states[p.SessionID], Review: reviewMissing}
		var takes, inUse bool
		var score sql.NullInt64
		if err := db.DB.QueryRowContext(ctx, `SELECT `+sessionTaker+` OR EXISTS(SELECT 1 FROM hasil_tes h WHERE h.exam_session_id=s.id AND h.peserta_id=p.id AND h.status='submitted'),
 (SELECT i.score FROM tryout_irt_score i WHERE i.session_id=s.id AND i.peserta_id=p.id),
 COALESCE(json_extract(k.grading_summary_json,'$.questions_per_student')<json_extract(k.grading_summary_json,'$.total_questions'),0),`+packageInUse+`
 FROM exam_session s JOIN exam e ON e.id=s.exam_id JOIN peserta p ON p.id=? AND p.tenant_id=s.tenant_id LEFT JOIN soal_package k ON k.id=e.soal_package_id
 WHERE s.id=? AND s.tenant_id=?`, student, p.SessionID, tenant).Scan(&takes, &score, &s.Varied, &inUse); err != nil {
			return nil, err
		}
		if !takes {
			continue
		}
		if score.Valid {
			value := int(score.Int64)
			s.IRT = &value
		}
		if err := s.read(ctx, tenant, student); err != nil {
			return nil, err
		}
		if s.Taken {
			switch {
			case !r.Review:
				s.Review = reviewOff
			case inUse:
				s.Review = reviewBusy
			default:
				s.Review = reviewOpen
			}
		}
		if len(out.Parts) == 0 {
			out.StartAt = p.StartAt
		}
		out.EndAt = p.EndAt
		out.Parts = append(out.Parts, s)
	}
	out.averages()
	return out, nil
}

func (t *studentTryout) averages() {
	as := make([]tryoutScore, len(t.Parts))
	for i, p := range t.Parts {
		as[i] = tryoutScore{Score: p.Score, IRT: p.IRT}
	}
	one := &tryoutBook{Students: []tryoutStudent{{Scores: as}}}
	rankTryout(one)
	t.Average, t.IRT = one.Students[0].Average, averageIRT(as)
}

// read fills in the last result of the student and what became of every question.
func (s *studentPart) read(ctx context.Context, tenant, student int) error {
	var points, max sql.NullFloat64
	var awaiting bool
	var essays essayShare
	err := db.DB.QueryRowContext(ctx, `SELECT ht.id,ht.skor,ht.skor_maks,`+awaitingCorrection+`,`+essayColumns+` FROM hasil_tes ht
 WHERE ht.tenant_id=? AND ht.exam_session_id=? AND ht.peserta_id=? AND ht.status='submitted' ORDER BY ht.id DESC LIMIT 1`, tenant, s.SessionID, student).
		Scan(append([]any{&s.resultID, &points, &max, &awaiting}, essays.columns()...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	s.Taken, s.Score, s.Provisional = true, finalScore(points, max, awaiting), provisionalScore(points, max, essays)
	rows, err := db.DB.QueryContext(ctx, `SELECT d.question_type='essayQuestion',COALESCE(d.max_points,0),COALESCE(d.answer_state,''),COALESCE(d.status,''),COALESCE(q.band,'')
 FROM hasil_tes_detail d LEFT JOIN tryout_question q ON q.session_id=? AND q.question_id=d.question_id WHERE d.hasil_tes_id=?`, s.SessionID, s.resultID)
	if err != nil {
		return err
	}
	defer rows.Close()
	bands, sorted := map[string]*difficultyCount{itemstats.Easy: {}, itemstats.Medium: {}, itemstats.Hard: {}}, false
	for rows.Next() {
		var essay bool
		var max float64
		var state, status, band string
		if err := rows.Scan(&essay, &max, &state, &status, &band); err != nil {
			return err
		}
		outcome := questionOutcome(essay, max, state, status)
		if outcome == "unscored" {
			continue
		}
		s.Questions++
		switch outcome {
		case "essay":
			s.Essays++
			continue
		case "right":
			s.Right++
		case "partial":
			s.Partial++
		case "empty":
			s.Empty++
		default:
			s.Wrong++
		}
		if band == "guess" {
			s.Guessable++
		} else if count := bands[band]; count != nil {
			sorted = true
			count.Of++
			if outcome == "right" {
				count.Right++
			}
		}
	}
	if sorted {
		s.Easy, s.Medium, s.Hard = bands[itemstats.Easy], bands[itemstats.Medium], bands[itemstats.Hard]
	}
	return rows.Err()
}

func questionOutcome(essay bool, max float64, state, status string) string {
	switch {
	case essay:
		return "essay"
	case max <= 0 && (status == "answered" || status == "notAnswered"): // a statement to agree with or not
		return "unscored"
	case status == "correct": // also an empty answer to a question everybody gets points for
		return "right"
	case state == ispring.AnswerStateEmpty:
		return "empty"
	case status == "partial" || status == "partially":
		return "partial"
	}
	return "wrong"
}

// visibleTryout is a tryout whose results the student may read.
func visibleTryout(ctx context.Context, tenant, student, id int) (*studentTryout, error) {
	t, err := readTryout(ctx, db.DB, tenant, 0, id)
	if err != nil {
		return nil, err
	}
	results, err := readTryoutResults(ctx, db.DB, &t)
	if err != nil {
		return nil, err
	}
	if !results.Visible {
		return nil, sql.ErrNoRows
	}
	out, err := readStudentTryout(ctx, tenant, student, &t, &results)
	if err == nil && len(out.Parts) == 0 {
		return nil, sql.ErrNoRows
	}
	return out, err
}

func studentResultError(c *fiber.Ctx, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return utils.ErrorResponse(c, fiber.StatusNotFound, "Hasil ini tidak ada atau belum ditampilkan.")
	}
	return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Hasil belum dapat dimuat. Coba lagi.")
}

func listStudentResults(c *fiber.Ctx) error {
	tenant, student := c.Locals("tenant_id").(int), c.Locals("user_id").(int)
	ctx := c.UserContext()
	rows, err := db.DB.QueryContext(ctx, `SELECT t.id FROM tryout t WHERE t.tenant_id=?1 AND t.deleted_at IS NULL AND t.shown_at IS NOT NULL
 AND EXISTS(SELECT 1 FROM exam_session s JOIN peserta p ON p.id=?2 AND p.tenant_id=s.tenant_id WHERE s.tryout_id=t.id AND s.deleted_at IS NULL
  AND (`+sessionTaker+` OR EXISTS(SELECT 1 FROM hasil_tes h WHERE h.exam_session_id=s.id AND h.peserta_id=p.id AND h.status='submitted'))) ORDER BY t.id DESC`, tenant, student)
	if err != nil {
		return studentResultError(c, err)
	}
	defer rows.Close()
	ids := []int{}
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return studentResultError(c, err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return studentResultError(c, err)
	}
	rows.Close()
	out := []*studentTryout{}
	for _, id := range ids {
		t, err := visibleTryout(ctx, tenant, student, id)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return studentResultError(c, err)
		}
		out = append(out, t)
	}
	return utils.SuccessResponse(c, out, "Hasil tryout")
}

func studentResult(c *fiber.Ctx) error {
	id, _ := c.ParamsInt("id")
	t, err := visibleTryout(c.UserContext(), c.Locals("tenant_id").(int), c.Locals("user_id").(int), id)
	if err != nil {
		return studentResultError(c, err)
	}
	return utils.SuccessResponse(c, t, "Hasil tryout")
}

// reviewQuestion is a question as the student saw it, with what they answered and the key.
type reviewQuestion struct {
	soal.Question
	Kind    string            `json:"question_type"`
	Outcome string            `json:"outcome"`
	Awarded float64           `json:"awarded"`
	Max     float64           `json:"max"`
	Answer  soal.Answer       `json:"answer"`
	Key     *ispring.Solution `json:"key,omitempty"`
	// Explanation is what the teacher wrote about the right answer.
	Explanation *soal.Passage `json:"explanation,omitempty"`
	Bonus       bool          `json:"bonus,omitempty"`   // everybody got full points
	Pending     bool          `json:"pending,omitempty"` // an essay that waits for the teacher
	// How many percent of the participants were fully right.
	RightShare *int `json:"right_share,omitempty"`
}

// reviewSource finds the part, its questions and the paper of the student.
func reviewSource(c *fiber.Ctx) (part *studentPart, dir string, doc *soal.Document, paper *soal.Paper, records map[string]soal.DetailQuestion, err error) {
	tenant, student := c.Locals("tenant_id").(int), c.Locals("user_id").(int)
	ctx := c.UserContext()
	id, _ := c.ParamsInt("id")
	session, _ := c.ParamsInt("session")
	t, err := visibleTryout(ctx, tenant, student, id)
	if err != nil {
		return
	}
	i := slices.IndexFunc(t.Parts, func(p studentPart) bool { return p.SessionID == session })
	if i < 0 || t.Parts[i].Review != reviewOpen {
		err = sql.ErrNoRows
		return
	}
	part = &t.Parts[i]
	var uuid, slug, detail string
	if err = db.DB.QueryRowContext(ctx, `SELECT k.package_uuid,t.slug,COALESCE(h.detail_xml,'') FROM hasil_tes h JOIN tenants t ON t.id=h.tenant_id
 JOIN soal_package k ON k.id=COALESCE(h.analysis_package_id,?) AND k.tenant_id=h.tenant_id WHERE h.id=?`, part.packageID, part.resultID).Scan(&uuid, &slug, &detail); err != nil {
		return
	}
	dir = filepath.Join(soalStorageDir, slug, uuid)
	if doc, err = soalpkg.LoadDocument(dir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = sql.ErrNoRows
		}
		return
	}
	var stored soal.Detail
	if ispring.IsNative(detail) {
		if err = json.Unmarshal([]byte(detail), &stored); err != nil {
			return
		}
	}
	records = make(map[string]soal.DetailQuestion, len(stored.Questions))
	for _, q := range stored.Questions {
		records[q.ID] = q
	}
	paper, err = reviewPaper(ctx, tenant, student, part.packageID, doc, stored.Questions)
	return
}

// reviewPaper finds the paper that belongs to the stored answers. A student whose attempt was
// reset has several. Without one the questions follow the record, options as in the package.
func reviewPaper(ctx context.Context, tenant, student, packageID int, doc *soal.Document, answers []soal.DetailQuestion) (*soal.Paper, error) {
	rows, err := db.DB.QueryContext(ctx, `SELECT paper FROM exam_paper WHERE tenant_id=? AND peserta_id=? AND package_id=? ORDER BY created_at DESC,rowid DESC`, tenant, student, packageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	fits := func(p *soal.Paper) bool {
		at := 0
		for _, item := range p.Items {
			if item.Question < 0 || item.Question >= len(doc.Questions) {
				return false
			}
			q := &doc.Questions[item.Question]
			if q.Type == soal.TypeInfo {
				continue
			}
			if at >= len(answers) || answers[at].ID != q.ID {
				return false
			}
			at++
		}
		return at == len(answers)
	}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var p soal.Paper
		if json.Unmarshal([]byte(raw), &p) != nil {
			continue
		}
		if got := p.Counted(); fits(got) {
			return got, nil
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	p := &soal.Paper{Version: 1}
	for _, a := range answers {
		if i := slices.IndexFunc(doc.Questions, func(q soal.Question) bool { return q.ID == a.ID }); i >= 0 {
			p.Items = append(p.Items, soal.PaperItem{Question: i})
		}
	}
	return p, nil
}

func studentReview(c *fiber.Ctx) error {
	part, _, doc, paper, records, err := reviewSource(c)
	if err != nil {
		return studentResultError(c, err)
	}
	ctx := c.UserContext()
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return studentResultError(c, err)
	}
	defer tx.Rollback()
	key, err := storedKey(ctx, tx, part.packageID)
	if err != nil {
		return studentResultError(c, err)
	}
	corrections, err := submission.ItemCorrections(ctx, tx, int64(part.packageID))
	if err != nil {
		return studentResultError(c, err)
	}
	graded := map[string]reviewQuestion{}
	rows, err := tx.QueryContext(ctx, `SELECT d.question_id,d.question_type,COALESCE(d.answer_state,''),COALESCE(d.status,''),COALESCE(d.awarded_points,0),COALESCE(d.max_points,0),
 EXISTS(SELECT 1 FROM essay_grade_current v WHERE v.detail_id=d.id AND v.grading_state='pending'),COALESCE(q.received,0),COALESCE(q.correct,0)
 FROM hasil_tes_detail d LEFT JOIN tryout_question q ON q.session_id=? AND q.question_id=d.question_id WHERE d.hasil_tes_id=?`, part.SessionID, part.resultID)
	if err != nil {
		return studentResultError(c, err)
	}
	defer rows.Close()
	for rows.Next() {
		var q reviewQuestion
		var id, state, status string
		var received, correct int
		if err := rows.Scan(&id, &q.Kind, &state, &status, &q.Awarded, &q.Max, &q.Pending, &received, &correct); err != nil {
			return studentResultError(c, err)
		}
		q.Outcome = questionOutcome(q.Kind == ispring.QuestionType(soal.TypeEssay), q.Max, state, status)
		if received >= minForShare {
			share := (200*correct + received) / (2 * received)
			q.RightShare = &share
		}
		graded[id] = q
	}
	if err := rows.Err(); err != nil {
		return studentResultError(c, err)
	}
	sheet, ok := paper.Sheet(doc)
	if !ok {
		return utils.ErrorResponse(c, fiber.StatusUnprocessableEntity, "Pembahasan ini tidak bisa ditampilkan.")
	}
	out := make([]reviewQuestion, 0, len(sheet.Questions))
	for i, shown := range sheet.Questions {
		q, original := graded[shown.ID], &doc.Questions[paper.Items[i].Question]
		q.Question = shown
		if shown.Type == soal.TypeInfo {
			q.Kind, q.Outcome = ispring.QuestionType(shown.Type), "info"
			out = append(out, q)
			continue
		}
		q.Points = q.Max
		q.Answer = paper.Items[i].Shown(original, original.Restore(records[shown.ID]))
		correction := corrections[shown.ID]
		q.Bonus = correction.Mode == submission.CorrectionAll
		// The key of a question that everybody gets points for was wrong.
		if k, known := key.Question(shown.ID); known && !q.Bonus && shown.Type != soal.TypeEssay {
			if correction.Mode == submission.CorrectionKey {
				k.Correct = correction.Correct
			}
			solution := ispring.Solve(original, k).Shown(paper.Items[i], original)
			q.Key = &solution
		}
		// A wrong key may have a wrong explanation.
		if about, known := doc.Explanations[shown.ID]; known && correction.Mode == "" {
			q.Explanation = &about
		}
		out = append(out, q)
	}
	return utils.SuccessResponse(c, fiber.Map{"subject": part.Subject, "questions": out, "passages": sheet.Passages}, "Pembahasan")
}

func studentReviewFile(c *fiber.Ctx) error {
	_, dir, doc, paper, _, err := reviewSource(c)
	n, numberErr := c.ParamsInt("file")
	if err != nil || numberErr != nil || !paper.ReviewShows(doc, n) {
		return utils.ErrorResponse(c, fiber.StatusNotFound, "Berkas tidak ditemukan.")
	}
	c.Set("Cache-Control", "private, max-age=3600")
	return servePackageFile(c, dir, filepath.FromSlash(doc.Files[n]))
}
