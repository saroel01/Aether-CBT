package handlers

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

func startHandoffTestProxy(t *testing.T, app *fiber.App, nginx string) string {
	t.Helper()
	upstream, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Listener(upstream) }()
	t.Cleanup(func() {
		_ = app.Shutdown()
		_ = upstream.Close()
	})
	front, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := front.Addr().String()
	_ = front.Close()
	template, err := os.ReadFile("../../../deploy/vps/nginx-location.conf")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	config := fmt.Sprintf(`daemon off;
master_process off;
error_log "%s";
pid "%s";
events {}
http {
access_log off;
client_body_temp_path "%s/body";
proxy_temp_path "%s/proxy";
fastcgi_temp_path "%s/fastcgi";
uwsgi_temp_path "%s/uwsgi";
scgi_temp_path "%s/scgi";
server {
listen %s;
%s
} }`, filepath.Join(dir, "nginx.error"), filepath.Join(dir, "nginx.pid"), dir, dir, dir, dir, dir, addr,
		strings.ReplaceAll(string(template), "127.0.0.1:3080", upstream.Addr().String()))
	path := filepath.Join(dir, "nginx.conf")
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(nginx, "-p", dir, "-t", "-c", path).CombinedOutput(); err != nil {
		t.Fatalf("invalid deployment template: %v: %s", err, out)
	}
	cmd := exec.Command(nginx, "-p", dir, "-c", path)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	for range 50 {
		if conn, err := net.DialTimeout("tcp4", addr, 50*time.Millisecond); err == nil {
			_ = conn.Close()
			return "http://" + addr
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("Nginx did not start on the test listener")
	return ""
}
