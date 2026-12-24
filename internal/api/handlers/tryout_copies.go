package handlers

import (
	"context"
	"database/sql"
	"errors"

	"github.com/saroel01/aether-cbt/internal/db"
)

// The sections of a sequential tryout are not the subjects teachers teach: a mathematics
// teacher writes "Pengetahuan Kuantitatif". Their questions stay with their own subject and
// classes, and the section gets a copy.

// copyPackages copies the files of the questions that belong to another subject or other
// classes than their section. A copy made before is used again while nothing changed.
func (in *tryoutInput) copyPackages(ctx context.Context, tenant int) error {
	if !in.Sequential || len(in.Parts) > tryoutMaxParts {
		return nil
	}
	for i := range in.Parts {
		p := &in.Parts[i]
		if err := p.findSubject(ctx, db.DB, tenant, i+1); err != nil {
			return err
		}
		otherSubject, otherClass, err := p.packageFit(ctx, db.DB, tenant, in.ClassIDs)
		var refusal *quizRefusal
		if errors.As(err, &refusal) || err == nil && !otherSubject && !otherClass {
			continue // The check when saving tells what is wrong, unless the part has begun.
		}
		if err != nil {
			return err
		}
		var known int
		err = db.DB.QueryRowContext(ctx, `SELECT c.id FROM soal_package c JOIN soal_package o ON o.id=c.salinan_dari
 WHERE o.id=? AND c.nama=o.nama||' ('||?||')' AND c.answer_key IS o.answer_key AND c.deleted_at IS NULL
 AND NOT EXISTS(SELECT 1 FROM teaching_package tp WHERE tp.package_id=c.id) ORDER BY c.id DESC LIMIT 1`, p.PackageID, p.subject).Scan(&known)
		if err == nil {
			p.PackageID = known
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if p.copied, err = copyPackageFiles(ctx, tenant, p.PackageID); err != nil {
			return err
		}
	}
	return nil
}

func (in *tryoutInput) insertCopies(ctx context.Context, tx *sql.Tx) error {
	for i := range in.Parts {
		p := &in.Parts[i]
		if p.copied == nil || p.fixed {
			continue
		}
		var name string
		if err := tx.QueryRowContext(ctx, `SELECT nama FROM soal_package WHERE id=?`, p.copied.source).Scan(&name); err != nil {
			return err
		}
		pkg, err := p.copied.insert(ctx, tx, name+" ("+p.subject+")", nil)
		if err != nil {
			return err
		}
		p.PackageID = pkg.ID
	}
	return nil
}

// keepCopies follows a successful save.
func (in *tryoutInput) keepCopies() {
	for _, p := range in.Parts {
		if p.copied != nil && !p.fixed {
			p.copied.kept = true
		}
	}
}

func (in *tryoutInput) discardCopies() {
	for _, p := range in.Parts {
		p.copied.discard()
	}
}
