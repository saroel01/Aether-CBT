// Package crafter reads the ZIP that Aether Quiz Crafter makes for this application: the whole
// quiz with its key. Everything a student sees passes through Document, which holds no key.
//
// The folders quiz, presentation and preview are copies of Crafter's own code, so that an
// answer is worth the same in both applications; see scripts/copycrafter.
package crafter

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/saroel01/aether-cbt/internal/crafter/quiz"
)

// Entry is the file that holds the quiz. A package with it comes from Crafter.
const Entry = "quiz.json"

const (
	manifestFile = "manifest.json"
	format       = "aether-quiz"
	kind         = "cbtImport"
	major        = "1."
	// Rules names how answers are scored. Every stored key carries it.
	Rules = "crafter-1"
	// maxQuiz is the largest quiz.json or manifest that is read; media has files of its own.
	maxQuiz = 32 << 20
)

// known lists the abilities a quiz may ask for that this version has.
var known = []string{
	"scale-1",   // questions without a mark inside a marked quiz
	"ability-1", // how far a student can go, instead of a score
	"steps-1",   // practice: one question at a time, with tries, branches or time of its own
}

var (
	// ErrDamaged means that the ZIP is not what Crafter wrote.
	ErrDamaged = errors.New("crafter: package is damaged or incomplete")
	// ErrUpdate means that the quiz needs a newer version of this application.
	ErrUpdate = errors.New("crafter: package needs a newer version of this application")
)

// Manifest is what the package says about itself.
type Manifest struct {
	Format    string   `json:"format"`
	Kind      string   `json:"kind"`
	Version   string   `json:"schemaVersion"`
	Rules     string   `json:"rules"`
	Features  []string `json:"requiredFeatures"`
	PackageID string   `json:"packageId"` // the same for the same questions, answers and media
	QuizID    string   `json:"quizId"`
	Revision  string   `json:"revisionId"`
	Title     string   `json:"title"`
	Entry     string   `json:"entry"`
	Files     []File   `json:"files"`
}

type File struct {
	Path      string `json:"path"`
	Bytes     int64  `json:"bytes"`
	MediaType string `json:"mediaType"`
	SHA256    string `json:"sha256"`
}

// Source is an opened package.
type Source struct {
	Manifest Manifest
	Draft    quiz.Draft
}

var extensions = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "audio/wav": ".wav", "audio/mpeg": ".mp3", "video/mp4": ".mp4", "video/webm": ".webm"}

func mediaPath(a quiz.Asset) string { return "media/" + a.Digest + extensions[a.MediaType] }

// Open reads the quiz of an extracted package.
func Open(dir string) (*Source, error) { return Read(Folder(dir)) }

// Folder reads the files of an extracted package. A quiz far larger than any real one is
// refused before it fills the memory.
func Folder(dir string) func(name string) ([]byte, error) {
	return func(name string) ([]byte, error) {
		full := filepath.Join(dir, name)
		if name == Entry || name == manifestFile {
			if info, err := os.Stat(full); err != nil {
				return nil, err
			} else if info.Size() > maxQuiz {
				return nil, fmt.Errorf("%w: %s has %d bytes", ErrDamaged, name, info.Size())
			}
		}
		return os.ReadFile(full)
	}
}

// Read reads the quiz through file, which returns one file of the package.
func Read(file func(name string) ([]byte, error)) (*Source, error) {
	head, err := file(manifestFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: no %s", ErrDamaged, manifestFile)
	} else if err != nil {
		return nil, fmt.Errorf("crafter: read package: %w", err)
	}
	s := &Source{}
	m := &s.Manifest
	if err := json.Unmarshal(head, m); err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrDamaged, manifestFile, err)
	}
	if m.Format != format || m.Kind != kind {
		return nil, fmt.Errorf("%w: format %q, kind %q", ErrDamaged, m.Format, m.Kind)
	}
	if !strings.HasPrefix(m.Version, major) || m.Rules != Rules {
		return nil, fmt.Errorf("%w: version %q, rules %q", ErrUpdate, m.Version, m.Rules)
	}
	for _, f := range m.Features {
		if !slices.Contains(known, f) {
			return nil, fmt.Errorf("%w: %s", ErrUpdate, f)
		}
	}
	at := slices.IndexFunc(m.Files, func(f File) bool { return f.Path == Entry })
	if m.Entry != Entry || at < 0 {
		return nil, fmt.Errorf("%w: entry %q", ErrDamaged, m.Entry)
	}
	raw, err := file(Entry)
	if err != nil {
		return nil, fmt.Errorf("crafter: read package: %w", err)
	}
	if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != m.Files[at].SHA256 {
		return nil, fmt.Errorf("%w: %s was changed", ErrDamaged, Entry)
	}
	// The quiz is as Crafter wrote it, so a field that is unknown here belongs to a newer one.
	// Leaving it out without a word could change what a question asks.
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s.Draft); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUpdate, err)
	}
	if err := quiz.Validate(s.Draft); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUpdate, err)
	}
	if s.Draft.QuizID != m.QuizID || s.Draft.Play == nil || s.Draft.Flow == nil {
		return nil, fmt.Errorf("%w: quiz and manifest disagree", ErrDamaged)
	}
	s.dropPrinted()
	return s, nil
}

// dropPrinted forgets what the teacher wrote for the printed exam only, in place of a recording.
// It may say what students have to hear, so nothing below this may pass it on.
func (s *Source) dropPrinted() {
	clear := func(c quiz.Content) {
		quiz.Walk(c, func(n quiz.Node) {
			if n.Media != nil {
				n.Media.PaperText = ""
			}
		})
	}
	for _, q := range s.Draft.Items {
		for _, f := range quiz.VisitContents(q) {
			clear(*f.Body)
		}
	}
	for i := range s.Draft.Passages {
		clear(s.Draft.Passages[i].Body)
	}
}

// Verify compares every file with the manifest. Once a package is stored its files never
// change, so this happens on upload only.
func (s *Source) Verify(dir string) error {
	listed := map[string]bool{}
	for _, f := range s.Manifest.Files {
		if f.Path != path.Clean(f.Path) || !filepath.IsLocal(filepath.FromSlash(f.Path)) || listed[f.Path] {
			return fmt.Errorf("%w: path %q", ErrDamaged, f.Path)
		}
		listed[f.Path] = true
		size, sum, err := digest(filepath.Join(dir, filepath.FromSlash(f.Path)))
		if errors.Is(err, os.ErrNotExist) || err == nil && (size != f.Bytes || sum != f.SHA256) {
			return fmt.Errorf("%w: %s", ErrDamaged, f.Path)
		} else if err != nil {
			return fmt.Errorf("crafter: read package: %w", err)
		}
	}
	for _, a := range s.Draft.Assets {
		if extensions[a.MediaType] == "" {
			return fmt.Errorf("%w: media type %q", ErrUpdate, a.MediaType)
		}
		if i := slices.IndexFunc(s.Manifest.Files, func(f File) bool { return f.Path == mediaPath(a) }); i < 0 || s.Manifest.Files[i].SHA256 != a.Digest {
			return fmt.Errorf("%w: %s", ErrDamaged, mediaPath(a))
		}
	}
	return nil
}

func digest(name string) (int64, string, error) {
	f, err := os.Open(name)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return n, hex.EncodeToString(h.Sum(nil)), err
}
