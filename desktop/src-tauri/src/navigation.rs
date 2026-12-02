//! Shared webview navigation and new-window policy for the main and task windows.
//!
//! Only the loopback proxy origin (exact scheme/host/port, no userinfo) may
//! navigate inside a webview. Non-proxy `http:`/`https:` links without userinfo
//! open in the OS browser; every other URL (`file:`, `javascript:`, custom
//! schemes, URLs with userinfo) is refused and never reaches the OS opener.
//! Both main and task windows deny `window.open` / `target=_blank`.

use tauri::webview::{NewWindowResponse, WebviewWindowBuilder};
use url::Url;

use crate::ipc_guard::ProxyOrigin;

/// Verdict for a webview navigation request.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum NavigationDecision {
    /// Same proxy origin (and no userinfo): allow the webview to navigate.
    Allow,
    /// Non-proxy `http:` or `https:` URL (without userinfo): refuse in-webview
    /// navigation and hand the URL to the OS opener.
    OpenExternal,
    /// Anything else (`file:`, `javascript:`, custom schemes, userinfo): refuse
    /// in-webview navigation and never call the OS opener.
    Deny,
}

/// Pure navigation policy shared by the main and task windows.
pub fn decide(proxy: &ProxyOrigin, url: &Url) -> NavigationDecision {
    if proxy.matches(url) {
        return NavigationDecision::Allow;
    }
    if !url.username().is_empty() || url.password().is_some() {
        return NavigationDecision::Deny;
    }
    if matches!(url.scheme(), "http" | "https") {
        NavigationDecision::OpenExternal
    } else {
        NavigationDecision::Deny
    }
}

/// Applies [`decide`] and invokes `open` only for [`NavigationDecision::OpenExternal`].
/// Returns `true` iff the webview should proceed with the navigation.
pub fn handle_with_opener<F>(proxy: &ProxyOrigin, url: &Url, open: F) -> bool
where
    F: FnOnce(&str),
{
    match decide(proxy, url) {
        NavigationDecision::Allow => true,
        NavigationDecision::OpenExternal => {
            open(url.as_str());
            false
        }
        NavigationDecision::Deny => {
            // Log only the scheme: the URL may carry userinfo or local paths.
            log::warn!("navigation refused: scheme={}", url.scheme());
            false
        }
    }
}

/// Attaches the shared navigation guard and `on_new_window` deny policy to a
/// window builder. Both the main window (`lib.rs`) and task windows
/// (`windows.rs`) must build through this helper.
pub fn guard_navigation<'a, R: tauri::Runtime, M: tauri::Manager<R>>(
    builder: WebviewWindowBuilder<'a, R, M>,
    proxy: ProxyOrigin,
) -> WebviewWindowBuilder<'a, R, M> {
    builder
        .on_navigation(move |url| {
            handle_with_opener(&proxy, url, |s| {
                let _ = tauri_plugin_opener::open_url(s, None::<&str>);
            })
        })
        .on_new_window(|_url, _features| NewWindowResponse::Deny)
}

#[cfg(test)]
mod tests {
    use super::*;

    const PORT: u16 = 47123;

    fn proxy() -> ProxyOrigin {
        ProxyOrigin::new(PORT)
    }

    fn url(s: &str) -> Url {
        s.parse().expect("valid test URL")
    }

    #[test]
    fn navigation_decision_table() {
        let cases: &[(&str, NavigationDecision)] = &[
            // Proxy origin: allow in-webview navigation.
            ("http://127.0.0.1:47123", NavigationDecision::Allow),
            ("http://127.0.0.1:47123/", NavigationDecision::Allow),
            (
                "http://127.0.0.1:47123/?k=secret#/workspace/1/task/2",
                NavigationDecision::Allow,
            ),
            // Non-proxy http/https without userinfo: open externally.
            ("https://github.com/spacingmind/smind", NavigationDecision::OpenExternal),
            ("http://example.com/docs", NavigationDecision::OpenExternal),
            ("http://127.0.0.1:47124/", NavigationDecision::OpenExternal),
            ("https://127.0.0.1:47123/", NavigationDecision::OpenExternal),
            ("http://localhost:47123/", NavigationDecision::OpenExternal),
            // Userinfo: always refused (never in-webview, never opened externally).
            ("http://user@127.0.0.1:47123/", NavigationDecision::Deny),
            ("http://user:pass@127.0.0.1:47123/", NavigationDecision::Deny),
            ("http://:pass@127.0.0.1:47123/", NavigationDecision::Deny),
            ("https://user@example.com/", NavigationDecision::Deny),
            // Non-http(s) schemes: always refused and never handed to the OS opener.
            ("file:///etc/passwd", NavigationDecision::Deny),
            ("file:///tmp/x.html", NavigationDecision::Deny),
            ("javascript:alert(1)", NavigationDecision::Deny),
            ("data:text/html,<h1>hi</h1>", NavigationDecision::Deny),
            ("smind://task/42", NavigationDecision::Deny),
            ("mailto:test@example.com", NavigationDecision::Deny),
            ("custom-scheme://launch/payload", NavigationDecision::Deny),
            ("about:blank", NavigationDecision::Deny),
            ("tauri://localhost/", NavigationDecision::Deny),
            ("blob:http://127.0.0.1:47123/abc", NavigationDecision::Deny),
        ];

        let p = proxy();
        for (raw, want) in cases {
            let parsed = url(raw);
            assert_eq!(decide(&p, &parsed), *want, "decide({raw})");

            let mut opened: Option<String> = None;
            let allowed = handle_with_opener(&p, &parsed, |s| opened = Some(s.to_string()));
            match want {
                NavigationDecision::Allow => {
                    assert!(allowed, "{raw} must be allowed");
                    assert!(opened.is_none(), "{raw} must not call OS opener");
                }
                NavigationDecision::OpenExternal => {
                    assert!(!allowed, "{raw} must not navigate in webview");
                    assert_eq!(opened.as_deref(), Some(parsed.as_str()), "{raw} must call OS opener");
                }
                NavigationDecision::Deny => {
                    assert!(!allowed, "{raw} must be refused");
                    assert!(opened.is_none(), "{raw} must never reach OS opener");
                }
            }
        }
    }

    fn strip_comments(src: &str) -> String {
        src.lines()
            .filter(|l| !l.trim_start().starts_with("//"))
            .collect::<Vec<_>>()
            .join("\n")
    }

    fn fn_body<'a>(src: &'a str, marker: &str) -> &'a str {
        let rest = src
            .split(marker)
            .nth(1)
            .unwrap_or_else(|| panic!("{marker} exists"));
        rest.split("\n}\n").next().expect("closing brace")
    }

    #[test]
    fn guard_navigation_denies_new_windows_and_uses_handle_with_opener() {
        let src = include_str!("navigation.rs");
        let body = strip_comments(fn_body(src, "pub fn guard_navigation<"));
        assert!(
            body.contains(".on_navigation(") && body.contains("handle_with_opener("),
            "guard_navigation must install on_navigation backed by handle_with_opener"
        );
        assert!(
            body.contains(".on_new_window(|_url, _features| NewWindowResponse::Deny)"),
            "guard_navigation must deny new windows"
        );
    }

    #[test]
    fn main_and_task_window_builders_share_guard_navigation() {
        // Main window in lib.rs
        let lib = include_str!("lib.rs");
        let lib_run = strip_comments(fn_body(lib, "pub fn run()"));
        assert!(
            lib_run.contains("navigation::guard_navigation("),
            "main window builder in lib.rs must call navigation::guard_navigation"
        );
        assert!(
            !lib_run.contains(".on_navigation("),
            "lib.rs must not install a separate raw on_navigation handler"
        );
        assert!(
            !lib_run.contains("tauri_plugin_opener::open_url("),
            "lib.rs must not call tauri_plugin_opener::open_url directly"
        );

        // Task windows in windows.rs
        let windows = include_str!("windows.rs");
        let create = strip_comments(fn_body(windows, "fn create_task_window("));
        assert!(
            create.contains("navigation::guard_navigation("),
            "task window builder in windows.rs must call navigation::guard_navigation"
        );
        assert!(
            !create.contains(".on_navigation("),
            "windows.rs must not install a separate raw on_navigation handler"
        );
        assert!(
            !create.contains("tauri_plugin_opener::open_url("),
            "windows.rs must not call tauri_plugin_opener::open_url directly"
        );
    }
}
