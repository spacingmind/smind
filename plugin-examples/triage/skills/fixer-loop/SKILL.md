---
name: fixer-loop
description: Fix a routed bug only after a failing command proves it, and stop after two failed tries.
---

# Fixer loop

1. Find or write a command that fails because of the bug (a test, a script, a curl). Run it and keep the failing output. Without a failing command, do not change any code: report that the bug is not reproduced and stop.
2. Make the smallest fix. Run the same command again; it must pass.
3. Count every fix attempt that leaves the command failing. After two failed tries, stop. Do not try a third. Report what you tried, the last failing output and what you suspect.
4. End with the failing command, its passing output after the fix, and the files changed.
