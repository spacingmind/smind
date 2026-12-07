import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { ForkContext } from "@/components/fork-context";
import type { Chat } from "@/lib/types";

const CHAT: Chat = {
  ID: 10,
  TaskID: 1,
  Title: "Fork",
  Provider: null,
  AgentSession: null,
  CreatedAt: "2024-01-01T00:00:00Z",
  ArchivedAt: null,
  fork: { parentChatId: 9, forkedAtRunId: "run-9", kind: "fork", mode: "native", lossy: false },
};

describe("ForkContext", () => {
  // #1371: only the newest page of the parent's turns is backfilled, so the
  // inherited block offers the next page while any are still unloaded.
  it("offers the next page of inherited turns only while some are unloaded", () => {
    const onLoadEarlier = vi.fn();
    const { rerender } = render(
      <ForkContext chat={CHAT} parentTitle="Parent" inherited={[]} seed={null} loading={false} earlierTurns={3} onLoadEarlier={onLoadEarlier} />,
    );

    fireEvent.click(screen.getByTestId("fork-load-earlier"));
    expect(onLoadEarlier).toHaveBeenCalledTimes(1);

    rerender(<ForkContext chat={CHAT} parentTitle="Parent" inherited={[]} seed={null} loading={false} earlierTurns={0} onLoadEarlier={onLoadEarlier} />);
    expect(screen.queryByTestId("fork-load-earlier")).toBeNull();
  });
});
