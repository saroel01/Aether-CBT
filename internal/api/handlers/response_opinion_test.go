package handlers

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/soal"
)

// What students think is counted for the teacher. It changes no score, needs no grading and
// stays out of the figures about the questions.
func TestOpinionsInsideAnExam(t *testing.T) {
	e := newCrafterExam(t, "pendapat")
	if len(e.key.Opinions) != 3 || slices.ContainsFunc(e.key.Questions, func(q ispring.KeyQuestion) bool { return q.Type == ispring.KeyTypeEssay }) {
		t.Fatalf("%+v", e.key.Opinions)
	}
	base := fmt.Sprintf("/teacher/teaching/packages/%d", e.pkg)
	var shown shownPackage
	e.want(200)(e.call(e.bu, "GET", base+"/questions", nil, nil, "", &shown))
	for _, q := range shown.Questions {
		if q.NeedsPoints {
			t.Errorf("a question without points asks for some: %+v", q)
		}
	}
	// Everybody knows half of the answers; only some say what they think.
	sit := func(student int, opinion func(q *soal.Question) soal.Answer) {
		n := 0
		e.sitCrafter(student, func(q *soal.Question, k ispring.KeyQuestion, item soal.PaperItem) soal.Answer {
			if q.Opinion {
				return opinion(q)
			}
			if n++; n%2 == 0 {
				return soal.Answer{}
			}
			return solved(q, k, item)
		})
	}
	silent := func(*soal.Question) soal.Answer { return soal.Answer{} }
	says := func(choice int, text string) func(q *soal.Question) soal.Answer {
		return func(q *soal.Question) soal.Answer {
			switch q.Type {
			case soal.TypeTable:
				return soal.Answer{Slots: []int{choice, 4}}
			case soal.TypeSingle:
				return soal.Answer{Picks: []int{choice}}
			}
			return soal.Answer{Text: text}
		}
	}
	sit(300, silent)
	sit(301, says(0, "Seru"))
	sit(302, says(3, "Seru"))
	sit(303, says(3, "Terlalu lama"))
	e.gradeCrafter()
	_, score, max := e.result(300)
	if max != 84 || score <= 0 {
		t.Fatalf("%v of %v", score, max)
	}
	for student := 301; student < 304; student++ {
		if _, got, of := e.result(student); got != score || of != max {
			t.Errorf("student %d: %v of %v, want %v of %v", student, got, of, score, max)
		}
	}
	e.exec(`UPDATE hasil_tes SET analysis_class_id=2`)
	if n := e.count(`SELECT count(*) FROM essay_grade_current v JOIN hasil_tes_detail d ON d.id=v.detail_id JOIN hasil_tes h ON h.id=d.hasil_tes_id WHERE h.exam_session_id=70`); n != 0 {
		t.Errorf("%d essays wait for a grade", n)
	}
	var recap []ExamResultRow
	e.want(200)(e.call(e.bu, "GET", "/teacher/teaching/results", nil, nil, "", &recap))
	for _, r := range recap {
		if r.AwaitingCorrection || r.Nilai == nil {
			t.Errorf("%+v", r)
		}
	}

	var report responseAnalysis
	body := e.want(200)(e.call(e.bu, "GET", "/teacher/teaching/item-analysis", nil, nil, "", &report))
	if len(report.Items) != len(e.key.Questions) || strings.Contains(body, "Siswa 30") {
		t.Errorf("%d questions in the analysis, %d in the key", len(report.Items), len(e.key.Questions))
	}
	for _, item := range report.Items {
		if item.Total != 4 || item.Unknown != 0 || item.NotDrawn == nil {
			t.Errorf("%s: %+v", item.Text, item)
		}
	}
	if len(report.Opinions) != 3 {
		t.Fatalf("%+v", report.Opinions)
	}
	for _, o := range report.Opinions {
		if o.Answered != 3 || o.Empty != 1 {
			t.Errorf("%s: %d answered, %d empty", o.Type, o.Answered, o.Empty)
		}
		switch o.Type {
		case "likertScaleQuestion":
			if len(o.Rows) != 2 || !slices.Equal(o.Rows[0].Counts, []int{1, 0, 0, 2, 0}) || !slices.Equal(o.Rows[1].Counts, []int{0, 0, 0, 0, 3}) || o.Rows[0].Answered != 3 || o.Choices[0] != "Sangat tidak setuju" {
				t.Errorf("scale: %+v", o)
			}
		case "multipleChoiceQuestion":
			if len(o.Rows) != 1 || o.Rows[0].Counts[0] != 1 || o.Rows[0].Counts[3] != 2 {
				t.Errorf("choice: %+v", o)
			}
		case "openQuestion":
			if !reflect.DeepEqual(o.Texts, []choiceCount{{"Seru", 2}, {"Terlalu lama", 1}}) {
				t.Errorf("text: %+v", o.Texts)
			}
		default:
			t.Errorf("%+v", o)
		}
	}
}
