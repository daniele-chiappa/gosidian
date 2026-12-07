package plugins

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// A plugin's result may carry its files, base64, up to max_plugin_files_bytes
// (100 MiB by default): mcp-go's client reads at most 32 MiB of a message
// since 1.5, and such a result failed (ErrMessageTooLarge) where it came
// through before. The bound follows the registry's limits.
func TestRegistry_AResultPast32MiB(t *testing.T) {
	s := server.NewMCPServer("conv", "1.0.0", server.WithToolCapabilities(false))
	obj := map[string]any{"type": "object"}
	s.AddTool(mcp.NewTool(ManifestTool), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		b, _ := json.Marshal(map[string]any{
			"name": "conv", "version": "1.0", "gosidian": 1,
			"tools":       []any{map[string]any{"name": "convert", "access": "read", "input_schema": obj}},
			"permissions": map[string]any{"network": []string{}},
		})
		return mcp.NewToolResultText(string(b)), nil
	})
	file := make([]byte, 30<<20) // 40 MiB of base64
	s.AddTool(mcp.NewTool("convert"), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{mcp.NewEmbeddedResource(mcp.BlobResourceContents{
			URI: "file:///pages.zip", MIMEType: "application/zip", Blob: base64.StdEncoding.EncodeToString(file),
		})}}, nil
	})
	ts := httptest.NewServer(server.NewStreamableHTTPServer(s))
	t.Cleanup(ts.Close)

	ctx := context.Background()
	reg, err := New([]Config{{Name: "conv", URL: ts.URL + "/mcp"}}, t.TempDir(), nil, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	reg.Check(ctx)
	st, _ := reg.State("conv")
	if _, err := reg.Accept(ctx, "conv", st.SHA, "test"); err != nil {
		t.Fatal(err)
	}
	res, err := reg.CallTool(ctx, "conv", "convert", nil, nil)
	if err != nil {
		t.Fatalf("a 30 MiB file in a result: %v", err)
	}
	if len(res.Content) != 1 {
		t.Fatalf("content %d", len(res.Content))
	}
	blob, _ := mcp.AsEmbeddedResource(res.Content[0])
	if b, _ := mcp.AsBlobResourceContents(blob.Resource); b == nil || len(b.Blob) != base64.StdEncoding.EncodedLen(len(file)) {
		t.Errorf("the file came back cut")
	}
}
