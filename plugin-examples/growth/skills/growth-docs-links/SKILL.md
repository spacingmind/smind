---
name: growth-docs-links
description: Check the links in the docs pages under docs/ and submit one broken-links report per page with goal_draft.
---

# Growth docs links

1. For every `.md` file under `docs/` in the working copy, collect its
   links. A relative link is broken when the file it names does not exist
   (ignore the `#anchor`). Do not fetch outside links; list them only if the
   page itself says they moved.
2. Also note a page that names a version, a command or a flag the code no
   longer has, when you can see that in the working copy. Say what you saw;
   do not guess.
3. For each page with at least one problem, submit one report with
   `goal_draft`: `channel` is `docs_links`, `target` is the page's path under
   `docs/`, `subject` is how many links are broken, and `body` lists each
   link, what is wrong and the fix you suggest.
4. Check `goal_draft_list` first and skip a page whose report still waits.

The report waits in the Inbox for the Human. Do not edit the docs yourself.
