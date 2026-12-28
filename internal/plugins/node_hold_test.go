package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/gosidian/gosidian/internal/pipeline"
)

func TestWaitOf(t *testing.T) {
	if _, ok := waitOf(map[string]any{"cost": 0.1}); ok {
		t.Error("an error without wait holds")
	}
	if _, ok := waitOf(map[string]any{"wait": false}); ok {
		t.Error("wait: false holds")
	}
	if until, ok := waitOf(map[string]any{"wait": true}); !ok || !until.IsZero() {
		t.Errorf("wait: true: %v %v", until, ok)
	}
	if until, ok := waitOf(map[string]any{"wait": map[string]any{"reason": "quota", "until": "2026-11-16T00:00:00Z"}}); !ok || !until.Equal(time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("wait with until: %v %v", until, ok)
	}
	if until, ok := waitOf(map[string]any{"wait": map[string]any{"until": "soon"}}); !ok || !until.IsZero() {
		t.Errorf("wait with a time that does not read: %v %v", until, ok)
	}
}

func TestAway(t *testing.T) {
	var hold pipeline.Hold
	if err := away(context.Background(), errors.New("plugin x: connection refused")); !errors.As(err, &hold) {
		t.Errorf("a plugin away is no hold: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := away(ctx, errors.New("context canceled")); errors.As(err, &hold) {
		t.Error("a step out of time is held")
	}
}

// A plugin that answers, with an error of the protocol or more than
// gosidian reads, is not away: the step fails and uses its attempts, it
// does not start its work again for ever.
func TestAnswered(t *testing.T) {
	s := server.NewMCPServer("conv", "1.0.0", server.WithToolCapabilities(false))
	s.AddTool(mcp.NewTool(ManifestTool), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		b, _ := json.Marshal(map[string]any{
			"name": "conv", "version": "1.0", "gosidian": 1,
			"tools":       []any{map[string]any{"name": "convert", "access": "read", "input_schema": map[string]any{"type": "object"}}},
			"permissions": map[string]any{"network": []string{}},
		})
		return mcp.NewToolResultText(string(b)), nil
	})
	s.AddTool(mcp.NewTool("convert"), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return nil, errors.New("page 3: division by zero")
	})
	ts := httptest.NewServer(server.NewStreamableHTTPServer(s))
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
	_, err = reg.CallTool(ctx, "conv", "convert", nil, nil)
	if err == nil || !answered(err) {
		t.Errorf("an error of the plugin's is held: %v", err)
	}
	ts.Close()
	_, err = reg.CallTool(ctx, "conv", "convert", nil, nil)
	if err == nil || answered(err) {
		t.Errorf("a plugin that went is not held: %v", err)
	}
	if err := fmt.Errorf("plugin conv: %w", transport.NewError(transport.ErrMessageTooLarge)); !answered(err) {
		t.Error("an answer too large is held")
	}
}
