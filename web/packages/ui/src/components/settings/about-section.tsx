import { registerSettingsSection, type SettingsSectionContext } from "@/components/settings/settings-registry";
import { SettingsGroup, SettingsRow } from "@/components/settings/settings-layout";
import { Button } from "@/components/ui/button";
import { useConnectedDaemonVersion, versionSkewNote } from "@/hooks/use-connected-daemon-version";
import { pendingUpdate, type AppUpdateController } from "@/lib/app-update";
import { Icons } from "@/lib/icons";
import { desktop, isDesktop } from "@/lib/platform";
import { EM_DASH } from "@/lib/usage-format";

export const RELEASES_URL = "https://github.com/spacingmind/smind/releases";

function formatVersion(version: string | null): string {
  if (!version) return EM_DASH;
  return version.startsWith("v") ? version : `v${version}`;
}

function AppUpdatesGroup({ appUpdate }: { appUpdate: AppUpdateController }) {
  const { state, checkStatus, checkForUpdates, reopen } = appUpdate;
  const available = pendingUpdate(state) ?? (checkStatus.status === "available" ? checkStatus.info : null);
  const checking = checkStatus.status === "checking";
  const downloading = state.stage === "downloading";
  const installing = state.stage === "installing";

  let description: React.ReactNode = "Check for desktop app updates.";
  let control: React.ReactNode = (
    <Button
      type="button"
      variant="outline"
      size="sm"
      data-testid="about-check-updates"
      onClick={checkForUpdates}
      disabled={checking}
    >
      Check
    </Button>
  );

  if (downloading || installing) {
    description = installing ? "Installing update…" : "Downloading update…";
    control = (
      <Button type="button" variant="outline" size="sm" data-testid="about-check-updates" disabled>
        {installing ? "Installing…" : "Downloading…"}
      </Button>
    );
  } else if (checking) {
    description = "Checking…";
    control = (
      <Button type="button" variant="outline" size="sm" data-testid="about-check-updates" disabled>
        Checking…
      </Button>
    );
  } else if (available) {
    description = (
      <span data-testid="about-update-status">
        Update available: {formatVersion(available.version)}
      </span>
    );
    control = (
      <div className="flex items-center gap-2">
        <Button type="button" size="sm" data-testid="about-update-open" onClick={reopen}>
          Update
        </Button>
      </div>
    );
  } else if (checkStatus.status === "upToDate") {
    description = <span data-testid="about-update-status">Up to date</span>;
  } else if (checkStatus.status === "unsupported") {
    description = (
      <span data-testid="about-update-status">
        Automatic updates are not available on this platform.
      </span>
    );
    control = null;
  } else if (checkStatus.status === "error") {
    description = (
      <span role="alert" data-testid="about-update-error" className="text-destructive">
        {checkStatus.message}
      </span>
    );
  }

  return (
    <SettingsGroup title="Updates" testId="about-updates-group">
      <SettingsRow
        label="App updates"
        description={description}
        control={control}
        testId="about-updates-row"
      />
    </SettingsGroup>
  );
}

/**
 * Settings -> About: versions (desktop app + connected daemon, with skew note),
 * desktop app updates (reusing the shell's update controller and dialog), and
 * the GitHub releases link. Web builds show daemon version and links only.
 */
export function AboutSection({ client, appUpdate }: SettingsSectionContext) {
  const versions = useConnectedDaemonVersion(client);
  const skew = versionSkewNote(versions);

  return (
    <div className="flex flex-col gap-6" data-testid="settings-section-about">
      <SettingsGroup title="Versions" testId="about-versions-group">
        {isDesktop && (
          <SettingsRow
            label="App"
            control={
              <span data-testid="about-app-version" className="font-mono text-ui-sm tabular-nums text-foreground">
                {formatVersion(versions.appVersion)}
              </span>
            }
            testId="about-app-version-row"
          />
        )}
        <SettingsRow
          label="Daemon"
          description={
            skew ? (
              <span data-testid="about-version-skew" className="text-warning-text">
                {skew}
              </span>
            ) : undefined
          }
          control={
            <span data-testid="about-daemon-version" className="font-mono text-ui-sm tabular-nums text-foreground">
              {versions.versionUnknown ? "Unknown" : formatVersion(versions.daemonVersion)}
            </span>
          }
          testId="about-daemon-version-row"
        />
      </SettingsGroup>

      {isDesktop && appUpdate && <AppUpdatesGroup appUpdate={appUpdate} />}

      <SettingsGroup title="Release notes" testId="about-links-group">
        <SettingsRow
          label="Changelog & releases"
          description="View release notes and downloads on GitHub."
          control={
            <Button variant="outline" size="sm" asChild>
              <a
                href={RELEASES_URL}
                target="_blank"
                rel="noopener noreferrer"
                data-testid="about-release-notes"
                onClick={(e) => {
                  if (!isDesktop) return;
                  e.preventDefault();
                  void desktop.openExternal(RELEASES_URL).catch(() => {});
                }}
              >
                Release notes
                <Icons.externalLink aria-hidden className="size-3.5" />
              </a>
            </Button>
          }
        />
      </SettingsGroup>
    </div>
  );
}

registerSettingsSection({
  id: "about",
  label: "About",
  description: isDesktop
    ? "Versions, desktop app updates, and release notes."
    : "Connected daemon version and release notes.",
  order: 300,
  icon: <Icons.info aria-hidden className="size-3.5" />,
  render: (ctx) => <AboutSection {...ctx} />,
});
