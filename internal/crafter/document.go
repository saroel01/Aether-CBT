package crafter

import (
	"errors"
	"hash/fnv"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/saroel01/aether-cbt/internal/crafter/presentation"
	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
	"github.com/saroel01/aether-cbt/internal/soal"
)

// Document is the quiz as the application's own screens show it, without the key. Questions of
// a group that is switched off are left out: no student gets them.
func (s *Source) Document() *soal.Document {
	d := s.Draft
	doc := &soal.Document{Title: strings.TrimSpace(d.Title)}
	w := &writer{doc: doc, assets: map[string]quiz.Asset{}, files: map[string]int{}}
	for _, a := range d.Assets {
		w.assets[a.ID] = a
	}
	items := map[string]*quiz.Question{}
	for _, q := range d.Items {
		items[q.ID] = q
	}
	p := &printer{draft: d, doc: doc, items: items, at: map[string]int{}, before: map[string]int{}, opening: map[string]int{}}
	if page, ok := w.welcome(d); ok {
		doc.Questions = append(doc.Questions, page)
		doc.Groups = append(doc.Groups, soal.Group{Questions: []int{0}})
		p.welcome = true
	}
	passages := map[string]int{}
	groupOf := map[string]string{}
	add := func(group *soal.Group, q soal.Question) int {
		at := len(doc.Questions)
		doc.Questions = append(doc.Questions, q)
		group.Questions = append(group.Questions, at)
		return at
	}
	member := func(group *soal.Group, id string) {
		src := items[id]
		q := w.question(src)
		q.Group = group.Title
		if n := d.EffectiveMax(src); n != nil {
			q.Points = float64(*n)
		} else {
			q.Opinion = true
		}
		if s := d.PassageOf(src); s != nil {
			n, seen := passages[s.ID]
			if !seen {
				n = len(doc.Passages)
				passages[s.ID] = n
				text, media := w.text(s.Body.Blocks)
				doc.Passages = append(doc.Passages, soal.Passage{Title: strings.TrimSpace(s.Title), HTML: text, Media: media, Folded: s.Alone})
				if s.Alone { // read on a page of its own before the first of its questions
					p.before[s.ID] = add(group, soal.Question{ID: s.ID, Type: soal.TypeInfo, Group: group.Title, HTML: heading(s.Title) + text, Media: media, Plain: passageName(s)})
				}
			}
			q.Passage = &n
		}
		p.at[id] = add(group, q)
	}
	for _, g := range d.Flow.Groups {
		for _, id := range g.Members {
			groupOf[id] = g.ID
		}
		if !g.Enabled || len(g.Members) == 0 {
			continue
		}
		group := soal.Group{Title: strings.TrimSpace(g.Title)}
		if g.Sample {
			group.Draw = g.Quota
		}
		if s := d.Opening(g); s != nil {
			text, media := w.text(s.Body.Blocks)
			p.opening[g.ID] = add(&group, soal.Question{ID: s.ID, Type: soal.TypeInfo, Group: group.Title, HTML: heading(s.Title) + text, Media: media, Plain: passageName(s)})
		}
		for _, id := range g.Members {
			member(&group, id)
		}
		doc.Groups = append(doc.Groups, group)
	}
	rest := soal.Group{}
	for _, q := range d.Items {
		if groupOf[q.ID] == "" {
			member(&rest, q.ID)
		}
	}
	if len(rest.Questions) > 0 {
		doc.Groups = append(doc.Groups, rest)
	}
	if !d.EachStudent() {
		for i, pack := range d.Packs {
			name := "Paket " + quiz.PackCode(i)
			if pack.Name != "" {
				name = pack.Name
			}
			doc.Packs = append(doc.Packs, name)
		}
	}
	w.extras(d)
	w.explanations(d)
	doc.Arrange, doc.Screen = p.arrange, p.screen
	if d.Ability() != nil {
		doc.Ability = true
		_, p.parts = d.AbilityPlan()
	}
	if d.Flow.Mode != "batch" {
		doc.Steps = p.steps
	}
	return doc
}

// welcome is the page a student reads first: the greeting and the instructions of the teacher.
// The name is known here already, so the page that asks for it is left out.
func (w *writer) welcome(d quiz.Draft) (soal.Question, bool) {
	pages := d.Flow.Pages
	t := &textWriter{}
	part := func(title, body string) {
		if strings.TrimSpace(body) == "" {
			return
		}
		t.WriteString(heading(title))
		for _, line := range strings.Split(body, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				t.WriteString("<p>")
				t.words(quiz.Node{Text: line})
				t.WriteString("</p>")
			}
		}
	}
	title := ""
	if pages.Book != nil {
		title = pages.Book.Styles["welcome"].Title
	}
	part(title, pages.Welcome)
	part("Petunjuk", pages.Instructions)
	part("Informasi", pages.Information)
	if pages.Book != nil {
		for _, step := range pages.Book.Steps {
			part(step.Title, step.Body)
		}
	}
	return soal.Question{ID: "pembuka", Type: soal.TypeInfo, HTML: t.String(), Plain: "Petunjuk"}, t.Len() > 0
}

func heading(title string) string {
	if title = strings.TrimSpace(title); title == "" {
		return ""
	}
	t := &textWriter{}
	t.words(quiz.Node{Text: title, Marks: []string{"strong"}})
	return "<p>" + t.String() + "</p>"
}

func passageName(p *quiz.Passage) string {
	if t := strings.TrimSpace(p.Title); t != "" {
		return t
	}
	return plain(p.Body)
}

// printer lays out papers by the rules Crafter draws with.
type printer struct {
	draft   quiz.Draft
	doc     *soal.Document
	items   map[string]*quiz.Question
	at      map[string]int // question -> position in the document
	before  map[string]int // passage -> its own page
	opening map[string]int // group -> its first page
	welcome bool           // the first question is the page everybody starts with
	parts   map[string]int // of a test in two parts: 0 for Part 1, then the set; others close it
}

var errDraw = errors.New("crafter: this package cannot be drawn")

func (p *printer) arrange(pack int, code string) (*soal.Paper, error) {
	var a quiz.Assignment
	var err error
	out := &soal.Paper{Version: 1}
	if len(p.doc.Packs) > 0 {
		if pack < 1 || pack > len(p.draft.Packs) {
			return nil, errDraw
		}
		a, err = quiz.DrawPack(p.draft, p.draft.Packs[pack-1], "")
		out.Pack = pack
	} else {
		a, err = quiz.DrawStudent(p.draft, code, "")
		out.Code = code
	}
	if err != nil {
		return nil, errors.Join(errDraw, err)
	}
	if p.parts == nil {
		out.Items, err = p.lay(a, a.IDs, pack, code, map[string]bool{})
		return out, err
	}
	const closing = -1
	of := map[int][]string{}
	for _, id := range a.IDs {
		part, ok := p.parts[id]
		if !ok {
			part = closing
		}
		of[part] = append(of[part], id)
	}
	if len(of[0]) == 0 {
		return nil, errDraw
	}
	first := map[string]bool{}
	if out.Items, err = p.lay(a, of[0], pack, code, first); err != nil {
		return nil, err
	}
	out.Stage = &soal.Stage{First: len(out.Items)}
	for _, part := range slices.Sorted(maps.Keys(of)) {
		if part == 0 {
			continue
		}
		list, err := p.lay(a, of[part], pack, code, maps.Clone(first))
		if err != nil {
			return nil, err
		}
		out.Stage.Later = append(out.Stage.Later, soal.Later{Set: max(part, 0), Items: list})
	}
	return out, nil
}

// lay lays out these questions of a draw with the pages that come before them. read holds
// the pages the student has seen by then.
func (p *printer) lay(a quiz.Assignment, ids []string, pack int, code string, read map[string]bool) (out []soal.PaperItem, err error) {
	if p.welcome && len(ids) > 0 && !read["welcome"] {
		read["welcome"] = true
		out = append(out, soal.PaperItem{Question: 0})
	}
	for _, id := range ids {
		src := p.items[id]
		index, ok := p.at[id]
		if src == nil || !ok {
			return nil, errDraw
		}
		if g := "group:" + a.Groups[id]; !read[g] {
			read[g] = true
			if page, ok := p.opening[a.Groups[id]]; ok {
				out = append(out, soal.PaperItem{Question: page})
			}
		}
		if s := src.Passage; s != "" && !read["passage:"+s] {
			read["passage:"+s] = true
			if page, ok := p.before[s]; ok {
				out = append(out, soal.PaperItem{Question: page})
			}
		}
		item := soal.PaperItem{Question: index}
		order := make([]int, 0, len(a.Options[id]))
		for _, option := range a.Options[id] {
			order = append(order, optionIndex(src, option))
		}
		q := &p.doc.Questions[index]
		mix(q, order, pack, code)
		switch {
		case len(order) == 0:
		case q.Type == soal.TypePlace:
			item.Targets = order
		case q.Type == soal.TypeSelect:
			for _, slot := range src.Interaction.Slots {
				own := allowed(src, slot)
				list := []int{}
				for _, at := range order {
					if i := slices.Index(own, at); i >= 0 {
						list = append(list, i)
					}
				}
				item.Lists = append(item.Lists, list)
			}
		default:
			item.Options = order
		}
		out = append(out, item)
	}
	return out, nil
}

// mix puts the options of a question whose own order is the answer in an order of its own. With
// mixing off, Crafter only moves the first option out of its place, the same way for every
// student, and whoever has seen that once knows the key of every such question.
func mix(q *soal.Question, order []int, pack int, code string) {
	switch q.Type {
	case soal.TypeOrder, soal.TypeMatch, soal.TypeWords, soal.TypePlace:
	default:
		return
	}
	h := fnv.New64a()
	h.Write([]byte(code + q.ID))
	random := rand.New(rand.NewPCG(h.Sum64(), uint64(pack)))
	shuffle := func() { random.Shuffle(len(order), func(i, k int) { order[i], order[k] = order[k], order[i] }) }
	for shuffle(); len(order) > 2 && slices.IsSorted(order); {
		shuffle()
	}
}

func optionIndex(q *quiz.Question, id string) int {
	return slices.IndexFunc(q.Options, func(o quiz.Option) bool { return o.ID == id })
}

// allowed lists the options of one slot, in the order of the question.
func allowed(q *quiz.Question, slot quiz.Slot) (out []int) {
	for i, o := range q.Options {
		if slices.Contains(slot.Allowed, o.ID) {
			out = append(out, i)
		}
	}
	return out
}

var types = map[string]string{
	"multipleChoice": soal.TypeSingle, "trueFalse": soal.TypeTrueFalse, "multipleResponse": soal.TypeMultiple,
	"shortAnswer": soal.TypeText, "numeric": soal.TypeNumber, "sequence": soal.TypeOrder, "matching": soal.TypeMatch,
	"fillBlanks": soal.TypeBlanks, "selectLists": soal.TypeSelect, "wordBank": soal.TypeWords, "dragDrop": soal.TypePlace,
	"hotspot": soal.TypeHotspot, "essay": soal.TypeEssay, quiz.StatementTable: soal.TypeTable,
	"likert": soal.TypeTable, // never has a mark
}

func (w *writer) question(src *quiz.Question) soal.Question {
	q := soal.Question{ID: src.ID, Type: types[src.Type], Plain: plain(src.Prompt)}
	blocks := flatten(src)
	without := []string{}
	i := src.Interaction
	switch q.Type {
	case soal.TypeHotspot, soal.TypePlace:
		if board, use, ok := w.board(src); ok {
			q.Media = append(q.Media, board)
			without = append(without, use)
		}
	}
	options := func(word string) {
		texts := make([]string, len(src.Options))
		for n, o := range src.Options {
			texts[n] = plain(o.Body)
		}
		for n, label := range names(texts, word) {
			item := soal.Item{Label: label}
			item.HTML, item.Media = w.text(src.Options[n].Body.Blocks)
			q.Options = append(q.Options, item)
		}
	}
	switch q.Type {
	case soal.TypeSingle, soal.TypeTrueFalse, soal.TypeOrder:
		options("Pilihan")
	case soal.TypeMultiple:
		options("Pilihan")
		lo, hi := quiz.ChoiceBounds(src)
		if hi < len(src.Options) {
			q.Limit = hi
		}
		if lo > 1 {
			q.Min = lo
		}
	case soal.TypeNumber:
		q.Unit = i.Unit != ""
	case soal.TypeMatch:
		options("Pasangan")
		q.Reuse = i.Reuse
		for n, label := range slotNames(i.Slots) {
			q.Targets = append(q.Targets, soal.Item{HTML: escaped(i.Slots[n].Label), Label: label})
		}
	case soal.TypeBlanks, soal.TypeSelect, soal.TypeWords:
		if q.Type == soal.TypeWords {
			options("Kata")
			q.Reuse = i.Reuse
		}
		if q.Type == soal.TypeSelect {
			for _, slot := range i.Slots {
				list := []string{}
				for _, at := range allowed(src, slot) {
					list = append(list, plain(src.Options[at].Body))
				}
				q.Lists = append(q.Lists, names(list, "Pilihan"))
			}
		}
		w.gaps(&q, blocks, i.Slots)
		blocks = nil
	case soal.TypePlace:
		w.place(&q, src, &without)
	case soal.TypeHotspot:
		q.Limit = 1
		if s := src.Spatial; s != nil && (s.CoverAll || s.Layered) {
			q.Limit = s.MarkerCount()
			if !s.Layered {
				q.Min = q.Limit
			}
		}
	case soal.TypeTable:
		t := tableOf(src)
		columns := make([]string, len(t.columns))
		for n, c := range t.columns {
			columns[n] = strings.TrimSpace(c.Text)
		}
		for n, label := range names(columns, "Kolom") {
			q.Options = append(q.Options, soal.Item{HTML: escaped(columns[n]), Label: label})
		}
		rows := make([]string, len(t.rows))
		for n, r := range t.rows {
			rows[n] = plain(r.Body)
		}
		for n, label := range names(rows, "Pernyataan") {
			item := soal.Item{Label: label}
			item.HTML, item.Media = w.text(t.rows[n].Body.Blocks)
			q.Targets = append(q.Targets, item)
		}
	case soal.TypeEssay:
		if src.Essay != nil {
			q.MinWords, q.MaxWords = src.Essay.MinWords, src.Essay.MaxWords
		}
	}
	if blocks != nil {
		text, media := w.text(blocks, without...)
		q.HTML, q.Media = text, append(q.Media, media...)
	}
	if q.Type == soal.TypeEssay {
		return q // read and graded by the teacher, here
	}
	q.Foreign = func(a soal.Answer) ([]byte, error) { return toCrafter(src, a) }
	q.Back = func(raw []byte) (soal.Answer, bool) { return fromCrafter(src, raw) }
	return q
}

// table is a statement table or an attitude scale, which are answered alike.
type table struct {
	rows    []presentation.Statement
	columns []quiz.Column
}

func tableOf(q *quiz.Question) (t table) {
	v := presentation.Public(q) // knows which end of a scale comes first
	t.rows, t.columns = v.Statements, v.Columns
	for _, r := range v.Rows {
		t.rows = append(t.rows, presentation.Statement{ID: r.ID, Body: quiz.Content{Blocks: []quiz.Node{quiz.Paragraph(r.Text)}}})
	}
	for _, l := range v.Labels {
		t.columns = append(t.columns, quiz.Column(l))
	}
	return t
}

func escaped(s string) string {
	t := &textWriter{}
	t.words(quiz.Node{Text: strings.TrimSpace(s)})
	return t.String()
}

func slotNames(slots []quiz.Slot) []string {
	texts := make([]string, len(slots))
	for i, s := range slots {
		texts[i] = strings.Join(strings.Fields(s.Label), " ")
	}
	return names(texts, "Baris")
}

// gaps puts the prompt of a question with gaps in q.Text. What comes before the first gap
// stays the question. A slot that has no place in the text gets a line of its own.
func (w *writer) gaps(q *soal.Question, blocks []quiz.Node, slots []quiz.Slot) {
	first := slices.IndexFunc(blocks, holdsGap)
	if first < 0 {
		first = len(blocks)
	}
	q.HTML, q.Media = w.text(blocks[:first])
	placed := map[string]bool{}
	index := func(id string) int {
		placed[id] = true
		return slices.IndexFunc(slots, func(s quiz.Slot) bool { return s.ID == id })
	}
	rows, media := w.gapped(blocks[first:], index)
	q.Text, q.Media = rows, append(q.Media, media...)
	for i, s := range slots {
		if !placed[s.ID] {
			at := i
			q.Text = append(q.Text, []soal.Part{{HTML: escaped(s.Label) + ": "}, {Gap: &at}})
		}
	}
}

// board is the picture that is marked or filled, and the node in the prompt that shows it.
func (w *writer) board(src *quiz.Question) (soal.Media, string, bool) {
	s := src.Spatial
	var found *quiz.Use
	id := ""
	quiz.Walk(src.Prompt, func(n quiz.Node) {
		if n.Image != nil && found == nil && (s == nil || s.UseID == "" || n.ID == s.UseID) {
			found, id = n.Image, n.ID
		}
	})
	switch {
	case found == nil && (s == nil || s.AssetID == ""), src.Type == "dragDrop" && s == nil:
		return soal.Media{}, "", false
	case found == nil || s != nil && s.UseID == "" && s.AssetID != "":
		found, id = &quiz.Use{AssetID: s.AssetID}, ""
	}
	m := w.image(found)
	if s == nil {
		return m, id, true
	}
	if t := strings.TrimSpace(s.Description); t != "" {
		m.Alt = t
	}
	if s.Crop[0] != 0 || s.Crop[1] != 0 || s.Crop[2] != 10000 || s.Crop[3] != 10000 {
		m.Crop = &[4]float64{share(s.Crop[0]), share(s.Crop[1]), share(s.Crop[2]), share(s.Crop[3])}
	}
	m.Turn = s.Rotation
	return m, id, true
}

func share(n int) float64 { return float64(n) / 10000 }

// place: what Crafter calls slots are the things that are dragged; its options are the places.
func (w *writer) place(q *soal.Question, src *quiz.Question, without *[]string) {
	q.Every = true
	i := src.Interaction
	pictures := map[string]quiz.Node{} // slot -> the picture on the slide that stands for it
	if s := src.Spatial; s != nil && s.Drag != nil {
		for _, b := range s.Drag.Bindings {
			quiz.Walk(src.Prompt, func(n quiz.Node) {
				if b.Slot != "" && n.ID == b.Ref && n.Image != nil {
					pictures[b.Slot] = n
				}
			})
		}
	}
	for n, label := range slotNames(i.Slots) {
		item := soal.Item{HTML: escaped(i.Slots[n].Label), Label: label}
		if p, ok := pictures[i.Slots[n].ID]; ok {
			item.Media = []soal.Media{w.image(p.Image)}
			*without = append(*without, p.ID)
		}
		q.Options = append(q.Options, item)
	}
	texts := make([]string, len(src.Options))
	for n, o := range src.Options {
		texts[n] = plain(o.Body)
	}
	for n, label := range names(texts, "Tempat") {
		item := soal.Item{Label: label, Limit: quiz.TargetCapacity(src, src.Options[n].ID)}
		item.HTML, item.Media = w.text(src.Options[n].Body.Blocks)
		if s := src.Spatial; s != nil && len(q.Media) > 0 {
			for _, z := range s.Zones {
				if z.Target == src.Options[n].ID {
					box := bounds(s, z)
					item.Area = &box
				}
			}
		}
		q.Targets = append(q.Targets, item)
	}
}

// ---- Pictures that are cut or turned ----

// shown translates a point of the whole picture into fractions of what a student sees. It is
// the reverse of source, which follows Crafter's frontend/src/slide/spatial.mjs.
func shown(s *quiz.Spatial, x, y float64) [2]float64 {
	fx, fy := x/10000, y/10000
	if s == nil {
		return [2]float64{fx, fy}
	}
	fx, fy = (x-float64(s.Crop[0]))/float64(s.Crop[2]), (y-float64(s.Crop[1]))/float64(s.Crop[3])
	switch s.Rotation {
	case 90:
		return [2]float64{1 - fy, fx}
	case 180:
		return [2]float64{1 - fx, 1 - fy}
	case 270:
		return [2]float64{fy, 1 - fx}
	}
	return [2]float64{fx, fy}
}

// source translates a point a student marked into the whole numbers Crafter judges.
func source(s *quiz.Spatial, p [2]float64) []int {
	if s == nil {
		s = &quiz.Spatial{Crop: []int{0, 0, 10000, 10000}}
	}
	u, v := p[0], p[1]
	switch s.Rotation {
	case 90:
		u, v = v, 1-u
	case 180:
		u, v = 1-u, 1-v
	case 270:
		u, v = 1-v, u
	}
	at := func(from, size int, f float64) int {
		return from + int(math.Round(float64(size)*min(1, max(0, f))))
	}
	return []int{at(s.Crop[0], s.Crop[2], u), at(s.Crop[1], s.Crop[3], v)}
}

// bounds is the box around a zone, in fractions of what a student sees.
func bounds(s *quiz.Spatial, z quiz.Zone) [4]float64 {
	lo, hi := [2]float64{1, 1}, [2]float64{}
	for i := 0; i+1 < len(z.Points); i += 2 {
		p := shown(s, float64(z.Points[i]), float64(z.Points[i+1]))
		for k := range p {
			lo[k], hi[k] = min(lo[k], max(0, p[k])), max(hi[k], min(1, p[k]))
		}
	}
	return [4]float64{fraction(lo[0]), fraction(lo[1]), fraction(hi[0] - lo[0]), fraction(hi[1] - lo[1])}
}

func fraction(f float64) float64 { return math.Round(f*1e5) / 1e5 }

// ---- Slides ----

// flatten lists the content of a question in reading order. Texts and formulas that stand on
// the slide by themselves come along; where things stood and plain shapes do not.
func flatten(q *quiz.Question) []quiz.Node {
	s := q.Slide
	if s == nil || !slices.ContainsFunc(s.Frames, func(f quiz.Frame) bool { return f.Math != nil || strings.TrimSpace(f.Text) != "" || caption(f) != "" }) {
		return q.Prompt.Blocks
	}
	frames := map[string]quiz.Frame{}
	for _, f := range s.Frames {
		frames[f.Ref] = f
	}
	line := func(kids ...quiz.Node) quiz.Node { return quiz.Node{Kind: "paragraph", Children: kids} }
	out := []quiz.Node{}
	for _, id := range s.Read {
		f := frames[id]
		if c := caption(f); c != "" {
			out = append(out, line(quiz.Node{Kind: "text", Text: c}))
		}
		switch {
		case f.Math != nil:
			out = append(out, line(quiz.Node{Kind: "formula", Math: f.Math}))
		case f.Kind == "textbox":
			for _, t := range strings.Split(f.Text, "\n") {
				if strings.TrimSpace(t) == "" {
					continue
				}
				n := quiz.Node{Kind: "text", Text: t}
				if f.Bold {
					n.Marks = []string{"strong"}
				}
				out = append(out, line(n))
			}
		case id == q.Prompt.ID:
			out = append(out, q.Prompt.Blocks...)
		}
	}
	return out
}

func caption(f quiz.Frame) string {
	if f.Style == nil {
		return ""
	}
	return strings.TrimSpace(f.Style.Caption)
}

// drawn reports shapes on a slide that the application's own screen leaves out.
func drawn(q *quiz.Question) bool {
	return q.Slide != nil && slices.ContainsFunc(q.Slide.Frames, func(f quiz.Frame) bool {
		return slices.Contains([]string{"box", "oval", "rect", "ellipse", "line", "arrow"}, f.Kind)
	})
}
