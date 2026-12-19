package auth

import "errors"

// ErrEmailExists indicates that registration was attempted for an email that is
// already registered.
var ErrEmailExists = errors.New("email already exists")

// OAuthErrorReason classifies OAuth bearer-token validation failures.
type OAuthErrorReason string

const (
	// OAuthErrorMalformedAuthorization indicates a missing or malformed Bearer header.
	OAuthErrorMalformedAuthorization OAuthErrorReason = "malformed_authorization"
	// OAuthErrorInvalidToken indicates that the bearer token failed validation.
	OAuthErrorInvalidToken OAuthErrorReason = "invalid_token"
	// OAuthErrorNotStarted indicates that the JWKS has not been initialized.
	OAuthErrorNotStarted OAuthErrorReason = "not_started"
)

// OAuthError describes a typed OAuth bearer-token validation failure.
type OAuthError struct {
	Reason OAuthErrorReason
	Err    error
}

// Error returns the underlying OAuth validation failure.
func (e *OAuthError) Error() string {
	return e.Err.Error()
}

// Unwrap returns the underlying OAuth validation failure.
func (e *OAuthError) Unwrap() error {
	return e.Err
}
