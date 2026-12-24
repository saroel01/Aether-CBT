package handlers

import "slices"

// recapColumn is one column of the score recap. CSV and Excel share this list, so a new
// column never shifts one of them out of step.
type recapColumn struct {
	title string
	width float64 // Excel column width
	text  func(*recapRow) string
	// value is the Excel cell where it differs from the text, such as a real number.
	value func(*recapRow) any
	// csv is the CSV field where it differs from the text.
	csv func(*recapRow) string
	// typed marks text a person entered, which must never run as a spreadsheet formula.
	typed bool
}

func (c recapColumn) csvText(r *recapRow) string {
	if c.csv != nil {
		return c.csv(r)
	}
	if c.typed {
		return SanitizeFormulaField(c.text(r))
	}
	return c.text(r)
}

func (c recapColumn) cell(r *recapRow) any {
	if c.value != nil {
		return c.value(r)
	}
	if c.typed {
		return SanitizeFormulaField(c.text(r))
	}
	return c.text(r)
}

var recapColumns = []recapColumn{
	{title: "NO_ID", width: 16, typed: true, text: func(r *recapRow) string { return r.noID }},
	{title: "NAMA PESERTA", width: 26, typed: true, text: func(r *recapRow) string { return r.nama }},
	{title: "KELAS", width: 14, typed: true, text: func(r *recapRow) string { return r.kelas }},
	{title: "RUANG", width: 14, typed: true, text: func(r *recapRow) string { return r.ruang }},
	{title: "JENIS", width: 16, text: (*recapRow).kindLabel},
	{title: "NAMA UJIAN", width: 32, typed: true, text: func(r *recapRow) string { return r.exam }},
	{title: "GELOMBANG", width: 22, typed: true, text: func(r *recapRow) string { return r.session }},
	{title: "MATA PELAJARAN", width: 22, typed: true, text: func(r *recapRow) string { return r.mapel }},
	{title: "NILAI", width: 18, text: (*recapRow).scoreCell, csv: (*recapRow).csvScore, value: func(r *recapRow) any {
		if score := r.score(); score != nil {
			return *score
		}
		return r.scoreCell()
	}},
	{title: "KKM", width: 8, text: (*recapRow).kkmCell, value: func(r *recapRow) any {
		if r.kkm > 0 {
			return r.kkm
		}
		return "—"
	}},
	{title: "KETUNTASAN", width: 18, text: func(r *recapRow) string { return passedLabel(passed(r.score(), r.kkm)) }},
	{title: "STATUS", width: 18, text: (*recapRow).statusLabel},
	{title: "WAKTU SUBMIT", width: 22, text: func(r *recapRow) string { return r.createdAt }},
	{title: "SUMBER SKOR", width: 22, text: func(r *recapRow) string { return scoreSourceLabel(r.scoreSource) }},
	{title: "SKOR MENTAH", width: 18, text: (*recapRow).points},
}

var recapScoreColumn = slices.IndexFunc(recapColumns, func(c recapColumn) bool { return c.title == "NILAI" })
