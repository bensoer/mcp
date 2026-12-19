package auth

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"

	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-jwt/jwt/v5"
)

// OAuthConfig contains the external authorization server and resource-server
// settings used to validate bearer access tokens.
type OAuthConfig struct {
	Issuer   string
	JWKSURL  string
	Audience string
}

// OAuthValidator validates JWT bearer tokens against a remote JWKS and the
// configured issuer and audience.
type OAuthValidator struct {
	config OAuthConfig
	mu     sync.RWMutex
	keys   keyfunc.Keyfunc
}

// NewOAuthValidator creates an OAuth token validator without performing
// network I/O. Call Start before serving requests.
func NewOAuthValidator(config OAuthConfig) (*OAuthValidator, error) {
	if err := validateOAuthConfig(config); err != nil {
		return nil, err
	}
	return &OAuthValidator{config: config}, nil
}

// Start fetches the initial JWKS and starts background key refresh. The
// supplied context controls the lifetime of the refresh goroutine.
func (v *OAuthValidator) Start(ctx context.Context) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	if v.keys != nil {
		return nil
	}
	keys, err := keyfunc.NewDefaultCtx(ctx, []string{v.config.JWKSURL})
	if err != nil {
		return fmt.Errorf("initialize OAuth JWKS: %w", err)
	}
	v.keys = keys
	return nil
}

// Validate validates an Authorization header and returns the access token's
// subject claim.
func (v *OAuthValidator) Validate(ctx context.Context, authHeader string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("validate OAuth token: %w", err)
	}
	tokenString, ok := bearerToken(authHeader)
	if !ok {
		return "", &OAuthError{Reason: OAuthErrorMalformedAuthorization, Err: errors.New("authorization header must contain one Bearer token")}
	}

	v.mu.RLock()
	keys := v.keys
	v.mu.RUnlock()
	if keys == nil {
		return "", &OAuthError{Reason: OAuthErrorNotStarted, Err: errors.New("OAuth JWKS is not initialized")}
	}

	claims := &jwt.RegisteredClaims{}
	token, err := jwt.ParseWithClaims(
		tokenString,
		claims,
		keys.Keyfunc,
		jwt.WithIssuer(v.config.Issuer),
		jwt.WithAudience(v.config.Audience),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return "", &OAuthError{Reason: OAuthErrorInvalidToken, Err: fmt.Errorf("parse or validate token: %w", err)}
	}
	if !token.Valid || !isAsymmetricSigningMethod(token.Method) {
		return "", &OAuthError{Reason: OAuthErrorInvalidToken, Err: errors.New("token signature or signing method is invalid")}
	}
	subject := strings.TrimSpace(claims.Subject)
	if subject == "" {
		return "", &OAuthError{Reason: OAuthErrorInvalidToken, Err: errors.New("token subject is missing")}
	}
	return subject, nil
}

// MetadataURL returns the RFC 9728 protected-resource metadata URL derived
// from the configured audience origin.
func (v *OAuthValidator) MetadataURL() string {
	audienceURL, err := url.Parse(v.config.Audience)
	if err != nil {
		return ""
	}
	return (&url.URL{Scheme: audienceURL.Scheme, Host: audienceURL.Host, Path: "/.well-known/oauth-protected-resource"}).String()
}

// Issuer returns the configured token issuer.
func (v *OAuthValidator) Issuer() string {
	return v.config.Issuer
}

// Audience returns the configured resource identifier.
func (v *OAuthValidator) Audience() string {
	return v.config.Audience
}

func validateOAuthConfig(config OAuthConfig) error {
	if strings.TrimSpace(config.Issuer) == "" {
		return errors.New("OAuth issuer is empty")
	}
	if err := validateAbsoluteHTTPURL("OAuth issuer", config.Issuer); err != nil {
		return err
	}
	if strings.TrimSpace(config.JWKSURL) == "" {
		return errors.New("OAuth JWKS URL is empty")
	}
	if err := validateAbsoluteHTTPURL("OAuth JWKS URL", config.JWKSURL); err != nil {
		return err
	}
	if strings.TrimSpace(config.Audience) == "" {
		return errors.New("OAuth audience is empty")
	}
	audienceURL, err := url.Parse(config.Audience)
	if err != nil {
		return fmt.Errorf("parse OAuth audience: %w", err)
	}
	if err := validateAbsoluteHTTPURL("OAuth audience", config.Audience); err != nil {
		return err
	}
	if audienceURL.User != nil || audienceURL.Fragment != "" {
		return errors.New("OAuth audience must not contain user information or a fragment")
	}
	return nil
}

func validateAbsoluteHTTPURL(name, value string) error {
	parsed, err := url.Parse(value)
	if err != nil {
		return fmt.Errorf("parse %s: %w", name, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("%s must use http or https", name)
	}
	if parsed.Host == "" {
		return fmt.Errorf("%s must include a host", name)
	}
	return nil
}

func isAsymmetricSigningMethod(method jwt.SigningMethod) bool {
	switch method.(type) {
	case *jwt.SigningMethodRSA, *jwt.SigningMethodRSAPSS, *jwt.SigningMethodECDSA, *jwt.SigningMethodEd25519:
		return true
	default:
		return false
	}
}
