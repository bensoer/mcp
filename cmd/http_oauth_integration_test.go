package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mcp/internal"
	"mcp/internal/auth"
	"mcp/internal/utils"

	"github.com/golang-jwt/jwt/v5"
	"go.uber.org/zap"
)

const (
	cmdOAuthIssuer   = "https://issuer.example.test"
	cmdOAuthAudience = "https://mcp.example.test/mcp"
	cmdOAuthKeyID    = "cmd-oauth-test-key"
)

func TestHTTPOAuthValidTokenReachesMCPAndMetadataIsPublic(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "std.md"), []byte(fixtureDoc), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	mcpServer, err := internal.BootstrapServer(utils.NewAssetsFinder(dir))
	if err != nil {
		t.Fatalf("BootstrapServer: %v", err)
	}
	validator, signingKey := newCmdOAuthValidator(t)
	handler := auth.NewOAuthHandler(newMCPHandlerWithOAuth(mcpServer, validator), validator, 100, zap.NewNop().Sugar())
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	token := signCmdOAuthToken(t, signingKey)
	initialize := postAuthenticatedMCP(t, server.URL, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"oauth-test","version":"1"}}}`, token)
	if initialize["error"] != nil {
		t.Fatalf("initialize returned error: %v", initialize["error"])
	}

	response, err := http.Get(server.URL + "/.well-known/oauth-protected-resource")
	if err != nil {
		t.Fatalf("get protected resource metadata: %v", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("metadata status: got %d, want %d", response.StatusCode, http.StatusOK)
	}
	if contentType := response.Header.Get("Content-Type"); contentType != "application/json" {
		t.Errorf("metadata content type: got %q, want %q", contentType, "application/json")
	}
	var metadata struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
	}
	if err := json.NewDecoder(response.Body).Decode(&metadata); err != nil {
		t.Fatalf("decode metadata: %v", err)
	}
	if metadata.Resource != cmdOAuthAudience {
		t.Errorf("metadata resource: got %q, want %q", metadata.Resource, cmdOAuthAudience)
	}
	if len(metadata.AuthorizationServers) != 1 || metadata.AuthorizationServers[0] != cmdOAuthIssuer {
		t.Errorf("metadata authorization servers: got %#v, want [%q]", metadata.AuthorizationServers, cmdOAuthIssuer)
	}
}

func newCmdOAuthValidator(t *testing.T) (*auth.OAuthValidator, *rsa.PrivateKey) {
	t.Helper()
	signingKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	jwks := map[string]any{
		"keys": []map[string]string{{
			"kty": "RSA",
			"kid": cmdOAuthKeyID,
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

	validator, err := auth.NewOAuthValidator(auth.OAuthConfig{
		Issuer:   cmdOAuthIssuer,
		JWKSURL:  jwksServer.URL + "/.well-known/jwks.json",
		Audience: cmdOAuthAudience,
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

func signCmdOAuthToken(t *testing.T, signingKey *rsa.PrivateKey) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.RegisteredClaims{
		Issuer:    cmdOAuthIssuer,
		Subject:   "oauth-user",
		Audience:  jwt.ClaimStrings{cmdOAuthAudience},
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		NotBefore: jwt.NewNumericDate(time.Now().Add(-time.Minute)),
	})
	token.Header["kid"] = cmdOAuthKeyID
	signed, err := token.SignedString(signingKey)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}
