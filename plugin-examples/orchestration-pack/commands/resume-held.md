# /resume-held

Resume the runs a daemon restart held.

Allowed tools: task_list; task_logs; task_status; task_send.
Never: push, open or edit a pull request, force anything, or resume a run whose
last step was one of those.

1. `task_list` the tasks of this workspace and find the held runs. A held run
   has no live process after the restart; `task_status` each one.
2. For each held run, one at a time: `task_logs` its tail and check git status
   in its worktree.
3. If its last step was a push or a pull-request action: inspect the branch and
   the pull request first, report what you found, and do not resume it
   automatically.
4. Otherwise send to it, in its own chat: "check git status and your last step,
   then continue".
5. Read the answer before resuming the next one. Report each run: resumed, or
   why not.
