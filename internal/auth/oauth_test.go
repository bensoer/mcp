package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"go.uber.org/zap"
)

const (
	oauthTestIssuer   = "https://issuer.example.test"
	oauthTestAudience = "https://mcp.example.test/mcp"
	oauthTestKeyID    = "oauth-test-key"
)

func TestOAuthValidatorValidatesTokenClaimsAndSignature(t *testing.T) {
	validator, signingKey := newOAuthTestValidator(t)
	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate other RSA key: %v", err)
	}

	tests := []struct {
		name       string
		authHeader string
		claims     jwt.RegisteredClaims
		signingKey *rsa.PrivateKey
		wantReason OAuthErrorReason
	}{
		{name: "missing authorization header", authHeader: "", wantReason: OAuthErrorMalformedAuthorization},
		{name: "malformed authorization header", authHeader: "Basic credentials", wantReason: OAuthErrorMalformedAuthorization},
		{name: "expired token", authHeader: "Bearer ", claims: validOAuthClaims(), signingKey: signingKey, wantReason: OAuthErrorInvalidToken},
		{name: "not yet valid token", authHeader: "Bearer ", claims: validOAuthClaims(), signingKey: signingKey, wantReason: OAuthErrorInvalidToken},
		{name: "wrong issuer", authHeader: "Bearer ", claims: validOAuthClaims(), signingKey: signingKey, wantReason: OAuthErrorInvalidToken},
		{name: "wrong audience", authHeader: "Bearer ", claims: validOAuthClaims(), signingKey: signingKey, wantReason: OAuthErrorInvalidToken},
		{name: "missing subject", authHeader: "Bearer ", claims: validOAuthClaims(), signingKey: signingKey, wantReason: OAuthErrorInvalidToken},
		{name: "bad signature", authHeader: "Bearer ", claims: validOAuthClaims(), signingKey: otherKey, wantReason: OAuthErrorInvalidToken},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			authHeader := test.authHeader
			if strings.HasPrefix(test.authHeader, "Bearer ") {
				claims := test.claims
				if test.name == "expired token" {
					claims.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Hour))
				}
				if test.name == "not yet valid token" {
					claims.NotBefore = jwt.NewNumericDate(time.Now().Add(time.Hour))
				}
				if test.name == "wrong issuer" {
					claims.Issuer = "https://other.example.test"
				}
				if test.name == "wrong audience" {
					claims.Audience = jwt.ClaimStrings{"https://other.example.test"}
				}
				if test.name == "missing subject" {
					claims.Subject = ""
				}
				authHeader = "Bearer " + signOAuthToken(t, claims, test.signingKey)
			}

			subject, err := validator.Validate(context.Background(), authHeader)
			if err == nil {
				t.Fatalf("Validate returned subject %q, want error", subject)
			}
			var oauthError *OAuthError
			if !errors.As(err, &oauthError) {
				t.Fatalf("Validate error type: got %T, want *OAuthError", err)
			}
			if oauthError.Reason != test.wantReason {
				t.Errorf("Validate error reason: got %q, want %q", oauthError.Reason, test.wantReason)
			}
		})
	}
}

func TestOAuthValidatorAcceptsValidToken(t *testing.T) {
	validator, signingKey := newOAuthTestValidator(t)
	token := signOAuthToken(t, validOAuthClaims(), signingKey)

	subject, err := validator.Validate(context.Background(), "Bearer "+token)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if subject != "oauth-user" {
		t.Errorf("subject: got %q, want %q", subject, "oauth-user")
	}
}

func TestOAuthHandlerChallengesInvalidBearerTokens(t *testing.T) {
	validator, signingKey := newOAuthTestValidator(t)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	server := httptest.NewServer(NewOAuthHandler(next, validator, 100, zap.NewNop().Sugar()))
	t.Cleanup(server.Close)

	invalidToken := signOAuthToken(t, jwt.RegisteredClaims{
		Issuer:    oauthTestIssuer,
		Subject:   "oauth-user",
		Audience:  jwt.ClaimStrings{oauthTestAudience},
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Hour)),
	}, signingKey)

	for _, authorization := range []string{"", "Basic credentials", "Bearer " + invalidToken} {
		request, err := http.NewRequest(http.MethodPost, server.URL+"/mcp", nil)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		if authorization != "" {
			request.Header.Set("Authorization", authorization)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusUnauthorized {
			t.Errorf("status for %q: got %d, want %d", authorization, response.StatusCode, http.StatusUnauthorized)
		}
		wantChallenge := `Bearer error="invalid_token", resource_metadata="https://mcp.example.test/.well-known/oauth-protected-resource"`
		if got := response.Header.Get("WWW-Authenticate"); got != wantChallenge {
			t.Errorf("WWW-Authenticate for %q: got %q, want %q", authorization, got, wantChallenge)
		}
	}
}

func TestOAuthRateLimitUsesTokenSubject(t *testing.T) {
	validator, signingKey := newOAuthTestValidator(t)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	server := httptest.NewServer(NewOAuthHandler(next, validator, 1, zap.NewNop().Sugar()))
	t.Cleanup(server.Close)

	firstToken := signOAuthToken(t, validOAuthClaims(), signingKey)
	for attempt := 1; attempt <= 3; attempt++ {
		response := oauthRequest(t, server.URL, firstToken)
		wantStatus := http.StatusOK
		if attempt == 3 {
			wantStatus = http.StatusTooManyRequests
		}
		if response.StatusCode != wantStatus {
			t.Errorf("same-subject attempt %d status: got %d, want %d", attempt, response.StatusCode, wantStatus)
		}
	}

	otherClaims := validOAuthClaims()
	otherClaims.Subject = "other-user"
	otherToken := signOAuthToken(t, otherClaims, signingKey)
	for attempt := 1; attempt <= 2; attempt++ {
		response := oauthRequest(t, server.URL, otherToken)
		if response.StatusCode != http.StatusOK {
			t.Errorf("other-subject attempt %d status: got %d, want %d", attempt, response.StatusCode, http.StatusOK)
		}
	}
}

func TestCombinedHandlerAcceptsAPIKeyOrOAuthToken(t *testing.T) {
	validator, signingKey := newOAuthTestValidator(t)
	store, err := OpenDatabase(t.TempDir() + "/keys.db")
	if err != nil {
		t.Fatalf("open auth database: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close auth store: %v", err)
		}
	})
	email, err := store.Register("[EMAIL]")
	if err != nil {
		t.Fatalf("register API key: %v", err)
	}

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	server := httptest.NewServer(NewCombinedHandler(next, store, validator, 100, zap.NewNop().Sugar()))
	t.Cleanup(server.Close)

	response := oauthRequest(t, server.URL, email)
	if response.StatusCode != http.StatusOK {
		t.Errorf("API key status: got %d, want %d", response.StatusCode, http.StatusOK)
	}
	oauthToken := signOAuthToken(t, validOAuthClaims(), signingKey)
	response = oauthRequest(t, server.URL, oauthToken)
	if response.StatusCode != http.StatusOK {
		t.Errorf("OAuth token status: got %d, want %d", response.StatusCode, http.StatusOK)
	}
}

func newOAuthTestValidator(t *testing.T) (*OAuthValidator, *rsa.PrivateKey) {
	t.Helper()
	signingKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	jwks := map[string]any{
		"keys": []map[string]string{{
			"kty": "RSA",
			"kid": oauthTestKeyID,
			"use": "sig",
			"alg": "RS256",
			"n":   base64.RawURLEncoding.EncodeToString(signingKey.N.Bytes()),
			"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(signingKey.PublicKey.E)).Bytes()),
		}},
	}
	jwksServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(jwks)
	}))
	t.Cleanup(jwksServer.Close)

	validator, err := NewOAuthValidator(OAuthConfig{
		Issuer:   oauthTestIssuer,
		JWKSURL:  jwksServer.URL + "/.well-known/jwks.json",
		Audience: oauthTestAudience,
	})
	if err != nil {
		t.Fatalf("NewOAuthValidator: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := validator.Start(ctx); err != nil {
		t.Fatalf("Start OAuth validator: %v", err)
	}
	return validator, signingKey
}

func validOAuthClaims() jwt.RegisteredClaims {
	return jwt.RegisteredClaims{
		Issuer:    oauthTestIssuer,
		Subject:   "oauth-user",
		Audience:  jwt.ClaimStrings{oauthTestAudience},
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		NotBefore: jwt.NewNumericDate(time.Now().Add(-time.Minute)),
	}
}

func signOAuthToken(t *testing.T, claims jwt.RegisteredClaims, signingKey *rsa.PrivateKey) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = oauthTestKeyID
	signed, err := token.SignedString(signingKey)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}

func oauthRequest(t *testing.T, baseURL, token string) *http.Response {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, baseURL+"/mcp", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	_ = response.Body.Close()
	return response
}
