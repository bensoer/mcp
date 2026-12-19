package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMainPackageCompiles(t *testing.T) {
	t.Log("cmd package compiles and can be imported")
}

func TestParseServerConfigRejectsAuthFlagsWithoutHTTP(t *testing.T) {
	databasePath := filepath.Join(t.TempDir(), "keys.db")
	tests := []struct {
		name string
		args []string
	}{
		{name: "API key auth", args: []string{"-auth", "-api-key-auth", "-api-key-db", databasePath}},
		{name: "OAuth auth", args: []string{"-auth", "-oauth", "-oauth-issuer", "https://issuer.example.test", "-oauth-jwks-url", "https://issuer.example.test/jwks", "-oauth-audience", "https://mcp.example.test/mcp"}},
		{name: "rate limit", args: []string{"-rate-limit", "1"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := parseServerConfig(test.args); err == nil {
				t.Fatal("expected flag combination to be rejected")
			}
			if _, err := os.Stat(databasePath); !os.IsNotExist(err) {
				t.Fatalf("auth database was opened during flag parsing: %v", err)
			}
		})
	}
}

func TestParseServerConfigRequiresGlobalSwitchForAuthMethods(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "API key method", args: []string{"-http", "127.0.0.1:8080", "-api-key-auth"}, wantErr: "-api-key-auth requires -auth"},
		{name: "OAuth method", args: []string{"-http", "127.0.0.1:8080", "-oauth"}, wantErr: "-oauth requires -auth"},
		{name: "global switch without method", args: []string{"-http", "127.0.0.1:8080", "-auth"}, wantErr: "-auth requires at least one authentication method"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := parseServerConfig(test.args)
			if err == nil {
				t.Fatal("expected flag combination to be rejected")
			}
			if !strings.Contains(err.Error(), test.wantErr) {
				t.Errorf("error: got %q, want it to contain %q", err, test.wantErr)
			}
		})
	}
}

func TestParseServerConfigValidatesAuthFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "API key database without method", args: []string{"-http", "127.0.0.1:8080", "-api-key-db", "/tmp/keys.db"}},
		{name: "API key method without global switch", args: []string{"-http", "127.0.0.1:8080", "-api-key-auth", "-api-key-db", "/tmp/keys.db"}},
		{name: "global switch without method", args: []string{"-http", "127.0.0.1:8080", "-auth"}},
		{name: "whitespace API key database", args: []string{"-http", "127.0.0.1:8080", "-auth", "-api-key-auth", "-api-key-db", "  "}},
		{name: "negative rate limit", args: []string{"-http", "127.0.0.1:8080", "-rate-limit", "-1"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := parseServerConfig(test.args); err == nil {
				t.Fatal("expected invalid flag value to be rejected")
			}
		})
	}
}

func TestParseServerConfigValidatesOAuthFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "missing issuer", args: []string{"-http", "127.0.0.1:8080", "-auth", "-oauth", "-oauth-jwks-url", "https://issuer.example.test/jwks", "-oauth-audience", "https://mcp.example.test/mcp"}},
		{name: "missing JWKS URL", args: []string{"-http", "127.0.0.1:8080", "-auth", "-oauth", "-oauth-issuer", "https://issuer.example.test", "-oauth-audience", "https://mcp.example.test/mcp"}},
		{name: "missing audience", args: []string{"-http", "127.0.0.1:8080", "-auth", "-oauth", "-oauth-issuer", "https://issuer.example.test", "-oauth-jwks-url", "https://issuer.example.test/jwks"}},
		{name: "configuration without method", args: []string{"-http", "127.0.0.1:8080", "-auth", "-oauth-issuer", "https://issuer.example.test", "-oauth-jwks-url", "https://issuer.example.test/jwks", "-oauth-audience", "https://mcp.example.test/mcp"}},
		{name: "API key database with OAuth only", args: []string{"-http", "127.0.0.1:8080", "-auth", "-oauth", "-api-key-db", "/tmp/keys.db", "-oauth-issuer", "https://issuer.example.test", "-oauth-jwks-url", "https://issuer.example.test/jwks", "-oauth-audience", "https://mcp.example.test/mcp"}},
		{name: "method without global switch", args: []string{"-http", "127.0.0.1:8080", "-oauth", "-oauth-issuer", "https://issuer.example.test", "-oauth-jwks-url", "https://issuer.example.test/jwks", "-oauth-audience", "https://mcp.example.test/mcp"}},
		{name: "requires HTTP", args: []string{"-auth", "-oauth", "-oauth-issuer", "https://issuer.example.test", "-oauth-jwks-url", "https://issuer.example.test/jwks", "-oauth-audience", "https://mcp.example.test/mcp"}},
		{name: "whitespace value", args: []string{"-http", "127.0.0.1:8080", "-auth", "-oauth", "-oauth-issuer", "https://issuer.example.test", "-oauth-jwks-url", "https://issuer.example.test/jwks", "-oauth-audience", " "}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := parseServerConfig(test.args); err == nil {
				t.Fatal("expected invalid OAuth flag combination to be rejected")
			}
		})
	}
}

func TestParseServerConfigAcceptsDefaultAPIKeyDatabase(t *testing.T) {
	config, err := parseServerConfig([]string{"-http", "127.0.0.1:8080", "-auth", "-api-key-auth"})
	if err != nil {
		t.Fatalf("parse server config: %v", err)
	}
	if config.apiKeyDB != defaultAPIKeyDBPath {
		t.Errorf("API key database: got %q, want %q", config.apiKeyDB, defaultAPIKeyDBPath)
	}
}

func TestParseServerConfigAcceptsOAuthConfiguration(t *testing.T) {
	config, err := parseServerConfig([]string{
		"-http", "127.0.0.1:8080",
		"-auth",
		"-oauth",
		"-oauth-issuer", "https://issuer.example.test",
		"-oauth-jwks-url", "https://issuer.example.test/jwks",
		"-oauth-audience", "https://mcp.example.test/mcp",
	})
	if err != nil {
		t.Fatalf("parse server config: %v", err)
	}
	if !config.authEnabled {
		t.Error("global authentication is not enabled")
	}
	if !config.oauthEnabled {
		t.Error("OAuth authentication is not enabled")
	}
	if config.oauthIssuer != "https://issuer.example.test" {
		t.Errorf("OAuth issuer: got %q, want %q", config.oauthIssuer, "https://issuer.example.test")
	}
	if config.oauthJWKSURL != "https://issuer.example.test/jwks" {
		t.Errorf("OAuth JWKS URL: got %q, want %q", config.oauthJWKSURL, "https://issuer.example.test/jwks")
	}
	if config.oauthAudience != "https://mcp.example.test/mcp" {
		t.Errorf("OAuth audience: got %q, want %q", config.oauthAudience, "https://mcp.example.test/mcp")
	}
}

func TestParseServerConfigAcceptsCombinedAuthentication(t *testing.T) {
	config, err := parseServerConfig([]string{
		"-http", "127.0.0.1:8080",
		"-auth",
		"-api-key-auth",
		"-api-key-db", "/tmp/keys.db",
		"-oauth",
		"-oauth-issuer", "https://issuer.example.test",
		"-oauth-jwks-url", "https://issuer.example.test/jwks",
		"-oauth-audience", "https://mcp.example.test/mcp",
		"-rate-limit", "5",
	})
	if err != nil {
		t.Fatalf("parse server config: %v", err)
	}
	if !config.authEnabled || !config.apiKeyAuth || !config.oauthEnabled {
		t.Errorf("authentication methods are not all enabled: %#v", config)
	}
	if config.apiKeyDB != "/tmp/keys.db" {
		t.Errorf("API key database: got %q, want %q", config.apiKeyDB, "/tmp/keys.db")
	}
	if config.rateLimit != 5 {
		t.Errorf("rate limit: got %d, want %d", config.rateLimit, 5)
	}
}

func TestParseServerConfigAcceptsDefaultRateLimitAndDisabledAuth(t *testing.T) {
	config, err := parseServerConfig([]string{"-http", "127.0.0.1:8080", "-rate-limit", "0"})
	if err != nil {
		t.Fatalf("parse server config: %v", err)
	}
	if config.authEnabled || config.apiKeyAuth || config.oauthEnabled {
		t.Errorf("authentication is unexpectedly enabled: %#v", config)
	}
	if config.rateLimit != 0 {
		t.Errorf("rate limit: got %d, want %d", config.rateLimit, 0)
	}
}
