package models

import "time"

// ExamSession status values, matching the exam_session.status CHECK constraint.
const (
	SessionStatusDraft      = "draft"
	SessionStatusTerjadwal  = "terjadwal"
	SessionStatusAktif      = "aktif"
	SessionStatusSelesai    = "selesai"
	SessionStatusDibatalkan = "dibatalkan"
)

// ExamSession key exposure policies (P1-A). Default 'unspecified' preserves existing sessions.
const (
	KeyExposurePolicyUnspecified     = "unspecified"
	KeyExposurePolicyAllowLegacy     = "allow_legacy_embedded"
	KeyExposurePolicyForbidClientKey = "forbid_client_key"
)

// ExamSession is a scheduled wave of an Exam: a time window [WaktuMulai, WaktuSelesai],
// a unique per-session Token, and the set of classes/rooms whose participants are
// eligible (Requirement 4.1).
type ExamSession struct {
	ID                int       `json:"id"`
	TenantID          int       `json:"tenant_id"`
	ExamID            int       `json:"exam_id"`
	Nama              *string   `json:"nama,omitempty"`
	WaktuMulai        time.Time `json:"waktu_mulai"`
	WaktuSelesai      time.Time `json:"waktu_selesai"`
	Token             string    `json:"token"`
	Status            string    `json:"status"`
	KeyExposurePolicy string    `json:"key_exposure_policy"`
	// DurasiMenit is the working time chosen in this schedule; nil means the exam's duration.
	DurasiMenit *int `json:"durasi_menit,omitempty"`
	// SusulanID groups the sessions of one makeup sitting; it is the first session's ID.
	SusulanID *int `json:"susulan_id,omitempty"`
	// GuruID is the teacher who holds this session as their own quiz; nil for the school's schedule.
	GuruID *int `json:"guru_id,omitempty"`
	// AsalID is the quiz this session follows up, for the students named in it.
	AsalID *int `json:"asal_id,omitempty"`
	// TryoutID groups the parts of one tryout, which share a token.
	TryoutID  *int       `json:"tryout_id,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
}

// Minutes is how long a student may work in this session.
func (s *ExamSession) Minutes(exam *Exam) int {
	if s.DurasiMenit != nil {
		return *s.DurasiMenit
	}
	return exam.DurasiMenit
}
