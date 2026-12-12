package wsapi

import (
	"fmt"
	"strings"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// Shared dispatch preparation for task.create and run.start (#1430, #1423).
// Kept in one place so seat preflight slots into prepareTaskCreateDispatch
// and prepareRunStartDispatch without duplicating caller-seat resolution or
// profile lookup.

// taskCreateDispatch carries the resolved profile, auto-pick audit metadata,
// preflight warnings, and Supervisor headroom block for a task.create call.
type taskCreateDispatch struct {
	ProfileID       int64
	ProfileName     string
	DefaultWorktree string
	AutoPicked      bool
	AutoPickReason  string
	Headroom        string
	Warnings        []string
}

// runStartDispatch carries the Supervisor headroom block and preflight
// warnings for a run.start call.
type runStartDispatch struct {
	Headroom string
	Warnings []string
}

// dispatchCallerSeat resolves the caller's seat profile when the connection is
// an identified agent run. Returns (_, false) for human callers or runs
// without a profile.
func dispatchCallerSeat(rc *requestContext, reg *runs.Registry, getProfile func(int64) (store.AgentProfile, error)) (store.AgentProfile, bool) {
	if rc == nil || !rc.runScoped || reg == nil || getProfile == nil {
		return store.AgentProfile{}, false
	}
	st, err := reg.State(rc.ident.runID)
	if err != nil || st.ProfileID == 0 {
		return store.AgentProfile{}, false
	}
	p, err := getProfile(st.ProfileID)
	if err != nil {
		return store.AgentProfile{}, false
	}
	return p, true
}

// prepareTaskCreateDispatch resolves explicit profileId or profile: "auto"
// (with seatClass), runs seat preflight (#1423) before any task is created,
// and computes the cached-only headroom block for Supervisor callers.
func prepareTaskCreateDispatch(rc *requestContext, reg *runs.Registry, db *store.Store, pf *preflightDeps, workspaceID int64, profileID int64, profileMode, seatClass string) (taskCreateDispatch, error) {
	var d taskCreateDispatch
	var getProfile func(int64) (store.AgentProfile, error)
	if db != nil {
		getProfile = db.GetAgentProfile
	}
	callerSeat, hasSeat := dispatchCallerSeat(rc, reg, getProfile)
	if hasSeat && reg != nil {
		d.Headroom = reg.HeadroomBlockForSeat(callerSeat)
	}

	var resolved *store.AgentProfile
	mode := strings.ToLower(strings.TrimSpace(profileMode))
	switch mode {
	case "":
		if strings.TrimSpace(seatClass) != "" {
			return taskCreateDispatch{}, fmt.Errorf("task.create: seatClass requires profile: \"auto\"")
		}
		if profileID != 0 {
			prof, err := db.GetAgentProfile(profileID)
			if err != nil {
				return taskCreateDispatch{}, fmt.Errorf("task.create: profile: %w", err)
			}
			resolved = &prof
			d.ProfileID = prof.ID
			d.ProfileName = prof.Name
			d.DefaultWorktree = prof.DefaultWorktree
		}
	case "auto":
		if profileID != 0 {
			return taskCreateDispatch{}, fmt.Errorf("task.create: pass either profileId or profile: \"auto\", not both")
		}
		if reg == nil {
			return taskCreateDispatch{}, fmt.Errorf("task.create: profile auto is unavailable")
		}
		var seatPtr *store.AgentProfile
		if hasSeat {
			seatPtr = &callerSeat
		}
		pick, err := reg.AutoPickProfile(workspaceID, seatPtr, seatClass)
		if err != nil {
			return taskCreateDispatch{}, fmt.Errorf("task.create: %w", err)
		}
		prof := pick.Profile
		resolved = &prof
		d.ProfileID = prof.ID
		d.ProfileName = prof.Name
		d.DefaultWorktree = prof.DefaultWorktree
		d.AutoPicked = true
		d.AutoPickReason = pick.Reason
	default:
		return taskCreateDispatch{}, fmt.Errorf("task.create: unknown profile %q (expected \"auto\" or omit and pass profileId)", profileMode)
	}

	if resolved != nil && pf != nil {
		pfRes := runPreflight(pf, preflightInput{
			RC:            rc,
			Profile:       resolved,
			Provider:      resolved.Provider,
			Model:         resolved.Model,
			ThinkingLevel: taskrunner.ThinkingLevel(resolved.ThinkingLevel),
		})
		if err := pfRes.FirstError(); err != nil {
			return taskCreateDispatch{}, fmt.Errorf("task.create: preflight: %w", err)
		}
		d.Warnings = pfRes.Warnings
	}

	return d, nil
}

// recordTaskCreateAudit writes the profile_auto_pick audit row when task.create
// selected a profile automatically (#1430 AC3).
func recordTaskCreateAudit(db *store.Store, taskID int64, d taskCreateDispatch) error {
	if !d.AutoPicked || db == nil {
		return nil
	}
	pid := d.ProfileID
	_, err := db.AppendTaskAudit(store.TaskAuditRow{
		TaskID:      taskID,
		Kind:        "profile_auto_pick",
		ProfileID:   &pid,
		ProfileName: d.ProfileName,
		Reason:      d.AutoPickReason,
	})
	return err
}

// prepareRunStartDispatch runs seat preflight (#1423) and computes the
// cached-only headroom block for Supervisor callers on run.start, before
// reg.StartWhenBusy starts any run.
func prepareRunStartDispatch(rc *requestContext, reg *runs.Registry, getProfile func(int64) (store.AgentProfile, error), pf *preflightDeps, in preflightInput) (runStartDispatch, error) {
	var d runStartDispatch
	callerSeat, hasSeat := dispatchCallerSeat(rc, reg, getProfile)
	if hasSeat && reg != nil {
		d.Headroom = reg.HeadroomBlockForSeat(callerSeat)
	}
	if pf != nil {
		in.RC = rc
		in.IncludeChat = true
		pfRes := runPreflight(pf, in)
		if err := pfRes.FirstError(); err != nil {
			return runStartDispatch{}, fmt.Errorf("preflight: %w", err)
		}
		d.Warnings = pfRes.Warnings
	}
	return d, nil
}
