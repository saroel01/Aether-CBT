package ispring

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// ContentChoice is one answer option as a teacher sees it.
type ContentChoice struct {
	Text    string   `json:"text"`
	Images  []string `json:"images,omitempty"`
	Correct bool     `json:"correct"`
}

// ContentQuestion is the readable content of one scored question, in bank order. It holds
// the key, so it is only for people who may see the package before the exam.
type ContentQuestion struct {
	ID         string          `json:"question_id"`
	Position   int             `json:"bank_position"`
	Type       string          `json:"question_type"`
	Group      string          `json:"group_name"`
	Text       string          `json:"question_text"`
	Paragraphs []string        `json:"paragraphs"`
	Points     float64         `json:"points"`
	Images     []string        `json:"images,omitempty"`
	Choices    []ContentChoice `json:"choices,omitempty"`
	Pairs      [][2]string     `json:"pairs,omitempty"`
	Order      []string        `json:"order,omitempty"`

	body any // answer area without presentation, for comparison
	// Meaning replaces the signature for a question of another program.
	Meaning string `json:"-"`
}

// ReadContent lists the scored questions of an exported index.html. Images are
// package-relative paths ("data/images/...").
func ReadContent(indexHTML []byte) ([]ContentQuestion, error) {
	root, err := decodePlayerData(indexHTML)
	if err != nil {
		return nil, err
	}
	groups := jArr(jObj(jObj(root, "d"), "sl"), "g")
	if groups == nil {
		return nil, fmt.Errorf("ispring: player data has no question groups (d.sl.g)")
	}
	images := func(node any) []string {
		refs := map[string]bool{}
		collectRefs(node, refs)
		var out []string
		for _, ref := range sortedKeys(refs) {
			rel := strings.ReplaceAll(jStr(jObj(jObj(jObj(root, "rs"), "i"), ref), "s"), "\\", "/")
			if strings.HasPrefix(rel, "data/") {
				out = append(out, rel)
			}
		}
		return out
	}
	var out []ContentQuestion
	for _, g := range groups {
		gm, _ := g.(map[string]any)
		for _, s := range jArr(gm, "S") {
			sm, _ := s.(map[string]any)
			key, scored, _ := buildKeyQuestion(sm)
			if !scored {
				continue
			}
			q := ContentQuestion{ID: key.ID, Position: len(out) + 1, Group: clean(jStr(gm, "T")), Type: ResultType(key.Type),
				Text: key.Text, Points: key.Points, Pairs: key.Pairs}
			for _, p := range jArr(jObj(sm, "D"), "d") {
				if text, ok := p.(string); ok && clean(text) != "" {
					q.Paragraphs = append(q.Paragraphs, clean(text))
				}
			}
			content := jObj(sm, "C")
			prompt := map[string]any{}
			for k, v := range sm {
				if k != "C" {
					prompt[k] = v
				}
			}
			q.Images = images(prompt)
			q.body = plainNode(content, func(ref string) string {
				if found := images(ref); len(found) == 1 {
					return found[0]
				}
				return ref
			})
			switch key.Type {
			case KeyTypeMultipleChoice, KeyTypeTrueFalse, KeyTypeMultipleResponse:
				for _, c := range jArr(content, "chs") {
					cm, _ := c.(map[string]any)
					q.Choices = append(q.Choices, ContentChoice{Text: richText(jObj(cm, "t")), Images: images(c), Correct: jBool(cm, "c")})
				}
			case KeyTypeSequence:
				q.Order = key.Correct
			}
			out = append(out, q)
		}
	}
	return out, nil
}

// ResultType maps a player type ("MultipleChoice") to the name used in results.
func ResultType(kind string) string {
	if kind == "" {
		return ""
	}
	if kind == "DND" {
		return "dndQuestion"
	}
	return strings.ToLower(kind[:1]) + kind[1:] + "Question"
}

// Signature describes what a question asks and which answer is right. It leaves out
// iSpring's own IDs, fonts and layout, which change with every export, and names each
// picture through assetID so that a different picture gives a different signature.
func (q ContentQuestion) Signature(assetID func(rel string) string) string {
	if q.Meaning != "" {
		return q.Meaning
	}
	pictures := func(list []string) []string {
		out := make([]string, len(list))
		for i, rel := range list {
			out[i] = assetID(rel)
		}
		return sortedStrings(out)
	}
	var answers []string
	for _, c := range q.Choices {
		raw, _ := json.Marshal([]any{NormalizeText(c.Text), c.Correct, pictures(c.Images)})
		answers = append(answers, string(raw))
	}
	for _, p := range q.Pairs {
		raw, _ := json.Marshal([]string{NormalizeText(p[0]), NormalizeText(p[1])})
		answers = append(answers, string(raw))
	}
	answers = sortedStrings(answers) // options are shuffled on screen, so their order means nothing
	var rest any
	if q.Choices == nil {
		// Pictures in pairs, steps and less common types only appear in the answer area.
		rest = mapRefs(q.body, assetID)
	}
	raw, _ := json.Marshal([]any{q.Type, NormalizeText(q.Text), pictures(q.Images), answers, q.Order, rest})
	return string(raw)
}

// plainNode copies a player node without markup ("h", "a"), text formatting ("tf", "pf")
// and IDs ("i").
func plainNode(node any, image func(string) string) any {
	switch v := node.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, child := range v {
			switch k {
			case "h", "a", "tf", "pf":
				continue
			case "i":
				if ref, ok := child.(string); ok && !strings.HasPrefix(ref, "storage://") {
					continue
				}
			}
			if plain := plainNode(child, image); plain != nil {
				out[k] = plain
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case []any:
		out := make([]any, 0, len(v))
		for _, child := range v {
			out = append(out, plainNode(child, image))
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case string:
		if strings.HasPrefix(v, "storage://") {
			return imageRef(image(v))
		}
		return clean(v)
	}
	return node
}

type imageRef string

func mapRefs(node any, id func(string) string) any {
	switch v := node.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, child := range v {
			out[k] = mapRefs(child, id)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, child := range v {
			out[i] = mapRefs(child, id)
		}
		return out
	case imageRef:
		return id(string(v))
	}
	return node
}

func sortedKeys(set map[string]bool) []string {
	return slices.Sorted(maps.Keys(set))
}

func sortedStrings(list []string) []string {
	slices.Sort(list)
	return list
}
