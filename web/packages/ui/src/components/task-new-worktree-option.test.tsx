import { act, fireEvent, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { CreateTaskDialog } from "@/components/crud-dialogs";
import { FakeWsClient } from "@/test/fake-ws-client";
import { renderWithClientProp as render } from "@/test/render-with-daemon";
import type { WsClient } from "@/lib/ws-client";

function wsFake(): FakeWsClient & WsClient {
  return new FakeWsClient() as unknown as FakeWsClient & WsClient;
}

const GIT_WS = { ID: 1, Path: "/repo", Title: "Repo", vcs: "git" as const };

describe("CreateTaskDialog worktree option", () => {
  it("sends worktree none when checked", async () => {
    const client = wsFake();
    const onCreated = vi.fn();
    render(<CreateTaskDialog client={client as never} workspace={GIT_WS as never} spaces={[]} open onOpenChange={() => {}} onCreated={onCreated} />);
    fireEvent.change(screen.getByTestId("dialog-new-task-title-input"), { target: { value: "coord" } });
    const cb = screen.getByTestId("dialog-new-task-no-worktree") as HTMLInputElement;
    expect(cb.checked).toBe(false);
    fireEvent.click(cb);
    expect(cb.checked).toBe(true);
    await act(async () => {
      fireEvent.click(screen.getByTestId("dialog-new-task-submit"));
    });
    // find task.create call
    const call = client.calls.find((c) => c.method === "task.create");
    expect(call).toBeTruthy();
    expect((call!.params as { worktree?: string }).worktree).toBe("none");
  });
});
