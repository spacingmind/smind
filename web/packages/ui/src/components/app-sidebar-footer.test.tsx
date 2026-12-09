// sidebar-footer-resize-scrollbar plan, step 2: the Paseo-style sidebar footer.
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { renderWithClientProp as render } from "@/test/render-with-daemon";
import { afterEach, describe, expect, it, vi } from "vitest";

import { AppSidebar } from "@/components/app-sidebar";
import { SidebarFooterActions } from "@/components/sidebar-footer";
import { SidebarProvider } from "@/components/ui/sidebar";
import { FakeWsClient } from "@/test/fake-ws-client";

const runAction = vi.fn();
const openUsageModal = vi.fn();
vi.mock("@/hooks/use-usage-modal", () => ({ openUsageModal: () => openUsageModal() }));
vi.mock("@/keyboard/keyboard-provider", () => ({
  useKeyboard: () => ({ runAction, bindings: [], isMac: false }),
}));

afterEach(() => {
  runAction.mockClear();
  openUsageModal.mockClear();
  vi.restoreAllMocks();
  vi.resetModules();
  vi.doUnmock("@/lib/platform");
});

type FooterProps = Partial<React.ComponentProps<typeof SidebarFooterActions>>;

function renderFooter(props: FooterProps = {}) {
  const onOpenSettings = vi.fn();
  const view = render(
    <SidebarProvider>
      <SidebarFooterActions onOpenSettings={onOpenSettings} {...props} />
    </SidebarProvider>,
  );
  return { onOpenSettings, ...view };
}

const openHost = () => fireEvent.click(screen.getByTestId("sidebar-footer-host"));
const openMenu = (testId: string) => fireEvent.pointerDown(screen.getByTestId(testId), { button: 0 });

describe("sidebar footer", () => {
  it("header has no theme toggle or settings button", () => {
    render(
      <SidebarProvider>
        <AppSidebar client={new FakeWsClient() as never} selectedTaskId={null} />
      </SidebarProvider>,
    );
    const header = screen.getByTestId("sidebar-expanded-header");
    expect(within(header).queryByTestId("theme-toggle-trigger")).not.toBeInTheDocument();
    expect(within(header).queryByTestId("sidebar-settings-button")).not.toBeInTheDocument();
    expect(within(header).queryByRole("button")).not.toBeInTheDocument();
    expect(within(header).getByTestId("sidebar-logo")).toBeInTheDocument();
    expect(screen.queryByTestId("sidebar-collapsed-header-actions")).not.toBeInTheDocument();
    expect(screen.queryByTestId("sidebar-footer-providers")).not.toBeInTheDocument();
    expect(screen.queryByTestId("sidebar-footer-agents")).not.toBeInTheDocument();
  });

  it("expanded footer icon line order and accessible names", () => {
    renderFooter();
    const actions = screen.getByTestId("sidebar-footer-actions");
    expect(screen.getByTestId("sidebar-footer").className).toContain("border-t");
    const children = Array.from(actions.children) as HTMLElement[];
    const ids = children.map((el) => el.dataset.testid);
    expect(ids).toEqual([
      "sidebar-footer-usage",
      "sidebar-footer-host",
      "sidebar-footer-spacer",
      "sidebar-footer-help",
      "theme-toggle-trigger",
      "sidebar-settings-button",
    ]);
    const names = children.filter((el) => el.tagName === "BUTTON").map((el) => el.getAttribute("aria-label"));
    expect(names).toEqual(["Usage", "Hosts", "Help & support", "Theme: system", "Settings"]);
  });

  it("settings and usage actions; the footer has no add-workspace icon", () => {
    const { onOpenSettings } = renderFooter();
    fireEvent.click(screen.getByTestId("sidebar-settings-button"));
    expect(onOpenSettings).toHaveBeenLastCalledWith();
    fireEvent.click(screen.getByTestId("sidebar-footer-usage"));
    expect(openUsageModal).toHaveBeenCalledTimes(1);
    expect(onOpenSettings).toHaveBeenCalledTimes(1); // only the Settings click above
    expect(screen.queryByTestId("sidebar-footer-add-workspace")).not.toBeInTheDocument();
  });

  it("the sidebar footer no longer carries add workspace; the quick action does", () => {
    render(
      <SidebarProvider>
        <AppSidebar client={new FakeWsClient() as never} selectedTaskId={null} />
      </SidebarProvider>,
    );
    expect(screen.queryByTestId("sidebar-footer-add-workspace")).not.toBeInTheDocument();
  });

  it("host popover is about the connection and this daemon only: no Providers or Profiles rows", () => {
    renderFooter({ connectionStatusText: "Connected to 127.0.0.1" });
    openHost();
    expect(screen.getByTestId("sidebar-footer-host-connection")).toHaveTextContent("Connected to 127.0.0.1");
    expect(screen.getByTestId("sidebar-footer-host-current")).toBeInTheDocument();
    expect(screen.queryByTestId("sidebar-footer-host-providers")).not.toBeInTheDocument();
    expect(screen.queryByTestId("sidebar-footer-host-agents")).not.toBeInTheDocument();
    expect(screen.queryByTestId("sidebar-footer-providers-health-dot")).not.toBeInTheDocument();
    expect(screen.queryByTestId("sidebar-footer-host-others")).not.toBeInTheDocument();
  });

  it("host status dot reflects only the connection: connected shows none, disconnected is danger", () => {
    const view = renderFooter();
    expect(screen.queryByTestId("sidebar-footer-host-dot")).not.toBeInTheDocument();
    view.unmount();

    renderFooter({ connectionStatus: "disconnected" });
    expect(screen.getByTestId("sidebar-footer-host-dot")).toHaveAttribute("data-status", "danger");
  });

  it("host popover has one Manage hosts row that opens Settings -> Hosts, on web and desktop", async () => {
    const webOpen = vi.fn();
    const web = renderFooter({ onOpenSettings: webOpen });
    openHost();
    fireEvent.click(screen.getByTestId("sidebar-footer-host-manage"));
    expect(webOpen).toHaveBeenLastCalledWith("hosts");
    expect(screen.queryByTestId("sidebar-footer-host-daemon")).not.toBeInTheDocument();
    expect(screen.queryByTestId("sidebar-footer-host-connections")).not.toBeInTheDocument();
    web.unmount();

    vi.resetModules();
    vi.doMock("@/lib/platform", () => ({
      isDesktop: true,
      desktopOS: "macos",
      desktop: {
        openExternal: vi.fn(() => Promise.resolve()),
        getCurrentConnection: vi.fn(() => Promise.resolve({ id: "c1", label: "This Mac", baseUrl: "http://127.0.0.1:7777" })),
        listConnections: vi.fn(() =>
          Promise.resolve([
            { id: "c1", label: "This Mac", baseUrl: "http://127.0.0.1:7777" },
            { id: "c2", label: "Studio", baseUrl: "http://studio:7777" },
          ]),
        ),
        selectConnection: vi.fn(() => Promise.resolve({ id: "c2", label: "Studio", baseUrl: "http://studio:7777" })),
      },
    }));
    const { SidebarFooterActions: DesktopFooter } = await import("@/components/sidebar-footer");
    const { SidebarProvider: Provider } = await import("@/components/ui/sidebar");
    const onOpenSettings = vi.fn();
    render(
      <Provider>
        <DesktopFooter onOpenSettings={onOpenSettings} />
      </Provider>,
    );
    openHost();
    fireEvent.click(screen.getByTestId("sidebar-footer-host-manage"));
    expect(onOpenSettings).toHaveBeenLastCalledWith("hosts");
  });

  describe("switching host (desktop)", () => {
    async function desktopFooter(liveRuns: number) {
      const selectConnection = vi.fn(() => Promise.resolve({ id: "c2", label: "Studio", baseUrl: "http://studio:7777" }));
      vi.resetModules();
      vi.doMock("@/lib/platform", () => ({
        isDesktop: true,
        desktopOS: "macos",
        desktop: {
          openExternal: vi.fn(() => Promise.resolve()),
          getCurrentConnection: vi.fn(() => Promise.resolve({ id: "c1", label: "This Mac", baseUrl: "http://127.0.0.1:7777" })),
          listConnections: vi.fn(() =>
            Promise.resolve([
              { id: "c1", label: "This Mac", baseUrl: "http://127.0.0.1:7777" },
              { id: "c2", label: "Studio", baseUrl: "http://studio:7777" },
            ]),
          ),
          selectConnection,
        },
      }));
      const { SidebarFooterActions: DesktopFooter } = await import("@/components/sidebar-footer");
      const { SidebarProvider: Provider } = await import("@/components/ui/sidebar");
      const onOpenSettings = vi.fn();
      render(
        <Provider>
          <DesktopFooter liveRuns={liveRuns} onOpenSettings={onOpenSettings} />
        </Provider>,
      );
      openHost();
      return { selectConnection, onOpenSettings };
    }

    it("lists the current host and the other saved ones; picking another switches the connection", async () => {
      const { selectConnection } = await desktopFooter(0);
      expect(await screen.findByTestId("sidebar-footer-host-switch-c2")).toHaveTextContent("Studio");
      expect(screen.getByTestId("sidebar-footer-host-current")).toHaveTextContent("This Mac");
      expect(screen.queryByTestId("sidebar-footer-host-switch-c1")).not.toBeInTheDocument();
      fireEvent.click(screen.getByTestId("sidebar-footer-host-switch-c2"));
      await waitFor(() => expect(selectConnection).toHaveBeenCalledWith("c2"));
      expect(screen.queryByTestId("sidebar-footer-host-confirm")).not.toBeInTheDocument();
    });

    it("asks first while a run is live; Cancel keeps the connection, Switch changes it", async () => {
      const { selectConnection } = await desktopFooter(2);
      fireEvent.click(await screen.findByTestId("sidebar-footer-host-switch-c2"));
      expect(screen.getByTestId("sidebar-footer-host-confirm")).toHaveTextContent("2 agents are running here");
      expect(selectConnection).not.toHaveBeenCalled();
      fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
      expect(screen.queryByTestId("sidebar-footer-host-confirm")).not.toBeInTheDocument();
      expect(selectConnection).not.toHaveBeenCalled();

      fireEvent.click(screen.getByTestId("sidebar-footer-host-switch-c2"));
      fireEvent.click(screen.getByTestId("sidebar-footer-host-confirm-switch"));
      await waitFor(() => expect(selectConnection).toHaveBeenCalledWith("c2"));
    });

    it("Add host opens Settings > connections", async () => {
      const { onOpenSettings } = await desktopFooter(0);
      fireEvent.click(await screen.findByTestId("sidebar-footer-host-add"));
      expect(onOpenSettings).toHaveBeenLastCalledWith("connections");
    });
  });

  it("help menu items and external links", () => {
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    renderFooter();

    openMenu("sidebar-footer-help");
    fireEvent.click(screen.getByTestId("sidebar-footer-help-shortcuts"));
    expect(runAction).toHaveBeenLastCalledWith("shortcuts.help", null, { source: "menu" });

    openMenu("sidebar-footer-help");
    fireEvent.click(screen.getByTestId("sidebar-footer-help-palette"));
    expect(runAction).toHaveBeenCalledWith("palette.open");

    openMenu("sidebar-footer-help");
    fireEvent.click(screen.getByTestId("sidebar-footer-help-docs"));
    expect(open).toHaveBeenLastCalledWith("https://github.com/spacingmind/smind#readme", "_blank", "noopener,noreferrer");

    openMenu("sidebar-footer-help");
    fireEvent.click(screen.getByTestId("sidebar-footer-help-issue"));
    expect(open).toHaveBeenLastCalledWith(
      "https://github.com/spacingmind/smind/issues/new",
      "_blank",
      "noopener,noreferrer",
    );
  });

  it("theme options in the footer", () => {
    renderFooter();
    openMenu("theme-toggle-trigger");
    for (const id of ["light", "dark", "system"]) {
      expect(screen.getByTestId(`theme-option-${id}`)).toBeInTheDocument();
    }
    expect(screen.getByTestId("theme-option-system")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("theme-option-light")).toHaveAttribute("aria-checked", "false");
  });

  it("collapsed rail footer is a vertical icon-only stack", () => {
    renderFooter();
    const actions = screen.getByTestId("sidebar-footer-actions");
    expect(actions.className).toContain("group-data-[collapsible=icon]:flex-col");
    expect(screen.getByTestId("sidebar-footer-spacer").className).toContain("group-data-[collapsible=icon]:hidden");
    // icon-only: every control is a button whose only content is its svg (names come from aria-label)
    for (const button of within(actions).getAllByRole("button")) {
      expect(button.textContent?.trim()).toBe("");
      expect(button.querySelector("svg")).not.toBeNull();
    }
  });

  it("footer rows slot renders nothing when empty", () => {
    const empty = renderFooter();
    expect(screen.queryByTestId("sidebar-footer-rows")).not.toBeInTheDocument();
    empty.unmount();

    renderFooter({ rows: <div>usage</div> });
    expect(within(screen.getByTestId("sidebar-footer-rows")).getByText("usage")).toBeInTheDocument();
  });

  it("closing a footer menu does not leave its trigger's tooltip open", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    renderFooter();
    openMenu("sidebar-footer-help");
    expect(await screen.findByTestId("sidebar-footer-help-palette")).toBeInTheDocument();
    fireEvent.keyDown(screen.getByTestId("sidebar-footer-help-palette"), { key: "Escape" });
    // Radix hands focus back to the trigger on close, which would open its tooltip.
    screen.getByTestId("sidebar-footer-help").focus();
    expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
    vi.useRealTimers();
  });
});
