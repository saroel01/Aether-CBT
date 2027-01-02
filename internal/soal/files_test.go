package soal

import (
	"fmt"
	"slices"
	"testing"
)

// The number of a file must not tell where in the quiz it was found.
func TestMixFiles(t *testing.T) {
	build := func() *Document {
		d := &Document{Questions: []Question{{HTML: `<img data-file="0">`}, {}}, Passages: []Passage{{Media: []Media{{File: 11}}}}}
		for i := range 12 {
			d.Files = append(d.Files, fmt.Sprintf("gambar%d.png", i))
		}
		for i := 1; i < 10; i++ {
			d.Questions[1].Options = append(d.Questions[1].Options, Item{Media: []Media{{File: i}}})
		}
		d.Questions[1].Text = [][]Part{{{Table: [][]Cell{{{Parts: []Part{{HTML: `<img data-file="10">`}}}}}}}}
		return d
	}
	before, after := build(), build()
	after.MixFiles()
	names := func(d *Document) (out []string) {
		for _, list := range [][]int{d.Questions[0].Files(), d.Questions[1].Files(), d.Passages[0].files()} {
			for _, n := range list {
				out = append(out, d.Files[n])
			}
		}
		return out
	}
	if a, b := names(before), names(after); len(a) != 12 || !slices.Equal(a, b) {
		t.Fatalf("%v became %v", a, b)
	}
	var order []int
	for _, o := range after.Questions[1].Options {
		order = append(order, o.Media[0].File)
	}
	if slices.IsSorted(order) {
		t.Fatal("the numbers still follow the quiz", order)
	}
}
