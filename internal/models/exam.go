package models

import "time"

// Exam is a reusable exam definition (mapel + tingkat + soal package + duration + KKM +
// shuffle settings). A definition is run one or more times via ExamSession (Requirement 2.1).
// Kinds of exam. Only a semester exam follows the school's official procedure of rooms,
// supervisors and signed documents.
const (
	ExamKindSemester = "semester"
	ExamKindQuiz     = "ulangan"
	ExamKindTryout   = "tryout"
)

// Exam is a reusable exam definition.
type Exam struct {
	ID               int     `json:"id"`
	TenantID         int     `json:"tenant_id"`
	MapelID          int     `json:"mapel_id"`
	Tingkat          *string `json:"tingkat,omitempty"`
	SoalPackageID    *int    `json:"soal_package_id,omitempty"` // nullable while draft
	DurasiMenit      int     `json:"durasi_menit"`
	KKM              float64 `json:"kkm"`
	ShuffleQuestions bool    `json:"shuffle_questions"`
	ShuffleAnswers   bool    `json:"shuffle_answers"`
	Nama             *string `json:"nama,omitempty"`
	Jenis            string  `json:"jenis"`
	ExamScreen
	// ScreenLocked tells that a student already opened the exam, so everyone keeps that screen.
	ScreenLocked bool `json:"layar_tetap,omitempty"`
	// Counted puts the results of practice among the scores. Other exams always are.
	Counted   bool       `json:"masuk_nilai"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
}

// The screens an exam can use.
const (
	ScreenCBT     = "cbt"
	ScreenCrafter = "crafter"
)

// ExamScreen is what students see during an exam: the screen of this application, or for
// questions made in Aether Quiz Crafter the student page made there.
type ExamScreen struct {
	Layar   string `json:"layar"`
	Animasi bool   `json:"layar_animasi"`
}

// Clean gives the screen to store. Animations belong to the page of Crafter only.
func (s ExamScreen) Clean() ExamScreen {
	if s.Layar == ScreenCrafter {
		return s
	}
	return ExamScreen{Layar: ScreenCBT}
}
