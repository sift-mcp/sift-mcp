package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"sift/internal/database"
	"sift/internal/server"
)

func TestFactoryServesAllTools(t *testing.T) {
	provider, err := database.NewSQLiteProvider(filepath.Join(t.TempDir(), "sift.db"))
	if err != nil {
		t.Fatalf("opening database: %v", err)
	}
	t.Cleanup(func() {
		if err := provider.Close(); err != nil {
			t.Errorf("closing database: %v", err)
		}
	})
	if err := database.Migrate(provider); err != nil {
		t.Fatalf("migrating: %v", err)
	}

	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n")
	var out bytes.Buffer
	if err := server.NewFactory(provider).CreateMCPServer().Serve(context.Background(), in, &out); err != nil {
		t.Fatalf("serving: %v", err)
	}

	var resp struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("decoding %q: %v", out.String(), err)
	}

	want := []string{"ingest_report", "analyze_results", "get_failure_history", "get_flaky_tests", "get_report_stats", "get_severity_trend"}
	got := make(map[string]bool)
	for _, tool := range resp.Result.Tools {
		got[tool.Name] = true
	}
	for _, name := range want {
		if !got[name] {
			t.Errorf("tool %q not registered", name)
		}
	}
}
