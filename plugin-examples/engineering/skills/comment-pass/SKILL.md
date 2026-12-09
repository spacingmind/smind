---
name: comment-pass
description: Use only when the brief says the outcome is a comment pass. Delete narration in the named diff and do not change logic.
---

# Comment pass

Touch only comments and lint suppressions in the named diff. Do not change logic, rename symbols, or format unrelated code.

Delete narration, banners, and commented-out code. Keep a license header, a doc comment that is the public contract, a comment about behavior forced by an outside system, and an issue link for a constraint the code cannot express.

A suppression that hides a real bug is listed as must-kill with the symbol. Do not fix it in this pass. If a keep is uncertain, delete the comment.

Report the diff stat, `git diff --check`, and each must-kill symbol. Do not push and do not open a pull request.
