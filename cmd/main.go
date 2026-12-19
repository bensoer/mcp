package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"mcp/internal"
	"mcp/internal/auth"
	"mcp/internal/logger"
	"mcp/internal/utils"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/zap"
)

// newMCPHandler wires the single bootstrapped server behind a streamable HTTP
// transport on "/mcp" with a minimal health endpoint. It is shared by main
// (the -http path) and the package test.
func newMCPHandler(server *mcp.Server) http.Handler {
	return newMCPHandlerWithOAuth(server, nil)
}

func newMCPHandlerWithOAuth(server *mcp.Server, oauthValidator *auth.OAuthValidator) http.Handler {
	mcpHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return server
	}, &mcp.StreamableHTTPOptions{
		Stateless: true,
	})
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcpHandler)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	if oauthValidator != nil {
		mux.HandleFunc("GET /.well-known/oauth-protected-resource", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(protectedResourceMetadata{
				Resource:             oauthValidator.Audience(),
				AuthorizationServers: []string{oauthValidator.Issuer()},
			})
		})
	}
	return mux
}

type protectedResourceMetadata struct {
	Resource             string   `json:"resource"`
	AuthorizationServers []string `json:"authorization_servers"`
}

type serverConfig struct {
	httpAddr      string
	authEnabled   bool
	apiKeyAuth    bool
	apiKeyDB      string
	rateLimit     int
	oauthIssuer   string
	oauthJWKSURL  string
	oauthAudience string
	oauthEnabled  bool
}

func parseServerConfig(args []string) (serverConfig, error) {
	// A local FlagSet avoids colliding with the global set that `go test` parses,
	// which a process-wide `-http` flag would break.
	fs := flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
	httpAddr := fs.String("http", "", "host:port for streamable HTTP transport; empty means stdio")
	authEnabled := fs.Bool("auth", false, "enable HTTP authentication")
	apiKeyAuth := fs.Bool("api-key-auth", false, "enable HTTP API key authentication")
	apiKeyDB := fs.String("api-key-db", "", "Bolt database path for HTTP API key authentication")
	rateLimit := fs.Int("rate-limit", 0, "sustained HTTP requests per second per identity; zero uses defaults")
	oauthEnabled := fs.Bool("oauth", false, "enable HTTP OAuth resource-server authentication")
	oauthIssuer := fs.String("oauth-issuer", "", "OAuth token issuer for HTTP resource-server authentication")
	oauthJWKSURL := fs.String("oauth-jwks-url", "", "OAuth JWKS URL for HTTP resource-server authentication")
	oauthAudience := fs.String("oauth-audience", "", "OAuth resource identifier and required token audience")
	if err := fs.Parse(args); err != nil {
		return serverConfig{}, err
	}

	rateLimitSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "rate-limit" {
			rateLimitSet = true
		}
	})

	config := serverConfig{
		httpAddr:      *httpAddr,
		authEnabled:   *authEnabled,
		apiKeyAuth:    *apiKeyAuth,
		apiKeyDB:      strings.TrimSpace(*apiKeyDB),
		rateLimit:     *rateLimit,
		oauthEnabled:  *oauthEnabled,
		oauthIssuer:   strings.TrimSpace(*oauthIssuer),
		oauthJWKSURL:  strings.TrimSpace(*oauthJWKSURL),
		oauthAudience: strings.TrimSpace(*oauthAudience),
	}
	// Whitespace-only is a fatal error; unset (empty) means stdio.
	if config.httpAddr != "" && strings.TrimSpace(config.httpAddr) == "" {
		return serverConfig{}, errors.New("-http flag value is whitespace-only")
	}
	if *apiKeyDB != config.apiKeyDB {
		return serverConfig{}, errors.New("-api-key-db flag value must not contain leading or trailing whitespace")
	}
	if config.rateLimit < 0 {
		return serverConfig{}, errors.New("-rate-limit must not be negative")
	}
	if *oauthIssuer != config.oauthIssuer || *oauthJWKSURL != config.oauthJWKSURL || *oauthAudience != config.oauthAudience {
		return serverConfig{}, errors.New("OAuth flag values must not contain leading or trailing whitespace")
	}
	oauthValuesSet := 0
	for _, value := range []string{config.oauthIssuer, config.oauthJWKSURL, config.oauthAudience} {
		if value != "" {
			oauthValuesSet++
		}
	}
	if config.apiKeyAuth && !config.authEnabled {
		return serverConfig{}, errors.New("-api-key-auth requires -auth")
	}
	if config.oauthEnabled && !config.authEnabled {
		return serverConfig{}, errors.New("-oauth requires -auth")
	}
	if config.authEnabled && !config.apiKeyAuth && !config.oauthEnabled {
		return serverConfig{}, errors.New("-auth requires at least one authentication method: -api-key-auth or -oauth")
	}
	if config.apiKeyAuth && config.apiKeyDB == "" {
		return serverConfig{}, errors.New("-api-key-auth requires -api-key-db")
	}
	if config.apiKeyDB != "" && !config.apiKeyAuth {
		return serverConfig{}, errors.New("-api-key-db requires -api-key-auth")
	}
	if oauthValuesSet != 0 && oauthValuesSet != 3 {
		return serverConfig{}, errors.New("-oauth-issuer, -oauth-jwks-url, and -oauth-audience must be set together")
	}
	if config.oauthEnabled && oauthValuesSet != 3 {
		return serverConfig{}, errors.New("-oauth requires -oauth-issuer, -oauth-jwks-url, and -oauth-audience")
	}
	if oauthValuesSet != 0 && !config.oauthEnabled {
		return serverConfig{}, errors.New("OAuth configuration requires -oauth")
	}
	if config.httpAddr == "" {
		if config.authEnabled || config.apiKeyAuth || config.apiKeyDB != "" || config.oauthEnabled || oauthValuesSet != 0 {
			return serverConfig{}, errors.New("authentication requires -http")
		}
		if rateLimitSet {
			return serverConfig{}, errors.New("-rate-limit requires -http")
		}
	}
	return config, nil
}

func main() {
	config, err := parseServerConfig(os.Args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		logger.InitLogger(logger.PRODUCTION)
		zap.S().Fatalf("failed to parse flags: %v", err)
	}

	if config.httpAddr == "" {
		logger.InitLogger(logger.DEVELOPMENT)
	} else {
		logger.InitLogger(logger.PRODUCTION)
	}
	defer zap.L().Sync() //nolint:errcheck

	//zap.S().Info("Starting MCP Server...")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var oauthValidator *auth.OAuthValidator
	if config.oauthEnabled {
		oauthValidator, err = auth.NewOAuthValidator(auth.OAuthConfig{
			Issuer:   config.oauthIssuer,
			JWKSURL:  config.oauthJWKSURL,
			Audience: config.oauthAudience,
		})
		if err != nil {
			zap.S().Fatalf("Failed to configure OAuth authentication: %v", err)
		}
		if err := oauthValidator.Start(ctx); err != nil {
			zap.S().Fatalf("Failed to initialize OAuth authentication: %v", err)
		}
	}

	assetFolderRoot := os.Getenv("MCP_ASSET_ROOT")
	if assetFolderRoot == "" {
		assetFolderRoot = "assets"
	}

	server, err := internal.BootstrapServer(utils.NewAssetsFinder(assetFolderRoot))
	if err != nil {
		zap.S().Fatalf("Failed to bootstrap server: %v", err)
	}

	if config.httpAddr == "" {
		if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
			zap.S().Fatal(err)
		}
		return
	}

	var store *auth.Store
	if config.apiKeyAuth {
		store, err = auth.OpenDatabase(config.apiKeyDB)
		if err != nil {
			zap.S().Fatalf("Failed to open auth database: %v", err)
		}
	}
	closeStore := func() {
		if store == nil {
			return
		}
		if err := store.Close(); err != nil {
			zap.S().Errorf("Failed to close auth database: %v", err)
		}
		store = nil
	}
	defer closeStore()

	handler := newMCPHandlerWithOAuth(server, oauthValidator)
	switch {
	case store != nil && oauthValidator != nil:
		handler = auth.NewCombinedHandler(handler, store, oauthValidator, config.rateLimit, zap.S())
	case store != nil:
		handler = auth.NewHandler(handler, store, config.rateLimit, zap.S())
	case oauthValidator != nil:
		handler = auth.NewOAuthHandler(handler, oauthValidator, config.rateLimit, zap.S())
	}
	srv := &http.Server{
		Addr:              config.httpAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			closeStore()
			zap.S().Fatalf("http shutdown: %v", err)
		}
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			closeStore()
			zap.S().Fatal(err)
		}
	}
	closeStore()
}
