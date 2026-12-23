package soalpkg

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/soal"
)

// Packages never change on disk: a replacement gets a new folder. Reading one takes a few
// hundred milliseconds, too long to repeat when a whole school opens an exam at once.
var documents = struct {
	sync.Mutex
	byDir map[string]*documentEntry
	order []string
}{byDir: map[string]*documentEntry{}}

type documentEntry struct {
	once sync.Once
	doc  *soal.Document
	err  error
}

const maxDocuments = 24

// LoadDocument reads the questions of a stored package. The result is shared: do not
// change it.
func LoadDocument(packageDir string) (*soal.Document, error) {
	dir := filepath.Clean(packageDir)
	documents.Lock()
	entry := documents.byDir[dir]
	if entry == nil {
		entry = &documentEntry{}
		documents.byDir[dir] = entry
		documents.order = append(documents.order, dir)
		if len(documents.order) > maxDocuments {
			delete(documents.byDir, documents.order[0])
			documents.order = documents.order[1:]
		}
	}
	documents.Unlock()
	entry.once.Do(func() { entry.doc, entry.err = readDocument(dir) })
	if entry.err != nil {
		// A folder that was unreadable once may be fine later, for example after a restore.
		documents.Lock()
		if documents.byDir[dir] == entry {
			delete(documents.byDir, dir)
			for i, d := range documents.order {
				if d == dir {
					documents.order = append(documents.order[:i], documents.order[i+1:]...)
					break
				}
			}
		}
		documents.Unlock()
	}
	return entry.doc, entry.err
}

func readDocument(dir string) (*soal.Document, error) {
	html, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		return nil, fmt.Errorf("soalpkg: read package entry: %w", err)
	}
	doc, _, err := ispring.ReadDocument(html)
	return doc, err
}
