//! `#1059` on Windows: the real app menu tree (`menu::build`, muda's native
//! items) follows the web's enable/disable snapshot through the same path
//! `app_menu_set_state` runs. The unit tests in `src/menu.rs` cover the rules
//! over a fake item; this one shows the native Windows items take the state.
//!
//! Windows only: muda's macOS items must be made on the main thread, which a
//! cargo test thread is not. An integration test (not a lib unit test) so
//! build.rs can give its executable the Common Controls v6 manifest dependency
//! muda's Windows code imports (`rustc-link-arg-tests`). The window itself is the
//! mock runtime's, so no HWND menu bar is drawn: a real window is still a
//! manual check.

#![cfg(target_os = "windows")]

use smind_desktop_lib::menu::{self, MenuStateItem};
use tauri::menu::{Menu, MenuItemKind};
use tauri::test::{mock_builder, mock_context, noop_assets, MockRuntime};
use tauri::{App, AppHandle};

fn app() -> App<MockRuntime> {
    mock_builder()
        .build(mock_context(noop_assets()))
        .expect("build mock app")
}

/// The enabled flag of the item with this id, wherever it sits in the tree.
fn enabled(menu: &Menu<MockRuntime>, id: &str) -> Option<bool> {
    fn walk(items: Vec<MenuItemKind<MockRuntime>>, id: &str) -> Option<bool> {
        for item in items {
            match item {
                MenuItemKind::MenuItem(m) if m.id().0 == id => {
                    return Some(m.is_enabled().expect("is_enabled"));
                }
                MenuItemKind::Submenu(s) => {
                    if let Some(found) = walk(s.items().expect("submenu items"), id) {
                        return Some(found);
                    }
                }
                _ => {}
            }
        }
        None
    }
    walk(menu.items().expect("menu items"), id)
}

fn snapshot(json: &str) -> Vec<MenuStateItem> {
    serde_json::from_str(json).expect("snapshot parses")
}

fn set(app: &AppHandle<MockRuntime>, focused: bool, json: &str) -> Result<(), String> {
    menu::set_state(app, focused, &snapshot(json))
}

const STATEFUL: [&str; 3] = ["file-new-tab", "file-close-tab", "view-find"];

#[test]
fn app_menu_state_flips_the_native_windows_items() {
    let app = app();
    let handle = app.handle().clone();
    let built = menu::build(&handle).expect("build the app menu");
    for id in STATEFUL {
        assert_eq!(enabled(&built, id), Some(true), "{id} starts enabled");
    }

    set(
        &handle,
        true,
        r#"[{"id":"file-new-tab","enabled":true},{"id":"file-close-tab","enabled":false},{"id":"view-find","enabled":false}]"#,
    )
    .expect("apply");
    assert_eq!(enabled(&built, "file-new-tab"), Some(true));
    assert_eq!(enabled(&built, "file-close-tab"), Some(false));
    assert_eq!(enabled(&built, "view-find"), Some(false));

    // A tab opens: the same items come back.
    set(
        &handle,
        true,
        r#"[{"id":"file-close-tab","enabled":true},{"id":"view-find","enabled":true}]"#,
    )
    .expect("apply");
    for id in STATEFUL {
        assert_eq!(enabled(&built, id), Some(true), "{id} enabled again");
    }
}

#[test]
fn app_menu_state_leaves_native_items_and_unknown_ids_alone() {
    let app = app();
    let handle = app.handle().clone();
    let built = menu::build(&handle).expect("build the app menu");

    // Quit is a native item: a snapshot cannot disable it. An unknown id is
    // dropped, not an error.
    set(
        &handle,
        true,
        r#"[{"id":"file-quit","enabled":false},{"id":"no-such-item","enabled":false}]"#,
    )
    .expect("unknown and native ids are ignored");
    assert_eq!(enabled(&built, "file-quit"), Some(true));
    for id in STATEFUL {
        assert_eq!(enabled(&built, id), Some(true));
    }

    // A background window's snapshot changes nothing.
    set(&handle, false, r#"[{"id":"view-find","enabled":false}]"#).expect("unfocused");
    assert_eq!(enabled(&built, "view-find"), Some(true));

    // A malformed payload is refused before anything is applied.
    let dup = r#"[{"id":"view-find","enabled":false},{"id":"view-find","enabled":false}]"#;
    assert!(set(&handle, true, dup).is_err());
    assert_eq!(enabled(&built, "view-find"), Some(true));
    assert!(serde_json::from_str::<Vec<MenuStateItem>>(
        r#"[{"id":"view-find","enabled":false,"action":"pane.find"}]"#
    )
    .is_err());
}

#[test]
fn app_menu_state_before_the_menu_is_built() {
    let app = app();
    let handle = app.handle().clone();
    set(&handle, true, "[]").expect("an empty snapshot is fine before build");
    assert!(set(&handle, true, r#"[{"id":"view-find","enabled":false}]"#).is_err());
}
