# Growth pack

A built-in smind pack (issue #1586) for what a project tells the outside
world, as drafts only. Install it with `builtin:growth`.

It adds:

- The `growth:writer` seat profile. A run of this profile, contributed by
  the pack, gets a fixed catalogue of four tools: `goal_read`,
  `goal_draft_list`, `release_notes_format` and `goal_draft`.
- Three skills:
  - `growth-release-notes`: notes for a GitHub Release from the pull
    requests merged since the previous release.
  - `growth-changelog`: a weekly markdown changelog page under
    `docs/changelog/`.
  - `growth-docs-links`: one report per docs page with broken links.
- The `/growth-pass` command, which drafts all three for a goal.

Every draft waits in the Inbox as a draft_approval decision. smind never
publishes a release, commits a changelog or edits the docs: that stays with
the Human. There is no social media channel.

Give the goal a GitHub connection up to `draft` (for example
`--connections github=draft`), so the seat can read pull requests and any
call that would publish is held as a draft too.
