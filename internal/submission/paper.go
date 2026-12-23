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

	"github.com/saroel01/aether-cbt/internal/soal"
)

// ErrNoPaper means that an attempt never received questions from the server.
var ErrNoPaper = errors.New("submission: attempt has no paper")

// PaperOwner is the attempt a paper belongs to.
type PaperOwner struct {
	AttemptID                      string
	TenantID, PesertaID, PackageID int
}

// EnsurePaper returns the paper of an attempt and draws one on the first call. Reloading,
// logging in again and moving to another device all return the same paper.
func EnsurePaper(ctx context.Context, database *sql.DB, owner PaperOwner, doc *soal.Document) (*soal.Paper, error) {
	paper, _, err := readPaper(ctx, database, owner.AttemptID)
	if !errors.Is(err, ErrNoPaper) {
		return paper, err
	}
	var seed [16]byte
	if _, err := cryptorand.Read(seed[:]); err != nil {
		return nil, err
	}
	random := rand.New(rand.NewPCG(binary.LittleEndian.Uint64(seed[:8]), binary.LittleEndian.Uint64(seed[8:])))
	raw, err := json.Marshal(soal.NewPaper(doc, random.Perm))
	if err != nil {
		return nil, err
	}
	// Two requests at once keep the first paper.
	if _, err := database.ExecContext(ctx, `INSERT INTO exam_paper(attempt_id,tenant_id,peserta_id,package_id,paper) VALUES(?,?,?,?,?) ON CONFLICT(attempt_id) DO NOTHING`,
		owner.AttemptID, owner.TenantID, owner.PesertaID, owner.PackageID, string(raw)); err != nil {
		return nil, fmt.Errorf("store paper: %w", err)
	}
	paper, _, err = readPaper(ctx, database, owner.AttemptID)
	return paper, err
}

func readPaper(ctx context.Context, database *sql.DB, attemptID string) (*soal.Paper, int, error) {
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
	out := &SubmittedPaper{Paper: paper}
	if err := database.QueryRowContext(ctx, `SELECT p.package_uuid,t.slug FROM soal_package p JOIN tenants t ON t.id=p.tenant_id WHERE p.id=?`, packageID).
		Scan(&out.PackageUUID, &out.TenantSlug); err != nil {
		return nil, fmt.Errorf("find package of paper: %w", err)
	}
	return out, nil
}
