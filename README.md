# mcp

Personal [Model Context Protocol](https://modelcontextprotocol.io) server. It serves engineering standards and workflows to AI agents over stdio JSON-RPC, or streamable HTTP with `-http`.

## Prerequisites

- Go 1.27.5+
- GNU Make
- Python 3 (resource harness, stdlib only)
- pre-commit
- Docker
- minikube
- Helm
- kubectl

## Quickstart

```bash
make build
python3 .agents/skills/test-resource-document/scripts/test_resource.py
```

The binary is `./bin/mcp`. Run it from the repository root, or set `MCP_ASSET_ROOT`.

## Tools

The server exposes tools for discovering served documents and, for clients
that cannot call `resources/read`, retrieving a full document by its exact
URI:

| Tool | Purpose |
|------|---------|
| `discover_standards` | List `standards://` document metadata |
| `discover_workflows` | List `workflows://` document metadata |
| `search_standards` | Search standard metadata and document bodies |
| `search_workflows` | Search workflow metadata and document bodies |
| `get_standard` | Return the full Markdown document for one `standards://` URI |

Use `search_standards` or `discover_standards` to find a valid URI before
calling `get_standard`. The returned document includes its YAML frontmatter
and body.

## Connect a client

```json
{
  "mcpServers": {
    "ben-mcp": {
      "command": "/absolute/path/to/mcp/bin/mcp",
      "args": []
    }
  }
}
```

### Run over HTTP

Streamable HTTP negotiates the newest supported MCP spec, `2026-07-28`; older clients still use `initialize` through `2025-11-25`. HTTP is stateless (no session id; `GET /mcp` is 405). TLS is outside the process.

Authentication is opt-in for HTTP. `-auth` is the global authentication switch and must be set before selecting an authentication method. With `-api-key-auth`, `/mcp` requires `Authorization: Bearer <api-key>` and `/register` creates a key for an email address. The Bolt database defaults to `keys.db` in the current working directory; use `-api-key-db <bolt-path>` to override it. Without `-auth`, HTTP remains open and unauthenticated. Stdio always runs without authentication or rate limits.

The HTTP server can instead act as an OAuth 2.1 resource server. Select it with `-oauth` and set all three OAuth configuration flags:

```bash
./bin/mcp -http 127.0.0.1:8080 \
  -auth \
  -oauth \
  -oauth-issuer https://issuer.example.com \
  -oauth-jwks-url https://issuer.example.com/.well-known/jwks.json \
  -oauth-audience https://mcp.example.com/mcp
```

The server fetches and refreshes the configured JWKS, then validates each bearer token's signature, issuer, audience, expiration, not-before time, and subject. The audience must be the MCP resource identifier. OAuth-authenticated requests are rate limited by token subject. Stdio does not accept the authentication flags.

While OAuth is enabled, `GET /.well-known/oauth-protected-resource` is public and returns the RFC 9728 protected-resource metadata. Unauthorized `/mcp` requests return `401 Unauthorized` with a `WWW-Authenticate` challenge that points clients to that metadata document.

API-key and OAuth authentication are independent and can be enabled together. In that mode, `/mcp` accepts a request when either the API key or the OAuth bearer token validates; `/register` remains available for API keys. OAuth-only deployments remain stateless and do not need the Bolt PVC or single-replica constraint.

The CLI authentication flags are a breaking change from the former `-auth <bolt-path>` form. Migrate API-key authentication to `-auth -api-key-auth`, optionally adding `-api-key-db <bolt-path>` when the database should not use the default path.

```bash
make run-http            # builds, then serves on http://127.0.0.1:8080/mcp
./bin/mcp -http 127.0.0.1:8080 -auth -api-key-auth -api-key-db ./keys.db
docker run --rm -p 8080:8080 mcp
```

Register a key once and save the response immediately. The plaintext key is not recoverable later.

```bash
curl -sS -X POST http://127.0.0.1:8080/register \
  -H 'Content-Type: application/json' \
  -d '{"email":"user@example.com"}'
# {"apiKey":"<64-character hex key>"}

curl -H 'Authorization: Bearer <64-character hex key>' \
  http://127.0.0.1:8080/mcp
```

HTTP rate limits are in-memory. Authenticated MCP traffic defaults to 10 requests per second per registered email or OAuth token subject; registration and unauthenticated MCP traffic default to 1 request per second per remote address. Use `-rate-limit <n>` to override both rates.

Connect a client to `http://127.0.0.1:8080/mcp`:

```bash
pi mcp add ben-mcp --url http://127.0.0.1:8080/mcp
claude mcp add --transport http ben-mcp http://127.0.0.1:8080/mcp
```

Pi and Claude (and any MCP host that takes a URL):

```json
{ "mcpServers": { "ben-mcp": { "url": "http://127.0.0.1:8080/mcp" } } }
```

Codex uses TOML:

```toml
[mcp_servers.ben-mcp]
url = "http://127.0.0.1:8080/mcp"
```

Pi project prompts in `.agents/commands/` are loaded through `.pi/settings.json`.

### Run the Kubernetes chart

The Helm chart in `charts/mcp` deploys the same HTTP server image. It enables an
HPA with one to three replicas and uses `ClientIP` session affinity because
MCP sessions are held in memory. Affinity is not a session guarantee: a client
IP change or pod replacement can still interrupt a session.

Chart authentication is off by default. `auth.enabled` is the global switch:
when it is false, neither authentication method is enabled, regardless of the
nested method settings. When it is true, at least one of `auth.apikey.enabled`
or `auth.oauth.enabled` must be enabled.

`auth.apikey.enabled` controls the legacy Bolt-backed API-key method. Enabling
it exposes `/register`, accepts API-key bearer credentials, adds a
`ReadWriteOnce` claim for the Bolt database, passes `-api-key-auth` and
`-api-key-db /data/keys.db` to the container, and forces one replica with the HPA disabled because Bolt's
file lock allows only one process. Disabling it removes the API-key method,
`/register`, the claim, and the single-replica constraint.

`auth.oauth.enabled` controls OAuth resource-server authentication and requires
`issuer`, `audience`, and `jwksUrl` under `auth.oauth`. OAuth-only deployments
remain stateless: they do not create a Bolt claim and can keep the HPA
enabled.

```yaml
auth:
  enabled: true
  apikey:
    enabled: false
  oauth:
    enabled: true
    issuer: https://issuer.example.com
    audience: https://mcp.example.com/mcp
    jwksUrl: https://issuer.example.com/.well-known/jwks.json
```

This chart values layout is a breaking migration from the previous API-key
configuration. Installations that previously used `auth.enabled=true` for API
keys must now set both `auth.enabled=true` and `auth.apikey.enabled=true`.

```bash
make helm-lint  # lint and render the chart without a cluster
make e2e        # recreate minikube and run the in-cluster acceptance suite
make e2e-down   # remove the release and delete only a cluster started by make e2e
```

`make e2e` deletes and recreates the selected minikube profile (`mcp` by
default, or `MINIKUBE_PROFILE` when set) so every run starts from a clean
cluster. It runs the same MCP client workflow against an auth-off release and
a separate authenticated release; the authenticated run additionally verifies
registration, bearer enforcement, identity and remote-address rate limits, and
that `/healthz` remains unlimited. It leaves the cluster running and reports
how to tear it down. The same target runs in GitHub Actions CI.

Published GitHub Releases push the container image to `ghcr.io/bensoer/mcp`
and the Helm chart to `oci://ghcr.io/bensoer/mcp/helm-mcp`. The chart name is
`helm-mcp`, so it does not replace the `mcp` image in that registry. The
packaged chart `.tgz` is also attached to the GitHub Release.

## Tools

| Tool | Purpose |
|------|---------|
| `discover_standards` | List `standards://` resource metadata. |
| `discover_workflows` | List `workflows://` resource metadata. |
| `search_standards` | Search standards metadata and document bodies. |
| `search_workflows` | Search workflow metadata and document bodies. |
| `get_workflow` | Return the full Markdown document, including frontmatter, for one `workflows://` URI. Use `search_workflows` or `discover_workflows` to find valid URIs first. |

## Layout

```
cmd/main.go          entrypoint
internal/            server, tools, asset walker
assets/              markdown payload, not repo instructions
.agents/             rules, skills, and commands for this repo
docs/                context, architecture, decisions, plans
```

Agents changing this repository should start at [AGENTS.md](AGENTS.md).

## Checks

| Target | Purpose |
|--------|---------|
| `make build` | Compile `bin/mcp` |
| `make test` | `go test -v ./...` |
| `make vet` | `go vet` |
| `make lint` | vet + golangci-lint |
| `make vuln` | govulncheck |
| `make fmt` | gofmt |
| `make check` | fmt, typecheck, vet, lint, vuln, race tests |
| `make helm-unittest` | install the pinned helm-unittest plugin and validate rendered manifests |
| `make helm-lint` | helm-unittest, strict Helm lint, and a default-value template render |

```bash
pre-commit install
pre-commit run --all-files
```
