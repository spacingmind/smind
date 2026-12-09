package main

import (
	"context"
	"fmt"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/wsclient"
)

// The structured handoff pair (ADR-0027 R6, #1068): handoff_submit reports
// THIS run's outcome, candidate and verification (a reporting tool, never
// orchestration), and handoff_review records a Lead's accepted/rejected
// with a reason. Neither name matches approve/deny/respond (ADR-0017 #1):
// neither tool can resolve a permission request, and neither is registered
// for codex-native runs, which get no daemon-built smind entry at all (no
// fenced-block fallback exists either).

// registerMCPHandoffTools adds handoff_submit and handoff_review to the
// catalog, beside the other smind tools.
func registerMCPHandoffTools(srv *mcp.Server, client *wsclient.Client) {
	mcp.AddTool(srv, &mcp.Tool{Name: "handoff_submit", Description: "Report this run's structured handoff: the outcome, the candidate commits and what was actually verified. For a run-scoped connection this is YOUR OWN run (runId may be omitted; you cannot submit for any other run). outcome is delivered, reopen_request, dependency_request or blocked; summary, residualRisk (say \"none\") and ownership are required; delivered also requires candidate {commit, base, changedPaths} and verification {verified, untested, failed, unknown} (keep the four separate; commands with their actual results); the three signal outcomes also require evidence, consequence and decisionNeeded. The daemon refuses a candidate whose commit does not exist in the task worktree or whose changedPaths do not match git diff base..commit. Submitting replaces an earlier handoff for the same run and makes this report the task's current handoff note for new-chat seeds."}, mcpHandoffSubmit(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "handoff_review", Description: "Record a Lead's review of a run's handoff: decision accepted or rejected, plus the reason. Per run; it reviews the work and has NO permission effect (it cannot approve or deny a permission request). A run-scoped reviewer can only review runs of its own child tasks."}, mcpHandoffReview(client))
}

// handoffSubmitInput is handoff_submit's argument shape.
type handoffSubmitInput struct {
	RunID          string                    `json:"runId,omitempty" jsonschema:"id of the run the handoff is for; omit for your own run (a run-scoped connection may only submit its own)"`
	Outcome        string                    `json:"outcome" jsonschema:"delivered | reopen_request | dependency_request | blocked"`
	Summary        string                    `json:"summary" jsonschema:"what the run achieved, in your own words; required"`
	Candidate      *handoffCandidateInput    `json:"candidate,omitempty" jsonschema:"the candidate commits; required for delivered, optional for the signal outcomes"`
	Verification   *handoffVerificationInput `json:"verification,omitempty" jsonschema:"what was actually verified, kept separate from what was not; required for delivered"`
	ResidualRisk   string                    `json:"residualRisk,omitempty" jsonschema:"what remains unaddressed (say \"none\"); required"`
	Ownership      string                    `json:"ownership,omitempty" jsonschema:"whether you keep or give up the write scope; required"`
	Evidence       string                    `json:"evidence,omitempty" jsonschema:"required for reopen_request, dependency_request and blocked"`
	Consequence    string                    `json:"consequence,omitempty" jsonschema:"required for reopen_request, dependency_request and blocked"`
	DecisionNeeded string                    `json:"decisionNeeded,omitempty" jsonschema:"required for reopen_request, dependency_request and blocked"`
}

// handoffCandidateInput is the candidate commits of a handoff.
type handoffCandidateInput struct {
	Commit       string   `json:"commit" jsonschema:"full commit SHA of the candidate head; must exist in the task worktree"`
	Base         string   `json:"base,omitempty" jsonschema:"the commit the candidate is read against; required with commit when changedPaths is given"`
	ChangedPaths []string `json:"changedPaths,omitempty" jsonschema:"paths the candidate changes; must match git diff --name-only base..commit as a set"`
}

// handoffVerificationInput separates the verified from the untested.
type handoffVerificationInput struct {
	Verified []string `json:"verified,omitempty" jsonschema:"checks that ran and passed, as 'command: actual result'"`
	Untested []string `json:"untested,omitempty" jsonschema:"checks that never ran"`
	Failed   []string `json:"failed,omitempty" jsonschema:"checks that ran and failed"`
	Unknown  []string `json:"unknown,omitempty" jsonschema:"outcomes that could not be classified"`
}

// handoffSubmitOutput is handoff_submit's structured output.
type handoffSubmitOutput struct {
	RunID   string `json:"runId"`
	Outcome string `json:"outcome"`
	Stored  bool   `json:"stored"`
}

// ownRunID returns the run this MCP server is identified as, if any.
func ownRunID() string { return os.Getenv("SMIND_RUN_ID") }

// mcpHandoffSubmit wraps handoff.submit.
func mcpHandoffSubmit(client *wsclient.Client) mcp.ToolHandlerFor[handoffSubmitInput, handoffSubmitOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in handoffSubmitInput) (*mcp.CallToolResult, handoffSubmitOutput, error) {
		params := map[string]any{
			"outcome": in.Outcome, "summary": in.Summary,
			"residualRisk": in.ResidualRisk, "ownership": in.Ownership,
			"evidence": in.Evidence, "consequence": in.Consequence, "decisionNeeded": in.DecisionNeeded,
		}
		runID := in.RunID
		if runID == "" {
			// A run-scoped connection defaults to its own run: a Peer does
			// not have to know its own run id to report.
			runID = ownRunID()
		}
		if runID == "" {
			return nil, handoffSubmitOutput{}, fmt.Errorf("handoff_submit: runId is required (this connection is not a run)")
		}
		params["runId"] = runID
		if in.Candidate != nil {
			params["candidate"] = map[string]any{
				"commit": in.Candidate.Commit, "base": in.Candidate.Base, "changedPaths": in.Candidate.ChangedPaths,
			}
		}
		if in.Verification != nil {
			params["verification"] = map[string]any{
				"verified": in.Verification.Verified, "untested": in.Verification.Untested,
				"failed": in.Verification.Failed, "unknown": in.Verification.Unknown,
			}
		}
		var out handoffSubmitOutput
		if err := callWS(ctx, client, "handoff_submit", "handoff.submit", params, &out); err != nil {
			return nil, handoffSubmitOutput{}, err
		}
		return nil, out, nil
	}
}

// handoffReviewInput is handoff_review's argument shape.
type handoffReviewInput struct {
	RunID    string `json:"runId" jsonschema:"id of the run whose handoff is being reviewed"`
	Decision string `json:"decision" jsonschema:"accepted | rejected"`
	Reason   string `json:"reason" jsonschema:"why; required"`
}

// handoffReviewOutput is handoff_review's structured output.
type handoffReviewOutput struct {
	RunID    string `json:"runId"`
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

// mcpHandoffReview wraps handoff.review.
func mcpHandoffReview(client *wsclient.Client) mcp.ToolHandlerFor[handoffReviewInput, handoffReviewOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in handoffReviewInput) (*mcp.CallToolResult, handoffReviewOutput, error) {
		if in.RunID == "" {
			return nil, handoffReviewOutput{}, fmt.Errorf("handoff_review: runId is required")
		}
		params := map[string]any{"runId": in.RunID, "decision": in.Decision, "reason": in.Reason}
		var out handoffReviewOutput
		if err := callWS(ctx, client, "handoff_review", "handoff.review", params, &out); err != nil {
			return nil, handoffReviewOutput{}, err
		}
		return nil, out, nil
	}
}
