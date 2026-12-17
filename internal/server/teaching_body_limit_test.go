package server

import (
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/valyala/fasthttp"
)

func TestTeachingBodyLimit(t *testing.T) {
	app := fiber.New(NewFiberConfig())
	app.Use(BodyLimitGuard(8 << 20))
	app.Post("/*", func(c *fiber.Ctx) error { return c.SendStatus(204) })
	for _, tc := range []struct {
		path    string
		n, want int
	}{
		{"/api/teacher/teaching/packages", 6 << 20, 204},
		{"/api/admin/teaching/packages/", 6 << 20, 204},
		{"/api/teacher/teaching/packages", 9 << 20, 413},
		{"/api/teacher/teaching/packages/99/blueprint/preview", 5 << 20, 204},
		{"/api/teacher/teaching/packages/99/blueprint/preview", 6 << 20, 413},
		{"/api/admin/teaching/packages/99/blueprint/preview", 5 << 20, 204},
		{"/api/teacher/teaching/packages/99/blueprint", 4 << 20, 413},
	} {
		// Assert the response before a deliberate transport close on unread bodies.
		ctx := new(fasthttp.RequestCtx)
		ctx.Request.SetRequestURI(tc.path)
		ctx.Request.Header.SetMethod("POST")
		ctx.Request.Header.SetContentLength(tc.n)
		app.Handler()(ctx)
		if got := ctx.Response.StatusCode(); got != tc.want {
			t.Fatalf("%s len=%d got %d want %d", tc.path, tc.n, got, tc.want)
		}
	}
}
