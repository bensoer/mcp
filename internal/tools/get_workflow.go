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
	GetWorkflowName        = "get_workflow"
	GetWorkflowDescription = "Returns the full workflow document (frontmatter + body) for one workflows:// URI. Use search_workflows or discover_workflows first to find valid URIs."
)

type GetWorkflowInput struct {
	URI string `json:"uri" jsonschema:"Full workflows:// URI. Required."`
}

type GetWorkflowOutput struct {
	URI      string `json:"uri" jsonschema:"The exact workflows:// URI that was read."`
	Contents string `json:"contents" jsonschema:"The complete workflow Markdown document, including frontmatter and body."`
}

// getWorkflow is an unexported helper that does the actual work. It is
// NOT the tool itself — the closure passed to mcp.AddTool below is. Keeping
// the helper unexported signals that nothing outside this package should
// call it directly.
func getWorkflow(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in GetWorkflowInput,
	finder utils.AssetsFinder,
) (*mcp.CallToolResult, GetWorkflowOutput, error) {
	uri := strings.TrimSpace(in.URI)
	if uri == "" {
		return nil, GetWorkflowOutput{}, fmt.Errorf("uri is required: pass a full workflows://… URI. Use search_workflows or discover_workflows to find valid URIs")
	}

	if !strings.HasPrefix(uri, "workflows://") {
		if strings.HasPrefix(uri, "standards://") {
			return nil, GetWorkflowOutput{}, fmt.Errorf("uri %q has the wrong scheme: expected workflows://. Use get_standard or search_standards for standards:// URIs; use search_workflows or discover_workflows to find valid workflows:// URIs", uri)
		}
		return nil, GetWorkflowOutput{}, fmt.Errorf("uri %q has the wrong scheme: expected workflows://. Use search_workflows or discover_workflows to find valid workflows:// URIs", uri)
	}

	contents, found, err := GetContentsByURI(finder, uri, "workflows://")
	if err != nil {
		return nil, GetWorkflowOutput{}, fmt.Errorf("failed to get workflow %q: %w", uri, err)
	}
	if !found {
		suggestions, err := FindSimilarURIs(finder, uri, "workflows://", 3)
		if err != nil {
			return nil, GetWorkflowOutput{}, fmt.Errorf("failed to find similar workflow URIs for %q: %w", uri, err)
		}

		message := fmt.Sprintf("unknown workflows:// URI %q", uri)
		if len(suggestions) > 0 {
			uris := make([]string, 0, len(suggestions))
			for _, suggestion := range suggestions {
				uris = append(uris, suggestion.URI)
			}
			message += fmt.Sprintf(". Did you mean: %s?", strings.Join(uris, ", "))
		}
		message += ". Use search_workflows or discover_workflows to find valid URIs"
		return nil, GetWorkflowOutput{}, errors.New(message)
	}

	return nil, GetWorkflowOutput{
		URI:      uri,
		Contents: string(contents),
	}, nil
}

// RegisterGetWorkflowBootstrap wires the helper into the server. The
// closure captures `finder` and is what actually gets registered as the tool.
// The "Bootstrap" suffix makes the intent explicit: this function bootstraps
// the tool into the server.
func RegisterGetWorkflowBootstrap(server *mcp.Server, finder utils.AssetsFinder) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        GetWorkflowName,
		Description: GetWorkflowDescription,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in GetWorkflowInput) (*mcp.CallToolResult, GetWorkflowOutput, error) {
		return getWorkflow(ctx, req, in, finder)
	})
}
