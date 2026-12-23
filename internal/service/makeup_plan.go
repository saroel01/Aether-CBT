package service

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// Reasons a student still owes an exam.
const (
	MakeupAbsent    = "belum_ikut"
	MakeupNoScore   = "nilai_belum_masuk"
	maxMakeupBreak  = 180
	maxMakeupRounds = 12
)

// MakeupError is a refusal whose text may be shown to the administrator.
type MakeupError struct {
	Message string
	Changed bool // the list moved on since the administrator last saw it
}

func (e *MakeupError) Error() string { return e.Message }

func makeupRefusal(message string) error { return &MakeupError{Message: message} }

// IsMakeupError extracts a refusal from err.
func IsMakeupError(err error) (*MakeupError, bool) {
	var refusal *MakeupError
	ok := errors.As(err, &refusal)
	return refusal, ok
}

// MakeupStudent is one student who still owes one exam.
type MakeupStudent struct {
	ID       int    `json:"id"`
	Number   string `json:"number"`
	Name     string `json:"name"`
	Class    string `json:"class_name"`
	Reason   string `json:"reason"`
	SourceID int    `json:"source_session_id"`
}

// MakeupExam is an exam together with the students who still owe it.
type MakeupExam struct {
	ID       int             `json:"exam_id"`
	Name     string          `json:"exam_name"`
	Subject  string          `json:"subject"`
	Minutes  int             `json:"minutes"`
	HeldAt   time.Time       `json:"held_at"`
	Waiting  int             `json:"waiting"`
	Students []MakeupStudent `json:"students"`
}

// MakeupRoom is a venue chosen for the makeup.
type MakeupRoom struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// MakeupRequest is everything the administrator decides. Students are never chosen by hand.
type MakeupRequest struct {
	Start        time.Time `json:"start"`
	BreakMinutes int       `json:"break_minutes"`
	RoomIDs      []int     `json:"room_ids"`
	ExamIDs      []int     `json:"exam_ids"`
	Digest       string    `json:"digest"`
}

// MakeupPlan is the proposed timetable. Digest identifies exactly what was shown.
type MakeupPlan struct {
	Digest string       `json:"digest"`
	Rounds []MakeupTurn `json:"rounds"`
}

// MakeupTurn is one sitting: exams that run at the same time in the same rooms.
type MakeupTurn struct {
	Start time.Time        `json:"start"`
	End   time.Time        `json:"end"`
	Exams []MakeupTurnExam `json:"exams"`
	Rooms []MakeupTurnRoom `json:"rooms"`
}

// MakeupTurnExam is one exam in a sitting, with its seated students.
type MakeupTurnExam struct {
	ExamID  int          `json:"exam_id"`
	Name    string       `json:"exam_name"`
	Subject string       `json:"subject"`
	Minutes int          `json:"minutes"`
	Count   int          `json:"count"`
	Seats   []makeupSeat `json:"-"`
}

type makeupSeat struct {
	Student, Room, Source int
}

// MakeupTurnRoom is how many students a room receives.
type MakeupTurnRoom struct {
	MakeupRoom
	Count int `json:"count"`
}

// planMakeup puts each exam in exactly one sitting, so its questions are seen once,
// and never gives a student two exams at the same time.
func planMakeup(exams []MakeupExam, rooms []MakeupRoom, start time.Time, breakMinutes int) (MakeupPlan, error) {
	plan := MakeupPlan{Rounds: []MakeupTurn{}}
	for _, round := range makeupRounds(exams) {
		turn := MakeupTurn{Start: start, Exams: []MakeupTurnExam{}, Rooms: []MakeupTurnRoom{}}
		minutes, total := 0, 0
		for _, exam := range round {
			minutes = max(minutes, exam.Minutes)
			total += len(exam.Students)
		}
		turn.End = start.Add(time.Duration(minutes) * time.Minute)

		// Fill rooms evenly and keep one subject together as far as possible.
		sizes := make([]int, len(rooms))
		for i := range rooms {
			sizes[i] = total / len(rooms)
			if i < total%len(rooms) {
				sizes[i]++
			}
			if sizes[i] > 0 {
				turn.Rooms = append(turn.Rooms, MakeupTurnRoom{MakeupRoom: rooms[i], Count: sizes[i]})
			}
		}
		room, used := 0, 0
		for _, exam := range round {
			item := MakeupTurnExam{
				ExamID:  exam.ID,
				Name:    exam.Name,
				Subject: exam.Subject,
				Minutes: exam.Minutes,
				Count:   len(exam.Students),
				Seats:   make([]makeupSeat, 0, len(exam.Students)),
			}
			for _, student := range exam.Students {
				if used == sizes[room] {
					room, used = room+1, 0
				}
				item.Seats = append(item.Seats, makeupSeat{Student: student.ID, Room: rooms[room].ID, Source: student.SourceID})
				used++
			}
			turn.Exams = append(turn.Exams, item)
		}
		plan.Rounds = append(plan.Rounds, turn)
		start = turn.End.Add(time.Duration(breakMinutes) * time.Minute)
	}
	digest, err := plan.digest()
	plan.Digest = digest
	return plan, err
}

// makeupRounds groups exams that share no student, most entangled exam first.
func makeupRounds(exams []MakeupExam) [][]MakeupExam {
	takers := make([]map[int]bool, len(exams))
	for i, exam := range exams {
		takers[i] = make(map[int]bool, len(exam.Students))
		for _, student := range exam.Students {
			takers[i][student.ID] = true
		}
	}
	shares := func(a, b int) bool {
		for id := range takers[a] {
			if takers[b][id] {
				return true
			}
		}
		return false
	}
	clashes := make([]int, len(exams))
	order := make([]int, len(exams))
	for i := range exams {
		order[i] = i
		for j := range exams {
			if i != j && shares(i, j) {
				clashes[i]++
			}
		}
	}
	slices.SortFunc(order, func(a, b int) int {
		return cmp.Or(
			cmp.Compare(clashes[b], clashes[a]),
			cmp.Compare(len(takers[b]), len(takers[a])),
			cmp.Compare(exams[a].ID, exams[b].ID),
		)
	})
	groups := [][]int{}
	for _, exam := range order {
		placed := false
		for g := range groups {
			if !slices.ContainsFunc(groups[g], func(other int) bool { return shares(exam, other) }) {
				groups[g] = append(groups[g], exam)
				placed = true
				break
			}
		}
		if !placed {
			groups = append(groups, []int{exam})
		}
	}
	rounds := make([][]MakeupExam, 0, len(groups))
	for _, group := range groups {
		round := make([]MakeupExam, 0, len(group))
		for _, i := range group {
			round = append(round, exams[i])
		}
		slices.SortFunc(round, func(a, b MakeupExam) int {
			return cmp.Or(cmp.Compare(a.Subject, b.Subject), cmp.Compare(a.ID, b.ID))
		})
		rounds = append(rounds, round)
	}
	return rounds
}

func (p MakeupPlan) digest() (string, error) {
	type exam struct {
		ID, Minutes int
		Seats       []makeupSeat
	}
	type turn struct {
		Start, End int64
		Exams      []exam
	}
	turns := make([]turn, 0, len(p.Rounds))
	for _, round := range p.Rounds {
		item := turn{Start: round.Start.Unix(), End: round.End.Unix(), Exams: []exam{}}
		for _, e := range round.Exams {
			item.Exams = append(item.Exams, exam{ID: e.ExamID, Minutes: e.Minutes, Seats: e.Seats})
		}
		turns = append(turns, item)
	}
	raw, err := json.Marshal(turns)
	if err != nil {
		return "", fmt.Errorf("encode makeup plan: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
