package handlers

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/gofiber/fiber/v2"
	"github.com/saroel01/aether-cbt/internal/utils"
)

var errPg = errors.New("invalid result pagination")

type resultPage struct {
	Page    int  `json:"page"`
	Size    int  `json:"page_size"`
	Total   int  `json:"total"`
	Pending *int `json:"pending,omitempty"`
}

func readResultPage(c *fiber.Ctx) (*resultPage, error) {
	page, size := c.Query("page"), c.Query("page_size")
	if page == "" && size == "" {
		return nil, nil
	}
	out := resultPage{Page: 1, Size: 20}
	for _, f := range []struct {
		raw  string
		dest *int
		max  int
	}{{page, &out.Page, 2147483647}, {size, &out.Size, 100}} {
		if f.raw == "" {
			continue
		}
		n, err := strconv.Atoi(f.raw)
		if err != nil || n < 1 || n > f.max {
			return nil, errPg
		}
		*f.dest = n
	}
	return &out, nil
}

// Count and read under one snapshot. Offset follows the last valid page when
// the newest correction removes the only remaining item from the end.
func (p *resultPage) queryLimit(ctx context.Context, tx *sql.Tx, from string, args []any, countPending bool) (limit, offset int, err error) {
	if p == nil {
		return maxEssayListRows + 1, 0, nil
	}
	if countPending {
		var pending int
		err = tx.QueryRowContext(ctx, "SELECT count(*), count(CASE WHEN v.grading_state='pending' THEN 1 END)"+from, args...).Scan(&p.Total, &pending)
		p.Pending = &pending
	} else {
		err = tx.QueryRowContext(ctx, "SELECT count(*)"+from, args...).Scan(&p.Total)
	}
	if err != nil {
		return 0, 0, err
	}
	p.Page = min(p.Page, max(1, (p.Total+p.Size-1)/p.Size))
	return p.Size, (p.Page - 1) * p.Size, nil
}

func resultListResponse(c *fiber.Ctx, data any, message string, p *resultPage) error {
	if p == nil {
		return utils.SuccessResponse(c, data, message)
	}
	return c.JSON(struct {
		utils.Response
		Pagination *resultPage `json:"pagination"`
	}{utils.Response{Success: true, Data: data, Message: message}, p})
}
