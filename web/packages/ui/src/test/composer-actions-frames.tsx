// Browser-only entry for the #1355 frames: the composer action buttons (Send, Stop, Send now), enabled and
// disabled, plus the toolbar row (real attach menu + model picker, composer.tsx's wrapper classes). ?x= sets
// the left offset so the row can land on a half pixel.
import { createRoot } from "react-dom/client";
import { Composer } from "@/components/composer/composer";
import { Toaster } from "@/components/ui/toast";
import { FakeUsageDaemon } from "@/test/usage-test-client";
import { AttachMenu } from "@/components/composer/attach-menu";
import { RunConfigToolbar } from "@/components/composer/run-config-toolbar";
import { Button } from "@/components/ui/button";
import { TooltipProvider } from "@/components/ui/tooltip";
import { ThemeProvider } from "@/hooks/use-theme";
import { COMPOSER_ACTION_BUTTON_CLASS, COMPOSER_TOOLBAR_GAP_CLASS } from "@/lib/composer-shell";
import { Icons } from "@/lib/icons";
import { DaemonQueryProvider } from "@/lib/query/daemon-query-provider";
import { createQueryClient } from "@/lib/query/query-client";
import "@/index.css";

const x = Number(new URLSearchParams(location.search).get("x") ?? "0");
const row = (disabled: boolean) => (
  <div data-testid={disabled ? "row-disabled" : "row-enabled"} className="flex items-center gap-3" style={{ marginLeft: x }}>
    <Button type="button" variant="outline" className={COMPOSER_ACTION_BUTTON_CLASS} disabled={disabled} aria-label="Send now" data-testid="send-now">
      <Icons.sendNow aria-hidden />
    </Button>
    <Button type="button" variant="execute" className={COMPOSER_ACTION_BUTTON_CLASS} disabled={disabled} aria-label="Stop" data-testid="stop">
      <Icons.stop aria-hidden className="fill-current" />
    </Button>
    <Button type="submit" variant="execute" className={COMPOSER_ACTION_BUTTON_CLASS} disabled={disabled} aria-label="Send" data-testid="send">
      <Icons.send aria-hidden />
    </Button>
  </div>
);

const toolbar = (
  <DaemonQueryProvider queryClient={createQueryClient()} client={null} events={null}>
    <RunConfigToolbar
      taskId={1}
      chatId={10}
      profiles={[{ ID: 7, Name: "Agent 7", Provider: "claude-native", PermissionMode: "", AutoAccept: false, ThinkingLevel: "", Notes: "", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z" }]}
      providers={[{ id: "claude-native", label: "Claude Code", defaultMode: "default", modes: [{ id: "default", label: "Always ask" }], models: [{ id: "claude-opus-5-5", label: "Opus 5.5" }] }]}
    >
      <div data-testid="toolbar-row" className={`flex flex-wrap items-center rounded-xl border border-input-border bg-input px-2 pb-2 pt-1 ${COMPOSER_TOOLBAR_GAP_CLASS}`} style={{ marginLeft: x }}>
        <span className="inline-flex"><AttachMenu disabled={false} onPickFiles={() => {}} /></span>
        <div className={`flex flex-wrap items-center ${COMPOSER_TOOLBAR_GAP_CLASS}`}>
          <RunConfigToolbar.ModelPicker showLabel />
        </div>
      </div>
    </RunConfigToolbar>
  </DaemonQueryProvider>
);

// ?view=composer: the real Composer on a chat bound to GLM, with three providers served (#1355 item 10).
const daemon = new FakeUsageDaemon([]);
daemon.providers = {
  providers: [
    { id: "glm", label: "GLM", defaultMode: "default", modes: [{ id: "default", label: "Default" }], models: [{ id: "glm-5.3", label: "GLM 5.3" }] },
    { id: "claude-native", label: "Claude Code", defaultMode: "default", modes: [{ id: "default", label: "Always ask" }], models: [{ id: "claude-opus-5-5", label: "Opus 5.5" }, { id: "claude-sonnet-5-5", label: "Sonnet 5.5" }] },
    { id: "codex", label: "Codex", defaultMode: "default", modes: [{ id: "default", label: "Default" }], models: [{ id: "gpt-5", label: "GPT-5" }] },
  ],
} as never;
const failSend = new URLSearchParams(location.search).get("fail") === "1";
const composerView = (
  <div className="flex h-screen flex-col justify-end">
    <Composer
      client={daemon.client}
      taskId={1}
      chatId={10}
      workspaceId={1}
      isDefaultChat
      boundProvider="glm"
      connected
      runningRunId={null}
      queuedItems={[]}
      onCancelQueued={async () => {}}
      onSubmit={async () => {
        if (failSend) throw new Error("Provider Codex is not signed in");
        throw new Error("Fixture refuses prompt submission");
      }}
      onStop={async () => {}}
    />
  </div>
);
const isComposerView = new URLSearchParams(location.search).get("view") === "composer";

createRoot(document.getElementById("root")!).render(
  <ThemeProvider>
    <TooltipProvider>
      {isComposerView ? (
        <DaemonQueryProvider queryClient={createQueryClient()} client={daemon.client} events={daemon.events}>{composerView}</DaemonQueryProvider>
      ) : (
        <div className="flex flex-col gap-4 bg-background p-6">{row(false)}{row(true)}{toolbar}</div>
      )}
      <Toaster />
    </TooltipProvider>
  </ThemeProvider>,
);
