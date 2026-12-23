package soal

import (
	"fmt"
	"math"
	"strings"
)

// Words is the answer as one line for lists and downloads.
func (d *DetailQuestion) Words() string {
	switch {
	case len(d.Choices) > 0:
		return strings.Join(d.Choices, "; ")
	case len(d.Pairs) > 0:
		out := make([]string, len(d.Pairs))
		for i, p := range d.Pairs {
			out[i] = p[0] + " - " + p[1]
		}
		return strings.Join(out, "; ")
	case len(d.Order) > 0:
		out := make([]string, len(d.Order))
		for i, o := range d.Order {
			out[i] = fmt.Sprintf("%d. %s", i+1, o)
		}
		return strings.Join(out, "; ")
	case len(d.Blanks) > 0:
		out := make([]string, len(d.Blanks))
		for i, b := range d.Blanks {
			if out[i] = b; b == "" {
				out[i] = "______"
			}
		}
		return strings.Join(out, "; ")
	case len(d.Points) > 0:
		out := make([]string, len(d.Points))
		for i, p := range d.Points {
			out[i] = fmt.Sprintf("Titik %d: %.0f%% dari kiri, %.0f%% dari atas", i+1, math.Round(p[0]*100), math.Round(p[1]*100))
		}
		return strings.Join(out, "; ")
	}
	return d.Answer
}
