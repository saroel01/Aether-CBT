package crafter

import (
	"encoding/json"
	"regexp"
	"strconv"

	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/soal"
)

// Content lists the questions with points as a teacher reads them, with their key.
func (s *Source) Content() []ispring.ContentQuestion {
	doc := s.Document()
	key := s.Key(doc)
	items := map[string]*quiz.Question{}
	for _, q := range s.Draft.Items {
		items[q.ID] = q
	}
	digests, paths := s.digests(), map[string]string{}
	for _, a := range s.Draft.Assets {
		paths[a.ID] = mediaPath(a)
	}
	var out []ispring.ContentQuestion
	for i := range doc.Questions {
		q := &doc.Questions[i]
		kq, scored := key.Question(q.ID)
		if !scored {
			continue
		}
		src := items[q.ID]
		c := ispring.ContentQuestion{ID: q.ID, Position: len(out) + 1, Type: ispring.ResultType(kq.Type), Group: q.Group, Text: q.Plain,
			Points: q.Points, Images: pictures(src.Prompt, paths), Pairs: kq.Pairs, Meaning: s.meaning(src, digests)}
		for _, n := range flatten(src) {
			if text := plain(quiz.Content{Blocks: []quiz.Node{n}}); text != "" {
				c.Paragraphs = append(c.Paragraphs, text)
			}
		}
		switch q.Type {
		case soal.TypeSingle, soal.TypeTrueFalse, soal.TypeMultiple:
			right := map[string]bool{}
			for _, name := range kq.Correct {
				right[name] = true
			}
			for n, o := range q.Options {
				c.Choices = append(c.Choices, ispring.ContentChoice{Text: o.Label, Images: pictures(src.Options[n].Body, paths), Correct: right[o.Label]})
			}
		case soal.TypeOrder:
			c.Order = kq.Correct
		}
		out = append(out, c)
	}
	return out
}

func (s *Source) digests() map[string]string {
	out := map[string]string{}
	for _, a := range s.Draft.Assets {
		out[a.ID] = a.Digest
	}
	return out
}

func pictures(c quiz.Content, paths map[string]string) (out []string) {
	quiz.Walk(c, func(n quiz.Node) {
		if n.Image != nil {
			out = append(out, paths[n.Image.AssetID])
		}
	})
	return out
}

var identity = regexp.MustCompile(`"[0-9a-f]{32}"`)

// meaning is what a question asks and how it is scored, without how it is laid out and without
// its identities, which a copied question gets anew.
func (s *Source) meaning(src *quiz.Question, digests map[string]string) string {
	q := *src
	q.Slide, q.Design, q.Paper, q.Tags, q.Migration, q.MigrationScore, q.Passage = nil, nil, nil, nil, nil, "", ""
	q.Max = s.Draft.EffectiveMax(src)
	q.Prompt = quiz.Content{ID: q.Prompt.ID, Blocks: flatten(src)}
	var passage *quiz.Content
	if p := s.Draft.PassageOf(src); p != nil {
		passage = &p.Body
	}
	rule := s.Draft.Flow.Effective(src.ID)
	raw, err := json.Marshal([]any{q, passage, rule.Penalty, rule.RetryPenalty, rule.Tries, rule.NoLimit, s.Draft.Style()})
	if err != nil {
		return src.ID
	}
	seen := map[string]string{}
	return string(identity.ReplaceAllFunc(raw, func(id []byte) []byte {
		key := string(id[1 : len(id)-1])
		if d := digests[key]; d != "" {
			return []byte(`"` + d + `"`)
		}
		if seen[key] == "" {
			seen[key] = strconv.Itoa(len(seen) + 1)
		}
		return []byte(`"` + seen[key] + `"`)
	}))
}
