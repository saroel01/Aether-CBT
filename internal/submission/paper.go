package submission

import (
	"context"
	cryptorand "crypto/rand"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"

	"github.com/saroel01/aether-cbt/internal/soal"
)

// ErrNoPaper means that an attempt never received questions from the server.
var ErrNoPaper = errors.New("submission: attempt has no paper")

// PaperOwner is the attempt a paper belongs to.
type PaperOwner struct {
	AttemptID                      string
	TenantID, PesertaID, PackageID int
	SessionID                      int // students of one session share the packages evenly
}

// EnsurePaper returns the paper of an attempt and draws one on the first call. Reloading,
// logging in again and moving to another device all return the same paper.
func EnsurePaper(ctx context.Context, database *sql.DB, owner PaperOwner, doc *soal.Document) (*soal.Paper, error) {
	paper, _, err := readPaper(ctx, database, owner.AttemptID)
	if !errors.Is(err, ErrNoPaper) {
		return paper, err
	}
	if len(doc.Packs) > 1 {
		// A whole class presses Start at once; each must see what the one before received.
		drawing.Lock()
		defer drawing.Unlock()
	}
	paper, err = draw(ctx, database, owner, doc)
	if err != nil {
		return nil, err
	}
	if doc.Steps != nil {
		paper.Steps = &soal.StepMarks{} // nothing of it may be seen yet
	}
	raw, err := json.Marshal(paper)
	if err != nil {
		return nil, err
	}
	// Two requests at once keep the first paper.
	if _, err := database.ExecContext(ctx, `INSERT INTO exam_paper(attempt_id,tenant_id,peserta_id,package_id,paper,session_id,pack) VALUES(?,?,?,?,?,nullif(?,0),?) ON CONFLICT(attempt_id) DO NOTHING`,
		owner.AttemptID, owner.TenantID, owner.PesertaID, owner.PackageID, string(raw), owner.SessionID, paper.Pack); err != nil {
		return nil, fmt.Errorf("store paper: %w", err)
	}
	paper, _, err = readPaper(ctx, database, owner.AttemptID)
	return paper, err
}

var drawing sync.Mutex

// ErrPart means that the answers come from a page that shows another part of the test than the
// student is in. That page has to ask for its questions again.
var ErrPart = errors.New("submission: the page shows another part of the test")

// inPart checks that a page and the server agree about the part. Papers without parts have 0.
func inPart(ctx context.Context, q rowQuerier, attemptID string, part int) (*soal.Paper, error) {
	paper, _, err := readPaper(ctx, q, attemptID)
	if errors.Is(err, ErrNoPaper) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if paper.Part() != part {
		return nil, ErrPart
	}
	return paper, nil
}

// SamplePaper draws a paper that belongs to nobody, to show beforehand what students will see.
func SamplePaper(doc *soal.Document) (*soal.Paper, error) {
	switch {
	case doc.Arrange == nil:
		return soal.NewPaper(doc, rand.Perm), nil
	case len(doc.Packs) == 0:
		return doc.Arrange(0, fmt.Sprintf("%08x", rand.Uint32()))
	}
	return doc.Arrange(1, "")
}

func draw(ctx context.Context, database *sql.DB, owner PaperOwner, doc *soal.Document) (*soal.Paper, error) {
	var seed [16]byte
	if _, err := cryptorand.Read(seed[:]); err != nil {
		return nil, err
	}
	random := rand.New(rand.NewPCG(binary.LittleEndian.Uint64(seed[:8]), binary.LittleEndian.Uint64(seed[8:])))
	if doc.Arrange == nil {
		return soal.NewPaper(doc, random.Perm), nil
	}
	if len(doc.Packs) == 0 {
		return doc.Arrange(0, fmt.Sprintf("%08x", random.Uint32()))
	}
	// A package this student had before, for example before a makeup exam, comes last.
	const had = 1 << 30
	used := make([]int, len(doc.Packs)+1)
	rows, err := database.QueryContext(ctx, `SELECT pack,sum(session_id IS ?1)+?4*max(peserta_id=?3) FROM exam_paper
 WHERE package_id=?2 AND pack>0 AND (session_id=?1 OR peserta_id=?3) GROUP BY pack`, owner.SessionID, owner.PackageID, owner.PesertaID, had)
	if err != nil {
		return nil, fmt.Errorf("count packages: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var pack, n int
		if err := rows.Scan(&pack, &n); err != nil {
			return nil, err
		}
		if pack <= len(doc.Packs) {
			used[pack] = n
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// The first of a random order with the lowest count, so that neighbours cannot guess.
	pack := 0
	for _, i := range random.Perm(len(doc.Packs)) {
		if pack == 0 || used[i+1] < used[pack] {
			pack = i + 1
		}
	}
	return doc.Arrange(pack, "")
}

func readPaper(ctx context.Context, database rowQuerier, attemptID string) (*soal.Paper, int, error) {
	var raw string
	var packageID int
	err := database.QueryRowContext(ctx, `SELECT paper,package_id FROM exam_paper WHERE attempt_id=?`, attemptID).Scan(&raw, &packageID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, ErrNoPaper
	}
	if err != nil {
		return nil, 0, fmt.Errorf("read paper: %w", err)
	}
	var paper soal.Paper
	if err := json.Unmarshal([]byte(raw), &paper); err != nil {
		return nil, 0, fmt.Errorf("read paper: %w", err)
	}
	return &paper, packageID, nil
}

// SubmittedPaper is the paper behind an attempt token, with where its package lies.
type SubmittedPaper struct {
	Paper       *soal.Paper
	TenantSlug  string
	PackageUUID string
	AttemptID   string
}

// PaperByToken finds the paper for a submission. The attempt may have been closed already,
// for example when answers arrive after the invigilator ended the exam.
func PaperByToken(ctx context.Context, database *sql.DB, attemptToken string) (*SubmittedPaper, error) {
	var attemptID string
	err := database.QueryRowContext(ctx, `SELECT attempt_id FROM (
 SELECT attempt_id,0 AS age FROM cek_login WHERE attempt_token=?1
 UNION ALL SELECT attempt_id,1 FROM cek_login_history WHERE attempt_token=?1
 UNION ALL SELECT attempt_id,2 FROM submission_intake WHERE attempt_token=?1
) WHERE COALESCE(attempt_id,'')<>'' ORDER BY age LIMIT 1`, attemptToken).Scan(&attemptID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAttemptNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find attempt: %w", err)
	}
	paper, packageID, err := readPaper(ctx, database, attemptID)
	if err != nil {
		return nil, err
	}
	out := &SubmittedPaper{Paper: paper, AttemptID: attemptID}
	if err := database.QueryRowContext(ctx, `SELECT p.package_uuid,t.slug FROM soal_package p JOIN tenants t ON t.id=p.tenant_id WHERE p.id=?`, packageID).
		Scan(&out.PackageUUID, &out.TenantSlug); err != nil {
		return nil, fmt.Errorf("find package of paper: %w", err)
	}
	return out, nil
}
