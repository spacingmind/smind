---
v: 1
milestone: "ADR-0063 slice 1: open a folder without git (in place, never deleted, no git)"
base: origin/develop
planRef: docs/plans/active/non-git-workspaces-s1.md
acs:
  - id: AC1
    text: "A folder without git can be a workspace (vcs none, resolved real path); own .git is git; root, home itself, the data directory and a symlink to them are refused; a sub-folder of a repo is none."
    covers: { tests: [create_workspace_accepts_a_folder_without_git, create_workspace_with_its_own_git_is_git, create_workspace_refuses_root_home_and_the_data_dir, create_workspace_refuses_a_symlink_to_a_refused_folder, create_workspace_stores_the_resolved_real_path, subfolder_of_a_repo_is_a_non_git_workspace], frames: [] }
  - id: AC2
    text: "A task in such a workspace runs in the folder: no worktree, no branch, no git, refs refused."
    covers: { tests: [create_task_in_place_runs_in_the_folder, create_task_in_place_refuses_refs], frames: [] }
  - id: AC3
    text: "The folder is never deleted by archive, archive with options, delete task/space/workspace, restore or discard; no removal can target a workspace folder, its parents or a system folder; a new removal site fails the audit."
    covers: { tests: [archive_task_in_place_never_removes_the_folder, archive_with_options_in_place_never_removes_the_folder, delete_task_in_place_never_removes_the_folder, delete_space_in_place_never_removes_the_folder, delete_workspace_in_place_never_removes_the_folder, restore_task_in_place_touches_no_disk, discard_task_in_place_never_removes_the_folder, removal_refuses_a_workspace_folder_its_parents_and_system_folders, removal_refuses_a_path_that_contains_a_workspace, removal_wrappers_refuse_a_user_folder_without_the_in_place_flag, every_removal_call_site_is_classified], frames: [] }
  - id: AC4
    text: "No git process runs for a vcs none workspace or an in-place task; gated calls answer not_tracked; the git state poller spawns none; readiness skips the tracked-env check; search walks the folder."
    covers: { tests: [vcs_none_runs_no_git_process, gated_calls_return_not_tracked, search_index_in_place_walks_the_folder_with_limits, in_place_task_is_not_tracked_and_the_poller_spawns_no_git, git_methods_on_an_in_place_task_answer_not_tracked, readiness_skips_the_tracked_env_check_without_git], frames: [] }
  - id: AC5
    text: "One writer per folder with the visible reason; the lock releases; other folders and git tasks never wait; a queued prompt waits and is not cancelled."
    covers: { tests: [second_in_place_run_in_the_same_folder_waits_with_the_reason, folder_lock_releases_when_the_run_finishes_errors_or_stops, other_folders_and_git_tasks_do_not_wait, queued_prompt_waits_for_the_folder_and_is_not_cancelled, queue_listing_names_who_is_holding_the_folder], frames: [] }
  - id: AC6
    text: "If .git appears the workspace flips to git at the next run start; the in-place task stays in place."
    covers: { tests: [git_init_by_the_agent_flips_the_workspace_at_the_next_run], frames: [] }
  - id: AC7
    text: "Existing git workspaces behave as before; the migration is safe."
    covers: { tests: [existing_git_workspaces_unchanged, migration_adds_workspace_vcs_and_task_in_place_with_safe_defaults, existing_rows_are_git_and_not_in_place, workspace_create_accepts_a_folder_without_git_over_the_wire], frames: [] }
  - id: AC8
    text: "UI: the dialog accepts a folder without git with a plain notice; no git surfaces for an in-place task; the waiting reason is visible."
    covers: { tests: [add_project_accepts_a_folder_without_git, no_git_surfaces_for_an_in_place_task, new_task_hides_start_from_without_git, waiting_for_the_folder_is_visible], frames: [] }
tests:
  - { name: create_workspace_accepts_a_folder_without_git, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_create_workspace_accepts_a_folder_without_git$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: create_workspace_with_its_own_git_is_git, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_create_workspace_with_its_own_git_is_git$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: create_workspace_refuses_root_home_and_the_data_dir, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_create_workspace_refuses_root_home_and_the_data_dir$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: create_workspace_refuses_a_symlink_to_a_refused_folder, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_create_workspace_refuses_a_symlink_to_a_refused_folder$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: create_workspace_stores_the_resolved_real_path, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_create_workspace_stores_the_resolved_real_path$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: subfolder_of_a_repo_is_a_non_git_workspace, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_subfolder_of_a_repo_is_a_non_git_workspace$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: create_task_in_place_runs_in_the_folder, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_create_task_in_place_runs_in_the_folder$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: create_task_in_place_refuses_refs, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_create_task_in_place_refuses_refs$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: archive_task_in_place_never_removes_the_folder, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_archive_task_in_place_never_removes_the_folder$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: archive_with_options_in_place_never_removes_the_folder, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_archive_with_options_in_place_never_removes_the_folder$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: delete_task_in_place_never_removes_the_folder, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_delete_task_in_place_never_removes_the_folder$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: delete_space_in_place_never_removes_the_folder, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_delete_space_in_place_never_removes_the_folder$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: delete_workspace_in_place_never_removes_the_folder, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_delete_workspace_in_place_never_removes_the_folder$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: restore_task_in_place_touches_no_disk, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_restore_task_in_place_touches_no_disk$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: discard_task_in_place_never_removes_the_folder, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_discard_task_in_place_never_removes_the_folder$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: removal_refuses_a_workspace_folder_its_parents_and_system_folders, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_removal_refuses_a_workspace_folder_its_parents_and_system_folders$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: removal_refuses_a_path_that_contains_a_workspace, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_removal_refuses_a_path_that_contains_a_workspace$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: every_removal_call_site_is_classified, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_every_removal_call_site_is_classified$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: removal_wrappers_refuse_a_user_folder_without_the_in_place_flag, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_removal_wrappers_refuse_a_user_folder_without_the_in_place_flag$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: vcs_none_runs_no_git_process, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_vcs_none_runs_no_git_process$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: gated_calls_return_not_tracked, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_gated_calls_return_not_tracked$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: search_index_in_place_walks_the_folder_with_limits, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_search_index_in_place_walks_the_folder_with_limits$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: git_init_by_the_agent_flips_the_workspace_at_the_next_run, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ -run \"^Test_git_init_by_the_agent_flips_the_workspace_at_the_next_run$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: migration_adds_workspace_vcs_and_task_in_place_with_safe_defaults, run: "TMPDIR=/tmp/c5-tmp go test ./internal/store/ -run \"^Test_migration_adds_workspace_vcs_and_task_in_place_with_safe_defaults$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: existing_rows_are_git_and_not_in_place, run: "TMPDIR=/tmp/c5-tmp go test ./internal/store/ -run \"^Test_existing_rows_are_git_and_not_in_place$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: second_in_place_run_in_the_same_folder_waits_with_the_reason, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_second_in_place_run_in_the_same_folder_waits_with_the_reason$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: folder_lock_releases_when_the_run_finishes_errors_or_stops, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_folder_lock_releases_when_the_run_finishes_errors_or_stops$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: other_folders_and_git_tasks_do_not_wait, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_other_folders_and_git_tasks_do_not_wait$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: queued_prompt_waits_for_the_folder_and_is_not_cancelled, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_queued_prompt_waits_for_the_folder_and_is_not_cancelled$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: queue_listing_names_who_is_holding_the_folder, run: "TMPDIR=/tmp/c5-tmp go test ./internal/runs/ -run \"^Test_queue_listing_names_who_is_holding_the_folder$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: in_place_task_is_not_tracked_and_the_poller_spawns_no_git, run: "TMPDIR=/tmp/c5-tmp go test ./internal/gitstate/ -run \"^Test_in_place_task_is_not_tracked_and_the_poller_spawns_no_git$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: workspace_create_accepts_a_folder_without_git_over_the_wire, run: "TMPDIR=/tmp/c5-tmp go test ./internal/wsapi/ -run \"^Test_workspace_create_accepts_a_folder_without_git_over_the_wire$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: git_methods_on_an_in_place_task_answer_not_tracked, run: "TMPDIR=/tmp/c5-tmp go test ./internal/wsapi/ -run \"^Test_git_methods_on_an_in_place_task_answer_not_tracked$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: readiness_skips_the_tracked_env_check_without_git, run: "TMPDIR=/tmp/c5-tmp go test ./internal/wsapi/ -run \"^Test_readiness_skips_the_tracked_env_check_without_git$\" -timeout 300s -count=1 -v | grep -E \"^--- PASS\" | grep -q PASS", timeoutSec: 900 }
  - { name: add_project_accepts_a_folder_without_git, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run -t \"add_project_accepts_a_folder_without_git\" src/components", timeoutSec: 900 }
  - { name: no_git_surfaces_for_an_in_place_task, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run -t \"no_git_surfaces_for_an_in_place_task\" src/components", timeoutSec: 900 }
  - { name: new_task_hides_start_from_without_git, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run -t \"new_task_hides_start_from_without_git\" src/components", timeoutSec: 900 }
  - { name: waiting_for_the_folder_is_visible, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run -t \"waiting_for_the_folder_is_visible\" src/components", timeoutSec: 900 }
  - { name: existing_git_workspaces_unchanged, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ ./internal/store/ ./internal/runs/ ./internal/gitstate/ ./internal/gitsafe/ -count=1", timeoutSec: 2400 }
mutations:
  - { id: M1, file: internal/workspace/delete.go, change: "drop the t.InPlace early return in checkpointAndRemoveWorktree", expectFail: [archive_task_in_place_never_removes_the_folder, delete_task_in_place_never_removes_the_folder] }
  - { id: M2, file: internal/workspace/archive_branch.go, change: "drop the assertRemovable check from removeLeftoverWorktree", expectFail: [removal_wrappers_refuse_a_user_folder_without_the_in_place_flag] }
  - { id: M3, file: internal/workspace/commit.go, change: "remove every taskGitless gate in commit.go (TaskFiles, TaskFileDiff, TaskStage, CommitTask, TaskDiffStat and the two choke points)", expectFail: [gated_calls_return_not_tracked] }
  - { id: M9, file: internal/workspace/task.go, change: "createInPlaceTask runs a git command", expectFail: [vcs_none_runs_no_git_process] }
  - { id: M4, file: internal/workspace/workspace.go, change: "drop the home-directory refusal", expectFail: [create_workspace_refuses_root_home_and_the_data_dir] }
  - { id: M5, file: internal/workspace/workspace.go, change: "drop the symlink resolution before the refusals", expectFail: [create_workspace_refuses_a_symlink_to_a_refused_folder] }
  - { id: M6, file: internal/runs/queue.go, change: "remove the folder-busy check", expectFail: [second_in_place_run_in_the_same_folder_waits_with_the_reason] }
  - { id: M7, file: internal/workspace/archive_branch.go, change: "add an unclassified os.RemoveAll", expectFail: [every_removal_call_site_is_classified] }
  - { id: M8, file: internal/runs/queue.go, change: "make FolderBusyError cancel a queued item in deliverOne", expectFail: [queued_prompt_waits_for_the_folder_and_is_not_cancelled] }
frames: []
commands:
  - { id: C1, run: "go build ./... && go vet ./internal/workspace/ ./internal/runs/ ./internal/store/ ./internal/gitstate/ ./internal/wsapi/", timeoutSec: 900 }
  - { id: C2, run: "TMPDIR=/tmp/c5-tmp go test ./internal/workspace/ ./internal/store/ ./internal/runs/ ./internal/gitstate/ ./internal/gitsafe/ ./internal/wsapi/ -count=1", timeoutSec: 2400 }
  - { id: C3, run: "cd web/packages/ui && bunx tsc -b && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components src/hooks src/lib", timeoutSec: 1800 }
  - { id: C4, run: "go test ./internal/hygiene/ -count=1", timeoutSec: 900 }
limits: { budgetUsd: 5, maxMinutes: 120 }
---

# ADR-0063 slice 1 validation contract

Spec: `docs/plans/active/non-git-workspaces-s1.md`. HIGH-RISK. Every deletion test uses a temp folder with an uncommitted file and a nested directory and asserts they survive; the no-git tests put a fake `git` first on PATH that records every invocation (a marker file) and assert it never ran. Frames (the Lead's, WEB-HARNESS or REAL-WINDOW labelled in the PR): add-project notice, a task in a no-git folder, the waiting reason; light and dark at 1280 and 390.
