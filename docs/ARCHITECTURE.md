# Architecture — mcp

```mermaid
graph TD
    Client[MCP client] <-->|stdio JSON-RPC| Main[cmd/main.go]
    Client[MCP client] -->|streamable HTTP /mcp| Main
    Main --> Bootstrap[internal.BootstrapServer]
    Bootstrap --> Finder[AssetsFinder]
    Bootstrap --> Tools[internal/tools]
    Finder -->|walk *.md| Assets[(assets/)]
    Bootstrap -->|parse YAML| FM[FrontMatter]
    Tools --> Finder
```

| Component | Path | Role |
|-----------|------|------|
| Entrypoint | `cmd/main.go` | Logger, asset root, stdio or streamable HTTP server |
| Authentication | `internal/auth/` | Optional Bolt-backed API keys, OAuth 2.1 JWT resource-server validation, and in-memory rate limits for HTTP |
| Bootstrap | `internal/server.go` | Register resources and tools |
| Assets | `internal/utils/assets.go` | Walk and read `assets/` or `MCP_ASSET_ROOT` |
| Models | `internal/models/` | YAML frontmatter |
| Tools | `internal/tools/` | discover/search standards and workflows |
| Payload | `assets/` | Markdown registered as resources |

Resource reads return the full file, including frontmatter. New documents do not need Go changes. The server reads `assets/` once at startup.

HTTP deployments in a cluster use the `charts/mcp` Helm chart and the same server binary; the chart does not introduce a second binary. When `-auth` is set, an optional `internal/auth` wrapper sits in front of `/mcp` and also exposes `/register`; the chart mounts a PersistentVolumeClaim for the Bolt file only when `auth.enabled` is true.

When the three `-oauth-*` flags are set, `internal/auth` validates JWT bearer access tokens against a remote JWKS, the configured issuer, and the configured audience. It checks expiration and not-before claims and requires a subject for rate-limit identity. The same wrapper can accept either an API key or an OAuth token. OAuth mode also serves RFC 9728 protected-resource metadata publicly at `/.well-known/oauth-protected-resource` and includes that metadata URL in `401` challenges. OAuth mode is stateless and does not use Bolt storage.
