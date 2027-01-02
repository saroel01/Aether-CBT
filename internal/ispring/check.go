package ispring

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Finding severities. An error would break or misgrade the exam, so the upload is refused;
// a warning only needs a human look.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
)

// maxFindings bounds the report of a badly broken package. The counts stay exact.
const maxFindings = 1000

// Finding is one problem in a package. Question is the bank position used by the blueprint
// and item analysis (0 when the finding concerns the whole package or a group).
type Finding struct {
	Severity    string `json:"severity"`
	Code        string `json:"code"`
	Message     string `json:"message"`       // what is wrong and what it means, for teachers
	Fix         string `json:"fix,omitempty"` // what to do about it
	Question    int    `json:"question,omitempty"`
	Group       string `json:"group,omitempty"`
	GroupNumber int    `json:"group_number,omitempty"` // position inside the group
	Text        string `json:"text,omitempty"`         // start of the question text, or the numbers of a group
}

// CheckReport is the result of checking one package. It never contains answers.
type CheckReport struct {
	Readable       bool      `json:"readable"` // false when the question data could not be read
	TotalQuestions int       `json:"total_questions"`
	Opinions       int       `json:"opinions,omitempty"`    // questions without points
	PerStudent     int       `json:"questions_per_student"` // below the total when groups draw some of theirs
	ImageQuestions int       `json:"image_questions"`       // questions that show a picture anywhere
	ErrorCount     int       `json:"error_count"`
	WarningCount   int       `json:"warning_count"`
	QuizTitle      string    `json:"quiz_title"` // title typed in iSpring; students see the exam's title
	Findings       []Finding `json:"findings"`
	Source         string    `json:"source,omitempty"` // "crafter" for a quiz made in Aether Quiz Crafter
}

func (r *CheckReport) add(f Finding) {
	if f.Severity == SeverityError {
		r.ErrorCount++
	} else {
		r.WarningCount++
	}
	r.Findings = append(r.Findings, f)
}

var scriptSrcRe = regexp.MustCompile(`(?i)<script[^>]*\ssrc\s*=\s*["']([^"']+)["']`)

// CheckPackage inspects an exported index.html. assetProblem reports what is wrong with a
// package-relative file ("" when it is usable), which keeps this package free of disk access.
//
// The application shows and grades every question itself. What it cannot show or grade is an
// error with advice; what works but may surprise the teacher is a warning.
func CheckPackage(indexHTML []byte, essayPoints map[string]float64, assetProblem func(rel string) string) CheckReport {
	r := CheckReport{Findings: []Finding{}}
	incomplete := false
	for _, m := range scriptSrcRe.FindAllSubmatch(indexHTML, -1) {
		src := string(m[1])
		if strings.Contains(src, ":") || strings.HasPrefix(src, "//") {
			continue // absolute URL or data URI
		}
		src, _, _ = strings.Cut(src, "?")
		if assetProblem(src) != "" {
			incomplete = true
		}
	}
	if incomplete {
		r.add(Finding{Severity: SeverityError, Code: "player_file",
			Message: "Isi ZIP tidak lengkap, jadi soal tidak akan terbuka di layar siswa.",
			Fix:     "Ekspor ulang dari iSpring, lalu jadikan ZIP seluruh isi folder hasilnya. Jangan ada yang tertinggal."})
	}

	root, err := decodePlayerData(indexHTML)
	groups := jArr(jObj(jObj(root, "d"), "sl"), "g")
	if err != nil || groups == nil {
		r.add(Finding{Severity: SeverityError, Code: "unreadable",
			Message: "Isi soal tidak bisa dibaca, jadi soal ini tidak bisa ditampilkan ke siswa.",
			Fix:     "Pastikan ZIP ini hasil ekspor HTML5 dari iSpring QuizMaker, lalu ekspor dan unggah lagi."})
		return r
	}
	r.Readable = true
	r.QuizTitle = shorten(clean(jStr(jObj(root, "d"), "T")), 120)
	reader := newDocumentReader(root)
	for _, p := range reader.problems {
		r.add(Finding{Severity: p.Severity, Code: p.Code, Message: p.Message, Fix: p.Fix})
	}
	answerable, openEssays := 0, 0

	assets := assetChecker{resources: jObj(root, "rs"), problem: assetProblem, cache: map[string]assetFinding{}, used: map[string]bool{}}
	sameAnswers := map[string]int{} // answers of a question -> its number
	for _, g := range groups {
		gm, _ := g.(map[string]any)
		title := clean(jStr(gm, "T"))
		number := 0
		points := map[float64]bool{}
		for _, s := range jArr(gm, "S") {
			slide, _ := s.(map[string]any)
			q, scored, known := buildKeyQuestion(slide)
			at := Finding{Group: title, Text: shorten(richText(jObj(slide, "D")), 120)}
			if scored {
				r.TotalQuestions++
				number++
				at.Question, at.GroupNumber = r.TotalQuestions, number
			}
			add := func(severity, code, message, fix string) {
				f := at
				f.Severity, f.Code, f.Message, f.Fix = severity, code, message, fix
				r.add(f)
			}
			if scored {
				checkQuestion(q, slide, known, add)
				if q.Points > 0 {
					points[q.Points] = true
				}
				if answers := copiedAnswers(q); answers != "" {
					if first := sameAnswers[answers]; first != 0 {
						add(SeverityWarning, "answers_copied",
							fmt.Sprintf("Pilihan dan kunci soal ini sama persis dengan soal nomor %d. Mungkin tertinggal saat menyalin soal.", first),
							"Buka kedua soal itu di iSpring. Kalau memang disengaja, abaikan catatan ini.")
					} else {
						sameAnswers[answers] = r.TotalQuestions
					}
				}
				if q.Penalty > 0 {
					add(SeverityWarning, "penalty",
						"Jawaban salah pada soal ini mengurangi nilai siswa.",
						"Kalau tidak disengaja, ubah pengurangan nilainya menjadi 0 di iSpring.")
				}
			} else if isEssay(q.Type) && essayPoints[q.ID] > 0 {
				answerable++
			} else if isEssay(q.Type) {
				openEssays++
				add(SeverityWarning, "essay_points",
					"Soal esai ini belum punya nilai maksimal, jadi belum bisa dikoreksi.",
					"Isi nilai maksimalnya di Lihat soal setelah soal tersimpan.")
			} else if jObj(slide, "C") != nil {
				answerable++
			}
			before := len(reader.problems)
			shown, ok := reader.next(slide)
			if ok && shown.HasImage() {
				r.ImageQuestions++
			}
			for _, p := range reader.problems[before:] {
				if incomplete && p.Code == "asset_unknown" {
					continue
				}
				add(p.Severity, p.Code, p.Message, p.Fix)
			}
			// An incomplete ZIP loses its pictures too: one cause, one finding.
			if incomplete {
				continue
			}
			for _, problem := range assets.check(slide) {
				add(SeverityError, "asset", problem.message, problem.fix)
			}
		}
		sel := jObj(gm, "s")
		draw := int(jNum(sel, "rs"))
		if jStr(sel, "st") != "randomSelection" || draw <= 0 {
			draw = number
		}
		r.PerStudent += min(draw, number)
		if draw < number && len(points) > 1 {
			r.add(Finding{Severity: SeverityWarning, Code: "draw_points_differ", Group: title,
				Text:    fmt.Sprintf("Setiap siswa mendapat %d dari %d soal", draw, number),
				Message: "Soal di grup acak ini nilainya berbeda-beda, jadi bobot soal yang didapat tiap siswa bisa tidak sama.",
				Fix:     "Samakan nilai semua soal di grup itu, atau pisahkan soal yang nilainya berbeda ke grup lain."})
		}
		if draw > number && number > 0 {
			r.add(Finding{Severity: SeverityWarning, Code: "draw_exceeds_pool", Group: title,
				Text:    fmt.Sprintf("Diatur menampilkan %d soal, isinya hanya %d soal", draw, number),
				Message: "Jumlah soal yang ditampilkan melebihi isi grup, jadi siswa mendapat lebih sedikit soal daripada yang diatur.",
				Fix:     "Tambah soalnya atau kurangi jumlah yang ditampilkan. Kalau memang disengaja, abaikan catatan ini."})
		}
	}
	switch {
	case r.TotalQuestions > 0 || openEssays > 0:
	case answerable > 0:
		r.add(Finding{Severity: SeverityError, Code: "survey_only",
			Message: "Paket ini berisi survei. Tidak ada soal yang diberi nilai, jadi belum bisa dipakai untuk ujian.",
			Fix:     "Kalau ini seharusnya ujian, buat sebagai Graded Quiz di iSpring dan isi nilai tiap soal, lalu ekspor lagi."})
	default:
		r.add(Finding{Severity: SeverityError, Code: "no_questions",
			Message: "Tidak ada soal di dalam paket ini.",
			Fix:     "Periksa lagi apakah kuis yang diekspor sudah benar."})
	}
	// Pictures outside the questions: covers, result pages and shared backgrounds.
	if !incomplete {
		for _, problem := range assets.rest() {
			r.add(Finding{Severity: SeverityError, Code: "asset", Message: problem.message, Fix: problem.fix})
		}
	}

	sort.SliceStable(r.Findings, func(i, j int) bool {
		return r.Findings[i].Severity == SeverityError && r.Findings[j].Severity != SeverityError
	})
	if len(r.Findings) > maxFindings {
		r.Findings = r.Findings[:maxFindings]
	}
	return r
}

func checkQuestion(q KeyQuestion, slide map[string]any, pointsKnown bool, add func(severity, code, message, fix string)) {
	if enabled, known := jObj(slide, "s")["ee"].(bool); known && !enabled {
		add(SeverityWarning, "not_scored",
			"Soal ini tidak diberi nilai, jadi tidak dihitung dalam nilai siswa.",
			"Kalau seharusnya dinilai, aktifkan penilaiannya di iSpring.")
		return
	}
	if isEssay(q.Type) {
		if q.Points <= 0 {
			add(SeverityWarning, "essay_points",
				"Nilai maksimal soal esai ini belum diisi.",
				"Isi nilainya di iSpring supaya jawaban siswa bisa dikoreksi.")
		}
		return // corrected by the teacher, so no key is expected
	}
	if pointsKnown && q.Points <= 0 {
		add(SeverityError, "no_points",
			"Nilai soal ini 0. Siswa yang menjawab benar tidak mendapat nilai.",
			"Buka soal ini di iSpring, lalu isi nilainya.")
	} else if !pointsKnown {
		add(SeverityError, "points_per_answer",
			"Nilai soal ini diatur dengan cara yang belum bisa dihitung aplikasi.",
			"Di iSpring, atur satu nilai untuk satu soal.")
		return
	}

	switch q.Type {
	case KeyTypeMultipleChoice, KeyTypeTrueFalse, KeyTypeMultipleResponse:
		if len(q.Correct) == 0 {
			add(SeverityError, "no_key",
				"Belum ada jawaban yang ditandai benar, jadi jawaban siswa tidak bisa dinilai.",
				"Buka soal ini di iSpring, lalu tandai jawaban yang benar.")
			return
		}
		checkOptions(jArr(jObj(slide, "C"), "chs"), add)
	case KeyTypeMatching:
		if len(q.Pairs) == 0 {
			add(SeverityError, "no_key",
				"Pasangan jawabannya belum diisi, jadi jawaban siswa tidak bisa dinilai.",
				"Buka soal ini di iSpring, lalu isi pasangan jawabannya.")
			return
		}
		premises := []any{}
		for _, p := range jArr(jObj(slide, "C"), "m") {
			pm, _ := p.(map[string]any)
			premises = append(premises, pm["p"])
		}
		checkOptions(premises, add)
	case KeyTypeSequence:
		if len(q.Correct) == 0 {
			add(SeverityError, "no_key",
				"Urutan jawabannya belum diisi, jadi jawaban siswa tidak bisa dinilai.",
				"Buka soal ini di iSpring, lalu isi urutan yang benar.")
			return
		}
		checkOptions(jArr(jObj(slide, "C"), "chs"), add)
	case KeyTypeNumeric:
		if !q.Gradable {
			add(SeverityError, "no_key",
				"Angka jawaban yang benar belum diisi atau belum bisa dibaca aplikasi.",
				"Buka soal ini di iSpring, lalu isi angka jawabannya.")
		}
	case KeyTypeTypeIn, KeyTypeBlanks, KeyTypeSelect, KeyTypeWordBank:
		if !q.Gradable {
			add(SeverityError, "no_key",
				"Ada isian yang belum punya jawaban benar, jadi jawaban siswa tidak bisa dinilai.",
				"Buka soal ini di iSpring, lalu lengkapi jawaban yang benar.")
		}
	case KeyTypeHotspot:
		if !q.Gradable {
			add(SeverityError, "no_key",
				"Area jawaban pada gambar belum ditandai atau belum bisa dibaca aplikasi.",
				"Buka soal ini di iSpring, lalu tandai area yang benar dengan kotak, lingkaran, atau bentuk bebas.")
		}
	}
}

// copiedAnswers identifies the answers of a question that are too long to be the same as
// those of another question by chance, "" for all others.
func copiedAnswers(q KeyQuestion) string {
	var texts []string
	switch q.Type {
	case KeyTypeMultipleChoice, KeyTypeMultipleResponse:
		texts = append(sortedStrings(append([]string{}, q.Choices...)), sortedStrings(append([]string{""}, q.Correct...))...)
	case KeyTypeMatching:
		for _, p := range q.Pairs {
			texts = append(texts, p[0]+"\x1f"+p[1])
		}
		texts = sortedStrings(texts)
	case KeyTypeSequence:
		texts = q.Correct
	}
	joined := NormalizeText(strings.Join(texts, " \x1e "))
	if len([]rune(joined)) < 80 {
		return ""
	}
	return q.Type + joined
}

// checkOptions flags options a student cannot tell apart. Options that show a picture are
// fine without words, and empty ones are reported while reading the question.
func checkOptions(options []any, add func(severity, code, message, fix string)) {
	seen := make(map[string]bool, len(options))
	for _, o := range options {
		m, _ := o.(map[string]any)
		refs := map[string]bool{}
		collectRefs(m, refs)
		text := NormalizeText(richText(jObj(m, "t")))
		if text == "" || len(refs) > 0 {
			continue
		}
		if seen[text] {
			add(SeverityWarning, "option_repeated",
				"Ada pilihan jawaban yang tulisannya sama persis.",
				"Ubah salah satunya di iSpring supaya siswa bisa membedakannya.")
			return
		}
		seen[text] = true
	}
}

// assetFinding is what a teacher reads about an unusable file. File names stay out: exported
// names are hashes that mean nothing in iSpring; the question number locates the picture.
type assetFinding struct{ message, fix string }

// assetChecker resolves storage:// references through the package's resource table
// (rs.i images, rs.a audio, rs.v video).
type assetChecker struct {
	resources map[string]any
	problem   func(rel string) string
	cache     map[string]assetFinding
	used      map[string]bool
}

// check returns the problems of every resource referenced anywhere below node.
func (a *assetChecker) check(node any) []assetFinding {
	refs := map[string]bool{}
	collectRefs(node, refs)
	return a.problems(refs)
}

// rest returns the problems of declared resources no question refers to.
func (a *assetChecker) rest() []assetFinding {
	refs := map[string]bool{}
	for _, kind := range []string{"i", "a", "v"} {
		for ref := range jObj(a.resources, kind) {
			if !a.used[ref] {
				refs[ref] = true
			}
		}
	}
	return a.problems(refs)
}

func (a *assetChecker) problems(refs map[string]bool) []assetFinding {
	seen := map[assetFinding]bool{}
	var out []assetFinding
	for ref := range refs {
		a.used[ref] = true
		found, cached := a.cache[ref]
		if !cached {
			found = a.resolve(ref)
			a.cache[ref] = found
		}
		if found.message != "" && !seen[found] {
			seen[found] = true
			out = append(out, found)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].message < out[j].message })
	return out
}

func (a *assetChecker) resolve(ref string) assetFinding {
	for _, kind := range []struct{ key, label string }{{"i", "Gambar"}, {"a", "Audio"}, {"v", "Video"}} {
		entry := jObj(jObj(a.resources, kind.key), ref)
		// The exported file can have another extension than the reference (PNG saved as JPG).
		rel := strings.ReplaceAll(jStr(entry, "s"), "\\", "/")
		if !strings.HasPrefix(rel, "data/") {
			continue // unknown shape or embedded content: nothing to look up
		}
		if p := a.problem(rel); p != "" {
			return assetFinding{
				message: fmt.Sprintf("%s %s, jadi tidak akan muncul di layar siswa.", kind.label, p),
				fix:     fmt.Sprintf("Pasang ulang %s di iSpring, lalu ekspor dan jadikan ZIP seluruh isi folder hasilnya.", strings.ToLower(kind.label)),
			}
		}
	}
	return assetFinding{}
}

func collectRefs(node any, refs map[string]bool) {
	switch v := node.(type) {
	case map[string]any:
		for _, child := range v {
			collectRefs(child, refs)
		}
	case []any:
		for _, child := range v {
			collectRefs(child, refs)
		}
	case string:
		if strings.HasPrefix(v, "storage://") {
			refs[v] = true
		}
	}
}

func shorten(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return strings.TrimSpace(string(r[:limit])) + "…"
}
