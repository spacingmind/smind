---
name: growth-changelog
description: Draft the weekly markdown changelog of the pull requests merged in the last seven days, and submit it with goal_draft.
---

# Growth weekly changelog

1. Check `goal_draft_list` first: if this week already has a `changelog`
   draft, stop.
2. List the pull requests merged in the last seven days through the GitHub
   connection, read only, and format them with `release_notes_format`, using
   the week's Monday date (`YYYY-MM-DD`) as the tag.
3. Start the page with a heading `Week of <Monday date>` and one sentence on
   the week. Keep every line to what the pull requests show.
4. Submit it with `goal_draft`: `channel` is `changelog`, `target` is
   `docs/changelog/<Monday date>.md`, `subject` is `Week of <Monday date>`
   and `body` is the page.

The changelog waits in the Inbox for the Human. Do not commit, push or post
it yourself. There is no social media post.
