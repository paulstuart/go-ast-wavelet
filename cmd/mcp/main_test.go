package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func TestLineResultsNameTheirFile(t *testing.T) {
	tests := []struct {
		name    string
		handler server.ToolHandlerFunc
		key     string
	}{
		{"structural_boundaries", handleStructuralBoundaries, "boundaries"},
		{"analyze_package", handleAnalyzePackage, "line_hotspots"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var req mcp.CallToolRequest
			req.Params.Arguments = map[string]any{"dir": "../../samples/simple"}
			res, err := tt.handler(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			text := res.Content[0].(mcp.TextContent).Text
			var out map[string]json.RawMessage
			if err := json.Unmarshal([]byte(text), &out); err != nil {
				t.Fatalf("%v: %s", err, text)
			}
			var items []struct {
				File string `json:"file"`
				Line int    `json:"line"`
			}
			if err := json.Unmarshal(out[tt.key], &items); err != nil {
				t.Fatal(err)
			}
			if len(items) == 0 {
				t.Fatalf("no %s returned", tt.key)
			}
			for _, it := range items {
				if it.File != "main.go" && it.File != "util.go" {
					t.Errorf("line %d has file %q, want main.go or util.go", it.Line, it.File)
				}
			}
		})
	}
}

func TestFindSimilarFunctionsHonorsLowThreshold(t *testing.T) {
	count := func(threshold float64) int {
		t.Helper()
		var req mcp.CallToolRequest
		req.Params.Arguments = map[string]any{"dir": "../../samples/simple", "threshold": threshold}
		res, err := handleFindSimilarFunctions(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		var out struct {
			Pairs []json.RawMessage `json:"pairs"`
		}
		if err := json.Unmarshal([]byte(res.Content[0].(mcp.TextContent).Text), &out); err != nil {
			t.Fatal(err)
		}
		return len(out.Pairs)
	}
	// Six functions make 15 pairs, and every cosine similarity is at least -1.
	if got := count(-1); got != 15 {
		t.Errorf("threshold -1 returned %d pairs, want all 15", got)
	}
}

func TestRound2(t *testing.T) {
	for in, want := range map[float64]float64{4.126: 4.13, -4.126: -4.13, -4.121: -4.12, 0: 0} {
		if got := round2(in); got != want {
			t.Errorf("round2(%v) = %v, want %v", in, got, want)
		}
	}
}
