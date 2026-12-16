import { fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { listSettingsSections } from "@/components/settings/settings-registry";
import { memoryAuthorLabel } from "@/components/settings/memory-section";
import type { MemoryEntry } from "@/hooks/use-agent-memory";
import { browserDaemon } from "@/test/browser-test-client";
import { renderWithDaemon } from "@/test/render-with-daemon";

function entry(over: Partial<MemoryEntry> = {}): MemoryEntry {
  return {
    id: 1,
    workspaceId: 1,
    scope: "workspace",
    kind: "fact",
    body: "Run task test before you finish.",
    status: "active",
    version: 1,
    author: "agent:task:7",
    createdAt: new Date(Date.now() - 3_600_000).toISOString(),
    updatedAt: new Date(Date.now() - 3_600_000).toISOString(),
    ...over,
  };
}

/** A fake daemon holding one workspace's memory: memory.list filters it, the Human-only writes change it. */
function renderSection(initial: MemoryEntry[], refuse?: (method: string, params: any) => string | undefined) {
  let entries = [...initial];
  const d = browserDaemon(() => undefined);
  const base = d.client.call.bind(d.client);
  (d.client as any).call = async (method: string, params?: any) => {
    if (!method.startsWith("memory.")) return base(method, params);
    d.calls.push({ method, params });
    const why = refuse?.(method, params);
    if (why) throw new Error(why);
    switch (method) {
      case "memory.list": {
        const words = String(params.query ?? "").toLowerCase().split(/\s+/).filter(Boolean);
        return {
          entries: entries.filter(
            (e) => e.workspaceId === params.workspaceId && e.status === params.status && words.every((w) => e.body.toLowerCase().includes(w)),
          ),
        };
      }
      case "memory.set": {
        if (params.id) {
          const at = entries.findIndex((e) => e.id === params.id);
          const next = { ...entries[at], kind: params.kind, body: params.body, version: entries[at].version + 1, author: "human" };
          entries[at] = next;
          return { entry: next };
        }
        const created = entry({ id: 100 + entries.length, workspaceId: params.workspaceId, kind: params.kind, body: params.body, author: "human" });
        entries = [created, ...entries];
        return { entry: created };
      }
      case "memory.activate": {
        entries = entries.map((e) => (e.id === params.id ? { ...e, status: "active" as const, version: e.version + 1 } : e));
        return { entry: entries.find((e) => e.id === params.id) };
      }
      case "memory.delete":
        entries = entries.filter((e) => e.id !== params.id);
        return { deleted: params.id };
    }
    return undefined;
  };
  const section = listSettingsSections().find((s) => s.id === "memory");
  if (!section) throw new Error("memory section did not register");
  renderWithDaemon(<>{section.render({ client: d.client as never, events: null })}</>, d);
  return { d, entries: () => entries };
}

describe("memory settings", () => {
  it("registers in Agents", () => {
    const s = listSettingsSections().find((x) => x.id === "memory");
    expect(s?.label).toBe("Memory");
    expect(s?.groupLabel).toBe("Agents");
  });

  it("names the author in words", () => {
    expect(memoryAuthorLabel("human")).toBe("You");
    expect(memoryAuthorLabel("agent:task:12")).toBe("An agent (task 12)");
  });

  it("lists the workspace's active entries as plain text, with kind, scope and author", async () => {
    renderSection([entry(), entry({ id: 2, scope: "task", taskId: 9, kind: "open_question", body: "<b>Which</b> port?" })]);
    await waitFor(() => expect(screen.getByTestId("memory-1-body")).toHaveTextContent("Run task test before you finish."));
    expect(screen.getByTestId("memory-1-scope")).toHaveTextContent("Workspace");
    expect(screen.getByTestId("memory-1-meta")).toHaveTextContent("An agent (task 7), version 1");
    expect(screen.getByTestId("memory-2-scope")).toHaveTextContent("Task 9");
    expect(screen.getByTestId("memory-2-kind")).toHaveTextContent("Open question");
    expect(screen.getByTestId("memory-2-body")).toHaveTextContent("<b>Which</b> port?");
    expect(screen.getByTestId("memory-2-body").querySelector("b")).toBeNull();
  });

  it("shows pending entries with a count and approves one at the version reviewed", async () => {
    const { d, entries } = renderSection([entry({ id: 3, kind: "decision", status: "pending", version: 2, body: "Use SQLite." })]);
    await waitFor(() => expect(screen.getByTestId("memory-pending-count")).toHaveTextContent("1"));
    expect(screen.getByTestId("memory-empty-active")).toBeInTheDocument();
    fireEvent.mouseDown(screen.getByTestId("memory-tab-pending"));
    fireEvent.click(screen.getByTestId("memory-tab-pending"));
    await waitFor(() => expect(screen.getByTestId("memory-3-pending")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("memory-3-approve"));
    await waitFor(() => expect(entries()[0].status).toBe("active"));
    expect(d.calls.find((c) => c.method === "memory.activate")?.params).toEqual({ id: 3, version: 2 });
  });

  it("adds an entry to the chosen workspace", async () => {
    const { d } = renderSection([]);
    await waitFor(() => expect(screen.getByTestId("memory-empty-active")).toBeInTheDocument());
    fireEvent.change(screen.getByTestId("memory-add-body"), { target: { value: "Deploys go through staging first." } });
    fireEvent.click(screen.getByTestId("memory-add-save"));
    await waitFor(() => expect(screen.getByTestId("memory-100-body")).toHaveTextContent("Deploys go through staging first."));
    expect(d.calls.find((c) => c.method === "memory.set")?.params).toEqual({ workspaceId: 1, scope: "workspace", kind: "fact", body: "Deploys go through staging first." });
    expect(screen.getByTestId("memory-add-body")).toHaveValue("");
  });

  it("edits with the version it read and shows the daemon's refusal of a stale one", async () => {
    let stale = true;
    const { d } = renderSection([entry({ version: 4 })], (method) => {
      if (method === "memory.set" && stale) {
        stale = false;
        return "memory.set: memory entry changed since you read it";
      }
      return undefined;
    });
    await waitFor(() => expect(screen.getByTestId("memory-1-edit")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("memory-1-edit"));
    fireEvent.change(screen.getByTestId("memory-1-edit-body"), { target: { value: "Run task test and task lint." } });
    fireEvent.click(screen.getByTestId("memory-1-edit-save"));
    await waitFor(() => expect(screen.getByTestId("memory-1-edit-error")).toHaveTextContent("changed since you read it"));
    expect(d.calls.find((c) => c.method === "memory.set")?.params).toMatchObject({ id: 1, version: 4, body: "Run task test and task lint." });
    fireEvent.click(screen.getByTestId("memory-1-edit-save"));
    await waitFor(() => expect(screen.getByTestId("memory-1-body")).toHaveTextContent("Run task test and task lint."));
    expect(screen.getByTestId("memory-1-meta")).toHaveTextContent("You, version 5");
  });

  it("deletes an entry only after the confirm", async () => {
    const { d, entries } = renderSection([entry()]);
    await waitFor(() => expect(screen.getByTestId("memory-1-delete")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("memory-1-delete"));
    expect(d.calls.some((c) => c.method === "memory.delete")).toBe(false);
    fireEvent.click(await screen.findByTestId("memory-delete-confirm"));
    await waitFor(() => expect(entries()).toHaveLength(0));
    await waitFor(() => expect(screen.getByTestId("memory-empty-active")).toBeInTheDocument());
  });

  it("searches with the words typed", async () => {
    const { d } = renderSection([entry(), entry({ id: 2, body: "Staging is at port 8080." })]);
    await waitFor(() => expect(screen.getByTestId("memory-2-body")).toBeInTheDocument());
    fireEvent.change(screen.getByTestId("memory-search"), { target: { value: "port" } });
    await waitFor(() => {
      expect(screen.queryByTestId("memory-1")).toBeNull();
      expect(screen.getByTestId("memory-2")).toBeInTheDocument();
    });
    expect(d.calls.some((c) => c.method === "memory.list" && (c.params as { query?: string }).query === "port")).toBe(true);
  });
});
