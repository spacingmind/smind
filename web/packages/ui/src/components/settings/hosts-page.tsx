import { ConnectionsSection } from "@/components/settings/connections-section";
import { DaemonSettingsBody } from "@/components/settings/daemon-section";
import { HostsSection } from "@/components/settings/hosts-section";
import { registerSettingsSection, type SettingsSectionContext } from "@/components/settings/settings-registry";
import { Icons } from "@/lib/icons";
import { isDesktop } from "@/lib/platform";

/**
 * Settings -> Hosts: everything about where sMind runs, on one page. In order: the daemons this app can connect to
 * (desktop only), the daemon this app is connected to now, and the other hosts paired with it (fleet). Each part
 * carries an anchor (`settings-anchor-<old id>`) so a deep link to the old Daemon server, Daemon or Hosts sections
 * lands on its part.
 */
export function HostsPage(ctx: SettingsSectionContext) {
  return (
    <div className="flex flex-col gap-10" data-testid="settings-section-hosts-page">
      {isDesktop && (
        <div id="settings-anchor-connections" className="scroll-mt-4">
          <ConnectionsSection />
        </div>
      )}
      <div id="settings-anchor-daemon" className="scroll-mt-4">
        <DaemonSettingsBody showSetup={false} />
      </div>
      <div id="settings-anchor-hosts" className="scroll-mt-4">
        <HostsSection {...ctx} />
      </div>
    </div>
  );
}

registerSettingsSection({
  id: "hosts",
  aliases: ["connections", "daemon"],
  label: "Hosts",
  description: isDesktop
    ? "The daemons this app connects to, the one it is on now, and the hosts paired with it."
    : "The daemon you are connected to and the hosts paired with it.",
  order: 140,
  icon: <Icons.host aria-hidden className="size-3.5" />,
  render: (ctx) => <HostsPage {...ctx} />,
});
