//! User-controllable native chrome (#1160): sidebar vibrancy and its material, window opacity, and a theme override for
//! task windows. One per-machine `appearance.json` next to the other desktop state; the pure parts here are unit-tested,
//! the window calls are thin.
//!
//! * Vibrancy needs a transparent window, which only macOS builds (see `window_chrome::configure`); elsewhere the
//!   settings are stored but nothing is applied, and `supported` tells the UI to hide them.
//! * Opacity is applied by the UI (the webview is transparent on macOS); Rust only stores it, clamped to
//!   [`MIN_OPACITY`]..=1 so the window can never be made invisible.
//! * Task-window theme: pool labels (`task-1`..) are reused by unrelated tasks, so the override is one setting for
//!   every task window, not a per-label record.

use std::path::{Path, PathBuf};

use serde::{Deserialize, Serialize};
use tauri::{AppHandle, Manager, Runtime};

use crate::window_chrome::Surface;
use crate::MAIN_WINDOW;

pub const APPEARANCE_FILE: &str = "appearance.json";

/// Below this the window is too see-through to read.
pub const MIN_OPACITY: f64 = 0.6;

/// Clamps to the safe range; NaN and infinities become fully opaque.
pub fn clamp_opacity(value: f64) -> f64 {
    if !value.is_finite() {
        return 1.0;
    }
    value.clamp(MIN_OPACITY, 1.0)
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum Material {
    Sidebar,
    Window,
    Hud,
    Menu,
}

/// The theme a task window uses: follow the app (`Inherit`, today's behaviour), or its own.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum TaskTheme {
    Inherit,
    Light,
    Dark,
    System,
}

#[derive(Debug, Clone, Copy, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct Appearance {
    pub vibrancy: bool,
    pub material: Material,
    pub opacity: f64,
    pub task_theme: TaskTheme,
}

impl Default for Appearance {
    /// Vibrancy is on by default on macOS only; the decision for other platforms is opt-in.
    fn default() -> Self {
        Appearance {
            vibrancy: cfg!(target_os = "macos"),
            material: Material::Sidebar,
            opacity: 1.0,
            task_theme: TaskTheme::Inherit,
        }
    }
}

#[derive(Debug, Clone, Copy, Default, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct AppearancePatch {
    pub vibrancy: Option<bool>,
    pub material: Option<Material>,
    pub opacity: Option<f64>,
    pub task_theme: Option<TaskTheme>,
}

impl Appearance {
    /// Always returns a safe value: opacity is clamped here, so every path (patch, file) goes through it.
    pub fn apply(self, patch: AppearancePatch) -> Appearance {
        Appearance {
            vibrancy: patch.vibrancy.unwrap_or(self.vibrancy),
            material: patch.material.unwrap_or(self.material),
            opacity: clamp_opacity(patch.opacity.unwrap_or(self.opacity)),
            task_theme: patch.task_theme.unwrap_or(self.task_theme),
        }
    }

    /// The material to paint behind the window, or `None` when vibrancy is off.
    /// Only macOS paints it (`builder_effects`); other targets compile it for tests only.
    #[cfg(any(target_os = "macos", test))]
    pub fn effect(&self) -> Option<Material> {
        self.vibrancy.then_some(self.material)
    }

    /// The preference a window must use instead of the UI's own, or `None` (main, or a task window that inherits).
    pub fn theme_override(&self, label: &str) -> Option<&'static str> {
        if label == MAIN_WINDOW {
            return None;
        }
        match self.task_theme {
            TaskTheme::Inherit => None,
            TaskTheme::Light => Some("light"),
            TaskTheme::Dark => Some("dark"),
            TaskTheme::System => Some("system"),
        }
    }

    /// The pre-paint surface of a window being created: a pinned task theme wins for task windows, everything else
    /// uses the surface the last session ended on. Never absent, so the launch background always matches.
    pub fn launch_surface(&self, label: &str, remembered: Surface) -> Surface {
        match self.theme_override(label) {
            Some("light") => Surface::Light,
            Some("dark") => Surface::Dark,
            _ => remembered,
        }
    }
}

/// Only `main` records the surface for the next launch: a task window pinned to a different theme must not repaint
/// main's launch background.
pub fn remembers_surface(label: &str) -> bool {
    label == MAIN_WINDOW
}

pub fn load(path: &Path) -> Appearance {
    let stored: Appearance = std::fs::read(path)
        .ok()
        .and_then(|raw| serde_json::from_slice(&raw).ok())
        .unwrap_or_default();
    // A hand-edited file cannot escape the bounds.
    Appearance {
        opacity: clamp_opacity(stored.opacity),
        ..stored
    }
}

pub fn save(path: &Path, appearance: &Appearance) -> Result<(), String> {
    let dir = path.parent().ok_or("appearance path has no parent")?;
    std::fs::create_dir_all(dir).map_err(|e| format!("create {}: {e}", dir.display()))?;
    let json = serde_json::to_vec_pretty(appearance).map_err(|e| e.to_string())?;
    let tmp = path.with_extension("json.tmp");
    std::fs::write(&tmp, json).map_err(|e| format!("write {}: {e}", tmp.display()))?;
    std::fs::rename(&tmp, path).map_err(|e| {
        let _ = std::fs::remove_file(&tmp);
        format!("replace {}: {e}", path.display())
    })
}

fn path_of<R: Runtime>(app: &AppHandle<R>) -> Option<PathBuf> {
    app.path()
        .app_config_dir()
        .ok()
        .map(|dir| dir.join(APPEARANCE_FILE))
}

/// The stored appearance (defaults when there is none), for window creation.
pub fn current<R: Runtime>(app: &AppHandle<R>) -> Appearance {
    path_of(app).map(|p| load(&p)).unwrap_or_default()
}

/// What the UI sees: the settings plus what applies to the calling window.
#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct AppearanceView {
    #[serde(flatten)]
    pub appearance: Appearance,
    /// Whether this platform can show vibrancy and opacity at all.
    pub supported: bool,
    /// The theme preference this window must use instead of its stored one.
    pub theme_override: Option<&'static str>,
}

fn view(appearance: Appearance, label: &str) -> AppearanceView {
    AppearanceView {
        appearance,
        supported: cfg!(target_os = "macos"),
        theme_override: appearance.theme_override(label),
    }
}

#[cfg(target_os = "macos")]
fn effects(material: Material) -> tauri::utils::config::WindowEffectsConfig {
    use tauri::window::{Effect, EffectState, EffectsBuilder};
    let effect = match material {
        Material::Sidebar => Effect::Sidebar,
        Material::Window => Effect::UnderWindowBackground,
        Material::Hud => Effect::HudWindow,
        Material::Menu => Effect::Menu,
    };
    EffectsBuilder::new()
        .effect(effect)
        .state(EffectState::Active)
        .build()
}

/// The window effects for `configure`, macOS only.
#[cfg(target_os = "macos")]
pub fn builder_effects(
    appearance: &Appearance,
) -> Option<tauri::utils::config::WindowEffectsConfig> {
    appearance.effect().map(effects)
}

/// Applies vibrancy to every open window.
fn apply_live<R: Runtime>(app: &AppHandle<R>, appearance: &Appearance) {
    #[cfg(target_os = "macos")]
    for win in app.webview_windows().into_values() {
        let _ = win.set_effects(builder_effects(appearance));
    }
    #[cfg(not(target_os = "macos"))]
    let _ = (app, appearance);
}

#[tauri::command]
pub fn appearance_get(app: AppHandle, window: tauri::Window) -> AppearanceView {
    view(current(&app), window.label())
}

#[tauri::command]
pub fn appearance_set(
    app: AppHandle,
    window: tauri::Window,
    patch: AppearancePatch,
) -> Result<AppearanceView, String> {
    let path = path_of(&app).ok_or("no app config directory")?;
    let next = load(&path).apply(patch);
    save(&path, &next)?;
    apply_live(&app, &next);
    Ok(view(next, window.label()))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn file(dir: &tempfile::TempDir) -> PathBuf {
        dir.path().join(APPEARANCE_FILE)
    }

    #[test]
    fn desktop_vibrancy_toggle_applies() {
        let on = Appearance::default().apply(AppearancePatch {
            vibrancy: Some(true),
            material: Some(Material::Hud),
            ..Default::default()
        });
        assert_eq!(on.effect(), Some(Material::Hud));
        let off = on.apply(AppearancePatch {
            vibrancy: Some(false),
            ..Default::default()
        });
        assert_eq!(off.effect(), None, "off removes the effect");
        assert_eq!(off.material, Material::Hud, "the material is remembered");

        // Both the launch path and the live path read the same setting.
        let src = include_str!("appearance.rs");
        assert!(src.contains("win.set_effects(builder_effects(appearance))"));
        let chrome = include_str!("window_chrome.rs");
        assert!(chrome.contains("appearance::builder_effects("));
        // Default: macOS-only.
        assert_eq!(Appearance::default().vibrancy, cfg!(target_os = "macos"));
    }

    #[test]
    fn desktop_window_opacity_bounds() {
        for (input, want) in [
            (1.0, 1.0),
            (0.8, 0.8),
            (MIN_OPACITY, MIN_OPACITY),
            (0.0, MIN_OPACITY),
            (-3.0, MIN_OPACITY),
            (7.0, 1.0),
            (f64::NAN, 1.0),
            (f64::INFINITY, 1.0),
        ] {
            assert_eq!(clamp_opacity(input), want, "{input}");
        }
        let patched = Appearance::default().apply(AppearancePatch {
            opacity: Some(0.01),
            ..Default::default()
        });
        assert_eq!(patched.opacity, MIN_OPACITY);
        // A hand-edited file is clamped on load too.
        let dir = tempfile::tempdir().unwrap();
        std::fs::write(file(&dir), br#"{"opacity": 0.0}"#).unwrap();
        assert_eq!(load(&file(&dir)).opacity, MIN_OPACITY);
    }

    #[test]
    fn desktop_task_window_theme_override() {
        let a = Appearance::default().apply(AppearancePatch {
            task_theme: Some(TaskTheme::Light),
            ..Default::default()
        });
        assert_eq!(a.theme_override("task-1"), Some("light"));
        assert_eq!(a.theme_override("task-8"), Some("light"));
        assert_eq!(
            a.theme_override(MAIN_WINDOW),
            None,
            "main is never overridden"
        );
        let inherit = a.apply(AppearancePatch {
            task_theme: Some(TaskTheme::Inherit),
            ..Default::default()
        });
        assert_eq!(inherit.theme_override("task-1"), None);

        // A task window must not overwrite main's remembered launch surface.
        assert!(remembers_surface(MAIN_WINDOW));
        assert!(!remembers_surface("task-1"));
        let chrome = include_str!("window_chrome.rs");
        assert!(chrome.contains("appearance::remembers_surface(window.label())"));

        // The pre-paint surface follows the pin for task windows only.
        let dark = a.apply(AppearancePatch {
            task_theme: Some(TaskTheme::Dark),
            ..Default::default()
        });
        assert_eq!(dark.launch_surface("task-2", Surface::Light), Surface::Dark);
        assert_eq!(
            dark.launch_surface(MAIN_WINDOW, Surface::Light),
            Surface::Light
        );
    }

    #[test]
    fn desktop_settings_persist_and_restore() {
        let dir = tempfile::tempdir().unwrap();
        let p = file(&dir);
        assert_eq!(load(&p), Appearance::default(), "no file: defaults");
        let set = Appearance::default().apply(AppearancePatch {
            vibrancy: Some(false),
            material: Some(Material::Menu),
            opacity: Some(0.75),
            task_theme: Some(TaskTheme::Dark),
        });
        save(&p, &set).unwrap();
        assert_eq!(load(&p), set, "restored on the next launch");
        assert!(!p.with_extension("json.tmp").exists());
        // Corrupt file: defaults, no panic.
        std::fs::write(&p, b"{nope").unwrap();
        assert_eq!(load(&p), Appearance::default());
        // An old/partial file keeps defaults for what it lacks.
        std::fs::write(&p, br#"{"opacity": 0.9}"#).unwrap();
        let partial = load(&p);
        assert_eq!(partial.opacity, 0.9);
        assert_eq!(partial.task_theme, TaskTheme::Inherit);
    }

    #[test]
    fn desktop_launch_no_white_flash() {
        let chrome = include_str!("window_chrome.rs");
        let configure = chrome
            .split("pub fn configure<")
            .nth(1)
            .expect("configure exists")
            .split("\n}\n")
            .next()
            .unwrap();
        assert!(
            configure.contains(".visible(false)"),
            "hidden until first paint"
        );
        assert!(configure.contains(".background_color(surface.color())"));
        assert!(
            !configure.contains("surface.color_with"),
            "the launch background stays opaque"
        );
        // Both creation sites feed the launch surface through the appearance.
        for src in [include_str!("lib.rs"), include_str!("windows.rs")] {
            assert!(
                src.contains("launch_surface("),
                "creation uses launch_surface"
            );
        }
        // Opacity < 1 can never paint a see-through surface before the UI: Rust never applies it pre-paint.
        assert!(!configure.contains("opacity"));
    }
}
