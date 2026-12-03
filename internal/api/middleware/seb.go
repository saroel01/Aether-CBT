package middleware

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"

	"github.com/gofiber/fiber/v2"
)

// SEBGuard enforces optional Safe Exam Browser (SEB) verification when
// expectedConfigKey is configured (non-empty).
//
// Safe Exam Browser sends X-SafeExamBrowser-ConfigKeyHash = SHA256(fullRequestURL + configKey).
// For simpler school deployments, this middleware accepts either:
//   - a valid per-request SEB hash: SHA256(c.OriginalURLFull + expectedConfigKey) matching
//     X-SafeExamBrowser-ConfigKeyHash, OR
//   - a direct constant-time match of X-SafeExamBrowser-ConfigKeyHash against expectedConfigKey
//     (when an operator configures a precomputed static token/proxy header).
//
// When expectedConfigKey is empty, SEBGuard is a zero-overhead pass-through.
func SEBGuard(expectedConfigKey string) fiber.Handler {
	expected := strings.ToLower(strings.TrimSpace(expectedConfigKey))
	if expected == "" {
		return func(c *fiber.Ctx) error {
			return c.Next()
		}
	}

	return func(c *fiber.Ctx) error {
		header := strings.ToLower(strings.TrimSpace(c.Get("X-SafeExamBrowser-ConfigKeyHash")))
		if header == "" {
			header = strings.ToLower(strings.TrimSpace(c.Get("X-SafeExamBrowser-RequestHash")))
		}
		if header == "" {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"status":  "error",
				"message": "Akses ujian ini mewajibkan Safe Exam Browser (SEB).",
			})
		}

		// Direct match (static key/proxy mode).
		if subtle.ConstantTimeCompare([]byte(header), []byte(expected)) == 1 {
			return c.Next()
		}

		// Standard SEB hash: SHA256(fullURL + configKey)
		orig := c.OriginalURL()
		fullURL := orig
		if !strings.HasPrefix(orig, "http://") && !strings.HasPrefix(orig, "https://") {
			fullURL = c.Protocol() + "://" + c.Hostname() + orig
		}
		sum := sha256.Sum256([]byte(fullURL + expected))
		computed := hex.EncodeToString(sum[:])
		if subtle.ConstantTimeCompare([]byte(header), []byte(computed)) == 1 {
			return c.Next()
		}

		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"status":  "error",
			"message": "Konfigurasi Safe Exam Browser (SEB) tidak valid.",
		})
	}
}
