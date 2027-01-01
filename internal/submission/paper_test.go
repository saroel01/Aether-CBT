package submission_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/saroel01/aether-cbt/internal/soal"
	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/testutil"
)

// A class that starts at the same moment shares the packages of a quiz evenly, and every
// session counts for itself.
func TestPackagesAreSharedEvenly(t *testing.T) {
	d, cleanup := testutil.NewMigratedDB(t)
	defer cleanup()
	testutil.SeedKelas(t, d, 1, 1, "X")
	testutil.SeedRuang(t, d, 1, 1, "A")
	testutil.SeedSoalPackage(t, d, 1, 1, "Soal", "u")
	doc := &soal.Document{Questions: []soal.Question{{ID: "a"}}, Packs: []string{"Paket A", "Paket B", "Paket C"},
		Arrange: func(pack int, code string) (*soal.Paper, error) {
			if pack < 1 || pack > 3 || code != "" {
				return nil, fmt.Errorf("package %d, code %q", pack, code)
			}
			return &soal.Paper{Version: 1, Pack: pack, Items: []soal.PaperItem{{}}}, nil
		}}
	for n := 1; n <= 64; n++ {
		testutil.SeedPeserta(t, d, n, 1, 1, 1, fmt.Sprintf("S-%d", n), "Siswa")
	}
	for session := 1; session <= 2; session++ {
		type drawn struct {
			pack int
			err  error
		}
		got := make(chan drawn)
		owner := func(n int) submission.PaperOwner {
			return submission.PaperOwner{AttemptID: fmt.Sprintf("att-%d-%d", session, n), TenantID: 1, PesertaID: n + 32*(session-1), PackageID: 1, SessionID: session}
		}
		for n := 1; n <= 32; n++ {
			go func() {
				paper, err := submission.EnsurePaper(t.Context(), d, owner(n), doc)
				if err != nil {
					got <- drawn{err: err}
					return
				}
				got <- drawn{pack: paper.Pack}
			}()
		}
		used := make([]int, 4)
		for range 32 {
			g := <-got
			if g.err != nil {
				t.Fatal(g.err)
			}
			used[g.pack]++
		}
		if slices.Sort(used); !slices.Equal(used, []int{0, 10, 11, 11}) {
			t.Fatalf("session %d: %v", session, used)
		}
		first, err := submission.EnsurePaper(t.Context(), d, owner(1), doc)
		if err != nil {
			t.Fatal(err)
		}
		again, err := submission.EnsurePaper(t.Context(), d, owner(1), doc)
		if err != nil || again.Pack != first.Pack {
			t.Fatal("reloading changed the package", err)
		}
	}
	// A makeup exam has a session of its own. Nobody gets the package they had before.
	for n := 1; n <= 32; n++ {
		var before int
		if err := d.QueryRow(`SELECT pack FROM exam_paper WHERE peserta_id=? AND session_id=1`, n).Scan(&before); err != nil {
			t.Fatal(err)
		}
		paper, err := submission.EnsurePaper(t.Context(), d, submission.PaperOwner{AttemptID: fmt.Sprintf("makeup-%d", n), TenantID: 1, PesertaID: n, PackageID: 1, SessionID: 3}, doc)
		if err != nil || paper.Pack == before {
			t.Fatalf("student %d had package %d and gets %v (%v)", n, before, paper, err)
		}
	}
}
