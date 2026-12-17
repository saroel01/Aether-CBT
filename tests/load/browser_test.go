package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the same server and fixture as the HTTP scenario, but through the
// built SPA. Only the tiny quiz player is synthetic; no API responses are mocked.
func TestBrowserSmoke(t *testing.T) {
	if os.Getenv("AETHER_TEST_CHROME") == "" {
		t.Skip("set AETHER_TEST_CHROME to a Chromium executable")
	}
	t.Chdir("../..")
	if _, err := os.Stat("web/build/index.html"); err != nil {
		t.Fatal(err)
	}
	err := runLanReadinessScenario(readinessOptions{concurrency: 1, browserSmoke: func(workDir, baseURL string) error {
		index := filepath.Join(workDir, "data", "soal", "default", "pkg-load-1", "index.html")
		html, _ := buildMockISpringHTMLWithKey()
		body := `<button id="send">Kirim jawaban contoh</button><script>
 document.getElementById('send').onclick = () => fetch('/api/ispring/webhook', {
 method:'POST', body:new URLSearchParams({sp:'10', tp:'10', dr:'` + validXML + `'}).toString()
 });
 </script>`
		if err := os.WriteFile(index, []byte(strings.Replace(html, "</body>", body+"</body>", 1)), 0644); err != nil {
			return err
		}
		cmd := exec.CommandContext(t.Context(), "python3", "tests/load/browser_smoke.py", baseURL, filepath.Join(workDir, "data", "cbt_aether.db"))
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		return cmd.Run()
	}})
	if err != nil {
		t.Fatal(err)
	}
}
