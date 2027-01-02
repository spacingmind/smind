import { DictationGroup } from "@/components/settings/dictation-group";
import { ConfigSwitchRow } from "@/components/settings/config-switch-row";
import { SettingsEmptyCard, SettingsGroup } from "@/components/settings/settings-layout";
import { registerSettingsSection, type SettingsSectionContext } from "@/components/settings/settings-registry";
import { SettingsSectionTitle } from "@/components/settings/settings-title";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { LoadingRows } from "@/components/ui/loading-rows";
import { isUnknownMethodError, useToolsList } from "@/hooks/use-tools";
import { daemonSentence } from "@/lib/daemon-sentence";
import { Icons } from "@/lib/icons";

export const TOOLS_SECTION_ID = "tools";
export const TOOLS_SECTION_INTRO = "Everything here is optional and off until you turn it on.";

function messageOf(error: unknown): string {
  return daemonSentence(error instanceof Error ? error.message : String(error));
}

export function ToolsSection(_props: SettingsSectionContext) {
  const query = useToolsList();
  const sets = query.data?.sets ?? null;

  return (
    <div className="flex flex-col gap-6" data-testid="settings-section-tools">
      <section className="flex flex-col gap-2">
        <SettingsSectionTitle title="Tools" />

        {query.isPending && !sets && <LoadingRows rows={4} label="Loading tool sets…" />}

        {query.error && isUnknownMethodError(query.error) && (
          <Alert
            variant="info"
            testId="tools-daemon-too-old"
            title="Daemon update required"
            description="This daemon is too old to list tool sets. Update the daemon to manage them here."
          />
        )}

        {query.error && !isUnknownMethodError(query.error) && (
          <Alert
            variant="error"
            testId="tools-error"
            title="Could not load tool sets"
            description={messageOf(query.error)}
          >
            <Button
              type="button"
              variant="outline"
              size="sm"
              data-testid="tools-retry"
              onClick={() => void query.refetch()}
            >
              <Icons.retry aria-hidden className="size-3.5" /> Retry
            </Button>
          </Alert>
        )}

        {sets !== null && sets.length === 0 && (
          <SettingsEmptyCard
            testId="tools-empty"
            title="No tool sets available"
            description="This daemon did not report any optional tool sets."
          />
        )}

        {sets !== null && sets.length > 0 && (
          <SettingsGroup testId="tools-list">
            {sets.map((set) => (
              <ConfigSwitchRow
                key={set.id}
                configKey={set.key}
                allowDaemonKey
                fallback={{ enabled: set.enabled, restart: set.restart }}
                confirm={set.loosens ? set.confirm : undefined}
                label={set.title}
                description={
                  <>
                    <span>{set.summary}</span>
                    {set.tools.length > 0 && (
                      <span
                        data-testid={`tool-set-tools-${set.id}`}
                        className="mt-1 block font-mono text-ui-xs text-foreground-subtle"
                      >
                        {set.tools.join(", ")}
                      </span>
                    )}
                  </>
                }
                testId={`tool-set-${set.id}`}
              />
            ))}
          </SettingsGroup>
        )}
      </section>

      {sets?.some((s) => s.id === "dictation" && s.enabled) && <DictationGroup />}
    </div>
  );
}

registerSettingsSection({
  id: TOOLS_SECTION_ID,
  label: "Tools",
  groupLabel: "Agents",
  description: TOOLS_SECTION_INTRO,
  order: 179.5,
  icon: <Icons.tool aria-hidden className="size-3.5" />,
  render: (ctx) => <ToolsSection {...ctx} />,
});
