package main

import (
	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/server"
)

const globalBodyLimit = server.GlobalBodyLimit

func newFiberConfig() fiber.Config {
	return server.NewFiberConfig()
}

func staticCacheControl() fiber.Handler {
	return server.StaticCacheControl()
}

func bodyLimitGuard(uploadMax int64) fiber.Handler {
	return server.BodyLimitGuard(uploadMax)
}
