package crafter

import (
	"html"
	"strings"

	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
)

// mathML draws a formula the way Crafter's student page does (frontend/src/math/tree.mjs and,
// for the five older kinds, frontend/src/editor/render.mjs).
func mathML(f *quiz.Formula) string {
	label := f.Written()
	body := ""
	if t := f.Nested(); t != nil {
		body = draw(*t)
	} else {
		body, label = drawCells(f, label)
	}
	return `<math aria-label="` + html.EscapeString(label) + `">` + body + `</math>`
}

func tag(name, attrs string, kids ...string) string {
	if attrs != "" {
		attrs = " " + attrs
	}
	return "<" + name + attrs + ">" + strings.Join(kids, "") + "</" + name + ">"
}

func named(t quiz.MathTree) bool {
	return t.K == "fn" || (t.K == "sup" || t.K == "sub" || t.K == "subsup") && t.Kids[0].K == "fn"
}

func draw(t quiz.MathTree) string {
	kid := func(i int) string { return draw(t.Kids[i]) }
	text := html.EscapeString(t.T)
	switch t.K {
	case "row":
		var b strings.Builder
		for i, k := range t.Kids {
			b.WriteString(draw(k))
			if named(k) && i+1 < len(t.Kids) && t.Kids[i+1].K != "fence" && t.Kids[i+1].T != "(" {
				b.WriteString(tag("mspace", `width="0.17em"`))
			}
		}
		return tag("mrow", "", b.String())
	case "num":
		return tag("mn", "", text)
	case "var", "fn":
		return tag("mi", "", text)
	case "op":
		if strings.Contains("()[]{}|", t.T) {
			return tag("mo", `stretchy="false"`, text)
		}
		return tag("mo", "", text)
	case "text":
		words := text
		if strings.HasPrefix(words, " ") {
			words = "\u00a0" + words[1:]
		}
		if strings.HasSuffix(words, " ") {
			words = words[:len(words)-1] + "\u00a0"
		}
		return tag("mtext", "", words)
	case "frac":
		return tag("mfrac", "", kid(0), kid(1))
	case "sqrt":
		return tag("msqrt", "", kid(0))
	case "root":
		return tag("mroot", "", kid(0), kid(1))
	case "sub":
		return tag("msub", "", kid(0), kid(1))
	case "sup":
		return tag("msup", "", kid(0), kid(1))
	case "subsup":
		return tag("msubsup", "", kid(0), kid(1), kid(2))
	case "over":
		base := kid(0)
		if k := t.Kids[0]; k.K == "op" && strings.Contains("→←↔⇌⇒⇔", k.T) {
			base = tag("mo", `stretchy="true" minsize="2em"`, html.EscapeString(k.T))
		}
		gap := tag("mspace", `width=".4em"`)
		return tag("mover", "", base, tag("mrow", "", gap, kid(1), gap))
	case "big":
		sign := tag("mo", `movablelimits="false"`, text)
		if t.T == "lim" {
			sign = tag("mi", "", "lim")
		}
		both, low, high := "munderover", "munder", "mover"
		if strings.Contains("∫∬∮", t.T) {
			both, low, high = "msubsup", "msub", "msup"
		}
		switch lo, hi := !t.Kids[0].Empty(), !t.Kids[1].Empty(); {
		case lo && hi:
			return tag(both, "", sign, kid(0), kid(1))
		case lo:
			return tag(low, "", sign, kid(0))
		case hi:
			return tag(high, "", sign, kid(1))
		}
		return sign
	case "fence":
		open, shut, _ := strings.Cut(t.T, " ")
		side := func(s, form string) string {
			if s == "" {
				return ""
			}
			return tag("mo", `stretchy="true" form="`+form+`" fence="true"`, html.EscapeString(s))
		}
		return tag("mrow", "", side(open, "prefix"), kid(0), side(shut, "postfix"))
	case "table":
		rows := make([]string, len(t.Kids))
		for i, line := range t.Kids {
			cells := make([]string, len(line.Kids))
			for j, cell := range line.Kids {
				style := ""
				if t.T != "" {
					style = `style="text-align:left"`
				}
				cells[j] = tag("mtd", style, draw(cell))
			}
			rows[i] = tag("mtr", "", cells...)
		}
		return tag("mtable", "", rows...)
	case "accent":
		if t.T == "under" {
			return tag("munder", "", kid(0), tag("mo", `stretchy="true"`, "_"))
		}
		mark, stretchy := map[string]string{"bar": "‾", "vec": "→", "hat": "^"}[t.T], "true"
		if t.T == "hat" {
			stretchy = "false"
		}
		return tag("mover", `accent="true"`, kid(0), tag("mo", `stretchy="`+stretchy+`"`, mark))
	case "bold":
		return tag("mstyle", `style="font-weight:700"`, kid(0))
	}
	return ""
}

func drawCells(f *quiz.Formula, label string) (body, said string) {
	if len(f.Cells) == 0 {
		return "", label
	}
	atom := func(s string) string { return tag("mtext", "", html.EscapeString(s)) }
	r := f.Cells[0]
	words := strings.Join(r, " ")
	switch f.Kind {
	case "fraction":
		body, words = tag("mfrac", "", atom(r[0]), atom(r[1])), r[0]+"/"+r[1]
	case "ion":
		body, words = tag("msup", "", atom(r[0]), atom(r[1])), r[0]+"^"+r[1]
	case "matrix":
		rows, lines := []string{}, []string{}
		for _, row := range f.Cells {
			cells := []string{}
			for _, c := range row {
				cells = append(cells, tag("mtd", "", atom(c)))
			}
			rows, lines = append(rows, tag("mtr", "", cells...)), append(lines, strings.Join(row, ", "))
		}
		body = tag("mo", "", "(") + tag("mtable", "", rows...) + tag("mo", "", ")")
		words = "(" + strings.Join(lines, "; ") + ")"
	case "chemical":
		words = ""
		for _, c := range f.Cells {
			symbol := tag("mi", `mathvariant="normal"`, html.EscapeString(c[0]))
			if words += c[0]; c[1] != "" && c[1] != "1" {
				symbol, words = tag("msub", "", symbol, tag("mn", "", html.EscapeString(c[1]))), words+c[1]
			}
			body += symbol
		}
	case "reaction":
		body = atom(r[0]) + tag("mo", "", html.EscapeString(r[1])) + atom(r[2])
	}
	if label == "" {
		label = words
	}
	return body, label
}
