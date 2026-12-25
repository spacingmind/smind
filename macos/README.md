# Native macOS client (trial)

A SwiftUI/AppKit client for a smind daemon. It has code for what the Tauri app in `desktop/` does on a Mac, and does not
change or replace that app. Scope, choices and what is partial: issue
[#1720](https://github.com/spacingmind/smind/issues/1720).

## Open a build

1. Download `smind-native-macos` from the latest run of the `macos-native` workflow and unzip it. Open the DMG inside
   and drag the app to Applications. (The zip beside it is the same app, in the form that updates use.)
2. The app is not signed by an Apple developer account, so macOS blocks it the first time. Run
   `xattr -dr com.apple.quarantine "/Applications/sMind Native.app"`, or open it once and allow it in System Settings >
   Privacy & Security.
3. It connects to the daemon at `127.0.0.1:4648`. When none runs it starts the installed one, or offers to install the
   one inside of the app. It does not start or use a daemon before 0.25.0, which lacks events it needs. Daemons
   elsewhere are added in Settings > Connections: by address, over SSH, or with a relay pairing link.

It needs macOS 14 or later. It can run at the same time as the Tauri app, on the same daemon.

The daemon inside of a build from a branch can be newer than any release, and may change the database so that a released
sMind can no longer open it. The app never installs it without asking.

## Build it

With Xcode 26 and its Metal toolchain, which compiles the terminal's shaders. The Command Line Tools alone do not have
it; in Xcode it is a separate download (`xcodebuild -downloadComponent MetalToolchain`).

```sh
macos/scripts/build-helpers.sh --native   # optional: the daemon and the relay helper (Go, bun, Rust)
macos/scripts/build-app.sh --native       # build/sMind Native.app, for this Mac's architecture
cd macos && swift run SmindMac            # or run it without a bundle
```

## Layout

| Path | What |
|---|---|
| `Sources/SmindKit` | Wire protocol, RPC client, reconnect, models. Foundation only, so it also builds on Linux |
| `Sources/SmindMac` | The app's views. macOS only |
| `Sources/SmindMac/TerminalPane.swift` | The only file that knows the terminal engine ([SwiftTerm](https://github.com/migueldeicaza/SwiftTerm), MIT) |
| `link` | `smind-link`, a small Rust program that lends the app the desktop app's encrypted relay client |
| `scripts/build-helpers.sh` | Builds the daemon and `smind-link` for inside of the app |
| `scripts/build-app.sh` | Assembles and ad-hoc signs the `.app` |
| `scripts/package.sh` | Makes the DMG and, for a release, the signed zip and the feed for updates |
| `scripts/smoke.sh` | CI only: opens the app against a real daemon and reads its window |

The daemon owns all state. After every (re)connect the models read it again; between reads they follow
`events.subscribe` topics. Leaving a task or quitting detaches from its terminals and runs, and never stops them.

The daemon that the app installs lives where the Tauri app keeps its own
(`~/Library/Application Support/dev.spacingmind.desktop/managed-daemon`), so that both apps look after one daemon.

## Test

```sh
go build -o /tmp/smind ./cmd/smind
go build -o /tmp/fakeagent ./internal/taskrunner/fakeagent
go build -o /tmp/devseed ./internal/learning/devseed
cargo build --manifest-path macos/link/Cargo.toml
cd macos && SMIND_TEST_DAEMON=/tmp/smind SMIND_TEST_AGENT=/tmp/fakeagent SMIND_TEST_SEED=/tmp/devseed SMIND_TEST_LINK=$PWD/link/target/debug/smind-link swift test
```

On a Mac this builds the app as well, and also tests its views in a real window. Without these variables the tests
against a real daemon or relay are skipped. The `macos-native` workflow runs all of them on macOS, builds the app for Apple
silicon and Intel, and opens it.

## Shortcuts

Keys work as in the web app: an action has one key press or a chord of any number, such as ⌘K then S. A chord waits 1.5 seconds
for each next step, and a wrong key lets go of it. Only the same keys in full are a conflict; a chord that begins with the keys of
a one-step shortcut comes first. In Settings, "Record Chord…" takes each press as a step and Return saves them.
Menus show the keys of one-step shortcuts only.

## Release it

Releases do not ship this app yet. What the release workflow would do, on a macOS runner:

```sh
macos/scripts/build-helpers.sh
SMIND_RELEASE=1 macos/scripts/build-app.sh
npm ci --prefix desktop --ignore-scripts
macos/scripts/package.sh --release vX.Y.Z notes.md   # with TAURI_SIGNING_PRIVATE_KEY, the desktop updater's key
```

and then attach `macos/build/dist/*` to the release, `native-macos.json` last. From then on the app offers later releases
by itself, and refuses any that this key has not signed for that very version. A DMG that opens without the step above
needs an Apple developer account (#1066).

If you turn it on in Settings (it is off until you do), a short report of each crash is kept in `~/Library/Application Support/dev.spacingmind.native/crashes`, in the shape of
[docs/crash-reports.md](../docs/crash-reports.md). It is made from the one that macOS writes, never holds its message, and
goes nowhere.

## Not there

- Releases do not carry the app, and it is not signed by an Apple developer account (see above).
- Saved connections of the Tauri app are not imported.
- The web inspector and page reload, which exist only because the Tauri app shows a web page.
- Paced streaming text and a dictated prompt are ideas so far (#1729, #1731).

The checklist is in issue [#1720](https://github.com/spacingmind/smind/issues/1720).
