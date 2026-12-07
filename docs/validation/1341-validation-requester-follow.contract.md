---
{
  "v": 1,
  "milestone": "Requester follows its validator (#1341)",
  "base": "387b79e72",
  "planRef": "#1341",
  "acs": [
    {"id": "AC1", "text": "A requester that is not the lead follows the validator (origin=validation, kinds=run), created with the validator's run row", "covers": {"tests": ["follow"], "mutations": ["M1"]}},
    {"id": "AC2", "text": "The finish notice names the validation id, verdict, commit and merge-ready label", "covers": {"tests": ["notice"], "mutations": ["M2"]}},
    {"id": "AC3", "text": "A lead requesting its own validation gets no second follow and exactly one notice", "covers": {"tests": ["self"]}},
    {"id": "AC4", "text": "Replay or restart enqueues no second notice", "covers": {"tests": ["replay"]}},
    {"id": "AC5", "text": "An archived requester gets no follow and is not woken", "covers": {"tests": ["archived"], "mutations": ["M3"]}}
  ],
  "tests": [
    {"name": "follow", "run": "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-savant-1341-validation-requester-dnebfak2p5e8 && go test ./internal/runs -run 'TestValidationRequest_RequesterFollowsValidator$' -count=1", "timeoutSec": 240},
    {"name": "notice", "run": "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-savant-1341-validation-requester-dnebfak2p5e8 && go test ./internal/runs -run 'TestValidationRequest_VerdictNoticeCarriesVerdictAndCommit$' -count=1", "timeoutSec": 240},
    {"name": "self", "run": "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-savant-1341-validation-requester-dnebfak2p5e8 && go test ./internal/runs -run 'TestValidationRequest_LeadSelfRequest_NoDuplicateFollow$' -count=1", "timeoutSec": 240},
    {"name": "replay", "run": "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-savant-1341-validation-requester-dnebfak2p5e8 && go test ./internal/runs -run 'TestValidationRequest_ReplayEnqueuesOnce$' -count=1", "timeoutSec": 240},
    {"name": "archived", "run": "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-savant-1341-validation-requester-dnebfak2p5e8 && go test ./internal/runs -run 'TestValidationRequest_ArchivedRequester_NotWoken$' -count=1", "timeoutSec": 240}
  ],
  "mutations": [
    {"id": "M1", "file": "internal/store/follows.go", "change": "Set origin back to send/grant for validator targets (remove the validations lookup)", "expectFail": ["follow"]},
    {"id": "M2", "file": "internal/runs/childevent_text.go", "change": "Drop the validation part from BuildChildEventBlock", "expectFail": ["notice"]},
    {"id": "M3", "file": "internal/store/follows.go", "change": "Ignore the follower task's archived_at in createSendFollowTx", "expectFail": ["archived"]}
  ],
  "writeScope": {"paths": ["internal/", "docs/"]},
  "limits": {"budgetUsd": 1.0, "maxMinutes": 20}
}
---
Size: M. Spec: #1341.
