# Native work area and shell repairs (#1746)

Size: L — several independent native lifecycle and input fixes.

Acceptance: shared locale-independent money entry; closing tabs ends PTYs but hiding keeps them; text override survives reload; archived documents are removed and bulk close asks once; dragged tabs name their task; attachment previews are cleaned on startup/quit; command deadlines include inherited pipes; manual reconnect retains the link; duplicate scope ids cannot trap.

Named tests: NativeCareTests (command deadline and text reload), PermissionSettingsTests.repeatedScopeIDsDoNotTrap; native view tests cover tab lifecycle and money entry where platform support permits.

Out of scope: chat/drafts, DaemonConnection, SidebarModel, goal editing semantics. K7 off-main-actor parsing and unchanged-diff caching are included in `Worktree` ready for #1751. No agents, daemon access, PR creation or merge.

Validation: run failing regression tests before fixes, kit tests, native build, repository test/lint. SmindMacTests require CI. Human will create the PR; independent validation cannot be requested without violating the no-agent rule.
