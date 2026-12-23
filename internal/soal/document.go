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
)

// Media is a picture, sound or video of the package. File is a position in Document.Files.
type Media struct {
	Kind   string `json:"kind"` // image, audio or video
	File   int    `json:"file"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// Item is one option or target.
type Item struct {
	HTML  string  `json:"html,omitempty"`
	Media []Media `json:"media,omitempty"`
	// Area places a target without words on the question's picture: x, y, width and height
	// as fractions of the picture.
	Area *[4]float64 `json:"area,omitempty"`
	// Label is the item's unique plain name, used by the answer key and in results.
	Label string `json:"-"`
}

// Part is a run of text or a gap (when Gap is set) inside a paragraph.
type Part struct {
	HTML string `json:"html,omitempty"`
	Gap  *int   `json:"gap,omitempty"`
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

	Shuffle bool `json:"-"` // options may be shown in another order
}

// Gaps is the number of gaps in the question's text.
func (q *Question) Gaps() int {
	n := 0
	for _, paragraph := range q.Text {
		for _, part := range paragraph {
			if part.Gap != nil {
				n++
			}
		}
	}
	return n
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
}
