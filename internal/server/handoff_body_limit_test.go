package server

import (
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/valyala/fasthttp"

	"github.com/saroel01/aether-cbt/internal/handoff"
)

func TestHandoffBodyGuard(t *testing.T) {
	app := fiber.New(NewFiberConfig())
	app.Use(BodyLimitGuard(8 << 20))
	app.All("/*", func(c *fiber.Ctx) error { return c.SendStatus(204) })
	for _, tc := range []struct {
		method, path string
		size, want   int
	}{
		{"POST", "/api/admin/handoff/import", handoff.MaxEnvelope + 65536, 204},
		{"POST", "/api/admin/handoff/import/", handoff.MaxEnvelope + 65537, 413},
		{"POST", "/api/admin/handoff/import", -1, 411},
		{"PUT", "/api/admin/handoff/import", 3 << 20, 413},
		{"POST", "/api/admin/handoff/peers", 3 << 20, 413},
		{"POST", "/api/admin/handoff/import/other", 3 << 20, 413},
	} {
		ctx := new(fasthttp.RequestCtx)
		ctx.Request.SetRequestURI(tc.path)
		ctx.Request.Header.SetMethod(tc.method)
		ctx.Request.Header.SetContentLength(tc.size)
		app.Handler()(ctx)
		if got := ctx.Response.StatusCode(); got != tc.want {
			t.Fatalf("%s %s %d got %d, want %d", tc.method, tc.path, tc.size, got, tc.want)
		}
	}
}
