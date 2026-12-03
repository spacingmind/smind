---
v: 1
milestone: e2e-runner-history
base: origin/develop
planRef: '#1076'
acs:
  - id: AC5
    text: Document PR subset job runtime, retry-based flake rate, method and coverage over the last 100 real e2e workflow runs; explicitly assess 20 green, flake under 2 percent and p95 under 6 minutes without changing required checks.
    covers:
      commands: [history-audit, report-tests, lint]
commands:
  - id: history-audit
    run: >-
      python3 -c 'import csv,math; rows=list(csv.DictReader(open("docs/validation/1076-e2e-runner-history.csv"))); pr=[r for r in rows if r["event"]=="pull_request" and r["conclusion"] in ("success","failure")]; durations=sorted(int(r["job_seconds"]) for r in pr); reports=[r for r in pr if r["executed_tests"]]; print(len(rows),len(pr),durations[math.ceil(.95*len(durations))-1],len(reports),sum(int(r["executed_tests"]) for r in reports),sum(int(r["flaky_tests"]) for r in reports))'
      && gh api repos/spacingmind/smind/actions/runs/47089795769/attempts/1/jobs --jq '.jobs[] | select(.name=="e2e") | {conclusion,started_at,completed_at}'
    timeoutSec: 240
  - id: report-tests
    run: node --test web/e2e/scripts/flake-report.test.mjs
    timeoutSec: 120
  - id: lint
    run: task lint
    timeoutSec: 240
writeScope:
  paths: [web/e2e/README.md, docs/validation/1076-e2e-runner-history.csv]
limits:
  maxMinutes: 30
  budgetUsd: 1.5
---
Size S (3): scope 1, PR 1, risk 0, decisions 0, verification 1.
Scope is #1076 AC5 only. Original Feature issue is the spec. AC7 and changing required-check policy are out of scope; PR uses Refs #1076. No architecture or policy change. Acceptance: reproducible time window and run IDs, job and Playwright step p50/p95, explicit failed/cancelled outcomes, retries visible even on successful runs, unknown coverage explicit. Denominators include only comparable PR jobs/test executions. Cite sampled real runs and artifact availability.
Validator: cd into your OWN absolute scratch worktree before every read/test. Verify pwd and exact HEAD. Never use Lead/Peer worktrees. Evidence under ~/.smind/dogfood. Export TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=4 GOFLAGS=-p=2. Any Go tests must set isolated temporary SMIND_HOME (#1164). One heavy command at a time, timeout foreground commands. No mutations/frames for documentation-only evidence; manually recalculate and sample original API responses instead.

Independently retrieve a sample of the timing artifacts listed in the CSV. Check retry counts, nearest-rank p95, streaks and missing artifact exclusions against README, and confirm strict-threshold conclusion. Never count missing artifacts as zero flakes.
