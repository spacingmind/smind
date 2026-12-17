---
name: support-docs-page
description: Turn a question asked again and again into a drafted docs page with goal_draft, instead of one more reply.
---

# Support docs page

Use this when `goal_draft_list` already shows two or more drafts that answer
the same question.

1. Write one docs page in Markdown that answers the question once and for
   all: a title, the short answer, the steps, and the related pages.
2. Pick a path under `docs/` that fits the repository's docs layout, ending
   in `.md`. Do not overwrite a page that exists; pick a new name.
3. Submit it with `goal_draft`: `channel` is `docs_page`, `target` is the
   path, `subject` is the page's title and `body` is the page.
4. Also submit the reply for the new item, as the support-answer skill says,
   pointing to the proposed page by its path.

Both drafts wait in the Inbox for the Human.
