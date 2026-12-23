package handlers

import (
	"database/sql"
	"testing"
)

func TestFinalScore(t *testing.T) {
	n := func(v float64) sql.NullFloat64 { return sql.NullFloat64{Float64: v, Valid: true} }
	for _, tc := range []struct{ points, max, want float64 }{
		{70, 120, 58.3}, {0, 120, 0}, {120, 120, 100}, {130, 120, 100}, {-1, 120, 0},
		{58.35, 100, 58.4}, {1.005, 100, 1}, {74.95, 100, 75}, {74.94, 100, 74.9}, {2, 3, 66.7},
	} {
		if got := finalScore(n(tc.points), n(tc.max), false); got == nil || *got != tc.want {
			t.Errorf("%v of %v: got %v, want %v", tc.points, tc.max, got, tc.want)
		}
	}
	if finalScore(n(5), n(0), false) != nil || finalScore(n(5), n(10), true) != nil || finalScore(sql.NullFloat64{}, n(10), false) != nil {
		t.Error("no score without a maximum, before correction, or without points")
	}
	// What people read decides: 75,0 meets a passing grade of 75.
	if ok := passed(finalScore(n(74.95), n(100), false), 75); ok == nil || !*ok {
		t.Error("75,0 must pass")
	}
	if ok := passed(finalScore(n(74.94), n(100), false), 75); ok == nil || *ok {
		t.Error("74,9 must not pass")
	}
	if passed(nil, 75) != nil || passed(finalScore(n(1), n(1), false), 0) != nil {
		t.Error("no verdict without a score or a passing grade")
	}
	if got := scoreText(58.3); got != "58,3" {
		t.Error(got)
	}
}

func TestProvisionalScore(t *testing.T) {
	n := func(v float64) sql.NullFloat64 { return sql.NullFloat64{Float64: v, Valid: true} }
	for _, tc := range []struct {
		points, max float64
		essays      essayShare
		want        float64 // below zero: no provisional score
	}{
		{100, 130, essayShare{1, 0, 10}, 83.3},
		{105, 130, essayShare{1, 5, 20}, 90.9}, // an essay that has been graded does not count yet
		{0, 130, essayShare{1, 0, 10}, 0},
		{105, 130, essayShare{0, 5, 10}, -1}, // everything graded: there is a final score
		{0, 10, essayShare{1, 0, 10}, -1},    // nothing but essays
	} {
		got := provisionalScore(n(tc.points), n(tc.max), tc.essays)
		if (got == nil) != (tc.want < 0) || got != nil && *got != tc.want {
			t.Errorf("%+v: got %v", tc, got)
		}
	}
	r := recapRow{skor: n(100), skorMaks: n(130), kkm: 75, essays: essayShare{1, 0, 10}}
	if r.scoreCell() != "83,3 (sementara)" || r.csvScore() != "83.3 (sementara)" || r.score() != nil || passedLabel(passed(r.score(), r.kkm)) != "—" || r.points() != "—" {
		t.Errorf("%q %q", r.scoreCell(), r.csvScore())
	}
}

func TestSchoolClock(t *testing.T) {
	for stored, want := range map[string]string{
		"2026-12-23 04:31:57.958091024 +0000 UTC": "2026-12-23 11:31 WIB",
		"2026-12-23 04:31:57":                     "2026-12-23 11:31 WIB",
		"2026-12-23T18:00:00Z":                    "2026-12-24 01:00 WIB",
		"":                                        "",
	} {
		if got := schoolClock(stored, "Asia/Jakarta"); got != want {
			t.Errorf("%q: %q, want %q", stored, got, want)
		}
	}
	if got := schoolClock("2026-12-23 04:31:57", "Asia/Jayapura"); got != "2026-12-23 13:31 WIT" {
		t.Error(got)
	}
}
