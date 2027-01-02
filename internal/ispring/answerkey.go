package ispring

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
	"github.com/saroel01/aether-cbt/internal/soal"
)

// Answer-key status values stored in soal_package.answer_key_status (audit C1, D1).
const (
	AnswerKeyFull    = "full"    // every scored question can be graded by the server
	AnswerKeyPartial = "partial" // manual review or client fallback needed
	AnswerKeyNone    = "none"    // no usable key (legacy package or extraction failed)
)

// AnswerKeyVersion is the schema version of the serialized AnswerKey JSON.
const AnswerKeyVersion = 1

// CrafterKeyVersion marks the key of a quiz made in Aether Quiz Crafter: its questions are
// judged by Crafter's own rules, which Rules names.
const (
	CrafterKeyVersion = 2
	CrafterRules      = "crafter-1"
)

// Key question types the server can recognize (audit C1). Names match the `tp` field of the
// iSpring player data.
const (
	KeyTypeMultipleChoice   = "MultipleChoice"
	KeyTypeTrueFalse        = "TrueFalse"
	KeyTypeMultipleResponse = "MultipleResponse"
	KeyTypeMatching         = "Matching"
	KeyTypeSequence         = "Sequence"
	KeyTypeEssay            = "Essay" // no automatic credit; the teacher grades it
	KeyTypeTypeIn           = "TypeIn"
	KeyTypeNumeric          = "Numeric"
	KeyTypeBlanks           = "FillInTheBlank"
	KeyTypeSelect           = "MultipleChoiceText"
	KeyTypeWordBank         = "WordBank"
	KeyTypeHotspot          = "Hotspot"
	KeyTypeDND              = "DND"
	KeyTypeStatements       = "StatementTable" // only in quizzes made in Aether Quiz Crafter
)

// ErrNoAnswerKeyData is returned when index.html has no `var data = "<base64>"` blob.
var ErrNoAnswerKeyData = errors.New("ispring: index.html has no player data blob")

// AnswerKey is the server-side answer key extracted from an iSpring package's index.html.
// It is never sent to clients (audit C1, D1).
type AnswerKey struct {
	Version       int           `json:"version"`
	Status        string        `json:"status"`
	MaxScore      float64       `json:"max_score"`
	MaxScoreKnown bool          `json:"max_score_known"` // false when some question's points are unknown
	Groups        []KeyGroup    `json:"groups"`
	Questions     []KeyQuestion `json:"questions"`
	Opinions      []Opinion     `json:"opinions,omitempty"` // asked without points, in the order of the quiz

	Rules string `json:"rules,omitempty"` // how answers are scored; empty for iSpring's way
	Steps bool   `json:"steps,omitempty"` // practice, given question by question
	// Ability is set for a test that tells how far a student can go; its results are no scores.
	Ability *quiz.AbilityPlan `json:"ability,omitempty"`
	Quiz    string            `json:"quiz,omitempty"` // the quiz in Aether Quiz Crafter; it stays the same when it is exported again

	// Minutes is the time limit typed in iSpring, 0 without one. It only suggests how long an
	// exam lasts, so it stays out of the stored key, which results refer to by its hash.
	Minutes int `json:"-"`
}

// Opinion is a question without a right answer: a scale of attitudes, or any other that the
// teacher does not score. Nothing of it counts for a score, a class of difficulty or IRT.
type Opinion struct {
	ID      string   `json:"id"`
	Type    string   `json:"type"` // as in results
	Text    string   `json:"text"`
	Rows    []string `json:"rows,omitempty"`    // statements of a scale
	Choices []string `json:"choices,omitempty"` // in the order of the quiz
}

// KeyGroup is a question group (slide pool) of the quiz.
type KeyGroup struct {
	Title       string   `json:"title"`
	Selection   string   `json:"selection"`    // "randomSelection" | "allQuestions" | ...
	RandomCount int      `json:"random_count"` // questions drawn when Selection is randomSelection
	QuestionIDs []string `json:"question_ids"`
	Set         int      `json:"set,omitempty"` // of Part 2 of a test of ability, from 1
}

// KeyQuestion is the key of a single scored question.
//   - MultipleChoice/TrueFalse/MultipleResponse: Choices = all option texts, Correct = correct ones.
//   - Matching: Pairs = premise -> response.
//   - Sequence: Correct = items in the correct order.
//   - TypeIn: Correct = accepted answers. Numeric: Numbers = accepted values.
//   - FillInTheBlank, MultipleChoiceText, WordBank: Blanks = the accepted words of every gap.
//   - Hotspot: Areas. DND: Pairs = object -> destination.
//
// The fields below Gradable are left out of the JSON when empty, so the stored key of a
// package that does not need them stays the same.
type KeyQuestion struct {
	ID       string      `json:"id"`
	Type     string      `json:"type"`
	Text     string      `json:"text"`
	Points   float64     `json:"points"`
	Partial  bool        `json:"partial"` // iSpring `ap`: partial credit allowed
	Correct  []string    `json:"correct,omitempty"`
	Choices  []string    `json:"choices,omitempty"`
	Pairs    [][2]string `json:"pairs,omitempty"`
	Gradable bool        `json:"gradable"`

	Penalty       float64      `json:"penalty,omitempty"`        // subtracted for a wrong answer; an empty one costs nothing
	RetryPenalty  int          `json:"retry_penalty,omitempty"`  // subtracted for every try after the first
	CaseSensitive bool         `json:"case_sensitive,omitempty"` // capitals must match
	Numbers       []NumberRule `json:"numbers,omitempty"`
	Blanks        [][]string   `json:"blanks,omitempty"`
	Extra         []string     `json:"extra,omitempty"` // options that belong nowhere (matching, words, drag and drop)
	Areas         []KeyArea    `json:"areas,omitempty"`
	Scores        []float64    `json:"scores,omitempty"` // points of every choice when each has its own
	// NativeOnly marks options without a unique text of their own (pictures, repeated words).
	// They are named by the application, so a report of the iSpring player cannot be matched.
	NativeOnly bool `json:"native_only,omitempty"`
	// TeacherPoints marks an essay whose maximum was entered in the application.
	TeacherPoints bool `json:"teacher_points,omitempty"`
	// Shown is the right answer in words where the other fields cannot tell it.
	Shown string `json:"shown,omitempty"`
	// Crafter is the question as Aether Quiz Crafter judges it, and Style the way the quiz is
	// taken. Choices then lists the options in the order of the question.
	Crafter *quiz.Question `json:"crafter,omitempty"`
	Style   string         `json:"style,omitempty"`
	// Rubric is what the teacher looks at when grading an essay.
	Rubric string `json:"rubric,omitempty"`
	// Short marks lists, pairs and places that leave at most three to choose from.
	Short bool `json:"short,omitempty"`
	// Print tells whether two packages hold the same question with the same key, and Routed
	// that a branch can pass the question over, so that only some kinds of students get it.
	Print  string `json:"print,omitempty"`
	Routed bool   `json:"routed,omitempty"`
}

// Guessable reports whether somebody who knows nothing gets a third of the points or more.
// Results then say little about how difficult the question is.
func (q KeyQuestion) Guessable() bool {
	switch q.Type {
	case KeyTypeTrueFalse, KeyTypeStatements:
		return true
	case KeyTypeMultipleChoice:
		return len(q.Choices) <= 3
	case KeyTypeMatching:
		if q.Crafter == nil {
			return len(q.Pairs)+len(q.Extra) <= 3
		}
	}
	return q.Short
}

// ErrKeyUnusable means that a stored key cannot be read by this version. The answers stay
// unscored until it can; the points a student's computer reported are no substitute.
var ErrKeyUnusable = errors.New("answer key cannot be read by this version")

// ReadKey reads a stored key. An empty one is nil.
func ReadKey(raw string) (*AnswerKey, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	key := &AnswerKey{}
	if err := json.Unmarshal([]byte(raw), key); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrKeyUnusable, err)
	}
	if !key.Usable() {
		return nil, fmt.Errorf("%w: version %d, rules %q", ErrKeyUnusable, key.Version, key.Rules)
	}
	return key, nil
}

// Usable reports whether this version knows how to score with the key.
func (k *AnswerKey) Usable() bool {
	switch k.Version {
	case AnswerKeyVersion:
		return k.Rules == ""
	case CrafterKeyVersion:
		return k.Rules == CrafterRules && !slices.ContainsFunc(k.Questions, func(q KeyQuestion) bool { return q.Crafter == nil && !isEssay(q.Type) })
	}
	return false
}

// NumberRule accepts a typed number. Op is an iSpring comparison; B is only used by between.
type NumberRule struct {
	Op string  `json:"op"`
	A  float64 `json:"a"`
	B  float64 `json:"b,omitempty"`
}

// KeyArea is a marked area of a hotspot picture, in fractions of the picture.
type KeyArea struct {
	Shape   string       `json:"shape"` // rectangle, oval or freeform
	Box     [4]float64   `json:"box"`   // x, y, width, height
	Points  [][2]float64 `json:"points,omitempty"`
	Correct bool         `json:"correct"`
}

// reportGradable tells whether the answers in an iSpring player report can be matched with
// this key. The other types rely on the application's own answer record.
func (q *KeyQuestion) reportGradable() bool {
	switch q.Type {
	case KeyTypeMultipleChoice, KeyTypeTrueFalse, KeyTypeMultipleResponse, KeyTypeMatching, KeyTypeSequence:
		return q.Gradable && !q.NativeOnly && len(q.Scores) == 0
	}
	return false
}

var playerDataRe = regexp.MustCompile(`var data = "([A-Za-z0-9+/=]+)"`)

// decodePlayerData returns the JSON object iSpring embeds as `var data = "<base64>"`.
func decodePlayerData(indexHTML []byte) (map[string]any, error) {
	m := playerDataRe.FindSubmatch(indexHTML)
	if m == nil {
		return nil, ErrNoAnswerKeyData
	}
	raw, err := base64.StdEncoding.DecodeString(string(m[1]))
	if err != nil {
		return nil, fmt.Errorf("ispring: decode player data: %w", err)
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("ispring: parse player data: %w", err)
	}
	return root, nil
}

// ExtractAnswerKey decodes the iSpring player data (`var data = "<base64 JSON>"`) embedded in
// an exported index.html and builds the answer key. Question groups live at d.sl.g[], their
// questions at g.S[] (audit C1, plan item 2).
func ExtractAnswerKey(indexHTML []byte) (*AnswerKey, error) {
	return ExtractAnswerKeyWith(indexHTML, nil)
}

// EssayPoints returns the maximum points teachers entered for essays that iSpring exported
// without any, by question ID.
func (k *AnswerKey) EssayPoints() map[string]float64 {
	out := map[string]float64{}
	if k != nil {
		for _, q := range k.Questions {
			if q.TeacherPoints {
				out[q.ID] = q.Points
			}
		}
	}
	return out
}

// ExtractAnswerKeyWith also scores the essays in essayPoints that iSpring exported without
// points.
func ExtractAnswerKeyWith(indexHTML []byte, essayPoints map[string]float64) (*AnswerKey, error) {
	root, err := decodePlayerData(indexHTML)
	if err != nil {
		return nil, err
	}
	groups := jArr(jObj(jObj(root, "d"), "sl"), "g")
	if groups == nil {
		return nil, fmt.Errorf("ispring: player data has no question groups (d.sl.g)")
	}

	key := &AnswerKey{Version: AnswerKeyVersion, MaxScoreKnown: true, Minutes: quizMinutes(root)}
	gradable := 0
	for _, g := range groups {
		gm, _ := g.(map[string]any)
		sel := jObj(gm, "s")
		group := KeyGroup{
			Title:       clean(jStr(gm, "T")),
			Selection:   jStr(sel, "st"),
			RandomCount: int(jNum(sel, "rs")),
		}
		var points []float64
		for _, s := range jArr(gm, "S") {
			sm, _ := s.(map[string]any)
			q, scored, known := buildKeyQuestion(sm)
			if !scored && isEssay(q.Type) && q.ID != "" && essayPoints[q.ID] > 0 {
				q.Points, q.TeacherPoints = essayPoints[q.ID], true
				scored, known = true, true
			}
			if !scored {
				continue // info slides / surveys carry no points
			}
			if !known {
				key.MaxScoreKnown = false
			}
			if q.Gradable {
				gradable++
			}
			group.QuestionIDs = append(group.QuestionIDs, q.ID)
			key.Questions = append(key.Questions, q)
			points = append(points, q.Points)
		}
		key.MaxScore += groupMaxScore(group, points)
		key.Groups = append(key.Groups, group)
	}

	switch {
	case gradable == 0 && scoredEssayPackage(root, groups, key):
		key.Status = AnswerKeyPartial
	case gradable == 0:
		key.Status = AnswerKeyNone
	case gradable == len(key.Questions):
		key.Status = AnswerKeyFull
	default:
		key.Status = AnswerKeyPartial
	}
	return key, nil
}

// scoredEssayPackage distinguishes an explicit, portable manual assessment
// from a normal Essay survey. In particular, the existence of an evaluation
// block is not enough: a disabled evaluation carries no authoritative weight.
// Only accept draws whose maximum is independent of the selected questions.
func scoredEssayPackage(root map[string]any, groups []any, key *AnswerKey) bool {
	quiz := jObj(jObj(jObj(root, "d"), "s"), "q")
	if jStr(jObj(quiz, "sp"), "st") != "selectGroups" || !key.MaxScoreKnown ||
		key.MaxScore <= 0 || math.IsInf(key.MaxScore*100, 0) {
		return false
	}
	seen := make(map[string]bool, len(key.Questions))
	for i, raw := range groups {
		g := key.Groups[i]
		gm, _ := raw.(map[string]any)
		slides := jArr(gm, "S")
		if len(slides) == 0 || len(slides) != len(g.QuestionIDs) {
			return false // never silently omit an unscored or unknown item
		}
		switch g.Selection {
		case "allQuestions":
		case "randomSelection":
			if g.RandomCount < 1 || g.RandomCount > len(slides) || float64(g.RandomCount) != jNum(jObj(gm, "s"), "rs") {
				return false
			}
		default:
			return false
		}
		var first float64
		for j, item := range slides {
			slide, _ := item.(map[string]any)
			settings := jObj(slide, "s")
			id := g.QuestionIDs[j]
			points := jNum(jObj(settings, "e"), "pt")
			if key.byID(id).TeacherPoints {
				points = key.byID(id).Points
			} else if !jBool(settings, "ee") {
				return false
			}
			if jStr(slide, "tp") != KeyTypeEssay || !jBool(slide, "v") ||
				id == "" || id != jStr(slide, "i") || seen[id] || utf8.RuneCountInString(id) > 500 ||
				strings.IndexFunc(id, unicode.IsControl) >= 0 || points <= 0 || round2(points) != points {
				return false
			}
			seen[id] = true
			if j == 0 {
				first = points
			} else if g.Selection == "randomSelection" && g.RandomCount < len(slides) && first != points {
				return false
			}
		}
	}
	return true
}

func (k *AnswerKey) byID(id string) KeyQuestion {
	for _, q := range k.Questions {
		if q.ID == id {
			return q
		}
	}
	return KeyQuestion{}
}

func isEssay(t string) bool {
	return strings.EqualFold(t, KeyTypeEssay) || strings.EqualFold(t, "essayQuestion")
}

// groupMaxScore implements D4: a randomSelection group drawing rs < len(S) questions is
// worth the sum of its rs smallest point values; any other group is worth all its points.
func quizMinutes(root map[string]any) int {
	limit := jObj(jObj(jObj(jObj(root, "d"), "s"), "q"), "t")
	if !jBool(limit, "e") {
		return 0
	}
	return int(math.Ceil(math.Max(jNum(limit, "v"), 0) / 60))
}

// draws reports how many of the group's questions one student gets.
func (g KeyGroup) draws() int {
	n := len(g.QuestionIDs)
	if g.Selection == "randomSelection" && g.RandomCount > 0 && g.RandomCount < n {
		return g.RandomCount
	}
	return n
}

func groupMaxScore(g KeyGroup, points []float64) float64 {
	total := 0.0
	if g.Selection == "randomSelection" && g.RandomCount > 0 && g.RandomCount < len(points) {
		sorted := append([]float64(nil), points...)
		sort.Float64s(sorted)
		for _, p := range sorted[:g.RandomCount] {
			total += p
		}
		return total
	}
	for _, p := range points {
		total += p
	}
	return total
}

// buildKeyQuestion converts one g.S[] entry. scored is false for entries without an
// evaluation block (s.e); known is false when the points cannot be read.
func buildKeyQuestion(sm map[string]any) (q KeyQuestion, scored bool, known bool) {
	settings := jObj(sm, "s")
	eval := jObj(settings, "e")
	q = KeyQuestion{
		ID:      strings.TrimSpace(jStr(sm, "i")),
		Type:    jStr(sm, "tp"),
		Text:    richText(jObj(sm, "D")),
		Points:  jNum(eval, "pt"),
		Partial: jBool(settings, "ap"),
		Penalty: 0 - jNum(eval, "p"),
	}
	content := jObj(sm, "C")
	if eval == nil {
		return q, false, false
	}
	known = jStr(eval, "t") == "byQuestion"

	switch q.Type {
	case KeyTypeMultipleChoice, KeyTypeTrueFalse, KeyTypeMultipleResponse:
		choices := jArr(content, "chs")
		q.Choices, q.NativeOnly = itemLabels(choices, true)
		for i, c := range choices {
			cm, _ := c.(map[string]any)
			if jBool(cm, "c") {
				q.Correct = append(q.Correct, q.Choices[i])
			}
		}
		q.Gradable = len(q.Correct) > 0
		if !known && jStr(eval, "t") == "byAnswer" {
			known = q.scoreByAnswer(choices)
		}
	case KeyTypeMatching:
		var premises, responses []any
		for _, p := range jArr(content, "m") {
			pm, _ := p.(map[string]any)
			premises = append(premises, pm["p"])
			responses = append(responses, pm["r"])
		}
		extras := jArr(jObj(content, "d"), "chs")
		left, renamedLeft := itemLabels(premises, true)
		right, renamedRight := itemLabels(append(slices.Clone(responses), extras...), false)
		for i := range left {
			q.Pairs = append(q.Pairs, [2]string{left[i], right[i]})
		}
		q.Extra = right[len(left):]
		if len(q.Extra) == 0 {
			q.Extra = nil
		}
		q.NativeOnly = renamedLeft || renamedRight
		q.Gradable = len(q.Pairs) > 0
	case KeyTypeSequence:
		q.Correct, q.NativeOnly = itemLabels(jArr(content, "chs"), false)
		q.NativeOnly = q.NativeOnly || !distinctNonEmpty(q.Correct)
		q.Gradable = len(q.Correct) > 0
	case KeyTypeTypeIn:
		q.CaseSensitive = jBool(settings, "cs")
		for _, c := range jArr(content, "chs") {
			cm, _ := c.(map[string]any)
			text := clean(jStr(cm, "t"))
			if text == "" {
				text = richText(jObj(cm, "t"))
			}
			if text != "" {
				q.Correct = append(q.Correct, text)
			}
		}
		q.Gradable = len(q.Correct) > 0
	case KeyTypeNumeric:
		q.Gradable = true
		for _, r := range jArr(content, "na") {
			rule, ok := numberRule(r)
			q.Gradable = q.Gradable && ok
			q.Numbers = append(q.Numbers, rule)
		}
		q.Gradable = q.Gradable && len(q.Numbers) > 0
	case KeyTypeBlanks, KeyTypeSelect, KeyTypeWordBank:
		q.CaseSensitive = jBool(settings, "cs")
		q.Gradable = true
		q.Short = q.Type == KeyTypeSelect
		for _, gap := range gapData(content) {
			var accepted []string
			switch v := gap["v"].(type) {
			case string:
				accepted = []string{clean(v)}
			case []any:
				q.Short = q.Short && len(v) <= 3
				for i, option := range v {
					text, _ := option.(string)
					if at, ok := gap["i"].(float64); q.Type != KeyTypeSelect || (ok && int(at) == i) {
						accepted = append(accepted, clean(text))
					}
				}
			}
			accepted = cleanStrings(accepted)
			q.Gradable = q.Gradable && len(accepted) > 0
			q.Blanks = append(q.Blanks, accepted)
		}
		q.Gradable = q.Gradable && len(q.Blanks) > 0
		for _, w := range jArr(content, "ew") {
			if text, _ := w.(string); clean(text) != "" {
				q.Extra = append(q.Extra, clean(text))
			}
		}
	case KeyTypeHotspot:
		q.Gradable = true
		correct := false
		for _, a := range jArr(content, "a") {
			area, ok := hotspotArea(a)
			q.Gradable = q.Gradable && ok
			correct = correct || area.Correct
			q.Areas = append(q.Areas, area)
		}
		q.Gradable = q.Gradable && correct
	case KeyTypeDND:
		drag := readDrag(sm)
		q.Pairs, q.Extra = drag.pairs, drag.extra
		q.Gradable = len(q.Pairs) > 0 && drag.problem == ""
	}
	if !known || q.ID == "" {
		q.Gradable = false
	}
	return q, true, known
}

// scoreByAnswer reads points that were set for every choice (`sc`).
func (q *KeyQuestion) scoreByAnswer(choices []any) bool {
	best, sum := 0.0, 0.0
	for _, c := range choices {
		cm, _ := c.(map[string]any)
		score, ok := cm["sc"].(float64)
		if !ok {
			return false
		}
		q.Scores = append(q.Scores, score)
		best = math.Max(best, score)
		sum += math.Max(score, 0)
	}
	q.Points = best
	if q.Type == KeyTypeMultipleResponse {
		q.Points = sum
	}
	q.Gradable = q.Points > 0
	return true
}

// itemLabels names options by their text. Pictures and repeated texts get a number. unique
// asks for different names even when two options look the same; otherwise equal options are
// interchangeable. renamed reports whether a name differs from the option's own text.
func itemLabels(items []any, unique bool) (labels []string, renamed bool) {
	seen := map[string]string{} // name -> pictures
	pictures := 0
	for i, item := range items {
		m, _ := item.(map[string]any)
		text := richText(jObj(m, "t"))
		refs := map[string]bool{}
		collectRefs(m, refs)
		look := strings.Join(sortedKeys(refs), " ")
		if len(refs) > 0 {
			pictures++
		}
		name := text
		if name == "" {
			renamed = true
			if len(refs) > 0 {
				name = fmt.Sprintf("Gambar %d", pictures)
			} else {
				name = fmt.Sprintf("Pilihan %d", i+1)
			}
		}
		base := name
		for n := 2; ; n++ {
			other, taken := seen[NormalizeText(name)]
			if !taken || (!unique && other == look) {
				break
			}
			renamed = true
			name = fmt.Sprintf("%s (%d)", base, n)
		}
		seen[NormalizeText(name)] = look
		labels = append(labels, name)
	}
	return labels, renamed
}

// gapData returns the data of every gap in the order of the text.
func gapData(content map[string]any) []map[string]any {
	text := jObj(content, "rt")
	byID := map[string]map[string]any{}
	for _, r := range jArr(text, "r") {
		rm, _ := r.(map[string]any)
		byID[jStr(rm, "id")] = jObj(rm, "data")
	}
	var out []map[string]any
	for _, part := range jArr(text, "d") {
		if pm, ok := part.(map[string]any); ok {
			if data := byID[jStr(pm, "id")]; data != nil {
				out = append(out, data)
			}
		}
	}
	return out
}

func numberRule(raw any) (NumberRule, bool) {
	m, _ := raw.(map[string]any)
	rule := NumberRule{Op: jStr(m, "co")}
	if rule.Op == "between" {
		lo, okLo := m["lo"].(float64)
		hi, okHi := m["ro"].(float64)
		rule.A, rule.B = math.Min(lo, hi), math.Max(lo, hi)
		return rule, okLo && okHi
	}
	value, ok := m["op"].(float64)
	rule.A = value
	switch rule.Op {
	case "equal", "notEqual", "greaterThan", "greaterThanOrEqual", "lessThan", "lessThanOrEqual":
		return rule, ok
	}
	return rule, false
}

// hotspotScale is the size of the coordinate grid iSpring lays over a hotspot picture.
const hotspotScale = 10000

func hotspotArea(raw any) (KeyArea, bool) {
	m, _ := raw.(map[string]any)
	box := jObj(m, "r")
	fraction := func(m map[string]any, k string) float64 { return math.Round(jNum(m, k)/hotspotScale*1e6) / 1e6 }
	area := KeyArea{Shape: jStr(m, "t"), Correct: jBool(m, "c"),
		Box: [4]float64{fraction(box, "x"), fraction(box, "y"), fraction(box, "w"), fraction(box, "h")}}
	switch area.Shape {
	case "rectangle", "oval":
		return area, area.Box[2] > 0 && area.Box[3] > 0
	case "freeform":
		for _, p := range jArr(m, "p") {
			pm, _ := p.(map[string]any)
			// Corners are fractions of the box around the area.
			area.Points = append(area.Points, [2]float64{area.Box[0] + jNum(pm, "x")*area.Box[2], area.Box[1] + jNum(pm, "y")*area.Box[3]})
		}
		return area, area.Box[2] > 0 && area.Box[3] > 0 && len(area.Points) > 2
	}
	return area, false
}

// KeySummary describes server-side grading coverage for a package, independent of whether
// the package embeds answer keys in client-side HTML5 files.
type KeySummary struct {
	TotalQuestions      int      `json:"total_questions"`
	ServerGradableCount int      `json:"server_gradable_count"`
	ClientFallbackCount int      `json:"client_fallback_count"`
	EssayCount          int      `json:"essay_count"`
	NonGradableTypes    []string `json:"non_gradable_types,omitempty"`
	// QuestionsPerStudent is below TotalQuestions when groups draw only some of theirs.
	QuestionsPerStudent int             `json:"questions_per_student,omitempty"`
	Minutes             int             `json:"minutes,omitempty"` // see AnswerKey.Minutes
	Steps               bool            `json:"steps,omitempty"`
	Ability             *AbilitySummary `json:"ability,omitempty"`
	Opinions            int             `json:"opinions,omitempty"` // questions without points
	Quiz                string          `json:"quiz,omitempty"`
}

// AbilitySummary tells what kind of test of ability a package is.
type AbilitySummary struct {
	Staged bool     `json:"staged,omitempty"`
	Levels []string `json:"levels"` // those that have questions, the lowest first
}

func (key *AnswerKey) abilitySummary() *AbilitySummary {
	if key.Ability == nil {
		return nil
	}
	out := &AbilitySummary{Staged: len(key.Ability.Sets) > 0, Levels: []string{}}
	for i, name := range key.Ability.Levels {
		for _, at := range key.Ability.Of {
			if at == i {
				out.Levels = append(out.Levels, name)
				break
			}
		}
	}
	return out
}

// SummarizeKey produces a transparent breakdown of server-gradable vs client-fallback/essay
// questions from an extracted AnswerKey.
func SummarizeKey(key *AnswerKey) KeySummary {
	if key == nil {
		return KeySummary{}
	}
	summary := KeySummary{TotalQuestions: len(key.Questions), Minutes: key.Minutes, Steps: key.Steps, Ability: key.abilitySummary(), Opinions: len(key.Opinions), Quiz: key.Quiz}
	for _, g := range key.Groups {
		if g.Set <= 1 { // a student gets one of the sets, and all are as long
			summary.QuestionsPerStudent += g.draws()
		}
	}
	nonGradableSeen := map[string]bool{}
	for _, q := range key.Questions {
		if q.Gradable {
			summary.ServerGradableCount++
			continue
		}
		if isEssay(q.Type) {
			summary.EssayCount++
		}
		if !isEssay(q.Type) || key.Status == AnswerKeyNone {
			summary.ClientFallbackCount++
		}
		if q.Type != "" && !nonGradableSeen[q.Type] {
			nonGradableSeen[q.Type] = true
			summary.NonGradableTypes = append(summary.NonGradableTypes, q.Type)
		}
	}
	sort.Strings(summary.NonGradableTypes)
	return summary
}

// NormalizeText is the comparison form of an answer text: lowercase with collapsed
// whitespace (D2: options are shuffled, so grading matches by text, not index).
func NormalizeText(s string) string {
	return strings.ToLower(clean(s))
}

// distinctNonEmpty reports whether every value is non-empty and unique after
// normalisation; otherwise text matching would be ambiguous.
func distinctNonEmpty(values []string) bool {
	seen := make(map[string]bool, len(values))
	for _, v := range values {
		n := NormalizeText(v)
		if n == "" || seen[n] {
			return false
		}
		seen[n] = true
	}
	return true
}

// richText joins the plain-text paragraphs (`d`) of an iSpring rich-text node.
func richText(node map[string]any) string {
	var parts []string
	for _, p := range jArr(node, "d") {
		if s, ok := p.(string); ok {
			parts = append(parts, s)
		}
	}
	return clean(strings.Join(parts, " "))
}

func jObj(m map[string]any, k string) map[string]any {
	v, _ := m[k].(map[string]any)
	return v
}

func jArr(m map[string]any, k string) []any {
	v, _ := m[k].([]any)
	return v
}

func jStr(m map[string]any, k string) string {
	v, _ := m[k].(string)
	return v
}

func jNum(m map[string]any, k string) float64 {
	v, _ := m[k].(float64)
	return v
}

func jBool(m map[string]any, k string) bool {
	v, _ := m[k].(bool)
	return v
}

// Outcome says how far a student got in a test of ability. Nil for any other exam.
func (key *AnswerKey) Outcome(marks []quiz.Mark, how *soal.DetailAbility) *quiz.AbilityResult {
	if key == nil || key.Ability == nil || how == nil || how.Route > len(key.Ability.Sets) {
		return nil
	}
	return key.Ability.Outcome(marks, how.Route, how.Expired)
}
