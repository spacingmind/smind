//! quick-wins AC2: the native app menu (File/Edit/View/Window/Help).
//!
//! Custom `MenuItem`s (not `PredefinedMenuItem`) drive Quit, Minimize and
//! Fullscreen: `tauri::menu::PredefinedMenuItem`'s own docs list
//! `quit`/`close_window`/`minimize`/`fullscreen` as "Linux: Unsupported", so a
//! custom item calling the window/app API directly behaves the same on
//! every platform this ships for. Edit's Cut/Copy/Paste/Select All have
//! no such caveat, so those stay predefined (needed for macOS clipboard
//! shortcuts to work at all).
//!
//! Accelerators are plain OS conventions (Ctrl+R, Ctrl+Q, Ctrl+Plus/Minus/
//! 0, F11, F12) chosen to not collide with any combo in
//! `web/packages/ui/src/keyboard/shortcuts.ts`'s `SHORTCUT_BINDINGS`
//! table (all `Mod+letter`/`Mod+[`/`Mod+]`/`Escape`/`Shift+?`) -- except
//! the D3 items, which intentionally *share* the binding table's combos
//! (Ctrl/Cmd+T, +W, +K, +F, +,, +B): choosing one emits a `menu-action`
//! event and the renderer's dedupe keeps the keystroke from firing twice.
//!
//! Accelerator table (`accelerator`, pinned by
//! `menu_accelerators_follow_the_platform_table`): macOS carries every
//! item's accelerator. On Windows/Linux only the items that are honoured
//! there keep one -- Reload, Zoom In/Out/Reset, Toggle Fullscreen, Quit
//! (the renderer owns Ctrl+Q there, see `keyboard/shortcuts.ts`'s
//! `app-quit`) and the debug-only DevTools F12. Minimize's Cmd+M is a
//! macOS convention, so it has none elsewhere. The window is undecorated
//! on Windows/Linux, so the menu bar itself is not drawn; the same
//! actions live in the header's app menu (`app-menu.tsx`), which reaches
//! the native-only ones through `app_menu_action`.
//!
//! The D3 items carry their accelerator on macOS only. On Windows and
//! Linux, CmdOrCtrl resolves to Ctrl, and Ctrl+W/K/B/F/T are readline
//! keys inside the terminal pane (delete-word, kill-line, back/forward-
//! char, transpose) -- a native accelerator would steal them from the
//! shell before the binding table's terminal-scope rules can protect
//! them. The items still exist there, acceleratorless, and emit
//! `menu-action` when clicked.

use std::collections::HashSet;
use std::sync::Mutex;

use serde::Deserialize;
use tauri::menu::{Menu, MenuItem, PredefinedMenuItem, Submenu, SubmenuBuilder};
use tauri::{AppHandle, Emitter, Manager, Runtime, Wry};

use smind_daemon_client::zoom;

use crate::{zoom_store, MAIN_WINDOW};

const GITHUB_URL: &str = "https://github.com/spacingmind/smind";

const ID_RELOAD: &str = "file-reload";
const ID_QUIT: &str = "file-quit";
const ID_ZOOM_IN: &str = "view-zoom-in";
const ID_ZOOM_OUT: &str = "view-zoom-out";
const ID_ZOOM_RESET: &str = "view-zoom-reset";
const ID_FULLSCREEN: &str = "view-fullscreen";
const ID_DEVTOOLS: &str = "view-devtools";
const ID_MINIMIZE: &str = "window-minimize";
const ID_HIDE: &str = "window-hide";
const ID_ABOUT: &str = "help-about";
const ID_LOG_FOLDER: &str = "help-log-folder";
const ID_GITHUB: &str = "help-github";
// D3: renderer actions. The event payload is the action id from
// `web/packages/ui/src/keyboard/actions.ts`, dispatched there through the
// same registry a keystroke uses.
const ID_NEW_TAB: &str = "file-new-tab";
const ID_CLOSE_TAB: &str = "file-close-tab";
// #1551: macOS Close Window item that takes Cmd+W whenever Close Tab is
// disabled (no tab open), hiding the main window or closing a task window.
const ID_CLOSE_WINDOW: &str = "file-close-window";
const ID_PALETTE: &str = "view-palette";
const ID_FIND: &str = "view-find";
const ID_SETTINGS: &str = "file-settings";
const ID_TOGGLE_SIDEBAR: &str = "view-toggle-sidebar";
const ID_APP_ABOUT: &str = "app-about";
const ID_APP_SETTINGS: &str = "app-settings";
const ID_APP_QUIT: &str = "app-quit";
// desktop-auto-update U3: Check for Updates… (app menu on macOS, Help on
// Windows, absent on Linux).
const ID_APP_CHECK_UPDATES: &str = "app-check-updates";
const ID_HELP_CHECK_UPDATES: &str = "help-check-updates";
// ADR-0031 D7: Help > Run Setup Again… reopens first-run (every platform).
const ID_RUN_SETUP: &str = "help-run-setup";

/// The event the bundled UI listens to (`platform.ts` `onRunSetupRequested`).
const RUN_SETUP_EVENT: &str = "run-setup-requested";

/// Items whose enabled flag follows the webview (#1059). Everything else stays
/// as built: a snapshot cannot disable Quit, Hide, or any other native item.
const STATEFUL_IDS: &[&str] = &[ID_NEW_TAB, ID_CLOSE_TAB, ID_FIND];

/// A snapshot larger than this is refused. The web sends the three stateful ids.
const MAX_STATE_ITEMS: usize = 16;

/// One enable/disable entry. Ids and booleans only: `deny_unknown_fields`
/// rejects an action, a command, a label or anything else.
#[derive(Debug, Deserialize, PartialEq, Eq)]
#[serde(deny_unknown_fields)]
pub struct MenuStateItem {
    id: String,
    enabled: bool,
}

/// What the apply path needs from a menu item: tauri's `MenuItem` in the app,
/// a recording fake in the tests (so the path `app_menu_set_state` runs is
/// exercised without a window).
trait MenuToggle {
    fn set_item_enabled(&self, enabled: bool) -> Result<(), String>;
    fn set_item_accelerator(&self, _accel: Option<&str>) -> Result<(), String> {
        Ok(())
    }
}

impl<R: Runtime> MenuToggle for MenuItem<R> {
    fn set_item_enabled(&self, enabled: bool) -> Result<(), String> {
        self.set_enabled(enabled).map_err(|e| e.to_string())
    }

    fn set_item_accelerator(&self, accel: Option<&str>) -> Result<(), String> {
        self.set_accelerator(accel).map_err(|e| e.to_string())
    }
}

/// The three stateful items, kept so `app_menu_set_state` can call `set_enabled`
/// on the items the menu already shows. `MenuItem` is a handle: the copy the
/// submenu holds is the same native item. On macOS, `close_window` receives
/// `CmdOrCtrl+W` whenever `file-close-tab` is disabled (#1551).
struct AppMenuItems<T = MenuItem<Wry>> {
    items: Mutex<Vec<(String, T)>>,
    close_window: Option<T>,
}

impl<T: MenuToggle> AppMenuItems<T> {
    fn new(items: Vec<(String, T)>) -> Self {
        Self {
            items: Mutex::new(items),
            close_window: None,
        }
    }

    fn with_close_window(mut self, item: T) -> Self {
        self.close_window = Some(item);
        self
    }

    fn set(&self, id: &str, enabled: bool) -> Result<(), String> {
        let guard = self
            .items
            .lock()
            .map_err(|_| "app menu state lock poisoned".to_string())?;
        if let Some((_, item)) = guard.iter().find(|(key, _)| key == id) {
            item.set_item_enabled(enabled)?;
            if id == ID_CLOSE_TAB {
                if let Some(close_window) = &self.close_window {
                    if enabled {
                        close_window.set_item_accelerator(Some("CmdOrCtrl+Shift+W"))?;
                        item.set_item_accelerator(Some("CmdOrCtrl+W"))?;
                    } else {
                        item.set_item_accelerator(None)?;
                        close_window.set_item_accelerator(Some("CmdOrCtrl+W"))?;
                    }
                }
            }
        }
        Ok(())
    }
}

/// desktop-auto-update U3: where the Check for Updates… item lives.
#[derive(Debug, PartialEq, Eq, Clone, Copy)]
pub enum UpdateMenuLocation {
    AppMenu,
    HelpMenu,
    None,
}

pub fn update_menu_location(os: &str) -> UpdateMenuLocation {
    match os {
        "macos" => UpdateMenuLocation::AppMenu,
        "windows" => UpdateMenuLocation::HelpMenu,
        _ => UpdateMenuLocation::None,
    }
}

/// Every item that can carry an accelerator, with its macOS combo and
/// whether the combo is also honoured on Windows/Linux.
const ACCELERATORS: &[(&str, &str, bool)] = &[
    (ID_APP_SETTINGS, "CmdOrCtrl+,", false),
    (ID_APP_QUIT, "CmdOrCtrl+Q", false),
    (ID_NEW_TAB, "CmdOrCtrl+T", false),
    (ID_CLOSE_TAB, "CmdOrCtrl+W", false),
    (ID_CLOSE_WINDOW, "CmdOrCtrl+Shift+W", false),
    (ID_SETTINGS, "CmdOrCtrl+,", false),
    (ID_RELOAD, "CmdOrCtrl+R", true),
    (ID_QUIT, "CmdOrCtrl+Q", true),
    (ID_PALETTE, "CmdOrCtrl+K", false),
    (ID_FIND, "CmdOrCtrl+F", false),
    (ID_TOGGLE_SIDEBAR, "CmdOrCtrl+B", false),
    (ID_ZOOM_IN, "CmdOrCtrl+Plus", true),
    (ID_ZOOM_OUT, "CmdOrCtrl+-", true),
    (ID_ZOOM_RESET, "CmdOrCtrl+0", true),
    (ID_FULLSCREEN, "F11", true),
    (ID_DEVTOOLS, "F12", true),
    (ID_MINIMIZE, "CmdOrCtrl+M", false),
];

/// The accelerator `item` shows on `os` (`std::env::consts::OS` spelling).
fn accelerator(item: &str, os: &str) -> Option<&'static str> {
    ACCELERATORS
        .iter()
        .find(|(id, _, _)| *id == item)
        .and_then(|(_, combo, everywhere)| (os == "macos" || *everywhere).then_some(*combo))
}

fn accel(item: &str) -> Option<&'static str> {
    accelerator(item, std::env::consts::OS)
}

/// Builds the app menu and keeps the stateful items' handles in managed state.
/// Generic over the runtime so the Windows integration test
/// (`tests/app_menu_state.rs`) builds the real tree with the mock runtime.
pub fn build<R: Runtime>(app: &AppHandle<R>) -> tauri::Result<Menu<R>> {
    // Created up front so the state command holds the same handles the menu shows.
    let new_tab = MenuItem::with_id(app, ID_NEW_TAB, "New Tab", true, accel(ID_NEW_TAB))?;
    let close_tab = MenuItem::with_id(app, ID_CLOSE_TAB, "Close Tab", true, accel(ID_CLOSE_TAB))?;
    let find = MenuItem::with_id(app, ID_FIND, "Find", true, accel(ID_FIND))?;
    // macOS convention (D3.4): the first menu is the app-name menu with
    // About, Settings…, Hide, Hide Others and Quit. PredefinedMenuItem's
    // Linux-unsupported list doesn't cover hide/hide_others, and this
    // submenu is macOS-only anyway. About and Quit stay custom items
    // (they reuse the Help/File handlers); Quit is a fresh id because
    // menu item ids must be unique.
    let mut app_menu: Option<Submenu<R>> = None;
    if cfg!(target_os = "macos") {
        let app_submenu = SubmenuBuilder::new(app, "sMind")
            .item(&MenuItem::with_id(
                app,
                ID_APP_ABOUT,
                "About sMind",
                true,
                None::<&str>,
            )?)
            .separator()
            .item(&MenuItem::with_id(
                app,
                ID_APP_CHECK_UPDATES,
                "Check for Updates…",
                true,
                None::<&str>,
            )?)
            .separator()
            .item(&MenuItem::with_id(
                app,
                ID_APP_SETTINGS,
                "Settings…",
                true,
                accel(ID_APP_SETTINGS),
            )?)
            .separator()
            .item(&PredefinedMenuItem::hide(app, Some("Hide sMind"))?)
            .item(&PredefinedMenuItem::hide_others(app, Some("Hide Others"))?)
            .separator()
            .item(&MenuItem::with_id(
                app,
                ID_APP_QUIT,
                "Quit sMind",
                true,
                accel(ID_APP_QUIT),
            )?)
            .build()?;
        app_menu = Some(app_submenu);
    }

    let mut file_builder = SubmenuBuilder::new(app, "File")
        .item(&new_tab)
        .item(&close_tab);
    let mut close_window: Option<MenuItem<R>> = None;
    if cfg!(target_os = "macos") {
        let item = MenuItem::with_id(
            app,
            ID_CLOSE_WINDOW,
            "Close Window",
            true,
            accel(ID_CLOSE_WINDOW),
        )?;
        file_builder = file_builder.item(&item);
        close_window = Some(item);
    } else {
        // Settings… lives in the app menu on macOS; the File menu hosts it
        // where there isn't one.
        file_builder = file_builder.separator().item(&MenuItem::with_id(
            app,
            ID_SETTINGS,
            "Settings…",
            true,
            accel(ID_SETTINGS),
        )?);
    }
    let file = file_builder
        .separator()
        .item(&MenuItem::with_id(
            app,
            ID_RELOAD,
            "Reload",
            true,
            accel(ID_RELOAD),
        )?)
        .separator()
        .item(&MenuItem::with_id(
            app,
            ID_QUIT,
            "Quit",
            true,
            accel(ID_QUIT),
        )?)
        .build()?;

    let edit = SubmenuBuilder::new(app, "Edit")
        .undo()
        .redo()
        .separator()
        .cut()
        .copy()
        .paste()
        .select_all()
        .build()?;

    let mut view_builder = SubmenuBuilder::new(app, "View")
        .item(&MenuItem::with_id(
            app,
            ID_PALETTE,
            "Command Palette",
            true,
            accel(ID_PALETTE),
        )?)
        .item(&find)
        .item(&MenuItem::with_id(
            app,
            ID_TOGGLE_SIDEBAR,
            "Toggle Sidebar",
            true,
            accel(ID_TOGGLE_SIDEBAR),
        )?)
        .separator()
        .item(&MenuItem::with_id(
            app,
            ID_ZOOM_IN,
            "Zoom In",
            true,
            accel(ID_ZOOM_IN),
        )?)
        .item(&MenuItem::with_id(
            app,
            ID_ZOOM_OUT,
            "Zoom Out",
            true,
            accel(ID_ZOOM_OUT),
        )?)
        .item(&MenuItem::with_id(
            app,
            ID_ZOOM_RESET,
            "Reset Zoom",
            true,
            accel(ID_ZOOM_RESET),
        )?)
        .separator()
        .item(&MenuItem::with_id(
            app,
            ID_FULLSCREEN,
            "Toggle Fullscreen",
            true,
            accel(ID_FULLSCREEN),
        )?);
    if cfg!(debug_assertions) {
        view_builder = view_builder.separator().item(&MenuItem::with_id(
            app,
            ID_DEVTOOLS,
            "Toggle DevTools",
            true,
            accel(ID_DEVTOOLS),
        )?);
    }
    let view = view_builder.build()?;

    let window = SubmenuBuilder::new(app, "Window")
        .item(&MenuItem::with_id(
            app,
            ID_MINIMIZE,
            "Minimize",
            true,
            accel(ID_MINIMIZE),
        )?)
        // No tray on macOS (desktop-macos-app M3): the window just hides
        // and the Dock icon brings it back.
        .item(&MenuItem::with_id(
            app,
            ID_HIDE,
            if cfg!(target_os = "macos") {
                "Hide"
            } else {
                "Hide to Tray"
            },
            true,
            None::<&str>,
        )?)
        .build()?;

    let mut help_builder = SubmenuBuilder::new(app, "Help").item(&MenuItem::with_id(
        app,
        ID_ABOUT,
        "About sMind",
        true,
        None::<&str>,
    )?);
    if update_menu_location(std::env::consts::OS) == UpdateMenuLocation::HelpMenu {
        help_builder = help_builder.item(&MenuItem::with_id(
            app,
            ID_HELP_CHECK_UPDATES,
            "Check for Updates…",
            true,
            None::<&str>,
        )?);
    }
    let help = help_builder
        .item(&MenuItem::with_id(
            app,
            ID_RUN_SETUP,
            "Run Setup Again…",
            true,
            None::<&str>,
        )?)
        .item(&MenuItem::with_id(
            app,
            ID_LOG_FOLDER,
            "Open Log Folder",
            true,
            None::<&str>,
        )?)
        .item(&MenuItem::with_id(
            app,
            ID_GITHUB,
            "sMind on GitHub",
            true,
            None::<&str>,
        )?)
        .build()?;

    let menu = Menu::new(app)?;
    if let Some(app_menu) = &app_menu {
        menu.append(app_menu)?;
    }
    for submenu in [&file, &edit, &view, &window, &help] {
        menu.append(submenu)?;
    }
    let mut managed = AppMenuItems::new(vec![
        (ID_NEW_TAB.to_string(), new_tab),
        (ID_CLOSE_TAB.to_string(), close_tab),
        (ID_FIND.to_string(), find),
    ]);
    if let Some(cw) = close_window {
        managed = managed.with_close_window(cw);
    }
    app.manage(managed);
    Ok(menu)
}

/// handle_event dispatches one menu item click by id. Called from
/// `App::on_menu_event`.
pub fn handle_event(app: &AppHandle, id: &str) {
    // DT2 (a): a native context-menu selection is forwarded to the renderer, never run here.
    if crate::context_menu::handle_event(app, id) {
        return;
    }
    // Renderer actions (D3.3): one event whose payload is the action id,
    // dispatched by the UI through the same registry a keystroke uses.
    if let Some(action) = menu_action_for(id) {
        // Only the focused window (else main) runs a menu action: with task windows open, a broadcast would run
        // "new task" or "settings" in every window at once.
        let target = crate::window_chrome::focused_or_main(app)
            .map(|w| w.label().to_string())
            .unwrap_or_else(|| MAIN_WINDOW.to_string());
        let _ = app.emit_to(target.as_str(), "menu-action", action);
        return;
    }

    // desktop-auto-update U3: the check request also works while the
    // main window is hidden (macOS hidden-window state), so it must run
    // before the get_webview_window early return.
    if matches!(id, ID_APP_CHECK_UPDATES | ID_HELP_CHECK_UPDATES) {
        crate::show_main(app);
        let _ = app.emit_to(MAIN_WINDOW, "app-update-check-requested", ());
        return;
    }

    // ADR-0031 D7: reopen first-run; the UI keeps saved connections as they are.
    if id == ID_RUN_SETUP {
        crate::show_main(app);
        let _ = app.emit_to(MAIN_WINDOW, RUN_SETUP_EVENT, ());
        return;
    }

    handle_native(app, id);
}

/// The native-only items (everything `menu_action_for` does not claim).
fn handle_native(app: &AppHandle, id: &str) {
    let Some(main) = app.get_webview_window(MAIN_WINDOW) else {
        return;
    };
    // Reload, Fullscreen, Minimize and Inspect act on the focused window (a task window has its own); Hide stays on
    // `main` (tray identity). Zoom is app-wide and applies to every open window.
    let win = crate::window_chrome::focused_or_main(app).unwrap_or_else(|| main.clone());
    match id {
        ID_RELOAD => {
            let _ = win.eval("window.location.reload()");
        }
        ID_QUIT => app.exit(0),
        ID_ZOOM_IN => apply_zoom(app, zoom::step_in),
        ID_ZOOM_OUT => apply_zoom(app, zoom::step_out),
        ID_ZOOM_RESET => apply_zoom(app, |_| zoom::DEFAULT),
        ID_FULLSCREEN => {
            let is_fullscreen = win.is_fullscreen().unwrap_or(false);
            let _ = win.set_fullscreen(!is_fullscreen);
        }
        // The webview devtools API only exists in debug builds: the tauri
        // `devtools` feature is deliberately not enabled (W4), so a release
        // webview has no Inspect entries either.
        #[cfg(debug_assertions)]
        ID_DEVTOOLS => {
            if win.is_devtools_open() {
                win.close_devtools();
            } else {
                win.open_devtools();
            }
        }
        ID_MINIMIZE => {
            let _ = win.minimize();
        }
        ID_HIDE => {
            let _ = main.hide();
        }
        ID_CLOSE_WINDOW => {
            if win.label() == MAIN_WINDOW {
                let _ = main.hide();
            } else {
                let _ = win.close();
            }
        }
        ID_APP_ABOUT => show_about(app),
        ID_APP_QUIT => app.exit(0),
        ID_ABOUT => show_about(app),
        ID_LOG_FOLDER => open_log_folder(app),
        ID_GITHUB => {
            use tauri_plugin_opener::OpenerExt;
            let _ = app.opener().open_url(GITHUB_URL, None::<&str>);
        }
        _ => {}
    }
}

/// The ids `app_menu_action` accepts, and the menu item each stands for.
/// Renderer actions are not here: the header app menu dispatches those
/// through the keyboard registry, never over IPC.
const NATIVE_MENU_ACTIONS: &[(&str, &str)] = &[
    ("reload", ID_RELOAD),
    ("zoom-in", ID_ZOOM_IN),
    ("zoom-out", ID_ZOOM_OUT),
    ("zoom-reset", ID_ZOOM_RESET),
    ("fullscreen", ID_FULLSCREEN),
    ("minimize", ID_MINIMIZE),
    ("hide", ID_HIDE),
    ("about", ID_ABOUT),
    ("log-folder", ID_LOG_FOLDER),
    ("github", ID_GITHUB),
    // desktop-auto-update U3: Windows' Check for Updates… (Help menu there),
    // reached from the header app menu; `app_menu_action` routes it through
    // `handle_event`, whose update branch shows the window and emits
    // `app-update-check-requested`.
    ("check-updates", ID_HELP_CHECK_UPDATES),
    ("quit", ID_QUIT),
];

fn native_item_for(action: &str) -> Option<&'static str> {
    NATIVE_MENU_ACTIONS
        .iter()
        .find(|(name, _)| *name == action)
        .map(|(_, item)| *item)
}

/// The header app menu's (Windows/Linux) native items: runs the same logic
/// as clicking the menu item. One command with an allowlist rather than one
/// command per item; an unknown id is rejected.
#[tauri::command]
pub fn app_menu_action(app: AppHandle, id: String) -> Result<(), String> {
    let item = native_item_for(&id).ok_or_else(|| format!("app_menu_action: unknown id {id:?}"))?;
    handle_event(&app, item);
    Ok(())
}

fn valid_state_id(id: &str) -> bool {
    !id.is_empty()
        && id.len() <= 64
        && id
            .chars()
            .all(|c| c.is_ascii_alphanumeric() || matches!(c, '.' | '_' | ':' | '-'))
}

fn is_stateful(id: &str) -> bool {
    STATEFUL_IDS.contains(&id)
}

/// Structural check. An unknown but well-formed id is not an error: `decide_apply` drops it.
fn validate_menu_state(items: &[MenuStateItem]) -> Result<(), String> {
    if items.len() > MAX_STATE_ITEMS {
        return Err(format!(
            "app menu state has more than {MAX_STATE_ITEMS} entries"
        ));
    }
    let mut seen = HashSet::new();
    for item in items {
        if !valid_state_id(&item.id) {
            return Err(format!("app menu state id {:?} is not allowed", item.id));
        }
        if !seen.insert(item.id.clone()) {
            return Err(format!("app menu state id {:?} is duplicated", item.id));
        }
    }
    Ok(())
}

/// The ids to apply. A window that is not focused applies nothing: the menu is
/// app-wide, so a background task window must not overwrite it. Unknown ids,
/// including native items such as `file-quit`, are dropped. Validation still
/// runs first, so a malformed payload is an error even from an unfocused window.
fn decide_apply(
    caller_focused: bool,
    items: &[MenuStateItem],
) -> Result<Vec<(String, bool)>, String> {
    validate_menu_state(items)?;
    if !caller_focused {
        return Ok(Vec::new());
    }
    Ok(items
        .iter()
        .filter(|item| is_stateful(&item.id))
        .map(|item| (item.id.clone(), item.enabled))
        .collect())
}

/// `#1059`: the webview reports which stateful menu items can run. The payload
/// is ids and booleans only. This does not run an action.
#[tauri::command]
pub fn app_menu_set_state(
    window: tauri::Window,
    app: AppHandle,
    items: Vec<MenuStateItem>,
) -> Result<(), String> {
    let focused = window.is_focused().unwrap_or(false);
    set_state(&app, focused, &items)
}

/// What `app_menu_set_state` does once it knows whether the calling window is
/// focused: apply the snapshot to the items `build` registered on this app.
pub fn set_state<R: Runtime>(
    app: &AppHandle<R>,
    caller_focused: bool,
    items: &[MenuStateItem],
) -> Result<(), String> {
    let state = app.try_state::<AppMenuItems<MenuItem<R>>>();
    apply_menu_state(state.as_deref(), caller_focused, items)
}

/// The body of `app_menu_set_state`: validate, drop what is not stateful, then
/// set each remaining item. Not cfg-gated: macOS, Windows and Linux run the
/// same path. `store` is `None` until `build` has run; a snapshot with nothing
/// to apply is fine then, anything else is an error.
fn apply_menu_state<T: MenuToggle>(
    store: Option<&AppMenuItems<T>>,
    caller_focused: bool,
    items: &[MenuStateItem],
) -> Result<(), String> {
    let apply = decide_apply(caller_focused, items)?;
    if apply.is_empty() {
        return Ok(());
    }
    let store = store.ok_or_else(|| "app menu is not built".to_string())?;
    for (id, enabled) in &apply {
        store.set(id, *enabled)?;
    }
    Ok(())
}

/// The action id a menu item id maps to, for items the renderer performs.
/// The strings must match `web/packages/ui/src/keyboard/actions.ts`'s
/// `ActionId` union exactly; the test below pins them.
fn menu_action_for(id: &str) -> Option<&'static str> {
    match id {
        ID_NEW_TAB => Some("tab.new"),
        ID_CLOSE_TAB => Some("tab.close"),
        ID_PALETTE => Some("palette.open"),
        ID_FIND => Some("pane.find"),
        ID_SETTINGS | ID_APP_SETTINGS => Some("settings.open"),
        ID_TOGGLE_SIDEBAR => Some("sidebar.toggle"),
        _ => None,
    }
}

/// Steps the app-wide zoom level and applies it to every open window.
fn apply_zoom(app: &AppHandle, step: impl FnOnce(f64) -> f64) {
    let current = zoom_store::load(app);
    let next = step(current);
    for win in app.webview_windows().values() {
        let _ = win.set_zoom(next);
    }
    zoom_store::save(app, next);
}

fn show_about(app: &AppHandle) {
    use tauri_plugin_dialog::DialogExt;
    let version = app.package_info().version.to_string();
    app.dialog()
        .message(format!("sMind desktop\nVersion {version}"))
        .title("About sMind")
        .blocking_show();
}

fn open_log_folder(app: &AppHandle) {
    use tauri_plugin_opener::OpenerExt;
    if let Ok(dir) = app.path().app_log_dir() {
        let _ = std::fs::create_dir_all(&dir);
        let _ = app.opener().open_path(dir.to_string_lossy(), None::<&str>);
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::atomic::{AtomicBool, Ordering};
    use std::sync::Arc;

    #[test]
    fn tauri_dependency_does_not_enable_devtools() {
        let manifest = include_str!("../Cargo.toml");
        let line = manifest
            .lines()
            .find(|l| l.trim_start().starts_with("tauri = "))
            .expect("Cargo.toml has a `tauri = ` dependency line");
        assert!(
            !line.contains("devtools"),
            "the tauri `devtools` feature would put Inspect in the release webview: {line}"
        );
    }

    #[test]
    fn menu_actions_match_web_action_ids() {
        assert_eq!(menu_action_for(ID_NEW_TAB), Some("tab.new"));
        assert_eq!(menu_action_for(ID_CLOSE_TAB), Some("tab.close"));
        assert_eq!(menu_action_for(ID_PALETTE), Some("palette.open"));
        assert_eq!(menu_action_for(ID_FIND), Some("pane.find"));
        assert_eq!(menu_action_for(ID_SETTINGS), Some("settings.open"));
        assert_eq!(menu_action_for(ID_APP_SETTINGS), Some("settings.open"));
        assert_eq!(menu_action_for(ID_TOGGLE_SIDEBAR), Some("sidebar.toggle"));
        // Native-only items keep their Rust behaviour, not a renderer action.
        assert_eq!(menu_action_for(ID_APP_ABOUT), None);
        assert_eq!(menu_action_for(ID_APP_QUIT), None);
        assert_eq!(menu_action_for(ID_QUIT), None);
        assert_eq!(menu_action_for(ID_RELOAD), None);
    }

    #[test]
    fn run_setup_again_is_a_distinct_native_item_and_event() {
        assert_eq!(ID_RUN_SETUP, "help-run-setup");
        // Not a renderer action and not on the header-menu allowlist: the
        // native Help item emits the event itself.
        assert_eq!(menu_action_for(ID_RUN_SETUP), None);
        assert_eq!(native_item_for("run-setup"), None);
        assert_eq!(RUN_SETUP_EVENT, "run-setup-requested");
        let ids = [
            ID_ABOUT,
            ID_LOG_FOLDER,
            ID_GITHUB,
            ID_HELP_CHECK_UPDATES,
            ID_APP_CHECK_UPDATES,
        ];
        assert!(!ids.contains(&ID_RUN_SETUP));
    }

    #[test]
    fn update_menu_location() {
        assert_eq!(
            super::update_menu_location("macos"),
            super::UpdateMenuLocation::AppMenu
        );
        assert_eq!(
            super::update_menu_location("windows"),
            super::UpdateMenuLocation::HelpMenu
        );
        assert_eq!(
            super::update_menu_location("linux"),
            super::UpdateMenuLocation::None
        );
    }

    #[test]
    fn menu_accelerators_follow_the_platform_table() {
        // macOS: every item that can carry one does.
        for (id, combo, _) in ACCELERATORS {
            assert_eq!(accelerator(id, "macos"), Some(*combo), "{id} on macos");
        }
        // Windows/Linux: renderer-action items (D3 rule) and the macOS-only
        // conventions carry none...
        for os in ["windows", "linux"] {
            for id in [
                ID_NEW_TAB,
                ID_CLOSE_TAB,
                ID_PALETTE,
                ID_FIND,
                ID_SETTINGS,
                ID_TOGGLE_SIDEBAR,
                ID_MINIMIZE,
                ID_APP_QUIT,
                ID_APP_SETTINGS,
            ] {
                assert_eq!(accelerator(id, os), None, "{id} on {os}");
            }
            // ...and only the honoured-everywhere set keeps one.
            let mut kept: Vec<&str> = ACCELERATORS
                .iter()
                .filter(|(id, _, _)| accelerator(id, os).is_some())
                .map(|(id, _, _)| *id)
                .collect();
            kept.sort_unstable();
            let mut want = vec![
                ID_RELOAD,
                ID_QUIT,
                ID_ZOOM_IN,
                ID_ZOOM_OUT,
                ID_ZOOM_RESET,
                ID_FULLSCREEN,
                ID_DEVTOOLS,
            ];
            want.sort_unstable();
            assert_eq!(kept, want, "{os}");
        }
        // No renderer action is ever honoured natively off macOS.
        for (id, _, everywhere) in ACCELERATORS {
            if menu_action_for(id).is_some() {
                assert!(!everywhere, "{id}");
            }
        }
    }

    #[test]
    fn app_menu_action_allowlist_is_native_only_and_rejects_unknown_ids() {
        for (name, item) in NATIVE_MENU_ACTIONS {
            assert_eq!(native_item_for(name), Some(*item));
            assert_eq!(
                menu_action_for(item),
                None,
                "{name} must not be a renderer action"
            );
        }
        assert_eq!(native_item_for("tab.new"), None);
        assert_eq!(native_item_for("file-reload"), None);
        assert_eq!(native_item_for(""), None);
        assert_eq!(native_item_for("devtools"), None);
    }

    fn parse_state(json: &str) -> Result<Vec<MenuStateItem>, String> {
        serde_json::from_str(json).map_err(|e| e.to_string())
    }

    fn check_state(json: &str) -> Result<(), String> {
        validate_menu_state(&parse_state(json)?)
    }

    #[test]
    fn app_menu_state_validate_table() {
        let cases = [
            (r#"[]"#, true),
            (r#"[{"id":"file-close-tab","enabled":false}]"#, true),
            (
                r#"[{"id":"file-new-tab","enabled":true},{"id":"file-close-tab","enabled":false},{"id":"view-find","enabled":true}]"#,
                true,
            ),
            // Well-formed but not stateful: validation accepts it; apply drops it.
            (r#"[{"id":"file-quit","enabled":false}]"#, true),
            (
                r#"[{"id":"file-close-tab","enabled":false,"action":"quit"}]"#,
                false,
            ),
            (r#"[{"id":"file-close-tab","enabled":"no"}]"#, false),
            (r#"[{"id":"file-close-tab","enabled":0}]"#, false),
            (r#"[{"id":"","enabled":true}]"#, false),
            (r#"[{"id":"has space","enabled":true}]"#, false),
            (r#"[{"id":"../quit","enabled":true}]"#, false),
            (r#"[{"id":"quit;rm","enabled":true}]"#, false),
            (
                r#"[{"id":"file-close-tab","enabled":true},{"id":"file-close-tab","enabled":false}]"#,
                false,
            ),
            (r#"[{"label":"Close Tab","enabled":true}]"#, false),
        ];
        for (json, ok) in cases {
            assert_eq!(check_state(json).is_ok(), ok, "{json}");
        }
        let mut huge = String::from("[");
        for i in 0..=MAX_STATE_ITEMS {
            if i > 0 {
                huge.push(',');
            }
            huge.push_str(&format!(r#"{{"id":"item-{i}","enabled":true}}"#));
        }
        huge.push(']');
        assert!(
            check_state(&huge).is_err(),
            "more than {MAX_STATE_ITEMS} entries"
        );
    }

    #[test]
    fn app_menu_state_unknown_id_ignored() {
        assert_eq!(STATEFUL_IDS, [ID_NEW_TAB, ID_CLOSE_TAB, ID_FIND]);
        let items = parse_state(
            r#"[{"id":"file-quit","enabled":false},{"id":"not-a-menu-item","enabled":true},{"id":"file-close-tab","enabled":false},{"id":"view-find","enabled":true}]"#,
        )
        .unwrap();
        let got = decide_apply(true, &items).unwrap();
        assert_eq!(
            got,
            vec![
                (ID_CLOSE_TAB.to_string(), false),
                (ID_FIND.to_string(), true),
            ]
        );
        // A native item id is not applied even on its own.
        let quit = parse_state(r#"[{"id":"file-quit","enabled":false}]"#).unwrap();
        assert!(decide_apply(true, &quit).unwrap().is_empty());
    }

    /// Stands in for a native `MenuItem`: keeps its enabled flag and logs every
    /// `set_enabled` call, so a test can see which items the apply path touched.
    struct FakeItem {
        id: &'static str,
        enabled: AtomicBool,
        accel: Mutex<Option<String>>,
        log: Log,
    }

    type Log = Arc<Mutex<Vec<(&'static str, bool)>>>;

    impl MenuToggle for FakeItem {
        fn set_item_enabled(&self, enabled: bool) -> Result<(), String> {
            self.enabled.store(enabled, Ordering::SeqCst);
            self.log.lock().unwrap().push((self.id, enabled));
            Ok(())
        }

        fn set_item_accelerator(&self, accel: Option<&str>) -> Result<(), String> {
            *self.accel.lock().unwrap() = accel.map(str::to_string);
            Ok(())
        }
    }

    /// The three stateful items plus two native ones (Quit, Command Palette),
    /// all enabled as `build` creates them. The native ones are in the store on
    /// purpose: even then, no snapshot may reach them.
    fn fake_menu(log: &Log) -> AppMenuItems<FakeItem> {
        let ids: [&'static str; 5] = [ID_NEW_TAB, ID_CLOSE_TAB, ID_FIND, ID_QUIT, ID_PALETTE];
        AppMenuItems::new(
            ids.into_iter()
                .map(|id| {
                    let item = FakeItem {
                        id,
                        enabled: AtomicBool::new(true),
                        accel: Mutex::new(accelerator(id, "macos").map(str::to_string)),
                        log: Arc::clone(log),
                    };
                    (id.to_string(), item)
                })
                .collect(),
        )
    }

    fn enabled_flags(store: &AppMenuItems<FakeItem>) -> Vec<(&'static str, bool)> {
        store
            .items
            .lock()
            .unwrap()
            .iter()
            .map(|(_, item)| (item.id, item.enabled.load(Ordering::SeqCst)))
            .collect()
    }

    fn apply_json(
        store: Option<&AppMenuItems<FakeItem>>,
        focused: bool,
        json: &str,
    ) -> Result<(), String> {
        apply_menu_state(store, focused, &parse_state(json)?)
    }

    /// #1059 (a): the snapshots the web sends as a task's tabs open and close
    /// (`app-menu-state.test.ts` computes the same three) turn the native items
    /// off and back on through the path `app_menu_set_state` runs.
    #[test]
    fn app_menu_state_flips_items_with_the_web_state() {
        let log = Log::default();
        let menu = fake_menu(&log);
        let no_task = r#"[{"id":"file-new-tab","enabled":false},{"id":"file-close-tab","enabled":false},{"id":"view-find","enabled":false}]"#;
        let chat_open = r#"[{"id":"file-new-tab","enabled":true},{"id":"file-close-tab","enabled":true},{"id":"view-find","enabled":true}]"#;
        let tab_closed = r#"[{"id":"file-new-tab","enabled":true},{"id":"file-close-tab","enabled":false},{"id":"view-find","enabled":false}]"#;

        apply_json(Some(&menu), true, no_task).unwrap();
        assert_eq!(
            enabled_flags(&menu),
            vec![
                (ID_NEW_TAB, false),
                (ID_CLOSE_TAB, false),
                (ID_FIND, false),
                (ID_QUIT, true),
                (ID_PALETTE, true),
            ]
        );

        apply_json(Some(&menu), true, chat_open).unwrap();
        assert_eq!(
            enabled_flags(&menu),
            vec![
                (ID_NEW_TAB, true),
                (ID_CLOSE_TAB, true),
                (ID_FIND, true),
                (ID_QUIT, true),
                (ID_PALETTE, true),
            ]
        );

        apply_json(Some(&menu), true, tab_closed).unwrap();
        assert_eq!(
            enabled_flags(&menu),
            vec![
                (ID_NEW_TAB, true),
                (ID_CLOSE_TAB, false),
                (ID_FIND, false),
                (ID_QUIT, true),
                (ID_PALETTE, true),
            ]
        );

        // Only the stateful items were ever set.
        let touched: HashSet<&str> = log.lock().unwrap().iter().map(|(id, _)| *id).collect();
        assert_eq!(touched, HashSet::from([ID_NEW_TAB, ID_CLOSE_TAB, ID_FIND]));
        assert_eq!(log.lock().unwrap().len(), 9);
    }

    /// #1059 (b): a stale id (a native item, an action id, an id from another
    /// build) or an unknown one leaves every item as it was, through the path
    /// `app_menu_set_state` runs, and a bad payload applies nothing at all.
    #[test]
    fn app_menu_state_stale_and_unknown_ids_change_nothing() {
        let log = Log::default();
        let menu = fake_menu(&log);
        apply_json(Some(&menu), true, r#"[{"id":"file-close-tab","enabled":false}]"#).unwrap();
        let before = enabled_flags(&menu);
        let calls = log.lock().unwrap().len();
        assert_eq!(calls, 1);

        let stale = r#"[{"id":"file-quit","enabled":false},{"id":"view-palette","enabled":false},{"id":"tab.close","enabled":true},{"id":"file-close-tab-v0","enabled":true},{"id":"not-a-menu-item","enabled":true}]"#;
        apply_json(Some(&menu), true, stale).unwrap();
        assert_eq!(enabled_flags(&menu), before, "stale ids changed an item");
        assert_eq!(
            log.lock().unwrap().len(),
            calls,
            "stale ids reached an item"
        );

        // Mixed: the stateful entry applies, the rest is dropped.
        apply_json(
            Some(&menu),
            true,
            r#"[{"id":"file-quit","enabled":false},{"id":"file-close-tab","enabled":true}]"#,
        )
        .unwrap();
        assert_eq!(
            log.lock().unwrap().last().copied(),
            Some((ID_CLOSE_TAB, true))
        );
        assert_eq!(log.lock().unwrap().len(), calls + 1);
        let after = enabled_flags(&menu);
        assert!(after.contains(&(ID_QUIT, true)));
        assert!(after.contains(&(ID_PALETTE, true)));

        // A payload that fails validation applies none of its entries, not
        // even the valid stateful one before the bad id.
        let calls = log.lock().unwrap().len();
        let bad = r#"[{"id":"file-new-tab","enabled":false},{"id":"../quit","enabled":true}]"#;
        assert!(apply_json(Some(&menu), true, bad).is_err());
        let dup = r#"[{"id":"view-find","enabled":false},{"id":"view-find","enabled":true}]"#;
        assert!(apply_json(Some(&menu), true, dup).is_err());
        assert_eq!(log.lock().unwrap().len(), calls);

        // An unfocused window's snapshot is dropped as a whole.
        assert!(apply_json(
            Some(&menu),
            false,
            r#"[{"id":"file-new-tab","enabled":false}]"#
        )
        .is_ok());
        assert_eq!(log.lock().unwrap().len(), calls);

        // Before `build` has run: nothing to apply is fine, a stateful id is an error.
        assert!(apply_json(None, true, stale).is_ok());
        assert!(apply_json(None, true, r#"[{"id":"view-find","enabled":true}]"#).is_err());
    }

    #[test]
    fn app_menu_state_from_an_unfocused_window_is_ignored() {
        let items = parse_state(
            r#"[{"id":"file-new-tab","enabled":false},{"id":"file-close-tab","enabled":false},{"id":"view-find","enabled":false}]"#,
        )
        .unwrap();
        assert!(decide_apply(false, &items).unwrap().is_empty());
        assert_eq!(
            decide_apply(true, &items).unwrap(),
            vec![
                (ID_NEW_TAB.to_string(), false),
                (ID_CLOSE_TAB.to_string(), false),
                (ID_FIND.to_string(), false),
            ]
        );
        // Unfocused does not skip validation.
        let bad = parse_state(r#"[{"id":"file-close-tab","enabled":false,"action":"quit"}]"#);
        assert!(bad.is_err());
    }

    /// #1551: on macOS, when no tab is open (`file-close-tab: false`), Close Tab
    /// stays disabled and hands Cmd+W to Close Window so Cmd+W hides the main
    /// window (or closes a secondary task window). Opening a tab returns Cmd+W
    /// to Close Tab.
    #[test]
    fn macos_cmd_w_hands_off_to_close_window_when_no_tab_is_open() {
        assert_eq!(menu_action_for(ID_CLOSE_WINDOW), None);
        assert!(!is_stateful(ID_CLOSE_WINDOW));
        assert_eq!(
            accelerator(ID_CLOSE_WINDOW, "macos"),
            Some("CmdOrCtrl+Shift+W")
        );
        assert_eq!(accelerator(ID_CLOSE_WINDOW, "windows"), None);

        let log = Log::default();
        let cw = FakeItem {
            id: ID_CLOSE_WINDOW,
            enabled: AtomicBool::new(true),
            accel: Mutex::new(Some("CmdOrCtrl+Shift+W".to_string())),
            log: Arc::clone(&log),
        };
        let menu = fake_menu(&log).with_close_window(cw);

        let close_tab_accel = |m: &AppMenuItems<FakeItem>| -> Option<String> {
            m.items
                .lock()
                .unwrap()
                .iter()
                .find(|(k, _)| k == ID_CLOSE_TAB)
                .unwrap()
                .1
                .accel
                .lock()
                .unwrap()
                .clone()
        };
        let close_win_accel = |m: &AppMenuItems<FakeItem>| -> Option<String> {
            m.close_window
                .as_ref()
                .unwrap()
                .accel
                .lock()
                .unwrap()
                .clone()
        };

        // No tab open: Close Tab disabled without Cmd+W, Close Window takes Cmd+W.
        apply_json(Some(&menu), true, r#"[{"id":"file-close-tab","enabled":false}]"#).unwrap();
        assert_eq!(close_tab_accel(&menu), None);
        assert_eq!(close_win_accel(&menu).as_deref(), Some("CmdOrCtrl+W"));

        // Tab opens again: Close Tab re-enables and reclaims Cmd+W.
        apply_json(Some(&menu), true, r#"[{"id":"file-close-tab","enabled":true}]"#).unwrap();
        assert_eq!(close_tab_accel(&menu).as_deref(), Some("CmdOrCtrl+W"));
        assert_eq!(close_win_accel(&menu).as_deref(), Some("CmdOrCtrl+Shift+W"));
    }
}
