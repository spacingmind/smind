---
name: support-answer
description: Find the answer to a classified GitHub issue or Discussion in the project's docs and submit one drafted first reply with goal_draft.
---

# Support answer

1. Look for the answer in the repository's own docs and README first, then
   in earlier drafts the Human approved. Quote at most a few lines and link
   the page by its path.
2. Write a short first reply in Markdown, in the item's language:
   - `question`: the answer, the doc page it comes from, and one line on
     what to try next.
   - `bug`: thank the author, restate what fails in one sentence, and ask
     for the one missing detail (version, steps, logs) if the item lacks it.
     Do not promise a fix or a date.
   - `feature`: thank the author, say in one sentence what you understood,
     and that the maintainers will weigh it.
   - `other`: a one-line polite reply, or none.
3. Never invent a fact, a version or a link. When the docs do not answer
   the question, say so and that a maintainer will follow up.
4. Submit it with `goal_draft`: `channel` is `github_issue` or
   `github_discussion`, `target` is `owner/repo#number`, `subject` is the
   item's title and `body` is the reply.

The draft waits in the Inbox for the Human. Do not post it yourself, and do
not submit the same item twice.
