# Native macOS client (trial)

A SwiftUI/AppKit client for a smind daemon on the same Mac, limited to the sidebar, chat and terminal. It exists to
be compared with the Tauri app in `desktop/`, which it does not change or replace. Scope, choices and what is compared:
issue [#1720](https://github.com/spacingmind/smind/issues/1720).

## Open a build

1. Download `smind-native-macos` from the latest run of the `macos-native` workflow and unzip it twice (GitHub wraps the
   app's own zip).
2. The app is not signed by an Apple developer account, so macOS blocks it the first time. Move it to Applications, then
   run `xattr -dr com.apple.quarantine "/Applications/sMind Native.app"`, or open it once and allow it in System
   Settings > Privacy & Security.
3. Have a daemon running: open the sMind app, or run `smind serve`. The app connects to `127.0.0.1:4648`; another port
   goes in its Settings.

It needs macOS 14 or later. It can run at the same time as the Tauri app, on the same daemon.

## Build it

With Xcode 26 and its Metal toolchain, which compiles the terminal's shaders. The Command Line Tools alone do not have
it; in Xcode it is a separate download (`xcodebuild -downloadComponent MetalToolchain`).

```sh
macos/scripts/build-app.sh --native   # build/sMind Native.app, for this Mac's architecture
cd macos && swift run SmindMac        # or run it without a bundle
```

## Layout

| Path | What |
|---|---|
| `Sources/SmindKit` | Wire protocol, RPC client, reconnect, models. Foundation only, so it also builds on Linux |
| `Sources/SmindMac` | The app's views. macOS only |
| `Sources/SmindMac/TerminalPane.swift` | The only file that knows the terminal engine ([SwiftTerm](https://github.com/migueldeicaza/SwiftTerm), MIT) |
| `scripts/build-app.sh` | Assembles and ad-hoc signs the `.app` |
| `scripts/smoke.sh` | CI only: opens the app against a real daemon and reads its window |

The daemon owns all state. After every (re)connect the models read it again; between reads they follow
`events.subscribe` topics. Leaving a task or quitting detaches from its terminal and runs, and never stops them.

## Test

```sh
go build -o /tmp/smind ./cmd/smind
go build -o /tmp/fakeagent ./internal/taskrunner/fakeagent
cd macos && SMIND_TEST_DAEMON=/tmp/smind SMIND_TEST_AGENT=/tmp/fakeagent swift test
```

On a Mac this builds the app as well, and also tests its views in a real window. Without the two variables the tests
against a real daemon are skipped. The `macos-native` workflow runs all of them on macOS, builds the app for Apple
silicon and Intel, and opens it.

## Not in the trial

- Remote daemons, the relay, password login and starting a daemon.
- Answering an agent's question (the app says one is waiting), attachments, model and permission mode, steering.
- Everything else the web UI has: diff, files, browser, settings, automations, inbox, updates.
