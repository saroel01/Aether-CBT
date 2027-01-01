package ispring

import (
	"fmt"
	"math"
	"regexp"
	"strings"

	"golang.org/x/net/html"

	"github.com/saroel01/aether-cbt/internal/soal"
)

// Problem is something in a package that the application cannot show or grade. Question is a
// position in the document.
type Problem struct {
	Question int // -1 for the whole package
	Severity string
	Code     string
	Message  string
	Fix      string
}

var documentTypes = map[string]string{
	KeyTypeMultipleChoice: soal.TypeSingle, KeyTypeTrueFalse: soal.TypeTrueFalse, KeyTypeMultipleResponse: soal.TypeMultiple,
	KeyTypeMatching: soal.TypeMatch, KeyTypeSequence: soal.TypeOrder, KeyTypeEssay: soal.TypeEssay,
	KeyTypeTypeIn: soal.TypeText, KeyTypeNumeric: soal.TypeNumber, KeyTypeBlanks: soal.TypeBlanks,
	KeyTypeSelect: soal.TypeSelect, KeyTypeWordBank: soal.TypeWords, KeyTypeHotspot: soal.TypeHotspot, KeyTypeDND: soal.TypePlace,
	KeyTypeStatements: soal.TypeTable,
}

// ReadDocument reads the questions of an exported index.html into the application's own
// format. The document holds no key. Problems with severity error make the package unusable
// for students.
func ReadDocument(indexHTML []byte) (*soal.Document, []Problem, error) {
	root, err := decodePlayerData(indexHTML)
	if err != nil {
		return nil, nil, err
	}
	doc, problems := readDocument(root)
	if doc == nil {
		return nil, nil, fmt.Errorf("ispring: player data has no question groups (d.sl.g)")
	}
	return doc, problems, nil
}

func readDocument(root map[string]any) (*soal.Document, []Problem) {
	groups := jArr(jObj(jObj(root, "d"), "sl"), "g")
	if groups == nil {
		return nil, nil
	}
	b := newDocumentReader(root)
	for _, g := range groups {
		gm, _ := g.(map[string]any)
		sel := jObj(gm, "s")
		group := soal.Group{Title: clean(jStr(gm, "T"))}
		if jStr(sel, "st") == "randomSelection" {
			group.Draw = int(jNum(sel, "rs"))
		}
		for _, s := range jArr(gm, "S") {
			slide, _ := s.(map[string]any)
			if q, ok := b.next(slide); ok {
				q.Group = group.Title
				group.Questions = append(group.Questions, len(b.doc.Questions)-1)
			}
		}
		b.doc.Groups = append(b.doc.Groups, group)
	}
	return b.doc, b.problems
}

func newDocumentReader(root map[string]any) *documentReader {
	data := jObj(root, "d")
	quiz := jObj(jObj(jObj(data, "s"), "q"), "sp")
	b := &documentReader{doc: &soal.Document{Title: clean(jStr(data, "T")), Shuffle: jBool(quiz, "sq")}, resources: jObj(root, "rs"), files: map[string]int{}, at: -1}
	if st := jStr(quiz, "st"); st != "" && st != "selectGroups" {
		b.problem(SeverityError, "quiz_draw",
			"Soal ini diacak dari seluruh kuis, sehingga jumlah soal tiap siswa tidak bisa dipastikan.",
			"Di iSpring, atur jumlah soal acak pada tiap grup, bukan untuk seluruh kuis.")
	}
	return b
}

// next adds a slide to the document. A slide with nothing on it is left out.
func (b *documentReader) next(slide map[string]any) (*soal.Question, bool) {
	b.at = len(b.doc.Questions)
	q, ok := b.question(slide)
	if !ok {
		return nil, false
	}
	b.doc.Questions = append(b.doc.Questions, q)
	return &b.doc.Questions[b.at], true
}

type documentReader struct {
	doc       *soal.Document
	resources map[string]any
	files     map[string]int
	problems  []Problem
	at        int
}

func (b *documentReader) problem(severity, code, message, fix string) {
	for _, p := range b.problems {
		if p.Question == b.at && p.Code == code {
			return
		}
	}
	b.problems = append(b.problems, Problem{Question: b.at, Severity: severity, Code: code, Message: message, Fix: fix})
}

// media resolves a storage:// reference or an exported path.
func (b *documentReader) media(ref string) (soal.Media, bool) {
	for _, kind := range []struct{ key, name string }{{"i", "image"}, {"a", "audio"}, {"v", "video"}} {
		table := jObj(b.resources, kind.key)
		entry := jObj(table, ref)
		if entry == nil {
			for _, candidate := range table {
				cm, _ := candidate.(map[string]any)
				if ref != "" && strings.ReplaceAll(jStr(cm, "s"), "\\", "/") == strings.ReplaceAll(ref, "\\", "/") {
					entry = cm
				}
			}
		}
		rel := strings.ReplaceAll(jStr(entry, "s"), "\\", "/")
		if !strings.HasPrefix(rel, "data/") {
			continue
		}
		file, ok := b.files[rel]
		if !ok {
			file = len(b.doc.Files)
			b.files[rel] = file
			b.doc.Files = append(b.doc.Files, rel)
		}
		m := soal.Media{Kind: kind.name, File: file}
		if kind.name == "image" {
			m.Width, m.Height = int(jNum(entry, "v")), int(jNum(entry, "h"))
		}
		return m, true
	}
	return soal.Media{}, false
}

func (b *documentReader) mediaOf(nodes ...any) []soal.Media {
	refs := map[string]bool{}
	for _, node := range nodes {
		collectRefs(node, refs)
	}
	var out []soal.Media
	for _, ref := range sortedKeys(refs) {
		if m, ok := b.media(ref); ok {
			out = append(out, m)
		} else {
			b.problem(SeverityError, "asset_unknown", "Ada gambar, audio, atau video yang tidak ikut terekspor.",
				"Pasang ulang di iSpring, lalu ekspor lagi.")
		}
	}
	return out
}

func (b *documentReader) text(node map[string]any) string {
	r := &textReader{file: b.media}
	out := r.convert(node)
	b.checkText(r)
	return out
}

func (b *documentReader) checkText(r *textReader) {
	if r.unknown {
		b.problem(SeverityError, "text_object",
			"Ada rumus atau objek di dalam tulisan soal ini yang belum bisa ditampilkan aplikasi.",
			"Ganti dengan gambar di iSpring: hapus objeknya, lalu pasang gambarnya di soal.")
	}
}

func without(m map[string]any, keys ...string) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	for _, k := range keys {
		delete(out, k)
	}
	return out
}

func (b *documentReader) items(raw []any, labels []string) []soal.Item {
	out := make([]soal.Item, 0, len(raw))
	for i, item := range raw {
		m, _ := item.(map[string]any)
		it := soal.Item{HTML: b.text(jObj(m, "t")), Label: labels[i]}
		it.Media = b.mediaOf(without(m, "t"))
		if it.HTML == "" && len(it.Media) == 0 {
			b.problem(SeverityWarning, "option_empty", "Ada pilihan jawaban yang kosong.", "Lengkapi pilihan itu di iSpring, atau hapus kalau tidak dipakai.")
		}
		out = append(out, it)
	}
	return out
}

func (b *documentReader) question(slide map[string]any) (soal.Question, bool) {
	kind := jStr(slide, "tp")
	settings, content := jObj(slide, "s"), jObj(slide, "C")
	key, scored, _ := buildKeyQuestion(slide)
	q := soal.Question{ID: key.ID, Type: documentTypes[kind], HTML: b.text(jObj(slide, "D")), Plain: key.Text, Points: key.Points}
	if !scored {
		q.Points = 0
	}
	q.Media = b.mediaOf(slide["at"])
	if q.Type == "" {
		if scored {
			b.problem(SeverityError, "type_unknown", "Jenis soal ini belum didukung aplikasi.", "Ubah ke jenis soal lain di iSpring.")
		} else if q.HTML == "" && len(q.Media) == 0 {
			return q, false
		} else if content != nil {
			b.problem(SeverityWarning, "page_only", "Halaman ini ditampilkan sebagai bacaan saja, tanpa tempat menjawab.",
				"Kalau siswa harus menjawab, ubah ke jenis soal lain di iSpring.")
		}
		q.Type = soal.TypeInfo
	}
	limit := jObj(settings, "al")
	if jBool(limit, "e") {
		q.Limit = int(math.Max(jNum(limit, "v"), 0))
	}
	used := map[string]bool{} // slide shapes that are part of the answer
	switch q.Type {
	case soal.TypeSingle, soal.TypeTrueFalse, soal.TypeMultiple:
		choices := jArr(content, "chs")
		labels, _ := itemLabels(choices, true)
		q.Options = b.items(choices, labels)
		q.Shuffle = jBool(settings, "sh")
		if q.Type != soal.TypeMultiple {
			q.Limit = 0
		}
	case soal.TypeOrder:
		choices := jArr(content, "chs")
		labels, _ := itemLabels(choices, false)
		q.Options = b.items(choices, labels)
	case soal.TypeMatch:
		var premises, responses []any
		for _, p := range jArr(content, "m") {
			pm, _ := p.(map[string]any)
			premises = append(premises, pm["p"])
			responses = append(responses, pm["r"])
		}
		responses = append(responses, jArr(jObj(content, "d"), "chs")...)
		left, _ := itemLabels(premises, true)
		right, _ := itemLabels(responses, false)
		q.Targets, q.Options = b.items(premises, left), b.items(responses, right)
	case soal.TypeBlanks, soal.TypeSelect, soal.TypeWords:
		b.gaps(&q, key, content)
		q.Shuffle = jBool(settings, "sh")
	case soal.TypeHotspot:
		picture := b.mediaOf(content["i"])
		if len(picture) != 1 {
			b.problem(SeverityError, "hotspot_picture", "Gambar untuk soal ini tidak ditemukan.", "Pasang ulang gambarnya di iSpring, lalu ekspor lagi.")
		}
		q.Media = append(picture, q.Media...) // the picture to press comes first
	case soal.TypePlace:
		b.place(&q, slide, used)
	}
	b.extras(&q, slide, used)
	return q, true
}

func (b *documentReader) gaps(q *soal.Question, key KeyQuestion, content map[string]any) {
	text := jObj(content, "rt")
	at := map[string]int{}
	data := gapData(content)
	n := 0
	for _, part := range jArr(text, "d") {
		if pm, ok := part.(map[string]any); ok {
			at[jStr(pm, "id")] = n
			n++
		}
	}
	if n != len(data) || n == 0 {
		b.problem(SeverityError, "gaps", "Bagian kosong di dalam soal ini tidak bisa dibaca.", "Buat ulang soal ini di iSpring, lalu ekspor lagi.")
		return
	}
	r := &textReader{file: b.media, gap: func(id string) (int, bool) { i, ok := at[id]; return i, ok }}
	r.convert(text)
	b.checkText(r)
	q.Text = r.rows
	if q.Gaps() != n {
		b.problem(SeverityError, "gaps", "Bagian kosong di dalam soal ini tidak bisa dibaca.", "Buat ulang soal ini di iSpring, lalu ekspor lagi.")
	}
	option := func(text string) soal.Item { return soal.Item{HTML: html.EscapeString(text), Label: text} }
	switch q.Type {
	case soal.TypeSelect:
		for _, gap := range data {
			var list []string
			for _, o := range jArr(gap, "v") {
				text, _ := o.(string)
				list = append(list, clean(text))
			}
			q.Lists = append(q.Lists, list)
		}
	case soal.TypeWords:
		for _, accepted := range key.Blanks {
			for _, word := range accepted {
				q.Options = append(q.Options, option(word))
			}
		}
		for _, word := range key.Extra {
			q.Options = append(q.Options, option(word))
		}
	}
}

// dragShapes is the content of a drag-and-drop question.
type dragShapes struct {
	objects, targets         []map[string]any
	objectNames, targetNames []string
	pairs                    [][2]string
	extra                    []string
	used                     map[string]bool
	problem                  string
}

// readDrag reads which object belongs to which destination. Both are shapes of the slide.
func readDrag(slide map[string]any) dragShapes {
	d := dragShapes{used: map[string]bool{}}
	shapes := map[string]map[string]any{}
	for _, o := range jArr(jObj(slide, "a"), "o") {
		om, _ := o.(map[string]any)
		shapes[jStr(om, "I")] = om
	}
	asItem := func(shape map[string]any) map[string]any {
		return map[string]any{"t": jObj(shape, "rt"), "media": without(shape, "rt", "S")}
	}
	targetAt := map[string]int{}
	belongs := []int{}
	var objects, targets []any
	for _, p := range jArr(jObj(slide, "C"), "d") {
		pm, _ := p.(map[string]any)
		object, target := jStr(jObj(pm, "o"), "s"), jStr(jObj(pm, "d"), "s")
		if object == "" || shapes[object] == nil || (target != "" && shapes[target] == nil) {
			d.problem = "shape"
			continue
		}
		at := -1
		if target != "" {
			known := false
			if at, known = targetAt[target]; !known {
				at = len(targets)
				targetAt[target] = at
				targets = append(targets, asItem(shapes[target]))
				d.targets = append(d.targets, shapes[target])
			}
			d.used[target] = true
		}
		d.used[object] = true
		objects = append(objects, asItem(shapes[object]))
		d.objects = append(d.objects, shapes[object])
		belongs = append(belongs, at)
	}
	d.objectNames, _ = itemLabels(objects, true)
	d.targetNames, _ = itemLabels(targets, true)
	for i, target := range d.targets {
		if richText(jObj(target, "rt")) == "" && len(shapeRefs(target)) == 0 {
			d.targetNames[i] = fmt.Sprintf("Kotak %d", i+1)
		}
	}
	for i, at := range belongs {
		if at < 0 {
			d.extra = append(d.extra, d.objectNames[i])
		} else {
			d.pairs = append(d.pairs, [2]string{d.objectNames[i], d.targetNames[at]})
		}
	}
	return d
}

func shapeRefs(shape map[string]any) []string {
	refs := map[string]bool{}
	collectRefs(without(shape, "rt", "S"), refs)
	return sortedKeys(refs)
}

func (b *documentReader) place(q *soal.Question, slide map[string]any, used map[string]bool) {
	drag := readDrag(slide)
	for name := range drag.used {
		used[name] = true
	}
	if drag.problem != "" || len(drag.objects) == 0 || len(drag.targets) == 0 {
		b.problem(SeverityError, "drag_shapes", "Objek atau tempat tujuan pada soal seret ini tidak bisa dibaca.",
			"Buat ulang pasangan objek dan tujuannya di iSpring, lalu ekspor lagi.")
		return
	}
	item := func(shape map[string]any, label string) soal.Item {
		return soal.Item{HTML: b.text(jObj(shape, "rt")), Media: b.mediaOf(without(shape, "rt", "S")), Label: label}
	}
	picture := pictureBox(slide)
	for i, shape := range drag.objects {
		it := item(shape, drag.objectNames[i])
		if it.HTML == "" && len(it.Media) == 0 {
			b.problem(SeverityError, "drag_empty", "Ada objek seret yang tidak berisi tulisan atau gambar, jadi siswa tidak bisa mengenalinya.",
				"Isi tulisan atau gambar pada objek itu di iSpring.")
		}
		q.Options = append(q.Options, it)
	}
	for i, shape := range drag.targets {
		it := item(shape, drag.targetNames[i])
		if it.HTML == "" && len(it.Media) == 0 {
			box := jObj(shape, "r")
			if picture == nil || box == nil || len(q.Media) == 0 {
				b.problem(SeverityError, "drag_empty", "Ada tempat tujuan yang tidak berisi tulisan atau gambar, jadi siswa tidak bisa mengenalinya.",
					"Isi tulisan pada tempat tujuan itu di iSpring.")
			} else {
				x, y, w, h := jNum(picture, "x"), jNum(picture, "y"), jNum(picture, "w"), jNum(picture, "h")
				it.Area = &[4]float64{(jNum(box, "x") - x) / w, (jNum(box, "y") - y) / h, jNum(box, "w") / w, jNum(box, "h") / h}
			}
		}
		q.Targets = append(q.Targets, it)
	}
}

// pictureBox is where the slide's picture lies, when the teacher placed it by hand.
func pictureBox(slide map[string]any) map[string]any {
	for _, o := range jArr(jObj(slide, "a"), "o") {
		om, _ := o.(map[string]any)
		if box := jObj(om, "r"); jStr(om, "tp") == "slidePicture" && jNum(box, "w") > 0 && jNum(box, "h") > 0 {
			return box
		}
	}
	return nil
}

var blockStart = regexp.MustCompile(`^<(p|ul|ol|table)>`)

// extras keeps text boxes and pictures that were added to the slide by hand.
func (b *documentReader) extras(q *soal.Question, slide map[string]any, used map[string]bool) {
	seen := map[int]bool{}
	for _, m := range q.Media {
		seen[m.File] = true
	}
	added := false
	for _, o := range jArr(jObj(slide, "a"), "o") {
		om, _ := o.(map[string]any)
		name := jStr(om, "I")
		if used[name] || name == "direction" || strings.HasPrefix(name, "content") || strings.HasPrefix(name, "additionalContent") {
			continue
		}
		if text := b.text(jObj(om, "rt")); text != "" {
			added = true
			if !blockStart.MatchString(q.HTML) {
				q.HTML = "<p>" + q.HTML + "</p>"
			}
			q.HTML += "<p>" + strings.NewReplacer("<p>", "", "</p>", "<br>").Replace(text) + "</p>"
		}
		for _, m := range b.mediaOf(without(om, "rt", "S")) {
			if !seen[m.File] {
				seen[m.File], added = true, true
				q.Media = append(q.Media, m)
			}
		}
	}
	if added {
		b.problem(SeverityWarning, "slide_extra", "Ada tulisan atau gambar tambahan di luar kotak soal. Letaknya di aplikasi mengikuti urutan, bukan posisi di iSpring.",
			"Lihat soalnya di aplikasi. Kalau letaknya penting, jadikan satu gambar di iSpring.")
	}
}
