package handlers

import (
	"log"

	"github.com/gofiber/fiber/v2"

	"github.com/saroel01/aether-cbt/internal/submission"
	"github.com/saroel01/aether-cbt/internal/utils"
)

func GetQueueStatus(q submission.Queue) fiber.Handler {
	return func(c *fiber.Ctx) error {
		stats, err := q.GetStats(c.Context())
		if err != nil {
			// Log the detail server-side; return a generic message so internal paths never
			// leak to the client (review F13, Task 28).
			log.Printf("[debug_queue] status error: %v", err)
			return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to read queue status")
		}
		if SubmissionIntake != nil {
			intakeStats, inErr := SubmissionIntake.Stats(c.Context())
			if inErr != nil {
				log.Printf("[debug_queue] intake status error: %v", inErr)
				return utils.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to read intake status")
			}
			return utils.SuccessResponse(c, fiber.Map{
				"pending_count":        stats.PendingCount + intakeStats.AcceptedCount,
				"processing_count":     stats.ProcessingCount + intakeStats.GradingCount,
				"failed_count":         stats.FailedCount + intakeStats.FailedCount,
				"done_count":           stats.DoneCount + intakeStats.GradedCount,
				"pending_review_count": intakeStats.PendingReviewCount,
				"legacy_queue":         stats,
				"intake":               intakeStats,
			}, "Queue status retrieved")
		}
		return utils.SuccessResponse(c, stats, "Queue status retrieved")
	}
}
