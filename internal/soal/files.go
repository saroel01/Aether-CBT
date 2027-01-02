package soal

import (
	"bytes"
	"crypto/sha256"
	"regexp"
	"slices"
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

func (d *Document) explains(id string, file int) bool {
	p, ok := d.Explanations[id]
	return ok && slices.Contains(p.files(), file)
}

// ReviewShows is Shows for somebody who may also see the key of this paper.
func (p *Paper) ReviewShows(d *Document, file int) bool {
	return p.Shows(d, file) || file >= 0 && file < len(d.Files) && slices.ContainsFunc(p.Items, func(item PaperItem) bool {
		return item.Question >= 0 && item.Question < len(d.Questions) && d.explains(d.Questions[item.Question].ID, file)
	})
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

// MixFiles numbers the files anew, in an order that says nothing about the quiz. Files are
// numbered as they are found, so the numbers of pictures to put in order would give the order.
func (d *Document) MixFiles() {
	order := make([]int, len(d.Files))
	sums := make([][sha256.Size]byte, len(d.Files))
	for i, name := range d.Files {
		order[i], sums[i] = i, sha256.Sum256([]byte(name))
	}
	slices.SortFunc(order, func(a, b int) int { return bytes.Compare(sums[a][:], sums[b][:]) })
	files, now := make([]string, len(order)), make([]int, len(order))
	for at, old := range order {
		files[at], now[old] = d.Files[old], at
	}
	d.Files = files
	for i, old := range d.ScreenFiles {
		d.ScreenFiles[i] = now[old]
	}

	media := func(list []Media) []Media {
		list = slices.Clone(list)
		for i := range list {
			list[i].File = now[list[i].File]
		}
		return list
	}
	text := func(html string) string {
		return inlineFile.ReplaceAllStringFunc(html, func(m string) string {
			n, _ := strconv.Atoi(inlineFile.FindStringSubmatch(m)[1])
			if n >= len(now) {
				return m
			}
			return `data-file="` + strconv.Itoa(now[n]) + `"`
		})
	}
	items := func(list []Item) {
		for i := range list {
			list[i].HTML, list[i].Media = text(list[i].HTML), media(list[i].Media)
		}
	}
	var parts func([]Part)
	parts = func(list []Part) {
		for i := range list {
			list[i].HTML = text(list[i].HTML)
			for _, row := range list[i].Table {
				for _, cell := range row {
					parts(cell.Parts)
				}
			}
		}
	}
	for i := range d.Questions {
		q := &d.Questions[i]
		q.HTML, q.Media = text(q.HTML), media(q.Media)
		for n, old := range q.ScreenFiles {
			q.ScreenFiles[n] = now[old]
		}
		items(q.Options)
		items(q.Targets)
		for _, paragraph := range q.Text {
			parts(paragraph)
		}
	}
	for i := range d.Passages {
		p := &d.Passages[i]
		p.HTML, p.Media = text(p.HTML), media(p.Media)
	}
	for id, p := range d.Explanations {
		p.HTML, p.Media = text(p.HTML), media(p.Media)
		d.Explanations[id] = p
	}
}
