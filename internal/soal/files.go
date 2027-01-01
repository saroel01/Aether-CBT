package soal

import (
	"regexp"
	"strconv"
)

// inlineFile finds pictures inside text: <img data-file="3">.
var inlineFile = regexp.MustCompile(`data-file="(\d+)"`)

// Files lists the files a question shows, pictures inside its texts included.
func (q *Question) Files() []int {
	var out []int
	media := func(list []Media) {
		for _, m := range list {
			out = append(out, m.File)
		}
	}
	text := func(html string) {
		for _, m := range inlineFile.FindAllStringSubmatch(html, -1) {
			n, _ := strconv.Atoi(m[1])
			out = append(out, n)
		}
	}
	text(q.HTML)
	media(q.Media)
	for _, list := range [][]Item{q.Options, q.Targets} {
		for _, item := range list {
			text(item.HTML)
			media(item.Media)
		}
	}
	q.parts(func(part Part) { text(part.HTML) })
	return out
}

func (p *Passage) files() []int { return (&Question{HTML: p.HTML, Media: p.Media}).Files() }

// HasImage reports whether the question shows a picture, also inside its options.
func (q *Question) HasImage() bool {
	media := append([]Media{}, q.Media...)
	for _, list := range [][]Item{q.Options, q.Targets} {
		for _, item := range list {
			media = append(media, item.Media...)
		}
	}
	for _, m := range media {
		if m.Kind == "image" {
			return true
		}
	}
	return len(q.Files()) > len(media) // pictures inside the text
}
