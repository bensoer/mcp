package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"mcp/internal/utils"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	GetStandardName        = "get_standard"
	GetStandardDescription = "Returns the full document (frontmatter + body) for one standards:// URI. Use search_standards or discover_standards first to find valid standards:// URIs."
)

type GetStandardInput struct {
	URI string `json:"uri,omitempty" jsonschema:"Full standards:// URI to retrieve. Use search_standards or discover_standards to find valid URIs."`
}

type GetStandardOutput struct {
	URI      string `json:"uri"`
	Contents string `json:"contents"`
}

// getStandard is an unexported helper that does the actual work. It is
// NOT the tool itself — the closure passed to mcp.AddTool below is. Keeping
// the helper unexported signals that nothing outside this package should
// call it directly.
func getStandard(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in GetStandardInput,
	finder utils.AssetsFinder,
) (*mcp.CallToolResult, GetStandardOutput, error) {
	uri := strings.TrimSpace(in.URI)
	if uri == "" {
		return nil, GetStandardOutput{}, errors.New(
			"uri is required: pass a full standards:// URI. Use search_standards or discover_standards to find valid URIs",
		)
	}

	if !strings.HasPrefix(uri, "standards://") {
		message := fmt.Sprintf(
			"uri %q has the wrong scheme: get_standard requires a standards:// URI. Use search_standards or discover_standards to find valid standards URIs",
			in.URI,
		)
		if strings.HasPrefix(uri, "workflows://") {
			message += ". Use get_workflow or search_workflows for workflows:// URIs"
		}
		return nil, GetStandardOutput{}, errors.New(message)
	}

	contents, found, err := GetContentsByURI(finder, uri, "standards://")
	if err != nil {
		return nil, GetStandardOutput{}, fmt.Errorf("failed to get standard %q: %w", uri, err)
	}
	if !found {
		suggestions, err := FindSimilarURIs(finder, uri, "standards://", 3)
		if err != nil {
			return nil, GetStandardOutput{}, fmt.Errorf("failed to find similar standard URIs for %q: %w", uri, err)
		}

		message := fmt.Sprintf("unknown standards:// URI %q", uri)
		if len(suggestions) > 0 {
			uris := make([]string, 0, len(suggestions))
			for _, suggestion := range suggestions {
				uris = append(uris, suggestion.URI)
			}
			message += fmt.Sprintf(". Did you mean: %s?", strings.Join(uris, ", "))
		}
		message += ". Use search_standards or discover_standards to find valid URIs"
		return nil, GetStandardOutput{}, errors.New(message)
	}

	return nil, GetStandardOutput{
		URI:      uri,
		Contents: string(contents),
	}, nil
}

// RegisterGetStandardBootstrap wires the helper into the server. The
// closure captures `finder` and is what actually gets registered as the tool.
// The "Bootstrap" suffix makes the intent explicit: this function bootstraps
// the tool into the server.
func RegisterGetStandardBootstrap(server *mcp.Server, finder utils.AssetsFinder) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        GetStandardName,
		Description: GetStandardDescription,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in GetStandardInput) (*mcp.CallToolResult, GetStandardOutput, error) {
		return getStandard(ctx, req, in, finder)
	})
}
