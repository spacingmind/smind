import { readdirSync, readFileSync, statSync } from "node:fs";
import { join, relative } from "node:path";
import { QueryClient } from "@tanstack/react-query";
import { describe, expect, it } from "vitest";

import { queryKeys } from "@/lib/query-keys";

const SRC = join(__dirname, "..");

function sourceFiles(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) return sourceFiles(path);
    return /\.(ts|tsx)$/.test(name) && !/\.test\.(ts|tsx)$/.test(name) ? [path] : [];
  });
}

describe("query keys", () => {
  it("query keys only come from query-keys.ts", () => {
    const offenders = sourceFiles(SRC)
      .filter((path) => relative(SRC, path) !== join("lib", "query-keys.ts"))
      .filter((path) => /queryKey\s*:\s*\[/.test(readFileSync(path, "utf8")))
      .map((path) => relative(SRC, path));
    expect(offenders).toEqual([]);
  });

  it("is the RPC name plus its params", () => {
    expect(queryKeys.accountList()).toEqual(["account.list"]);
    expect(queryKeys.taskSearchIndex(7)).toEqual(["task.searchIndex", { taskId: 7 }]);
    expect(queryKeys.forgeStatus()).toEqual(["forge.status"]);
    expect(queryKeys.forgeSearch({ taskId: 7 }, "pr", "fix")).toEqual(["forge.search", { taskId: 7, kind: "pr", query: "fix" }]);
    expect(queryKeys.forgeSearch({ workspaceId: 3 }, "issue", "")).toEqual(["forge.search", { workspaceId: 3, kind: "issue", query: "" }]);
    expect(queryKeys.workspaceBranches(3, "fe", 30)).toEqual(["workspace.branches", { workspaceId: 3, query: "fe", limit: 30 }]);
    expect(queryKeys.accountUsage()).toEqual(["account.usage", { cached: true }]);
    expect(queryKeys.providerTest("anthropic")).toEqual(["provider.test", "anthropic"]);
  });

  it("archive keys are the RPC name plus its params, and the partial key prefixes the full one", () => {
    expect(queryKeys.archivePreview(7)).toEqual(["task.archivePreview", { taskId: 7 }]);
    expect(queryKeys.archivedTasks(3)).toEqual(["task.list", { workspaceId: 3, archived: true }]);
    const qc = new QueryClient();
    qc.setQueryData(queryKeys.archivedTasks(3), []);
    qc.setQueryData(queryKeys.archivedTasks(4), []);
    void qc.invalidateQueries({ queryKey: queryKeys.archivedTasksAll() });
    expect(qc.getQueryState(queryKeys.archivedTasks(3))?.isInvalidated).toBe(true);
    expect(qc.getQueryState(queryKeys.archivedTasks(4))?.isInvalidated).toBe(true);
  });

  it("attachment keys are the RPC name plus its params", () => {
    expect(queryKeys.daemonInfo()).toEqual(["daemon.info"]);
    expect(queryKeys.runAttachment("run_1", "2")).toEqual(["run.attachment", { runId: "run_1", id: "2" }]);
  });

  it("policy keys are the RPC name plus its params", () => {
    expect(queryKeys.policyStatus()).toEqual(["policy", "get"]);
    expect(queryKeys.policyAudit()).toEqual(["policy", "audit"]);
  });
});
