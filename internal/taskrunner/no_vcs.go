package taskrunner

import "context"

// noVCSKey carries task metadata only within the daemon's run context.
type noVCSKey struct{}

func permissionGitless(ctx context.Context) bool {
	gitless, _ := ctx.Value(noVCSKey{}).(bool)
	return gitless
}
