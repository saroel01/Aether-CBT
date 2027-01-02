package crafter

import (
	"fmt"
	"slices"
	"strings"

	"github.com/saroel01/aether-cbt/internal/crafter/preview"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/soal"
)

// Check inspects a quiz for what would disturb an exam, in the same words and numbers as the
// check of an iSpring package. It never contains answers.
func (s *Source) Check() ispring.CheckReport {
	r := ispring.CheckReport{Readable: true, QuizTitle: shorten(strings.TrimSpace(s.Draft.Title), 120), Findings: []ispring.Finding{}}
	doc := s.Document()
	if paper, err := doc.Arrange(1, "00000000"); err == nil {
		for _, item := range paper.Items {
			if q := &doc.Questions[item.Question]; q.Type != soal.TypeInfo && q.Points > 0 {
				r.PerStudent++
			}
		}
	}
	sources := map[string]int{}
	for i, q := range s.Draft.Items {
		sources[q.ID] = i
	}
	numbers := map[string]ispring.Finding{} // question -> where it stands
	add := func(f ispring.Finding) {
		if f.Severity == ispring.SeverityError {
			r.ErrorCount++
		} else {
			r.WarningCount++
		}
		r.Findings = append(r.Findings, f)
	}
	for _, g := range doc.Groups {
		n := 0
		for _, at := range g.Questions {
			q := &doc.Questions[at]
			if q.HasImage() {
				r.ImageQuestions++
			}
			if q.Opinion {
				r.Opinions++
			}
			if q.Type == soal.TypeInfo || q.Points <= 0 {
				continue
			}
			n++
			r.TotalQuestions++
			numbers[q.ID] = ispring.Finding{Group: g.Title, GroupNumber: n, Question: r.TotalQuestions, Text: shorten(q.Plain, 120)}
		}
	}
	for _, p := range preview.Problems(s.Draft) {
		f := numbers[p.Item]
		f.Severity, f.Code, f.Message = ispring.SeverityError, "crafter", p.Message
		f.Fix = "Perbaiki di Aether Quiz Crafter, lalu simpan ZIP-nya lagi."
		add(f)
	}
	for _, q := range doc.Questions {
		f, scored := numbers[q.ID]
		if !scored {
			continue
		}
		src := s.Draft.Items[sources[q.ID]]
		if n := s.Draft.Flow.Effective(q.ID).Penalty; n != nil && *n > 0 && q.Type != soal.TypeEssay {
			f.Severity, f.Code = ispring.SeverityWarning, "penalty"
			f.Message = fmt.Sprintf("Jawaban salah pada soal ini mengurangi nilai siswa sebanyak %d.", *n)
			f.Fix = "Kalau tidak disengaja, hapus pengurangan nilainya di Aether Quiz Crafter."
			add(f)
		}
		if drawn(src) {
			f.Severity, f.Code = ispring.SeverityWarning, "slide_layout"
			f.Message = "Slide soal ini memakai bentuk seperti kotak, garis, atau panah. Layar ujian menampilkan isi soal tanpa bentuk itu."
			f.Fix = "Lihat soalnya di Lihat soal. Kalau bentuknya penting, jadikan bagian dari gambar."
			add(f)
		}
	}
	if r.TotalQuestions == 0 {
		add(ispring.Finding{Severity: ispring.SeverityError, Code: "no_questions", Message: "Tidak ada soal yang diberi nilai di dalam kuis ini.",
			Fix: "Isi soalnya di Aether Quiz Crafter, lalu simpan ZIP-nya lagi."})
	}
	slices.SortStableFunc(r.Findings, func(a, b ispring.Finding) int {
		return strings.Compare(a.Severity, b.Severity) // error before warning
	})
	return r
}

func shorten(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return strings.TrimSpace(string(r[:limit])) + "…"
}
