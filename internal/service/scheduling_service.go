package service

import (
	"time"

	"github.com/saroel01/aether-cbt/internal/models"
	"github.com/saroel01/aether-cbt/internal/repository"
)

// SchedulingService encodes the cross-entity scheduling rules: a session's effective
// (server-time) enterability, window validation, token-overlap enforcement on create and
// update, the package-required rule for status transitions, and server-side participant
// eligibility. It composes the repository layer and is given an injectable clock so the
// time-dependent logic is deterministic in tests (Requirements 2.5, 4.2-4.5, 5.3, 6.1,
// 7.5).
type SchedulingService struct {
	sessions *repository.ExamSessionRepository
	exams    *repository.ExamRepository
	packages *repository.SoalPackageRepository
	now      func() time.Time
}

// Option configures a SchedulingService.
type Option func(*SchedulingService)

// WithClock overrides the service's clock (defaults to time.Now). Use in tests to make
// the time-dependent rules deterministic.
func WithClock(now func() time.Time) Option {
	return func(s *SchedulingService) { s.now = now }
}

// WithPackages attaches a SoalPackageRepository so scheduling can enforce session-level
// client key exposure policies before activating or scheduling a session (P1-A).
func WithPackages(packages *repository.SoalPackageRepository) Option {
	return func(s *SchedulingService) { s.packages = packages }
}

// NewSchedulingService builds a service over the given repositories.
func NewSchedulingService(sessions *repository.ExamSessionRepository, exams *repository.ExamRepository, opts ...Option) *SchedulingService {
	svc := &SchedulingService{
		sessions: sessions,
		exams:    exams,
		now:      time.Now,
	}
	for _, opt := range opts {
		opt(svc)
	}
	return svc
}

// enterable reports whether a session with the given status and window can be entered at
// the given time: status must be terjadwal/aktif and the time must be within
// [mulai, selesai) half-open interval (Clause 2.24).
func enterable(status string, mulai, selesai, now time.Time) bool {
	if status != models.SessionStatusTerjadwal && status != models.SessionStatusAktif {
		return false
	}
	return !now.Before(mulai) && now.Before(selesai)
}

// remainingSeconds computes the remaining exam seconds as min(duration - elapsedFromLogin, sessionEnd - now),
// clamped to 0 so it is never negative (Requirement 7.5, Property 6).
func remainingSeconds(durasiMenit int, selesai, now time.Time, loginTimes ...time.Time) int {
	remaining := selesai.Sub(now)
	if durasiMenit > 0 {
		duration := time.Duration(durasiMenit) * time.Minute
		if len(loginTimes) > 0 && !loginTimes[0].IsZero() {
			loginTime := loginTimes[0]
			elapsed := now.Sub(loginTime)
			if elapsed < 0 {
				elapsed = 0
			}
			durationRemaining := duration - elapsed
			if durationRemaining < remaining {
				remaining = durationRemaining
			}
		} else {
			if duration < remaining {
				remaining = duration
			}
		}
	}
	if remaining < 0 {
		remaining = 0
	}
	return int(remaining.Seconds())
}

// windowsOverlap reports whether two [start, end) windows share any time. Adjacent windows
// (one ending exactly when the other starts) do not overlap. This is the predicate behind
// the token-overlap rule (Requirement 4.4, Property 8).
func windowsOverlap(aMulai, aSelesai, bMulai, bSelesai time.Time) bool {
	return aMulai.Before(bSelesai) && aSelesai.After(bMulai)
}

// EffectiveEnterable reports whether the session can be entered at the service's clock.
func (s *SchedulingService) EffectiveEnterable(sess *models.ExamSession) bool {
	return enterable(sess.Status, sess.WaktuMulai, sess.WaktuSelesai, s.now())
}

// NotEnterableReason returns a human-readable reason when a session cannot be entered at
// the service's clock (status not active, before start, or after end), or "" when it is
// enterable. The distinct messages let the login flow tell students whether the session
// has not opened yet or has already ended (Requirement 6.3).
func (s *SchedulingService) NotEnterableReason(sess *models.ExamSession) string {
	now := s.now()
	if sess.Status != models.SessionStatusTerjadwal && sess.Status != models.SessionStatusAktif {
		return "session is not scheduled or active"
	}
	if now.Before(sess.WaktuMulai) {
		return "session has not started yet"
	}
	if !now.Before(sess.WaktuSelesai) {
		return "session has ended"
	}
	return ""
}

// RemainingSeconds returns the remaining exam seconds for an active session given its exam
// duration, the session end, and optionally the student's login time (Requirement 7.5).
func (s *SchedulingService) RemainingSeconds(sess *models.ExamSession, exam *models.Exam, loginTimes ...time.Time) int {
	return remainingSeconds(sess.Minutes(exam), sess.WaktuSelesai, s.now(), loginTimes...)
}

// ValidateWindow rejects a window whose end is not strictly after its start (Requirement 4.2).
func (s *SchedulingService) ValidateWindow(mulai, selesai time.Time) error {
	if !selesai.After(mulai) {
		return ErrInvalidWindow
	}
	return nil
}

// validatePackageForStatus enforces the package-required rule when the session's status is
// terjadwal or aktif: the referenced exam must have a linked soal package (Requirement
// 2.5, 4.3). Shared by create and update so a session cannot be created directly in an
// active status without a package.
func (s *SchedulingService) validatePackageForStatus(tenantID int, in repository.SessionInput) error {
	if in.Status != models.SessionStatusTerjadwal && in.Status != models.SessionStatusAktif {
		return nil
	}
	exam, err := s.exams.GetByID(tenantID, in.ExamID)
	if err != nil {
		return err
	}
	if exam.SoalPackageID == nil {
		return ErrPackageRequired
	}
	if s.packages != nil && in.KeyExposurePolicy == models.KeyExposurePolicyForbidClientKey {
		pkg, err := s.packages.GetByID(tenantID, *exam.SoalPackageID)
		if err != nil {
			return err
		}
		if pkg.ClientKeyExposure != models.ClientKeyExposureServerOnly {
			return ErrClientKeyExposureForbidden
		}
	}
	return nil
}

// ValidateCreate enforces the rules that must hold before a new session is persisted: a
// valid window, a token that does not overlap another session's window in the tenant,
// a linked package for terjadwal/aktif, and at least one linked class for aktif.
func (s *SchedulingService) ValidateCreate(tenantID int, in repository.SessionInput) error {
	return s.ValidateCreateWithLinks(tenantID, in, nil)
}

// ValidateCreateWithLinks validates creation when class links are supplied atomically.
func (s *SchedulingService) ValidateCreateWithLinks(tenantID int, in repository.SessionInput, kelasIDs []int) error {
	if err := s.ValidateWindow(in.WaktuMulai, in.WaktuSelesai); err != nil {
		return err
	}
	overlaps, err := s.sessions.TokenOverlaps(tenantID, in.Token, in.WaktuMulai, in.WaktuSelesai, 0)
	if err != nil {
		return err
	}
	if overlaps {
		return ErrTokenConflict
	}
	if err := s.validatePackageForStatus(tenantID, in); err != nil {
		return err
	}
	if in.Status == models.SessionStatusAktif && len(kelasIDs) == 0 {
		return ErrClassesRequired
	}
	return nil
}

// ValidateUpdate enforces the rules that must hold before a session is updated: a valid
// window, a token that does not overlap another (non-self) session's window, a linked
// soal package for terjadwal/aktif, and at least one linked class for aktif.
func (s *SchedulingService) ValidateUpdate(tenantID, id int, in repository.SessionInput) error {
	return s.ValidateUpdateWithLinks(tenantID, id, in, nil)
}

// ValidateUpdateWithLinks validates an update with optional replacement class IDs.
// When kelasIDs is nil, existing linked classes in the database are checked.
func (s *SchedulingService) ValidateUpdateWithLinks(
	tenantID int,
	id int,
	in repository.SessionInput,
	kelasIDs *[]int,
) error {
	if err := s.ValidateWindow(in.WaktuMulai, in.WaktuSelesai); err != nil {
		return err
	}
	overlaps, err := s.sessions.TokenOverlaps(tenantID, in.Token, in.WaktuMulai, in.WaktuSelesai, id)
	if err != nil {
		return err
	}
	if overlaps {
		return ErrTokenConflict
	}
	if err := s.validatePackageForStatus(tenantID, in); err != nil {
		return err
	}
	if in.Status == models.SessionStatusAktif {
		if kelasIDs != nil {
			if len(*kelasIDs) == 0 {
				return ErrClassesRequired
			}
		} else {
			count, err := s.sessions.CountLinkedClasses(tenantID, id)
			if err != nil {
				return err
			}
			if count == 0 {
				return ErrClassesRequired
			}
		}
	}
	return nil
}

// IsParticipantEligible reports whether the participant may enter the session, computed
// entirely server-side from class/room membership (Requirement 5.3, 5.4).
func (s *SchedulingService) IsParticipantEligible(tenantID, pesertaID, sessionID int) (bool, error) {
	return s.sessions.ParticipantEligible(tenantID, pesertaID, sessionID)
}
