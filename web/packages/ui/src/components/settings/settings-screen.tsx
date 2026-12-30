import { runSettingsBackGuard } from "@/lib/settings-back-guard";
import { Fragment, useEffect, useState } from "react";

import "@/components/settings/about-section";
import "@/components/settings/appearance-section";
import "@/components/settings/general-section";
import "@/components/settings/github-section";
import "@/components/settings/hosts-page";
import "@/components/settings/mcp-servers-section";
import "@/components/settings/notifications-section";
import "@/components/settings/plugins-section";
import "@/components/settings/tools-section";
import "@/components/settings/policy-section";
import "@/components/settings/saved-grants-section";
import "@/components/settings/browser-section";
import "@/components/settings/automations-link-section";
import "@/components/settings/profiles-section";
import "@/components/settings/providers-section";
import "@/components/settings/shortcuts-section";
import "@/components/settings/usage-section";
import "@/components/settings/workspace-policy-section";
import "@/components/settings/workspace-mode-section";
import "@/components/settings/workspace-agent-context-section";
import "@/components/settings/memory-section";
import "@/components/settings/company-profile-section";
import "@/components/settings/permission-setup-section";

import { DesktopWindowControls } from "@/components/desktop-window-controls";
import { SettingsSectionTabProvider } from "@/components/settings/settings-tab-state";
import { SectionTitleInHeaderProvider } from "@/components/settings/settings-title";
import { listSettingsSections, type SettingsSection } from "@/components/settings/settings-registry";
import { useToolSetCheck } from "@/hooks/use-tools";
import { Button } from "@/components/ui/button";
import { EmptyState } from "@/components/ui/empty-state";
import { useIsMobile } from "@/hooks/use-mobile";
import { usePageLeftInset, usePageSidebarKept } from "@/hooks/use-page-chrome";
import { isDesktop } from "@/lib/platform";
import { cn } from "@/lib/utils";
import type { DaemonEvents } from "@/hooks/use-daemon-events";
import type { AppUpdateController } from "@/lib/app-update";
import type { WsClient } from "@/lib/ws-client";
import { Icons } from "@/lib/icons";

/** Tailwind `p-2`, which an inline `paddingLeft` replaces (see AppHeader). */
const BASE_PADDING_PX = 8;

/** The one content column every Settings section renders in (UI cleanup B2 D1): 48rem, so wide tables and long monospace rows keep room and the column never shifts between tabs. */
export const SETTINGS_COLUMN_CLASS = "mx-auto w-full max-w-3xl px-6 pb-12 pt-4";

/** Below this width of the settings screen itself (not the window: the app sidebar sits beside it) the section nav shrinks to an icon rail, so the content column keeps room to read. 256 (nav) + 464 (content). */
export const COMPACT_NAV_BELOW_PX = 720;

/** A callback ref for the screen's root plus whether its width is under `threshold`. Without ResizeObserver (jsdom) it stays false. */
function useCompactBelow(threshold: number): [(el: HTMLElement | null) => void, boolean] {
  const [el, setEl] = useState<HTMLElement | null>(null);
  const [compact, setCompact] = useState(false);
  useEffect(() => {
    if (!el || typeof ResizeObserver === "undefined") return;
    const apply = (width: number) => setCompact(width > 0 && width < threshold);
    apply(el.getBoundingClientRect().width);
    const observer = new ResizeObserver((entries) => {
      const width = entries[entries.length - 1]?.contentRect.width;
      if (width !== undefined) apply(width);
    });
    observer.observe(el);
    return () => observer.disconnect();
  }, [el, threshold]);
  return [setEl, compact];
}

/**
 * The scrolling grouped section nav, shared by both layouts: the desktop
 * sidebar (`variant="sidebar"`, compact h-8 rows with an active highlight)
 * and the narrow list page (`variant="list"`, touch-sized h-11 rows with a
 * trailing chevron and no highlight -- the destination is obvious from the
 * tap).
 */
function SettingsNav({
  sections,
  activeId,
  onSelect,
  variant,
}: {
  sections: ReturnType<typeof listSettingsSections>;
  activeId: string | null;
  onSelect: (id: string) => void;
  variant: "sidebar" | "list" | "rail";
}) {
  const list = variant === "list";
  const rail = variant === "rail";
  return (
    <ul className="flex flex-col gap-0.5">
      {sections.map((section, index) => {
        // A group heading renders once, above its first member --
        // non-clickable, so a group is organization, not a
        // destination of its own.
        const firstOfGroup = section.groupLabel && sections[index - 1]?.groupLabel !== section.groupLabel;
        return (
          <Fragment key={section.id}>
            {!section.groupLabel && sections[index - 1]?.groupLabel && (
              // An ungrouped entry registered after a group would otherwise
              // read as one of its members; a divider ends the group.
              <li role="separator" className={cn("my-1 h-px bg-border", list ? "mx-3" : "mx-2")} />
            )}
            {firstOfGroup && rail && <li role="separator" className="mx-2 my-1 h-px bg-border" />}
            {firstOfGroup && !rail && (
              <li
                aria-hidden="true"
                className={cn("text-ui-sm font-medium text-foreground-subtle", list ? "px-3 pt-3 pb-1" : "px-2.5 pt-4 pb-1")}
              >
                {section.groupLabel}
              </li>
            )}
            <li>
              <button
                type="button"
                aria-current={section.id === activeId}
                aria-label={rail ? section.label : undefined}
                title={rail ? section.label : undefined}
                data-testid={`settings-nav-${section.id}`}
                onClick={() => onSelect(section.id)}
                className={cn(
                  "flex w-full items-center gap-2 rounded-lg text-left text-ui-base text-foreground hover:bg-hover",
                  rail ? "relative size-8 justify-center px-0" : list ? "h-11 px-3" : "h-8 px-2.5",
                  !list && section.id === activeId && "bg-selected font-medium",
                )}
              >
                {section.icon}
                {!rail && section.label}
                {rail && section.badge && <span className="absolute top-0.5 right-0.5">{section.badge}</span>}
                {!rail && (section.badge || list) && (
                  <span className="ml-auto flex items-center gap-2">
                    {section.badge}
                    {list && <Icons.chevronRight className="size-4 text-foreground-subtle" />}
                  </span>
                )}
              </button>
            </li>
          </Fragment>
        );
      })}
    </ul>
  );
}

/**
 * The settings screen. Desktop (>=768px) is a full-viewport two-column
 * layout (Paseo's settings screen and ZCode's SettingsPage are the
 * references): a left sidebar with a back-to-app row above a scrolling
 * grouped section nav, and a content panel on the right whose bare h-12
 * header is just the window-chrome strip -- the section title is the H1
 * at the top of the scrolling body. Narrow
 * (<768px) is a list-to-detail drill-down: the list page shows the grouped
 * nav as touch-sized rows, and tapping one pushes that section's detail
 * page with a back-arrow header.
 *
 * In the desktop build the sidebar's top strip and the content header are
 * window title-bar drag regions: the headers pad clear of the macOS
 * traffic lights, and Windows/Linux end the content header in the drawn
 * caption buttons (see AppHeader / DesktopWindowControls).
 *
 * The section list itself comes entirely from `settings-registry.ts` --
 * this component has no knowledge of individual sections beyond importing
 * their files for the registration side effect.
 *
 * Mounted by App.tsx as an absolutely positioned full-screen overlay over
 * the (hidden, inert) shell. `onNavigateBack` returns to the previous view
 * (back button, or Escape -- which only fires when nothing else consumed
 * it: not default-prevented, no live dialog/menu on top; on a narrow
 * detail page Escape first pops back to the list).
 *
 * "Preferences persist client-side (localStorage) unless and until a
 * daemon-side settings API exists" is said here, not just implemented
 * silently, so a user does not assume these survive clearing site data
 * or moving to a different browser.
 */
/** The section a deep link names, by its id or by one of its aliases (an old id it absorbed). */
function findSection(sections: SettingsSection[], id: string | undefined): SettingsSection | undefined {
  if (!id) return undefined;
  return sections.find((s) => s.id === id) ?? sections.find((s) => s.aliases?.includes(id));
}

export function SettingsScreen(props: {
  client: WsClient | null;
  /** The app's shared events.subscribe surface, forwarded to each section's render context -- optional (defaults null) so existing callers/tests that don't care about live updates need no change. */
  events?: DaemonEvents | null;
  /** Returns to the view the settings screen was opened from (back button / Escape). */
  onNavigateBack: () => void;
  /** Which section a fresh mount opens to, if it exists in the registry -- `shortcuts.help` (AC5) deep-links to "shortcuts" this way. Defaults to the first registered section, same as before this prop existed. */
  initialSectionId?: string;
  /** "page" is the full-pane screen the app renders today. "modal" (UI cleanup B3 D8) is the chrome-less variant SettingsDialog mounts: no back row, no window controls, no title-bar drag region, no traffic-light inset -- the dialog's own X (and the narrow back arrows) close it. */
  variant?: "page" | "modal";
  /** Shared desktop update controller from the app shell, forwarded to Settings -> About. */
  appUpdate?: AppUpdateController;
}) {
  return (
    <SettingsSectionTabProvider>
      <SettingsScreenBody {...props} />
    </SettingsSectionTabProvider>
  );
}

function SettingsScreenBody({
  client,
  events = null,
  onNavigateBack,
  initialSectionId,
  variant = "page",
  appUpdate,
}: {
  client: WsClient | null;
  events?: DaemonEvents | null;
  onNavigateBack: () => void;
  initialSectionId?: string;
  variant?: "page" | "modal";
  appUpdate?: AppUpdateController;
}) {
  const modal = variant === "modal";
  const registered = listSettingsSections();
  const toolSetOn = useToolSetCheck();
  const [activeId, setActiveId] = useState<string | null>(
    () => findSection(registered, initialSectionId)?.id ?? registered[0]?.id ?? null,
  );
  // A section that is open (deep link, or its set was turned off while showing) stays until the person leaves it.
  const sections = registered.filter((s) => !s.toolSet || s.id === activeId || toolSetOn(s.toolSet));
  // A deep link to an old section id (an alias) lands on the section that absorbed it, scrolled to that part.
  // Sections above the anchor (such as Connections loading saved daemons asynchronously) may grow shortly after
  // mount, so keep the anchor aligned briefly until the user scrolls.
  useEffect(() => {
    if (!initialSectionId || sections.some((s) => s.id === initialSectionId)) return;
    const anchorId = `settings-anchor-${initialSectionId}`;
    const scrollToAnchor = () => {
      document.getElementById(anchorId)?.scrollIntoView?.({ block: "start" });
    };
    const frame = requestAnimationFrame(scrollToAnchor);
    if (typeof ResizeObserver === "undefined") return () => cancelAnimationFrame(frame);
    const content = document.getElementById(anchorId)?.parentElement;
    if (!content) return () => cancelAnimationFrame(frame);
    let stopped = false;
    const stop = () => {
      stopped = true;
      observer.disconnect();
    };
    const observer = new ResizeObserver(() => {
      if (!stopped) scrollToAnchor();
    });
    observer.observe(content);
    const timer = window.setTimeout(stop, 600);
    window.addEventListener("wheel", stop, { passive: true, once: true });
    window.addEventListener("touchstart", stop, { passive: true, once: true });
    return () => {
      cancelAnimationFrame(frame);
      window.clearTimeout(timer);
      observer.disconnect();
      window.removeEventListener("wheel", stop);
      window.removeEventListener("touchstart", stop);
    };
    // Only on mount: the deep link is a one-time landing, not a sticky scroll position.
  }, []);
  const narrow = useIsMobile();
  const [screenRef, compact] = useCompactBelow(COMPACT_NAV_BELOW_PX);
  // Initial "detail" (not derived from `narrow`, which is false on the
  // very first render -- useIsMobile only settles inside an effect), so a
  // deep link lands on its section's detail once the narrow layout kicks
  // in, while a plain open starts on the list.
  const [view, setView] = useState<"list" | "detail">(initialSectionId ? "detail" : "list");

  // Re-derive the active section whenever the registry changes shape, but
  // only snap to the first section when the current selection no longer
  // exists -- so re-opening on the same section you left doesn't reset
  // your place.
  useEffect(() => {
    setActiveId((current) => (current && sections.some((s) => s.id === current) ? current : (sections[0]?.id ?? null)));
    // sections is a fresh array every render (listSettingsSections()), so
    // the dependency below is the ids joined into a string, not the array
    // reference -- otherwise this effect would re-run (and could reset
    // activeId) on every render regardless of whether anything changed.
  }, [sections.map((s) => s.id).join(",")]);

  // Escape pops a narrow detail page back to the list, and otherwise
  // closes the whole screen -- but only when nothing else consumed it:
  // default-prevented events and any live dialog/menu are left alone
  // (bubble phase, so inner handlers get first crack). A dialog inside an
  // inert subtree (e.g. the hidden shell behind this screen) is not live
  // and does not count.
  // In the modal variant the screen itself lives inside SettingsDialog,
  // whose Radix layer consumes the native default of every Escape (so
  // Radix does not also dismiss) before this bubble-phase handler runs --
  // so the defaultPrevented check is dropped there, and the settings
  // dialog itself (plus anything nested inside it) never counts as a
  // blocking live dialog either: an inner Radix surface is portalled
  // outside the dialog root, so it still blocks, while the dialog's own
  // layer must not block the escape this handler is about to own.
  useEffect(() => {
    function onKeyDown(e: KeyboardEvent) {
      if (e.key !== "Escape") return;
      // Escape pressed inside a nested dialog (not the settings dialog itself) belongs to that dialog: it may already be
      // unmounted by the time this runs.
      if ((e.target as Element | null)?.closest?.('dialog:not([data-testid="settings-dialog"])')) return;
      if (!modal && e.defaultPrevented) return;
      const openDialogs = document.querySelectorAll('[role="dialog"],[role="alertdialog"],[role="menu"],[role="listbox"]');
      if (Array.from(openDialogs).some((el) => !el.closest("[inert]") && el.closest('[data-testid="settings-dialog"]') === null)) return;
      if (narrow && view === "detail") setView("list");
      else onNavigateBack();
    }
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, [modal, narrow, view, onNavigateBack]);

  const active = sections.find((s) => s.id === activeId) ?? null;
  // Every layout puts the section's name in its header, so a section's own
  // in-body title is dropped (its actions stay) -- see settings-title.tsx.
  const activeContent = (
    <SectionTitleInHeaderProvider value>
      {active ? active.render({ client, events, closeSettings: onNavigateBack, appUpdate }) : <EmptyState testId="settings-empty" title="No settings sections registered" />}
    </SectionTitleInHeaderProvider>
  );
  const dragRegion = isDesktop && !modal ? "deep" : undefined;
  const leftInset = usePageLeftInset();
  const sidebarKept = usePageSidebarKept();
  const headerStyle = !modal && leftInset > 0 ? { paddingLeft: BASE_PADDING_PX + leftInset } : undefined;

  if (narrow && view === "list") {
    return (
      <div className="flex h-full min-h-0 w-full flex-col bg-background" data-testid="settings-screen" data-variant={variant}>
        <header
          className="flex h-12 shrink-0 items-center gap-2 border-b p-2"
          data-testid="settings-screen-header"
          data-tauri-drag-region={dragRegion}
          style={headerStyle}
        >
          <Button
            variant="ghost"
            size="icon"
            aria-label="Back to app"
            data-testid="settings-back-button"
            onClick={onNavigateBack}
          >
            <Icons.back className="size-4" />
          </Button>
          <h1 className="truncate text-ui-base font-medium">Settings</h1>
          <div className="ml-auto" />
          {!modal && <DesktopWindowControls />}
        </header>
        <nav aria-label="Settings sections" className="min-h-0 flex-1 overflow-y-auto p-2">
          <SettingsNav
            sections={sections}
            activeId={activeId}
            onSelect={(id) => {
              setActiveId(id);
              setView("detail");
            }}
            variant="list"
          />
        </nav>
      </div>
    );
  }

  if (narrow && view === "detail") {
    return (
      <div className="flex h-full min-h-0 w-full flex-col bg-background" data-testid="settings-screen" data-variant={variant}>
        <header
          className="flex h-12 shrink-0 items-center gap-2 border-b p-2"
          data-testid="settings-screen-header"
          data-tauri-drag-region={dragRegion}
          style={headerStyle}
        >
          <Button
            variant="ghost"
            size="icon"
            aria-label="Back to settings"
            data-testid="settings-detail-back"
            onClick={() => {
              if (!runSettingsBackGuard()) setView("list");
            }}
          >
            <Icons.back className="size-4" />
          </Button>
          <h1 className="truncate text-ui-base font-medium">{active?.label}</h1>
          <div className="ml-auto" />
          {!modal && <DesktopWindowControls />}
        </header>
        <main className="min-h-0 flex-1 overflow-y-auto" data-testid="settings-content">
          <div className="w-full p-4">
            {activeContent}
          </div>
        </main>
      </div>
    );
  }

  const backToApp = (
    <Button
      variant="ghost"
      aria-label="Back to app"
      className="h-8 w-full justify-start gap-2 rounded-lg bg-muted/60 px-2.5 text-ui-base hover:bg-muted"
      data-testid="settings-back-button"
      onClick={onNavigateBack}
    >
      <Icons.back className="size-3.5" />
      Back to app
    </Button>
  );
  const backToAppRail = (
    <Button
      variant="ghost"
      size="icon"
      aria-label="Back to app"
      title="Back to app"
      className="size-8 rounded-lg bg-muted/60 hover:bg-muted"
      data-testid="settings-back-button"
      onClick={onNavigateBack}
    >
      <Icons.back className="size-3.5" />
    </Button>
  );

  return (
    <div
      ref={screenRef}
      className="flex h-full min-h-0 w-full"
      data-testid="settings-screen"
      data-variant={variant}
      data-nav={compact ? "rail" : "full"}
    >
      <aside
        className={cn("flex shrink-0 flex-col border-r bg-sidebar text-sidebar-foreground", compact ? "w-12" : "w-64")}
        data-settings-sidebar
        data-testid="settings-sidebar"
      >
        {/* Desktop build: an empty h-12 strip owns the title-bar drag and the
            macOS traffic lights, the back row sits under it. Browser: no title
            bar to clear, so the back row takes that h-12 row itself and lines
            up with the content header across the divider. Modal (B3 D8): no
            back row at all -- the dialog's X closes -- so the same h-12 strip
            becomes the screen's own "Settings" heading. */}
        {modal ? (
          <div className={cn("flex h-12 shrink-0 items-center", compact ? "justify-center px-1" : "px-2")} data-testid="settings-sidebar-top">
            {compact ? null : <h2 className="truncate text-ui-base font-medium">Settings</h2>}
          </div>
        ) : isDesktop && !sidebarKept ? (
          <>
            <div className="h-12 shrink-0" data-testid="settings-sidebar-top" data-tauri-drag-region={dragRegion} />
            <div className={cn("shrink-0 pb-1", compact ? "flex justify-center px-1" : "px-2")}>{compact ? backToAppRail : backToApp}</div>
          </>
        ) : (
          <div className={cn("flex h-12 shrink-0 items-center", compact ? "justify-center px-1" : "px-2")} data-testid="settings-sidebar-top">
            {compact ? backToAppRail : backToApp}
          </div>
        )}
        <nav aria-label="Settings sections" className={cn("min-h-0 flex-1 overflow-y-auto pb-3", compact ? "flex flex-col items-center px-1" : "px-2")}>
          <SettingsNav
            sections={sections}
            activeId={activeId}
            onSelect={setActiveId}
            variant={compact ? "rail" : "sidebar"}
          />
        </nav>
      </aside>
      <section className="flex min-h-0 min-w-0 flex-1 flex-col bg-background p-1 pl-0">
        <div
          className="flex min-h-0 flex-1 flex-col overflow-hidden bg-background"
          data-testid="settings-content-frame"
        >
          <header
            className="flex h-12 shrink-0 items-center gap-2 p-2 pl-6"
            data-testid="settings-screen-header"
            data-tauri-drag-region={dragRegion}
          >
            <div className="ml-auto" />
            {modal ? (
              <Button
                variant="ghost"
                size="icon"
                aria-label="Close settings"
                data-testid="settings-close-button"
                onClick={onNavigateBack}
              >
                <Icons.close className="size-4" />
              </Button>
            ) : (
              <DesktopWindowControls />
            )}
          </header>
          <main className="min-h-0 flex-1 overflow-y-auto" data-testid="settings-content">
            <div className={SETTINGS_COLUMN_CLASS}>
              <h1
                data-testid="settings-page-title"
                className="text-ui-settings-title font-semibold tracking-tight text-foreground"
              >
                {active?.label}
              </h1>
              {active?.description && (
                <p
                  data-testid="settings-page-description"
                  className="mt-1 text-ui-base text-foreground-muted"
                >
                  {active.description}
                </p>
              )}
              <div className="mt-6">{activeContent}</div>
            </div>
          </main>
        </div>
      </section>
    </div>
  );
}
