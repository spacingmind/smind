//! The agent-browser webview shell (ADR-0061 section 3, the desktop host;
//! docs/plans/completed/desktop-browser-for-agents.md AC17-AC20): the child
//! webview the desktop app hosts so a person can watch what the agent's
//! browser does, and the security floor it is built on.
//!
//! THIS FILE IS THE SHELL ONLY. Everything here is a pure function with its
//! tests; nothing creates a window, nothing is called from `setup`, and no
//! command is registered. The wire-up -- the host registration over the
//! daemon connection, the builder that applies [`navigation_decision`] in
//! `on_navigation` and [`new_window_decision`] in `on_new_window`, the data
//! store per workspace, and the visible "agent is controlling the browser"
//! indicator with its stop control -- arrives with the desktop driver PR;
//! until then the headless host on the daemon remains the only host that
//! executes a call.
//!
//! The security shape is fixed here, because it is what makes the webview
//! safe to build at all (the threat model's "a page calling the desktop IPC"
//! row):
//!
//! * The webview's label ([`host_label`]) is granted NOTHING: no capability's
//!   `windows` list names it (a test pins both templates), so there is no
//!   invoke bridge, no event listener, no window permission -- nothing.
//! * The desktop proxy origin is never navigable from it: a page there is
//!   trusted by [`crate::ipc_guard`] and holds the app's IPC bridge.
//! * A page shown in it never matches the origin guard (a test pins that
//!   too), which is the second, independent wall behind the empty grant.

// Nothing in this file runs in the app yet (the driver PR wires it); the
// functions are the shell's contract, unit-tested below, and dead code is
// allowed until that PR calls them (the same discipline as `overlay_icon`'s
// cfg_attr in lib.rs).
#![allow(dead_code)]

use std::path::{Path, PathBuf};

use url::Url;

use crate::ipc_guard::ProxyOrigin;

/// The fixed label of the agent-browser webview. It is a constant, never
/// built from page or daemon input, and no capability names it as a window
/// pattern (the tests pin both templates), so the webview is granted nothing
/// at all: without a capability there is no invoke bridge to refuse.
pub fn host_label() -> &'static str {
    "agent-browser"
}

/// The directory of the webview's data store (its profile) for one workspace:
/// `root/<workspace id>`. A profile is per workspace and never shared with
/// another workspace, with the person's own browser or with the app's own
/// webview (ADR-0061 section 4). The id must be one plain name: anything
/// empty, absolute, or carrying `..`, `/` or `\` -- or a lone `.` -- is
/// refused, so the directory can never escape the root or be the root itself.
pub fn data_store_dir(root: &Path, workspace_id: &str) -> Result<PathBuf, String> {
    if workspace_id.is_empty() {
        return Err("the workspace id is empty".to_string());
    }
    if Path::new(workspace_id).is_absolute() {
        return Err(format!("the workspace id {workspace_id:?} must not be an absolute path"));
    }
    for bad in ["..", "/", "\\"] {
        if workspace_id.contains(bad) {
            return Err(format!("the workspace id {workspace_id:?} must not contain {bad:?}"));
        }
    }
    if workspace_id == "." {
        return Err("the workspace id must not be the root itself".to_string());
    }
    Ok(root.join(workspace_id))
}

/// The navigation rule of the agent-browser webview (ADR-0061 section 5,
/// applied on every navigation hop, popups included). The shell's hard floor:
///
/// * only `http` and `https` -- `file:`, `data:`, `javascript:`, `blob:`,
///   `view-source:`, `chrome:`/`about:` and every other scheme are refused;
/// * no userinfo: a URL with user information is refused, as the daemon's
///   policy refuses it (`http://u@127.0.0.1:<port>/` would land on the
///   trusted page);
/// * never the desktop proxy origin. [`ProxyOrigin::matches`] is exact
///   (`127.0.0.1:<port>`, the IPC origin), but a NAVIGATION lands on the
///   trusted page through every loopback spelling, so the whole 127/8 block,
///   `::1`, `localhost` and its subdomains are refused on the proxy's port.
///
/// The rest of section 5 -- the loopback default, the human's exact hosts,
/// resolved-address checks, the tab pool -- is the daemon's own `checkURL`,
/// which the driver PR shares with this shell; until then every http(s) URL
/// that is not the proxy origin is for the driver to vet, not the shell.
/// The initial page the webview is created on is the driver's concern too.
pub fn navigation_decision(proxy: &ProxyOrigin, target: &Url) -> Result<(), String> {
    if target.scheme() != "http" && target.scheme() != "https" {
        return Err(format!(
            "refused: {} URLs are not allowed (only http and https)",
            target.scheme()
        ));
    }
    if !target.username().is_empty() || target.password().is_some() {
        return Err("refused: a URL with user information is not allowed".to_string());
    }
    if is_loopback_on_port(target, proxy.port()) {
        return Err(
            "refused: the sMind proxy origin is not reachable from the agent's browser".to_string(),
        );
    }
    Ok(())
}

/// Whether `target` is `http://<loopback spelling>:port/...`: the proxy origin
/// as a navigation is concerned (the browser resolves `localhost` and the rest
/// of 127/8 to this machine, so all of these land on the trusted page).
fn is_loopback_on_port(target: &Url, port: u16) -> bool {
    if target.scheme() != "http" || target.port_or_known_default() != Some(port) {
        return false;
    }
    match target.host() {
        Some(url::Host::Ipv4(v4)) => v4.is_loopback(),
        Some(url::Host::Ipv6(v6)) => v6.is_loopback(),
        Some(url::Host::Domain(d)) => {
            let d = d.to_ascii_lowercase();
            d == "localhost" || d.ends_with(".localhost")
        }
        _ => false,
    }
}

/// The new-window rule: the SAME decision as navigation, never its own path.
/// `window.open` and `target=_blank` popups are navigations with a window
/// attached, so this is what an `on_new_window` handler must call, and the
/// driver answers a refused popup with `NewWindowResponse::Deny`.
pub fn new_window_decision(proxy: &ProxyOrigin, target: &Url) -> Result<(), String> {
    navigation_decision(proxy, target)
}

#[cfg(test)]
mod tests {
    use super::*;

    /// The capability templates, read from the crate: the same files `setup` adds with the proxy
    /// origin written in. The placeholder is irrelevant to the `windows` lists under test.
    const PROXY_CAPABILITY: &str = include_str!("../capability-templates/proxy.json");
    const TASK_CAPABILITY: &str = include_str!("../capability-templates/task-window.json");

    const PORT: u16 = 47123;

    fn url(s: &str) -> Url {
        s.parse().unwrap()
    }

    #[test]
    fn host_label_is_fixed() {
        assert_eq!(host_label(), "agent-browser");
        // A label, not a pattern fragment: no glob characters to broaden a match later.
        assert!(!host_label().contains('*'));
        assert!(!host_label().contains('?'));
    }

    #[test]
    fn data_store_per_workspace() {
        let root = Path::new("/data/agent-browser");
        // One directory per workspace id: two ids never share one.
        let a = data_store_dir(root, "1").unwrap();
        let b = data_store_dir(root, "2").unwrap();
        assert_ne!(a, b);
        assert_eq!(a, PathBuf::from("/data/agent-browser/1"));
        assert_eq!(b, PathBuf::from("/data/agent-browser/2"));
        // The same id always maps to the same directory.
        assert_eq!(a, data_store_dir(root, "1").unwrap());
        // An id that could escape the root, or be the root, is refused.
        for bad in ["", "/etc", "a/b", "a\\b", "..", "x/../y", "."] {
            assert!(data_store_dir(root, bad).is_err(), "{bad:?} must be refused");
        }
    }

    #[test]
    fn proxy_origin_not_navigable() {
        let proxy = ProxyOrigin::new(PORT);
        // The proxy origin is refused: every loopback spelling of its port,
        // paths, queries and fragments included.
        for u in [
            "http://127.0.0.1:47123/",
            "http://127.0.0.2:47123/",
            "http://127.0.0.1:47123/app?k=x#frag",
            "http://localhost:47123/",
            "http://app.localhost:47123/",
            "http://[::1]:47123/",
            "http://user@127.0.0.1:47123/",
        ] {
            assert!(navigation_decision(&proxy, &url(u)).is_err(), "{u} must be refused");
        }
        // Every non-http(s) scheme is refused.
        for u in [
            "file:///etc/passwd",
            "data:text/html,x",
            "javascript:alert(1)",
            "blob:http://localhost/abc",
            "view-source:http://localhost:3000/",
            "about:blank",
            "ftp://localhost/",
            "ws://localhost:3000/",
        ] {
            assert!(navigation_decision(&proxy, &url(u)).is_err(), "{u} must be refused");
        }
        // An ordinary http(s) page passes the shell's floor; the daemon's own
        // loopback/allowlist policy (shared by the driver PR) vets it further.
        for u in [
            "http://localhost:3000/",
            "http://127.0.0.1:47124/",
            "https://example.test/",
            "https://127.0.0.1:47123/",
        ] {
            assert!(navigation_decision(&proxy, &url(u)).is_ok(), "{u} must pass the shell");
        }
    }

    /// A popup is a navigation with a window attached: the new-window path answers EXACTLY what
    /// navigation answers, never a rule of its own.
    #[test]
    fn the_new_window_handler_uses_the_same_decision() {
        let proxy = ProxyOrigin::new(PORT);
        for u in [
            "http://127.0.0.1:47123/",
            "http://user@127.0.0.1:47123/",
            "http://localhost:3000/",
            "file:///etc/passwd",
            "about:blank",
            "https://example.test/",
        ] {
            let target = url(u);
            assert_eq!(
                navigation_decision(&proxy, &target).is_ok(),
                new_window_decision(&proxy, &target).is_ok(),
                "the new-window handler must answer what navigation answers for {u}"
            );
        }
        // The proxy origin is not a way back in through a popup either.
        assert!(new_window_decision(&proxy, &url("http://127.0.0.1:47123/")).is_err());
    }

    #[test]
    fn host_label_matches_no_capability() {
        for (name, template) in [("proxy", PROXY_CAPABILITY), ("task-window", TASK_CAPABILITY)] {
            let json: serde_json::Value =
                serde_json::from_str(template).unwrap_or_else(|e| panic!("{name} template parses: {e}"));
            let identifier = json["identifier"].as_str().unwrap_or("?");
            let windows = json["windows"].as_array().unwrap_or_else(|| panic!("{name} windows list"));
            assert!(!windows.is_empty(), "{name} template carries a windows list");
            for w in windows {
                let entry = w.as_str().unwrap_or("");
                assert_ne!(
                    entry,
                    host_label(),
                    "the {identifier} capability names the agent-browser webview"
                );
                assert!(
                    !glob_matches(entry, host_label()),
                    "the {identifier} capability pattern {entry:?} matches the agent-browser webview"
                );
            }
            // The label never appears in a template at all, so a future edit cannot
            // grant it by substring or glob without failing this test first.
            assert!(
                !template.contains(host_label()),
                "the {name} capability template mentions the agent-browser label"
            );
        }
    }

    #[test]
    fn host_page_cannot_invoke() {
        // A page the agent browses is never the proxy origin, so the command-level origin guard
        // (ipc_guard::verdict, via ProxyOrigin::matches) answers no match for it. With no
        // capability naming the label, that is the second, independent wall.
        let proxy = ProxyOrigin::new(PORT);
        for u in [
            "http://localhost:4173/",
            "http://127.0.0.1:4173/",
            "http://127.0.0.1:47124/",
            "https://intranet.test/",
            "http://127.0.0.2:47123/",
        ] {
            assert!(!proxy.matches(&url(u)), "{u} must not match the proxy origin");
        }
        // Control: the guard itself is unchanged -- the app's own window still passes.
        assert!(proxy.matches(&url("http://127.0.0.1:47123/")));
    }

    /// A minimal glob (the `*` and `?` of a capability's window pattern), so the test can say
    /// "no pattern matches the agent-browser label", not merely "no entry is spelled exactly like
    /// it": `task-*` is a pattern, and a hostile or careless `agent-*` would match too.
    fn glob_matches(pattern: &str, s: &str) -> bool {
        let p: Vec<char> = pattern.chars().collect();
        let s: Vec<char> = s.chars().collect();
        fn go(p: &[char], s: &[char]) -> bool {
            match p.first() {
                None => s.is_empty(),
                Some('*') => go(&p[1..], s) || (!s.is_empty() && go(p, &s[1..])),
                Some('?') => !s.is_empty() && go(&p[1..], &s[1..]),
                Some(&c) => !s.is_empty() && s[0] == c && go(&p[1..], &s[1..]),
            }
        }
        go(&p, &s)
    }
}
