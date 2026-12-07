# /release-check

Check one milestone before a release. Read-only: report, never merge.

Allowed tools: gh issue list; gh pr list; gh pr view; gh pr checks; gh run list; task_send.
Task sends allowed: 1, to the supervisor task.
Never: merge, push, tag, release, close an issue, or start a run.

1. List the milestone's items: `gh issue list --milestone "<name>" --state all`.
2. For each item, find its pull request and its state: `gh pr list --search
   "<issue number>" --state all`.
3. Flag an item with no pull request, an open pull request, or a merged pull
   request whose head is not the branch's last commit (`gh pr view <pr> --json
   state,mergeCommit,headRefOid`).
4. Check develop's CI: `gh run list --branch develop --limit 1`, or `gh pr
   checks` on the open release pull request. Report green, or red with the
   failing job.
5. Send ONE message to the supervisor with the summary: ready items, missing
   items, CI state. Nothing else.

End with one line: the summary you sent, or why you sent nothing.
