package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Exercise the same server and fixture as the HTTP scenario, but through the
// built SPA. Only the package is synthetic; no API responses are mocked.
func TestBrowserSmoke(t *testing.T) {
	if os.Getenv("AETHER_TEST_CHROME") == "" {
		t.Skip("set AETHER_TEST_CHROME to a Chromium executable")
	}
	t.Chdir("../..")
	if _, err := os.Stat("web/build/index.html"); err != nil {
		t.Fatal(err)
	}
	err := runLanReadinessScenario(readinessOptions{concurrency: 1, browserSmoke: func(workDir, baseURL string) error {
		cmd := exec.CommandContext(t.Context(), "python3", "tests/load/browser_smoke.py", baseURL, filepath.Join(workDir, "data", "cbt_aether.db"))
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		return cmd.Run()
	}})
	if err != nil {
		t.Fatal(err)
	}
}
