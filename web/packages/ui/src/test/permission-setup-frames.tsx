// Browser-only entry for the #1335 frames. No daemon: a fake client answers every call.
// ?step=N opens the wizard on step N (0 preset, 1 mode, 2-9 the eight scopes, 10 floors, 11 summary);
// no step shows the current-values page. The wizard is walked with real clicks by the frame script.
import { createRoot } from "react-dom/client";
import { PermissionSetupSectionForFrames } from "@/components/settings/permission-setup-section";
import { TooltipProvider } from "@/components/ui/tooltip";
import { ThemeProvider } from "@/hooks/use-theme";
import { DaemonQueryProvider } from "@/lib/query/daemon-query-provider";
import { createQueryClient } from "@/lib/query/query-client";
import { FakeUsageDaemon } from "@/test/usage-test-client";
import type { PermissionsView } from "@/lib/types";
import "@/index.css";

const daemon = new FakeUsageDaemon([]);
const originalCall = daemon.client.call.bind(daemon.client);
const sc = (id: string, title: string, covers: string, values: string[], sup: string, ste: string) => ({
  id, title, covers, values, defaults: { supervised: sup, steward: ste }, value: sup, stored: false,
});
const view: PermissionsView = {
  workspaceId: 1, mode: "supervised", preset: "", configured: false, ruleCount: 81,
  presets: [
    { name: "solo", title: "Solo", mode: "supervised", description: "One lead seat works toward your goal and its acceptance criteria and verifies against the contract." },
    { name: "team", title: "Team", mode: "supervised", description: "You are the supervisor: you steer leads and peers, each with its own model and branch." },
    { name: "managed", title: "Managed", mode: "steward", description: "A standing Supervisor plans, dispatches, validates and merges by rule; a Sentinel watches health. The Steward answers in-worktree asks." },
  ],
  scopes: [
    sc("read", "Read", "Read files in the workspace, git status/log/diff/show, gh pr/issue view", ["allow", "ask"], "allow", "allow"),
    sc("write", "Write (worktree)", "Edit or create files in the task worktree, formatters", ["allow", "ask"], "allow", "allow"),
    sc("run", "Run (worktree)", "Tests, builds, linters and package scripts inside the worktree", ["allow", "ask"], "allow", "allow"),
    sc("git-local", "Git (local)", "git add, commit (no amend), branch and switch on the task branch", ["allow", "ask"], "allow", "allow"),
    sc("git-remote", "Git (remote)", "Push the task's own branch (never forced) and open a PR", ["allow", "ask"], "ask", "allow"),
    sc("network", "Network", "curl, wget and other fetches from the network", ["allow", "ask", "deny"], "ask", "ask"),
    sc("packages", "Packages", "go get, bun add, npm install and other dependency changes", ["allow", "ask", "deny"], "ask", "ask"),
    sc("host", "Host / system", "Writes outside the worktree, other worktrees, system tools (sudo, launchctl, kill)", ["ask", "deny"], "ask", "ask"),
  ] as PermissionsView["scopes"],
  floors: [
    { id: "no-add-all", covers: "stage named files, never the whole tree", level: "denied" },
    { id: "no-force-push", covers: "force pushes and ref deletions rewrite shared history", level: "denied" },
    { id: "no-install-state", covers: "the install state, credentials and the daemon are off limits", level: "denied" },
    { id: "no-merge", covers: "merging, tagging and releasing belong to the human", level: "denied" },
    { id: "no-secrets", covers: "secrets and environment dumps must not reach the transcript", level: "denied" },
    { id: "money-infra", covers: "deploys, cloud and container CLIs, releases: the Human decides, in every mode", level: "human-only" },
  ],
  rules: "version: 1\nrules:\n    - id: scope-git-remote-git-push\n      action: allow\n      why: 'Git (remote) scope: allow'\n      match:\n        seats:\n            - lead\n            - peer\n        tool: Bash\n        command:\n            argv0: git\n            subcommand: push\n            args:\n                allow_only:\n                    - origin\n                    - '{taskBranch}'\n                deny_flags:\n                    - -f\n                    - --force\n        paths:\n            within:\n                - '{worktree}'\n",
};
daemon.client.call = (async (method: string, params?: unknown) => {
  if (method === "workspace.list") return [{ ID: 1, Path: "/work/smind", Title: "smind", RoutingPolicy: "", vcs: "git" }];
  if (method === "space.list" || method === "task.list") return [];
  if (method === "workspace.permissions.get") return view;
  if (method === "workspace.permissions.apply") throw new Error("Fixture refuses apply");
  return originalCall(method, params);
}) as typeof daemon.client.call;

createRoot(document.getElementById("root")!).render(
  <ThemeProvider>
    <TooltipProvider>
      <DaemonQueryProvider queryClient={createQueryClient()} client={daemon.client} events={daemon.events}>
        <main className="mx-auto min-h-dvh max-w-2xl bg-background p-4 text-foreground" data-frame-ready>
          <PermissionSetupSectionForFrames />
        </main>
      </DaemonQueryProvider>
    </TooltipProvider>
  </ThemeProvider>,
);
