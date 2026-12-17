package handlers

import (
	"errors"

	"github.com/gofiber/fiber/v2"
)

var errScopeForbidden = errors.New("role not allowed")

// Admin reports are tenant-wide. Teachers use separate class/subject scopes.
func resultScope(c *fiber.Ctx) (string, []any, error) {
	role, _ := c.Locals("role").(string)
	switch role {
	case "admin", "superadmin":
		return "", nil, nil
	default:
		return "", nil, errScopeForbidden
	}
}
