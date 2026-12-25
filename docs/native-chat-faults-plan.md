# Native chat fault repairs (#1746)

Size: L (6): scope 1, PRs 1, risk 2, decisions 0, verification 2.

Acceptance: preserve text drafts by daemon and chat/task, remove sent/empty text;
show all auto-cancelled queue items until persisted dismissal, with full text and restore;
send only changed goal fields; serialize footer submissions; preserve unread marks;
use the current daemon's client ID; bound connection establishment/subscription;
clear foreign completion paths and attachment limits.

Named regression suites: ChatFaultTests (K1, K2, K3, K6, K8, K9),
ChatWorkAreaTests (draft relaunch, cancellation first load, completion reset),
FooterSubmissionTests.retryTwiceStartsOneTurn (K10).
Each imported proof runs against the old implementation before repair.

No architecture or dependency changes. Attachments remain transient. No daemon on
4648 is used; live tests own isolated daemons. No PR is created by this task.
Validation is limited to local kit tests and app build without Xcode; Mac view
tests and interactive frames require CI or a human. Final report includes evidence
and proposed PR text. Living behavior is documented in macos/README.md.
