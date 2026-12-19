package tools

import (
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestGetStandardReturnsFullDocument(t *testing.T) {
	contents := validAssetYAML("standards://test/full", "Full Standard")
	mock := &mockAssetsFinder{
		paths: []string{"standard.md", "workflow.md"},
		contents: map[string]string{
			"standard.md": contents,
			"workflow.md": validAssetYAML("workflows://test/full", "Full Workflow"),
		},
	}

	_, output, err := getStandard(t.Context(), nil, GetStandardInput{URI: "standards://test/full"}, mock)
	if err != nil {
		t.Fatalf("getStandard() error: %v", err)
	}
	if output.URI != "standards://test/full" {
		t.Errorf("URI = %q, want %q", output.URI, "standards://test/full")
	}
	if output.Contents != contents {
		t.Errorf("contents mismatch:\ngot:  %q\nwant: %q", output.Contents, contents)
	}
	if !strings.Contains(output.Contents, "uri: standards://test/full") {
		t.Error("contents do not include frontmatter")
	}
}

func TestGetStandardValidationErrors(t *testing.T) {
	mock := &mockAssetsFinder{
		paths: []string{"workflow.md"},
		contents: map[string]string{
			"workflow.md": validAssetYAML("workflows://test/full", "Full Workflow"),
		},
	}

	tests := []struct {
		name      string
		uri       string
		wantParts []string
		notWanted []string
	}{
		{
			name:      "blank URI",
			uri:       "   ",
			wantParts: []string{"uri is required", "standards://", "search_standards", "discover_standards"},
			notWanted: []string{"Did you mean"},
		},
		{
			name:      "workflow scheme",
			uri:       "workflows://test/full",
			wantParts: []string{"workflows://test/full", "standards://", "search_standards", "discover_standards", "get_workflow", "search_workflows"},
			notWanted: []string{"Did you mean"},
		},
		{
			name:      "unknown standards URI",
			uri:       "standards://test/missing",
			wantParts: []string{"standards://test/missing", "search_standards", "discover_standards"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, output, err := getStandard(t.Context(), nil, GetStandardInput{URI: tt.uri}, mock)
			if err == nil {
				t.Fatal("getStandard() expected an error")
			}
			if output.URI != "" || output.Contents != "" {
				t.Errorf("output = %#v, want zero value on error", output)
			}
			for _, part := range tt.wantParts {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("error %q does not contain %q", err.Error(), part)
				}
			}
			for _, part := range tt.notWanted {
				if strings.Contains(err.Error(), part) {
					t.Errorf("error %q unexpectedly contains %q", err.Error(), part)
				}
			}
		})
	}
}

func TestGetStandardUnknownURIIncludesSimilarURI(t *testing.T) {
	mock := &mockAssetsFinder{
		paths: []string{"standard.md", "workflow.md"},
		contents: map[string]string{
			"standard.md": validAssetYAML("standards://git/commit-messages", "Commit Messages Standard"),
			"workflow.md": validAssetYAML("workflows://git/commit-messages", "Commit Messages Workflow"),
		},
	}
	inputURI := "standards://git/commit-mesages"

	_, _, err := getStandard(t.Context(), nil, GetStandardInput{URI: inputURI}, mock)
	if err == nil {
		t.Fatal("getStandard() expected error for unknown uri")
	}
	if !strings.Contains(err.Error(), "Did you mean: standards://git/commit-messages") {
		t.Errorf("error = %q, want a standards-scoped suggestion", err)
	}
	if strings.Contains(err.Error(), "workflows://git/commit-messages") {
		t.Errorf("error = %q, want no workflows:// suggestion", err)
	}
}

func TestGetStandardUnknownURIWithoutCloseMatch(t *testing.T) {
	mock := &mockAssetsFinder{
		paths: []string{"messages.md", "staging.md"},
		contents: map[string]string{
			"messages.md": validAssetYAML("standards://git/commit-messages", "Commit Messages Standard"),
			"staging.md":  validAssetYAML("standards://git/commit-staging", "Commit Staging Standard"),
		},
	}

	_, _, err := getStandard(t.Context(), nil, GetStandardInput{URI: "standards://git/pull-requests"}, mock)
	if err == nil {
		t.Fatal("getStandard() expected error for unknown uri")
	}
	if strings.Contains(err.Error(), "Did you mean") {
		t.Errorf("error = %q, want no suggestion for an unrelated topic", err)
	}
	if !strings.Contains(err.Error(), "search_standards") {
		t.Errorf("error = %q, want search_standards guidance", err)
	}
}

func TestGetStandardCallTool(t *testing.T) {
	contents := validAssetYAML("standards://test/full", "Full Standard")
	mock := &mockAssetsFinder{
		paths: []string{"standard.md"},
		contents: map[string]string{
			"standard.md": contents,
		},
	}
	ctx, cs := newConnectedClient(t, mock)

	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("cs.ListTools() error: %v", err)
	}
	found := false
	for _, tool := range tools.Tools {
		if tool.Name == GetStandardName {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("tools/list does not include %q", GetStandardName)
	}

	var output GetStandardOutput
	unwrapToolResult(t, ctx, cs, GetStandardName, map[string]any{"uri": "standards://test/full"}, &output)
	if output.URI != "standards://test/full" {
		t.Errorf("URI = %q, want %q", output.URI, "standards://test/full")
	}
	if output.Contents != contents {
		t.Errorf("contents mismatch:\ngot:  %q\nwant: %q", output.Contents, contents)
	}

	result, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      GetStandardName,
		Arguments: map[string]any{},
	})
	if err != nil {
		t.Fatalf("missing uri should reach the tool handler, got client error: %v", err)
	}
	if !result.IsError {
		t.Fatal("missing uri returned a successful tool result")
	}
	if len(result.Content) == 0 {
		t.Fatal("missing uri returned no error content")
	}
	textContent, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("missing uri error content has type %T, want *mcp.TextContent", result.Content[0])
	}
	if !strings.Contains(textContent.Text, "uri is required") {
		t.Errorf("missing uri error = %q, want uri-required guidance", textContent.Text)
	}
}
