package ispring

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/saroel01/aether-cbt/internal/soal"
)

// textReader rewrites iSpring rich text into the few tags the application shows. Fonts,
// sizes and layout are dropped; emphasis, lists, sub- and superscript and colours that mark
// a word stay.
type textReader struct {
	file func(ref string) (soal.Media, bool) // resolves a picture inside the text
	gap  func(id string) (int, bool)         // resolves a gap; nil outside texts with gaps
	// unknown is set when the text holds something that cannot be shown, such as a formula.
	unknown bool

	baseColor string
	out       strings.Builder   // text of the current paragraph or of the whole
	open      []string          // inline tags open now, as written
	parts     []soal.Part       // current paragraph (gaps)
	rows      [][]soal.Part     // finished paragraphs (gaps)
	refs      map[string]string // element ID -> picture, for objects placed in the text
}

var blockTags = map[atom.Atom]string{atom.P: "p", atom.Div: "p", atom.H1: "p", atom.H2: "p", atom.H3: "p", atom.H4: "p",
	atom.Ul: "ul", atom.Ol: "ol", atom.Li: "li", atom.Table: "table", atom.Tr: "tr", atom.Td: "td", atom.Th: "th", atom.Tbody: "tbody", atom.Thead: "thead"}

var emptyParagraph = regexp.MustCompile(`<p>(?:\s|<br>|&nbsp;)*</p>`)

// convert returns the text as HTML. With gap set, the paragraphs are in rows instead.
func (r *textReader) convert(node map[string]any) string {
	source := jStr(node, "h")
	if source == "" {
		for _, p := range jArr(node, "d") {
			if s, ok := p.(string); ok && clean(s) != "" {
				source += "<p>" + html.EscapeString(clean(s)) + "</p>"
			} else if gm, ok := p.(map[string]any); ok {
				source += `<span id="` + html.EscapeString(jStr(gm, "id")) + `"></span>`
			}
		}
	}
	if c, ok := jObj(jObj(node, "t"), "tf")["c"].(float64); ok {
		r.baseColor = fmt.Sprintf("#%06x", int(c))
	}
	r.refs = map[string]string{}
	for _, raw := range jArr(node, "r") {
		rm, _ := raw.(map[string]any)
		found := map[string]bool{}
		collectRefs(rm, found)
		if refs := sortedKeys(found); len(refs) == 1 {
			r.refs[jStr(rm, "id")] = refs[0]
		}
	}
	body := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(source), body)
	if err != nil {
		r.unknown = true
		return ""
	}
	for _, n := range nodes {
		r.walk(n)
	}
	if r.gap != nil {
		r.endParagraph()
		return ""
	}
	out := strings.TrimSpace(emptyParagraph.ReplaceAllString(r.out.String(), ""))
	// A single plain paragraph needs no wrapper.
	if strings.Count(out, "<p>") == 1 && strings.HasPrefix(out, "<p>") && strings.HasSuffix(out, "</p>") {
		out = strings.TrimSuffix(strings.TrimPrefix(out, "<p>"), "</p>")
	}
	return strings.TrimSpace(out)
}

func (r *textReader) walk(n *html.Node) {
	switch n.Type {
	case html.TextNode:
		text := strings.NewReplacer("\u200b", "", "\ufeff", "", "\u00a0", " ").Replace(n.Data)
		r.out.WriteString(html.EscapeString(text))
		return
	case html.ElementNode:
	default:
		return
	}
	attr := func(name string) string {
		for _, a := range n.Attr {
			if a.Key == name {
				return a.Val
			}
		}
		return ""
	}
	switch n.DataAtom {
	case atom.Script, atom.Style, atom.Head, atom.Title:
		return
	case atom.Br:
		r.out.WriteString("<br>")
		return
	case atom.Img:
		if m, ok := r.file(attr("src")); ok && m.Kind == "image" {
			r.picture(m)
		} else {
			r.unknown = true
		}
		return
	case atom.Svg, atom.Math, atom.Object, atom.Iframe, atom.Canvas, atom.Audio, atom.Video:
		r.unknown = true
		return
	}
	if id := attr("id"); id != "" {
		if r.gap != nil {
			if at, ok := r.gap(id); ok {
				r.flush()
				r.parts = append(r.parts, soal.Part{Gap: &at})
				return
			}
		}
		if ref := r.refs[id]; ref != "" {
			if m, ok := r.file(ref); ok && m.Kind == "image" {
				r.picture(m)
				return
			}
		}
		if strings.HasPrefix(id, "qm") {
			r.unknown = true
			return
		}
	}
	if tag, ok := blockTags[n.DataAtom]; ok {
		if r.gap != nil {
			r.endParagraph()
			r.children(n)
			r.endParagraph()
			return
		}
		r.out.WriteString("<" + tag + ">")
		r.children(n)
		r.out.WriteString("</" + tag + ">")
		return
	}
	tags := r.inline(n.DataAtom, attr("style"))
	for _, t := range tags {
		r.out.WriteString(t)
		r.open = append(r.open, t)
	}
	r.children(n)
	for i := len(tags) - 1; i >= 0; i-- {
		r.out.WriteString(closing(tags[i]))
		r.open = r.open[:len(r.open)-1]
	}
}

func (r *textReader) children(n *html.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		r.walk(c)
	}
}

func (r *textReader) picture(m soal.Media) {
	fmt.Fprintf(&r.out, `<img data-file="%d" alt="">`, m.File)
}

// flush ends the text before a gap; open emphasis continues after it.
func (r *textReader) flush() {
	for i := len(r.open) - 1; i >= 0; i-- {
		r.out.WriteString(closing(r.open[i]))
	}
	text := r.out.String()
	r.out.Reset()
	if stripTags(text) != "" || strings.Contains(text, "<img") {
		r.parts = append(r.parts, soal.Part{HTML: text})
	} else if len(r.parts) > 0 && strings.Contains(text, " ") {
		r.parts = append(r.parts, soal.Part{HTML: " "})
	}
	for _, t := range r.open {
		r.out.WriteString(t)
	}
}

func (r *textReader) endParagraph() {
	r.flush()
	if len(r.parts) > 0 {
		r.rows = append(r.rows, r.parts)
	}
	r.parts = nil
}

var tagPattern = regexp.MustCompile(`<[^>]*>`)

func stripTags(s string) string {
	return clean(html.UnescapeString(tagPattern.ReplaceAllString(s, " ")))
}

func closing(tag string) string {
	name, _, _ := strings.Cut(strings.Trim(tag, "<>"), " ")
	return "</" + name + ">"
}

func (r *textReader) inline(tag atom.Atom, style string) []string {
	var out []string
	add := func(t string) {
		for _, have := range append(append([]string{}, r.open...), out...) {
			if have == t {
				return
			}
		}
		out = append(out, t)
	}
	switch tag {
	case atom.B, atom.Strong:
		add("<b>")
	case atom.I, atom.Em:
		add("<i>")
	case atom.U:
		add("<u>")
	case atom.S, atom.Strike, atom.Del:
		add("<s>")
	case atom.Sup:
		add("<sup>")
	case atom.Sub:
		add("<sub>")
	}
	for _, rule := range strings.Split(style, ";") {
		name, value, _ := strings.Cut(rule, ":")
		value = strings.ToLower(strings.TrimSpace(value))
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "font-weight":
			if weight, _ := strconv.Atoi(value); value == "bold" || weight >= 600 {
				add("<b>")
			}
		case "font-style":
			if value == "italic" || value == "oblique" {
				add("<i>")
			}
		case "text-decoration", "text-decoration-line":
			if strings.Contains(value, "underline") {
				add("<u>")
			}
			if strings.Contains(value, "line-through") {
				add("<s>")
			}
		case "vertical-align":
			if strings.HasPrefix(value, "super") {
				add("<sup>")
			} else if strings.HasPrefix(value, "sub") {
				add("<sub>")
			}
		case "color":
			if name := r.colorName(value); name != "" {
				add(`<span class="warna-` + name + `">`)
			}
		}
	}
	return out
}

// colorName names a colour that stands out from the text ("perhatikan kata berwarna merah").
func (r *textReader) colorName(value string) string {
	if len(value) != 7 || value[0] != '#' || value == r.baseColor {
		return ""
	}
	n, err := strconv.ParseUint(value[1:], 16, 32)
	if err != nil {
		return ""
	}
	red, green, blue := float64(n>>16), float64(n>>8&255), float64(n&255)
	high, low := math.Max(red, math.Max(green, blue)), math.Min(red, math.Min(green, blue))
	if high-low < 90 {
		return ""
	}
	var hue float64
	switch high {
	case red:
		hue = math.Mod((green-blue)/(high-low)+6, 6)
	case green:
		hue = (blue-red)/(high-low) + 2
	default:
		hue = (red-green)/(high-low) + 4
	}
	switch hue *= 60; {
	case hue < 18 || hue >= 330:
		return "merah"
	case hue < 48:
		return "jingga"
	case hue < 70:
		return "kuning"
	case hue < 170:
		return "hijau"
	case hue < 255:
		return "biru"
	}
	return "ungu"
}
