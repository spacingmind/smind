---
v: 1
milestone: "Stability audit #1374: per-connection wsapi caps and bounded attach queues"
base: origin/develop
acs:
  - id: AC1
    text: "200 concurrent heavy reads from one connection run at most K=4 at once (K configurable), and identical (method, params) requests in flight share one computation instead of running it twice."
    covers: { tests: [TestWsapi_PerConnHeavyReadsCapped, TestWsapi_IdenticalRequestsCoalesce], frames: [] }
  - id: AC2
    text: "A task.diff, task.fileDiff or run.logs result larger than the 8 MB response cap is cut and carries truncated: true, and the web UI shows the truncated notice for both the diff viewer and the run timeline."
    covers: { tests: [TestWsapi_DiffTruncatedFlag, diff-viewer-shows-a-truncated-notice, run-timeline-shows-a-truncated-history-notice], frames: [] }
  - id: AC3
    text: "A peer that stops reading is disconnected within the 10 s write deadline (shorter when configured for a test), and another connection keeps working."
    covers: { tests: [TestWsapi_WriteDeadlineClosesStuckPeer], frames: [] }
  - id: AC4
    text: "A run or terminal attach queue stays bounded under a 1 MB/s event stream to a stalled consumer, and the consumer receives a resync marker."
    covers: { tests: [TestRuns_AttachQueueCappedResync, TestTerminal_AttachQueueCappedResync], frames: [] }
  - id: AC5
    text: "file.read refuses a file larger than files.Limits.MaxReadBytes with a too_large error before reading it into memory."
    covers: { tests: [TestFiles_ReadCapped], frames: [] }
  - id: AC6
    text: "Diff review: the change touches only internal/files/files.go, internal/files/files_test.go, internal/runs/subqueue.go, internal/runs/subqueue_test.go, internal/terminal/subqueue.go, internal/terminal/subqueue_test.go, internal/terminal/terminal.go, internal/wsapi/conn.go, internal/wsapi/server.go, internal/wsapi/handlers.go, internal/wsapi/terminal.go, internal/wsapi/files.go, internal/wsapi/conn_heavy_test.go, internal/wsapi/response_cap_test.go, internal/wsapi/write_deadline_test.go, web/packages/ui/src/lib/types.ts, web/packages/ui/src/components/diff-viewer-pane.tsx, web/packages/ui/src/components/diff-viewer-pane.test.tsx, web/packages/ui/src/hooks/use-run-timeline.ts, web/packages/ui/src/components/timeline/run-timeline.tsx, internal/wsapi/oauth_test.go, web/packages/ui/src/hooks/use-run-timeline.test.tsx, docs/architecture.md, docs/plans/active/1374-wsapi-per-conn-caps.contract.md."
    covers: { tests: [], frames: [], commands: [C-diff] }
tests:
  - { name: TestWsapi_PerConnHeavyReadsCapped, run: "go test ./internal/wsapi/ -run '^TestWsapi_PerConnHeavyReadsCapped$' -count=1", timeoutSec: 600 }
  - { name: TestWsapi_IdenticalRequestsCoalesce, run: "go test ./internal/wsapi/ -run '^TestWsapi_IdenticalRequestsCoalesce$' -count=1", timeoutSec: 600 }
  - { name: TestWsapi_DiffTruncatedFlag, run: "go test ./internal/wsapi/ -run '^TestWsapi_DiffTruncatedFlag$' -count=1", timeoutSec: 600 }
  - { name: TestWsapi_WriteDeadlineClosesStuckPeer, run: "go test ./internal/wsapi/ -run '^TestWsapi_WriteDeadlineClosesStuckPeer$' -count=1", timeoutSec: 600 }
  - { name: TestRuns_AttachQueueCappedResync, run: "go test ./internal/runs/ -run '^TestRuns_AttachQueueCappedResync$' -count=1", timeoutSec: 600 }
  - { name: TestTerminal_AttachQueueCappedResync, run: "go test ./internal/terminal/ -run '^TestTerminal_AttachQueueCappedResync$' -count=1", timeoutSec: 600 }
  - { name: TestFiles_ReadCapped, run: "go test ./internal/files/ -run '^TestFiles_ReadCapped$' -count=1", timeoutSec: 600 }
  - { name: diff-viewer-shows-a-truncated-notice, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run -t 'diff viewer shows a truncated notice' src/components/diff-viewer-pane.test.tsx", timeoutSec: 900 }
  - { name: run-timeline-shows-a-truncated-history-notice, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run -t 'run timeline shows a truncated history notice' src/hooks/use-run-timeline.test.tsx", timeoutSec: 900 }
mutations:
  - { id: M1, file: internal/wsapi/conn.go, find: "c.heavySem = make(chan struct{}, limit)", replace: "c.heavySem = make(chan struct{}, 1000)", expectFail: [TestWsapi_PerConnHeavyReadsCapped] }
  - { id: M2, file: internal/wsapi/conn.go, find: "if joined {", replace: "if joined && false {", expectFail: [TestWsapi_IdenticalRequestsCoalesce] }
  - { id: M3, file: internal/wsapi/handlers.go, find: "if len(s) <= max {", replace: "if true {", expectFail: [TestWsapi_DiffTruncatedFlag] }
  - { id: M4, file: internal/wsapi/server.go, find: "t.ws.SetWriteDeadline(time.Now().Add(t.writeTimeout))", replace: "_ = t.writeTimeout", expectFail: [TestWsapi_WriteDeadlineClosesStuckPeer] }
  - { id: M5, file: internal/runs/subqueue.go, find: "if size > subQueueMaxBytes || len(q.items) >= subQueueMaxItems || q.bytes+size > subQueueMaxBytes {", replace: "if false {", expectFail: [TestRuns_AttachQueueCappedResync] }
  - { id: M6, file: internal/files/files.go, find: "f, err := os.Open(target)", replace: "maxBytes = 0; f, err := os.Open(target)", expectFail: [TestFiles_ReadCapped] }
commands:
  - { id: C-diff, run: "git diff --name-only origin/develop...HEAD", timeoutSec: 60 }
  - { id: C-go, run: "go test ./internal/wsapi/ ./internal/runs/ ./internal/terminal/ ./internal/files/ -count=1", timeoutSec: 2400 }
  - { id: C-web, run: "cd web/packages/ui && bunx tsc -b && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/diff-viewer-pane.test.tsx src/hooks/use-run-timeline.test.tsx", timeoutSec: 1800 }
---

Contract for stability-audit item #1374. The Human decided the defaults:
K=4 heavy reads per connection, 8 MB response cap, 10 s write deadline.
Run and terminal attach queues use the same 1 MiB / 512 event bound as the
daemon's other per-connection queues.
