---
v: 1
milestone: "Diff/file view stability (#1372)"
base: origin/develop
planRef: "#1372"
acs:
  - id: AC1
    text: "50 changed files cause exactly one task.diff call and no per-file task.fileDiff calls; per-file rows are split client-side."
    covers: { tests: [T1], mutations: [] }
  - id: AC2
    text: "A task switch with a delayed answer for the old task leaves the new task's state untouched."
    covers: { tests: [T2], mutations: [M1] }
  - id: AC3
    text: "Diff review: only the diff pane, three hooks, diff-stat, query-keys, their test and this contract change."
    covers: { commands: [C1] }
tests:
  - { name: T1, run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-1372-stability-audit-dnembb8h44dk/web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage npx vitest run src/components/diff-viewer-pane.test.tsx -t '50 files cause'", timeoutSec: 300 }
  - { name: T2, run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-1372-stability-audit-dnembb8h44dk/web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage npx vitest run src/components/diff-viewer-pane.test.tsx -t 'task switch with a delayed'", timeoutSec: 300 }
mutations:
  - { id: M1, file: web/packages/ui/src/components/diff-viewer-pane.tsx, change: "Drop the cancelled guard so a late task.files answer for the old task is written.", find: "        if (cancelled) return;\n        setFiles(result.files ?? []);", replace: "        setFiles(result.files ?? []);", expectFail: [T2] }
commands:
  - { id: C1, run: "git diff --stat origin/develop...HEAD", timeoutSec: 60 }
writeScope:
  paths:
    - web/packages/ui/src
    - docs/plans/active
limits:
  budgetUsd: 1
  maxMinutes: 30
---

#1372. No frames: no visible UI change; data flow only.
