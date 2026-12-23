package domain

import "errors"

// Sentinel error kinds. The HTTP layer maps these to status codes in one place.
var (
	ErrNotFound  = errors.New("not found")
	ErrInvalid   = errors.New("invalid request")
	ErrConflict  = errors.New("conflict")
	ErrForbidden = errors.New("forbidden")
	// ErrUnprocessable means the request was valid but could not be carried out (e.g. a start failed).
	ErrUnprocessable = errors.New("unprocessable")
	// ErrRateLimited means the caller must retry later (HTTP 429).
	ErrRateLimited = errors.New("rate limited")
	// ErrUnauthenticated means the local auth token is missing or wrong.
	ErrUnauthenticated = errors.New("unauthenticated")
	// ErrUnavailable means a dependency of the server (e.g. git) is missing (HTTP 503).
	ErrUnavailable = errors.New("unavailable")
)

// Error is a typed application error carrying a stable code, a
// human-readable message, an actionable hint and optional details.
type Error struct {
	Kind    error
	Code    string
	Message string
	Hint    string
	Details any
	Cause   error
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return e.Message + ": " + e.Cause.Error()
	}
	return e.Message
}

// Unwrap makes errors.Is work against both the kind and the cause.
func (e *Error) Unwrap() []error {
	errs := []error{e.Kind}
	if e.Cause != nil {
		errs = append(errs, e.Cause)
	}
	return errs
}

// NewError builds an *Error.
func NewError(kind error, code, message, hint string) *Error {
	return &Error{Kind: kind, Code: code, Message: message, Hint: hint}
}

// NotFound is a shortcut for a NOT_FOUND error about an entity.
func NotFound(entity string) *Error {
	return NewError(ErrNotFound, "NOT_FOUND", entity+" not found", "")
}

// Invalid is a shortcut for an INVALID_INPUT error.
func Invalid(message, hint string) *Error {
	return NewError(ErrInvalid, "INVALID_INPUT", message, hint)
}
