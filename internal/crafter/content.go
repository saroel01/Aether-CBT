package crafter

import (
	"fmt"
	"html"
	"slices"
	"strings"

	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
	"github.com/saroel01/aether-cbt/internal/soal"
)

// writer turns Crafter's texts into the few tags the application shows.
type writer struct {
	doc    *soal.Document
	assets map[string]quiz.Asset
	files  map[string]int // asset -> position in doc.Files
}

// file returns the position of an asset among the files of the document.
func (w *writer) file(asset string) int {
	at, ok := w.files[asset]
	if !ok {
		at = len(w.doc.Files)
		w.files[asset] = at
		w.doc.Files = append(w.doc.Files, mediaPath(w.assets[asset]))
	}
	return at
}

func (w *writer) image(u *quiz.Use) soal.Media {
	a := w.assets[u.AssetID]
	m := soal.Media{Kind: "image", File: w.file(u.AssetID), Width: a.Width, Height: a.Height}
	if !u.Decorative {
		m.Alt = strings.TrimSpace(u.Alt)
	}
	return m
}

func (w *writer) recording(u *quiz.MediaUse) soal.Media {
	m := soal.Media{Kind: "audio", File: w.file(u.AssetID), Title: strings.TrimSpace(u.Title), Plays: u.Plays, Fixed: !u.Seek, Transcript: strings.TrimSpace(u.Transcript)}
	if strings.HasPrefix(w.assets[u.AssetID].MediaType, "video/") {
		m.Kind = "video"
	}
	if e := u.Edit; e != nil {
		m.Start, m.End, m.Volume = seconds(e.Start), seconds(e.End), e.Volume
	}
	for _, c := range u.EffectiveCues() {
		m.Cues = append(m.Cues, soal.Cue{Start: seconds(c.Start), End: seconds(c.End), Text: c.Text})
	}
	return m
}

func seconds(ms int) float64 { return float64(ms) / 1000 }

// text is one rich text. Recordings stand below it. So does a picture that is alone at its end
// or its start, where the screen can show it large; others keep their place in the text.
// without names pictures that are shown elsewhere.
func (w *writer) text(blocks []quiz.Node, without ...string) (string, []soal.Media) {
	blocks = slices.DeleteFunc(slices.Clone(blocks), func(n quiz.Node) bool { return n.Image != nil && slices.Contains(without, n.ID) })
	pictures := []int{}
	for i, n := range blocks {
		if n.Image != nil {
			pictures = append(pictures, i)
		}
	}
	var media []soal.Media
	if len(pictures) == 1 && (pictures[0] == 0 || pictures[0] == len(blocks)-1) {
		media = append(media, w.image(blocks[pictures[0]].Image))
		blocks = slices.Delete(blocks, pictures[0], pictures[0]+1)
	}
	t := &textWriter{writer: w, without: without}
	for _, n := range blocks {
		if n.Media != nil {
			media = append(media, w.recording(n.Media))
			continue
		}
		t.node(n)
	}
	return unwrap(t.String()), media
}

// unwrap takes the paragraph off a text that is nothing else.
func unwrap(s string) string {
	s = strings.TrimSpace(s)
	if strings.Count(s, "<p") == 1 && strings.HasPrefix(s, "<p>") && strings.HasSuffix(s, "</p>") {
		s = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(s, "<p>"), "</p>"))
	}
	return s
}

type textWriter struct {
	strings.Builder
	*writer
	without []string
}

func (t *textWriter) node(n quiz.Node) {
	dir := ""
	if n.Dir != "" {
		dir = ` dir="` + n.Dir + `"`
	}
	inside := func(tag, attrs string) {
		t.WriteString("<" + tag + dir + attrs + ">")
		for _, c := range n.Children {
			t.node(c)
		}
		t.WriteString("</" + tag + ">")
	}
	switch n.Kind {
	case "paragraph":
		if len(n.Children) > 0 && !(quiz.Content{Blocks: []quiz.Node{n}}).Visible() {
			return // an empty line between texts
		}
		inside("p", "")
	case "text":
		t.words(n)
	case "bulletList":
		inside("ul", "")
	case "orderedList":
		attrs := ""
		if n.Marker != "" && n.Marker != "1" {
			attrs = ` type="` + n.Marker + `"`
		}
		inside("ol", attrs)
	case "listItem":
		inside("li", "")
	case "table":
		t.WriteString("<table" + dir + ">")
		t.WriteString(columns(n.Widths))
		for _, c := range n.Children {
			t.node(c)
		}
		t.WriteString("</table>")
	case "row":
		inside("tr", "")
	case "cell":
		tag, attrs := "td", ""
		if n.Header {
			tag, attrs = "th", ` scope="col"`
		}
		if n.Span > 1 {
			attrs += fmt.Sprintf(` colspan="%d"`, n.Span)
		}
		if n.Down > 1 {
			attrs += fmt.Sprintf(` rowspan="%d"`, n.Down)
		}
		inside(tag, attrs)
	case "formula":
		t.WriteString(mathML(n.Math))
	case "image":
		if slices.Contains(t.without, n.ID) {
			return
		}
		m := t.image(n.Image)
		class := "sebaris"
		if n.Image.Mode == "block" {
			class = map[string]string{"left": "blok kiri", "right": "blok kanan"}[n.Image.Align]
			if class == "" {
				class = "blok"
			}
		}
		fmt.Fprintf(t, `<img data-file="%d" alt="%s" class="%s" width="%d" height="%d" style="width:%d%%;--r:%.4g">`,
			m.File, html.EscapeString(m.Alt), class, m.Width, m.Height, n.Image.Width, float64(max(1, m.Width))/float64(max(1, m.Height)))
	}
}

func columns(widths []int) string {
	total := 0
	for _, n := range widths {
		total += n
	}
	if total == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("<colgroup>")
	for _, n := range widths {
		fmt.Fprintf(&b, `<col style="width:%.2f%%">`, float64(n)*100/float64(total))
	}
	b.WriteString("</colgroup>")
	return b.String()
}

var marks = map[string]string{"strong": "b", "em": "i", "sub": "sub", "sup": "sup"}

func (t *textWriter) words(n quiz.Node) {
	s := strings.ReplaceAll(html.EscapeString(n.Text), "\n", "<br>")
	for _, m := range n.Marks {
		s = "<" + marks[m] + ">" + s + "</" + marks[m] + ">"
	}
	t.WriteString(s)
}

// gapped writes a prompt with gaps: one entry per paragraph. gap tells which gap a slot is.
func (w *writer) gapped(blocks []quiz.Node, gap func(slot string) int) (rows [][]soal.Part, media []soal.Media) {
	for _, n := range blocks {
		switch {
		case n.Media != nil:
			media = append(media, w.recording(n.Media))
		case n.Kind == "paragraph":
			if parts := w.parts(n.Children, gap); len(parts) > 0 {
				rows = append(rows, parts)
			}
		case !holdsGap(n):
			t := &textWriter{writer: w}
			t.node(n)
			rows = append(rows, []soal.Part{{HTML: t.String()}})
		case n.Kind == "table":
			table := [][]soal.Cell{}
			for _, r := range n.Children {
				row := []soal.Cell{}
				for _, c := range r.Children {
					cell := soal.Cell{Parts: w.parts(c.Children, gap), Header: c.Header}
					if c.Span > 1 {
						cell.Span = c.Span
					}
					if c.Down > 1 {
						cell.Down = c.Down
					}
					row = append(row, cell)
				}
				table = append(table, row)
			}
			rows = append(rows, []soal.Part{{Table: table}})
		default: // a list; every item becomes a line with its mark
			for i, item := range n.Children {
				mark := "• "
				if n.Kind == "orderedList" {
					mark = listMark(n.Marker, i) + ". "
				}
				rows = append(rows, append([]soal.Part{{HTML: html.EscapeString(mark)}}, w.parts(item.Children, gap)...))
			}
		}
	}
	return rows, media
}

func holdsGap(n quiz.Node) bool {
	return n.Kind == "gap" || slices.ContainsFunc(n.Children, holdsGap)
}

func (w *writer) parts(children []quiz.Node, gap func(slot string) int) (out []soal.Part) {
	t := &textWriter{writer: w}
	flush := func() {
		if strings.TrimSpace(t.String()) != "" || t.Len() > 0 && len(out) > 0 {
			out = append(out, soal.Part{HTML: t.String()})
		}
		t.Reset()
	}
	for _, c := range children {
		if c.Kind != "gap" {
			t.node(c)
			continue
		}
		flush()
		at := gap(c.SlotID)
		out = append(out, soal.Part{Gap: &at})
	}
	flush()
	return out
}

func listMark(marker string, i int) string {
	n := i + 1
	switch marker {
	case "a", "A":
		if n <= 26 {
			return string(rune(int(marker[0]) + i))
		}
	case "i", "I":
		s := ""
		for _, r := range []struct {
			n int
			s string
		}{{100, "c"}, {90, "xc"}, {50, "l"}, {40, "xl"}, {10, "x"}, {9, "ix"}, {5, "v"}, {4, "iv"}, {1, "i"}} {
			for n >= r.n {
				s, n = s+r.s, n-r.n
			}
		}
		if marker == "I" {
			s = strings.ToUpper(s)
		}
		return s
	}
	return fmt.Sprint(n)
}

// ---- Plain words, for lists, results and the answer key ----

var (
	raised  = strings.NewReplacer("0", "⁰", "1", "¹", "2", "²", "3", "³", "4", "⁴", "5", "⁵", "6", "⁶", "7", "⁷", "8", "⁸", "9", "⁹", "+", "⁺", "-", "⁻", "−", "⁻", "n", "ⁿ")
	lowered = strings.NewReplacer("0", "₀", "1", "₁", "2", "₂", "3", "₃", "4", "₄", "5", "₅", "6", "₆", "7", "₇", "8", "₈", "9", "₉", "+", "₊", "-", "₋", "−", "₋")
)

// plain is a text on one line. A picture is named by its description.
func plain(c quiz.Content) string {
	var b strings.Builder
	var visit func(quiz.Node)
	visit = func(n quiz.Node) {
		switch n.Kind {
		case "text":
			switch {
			case slices.Contains(n.Marks, "sup"):
				b.WriteString(index(raised, "^", n.Text))
			case slices.Contains(n.Marks, "sub"):
				b.WriteString(index(lowered, "_", n.Text))
			default:
				b.WriteString(n.Text)
			}
		case "formula":
			_, said := "", n.Math.Written()
			if said == "" {
				_, said = drawCells(n.Math, "")
			}
			b.WriteString(said)
		case "gap":
			b.WriteString(" ______ ")
		case "image":
			if alt := strings.TrimSpace(n.Image.Alt); alt != "" && !n.Image.Decorative {
				b.WriteString(" [" + alt + "] ")
			}
		case "media":
			if title := strings.TrimSpace(n.Media.Title); title != "" {
				b.WriteString(" [" + title + "] ")
			}
		}
		for _, k := range n.Children {
			visit(k)
		}
		if n.Kind != "text" && len(n.Children) > 0 {
			b.WriteString(" ")
		}
	}
	for _, n := range c.Blocks {
		visit(n)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func index(signs *strings.Replacer, mark, s string) string {
	if t := signs.Replace(s); !strings.ContainsFunc(t, func(r rune) bool { return r < 128 && r != ' ' }) {
		return t
	}
	return mark + "(" + s + ")"
}

// names gives every option a name of its own. What has no words, or the same words as another,
// is named by its letter as well.
func names(texts []string, word string) []string {
	out := make([]string, len(texts))
	seen := map[string]bool{}
	for i, t := range texts {
		own := word + " " + string(rune('A'+i%26))
		if i >= 26 {
			own = fmt.Sprintf("%s %d", word, i+1)
		}
		out[i] = t
		switch k := strings.ToLower(t); {
		case k == "":
			out[i] = own
		case seen[k]:
			out[i] = t + " (" + strings.ToLower(word) + strings.TrimPrefix(own, word) + ")"
		}
		seen[strings.ToLower(out[i])] = true
	}
	return out
}
