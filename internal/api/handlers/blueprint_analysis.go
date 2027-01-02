package handlers

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/saroel01/aether-cbt/internal/blueprint"
)

// One bounded query for the already verified banks in this snapshot. A legacy
// result, changed key, stale template or similarly named package has no match.
func attachBlueprints(ctx context.Context, tx *sql.Tx, tenantID int, banks map[int]*responseBank, revisions map[int]string) error {
	selection, err := json.Marshal(revisions)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT b.package_id,b.labels FROM json_each(?) s
 JOIN question_blueprint b ON b.package_id=CAST(s.key AS INTEGER) AND b.revision=s.value
 WHERE b.tenant_id=?`, string(selection), tenantID)
	if err != nil {
		return err
	}
	defer rows.Close()
	total := 0
	for rows.Next() {
		var pkg int
		var data string
		if err := rows.Scan(&pkg, &data); err != nil {
			return err
		}
		total += len(data)
		if total > maxAnalysisKeyBytes {
			return errAnalysisLimit
		}
		var labels map[string]blueprint.Record
		if json.Unmarshal([]byte(data), &labels) != nil {
			continue
		}
		for id, l := range labels {
			if item := banks[pkg].items[id]; item != nil {
				item.Labels, item.Decision = l.Labels, l.Decision
			}
		}
	}
	return rows.Err()
}

type tpCoverage struct {
	PackageID     int    `json:"soal_package_id"`
	TP            string `json:"tp"`
	Mapped        int    `json:"mapped_questions"`
	Observed      int    `json:"observed_questions"`
	Presentations int    `json:"presentations"`
	Complete      bool   `json:"bank_complete"`
}

// Count questions and presentations, not distinct pupils. For incomplete pools
// or restricted access never imply that unseen questions have been counted.
func coverageByTP(items []*responseItem, includeUnseen bool) []tpCoverage {
	type key struct {
		pkg int
		tp  string
	}
	index := map[key]int{}
	var out []tpCoverage
	for _, item := range items {
		if item.TP == "" || item.BankPosition <= 0 {
			continue
		}
		k := key{item.PackageID, item.TP}
		i, ok := index[k]
		if !ok {
			i = len(out)
			out = append(out, tpCoverage{PackageID: k.pkg, TP: k.tp, Complete: includeUnseen && item.NotDrawn != nil})
			index[k] = i
		}
		out[i].Mapped++
		if item.Total > 0 {
			out[i].Observed++
		}
		out[i].Presentations += item.Total
	}
	return out
}
