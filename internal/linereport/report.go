// Package linereport computes read-only development-line metrics from stored
// smind rows (issue #1433): per-station throughput, first-pass rate, rework
// loops, wait/work latency, Human touches, and top failure kinds. It never
// makes provider or forge network calls.
package linereport

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
)

// SchemaVersion is the wire contract version of Report's JSON shape (AC4).
const SchemaVersion = 1

// KaizenLabel is the issue label for line improvements discovered from reports.
const KaizenLabel = "kaizen"

// Station names in pipeline order.
const (
	StationSpec       = "spec"
	StationBuild      = "build"
	StationGate       = "gate"
	StationValidator  = "validator"
	StationCI         = "ci"
	StationMergeQueue = "merge_queue"
)

// FailureCount is one entry in a station or seat's top failure breakdown.
type FailureCount struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

// HumanTouches breaks down Human interventions across items per the Human
// decision on #1433: permission answers, manual sends to a lead, manual
// enqueues, and hand commits on a task branch.
type HumanTouches struct {
	Total             int `json:"total"`
	PermissionAnswers int `json:"permissionAnswers"`
	ManualLeadSends   int `json:"manualLeadSends"`
	ManualEnqueues    int `json:"manualEnqueues"`
	HandCommits       int `json:"handCommits"`
}

// StationReport holds metrics for one station in the development line.
// Every derived rate or latency with no determinable samples is nil (unknown),
// never 0 or a fabricated pass.
type StationReport struct {
	Station             string         `json:"station"`
	Throughput          int            `json:"throughput"`
	KnownOutcomes       int            `json:"knownOutcomes"`
	Unknown             int            `json:"unknown"`
	FirstPassCount      int            `json:"firstPassCount"`
	FirstPassRate       *float64       `json:"firstPassRate"`
	ReworkLoopsPerItem  *float64       `json:"reworkLoopsPerItem"`
	MedianWaitMs        *int64         `json:"medianWaitMs"`
	P90WaitMs           *int64         `json:"p90WaitMs"`
	MedianWorkMs        *int64         `json:"medianWorkMs"`
	P90WorkMs           *int64         `json:"p90WorkMs"`
	HumanTouchesPerItem *float64       `json:"humanTouchesPerItem"`
	TopFailures         []FailureCount `json:"topFailures"`
}

// SeatReport holds per-seat (agent profile or validator seat) metrics.
type SeatReport struct {
	Seat                string         `json:"seat"`
	ProfileID           *int64         `json:"profileId,omitempty"`
	Provider            string         `json:"provider,omitempty"`
	Runs                int            `json:"runs"`
	Throughput          int            `json:"throughput"`
	KnownOutcomes       int            `json:"knownOutcomes"`
	Unknown             int            `json:"unknown"`
	FirstPassCount      int            `json:"firstPassCount"`
	FirstPassRate       *float64       `json:"firstPassRate"`
	ReworkLoopsPerItem  *float64       `json:"reworkLoopsPerItem"`
	MedianWaitMs        *int64         `json:"medianWaitMs"`
	P90WaitMs           *int64         `json:"p90WaitMs"`
	MedianWorkMs        *int64         `json:"medianWorkMs"`
	P90WorkMs           *int64         `json:"p90WorkMs"`
	HumanTouchesPerItem *float64       `json:"humanTouchesPerItem"`
	TopFailures         []FailureCount `json:"topFailures"`
}

// Summary holds line-wide totals over the window.
type Summary struct {
	Items               int          `json:"items"`
	Runs                int          `json:"runs"`
	HumanTouches        HumanTouches `json:"humanTouches"`
	HumanTouchesPerItem *float64     `json:"humanTouchesPerItem"`
}

// Report is the top-level versioned output of `smind line report` and `line.report`.
type Report struct {
	SchemaVersion int             `json:"schemaVersion"`
	GeneratedAt   time.Time       `json:"generatedAt"`
	WorkspaceID   *int64          `json:"workspaceId,omitempty"`
	Since         *time.Time      `json:"since,omitempty"`
	Until         *time.Time      `json:"until,omitempty"`
	KaizenLabel   string          `json:"kaizenLabel"`
	Summary       Summary         `json:"summary"`
	Stations      []StationReport `json:"stations"`
	Seats         []SeatReport    `json:"seats"`
}

// Compute loads stored rows for filter and computes a line report without
// making any provider or forge network calls (AC1).
func Compute(db *store.Store, filter store.LineReportFilter, now time.Time) (Report, error) {
	data, err := db.LoadLineReportData(filter)
	if err != nil {
		return Report{}, err
	}
	return ComputeFromData(data, filter, now), nil
}

type prSnapshot struct {
	State      string `json:"state"`
	Checks     string `json:"checks"`
	Mergeable  string `json:"mergeable"`
	HadFailure bool   `json:"hadFailure"`
}

// ComputeFromData is the pure in-memory computation behind Compute.
func ComputeFromData(data store.LineReportData, filter store.LineReportFilter, now time.Time) Report {
	if now.IsZero() {
		now = time.Now().UTC()
	}

	profiles := make(map[int64]store.LineProfileRow, len(data.Profiles))
	for _, p := range data.Profiles {
		profiles[p.ID] = p
	}

	// Track all distinct task IDs active across any table in the window.
	allTasks := map[int64]struct{}{}
	runsByTask := map[int64][]store.LineRunRow{}
	for _, r := range data.Runs {
		allTasks[r.TaskID] = struct{}{}
		runsByTask[r.TaskID] = append(runsByTask[r.TaskID], r)
	}
	contractsByTask := map[int64][]store.LineContractRow{}
	for _, c := range data.Contracts {
		allTasks[c.TaskID] = struct{}{}
		contractsByTask[c.TaskID] = append(contractsByTask[c.TaskID], c)
	}
	handoffsByTask := map[int64][]store.LineHandoffRow{}
	for _, h := range data.Handoffs {
		allTasks[h.TaskID] = struct{}{}
		handoffsByTask[h.TaskID] = append(handoffsByTask[h.TaskID], h)
	}
	gatesByTask := map[int64][]store.LineGateRow{}
	for _, g := range data.Gates {
		allTasks[g.TaskID] = struct{}{}
		gatesByTask[g.TaskID] = append(gatesByTask[g.TaskID], g)
	}
	valsByTask := map[int64][]store.LineValidationRow{}
	for _, v := range data.Validations {
		allTasks[v.TaskID] = struct{}{}
		valsByTask[v.TaskID] = append(valsByTask[v.TaskID], v)
	}
	prStateByTask := map[int64]prSnapshot{}
	prStatePresent := map[int64]bool{}
	for _, p := range data.PRStates {
		allTasks[p.TaskID] = struct{}{}
		prStatePresent[p.TaskID] = true
		var snap prSnapshot
		if strings.TrimSpace(p.Snapshot) != "" {
			_ = json.Unmarshal([]byte(p.Snapshot), &snap)
		}
		prStateByTask[p.TaskID] = snap
	}
	prEventsByTask := map[int64][]store.LinePRWatchEventRow{}
	for _, e := range data.PRWatchEvents {
		allTasks[e.TaskID] = struct{}{}
		prEventsByTask[e.TaskID] = append(prEventsByTask[e.TaskID], e)
	}

	// Human touches per task (Human decision 2026-12-09):
	// permission answers, manual sends to a lead, manual enqueues, hand commits on a task branch.
	permAnswersByTask := map[int64]int{}
	var totalTouches HumanTouches
	for _, pa := range data.PermissionAnswers {
		totalTouches.PermissionAnswers++
		if pa.TaskID != 0 {
			permAnswersByTask[pa.TaskID]++
		}
	}
	manualEnqueuesByTask := map[int64]int{}
	for _, me := range data.ManualEnqueues {
		totalTouches.ManualEnqueues++
		if me.TaskID != 0 {
			manualEnqueuesByTask[me.TaskID]++
		}
	}
	manualLeadSendsByTask := map[int64]int{}
	handCommitsByTask := map[int64]int{}
	for taskID, truns := range runsByTask {
		var prevHead string
		for i, r := range truns {
			if r.Origin == "human" {
				prof := profiles[r.ProfileID]
				isLead := prof.OrchestrationTools || prof.ChildPolicy != ""
				// Count human sends to a lead seat, or follow-up human nudges after the first run.
				if isLead || i > 0 {
					manualLeadSendsByTask[taskID]++
					totalTouches.ManualLeadSends++
				}
			}
			if prevHead != "" && r.BaseSHA != nil && *r.BaseSHA != "" && *r.BaseSHA != prevHead {
				handCommitsByTask[taskID]++
				totalTouches.HandCommits++
			}
			if r.HeadSHA != nil && *r.HeadSHA != "" {
				prevHead = *r.HeadSHA
			}
		}
	}
	totalTouches.Total = totalTouches.PermissionAnswers + totalTouches.ManualLeadSends +
		totalTouches.ManualEnqueues + totalTouches.HandCommits

	buildTouchesForTask := func(taskID int64) int {
		return permAnswersByTask[taskID] + manualLeadSendsByTask[taskID] + handCommitsByTask[taskID]
	}

	// 1. Spec station
	specStation := computeSpecStation(contractsByTask)
	// 2. Build station
	buildStation := computeBuildStation(runsByTask, handoffsByTask, buildTouchesForTask)
	// 3. Gate station
	gateStation := computeGateStation(gatesByTask, handoffsByTask)
	// 4. Validator station
	valStation := computeValidatorStation(valsByTask, handoffsByTask, gatesByTask)
	// 5. CI station
	ciStation := computeCIStation(prStateByTask, prStatePresent, prEventsByTask, valsByTask)
	// 6. Merge queue station
	mqStation := computeMergeQueueStation(prStateByTask, prStatePresent, prEventsByTask, valsByTask, manualEnqueuesByTask)

	// Per-seat breakdown (agent profiles + validator seats)
	seats := computeSeats(data.Runs, handoffsByTask, valsByTask, profiles, buildTouchesForTask)

	summary := Summary{
		Items:        len(allTasks),
		Runs:         len(data.Runs),
		HumanTouches: totalTouches,
	}
	if len(allTasks) > 0 {
		v := float64(totalTouches.Total) / float64(len(allTasks))
		summary.HumanTouchesPerItem = &v
	}

	return Report{
		SchemaVersion: SchemaVersion,
		GeneratedAt:   now.UTC(),
		WorkspaceID:   filter.WorkspaceID,
		Since:         filter.Since,
		Until:         filter.Until,
		KaizenLabel:   KaizenLabel,
		Summary:       summary,
		Stations: []StationReport{
			specStation,
			buildStation,
			gateStation,
			valStation,
			ciStation,
			mqStation,
		},
		Seats: seats,
	}
}

func computeSpecStation(contractsByTask map[int64][]store.LineContractRow) StationReport {
	st := StationReport{Station: StationSpec, TopFailures: []FailureCount{}}
	var waitSamples []int64
	var totalRework int
	for _, cs := range contractsByTask {
		st.Throughput++
		st.KnownOutcomes++
		maxVer := 0
		firstAt := cs[0].CreatedAt
		taskAt := cs[0].TaskCreatedAt
		for _, c := range cs {
			if c.Version > maxVer {
				maxVer = c.Version
			}
			if c.CreatedAt.Before(firstAt) {
				firstAt = c.CreatedAt
			}
		}
		if maxVer <= 1 {
			st.FirstPassCount++
		} else {
			totalRework += maxVer - 1
		}
		if !firstAt.IsZero() && !taskAt.IsZero() && !firstAt.Before(taskAt) {
			waitSamples = append(waitSamples, firstAt.Sub(taskAt).Milliseconds())
		}
	}
	finalizeStation(&st, totalRework, st.Throughput, waitSamples, nil, 0, false)
	return st
}

func computeBuildStation(
	runsByTask map[int64][]store.LineRunRow,
	handoffsByTask map[int64][]store.LineHandoffRow,
	touchesForTask func(int64) int,
) StationReport {
	st := StationReport{Station: StationBuild}
	failures := map[string]int{}
	var waitSamples, workSamples []int64
	var totalRework int
	var totalTouches int

	taskIDs := map[int64]struct{}{}
	for id := range runsByTask {
		taskIDs[id] = struct{}{}
	}
	for id := range handoffsByTask {
		taskIDs[id] = struct{}{}
	}

	for taskID := range taskIDs {
		truns := runsByTask[taskID]
		thandoffs := handoffsByTask[taskID]
		totalTouches += touchesForTask(taskID)

		var prevEnd time.Time
		completedRuns := 0
		for i, r := range truns {
			if i == 0 {
				if !r.TaskCreatedAt.IsZero() && !r.StartedAt.Before(r.TaskCreatedAt) {
					waitSamples = append(waitSamples, r.StartedAt.Sub(r.TaskCreatedAt).Milliseconds())
				}
			} else if !prevEnd.IsZero() && !r.StartedAt.Before(prevEnd) {
				waitSamples = append(waitSamples, r.StartedAt.Sub(prevEnd).Milliseconds())
			}
			if r.FinishedAt != nil && runs.Status(r.Status) != runs.StatusRunning {
				completedRuns++
				if !r.FinishedAt.Before(r.StartedAt) {
					workSamples = append(workSamples, r.FinishedAt.Sub(r.StartedAt).Milliseconds())
				}
				prevEnd = *r.FinishedAt
			}
			if r.FailureKind != "" {
				failures[r.FailureKind]++
			} else if runs.Status(r.Status) == runs.StatusError {
				failures["run_error"]++
			}
		}

		for _, h := range thandoffs {
			if h.ReviewOutcome == "rejected" {
				failures["handoff_rejected"]++
			} else if h.Outcome != "" && h.Outcome != "delivered" {
				failures["handoff_"+h.Outcome]++
			}
		}

		if len(thandoffs) > 0 {
			st.Throughput++
			first := thandoffs[0]
			switch {
			case first.Outcome == "delivered" && first.ReviewOutcome == "accepted":
				st.KnownOutcomes++
				st.FirstPassCount++
			case first.Outcome == "delivered" && first.ReviewOutcome == "rejected":
				st.KnownOutcomes++
			case first.Outcome != "delivered" && first.Outcome != "":
				st.KnownOutcomes++
			default:
				// Delivered but unreviewed (review_outcome == ""): outcome unknown (AC2).
				st.Unknown++
			}
			if len(thandoffs) > 1 {
				totalRework += len(thandoffs) - 1
			}
		} else if completedRuns > 0 {
			st.Throughput++
			first := truns[0]
			switch runs.Status(first.Status) {
			case runs.StatusDone:
				st.KnownOutcomes++
				st.FirstPassCount++
			case runs.StatusError, runs.StatusStopped, runs.StatusInterrupted:
				st.KnownOutcomes++
			default:
				st.Unknown++
			}
			if completedRuns > 1 {
				totalRework += completedRuns - 1
			}
		} else if len(truns) > 0 {
			// Only running/unfinished runs: outcome unknown, never pass or zero.
			st.Unknown++
		}
	}

	st.TopFailures = topFailures(failures, 5)
	finalizeStation(&st, totalRework, st.Throughput, waitSamples, workSamples, totalTouches, len(taskIDs) > 0)
	return st
}

func computeGateStation(
	gatesByTask map[int64][]store.LineGateRow,
	handoffsByTask map[int64][]store.LineHandoffRow,
) StationReport {
	st := StationReport{Station: StationGate}
	failures := map[string]int{}
	var waitSamples, workSamples []int64
	var totalRework int

	for taskID, gs := range gatesByTask {
		st.Throughput++
		first := gs[0]
		switch strings.ToUpper(first.State) {
		case "PASS":
			st.KnownOutcomes++
			st.FirstPassCount++
		case "FAIL":
			st.KnownOutcomes++
		default:
			// INCONCLUSIVE or empty counts as unknown (AC2), never pass or fail.
			st.Unknown++
		}
		if len(gs) > 1 {
			totalRework += len(gs) - 1
		}
		for _, g := range gs {
			if g.DurationMs > 0 {
				workSamples = append(workSamples, g.DurationMs)
			}
			switch strings.ToUpper(g.State) {
			case "FAIL":
				failures["gate_fail"]++
			case "INCONCLUSIVE":
				failures["gate_inconclusive"]++
			}
		}
		if hs := handoffsByTask[taskID]; len(hs) > 0 {
			if !first.CreatedAt.Before(hs[0].SubmittedAt) {
				waitSamples = append(waitSamples, first.CreatedAt.Sub(hs[0].SubmittedAt).Milliseconds())
			}
		}
	}

	st.TopFailures = topFailures(failures, 5)
	finalizeStation(&st, totalRework, st.Throughput, waitSamples, workSamples, 0, false)
	return st
}

func computeValidatorStation(
	valsByTask map[int64][]store.LineValidationRow,
	handoffsByTask map[int64][]store.LineHandoffRow,
	gatesByTask map[int64][]store.LineGateRow,
) StationReport {
	st := StationReport{Station: StationValidator}
	failures := map[string]int{}
	var waitSamples, workSamples []int64
	var totalRework int

	for taskID, vs := range valsByTask {
		st.Throughput++
		first := vs[0]
		switch first.VerdictStatus {
		case "pass":
			st.KnownOutcomes++
			if !first.ScopeViolation {
				st.FirstPassCount++
			}
		case "fail", "blocked":
			st.KnownOutcomes++
		default:
			// Missing/pending verdict counts as unknown (AC2).
			st.Unknown++
		}
		if len(vs) > 1 {
			totalRework += len(vs) - 1
		}

		// Wait time from latest prior gate or handoff before first validation.
		var readyAt time.Time
		for _, g := range gatesByTask[taskID] {
			if !g.CreatedAt.After(first.CreatedAt) && g.CreatedAt.After(readyAt) {
				readyAt = g.CreatedAt
			}
		}
		for _, h := range handoffsByTask[taskID] {
			if !h.SubmittedAt.After(first.CreatedAt) && h.SubmittedAt.After(readyAt) {
				readyAt = h.SubmittedAt
			}
		}
		if !readyAt.IsZero() && !first.CreatedAt.Before(readyAt) {
			waitSamples = append(waitSamples, first.CreatedAt.Sub(readyAt).Milliseconds())
		}

		for _, v := range vs {
			if v.FinishedAt != nil && !v.FinishedAt.Before(v.CreatedAt) {
				workSamples = append(workSamples, v.FinishedAt.Sub(v.CreatedAt).Milliseconds())
			}
			if v.ScopeViolation {
				failures["scope_violation"]++
			}
			if v.VerdictStatus == "fail" || v.VerdictStatus == "blocked" {
				failures["verdict_"+v.VerdictStatus]++
			}
		}
	}

	st.TopFailures = topFailures(failures, 5)
	finalizeStation(&st, totalRework, st.Throughput, waitSamples, workSamples, 0, false)
	return st
}

func computeCIStation(
	prStateByTask map[int64]prSnapshot,
	prStatePresent map[int64]bool,
	prEventsByTask map[int64][]store.LinePRWatchEventRow,
	valsByTask map[int64][]store.LineValidationRow,
) StationReport {
	st := StationReport{Station: StationCI}
	failures := map[string]int{}
	var totalRework int

	taskIDs := map[int64]struct{}{}
	for id := range prStatePresent {
		taskIDs[id] = struct{}{}
	}
	for id := range prEventsByTask {
		taskIDs[id] = struct{}{}
	}
	for id, vs := range valsByTask {
		for _, v := range vs {
			if v.CIState != "" {
				taskIDs[id] = struct{}{}
				break
			}
		}
	}

	for taskID := range taskIDs {
		evs := prEventsByTask[taskID]
		failEvents := 0
		passEvents := 0
		for _, e := range evs {
			switch e.Event {
			case "check_failed":
				failEvents++
				failures["check_failed"]++
			case "check_passed":
				passEvents++
			}
		}
		snap, hasSnap := prStateByTask[taskID]
		ciFromSnap := strings.ToLower(strings.TrimSpace(snap.Checks))
		ciFromVal := ""
		for _, v := range valsByTask[taskID] {
			if v.CIState == "success" || v.CIState == "failure" {
				ciFromVal = v.CIState
				break
			}
		}

		switch {
		case failEvents > 0 || passEvents > 0:
			st.Throughput++
			st.KnownOutcomes++
			if failEvents == 0 && !snap.HadFailure {
				st.FirstPassCount++
			}
			totalRework += failEvents
		case hasSnap && (ciFromSnap == "success" || ciFromSnap == "failure"):
			st.Throughput++
			st.KnownOutcomes++
			if ciFromSnap == "success" && !snap.HadFailure {
				st.FirstPassCount++
			} else {
				failures["check_failed"]++
				totalRework++
			}
		case ciFromVal == "success" || ciFromVal == "failure":
			st.Throughput++
			st.KnownOutcomes++
			if ciFromVal == "success" {
				st.FirstPassCount++
			} else {
				failures["check_failed"]++
				totalRework++
			}
		default:
			// Pending, none, or empty cached CI state -> unknown (AC2).
			st.Unknown++
		}
	}

	st.TopFailures = topFailures(failures, 5)
	finalizeStation(&st, totalRework, st.Throughput, nil, nil, 0, false)
	return st
}

func computeMergeQueueStation(
	prStateByTask map[int64]prSnapshot,
	prStatePresent map[int64]bool,
	prEventsByTask map[int64][]store.LinePRWatchEventRow,
	valsByTask map[int64][]store.LineValidationRow,
	manualEnqueuesByTask map[int64]int,
) StationReport {
	st := StationReport{Station: StationMergeQueue}
	failures := map[string]int{}
	var waitSamples []int64
	var totalRework int
	var totalTouches int

	taskIDs := map[int64]struct{}{}
	for id := range prStatePresent {
		taskIDs[id] = struct{}{}
	}
	for id := range prEventsByTask {
		taskIDs[id] = struct{}{}
	}
	for id := range manualEnqueuesByTask {
		if id != 0 {
			taskIDs[id] = struct{}{}
		}
	}

	for taskID := range taskIDs {
		totalTouches += manualEnqueuesByTask[taskID]
		evs := prEventsByTask[taskID]
		var mergedAt time.Time
		var closed bool
		conflicts := 0
		var lastCheckPassAt time.Time
		for _, e := range evs {
			switch e.Event {
			case "merged":
				mergedAt = e.CreatedAt
			case "closed":
				closed = true
			case "conflict":
				conflicts++
				failures["conflict"]++
			case "check_passed":
				lastCheckPassAt = e.CreatedAt
			}
		}
		snap := prStateByTask[taskID]
		stateLower := strings.ToLower(strings.TrimSpace(snap.State))
		isMerged := !mergedAt.IsZero() || stateLower == "merged"
		isClosed := closed || stateLower == "closed"

		switch {
		case isMerged:
			st.Throughput++
			st.KnownOutcomes++
			if conflicts == 0 {
				st.FirstPassCount++
			}
			totalRework += conflicts
			// Wait time from last passing validation or check_passed to merge.
			var readyAt time.Time
			if !lastCheckPassAt.IsZero() {
				readyAt = lastCheckPassAt
			}
			for _, v := range valsByTask[taskID] {
				if v.VerdictStatus == "pass" && v.FinishedAt != nil && v.FinishedAt.After(readyAt) {
					readyAt = *v.FinishedAt
				}
			}
			if !mergedAt.IsZero() && !readyAt.IsZero() && !mergedAt.Before(readyAt) {
				waitSamples = append(waitSamples, mergedAt.Sub(readyAt).Milliseconds())
			}
		case isClosed:
			st.KnownOutcomes++
			failures["pr_closed"]++
			totalRework += conflicts
		default:
			st.Unknown++
		}
	}

	st.TopFailures = topFailures(failures, 5)
	finalizeStation(&st, totalRework, st.KnownOutcomes, waitSamples, nil, totalTouches, len(taskIDs) > 0)
	return st
}

func computeSeats(
	runRows []store.LineRunRow,
	handoffsByTask map[int64][]store.LineHandoffRow,
	valsByTask map[int64][]store.LineValidationRow,
	profiles map[int64]store.LineProfileRow,
	touchesForTask func(int64) int,
) []SeatReport {
	type seatAcc struct {
		seat        string
		profileID   *int64
		provider    string
		runs        int
		tasks       map[int64][]store.LineRunRow
		waitSamples []int64
		workSamples []int64
		failures    map[string]int
	}

	buckets := map[string]*seatAcc{}
	for _, r := range runRows {
		key := "unassigned"
		label := "Unassigned"
		var pid *int64
		prov := r.Provider
		if r.ProfileID != 0 {
			key = "profile:" + strconv.FormatInt(r.ProfileID, 10)
			id := r.ProfileID
			pid = &id
			if p, ok := profiles[r.ProfileID]; ok && p.Name != "" {
				label = p.Name
				if p.Provider != "" {
					prov = p.Provider
				}
			} else {
				label = fmt.Sprintf("Profile #%d", r.ProfileID)
			}
		}
		b, ok := buckets[key]
		if !ok {
			b = &seatAcc{
				seat:      label,
				profileID: pid,
				provider:  prov,
				tasks:     map[int64][]store.LineRunRow{},
				failures:  map[string]int{},
			}
			buckets[key] = b
		}
		b.runs++
		b.tasks[r.TaskID] = append(b.tasks[r.TaskID], r)
		if r.FinishedAt != nil && runs.Status(r.Status) != runs.StatusRunning && !r.FinishedAt.Before(r.StartedAt) {
			b.workSamples = append(b.workSamples, r.FinishedAt.Sub(r.StartedAt).Milliseconds())
		}
		if r.FailureKind != "" {
			b.failures[r.FailureKind]++
		} else if runs.Status(r.Status) == runs.StatusError {
			b.failures["run_error"]++
		}
	}

	out := make([]SeatReport, 0, len(buckets))
	for _, b := range buckets {
		sr := SeatReport{
			Seat:        b.seat,
			ProfileID:   b.profileID,
			Provider:    b.provider,
			Runs:        b.runs,
			TopFailures: topFailures(b.failures, 5),
		}
		var totalRework int
		var totalTouches int
		for taskID, truns := range b.tasks {
			totalTouches += touchesForTask(taskID)
			var prevEnd time.Time
			completed := 0
			for i, r := range truns {
				if i == 0 {
					if !r.TaskCreatedAt.IsZero() && !r.StartedAt.Before(r.TaskCreatedAt) {
						b.waitSamples = append(b.waitSamples, r.StartedAt.Sub(r.TaskCreatedAt).Milliseconds())
					}
				} else if !prevEnd.IsZero() && !r.StartedAt.Before(prevEnd) {
					b.waitSamples = append(b.waitSamples, r.StartedAt.Sub(prevEnd).Milliseconds())
				}
				if r.FinishedAt != nil && runs.Status(r.Status) != runs.StatusRunning {
					completed++
					prevEnd = *r.FinishedAt
				}
			}
			if hs := handoffsByTask[taskID]; len(hs) > 0 {
				sr.Throughput++
				first := hs[0]
				switch {
				case first.Outcome == "delivered" && first.ReviewOutcome == "accepted":
					sr.KnownOutcomes++
					sr.FirstPassCount++
				case first.Outcome == "delivered" && first.ReviewOutcome == "rejected":
					sr.KnownOutcomes++
				case first.Outcome != "delivered" && first.Outcome != "":
					sr.KnownOutcomes++
				default:
					sr.Unknown++
				}
				if len(hs) > 1 {
					totalRework += len(hs) - 1
				}
			} else if completed > 0 {
				sr.Throughput++
				switch runs.Status(truns[0].Status) {
				case runs.StatusDone:
					sr.KnownOutcomes++
					sr.FirstPassCount++
				case runs.StatusError, runs.StatusStopped, runs.StatusInterrupted:
					sr.KnownOutcomes++
				default:
					sr.Unknown++
				}
				if completed > 1 {
					totalRework += completed - 1
				}
			} else {
				sr.Unknown++
			}
		}

		if sr.KnownOutcomes > 0 {
			r := float64(sr.FirstPassCount) / float64(sr.KnownOutcomes)
			sr.FirstPassRate = &r
		}
		if sr.Throughput > 0 {
			rw := float64(totalRework) / float64(sr.Throughput)
			sr.ReworkLoopsPerItem = &rw
		}
		if len(b.tasks) > 0 {
			ht := float64(totalTouches) / float64(len(b.tasks))
			sr.HumanTouchesPerItem = &ht
		}
		if len(b.waitSamples) > 0 {
			med, p90 := percentiles(b.waitSamples)
			sr.MedianWaitMs = &med
			sr.P90WaitMs = &p90
		}
		if len(b.workSamples) > 0 {
			med, p90 := percentiles(b.workSamples)
			sr.MedianWorkMs = &med
			sr.P90WorkMs = &p90
		}
		out = append(out, sr)
	}

	// Also add validator seats when validations name a validator profile not in runs.
	valSeats := map[string][]store.LineValidationRow{}
	for _, vs := range valsByTask {
		for _, v := range vs {
			name := strings.TrimSpace(v.ValidatorProfile)
			if name == "" {
				continue
			}
			valSeats[name] = append(valSeats[name], v)
		}
	}
	existingSeats := map[string]bool{}
	for _, s := range out {
		existingSeats[strings.ToLower(s.Seat)] = true
	}
	for name, vs := range valSeats {
		if existingSeats[strings.ToLower(name)] {
			continue
		}
		byTask := map[int64][]store.LineValidationRow{}
		failures := map[string]int{}
		var workSamples []int64
		for _, v := range vs {
			byTask[v.TaskID] = append(byTask[v.TaskID], v)
			if v.FinishedAt != nil && !v.FinishedAt.Before(v.CreatedAt) {
				workSamples = append(workSamples, v.FinishedAt.Sub(v.CreatedAt).Milliseconds())
			}
			if v.ScopeViolation {
				failures["scope_violation"]++
			}
			if v.VerdictStatus == "fail" || v.VerdictStatus == "blocked" {
				failures["verdict_"+v.VerdictStatus]++
			}
		}
		sr := SeatReport{
			Seat:        name,
			Runs:        len(vs),
			Throughput:  len(byTask),
			TopFailures: topFailures(failures, 5),
		}
		var rework int
		for _, tvs := range byTask {
			first := tvs[0]
			switch first.VerdictStatus {
			case "pass":
				sr.KnownOutcomes++
				if !first.ScopeViolation {
					sr.FirstPassCount++
				}
			case "fail", "blocked":
				sr.KnownOutcomes++
			default:
				sr.Unknown++
			}
			if len(tvs) > 1 {
				rework += len(tvs) - 1
			}
		}
		if sr.KnownOutcomes > 0 {
			r := float64(sr.FirstPassCount) / float64(sr.KnownOutcomes)
			sr.FirstPassRate = &r
		}
		if sr.Throughput > 0 {
			rw := float64(rework) / float64(sr.Throughput)
			sr.ReworkLoopsPerItem = &rw
		}
		if len(workSamples) > 0 {
			med, p90 := percentiles(workSamples)
			sr.MedianWorkMs = &med
			sr.P90WorkMs = &p90
		}
		out = append(out, sr)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Runs != out[j].Runs {
			return out[i].Runs > out[j].Runs
		}
		return out[i].Seat < out[j].Seat
	})
	return out
}

func finalizeStation(
	st *StationReport,
	totalRework int,
	reworkDenom int,
	waitSamples []int64,
	workSamples []int64,
	totalTouches int,
	hasTouches bool,
) {
	if st.KnownOutcomes > 0 {
		r := float64(st.FirstPassCount) / float64(st.KnownOutcomes)
		st.FirstPassRate = &r
	}
	if reworkDenom > 0 {
		rw := float64(totalRework) / float64(reworkDenom)
		st.ReworkLoopsPerItem = &rw
	}
	if len(waitSamples) > 0 {
		med, p90 := percentiles(waitSamples)
		st.MedianWaitMs = &med
		st.P90WaitMs = &p90
	}
	if len(workSamples) > 0 {
		med, p90 := percentiles(workSamples)
		st.MedianWorkMs = &med
		st.P90WorkMs = &p90
	}
	if hasTouches {
		denom := st.Throughput
		if denom == 0 {
			denom = st.KnownOutcomes + st.Unknown
		}
		if denom > 0 {
			ht := float64(totalTouches) / float64(denom)
			st.HumanTouchesPerItem = &ht
		}
	}
	if st.TopFailures == nil {
		st.TopFailures = []FailureCount{}
	}
}

func topFailures(counts map[string]int, limit int) []FailureCount {
	if len(counts) == 0 {
		return []FailureCount{}
	}
	out := make([]FailureCount, 0, len(counts))
	for k, n := range counts {
		out = append(out, FailureCount{Kind: k, Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Kind < out[j].Kind
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func percentiles(samples []int64) (median, p90 int64) {
	sorted := append([]int64(nil), samples...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	n := len(sorted)
	if n == 0 {
		return 0, 0
	}
	if n%2 == 1 {
		median = sorted[n/2]
	} else {
		median = (sorted[n/2-1] + sorted[n/2]) / 2
	}
	idx90 := int(math.Ceil(0.9*float64(n))) - 1
	if idx90 < 0 {
		idx90 = 0
	}
	if idx90 >= n {
		idx90 = n - 1
	}
	return median, sorted[idx90]
}
