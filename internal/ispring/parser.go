package ispring

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

type Report struct {
	Version        string
	Summary        *Summary
	PassingPercent *float64
	Questions      []Question
	// Native marks the application's own answer record, written by the server.
	Native bool
}

type Summary struct {
	Passed          bool
	Percent         float64
	FinishTimestamp string
}

// AnswerState describes participation evidence, not scoring. A report row already
// means the item was presented; items not drawn do not have a Question row.
const (
	AnswerStateAnswered = "answered"
	AnswerStateEmpty    = "empty"
	AnswerStateUnknown  = "unknown"
)

type Question struct {
	ID                string
	Type              string
	Text              string
	Status            string
	EvaluationEnabled bool
	AwardedPoints     float64
	MaxPoints         float64
	MaxAttempts       int
	UsedAttempts      int
	UserAnswer        string
	CorrectAnswer     string
	AnswerState       string
	UserBlanks        []string // WordBank slots in report order; empty strings preserve unfilled slots
	// Structured user answers for server-side grading (audit C1, D2), so the grader does not
	// have to split the "a; b" display strings. Filled for MC/TF/MR, matching and sequence.
	UserChoices []string        // selected option texts (MC/TF/MR)
	UserPairs   [][2]string     // premise -> response chosen by the student (matching)
	UserOrder   []string        // item texts in the order the student arranged them (sequence)
	UserPoints  [][2]float64    // places pressed on a picture, as fractions of it (hotspot)
	Crafter     json.RawMessage `json:",omitempty"` // the answer as Aether Quiz Crafter judges it
	Tries       int             `json:",omitempty"` // after the first, when they cost points
	First       *float64        `json:",omitempty"` // see soal.DetailQuestion
	Unreached   bool            `json:",omitempty"`
}

type quizReportXML struct {
	XMLName      xml.Name        `xml:"quizReport"`
	Version      string          `xml:"version,attr"`
	QuizSettings quizSettingsXML `xml:"quizSettings"`
	Summary      *summaryXML     `xml:"summary"`
	Questions    questionsXML    `xml:"questions"`
}

type quizSettingsXML struct {
	PassingPercent string `xml:"passingPercent"`
}

type summaryXML struct {
	Passed          string `xml:"passed,attr"`
	Percent         string `xml:"percent,attr"`
	FinishTimestamp string `xml:"finishTimestamp,attr"`
}

type questionsXML struct {
	List []rawQuestionXML `xml:",any"`
}

type rawQuestionXML struct {
	XMLName           xml.Name      `xml:""`
	ID                string        `xml:"id,attr"`
	Status            string        `xml:"status,attr"`
	EvaluationEnabled string        `xml:"evaluationEnabled,attr"`
	AwardedPoints     string        `xml:"awardedPoints,attr"`
	MaxPoints         string        `xml:"maxPoints,attr"`
	MaxAttempts       string        `xml:"maxAttempts,attr"`
	UsedAttempts      string        `xml:"usedAttempts,attr"`
	UserAnswerAttr    string        `xml:"userAnswer,attr"`
	Direction         richTextXML   `xml:"direction"`
	Answers           answersXML    `xml:"answers"`
	UserAnswerNode    userAnswerXML `xml:"userAnswer"`
	Premises          []richTextXML `xml:"premises>premise"`
	Responses         []richTextXML `xml:"responses>response"`
	Matches           []matchXML    `xml:"matches>match"`
	Details           detailsXML    `xml:"details"`
	AcceptableAnswers []string      `xml:"acceptableAnswers>answer"`
	Objects           []richTextXML `xml:"objects>object"`
	Destinations      []richTextXML `xml:"destinations>destination"`
}

type answersXML struct {
	CorrectAnswerIndex string      `xml:"correctAnswerIndex,attr"`
	UserAnswerIndex    string      `xml:"userAnswerIndex,attr"`
	List               []answerXML `xml:"answer"`
}

type answerXML struct {
	Text                richTextXML `xml:"text"`
	CharData            string      `xml:",chardata"`
	Correct             string      `xml:"correct,attr"`
	Selected            string      `xml:"selected,attr"`
	CustomAnswer        string      `xml:"customAnswer,attr"`
	OriginalIndex       string      `xml:"originalIndex,attr"`
	UserDefinedPosition string      `xml:"userDefinedPosition,attr"`
}

type userAnswerXML struct {
	Text    string     `xml:",chardata"`
	Matches []matchXML `xml:"match"`
}

type matchXML struct {
	PremiseIndex     string `xml:"premiseIndex,attr"`
	ResponseIndex    string `xml:"responseIndex,attr"`
	ObjectIndex      string `xml:"objectIndex,attr"`
	DestinationIndex string `xml:"destinationIndex,attr"`
	LabelIndex       string `xml:"labelIndex,attr"`
	StatementIndex   string `xml:"statementIndex,attr"`
}

type detailsXML struct {
	Blanks []blankXML `xml:"blank"`
	Words  []wordXML  `xml:"word"`
}

type blankXML struct {
	Value              string   `xml:",chardata"`
	UserAnswer         string   `xml:"userAnswer,attr"`
	UserAnswerIndex    string   `xml:"userAnswerIndex,attr"`
	CorrectAnswerIndex string   `xml:"correctAnswerIndex,attr"`
	Answers            []string `xml:"answer"`
}

type wordXML struct {
	Value      string `xml:",chardata"`
	UserAnswer string `xml:"userAnswer,attr"`
	Correct    string `xml:"correct,attr"`
}

type richTextXML struct {
	Text string
}

func (r *richTextXML) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	var parts []string
	var walk func(xml.StartElement) error
	walk = func(current xml.StartElement) error {
		for {
			tok, err := d.Token()
			if err != nil {
				return err
			}
			switch t := tok.(type) {
			case xml.CharData:
				text := strings.TrimSpace(string(t))
				if text != "" {
					parts = append(parts, text)
				}
			case xml.StartElement:
				if t.Name.Local == "picture" {
					for _, attr := range t.Attr {
						if attr.Name.Local == "altText" && strings.TrimSpace(attr.Value) != "" {
							parts = append(parts, "("+strings.TrimSpace(attr.Value)+")")
						}
					}
				}
				if err := walk(t); err != nil {
					return err
				}
			case xml.EndElement:
				if t.Name.Local == current.Name.Local {
					return nil
				}
			}
		}
	}
	if err := walk(start); err != nil {
		return err
	}
	r.Text = strings.Join(parts, " ")
	return nil
}

// maxParseBytes caps the accepted iSpring detail XML size (2 MiB). Legitimate quiz reports
// are well under this; the cap bounds memory and parse cost on a public webhook input
// (review iSpring F5, Task 29).
const maxParseBytes = 2 * 1024 * 1024

// maxParseDepth caps XML nesting depth so a malicious deeply-nested payload cannot exhaust
// the parse stack (review iSpring F5, Task 29). Real iSpring reports nest < 20 levels.
const maxParseDepth = 64

// ErrTooDeeplyNested is returned when the parsed XML exceeds maxParseDepth.
var ErrTooDeeplyNested = fmt.Errorf("iSpring detail XML exceeds max nesting depth (%d)", maxParseDepth)

// ErrTooLarge is returned when the parsed XML exceeds maxParseBytes.
var ErrTooLarge = fmt.Errorf("iSpring detail XML exceeds max size (%d bytes)", maxParseBytes)

// ParseDetailedResults parses the iSpring detail XML string. It enforces a size cap and a
// nesting-depth cap before unmarshalling, so a malformed or hostile payload cannot exhaust
// memory or the parse stack (review iSpring F5, Task 29).
func ParseDetailedResults(detailXML string) (*Report, error) {
	detailXML = strings.TrimSpace(detailXML)
	if detailXML == "" {
		return &Report{}, nil
	}
	if len(detailXML) > maxParseBytes {
		return nil, ErrTooLarge
	}
	if IsNative(detailXML) {
		return parseNative(detailXML)
	}

	// Pre-scan the token stream to enforce a depth cap before the structural unmarshal, so a
	// deeply-nested payload is rejected rather than recursing through the unmarshaler.
	if err := enforceDepthLimit(detailXML); err != nil {
		return nil, err
	}

	var parsed quizReportXML
	if err := xml.Unmarshal([]byte(detailXML), &parsed); err != nil {
		return nil, fmt.Errorf("parse iSpring detail XML: %w", err)
	}
	if parsed.XMLName.Local != "quizReport" {
		return nil, fmt.Errorf("unsupported iSpring detail XML root %q", parsed.XMLName.Local)
	}

	report := &Report{
		Version:   parsed.Version,
		Summary:   parseSummary(parsed.Summary),
		Questions: make([]Question, 0, len(parsed.Questions.List)),
	}
	if passingPercent, ok := parseFloat(parsed.QuizSettings.PassingPercent); ok {
		report.PassingPercent = &passingPercent
	}

	for _, raw := range parsed.Questions.List {
		report.Questions = append(report.Questions, parseQuestion(raw))
	}

	return report, nil
}

// enforceDepthLimit walks the XML token stream, tracking nesting depth, and returns
// ErrTooDeeplyNested if it exceeds maxParseDepth. This runs over an io.LimitReader so a
// stream just over the size cap is also rejected (defense in depth).
func enforceDepthLimit(detailXML string) error {
	lr := io.LimitReader(strings.NewReader(detailXML), int64(maxParseBytes)+1)
	dec := xml.NewDecoder(lr)
	depth := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			// A structural error here is fine; the main unmarshal will report a clean message.
			return nil
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth > maxParseDepth {
				return ErrTooDeeplyNested
			}
		case xml.EndElement:
			if depth > 0 {
				depth--
			}
			_ = t
		}
	}
}

func parseSummary(s *summaryXML) *Summary {
	if s == nil {
		return nil
	}
	percent, _ := parseFloat(s.Percent)
	return &Summary{
		Passed:          parseBool(s.Passed),
		Percent:         percent,
		FinishTimestamp: strings.TrimSpace(s.FinishTimestamp),
	}
}

func parseQuestion(raw rawQuestionXML) Question {
	q := Question{
		ID:     strings.TrimSpace(raw.ID),
		Type:   raw.XMLName.Local,
		Text:   clean(raw.Direction.Text),
		Status: strings.TrimSpace(raw.Status),
	}
	if strings.TrimSpace(raw.EvaluationEnabled) == "" {
		q.EvaluationEnabled = defaultEvaluationEnabled(q.Type)
	} else {
		q.EvaluationEnabled = parseBool(raw.EvaluationEnabled)
	}
	q.AwardedPoints, _ = parseFloat(raw.AwardedPoints)
	q.MaxPoints, _ = parseFloat(raw.MaxPoints)
	q.MaxAttempts, _ = parseInt(raw.MaxAttempts)
	q.UsedAttempts, _ = parseInt(raw.UsedAttempts)
	q.UserAnswer, q.CorrectAnswer = resolveAnswers(raw)
	resolveStructuredAnswers(raw, &q)
	q.AnswerState = resolveAnswerState(raw, q)
	return q
}

// resolveStructuredAnswers fills the structured user-answer fields next to the display
// strings from resolveAnswers (whose output is left unchanged).
func resolveStructuredAnswers(raw rawQuestionXML, q *Question) {
	switch raw.XMLName.Local {
	case "multipleChoiceQuestion", "trueFalseQuestion":
		if a := answerByIndex(raw.Answers.List, raw.Answers.UserAnswerIndex); a != "" {
			q.UserChoices = []string{a}
		}
	case "multipleResponseQuestion":
		for _, answer := range raw.Answers.List {
			if parseBool(answer.Selected) {
				if a := answerText(answer); a != "" {
					q.UserChoices = append(q.UserChoices, a)
				}
			}
		}
	case "matchingQuestion":
		q.UserPairs = matchPairList(raw.UserAnswerNode.Matches, raw.Premises, raw.Responses, matchModePremiseResponse)
	case "sequenceQuestion":
		for _, item := range sequenceUserItems(raw.Answers.List) {
			q.UserOrder = append(q.UserOrder, clean(item.text))
		}
	case "wordBankQuestion", "whichWordQuestion":
		if len(raw.Details.Blanks) > 0 {
			for _, blank := range raw.Details.Blanks {
				q.UserBlanks = append(q.UserBlanks, clean(blank.UserAnswer))
			}
		} else {
			for _, word := range raw.Details.Words {
				q.UserBlanks = append(q.UserBlanks, clean(word.UserAnswer))
			}
		}
	}
}

// resolveAnswerState uses the type-specific answer fields. Points, usedAttempts,
// and fallback display text cannot establish that a participant entered an answer.
func resolveAnswerState(raw rawQuestionXML, q Question) string {
	var answered, empty bool
	switch q.Type {
	case "multipleChoiceQuestion", "trueFalseQuestion", "pickOneQuestion", "yesNoQuestion":
		answered, empty = answerIndexEvidence(raw.Answers.UserAnswerIndex, len(raw.Answers.List))
	case "multipleResponseQuestion", "pickManyQuestion":
		empty = len(raw.Answers.List) > 0
		for _, a := range raw.Answers.List {
			flag := strings.ToLower(strings.TrimSpace(a.Selected))
			if parseBool(flag) {
				answered = true
			} else if flag != "" && flag != "false" && flag != "0" {
				empty = false // corrupt marker is not evidence of a blank answer
			}
		}
	case "matchingQuestion", "matchingSurveyQuestion":
		answered = len(matchPairList(raw.UserAnswerNode.Matches, raw.Premises, raw.Responses, matchModePremiseResponse)) > 0
		empty = len(raw.Premises) > 0 && len(raw.Responses) > 0 && len(raw.UserAnswerNode.Matches) == 0
	case "dndQuestion":
		answered = len(matchPairList(raw.UserAnswerNode.Matches, raw.Objects, raw.Destinations, matchModeObjectDestination)) > 0
		empty = len(raw.Objects) > 0 && len(raw.Destinations) > 0 && len(raw.UserAnswerNode.Matches) == 0
	case "sequenceQuestion", "rankingQuestion":
		// Reports can carry only original indices even after a normal finish.
		// Without explicit positions, the order alone cannot prove interaction.
		// Leave the grader's legacy fallback intact.
		n := len(raw.Answers.List)
		for _, a := range raw.Answers.List {
			pos, hasPos := parseInt(a.UserDefinedPosition)
			if hasPos && pos >= 0 && pos <= n {
				answered = true
			}
		}
	case "wordBankQuestion", "whichWordQuestion":
		empty = len(q.UserBlanks) > 0
		for _, slot := range q.UserBlanks {
			answered = answered || slot != ""
		}
	case "fillInTheBlankQuestion", "fillInTheBlankQuestionEx", "fillInTheBlankSurveyQuestion":
		empty = len(raw.Details.Blanks) > 0
		for _, blank := range raw.Details.Blanks {
			answered = answered || clean(blank.UserAnswer) != ""
		}
	case "multipleChoiceTextQuestion", "multipleChoiceTextSurveyQuestion":
		empty = len(raw.Details.Blanks) > 0
		for _, blank := range raw.Details.Blanks {
			choice, unfilled := answerIndexEvidence(blank.UserAnswerIndex, len(blank.Answers))
			answered = answered || choice
			empty = empty && unfilled
		}
	case "typeInQuestion", "shortAnswerQuestion", "numericQuestion", "numericSurveyQuestion", "essayQuestion":
		answered = clean(raw.UserAnswerAttr) != "" || clean(raw.UserAnswerNode.Text) != ""
	}
	if answered {
		return AnswerStateAnswered
	}
	switch strings.ToLower(strings.TrimSpace(raw.Status)) {
	case "unanswered", "notanswered", "notattempted", "skipped":
		return AnswerStateEmpty
	case "correct", "partially":
		return AnswerStateUnknown // reported credit without an observable response
	}
	if empty {
		return AnswerStateEmpty
	}
	return AnswerStateUnknown
}

func answerIndexEvidence(raw string, size int) (answered, empty bool) {
	index, ok := parseInt(raw)
	return ok && index >= 0 && index < size,
		size > 0 && (strings.TrimSpace(raw) == "" || (ok && index == -1))
}

func defaultEvaluationEnabled(questionType string) bool {
	switch questionType {
	case "yesNoQuestion",
		"pickOneQuestion",
		"pickManyQuestion",
		"shortAnswerQuestion",
		"rankingQuestion",
		"numericSurveyQuestion",
		"matchingSurveyQuestion",
		"whichWordQuestion",
		"likertScaleQuestion",
		"multipleChoiceTextSurveyQuestion",
		"fillInTheBlankSurveyQuestion",
		"essayQuestion":
		return false
	default:
		return true
	}
}

func resolveAnswers(raw rawQuestionXML) (string, string) {
	switch raw.XMLName.Local {
	case "multipleChoiceQuestion", "trueFalseQuestion", "pickOneQuestion", "yesNoQuestion":
		return answerByIndex(raw.Answers.List, raw.Answers.UserAnswerIndex), answerByIndex(raw.Answers.List, raw.Answers.CorrectAnswerIndex)
	case "multipleResponseQuestion", "pickManyQuestion":
		return selectedAnswers(raw.Answers.List), correctAnswers(raw.Answers.List)
	case "matchingQuestion", "matchingSurveyQuestion":
		return matchPairs(raw.UserAnswerNode.Matches, raw.Premises, raw.Responses, matchModePremiseResponse), matchPairs(raw.Matches, raw.Premises, raw.Responses, matchModePremiseResponse)
	case "sequenceQuestion", "rankingQuestion":
		return sequenceUserAnswer(raw.Answers.List), sequenceCorrectAnswer(raw.Answers.List)
	case "typeInQuestion", "shortAnswerQuestion":
		return clean(raw.UserAnswerAttr), strings.Join(cleanStrings(raw.AcceptableAnswers), "; ")
	case "fillInTheBlankQuestion", "fillInTheBlankQuestionEx", "fillInTheBlankSurveyQuestion":
		return blanksUserAnswer(raw.Details.Blanks), blanksCorrectAnswer(raw.Details.Blanks)
	case "essayQuestion":
		return clean(raw.UserAnswerNode.Text), "Perlu Penilaian Manual"
	case "multipleChoiceTextQuestion", "multipleChoiceTextSurveyQuestion":
		return blanksChoiceUserAnswer(raw.Details.Blanks), blanksChoiceCorrectAnswer(raw.Details.Blanks)
	case "wordBankQuestion", "whichWordQuestion":
		if len(raw.Details.Blanks) > 0 {
			return blanksUserAnswer(raw.Details.Blanks), wordBankBlankCorrectAnswers(raw.Details.Blanks)
		}
		return wordsUserAnswer(raw.Details.Words), wordsCorrectAnswer(raw.Details.Words)
	case "dndQuestion":
		return matchPairs(raw.UserAnswerNode.Matches, raw.Objects, raw.Destinations, matchModeObjectDestination), matchPairs(raw.Matches, raw.Objects, raw.Destinations, matchModeObjectDestination)
	case "numericQuestion", "numericSurveyQuestion":
		return clean(raw.UserAnswerAttr), numericCorrectAnswer(raw)
	default:
		if raw.UserAnswerAttr != "" {
			return clean(raw.UserAnswerAttr), ""
		}
		if raw.UserAnswerNode.Text != "" {
			return clean(raw.UserAnswerNode.Text), ""
		}
		return "", ""
	}
}

func answerByIndex(answers []answerXML, indexValue string) string {
	index, ok := parseInt(indexValue)
	if !ok || index < 0 || index >= len(answers) {
		return ""
	}
	return clean(answerText(answers[index]))
}

func selectedAnswers(answers []answerXML) string {
	var out []string
	for _, answer := range answers {
		if parseBool(answer.Selected) {
			out = append(out, answerText(answer))
		}
	}
	return strings.Join(cleanStrings(out), "; ")
}

func correctAnswers(answers []answerXML) string {
	var out []string
	for _, answer := range answers {
		if parseBool(answer.Correct) {
			out = append(out, answerText(answer))
		}
	}
	return strings.Join(cleanStrings(out), "; ")
}

func answerText(answer answerXML) string {
	text := clean(answer.Text.Text)
	if text == "" {
		text = clean(answer.CharData)
	}
	custom := clean(answer.CustomAnswer)
	if custom == "" {
		return text
	}
	if text == "" {
		return custom
	}
	return text + " " + custom
}

type matchMode int

const (
	matchModePremiseResponse matchMode = iota
	matchModeObjectDestination
)

func matchPairs(matches []matchXML, left []richTextXML, right []richTextXML, mode matchMode) string {
	var out []string
	for _, p := range matchPairList(matches, left, right, mode) {
		out = append(out, p[0]+" - "+p[1])
	}
	return strings.Join(cleanStrings(out), "; ")
}

// matchPairList resolves match indexes into (left, right) text pairs ordered by left index.
func matchPairList(matches []matchXML, left []richTextXML, right []richTextXML, mode matchMode) [][2]string {
	if len(matches) == 0 {
		return nil
	}

	type pair struct {
		leftIndex  int
		rightIndex int
	}
	var pairs []pair
	for _, match := range matches {
		var leftValue, rightValue string
		if mode == matchModeObjectDestination {
			leftValue = match.ObjectIndex
			rightValue = match.DestinationIndex
		} else {
			leftValue = match.PremiseIndex
			rightValue = match.ResponseIndex
		}
		leftIndex, leftOK := parseInt(leftValue)
		rightIndex, rightOK := parseInt(rightValue)
		if leftOK && rightOK {
			pairs = append(pairs, pair{leftIndex: leftIndex, rightIndex: rightIndex})
		}
	}
	sort.SliceStable(pairs, func(i, j int) bool { return pairs[i].leftIndex < pairs[j].leftIndex })

	var out [][2]string
	for _, pair := range pairs {
		if pair.leftIndex >= 0 && pair.leftIndex < len(left) && pair.rightIndex >= 0 && pair.rightIndex < len(right) {
			out = append(out, [2]string{clean(left[pair.leftIndex].Text), clean(right[pair.rightIndex].Text)})
		}
	}
	return out
}

func sequenceUserAnswer(answers []answerXML) string {
	return numbered(sequenceUserItems(answers))
}

// sequenceUserItems returns the sequence items ordered by the student's chosen position.
func sequenceUserItems(answers []answerXML) []sequenceItem {
	var items []sequenceItem
	for index, answer := range answers {
		position, ok := parseInt(answer.UserDefinedPosition)
		if !ok {
			position = index
		}
		items = append(items, sequenceItem{position: position, text: answerText(answer)})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].position < items[j].position })
	return items
}

func sequenceCorrectAnswer(answers []answerXML) string {
	var items []sequenceItem
	for index, answer := range answers {
		position, ok := parseInt(answer.OriginalIndex)
		if !ok {
			position = index
		}
		items = append(items, sequenceItem{position: position, text: answerText(answer)})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].position < items[j].position })
	return numbered(items)
}

type sequenceItem struct {
	position int
	text     string
}

func numbered(items []sequenceItem) string {
	var out []string
	for i, item := range items {
		out = append(out, fmt.Sprintf("%d. %s", i+1, clean(item.text)))
	}
	return strings.Join(cleanStrings(out), "; ")
}

func blanksUserAnswer(blanks []blankXML) string {
	var out []string
	for _, blank := range blanks {
		answer := clean(blank.UserAnswer)
		if answer == "" {
			answer = "______"
		}
		out = append(out, answer)
	}
	return strings.Join(out, "; ")
}

func blanksCorrectAnswer(blanks []blankXML) string {
	var out []string
	for _, blank := range blanks {
		out = append(out, strings.Join(cleanStrings(blank.Answers), ", "))
	}
	return strings.Join(cleanStrings(out), "; ")
}

func blanksChoiceUserAnswer(blanks []blankXML) string {
	var out []string
	for _, blank := range blanks {
		answer := answerStringByIndex(blank.Answers, blank.UserAnswerIndex)
		if answer == "" {
			answer = "______"
		}
		out = append(out, answer)
	}
	return strings.Join(out, "; ")
}

func blanksChoiceCorrectAnswer(blanks []blankXML) string {
	var out []string
	for _, blank := range blanks {
		out = append(out, answerStringByIndex(blank.Answers, blank.CorrectAnswerIndex))
	}
	return strings.Join(cleanStrings(out), "; ")
}

func answerStringByIndex(answers []string, indexValue string) string {
	index, ok := parseInt(indexValue)
	if !ok || index < 0 || index >= len(answers) {
		return ""
	}
	return clean(answers[index])
}

// In current WordBank reports the blank body is the expected display text. The
// correct attribute states whether the participant's placement was correct.
func wordBankBlankCorrectAnswers(blanks []blankXML) string {
	out := make([]string, len(blanks))
	for i, blank := range blanks {
		out[i] = clean(blank.Value)
	}
	return strings.Join(out, "; ")
}

func wordsUserAnswer(words []wordXML) string {
	var out []string
	for _, word := range words {
		answer := clean(word.UserAnswer)
		if answer == "" {
			answer = "______"
		}
		out = append(out, answer)
	}
	return strings.Join(out, "; ")
}

func wordsCorrectAnswer(words []wordXML) string {
	var out []string
	for _, word := range words {
		if parseBool(word.Correct) || clean(word.Value) != "" {
			out = append(out, clean(word.Value))
		}
	}
	return strings.Join(cleanStrings(out), "; ")
}

func numericCorrectAnswer(raw rawQuestionXML) string {
	var out []string
	for _, answer := range raw.Answers.List {
		if text := answerText(answer); text != "" {
			out = append(out, text)
		}
	}
	return strings.Join(cleanStrings(out), ", ")
}

func cleanStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if cleaned := clean(value); cleaned != "" {
			out = append(out, cleaned)
		}
	}
	return out
}

func clean(value string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
}

func parseBool(value string) bool {
	return strings.EqualFold(strings.TrimSpace(value), "true") || strings.TrimSpace(value) == "1"
}

func parseFloat(value string) (float64, bool) {
	if strings.TrimSpace(value) == "" {
		return 0, false
	}
	parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	return parsed, err == nil
}

func parseInt(value string) (int, bool) {
	if strings.TrimSpace(value) == "" {
		return 0, false
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	return parsed, err == nil
}
