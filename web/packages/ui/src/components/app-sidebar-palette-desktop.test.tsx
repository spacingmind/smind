import { act } from "react";
import { renderWithClientProp as render } from "@/test/render-with-daemon";
import { afterEach, describe, expect, it, vi } from "vitest";

import { FakeWsClient } from "@/test/fake-ws-client";

// isDesktop is a module-load constant, so each test mocks @/lib/platform
// BEFORE dynamically importing AppSidebar (and everything that shares its
// module graph), the same way app-sidebar-footer.test.tsx's desktop test does.
async function mountDesktopSidebar() {
  vi.resetModules();
  vi.doMock("@/lib/platform", async (importOriginal) => ({
    ...(await importOriginal<typeof import("@/lib/platform")>()),
    isDesktop: true,
    desktopOS: "macos",
    desktop: { openExternal: vi.fn(() => Promise.resolve()) },
  }));
  vi.doMock("@/hooks/use-local-path-actions", () => ({
    useLocalPathActions: () => null,
  }));
  const { AppSidebar } = await import("@/components/app-sidebar");
  const { PaletteProvider, useRegisteredCommands } = await import("@/palette/palette-provider");
  const { SidebarProvider } = await import("@/components/ui/sidebar");

  const client = new FakeWsClient();
  let commands: ReturnType<typeof useRegisteredCommands> = [];
  function Probe() {
    commands = useRegisteredCommands();
    return null;
  }
  render(
    <PaletteProvider>
      <Probe />
      <SidebarProvider>
        <AppSidebar client={client as never} selectedTaskId={null} />
      </SidebarProvider>
    </PaletteProvider>,
  );
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
  return commands;
}

describe("AppSidebar palette entries in a desktop build", () => {
  afterEach(() => {
    vi.resetModules();
    vi.restoreAllMocks();
    vi.doUnmock("@/lib/platform");
    vi.doUnmock("@/hooks/use-local-path-actions");
  });

  it("registers one Settings: Hosts entry in a desktop build, and no separate daemon entries", async () => {
    const commands = await mountDesktopSidebar();
    const byTitle = new Map(commands.map((c) => [c.title, c]));

    expect(byTitle.get("Settings: Hosts")?.group).toBe("Settings");
    expect(byTitle.has("Settings: Daemon server")).toBe(false);
    expect(byTitle.has("Settings: Daemon")).toBe(false);
    expect(byTitle.has("Settings: Profiles")).toBe(true);
    expect(byTitle.has("Settings: Providers")).toBe(true);
  });

  it("Settings: Hosts opens the hosts section", async () => {
    const commands = await mountDesktopSidebar();
    const byTitle = new Map(commands.map((c) => [c.title, c]));
    const listener = vi.fn();
    window.addEventListener("smind:open-settings", listener);
    try {
      byTitle.get("Settings: Hosts")!.run();
      expect(listener).toHaveBeenCalledTimes(1);
      expect((listener.mock.calls[0]![0] as CustomEvent).detail).toEqual({ sectionId: "hosts" });
    } finally {
      window.removeEventListener("smind:open-settings", listener);
    }
  });
});
