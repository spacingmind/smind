# A coded `folder_busy` error (ADR-0063 follow-up)

Size S. Wire-additive, no migration. Contract: `docs/plans/active/folder-busy-code.contract.md`.

## What happens today
`runs.FolderBusyError{TaskID, Title}` (internal/runs/queue.go) renders "Waiting for <title>, which is using this folder." A refused start reaches the client as a plain error message with no code. The web composer recognises it by matching that sentence (`web/packages/ui/src/lib/folder-wait.ts` `isFolderWaitingMessage`, used in `components/composer/composer.tsx`), so reword the sentence and the "waiting" styling silently breaks. The queue listing already carries a structured `waitingFor {taskId, title}`; only the refused-start path is text-matched. The wire already supports typed errors (`rpcCoder`/`rpcDataer` in internal/wsapi/wsapi.go; `RpcError.code/.data` in `web/packages/ui/src/lib/ws-client.ts`; `wsclient.RPCError`).

## Decisions
- D1 `FolderBusyError` implements `RPCCode() = "folder_busy"` and `RPCData() = {taskId, title}` (lower-case JSON keys, the same shape as `waitingFor`). The message text is unchanged.
- D2 Web: the composer decides "waiting, not an error" from `RpcError.code === "folder_busy"`, never from the text. `isFolderWaitingMessage` is deleted. The queued-prompt line keeps using the structured `waitingFor` (`folderWaitingMessage`), unchanged.
- D3 CLI and MCP: `smind task send` and the MCP `task_send` show the code first: `folder_busy: Waiting for <title>, which is using this folder.` (an agent can branch on the prefix). No other error changes.
- D4 No behaviour change to the lock itself.

## Acceptance criteria
- AC1 A start refused because another in-place task runs in the folder answers with error code `folder_busy` and data `{taskId, title}` of the holder (run.start with whenBusy reject; also via the generic `codedError`).
- AC2 The web composer shows the waiting note (status role, muted style, `queue-waiting-for`) when the error code is `folder_busy`, and the destructive alert for other errors; the same sentence text with another code or none is NOT treated as waiting.
- AC3 `smind task send` (stderr) and MCP `task_send` (tool error text) carry the `folder_busy:` prefix for that error and are unchanged for every other error.
- AC4 No remaining text match on the folder sentence in `web/packages/ui/src` (production code).

## Test scenarios (named)
`internal/runs`: `Test_FolderBusyError_carries_a_wire_code_and_data`.
`internal/wsapi`: `Test_run_start_refused_for_a_busy_folder_answers_folder_busy`.
`cmd/smind`: `Test_task_send_names_folder_busy_first`, `Test_task_send_leaves_other_errors_alone`.
`web/packages/ui`: `composer treats a folder_busy RpcError as waiting`, `composer does not treat the folder sentence without the code as waiting`.

## Mutations
M1 drop `RPCCode` from the error -> the wsapi and runs tests fail. M2 make the composer match the sentence again -> `does not treat the folder sentence without the code as waiting` fails. M3 drop the CLI/MCP prefix -> the cmd tests fail.

## Staffing
GLM peer writes it (this lane's rule); the Lead reviews every diff line, runs the mutations and requests the validator.

## Progress
- Spec and contract first.

## Validation
- Pending.
