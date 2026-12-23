package ispring

import (
	"bytes"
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
	ImageQuestions int       `json:"image_questions"` // questions with a picture of their own
	ResultSending  string    `json:"result_sending"`  // on, off, or unknown when the export does not say
	ErrorCount     int       `json:"error_count"`
	WarningCount   int       `json:"warning_count"`
	Managed        bool      `json:"managed"`    // the app applies the exam settings itself
	QuizTitle      string    `json:"quiz_title"` // title typed in iSpring; students see the exam's title
	Findings       []Finding `json:"findings"`
}

func (r *CheckReport) add(f Finding) {
	if f.Severity == SeverityError {
		r.ErrorCount++
	} else {
		r.WarningCount++
	}
	r.Findings = append(r.Findings, f)
}

// The start call and the player functions that ispring-shim.js relies on.
var startCallRe = regexp.MustCompile(`QuizPlayer\.start\("[^"]*", "[^"]+", \w+, [^)]*"(?:prompt|always|never)"`)

var playerFunctions = []string{"initializationCompleteEvent", "currentSession", "slidePoolState", "persistState"}

// manageable reports whether the shim recognises this export, so that sending results, the
// time limit and the title no longer depend on what was set in iSpring.
func manageable(indexHTML []byte, root map[string]any, playerJS []byte) bool {
	settings := jObj(jObj(root, "d"), "s")
	if !startCallRe.Match(indexHTML) || jObj(jObj(settings, "q"), "t") == nil || jObj(jObj(settings, "r"), "ss") == nil {
		return false
	}
	for _, name := range playerFunctions {
		if !bytes.Contains(playerJS, []byte(name)) {
			return false
		}
	}
	return true
}

var scriptSrcRe = regexp.MustCompile(`(?i)<script[^>]*\ssrc\s*=\s*["']([^"']+)["']`)

// CheckPackage inspects an exported index.html. assetProblem reports what is wrong with a
// package-relative file ("" when it is usable), which keeps this package free of disk access.
// playerJS is the package's data/player.js.
//
// Only defects proven by the data are errors. Anything the known iSpring format does not
// settle is a warning, so an unfamiliar but working export is not refused.
func CheckPackage(indexHTML, playerJS []byte, assetProblem func(rel string) string) CheckReport {
	r := CheckReport{ResultSending: "unknown", Findings: []Finding{}}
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
		r.add(Finding{Severity: SeverityWarning, Code: "unreadable",
			Message: "Isi soal tidak bisa dibaca, jadi kunci, nilai, dan gambarnya belum diperiksa.",
			Fix:     "Pastikan ZIP ini hasil ekspor HTML5 dari iSpring QuizMaker. Coba dulu soalnya sebelum dipakai ujian."})
		return r
	}
	r.Readable = true
	r.QuizTitle = shorten(clean(jStr(jObj(root, "d"), "T")), 120)
	r.Managed = manageable(indexHTML, root, playerJS)
	if !r.Managed && !incomplete {
		r.add(Finding{Severity: SeverityWarning, Code: "settings_not_managed",
			Message: "Versi iSpring soal ini belum dikenali, jadi waktu habis dan pengiriman nilai mengikuti pengaturan di iSpring.",
			Fix:     "Coba dulu soalnya dari awal sampai nilai masuk sebelum dipakai ujian."})
	}

	report := jObj(jObj(jObj(jObj(root, "d"), "s"), "r"), "ss")
	enabled, known := report["e"].(bool)
	if known && enabled {
		r.ResultSending = "on"
	} else if known {
		r.ResultSending = "off"
		if !r.Managed {
			r.add(Finding{Severity: SeverityError, Code: "result_sending_off",
				Message: "Nilai siswa tidak akan terkirim setelah ujian selesai.",
				Fix:     "Di iSpring, buka Properties, pilih Reporting, lalu centang \"Send quiz result to server\"."})
		}
	}

	assets := assetChecker{resources: jObj(root, "rs"), problem: assetProblem, cache: map[string]assetFinding{}, used: map[string]bool{}}
	for _, g := range groups {
		gm, _ := g.(map[string]any)
		title := clean(jStr(gm, "T"))
		number := 0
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
				if jNum(jObj(jObj(slide, "s"), "e"), "p") > 0 {
					add(SeverityWarning, "penalty",
						"Jawaban salah pada soal ini mengurangi nilai siswa.",
						"Kalau tidak disengaja, ubah pengurangan nilainya menjadi 0 di iSpring.")
				}
				if jObj(jObj(slide, "at"), "i") != nil {
					r.ImageQuestions++
				}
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
		if draw := int(jNum(sel, "rs")); jStr(sel, "st") == "randomSelection" && draw > number && number > 0 {
			r.add(Finding{Severity: SeverityWarning, Code: "draw_exceeds_pool", Group: title,
				Text:    fmt.Sprintf("Diatur menampilkan %d soal, isinya hanya %d soal", draw, number),
				Message: "Jumlah soal yang ditampilkan melebihi isi grup, jadi siswa mendapat lebih sedikit soal daripada yang diatur.",
				Fix:     "Tambah soalnya atau kurangi jumlah yang ditampilkan. Kalau memang disengaja, abaikan catatan ini."})
		}
	}
	if r.TotalQuestions == 0 {
		r.add(Finding{Severity: SeverityError, Code: "no_questions",
			Message: "Tidak ada soal yang bernilai di dalam paket ini.",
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
		add(SeverityWarning, "points_per_answer",
			"Nilai soal ini diatur untuk tiap pilihan jawaban, jadi sistem tidak bisa menghitung ulang nilainya.",
			"Sebaiknya atur satu nilai untuk satu soal di iSpring.")
	}

	switch q.Type {
	case KeyTypeMultipleChoice, KeyTypeTrueFalse, KeyTypeMultipleResponse:
		if len(q.Correct) == 0 {
			add(SeverityError, "no_key",
				"Belum ada jawaban yang ditandai benar, jadi jawaban siswa tidak bisa dinilai.",
				"Buka soal ini di iSpring, lalu tandai jawaban yang benar.")
			return
		}
		checkOptions(q.Choices, add)
	case KeyTypeMatching:
		if len(q.Pairs) == 0 {
			add(SeverityError, "no_key",
				"Pasangan jawabannya belum diisi, jadi jawaban siswa tidak bisa dinilai.",
				"Buka soal ini di iSpring, lalu isi pasangan jawabannya.")
			return
		}
		premises := make([]string, 0, len(q.Pairs))
		for _, p := range q.Pairs {
			premises = append(premises, p[0])
		}
		checkOptions(premises, add)
		for _, p := range q.Pairs {
			if p[1] == "" {
				add(SeverityWarning, "option_no_text",
					"Ada pasangan jawaban yang tidak berisi tulisan.",
					"Kalau isinya gambar, pastikan gambarnya muncul. Kalau memang kosong, lengkapi di iSpring.")
				break
			}
		}
	case KeyTypeSequence:
		if len(q.Correct) == 0 {
			add(SeverityError, "no_key",
				"Urutan jawabannya belum diisi, jadi jawaban siswa tidak bisa dinilai.",
				"Buka soal ini di iSpring, lalu isi urutan yang benar.")
			return
		}
		checkOptions(q.Correct, add)
	default:
		add(SeverityWarning, "type_not_checked",
			"Sistem belum bisa memeriksa kunci untuk jenis soal ini.",
			"Periksa sendiri kunci jawabannya di iSpring.")
	}
}

// checkOptions flags what makes text matching ambiguous. A picture option has no text, so
// an empty one cannot be called an error.
func checkOptions(options []string, add func(severity, code, message, fix string)) {
	seen := make(map[string]bool, len(options))
	empty, repeated := false, false
	for _, o := range options {
		n := NormalizeText(o)
		if n == "" {
			empty = true
		} else if seen[n] {
			repeated = true
		}
		seen[n] = true
	}
	if empty {
		add(SeverityWarning, "option_no_text",
			"Ada pilihan jawaban yang tidak berisi tulisan.",
			"Kalau isinya gambar, pastikan gambarnya muncul. Kalau memang kosong, lengkapi di iSpring.")
	}
	if repeated {
		add(SeverityWarning, "option_repeated",
			"Ada pilihan jawaban yang tulisannya sama persis.",
			"Ubah salah satunya supaya nilai siswa bisa dihitung dengan tepat.")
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
