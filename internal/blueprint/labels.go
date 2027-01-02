package blueprint

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Labels are what a teacher says about a question. None of them is ever worked out from
// another or changed by results.
type Labels struct {
	Material   string `json:"material"`
	TP         string `json:"tp"`
	Indicator  string `json:"indicator"`
	Level      string `json:"level,omitempty"`      // L1 to L3, or the finer C1 to C6
	Difficulty string `json:"difficulty,omitempty"` // easy, medium or hard
	Solo       string `json:"solo,omitempty"`       // U, M, R or E
}

// Record is what is stored for one question.
type Record struct {
	Labels
	Decision *Decision `json:"decision,omitempty"`
}

// Decision is the answer of a teacher to a suggestion made from results.
type Decision struct {
	Kept     bool    `json:"kept,omitempty"` // the label stayed
	From     string  `json:"from,omitempty"` // the label at that moment
	To       string  `json:"to"`             // the class the results pointed to
	Students int     `json:"students"`
	Share    float64 `json:"share"`
	By       string  `json:"by"`
	At       string  `json:"at"`
}

// The longest texts, the same as in Aether Quiz Crafter.
const (
	MaxMaterial = 200
	MaxText     = 2000
)

// Option is a label that is chosen from a list. Only the code is stored.
type Option struct{ Code, Label string }

var Difficulties = []Option{{"easy", "Mudah"}, {"medium", "Sedang"}, {"hard", "Sukar"}}
var Solos = []Option{{"U", "Unistruktural"}, {"M", "Multistruktural"}, {"R", "Relasional"}, {"E", "Abstrak diperluas"}}

func choose(options []Option, text string) (string, bool) {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return "", true
	}
	i := slices.IndexFunc(options, func(o Option) bool { return strings.EqualFold(text, o.Code) || strings.EqualFold(text, o.Label) })
	if i < 0 {
		return "", false
	}
	return options[i].Code, true
}

// Difficulty returns the stored code for a difficulty as chosen in the template or the app.
func Difficulty(text string) (string, bool) { return choose(Difficulties, text) }

// DifficultyLabel names a stored difficulty.
func DifficultyLabel(code string) string {
	for _, o := range Difficulties {
		if o.Code == code {
			return o.Label
		}
	}
	return ""
}

// Clean trims the texts and turns names into codes. It reports false for labels that cannot
// be stored.
func (l *Labels) Clean() bool {
	level, ok := Level(l.Level)
	difficulty, known := Difficulty(l.Difficulty)
	solo, named := choose(Solos, l.Solo)
	if !ok || !known || !named {
		return false
	}
	l.Level, l.Difficulty, l.Solo = level, difficulty, solo
	for _, v := range []struct {
		text *string
		max  int
	}{{&l.Material, MaxMaterial}, {&l.TP, MaxText}, {&l.Indicator, MaxText}} {
		*v.text = strings.TrimSpace(*v.text)
		if utf8.RuneCountInString(*v.text) > v.max || strings.IndexFunc(*v.text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' }) != -1 {
			return false
		}
	}
	return true
}

// Fill takes from other what is blank here.
func (l *Labels) Fill(other Labels) {
	for _, v := range []struct {
		own   *string
		other string
	}{{&l.Material, other.Material}, {&l.TP, other.TP}, {&l.Indicator, other.Indicator}, {&l.Level, other.Level}, {&l.Difficulty, other.Difficulty}, {&l.Solo, other.Solo}} {
		if *v.own == "" {
			*v.own = v.other
		}
	}
}

// Revision ties labels to one reading of one package.
func Revision(tenant, pkg int64, uuid, checksum, keyHash string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("v1:%d:%d:%q:%q:%s", tenant, pkg, uuid, checksum, keyHash)))
	return hex.EncodeToString(sum[:])
}
