package repository

import "errors"

// ErrNotFound is returned by a tenant-scoped repository operation when no matching row
// belongs to the caller's tenant (Requirement 15.2). Handlers map this to HTTP 404.
var ErrNotFound = errors.New("repository: record not found")

// ErrConflict is returned when an operation is rejected due to a conflicting state
// (e.g. deleting an exam that still has scheduled/active sessions, or a token that
// overlaps another session's window). Handlers map this to HTTP 409/400 with a message.
var ErrConflict = errors.New("repository: conflicting state")

// ErrInvalidReference is returned when a create/update references an entity (e.g. a
// mapel or soal package) that does not exist in the caller's tenant. Handlers map this
// to HTTP 400 with a validation message (Requirements 2.2, 2.3).
var ErrInvalidReference = errors.New("repository: referenced entity not found in tenant")

// ErrDeviceConflict is returned when a second device tries to start/enter an exam session
// that is already actively leased to another device without an explicit supervisor transfer.
var ErrDeviceConflict = errors.New("repository: active attempt belongs to another device")

// ErrAttemptSuperseded is returned when a request presents an attempt_token or device_id
// that no longer owns the active lease (for example after an explicit device transfer).
var ErrAttemptSuperseded = errors.New("repository: attempt lease superseded or closed")

// ErrSubmitted covers both a durable receipt awaiting grading and a saved final score.
var ErrSubmitted = errors.New("repository: submission already received")

// ErrAttemptLocked means a supervisor must unlock this attempt before it can resume.
var ErrAttemptLocked = errors.New("repository: attempt is locked")
