---
name: growth-release-notes
description: Draft the notes of a GitHub Release from the pull requests merged since the previous release, and submit them with goal_draft.
---

# Growth release notes

1. Find the release's tag and the previous one. List the pull requests
   merged between them through the GitHub connection, read only. Use only
   merged pull requests; skip closed ones that were not merged.
2. Call `release_notes_format` with the tag and each pull request's number
   and title. It groups them by the title's type (feat, fix, perf, docs,
   other) and writes one line per pull request.
3. Read the result. You may add one short summary paragraph at the top in
   plain words. Never invent a change, a number or a link that the pull
   requests do not show, and never mention a person by handle.
4. Submit it with `goal_draft`: `channel` is `github_release`, `target` is
   `owner/repo@tag`, `subject` is the tag and `body` is the notes.

The notes wait in the Inbox for the Human. Do not create, edit or publish the
release yourself, and do not draft the same tag twice.
