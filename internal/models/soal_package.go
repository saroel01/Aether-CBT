package models

import "time"

const (
	ClientKeyExposureEmbeddedInPackage = "embedded_in_package"
	ClientKeyExposureServerOnly        = "server_only"
	ClientKeyExposureUnknown           = "unknown"
)

// AbilitySummary is what teachers see of a test of ability beforehand.
type AbilitySummary struct {
	Staged bool     `json:"staged,omitempty"`
	Levels []string `json:"levels"`
}

// PackageGradingSummary summarizes server grading authority independently from key secrecy.
type PackageGradingSummary struct {
	TotalQuestions      int      `json:"total_questions"`
	ServerGradableCount int      `json:"server_gradable_count"`
	ClientFallbackCount int      `json:"client_fallback_count"`
	EssayCount          int      `json:"essay_count"`
	NonGradableTypes    []string `json:"non_gradable_types,omitempty"`
	// QuestionsPerStudent is below TotalQuestions when each student gets a random part.
	QuestionsPerStudent int `json:"questions_per_student,omitempty"`
	Minutes             int `json:"minutes,omitempty"` // time limit typed in iSpring
	// Ability tells how far a student can go instead of a score.
	Ability *AbilitySummary `json:"ability,omitempty"`
	// Steps marks practice that is given question by question.
	Steps bool `json:"steps,omitempty"`
	// Opinions is the number of questions without points.
	Opinions int    `json:"opinions,omitempty"`
	Quiz     string `json:"quiz,omitempty"` // see ispring.AnswerKey
}

// SoalPackage is the metadata record for an uploaded iSpring HTML5 quiz package. The
// package files live on disk under data/soal/{tenant_slug}/{package_uuid}/ (Requirement 3.6).
type SoalPackage struct {
	ID             int     `json:"id"`
	TenantID       int     `json:"tenant_id"`
	Nama           string  `json:"nama"`
	PackageUUID    string  `json:"package_uuid"`
	EntryPath      string  `json:"entry_path"`
	IspringVersion *string `json:"ispring_version,omitempty"` // best-effort from index.html header (Req 3.6a)
	TotalSize      int64   `json:"total_size"`
	Checksum       *string `json:"checksum,omitempty"` // sha256 of the uploaded archive (audit/dedup)
	UploadedBy     *int    `json:"uploaded_by,omitempty"`
	// AnswerKeyStatus is full|partial|none (server grading capability only; NOT proof of key secrecy).
	// The key itself (soal_package.answer_key) is never serialized to clients.
	AnswerKeyStatus string `json:"answer_key_status"`
	// ClientKeyExposure explicitly states whether the package sends keys to the participant device
	// (embedded_in_package for legacy iSpring HTML5 packages vs server_only for future native packages).
	ClientKeyExposure string                 `json:"client_key_exposure"`
	GradingSummary    *PackageGradingSummary `json:"grading_summary,omitempty"`
	// CheckErrors and CheckWarnings count the findings of the latest package check;
	// nil means the package predates the check and has not been inspected yet.
	CheckErrors   *int       `json:"check_errors"`
	CheckWarnings *int       `json:"check_warnings"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	DeletedAt     *time.Time `json:"deleted_at,omitempty"`
}
