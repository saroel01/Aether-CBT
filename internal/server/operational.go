package server

import (
	"context"
	"database/sql"
	"os"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"
)

func newLoginLimiter(max int, key func(*fiber.Ctx) string) fiber.Handler {
	return limiter.New(limiter.Config{
		Max:          max,
		Expiration:   time.Minute,
		KeyGenerator: key,
		LimitReached: func(c *fiber.Ctx) error {
			return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{
				"status":  "error",
				"message": "Terlalu banyak percobaan masuk. Tunggu sebentar, lalu coba lagi.",
			})
		},
	})
}

// readinessProbe is installed only after DB migrations, durable intake recovery,
// and package/legacy queue directory initialization. The Engine launches workers
// before it serves the socket. The probe checks directory presence and a bounded
// read against the intake schema, not write capacity or delivery of any result.
// Keep the student-facing liveness check separate and free of database I/O.
func readinessProbe(database *sql.DB, dirs ...string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		c.Set(fiber.HeaderCacheControl, "no-store")
		notReady := func() error {
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"status": "not_ready"})
		}
		for _, dir := range dirs {
			info, err := os.Stat(dir)
			if err != nil || !info.IsDir() {
				return notReady()
			}
		}
		ctx, cancel := context.WithTimeout(c.UserContext(), 750*time.Millisecond)
		defer cancel()
		var exists bool
		if err := database.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM submission_intake)").Scan(&exists); err != nil {
			return notReady()
		}
		return c.JSON(fiber.Map{"status": "ready"})
	}
}
