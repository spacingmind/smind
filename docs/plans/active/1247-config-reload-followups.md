# smind config reload follow-ups (#1247)

Size: S. Issue #1247, part of #1225. Follow-up to #1235 (PR #1241).

## Findings fixed
1. Restart-only keys keep their daemon-start baseline; a pending change stays in restartRequired on every reload.
2. config.reload is serialised with a mutex.
3. Empty previous values are compared as empty, not replaced by the default.
4. The test seam is an injected field on the API, not a package global.

## Named tests
- ConfigReload_RestartOnlyKey_StaysPendingAcrossReloads
- ConfigReload_Concurrent_NoRace
- ConfigReload_EmptyPreviousValue_ComparedAsEmpty
