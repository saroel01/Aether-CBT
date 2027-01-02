package handlers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/db"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/utils"
)

type analysisOption struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind,omitempty"` // Of an exam session.
}
type responseAnalysis struct {
	TPCoverage []tpCoverage     `json:"tp_coverage,omitempty"`
	Packages   []analysisOption `json:"packages"`
	Sessions   []analysisOption `json:"sessions"`
	Classes    []analysisOption `json:"classes"`
	Items      []*responseItem  `json:"items"`
	Opinions   []*opinionItem   `json:"opinions,omitempty"`
	// NoOverall: all classes together are too much to read at once.
	NoOverall bool `json:"no_overall,omitempty"`
}

var errAnalysisLimit = errors.New("response analysis limit")

const (
	maxAnalysisRows     = 500000
	maxAnalysisItems    = 10000
	maxAnalysisKeyBytes = 24 << 20
)

// Join the immutable associations recorded at grading, NOT the participant's
// current class or the exam's current package. Current access rules still apply.
const analysisJoins = `
 FROM hasil_tes h
 JOIN peserta p ON p.id=h.peserta_id AND p.tenant_id=h.tenant_id
 LEFT JOIN soal_package sp ON sp.id=h.analysis_package_id AND sp.tenant_id=h.tenant_id
 LEFT JOIN kelas k ON k.id=h.analysis_class_id AND k.tenant_id=h.tenant_id
 LEFT JOIN exam_session es ON es.id=h.exam_session_id AND es.tenant_id=h.tenant_id
 LEFT JOIN exam e ON e.id=es.exam_id AND e.tenant_id=h.tenant_id
 LEFT JOIN mapel m ON m.id=h.mapel_id AND m.tenant_id=h.tenant_id
`

func getResponseAnalysis(c *fiber.Ctx, tenantID int) error {
	scope, params, err := responseScope(c)
	if err != nil {
		return utils.ErrorResponse(c, 403, "Unauthorized access")
	}
	scope = ` WHERE h.status='submitted' AND h.tenant_id=?` + scope
	args := append([]any{tenantID}, params...)
	filters := ""
	for _, f := range []struct{ name, col string }{{"package_id", "sp.id"}, {"session_id", "es.id"}, {"class_id", "k.id"}, {"mapel_id", "m.id"}} {
		if raw := c.Query(f.name); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				return utils.ErrorResponse(c, 400, "Filter tidak valid.")
			}
			filters += " AND " + f.col + "=?"
			args = append(args, n)
		}
	}
	c.Set("Cache-Control", "no-store")
	var report responseAnalysis
	if c.Locals("role") == "teacher" {
		report.Packages = []analysisOption{}
		report.Sessions = []analysisOption{}
		report.Classes = []analysisOption{}
		report.Items = []*responseItem{}
	}
	failure := func(err error) error {
		if errors.Is(err, errAnalysisLimit) {
			report.Items = []*responseItem{}
			return c.Status(422).JSON(utils.Response{Error: "Data terlalu banyak. Pilih satu paket, kelas, atau sesi.", Data: report})
		}
		return utils.ErrorResponse(c, 500, "Analisis jawaban tidak dapat dimuat.")
	}
	ctx := c.UserContext()
	tx, err := db.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return failure(err)
	}
	defer tx.Rollback()
	if err := report.filters(ctx, tx, scope, args[:1+len(params)]); err != nil {
		return failure(err)
	}
	banks, err := readBanks(ctx, tx, tenantID, scope+filters, args)
	if err != nil {
		return failure(err)
	}
	role, _ := c.Locals("role").(string)
	includeUnseen := role == "admin" || role == "superadmin"
	report.Items, err = aggregateResponses(ctx, tx, scope+filters, args, banks, includeUnseen)
	if err != nil {
		return failure(err)
	}
	report.Opinions = opinionsOf(banks)
	if err := readOverall(ctx, tx, tenantID, report.Items, banks); errors.Is(err, errAnalysisLimit) {
		report.NoOverall = true
	} else if err != nil {
		return failure(err)
	}
	if role == "teacher" || includeUnseen {
		if err := markCorrectable(c, tx, report.Items, banks); err != nil {
			return failure(err)
		}
	}
	if err := tx.Commit(); err != nil {
		return failure(err)
	}
	report.TPCoverage = coverageByTP(report.Items, includeUnseen)
	return utils.SuccessResponse(c, report, "Analisis jawaban")
}

// Filter options depend on the caller's visibility, not on other selections.
func (r *responseAnalysis) filters(ctx context.Context, tx *sql.Tx, scope string, args []any) error {
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT COALESCE(sp.id,0),COALESCE(sp.nama,''),
 COALESCE(es.id,0),COALESCE(es.nama,''),`+examKind("h")+`,COALESCE(NULLIF(TRIM(e.nama),''),m.nama_mapel,''),
 COALESCE(k.id,0),COALESCE(k.nama_kelas,'')`+analysisJoins+scope, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	pkgs, sessions, classes := map[int]string{}, map[int]string{}, map[int]string{}
	kinds := map[int]string{}
	for rows.Next() {
		var p, s, k analysisOption
		var exam string
		if err := rows.Scan(&p.ID, &p.Name, &s.ID, &s.Name, &s.Kind, &exam, &k.ID, &k.Name); err != nil {
			return err
		}
		if p.ID > 0 {
			pkgs[p.ID] = p.Name
		}
		if k.ID > 0 {
			classes[k.ID] = k.Name
		}
		if s.ID > 0 {
			if strings.TrimSpace(s.Name) == "" {
				s.Name = fmt.Sprintf("Sesi %d", s.ID)
			}
			if exam != "" && !strings.EqualFold(exam, strings.TrimSpace(s.Name)) {
				s.Name = exam + " · " + s.Name
			}
			sessions[s.ID], kinds[s.ID] = s.Name, s.Kind
		}
	}
	options := func(m map[int]string) []analysisOption {
		out := make([]analysisOption, 0, len(m))
		for id, name := range m {
			out = append(out, analysisOption{ID: id, Name: name})
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Name == out[j].Name {
				return out[i].ID < out[j].ID
			}
			return out[i].Name < out[j].Name
		})
		return out
	}
	r.Packages, r.Sessions, r.Classes = options(pkgs), options(sessions), options(classes)
	for i := range r.Sessions {
		r.Sessions[i].Kind = kinds[r.Sessions[i].ID]
	}
	return rows.Err()
}

// One key per selected package, never one per attempt or question. A changed
// key invalidates linked groups and choice distributions for the whole scope.
func readBanks(ctx context.Context, tx *sql.Tx, tenantID int, scope string, args []any) (map[int]*responseBank, error) {
	rows, err := tx.QueryContext(ctx, `SELECT b.id,b.nama,COALESCE(b.answer_key,''),used.hash_min,used.hash_max,b.package_uuid,COALESCE(b.checksum,'')
 FROM soal_package b JOIN (SELECT sp.id pkg,MIN(COALESCE(h.analysis_key_hash,'')) hash_min,
 MAX(COALESCE(h.analysis_key_hash,'')) hash_max`+analysisJoins+scope+` GROUP BY sp.id) used ON used.pkg=b.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	banks := map[int]*responseBank{}
	revisions := map[int]string{}
	size, total := 0, 0
	for rows.Next() {
		var id int
		var name, key, lo, hi, uuid, checksum string
		if err := rows.Scan(&id, &name, &key, &lo, &hi, &uuid, &checksum); err != nil {
			return nil, err
		}
		size += len(key)
		if size > maxAnalysisKeyBytes {
			return nil, errAnalysisLimit
		}
		if lo == "" || lo != hi || lo != submission.PayloadHash(key) {
			continue
		}
		source, err := ispring.ReadKey(key)
		if err != nil {
			continue
		}
		total += len(source.Questions)
		if total > maxAnalysisItems {
			return nil, errAnalysisLimit
		}
		if b := newResponseBank(id, name, *source); b != nil {
			banks[id] = b
			revisions[id] = blueprintRevision(tenantID, id, uuid, checksum, lo)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(banks) > 0 {
		if err := attachBlueprints(ctx, tx, tenantID, banks, revisions); err != nil {
			return nil, err
		}
		for id, bank := range banks {
			corrections, err := submission.ItemCorrections(ctx, tx, int64(id))
			if err != nil {
				return nil, err
			}
			for question, c := range corrections {
				if item := bank.items[question]; item != nil {
					item.Correction = c.Mode
					if c.Mode == submission.CorrectionKey {
						item.identity += fmt.Sprintf(":%q", c.Correct) // judged by another key now
					}
					if c.Mode == submission.CorrectionAll {
						item.NoClass = "given"
					}
				}
			}
		}
	}
	return banks, nil
}

func aggregateResponses(ctx context.Context, tx *sql.Tx, scope string, args []any, banks map[int]*responseBank, includeUnseen bool) ([]*responseItem, error) {
	rows, err := tx.QueryContext(ctx, `SELECT h.id,h.peserta_id,COALESCE(sp.id,0),COALESCE(sp.nama,''),COALESCE(m.id,0),COALESCE(m.nama_mapel,''),COALESCE(es.id,0),
 hd.id,COALESCE(hd.question_id,''),COALESCE(hd.question_type,''),COALESCE(hd.question_text,''),COALESCE(hd.answer_state,'unknown'),
 COALESCE(hd.status,''),COALESCE(hd.response_json,''),COALESCE(hd.awarded_points,0),COALESCE(hd.max_points,0),
 CASE WHEN COALESCE(hd.max_points,0)>0 THEN '' ELSE COALESCE(hd.user_answer,'') END
 `+analysisJoins+` LEFT JOIN hasil_tes_detail hd ON hd.hasil_tes_id=h.id`+scope+` ORDER BY h.id,hd.id LIMIT ?`, append(args, maxAnalysisRows+1)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var draw drawEvidence
	type itemID struct {
		pkg, subject, session int
		id, kind, text        string
	}
	fallback := map[itemID]*responseItem{}
	count := 0
	for rows.Next() {
		count++
		if count > maxAnalysisRows {
			return nil, errAnalysisLimit
		}
		var resultID int
		var detailID sql.NullInt64
		var r responseItem
		var a answerRow
		var words string
		if err := rows.Scan(&resultID, &a.person, &r.PackageID, &r.PackageName, &r.SubjectID, &r.SubjectName, &r.SessionID,
			&detailID, &r.QuestionID, &r.QuestionType, &r.Text, &a.state, &a.status, &a.payload, &a.awarded, &a.max, &words); err != nil {
			return nil, err
		}
		bank := banks[r.PackageID]
		if draw.resultID != resultID {
			draw.finish()
			draw = drawEvidence{resultID: resultID, bank: bank, seen: map[string]bool{}}
			if bank != nil {
				bank.attempts++
				draw.counts = make([]int, len(bank.expected))
			}
		}
		if !detailID.Valid {
			continue
		}
		if bank != nil {
			if o := bank.opinion(r.QuestionID); o != nil {
				if !draw.seen[r.QuestionID] {
					draw.seen[r.QuestionID] = true
					o.add(a.state, a.payload, words)
				}
				continue
			}
			item := bank.items[r.QuestionID]
			if item == nil || item.QuestionType != r.QuestionType {
				bank.complete = false
				a.state = ispring.AnswerStateUnknown
			} else {
				if draw.seen[r.QuestionID] {
					bank.complete = false
					continue
				}
				draw.seen[r.QuestionID] = true
				if item.GroupIndex > 0 {
					draw.counts[item.GroupIndex-1]++
				}
				item.add(a)
				continue
			}
		}
		// Without a verified key, keep incompatible versions and legacy sessions
		// separate; do not infer group, class, draw or options from a mutable exam.
		key := itemID{r.PackageID, r.SubjectID, r.SessionID, r.QuestionID, r.QuestionType, r.Text}
		if fallback[key] == nil {
			if len(fallback) >= maxAnalysisItems {
				return nil, errAnalysisLimit
			}
			fallback[key] = &r
		}
		a.payload = ""
		fallback[key].add(a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	draw.finish()
	out := make([]*responseItem, 0, len(fallback))
	for _, b := range banks {
		for _, item := range b.items {
			if item.Total == 0 && (!includeUnseen || !b.complete) {
				continue
			}
			if b.complete {
				missed := b.attempts - item.Total
				item.NotDrawn = &missed
			}
			out = append(out, item)
		}
	}
	for _, item := range fallback {
		out = append(out, item)
	}
	if len(out) > maxAnalysisItems {
		return nil, errAnalysisLimit
	}
	for _, item := range out {
		item.finalize()
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.PackageID != b.PackageID {
			return a.PackageID < b.PackageID
		}
		if a.SessionID != b.SessionID {
			return a.SessionID < b.SessionID
		}
		if a.SubjectID != b.SubjectID {
			return a.SubjectID < b.SubjectID
		}
		if a.BankPosition != b.BankPosition {
			return a.BankPosition < b.BankPosition
		}
		if a.QuestionID != b.QuestionID {
			return a.QuestionID < b.QuestionID
		}
		if a.QuestionType != b.QuestionType {
			return a.QuestionType < b.QuestionType
		}
		return a.Text < b.Text
	})
	return out, nil
}
