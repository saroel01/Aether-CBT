// Package soal is Aether's own question format. A document holds everything a screen needs
// to show a question set. It never holds which answer is right: that stays in the answer key.
package soal

// Question types.
const (
	TypeSingle    = "single"    // one option
	TypeTrueFalse = "trueFalse" // one of two options
	TypeMultiple  = "multiple"  // several options
	TypeText      = "text"      // a short typed answer
	TypeNumber    = "number"    // a typed number
	TypeOrder     = "order"     // put the options in order
	TypeMatch     = "match"     // one option for every target
	TypeBlanks    = "blanks"    // typed words inside a text
	TypeSelect    = "select"    // a list of its own for every gap in a text
	TypeWords     = "words"     // options placed into the gaps of a text
	TypePlace     = "place"     // options dragged into targets; a target can take several
	TypeHotspot   = "hotspot"   // points on a picture
	TypeEssay     = "essay"     // graded by the teacher
	TypeInfo      = "info"      // a page to read, without an answer
	TypeTable     = "table"     // the same few options for every statement (targets)
)

// Media is a picture, sound or video of the package. File is a position in Document.Files.
type Media struct {
	Kind   string `json:"kind"` // image, audio or video
	File   int    `json:"file"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`

	Alt   string `json:"alt,omitempty"`   // what a picture shows, in words
	Title string `json:"title,omitempty"` // name of a sound or video
	// Of the picture a student marks or fills: the part to show (x, y, width and height as
	// fractions) and a turn to the right in degrees. Areas and points refer to what is shown.
	Crop *[4]float64 `json:"crop,omitempty"`
	Turn int         `json:"turn,omitempty"`
	// Of a sound or video: how often it may be played (0 for no limit), whether the student may
	// move inside it, and the part to play in seconds.
	Plays      int     `json:"plays,omitempty"`
	Fixed      bool    `json:"fixed,omitempty"`
	Start      float64 `json:"start,omitempty"`
	End        float64 `json:"end,omitempty"`
	Volume     *int    `json:"volume,omitempty"` // percent
	Transcript string  `json:"transcript,omitempty"`
	Cues       []Cue   `json:"cues,omitempty"`
}

// Cue is one line of subtitles, in seconds from the start of the file.
type Cue struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

// Item is one option or target.
type Item struct {
	HTML  string  `json:"html,omitempty"`
	Media []Media `json:"media,omitempty"`
	// Area places a target without words on the question's picture: x, y, width and height
	// as fractions of the picture.
	Area *[4]float64 `json:"area,omitempty"`
	// Limit is the number of options a target takes, 0 for no limit.
	Limit int `json:"limit,omitempty"`
	// Label is the item's unique plain name, used by the answer key and in results.
	Label string `json:"-"`
}

// Part is a run of text, a gap (when Gap is set) or a whole table with gaps in a paragraph.
type Part struct {
	HTML  string   `json:"html,omitempty"`
	Gap   *int     `json:"gap,omitempty"`
	Table [][]Cell `json:"table,omitempty"`
}

// Cell is a cell of a table that has gaps.
type Cell struct {
	Parts  []Part `json:"parts"`
	Header bool   `json:"header,omitempty"`
	Span   int    `json:"span,omitempty"`
	Down   int    `json:"down,omitempty"`
}

// Passage is a text that several questions are about.
type Passage struct {
	Title string  `json:"title,omitempty"`
	HTML  string  `json:"html"`
	Media []Media `json:"media,omitempty"`
	// Folded: it had a page of its own before, so its questions show it closed.
	Folded bool `json:"folded,omitempty"`
}

// Question is one page of the exam.
type Question struct {
	ID      string  `json:"-"`
	Type    string  `json:"type"`
	Group   string  `json:"-"`
	HTML    string  `json:"html"`
	Plain   string  `json:"-"`
	Points  float64 `json:"points,omitempty"`
	Media   []Media `json:"media,omitempty"`
	Options []Item  `json:"options,omitempty"`
	Targets []Item  `json:"targets,omitempty"`
	// Text with gaps (blanks, select, words), one entry per paragraph.
	Text  [][]Part   `json:"text,omitempty"`
	Lists [][]string `json:"lists,omitempty"` // choices of every gap (select)
	Limit int        `json:"limit,omitempty"` // most marks or picks allowed, 0 for no limit

	Min      int  `json:"min,omitempty"`       // fewest picks that count as an answer
	Reuse    bool `json:"reuse,omitempty"`     // an option may be used more than once
	Every    bool `json:"every,omitempty"`     // every option belongs to a target
	Unit     bool `json:"unit,omitempty"`      // a number needs its unit
	MinWords int  `json:"min_words,omitempty"` // length asked for; never enforced
	MaxWords int  `json:"max_words,omitempty"`
	Passage  *int `json:"passage,omitempty"` // position in the passages sent along
	Opinion  bool `json:"opinion,omitempty"` // asked without a right answer or points

	Shuffle     bool  `json:"-"` // options may be shown in another order
	ScreenFiles []int `json:"-"` // files only the page of Document.Screen shows

	// Foreign writes an answer, in positions of the document, the way the program that made the
	// quiz judges it. Back reads it again. Both are nil for a question judged here.
	Foreign func(Answer) ([]byte, error) `json:"-"`
	Back    func([]byte) (Answer, bool)  `json:"-"`
}

// Gaps is the number of gaps in the question's text.
func (q *Question) Gaps() int {
	n := 0
	q.parts(func(part Part) {
		if part.Gap != nil {
			n++
		}
	})
	return n
}

// parts visits everything in the text with gaps, tables included.
func (q *Question) parts(visit func(Part)) {
	var walk func([]Part)
	walk = func(list []Part) {
		for _, part := range list {
			visit(part)
			for _, row := range part.Table {
				for _, cell := range row {
					walk(cell.Parts)
				}
			}
		}
	}
	for _, paragraph := range q.Text {
		walk(paragraph)
	}
}

// Group is a pool of questions. Draw is how many of them a student gets, 0 for all.
type Group struct {
	Title     string
	Draw      int
	Questions []int // positions in Document.Questions
}

// Document is a complete question set.
type Document struct {
	Title     string
	Shuffle   bool // questions appear in another order for every student
	Groups    []Group
	Questions []Question
	Files     []string // package-relative paths
	Passages  []Passage
	// Explanations say why an answer is right, by question. They give the key away.
	Explanations map[string]Passage

	// Arrange draws a paper by the rules of the program that made the quiz: the one of a
	// package when it has packages, otherwise the one that belongs to code. Nil for a
	// question set that NewPaper draws.
	Arrange func(pack int, code string) (*Paper, error)
	// Steps begins an attempt at a quiz that is given question by question. Nil for a sheet.
	Steps func(paper *Paper) (Steps, error)
	Packs []string // names of the packages
	// Ability marks a test that tells how far a student can go instead of a score.
	Ability bool

	// Screen lays out a paper for the student page of the program that made the quiz, and
	// lists the files it shows. Nil when there is no such page.
	Screen      func(*Paper) (any, []int, error)
	ScreenFiles []int // files every student needs, only for that page
}
