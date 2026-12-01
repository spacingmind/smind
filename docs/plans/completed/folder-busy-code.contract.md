---
v: 1
milestone: "ADR-0063 follow-up: a coded folder_busy error replaces the web text match"
base: origin/develop
planRef: docs/plans/active/folder-busy-code.md
acs:
  - id: AC1
    text: "A start refused because another in-place task runs in the folder answers with code folder_busy and data {taskId, title}."
    covers: { tests: [FolderBusyError_carries_a_wire_code_and_data, run_start_refused_for_a_busy_folder_answers_folder_busy], frames: [] }
  - id: AC2
    text: "The web composer shows the waiting note from the folder_busy code, never from the sentence."
    covers: { tests: [composer_treats_a_folder_busy_RpcError_as_waiting, composer_does_not_treat_the_folder_sentence_without_the_code_as_waiting], frames: [] }
  - id: AC3
    text: "smind task send and MCP task_send carry the folder_busy prefix for that error only."
    covers: { tests: [task_send_names_folder_busy_first, task_send_leaves_other_errors_alone], frames: [] }
tests:
  - { name: FolderBusyError_carries_a_wire_code_and_data, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_FolderBusyError_carries_a_wire_code_and_data$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: run_start_refused_for_a_busy_folder_answers_folder_busy, run: "TMPDIR=/tmp/c5-tmp go test ./internal/wsapi/ -run \"^Test_run_start_refused_for_a_busy_folder_answers_folder_busy$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: task_send_names_folder_busy_first, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run \"^Test_task_send_names_folder_busy_first$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: task_send_leaves_other_errors_alone, run: "TMPDIR=/tmp/c5-tmp go test ./cmd/smind/ -run \"^Test_task_send_leaves_other_errors_alone$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: composer_treats_a_folder_busy_RpcError_as_waiting, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run -t \"composer treats a folder_busy RpcError as waiting\" src/components", timeoutSec: 900 }
  - { name: composer_does_not_treat_the_folder_sentence_without_the_code_as_waiting, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run -t \"composer does not treat the folder sentence without the code as waiting\" src/components", timeoutSec: 900 }
mutations:
  - { id: M1, file: internal/runs/queue.go, change: "remove RPCCode from FolderBusyError", expectFail: [FolderBusyError_carries_a_wire_code_and_data, run_start_refused_for_a_busy_folder_answers_folder_busy] }
  - { id: M2, file: web/packages/ui/src/components/composer/composer.tsx, change: "decide waiting from the message text again", expectFail: [composer_does_not_treat_the_folder_sentence_without_the_code_as_waiting] }
  - { id: M3, file: cmd/smind/mcp_tools.go, change: "drop the folder_busy prefix", expectFail: [task_send_names_folder_busy_first] }
frames: []
commands:
  - { id: C1, run: "go build ./... && go vet ./internal/runs/ ./internal/wsapi/ ./cmd/smind/", timeoutSec: 900 }
  - { id: C2, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ ./internal/wsapi/ ./cmd/smind/ ./internal/crash/ ./internal/hygiene/ -count=1", timeoutSec: 2400 }
  - { id: C3, run: "cd web/packages/ui && bunx tsc -b && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components src/lib", timeoutSec: 1800 }
  - { id: C4, run: "! grep -rn \"is using this folder\" web/packages/ui/src --include=*.ts --include=*.tsx | grep -v test | grep -v folder-wait.ts", timeoutSec: 60 }
---

Folder-busy code contract; see the plan.
