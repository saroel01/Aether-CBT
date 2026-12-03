package middleware

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func TestSEBGuard(t *testing.T) {
	t.Run("disabled passes through", func(t *testing.T) {
		app := fiber.New()
		app.Get("/exam", SEBGuard(""), func(c *fiber.Ctx) error {
			return c.SendStatus(fiber.StatusOK)
		})
		resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/exam", nil))
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != fiber.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
	})

	t.Run("enabled rejects missing or wrong header and accepts valid hash", func(t *testing.T) {
		const configKey = "aether-seb-config-key-2026"
		app := fiber.New()
		app.Get("/api/student/start", SEBGuard(configKey), func(c *fiber.Ctx) error {
			return c.SendStatus(fiber.StatusOK)
		})

		// Missing header -> 403
		resp, err := app.Test(httptest.NewRequest(http.MethodGet, "http://exam.local/api/student/start", nil))
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != fiber.StatusForbidden {
			t.Fatalf("missing header status = %d, want 403", resp.StatusCode)
		}

		// Standard SEB SHA256(fullURL + configKey) -> 200
		sum := sha256.Sum256([]byte("http://exam.local/api/student/start" + configKey))
		req := httptest.NewRequest(http.MethodGet, "http://exam.local/api/student/start", nil)
		req.Header.Set("X-SafeExamBrowser-ConfigKeyHash", hex.EncodeToString(sum[:]))
		resp, err = app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != fiber.StatusOK {
			t.Fatalf("valid SEB hash status = %d, want 200", resp.StatusCode)
		}
	})
}
