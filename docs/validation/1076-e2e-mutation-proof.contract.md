---
v: 1
milestone: "Finish e2e CI suite: mutation proof (issue #1076 AC7)"
base: origin/develop
acs:
  - id: AC7
    text: "Each phase 2 fix that has a real-browser spec has a recorded revert-the-fix mutation (revert, red, restore) with evidence in web/e2e/README.md."
    covers: { tests: [mutation_proof_table_present, e2e_scripts_pass], frames: [] }
tests:
  - { name: mutation_proof_table_present, run: "grep -q '## Mutation proof (AC7)' web/e2e/README.md", timeoutSec: 60 }
  - { name: e2e_scripts_pass, run: "node --test web/e2e/scripts/*.test.mjs", timeoutSec: 300 }
---

# Contract: issue #1076 AC7 mutation proof

Evidence and RED/GREEN runs are recorded in `web/e2e/README.md` (Mutation proof (AC7) section).
