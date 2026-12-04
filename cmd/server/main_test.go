package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBinaryStartsAndExitsOnEOF(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "sift")

	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building: %v\n%s", err, out)
	}

	dbPath := filepath.Join(dir, "sift.db")
	run := exec.Command(bin)
	run.Env = append(os.Environ(), "SIFT_DB_PATH="+dbPath)
	run.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}` + "\n")
	out, err := run.Output()
	if err != nil {
		t.Fatalf("running: %v", err)
	}

	if !strings.Contains(string(out), `"id":1`) {
		t.Errorf("expected a ping response on stdout, got %q", out)
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Errorf("database not created at SIFT_DB_PATH: %v", err)
	}
}
