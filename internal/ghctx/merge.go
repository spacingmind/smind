package ghctx

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// EnqueuePR adds the pull request to the merge queue with `gh pr merge` and no
// merge strategy. On a branch that requires a merge queue gh only enqueues (or
// enables auto-merge while required checks are pending); elsewhere it refuses
// because no strategy was given, so this can never merge directly.
// --match-head-commit becomes the queue's expectedHeadOid: gh passes it as
// expectedHeadOid and the forge refuses a pull request whose head moved.
func (c *Client) EnqueuePR(ctx context.Context, dir string, number int, expectedHeadOID string) error {
	if number <= 0 || strings.TrimSpace(expectedHeadOID) == "" {
		return fmt.Errorf("invalid arguments")
	}
	ctx, cancel := context.WithTimeout(ctx, prTimeout)
	defer cancel()
	_, err := c.run(ctx, dir, "pr", "merge", strconv.Itoa(number), "--match-head-commit", expectedHeadOID)
	if err != nil {
		return c.mapRunError(ctx, err)
	}
	return nil
}
