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
| Tools | `internal/tools/` | Discover and search standards/workflows, retrieve full documents by URI, and suggest close URIs for unknown inputs |
| Payload | `assets/` | Markdown registered as resources |

Resource reads return the full file, including frontmatter. New documents do not need Go changes. The server reads `assets/` once at startup.

HTTP deployments in a cluster use the `charts/mcp` Helm chart and the same server binary; the chart does not introduce a second binary. The CLI's `-auth` flag is the global authentication switch. `-api-key-auth` selects the optional Bolt-backed `internal/auth` wrapper, which sits in front of `/mcp` and exposes `/register`; its database path defaults to `keys.db` and can be overridden with `-api-key-db`. `-oauth` selects OAuth resource-server validation. The chart's `auth.enabled` value mirrors the global switch, while `auth.apikey.enabled` and `auth.oauth.enabled` select methods. The chart mounts a PersistentVolumeClaim for the Bolt file, and applies the single-replica/Recreate/HPA restrictions, only when both global authentication and API-key authentication are enabled.

When `-oauth` and the three `-oauth-*` configuration flags are set, `internal/auth` validates JWT bearer access tokens against a remote JWKS, the configured issuer, and the configured audience. It checks expiration and not-before claims and requires a subject for rate-limit identity. The same wrapper can accept either an API key or an OAuth token. OAuth mode also serves RFC 9728 protected-resource metadata publicly at `/.well-known/oauth-protected-resource` and includes that metadata URL in `401` challenges. OAuth mode is stateless and does not use Bolt storage.
