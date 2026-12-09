# /sentinel-tick

Hourly check-in for the Sentinel automation of a Managed workspace. Read the
workspace, then send at most one nudge.

Allowed tools: run_health; queue_list; task_list; task_status; task_logs; task_send.
Task sends allowed: 1, to the supervisor task.
Read-only otherwise: change nothing, start nothing, stop nothing, merge
nothing, push nothing, and answer no permission request.

## 1. Machine readings

Call `run_health` and list every running run with its verdict (`RATE-LIMIT`,
`STALE`, `OVERDUE`), then the queued work from `queue_list`.

## 2. Team state

`task_list` the active tasks of this workspace and `task_status` each running
lead. Note which are working, which wait on a permission, and which are silent.

## 3. Capacity

Count the running leads against the lead cap, and the runs that are
rate-limited. When a seat's quota is out, say which fallback seat the
supervisor should use.

## 4. Stalled leads

A lead is stalled when its run is `STALE` or `OVERDUE`, or when it has had no
event for a long time. Read its tail with `task_logs` to see its last step; do
not message it yourself.

## 5. One combined nudge

If anything needs the supervisor, send ONE message to the supervisor task: the
task ids, the verdicts, and what to do first, in a few lines. If nothing does,
send nothing.

End with one line: the action you took, or the reason there was none.
