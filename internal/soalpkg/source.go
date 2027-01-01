package soalpkg

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/saroel01/aether-cbt/internal/crafter"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/soal"
)

// entryIspring is the page an iSpring export starts with. It holds the questions.
const entryIspring = "index.html"

// source is the file with the questions of a package: an iSpring export or a quiz made in
// Aether Quiz Crafter. Everything that depends on the program is asked here.
type source struct {
	html []byte          // iSpring
	quiz *crafter.Source // Crafter
}

// File returns one file of a package by its name.
type File func(name string) ([]byte, error)

func inFolder(dir string) File {
	return func(name string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, name)) }
}

func open(file File) (*source, error) {
	html, err := file(entryIspring)
	if err == nil {
		return &source{html: html}, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		quiz, crafterErr := crafter.Read(file)
		if crafterErr == nil {
			return &source{quiz: quiz}, nil
		}
		if _, missing := file(crafter.Entry); !errors.Is(missing, os.ErrNotExist) {
			return nil, crafterErr
		}
	}
	return nil, fmt.Errorf("soalpkg: read package entry: %w", err)
}

// MadeInCrafter tells by the entry of a stored package which program made it.
func MadeInCrafter(entryPath string) bool { return entryPath == crafter.Entry }

func (s *source) entry() string {
	if s.quiz != nil {
		return crafter.Entry
	}
	return entryIspring
}

func (s *source) document() (*soal.Document, error) {
	if s.quiz != nil {
		return s.quiz.Document(), nil
	}
	doc, _, err := ispring.ReadDocument(s.html)
	return doc, err
}

// key reads the answer key. essayPoints are the maxima teachers entered here, for essays that
// iSpring exported without any.
func (s *source) key(essayPoints map[string]float64) (*ispring.AnswerKey, error) {
	if s.quiz != nil {
		return s.quiz.Key(s.quiz.Document()), nil
	}
	return ispring.ExtractAnswerKeyWith(s.html, essayPoints)
}

// ReadKey reads the answer key of a package and names its entry file.
func ReadKey(file File, essayPoints map[string]float64) (*ispring.AnswerKey, string, error) {
	s, err := open(file)
	if err != nil {
		return nil, "", err
	}
	key, err := s.key(essayPoints)
	return key, s.entry(), err
}

// ReadStoredKey reads the answer key of an extracted package.
func ReadStoredKey(packageDir string, essayPoints map[string]float64) (*ispring.AnswerKey, error) {
	key, _, err := ReadKey(inFolder(packageDir), essayPoints)
	return key, err
}
