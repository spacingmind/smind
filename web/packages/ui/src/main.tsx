import { lazy, StrictMode, Suspense } from "react";
import { createRoot } from "react-dom/client";

import { App } from "@/App";
import { DesktopPaintedSignal } from "@/components/desktop-painted-signal";
import { TooltipProvider } from "@/components/ui/tooltip";
import { Toaster } from "@/components/ui/toast";
import { ThemeProvider } from "@/hooks/use-theme";
import { AppearanceAccessibilityProvider } from "@/hooks/use-appearance-accessibility";
import { desktopOS, isDesktop } from "@/lib/platform";
import { applyStoredAccent } from "@/lib/accent";
import { applyStoredPluginTheme, currentScheme } from "@/lib/plugin-theme";
import { applyStoredLayoutPreferences } from "@/stores/layout-preferences-store";
import { installDesktopContextMenu } from "@/lib/desktop-context-menu";
import { installDesktopWebviewDefaults } from "@/lib/desktop-webview";
import { isTaskWindow } from "@/lib/task-window";
import { trackWindowActive } from "@/lib/window-active";
import { IS_HOSTED } from "@/hosted/flag";
import "@/index.css";
import "@/desktop-chrome.css";

// Desktop build only (ADR-0031 D7): the first-run gate decides between first-run and the app.
// A task window opens inside an app that is already set up, and its capability has no app-settings command: no gate.
const FirstRunGate = isDesktop && !isTaskWindow ? lazy(() => import("@/components/first-run/first-run-gate")) : null;

// Hosted build only (ADR-0052): the web client over the relay. IS_HOSTED is a build-time constant, so every other build
// removes this import and src/hosted/**.
const HostedAppLazy = IS_HOSTED ? lazy(() => import("@/hosted/hosted-app").then((m) => ({ default: m.HostedApp }))) : null;

// Desktop build only: scopes desktop-chrome.css's per-OS rules.
if (desktopOS) document.documentElement.dataset.desktopOs = desktopOS;
// Desktop build only: the window-active flag desktop-chrome.css dims the sidebar selection with.
if (desktopOS) trackWindowActive();

// D2 (desktop-native-feel plan): the webview zoom guard and the
// context-menu policy -- each a no-op in the browser build.
installDesktopWebviewDefaults();
// A remembered plugin theme and accent paint with the first frame (the daemon has not answered yet).
applyStoredPluginTheme();
applyStoredAccent(currentScheme());
// Density, zoom and transcript density (#1158) paint with the first frame too.
applyStoredLayoutPreferences();
installDesktopContextMenu();

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <ThemeProvider>
      <AppearanceAccessibilityProvider>
        <TooltipProvider>
          {HostedAppLazy ? (
            <Suspense fallback={null}>
              <HostedAppLazy />
            </Suspense>
          ) : FirstRunGate ? (
            <Suspense fallback={null}>
              <FirstRunGate>
                <App />
              </FirstRunGate>
            </Suspense>
          ) : (
            <App />
          )}
          <DesktopPaintedSignal />
          <Toaster />
        </TooltipProvider>
      </AppearanceAccessibilityProvider>
    </ThemeProvider>
  </StrictMode>,
);
