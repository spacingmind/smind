import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { useUnreadTasks } from "@/hooks/use-unread-tasks";
import type { TaskAttention } from "@/hooks/use-task-attention";
import { writeUnreadTasks } from "@/lib/sidebar-preferences";

/** jsdom's document.hidden is a plain (non-configurable by default) getter -- redefine it per test, same helper use-attention-notifications.test.ts uses. */
function setDocumentHidden(hidden: boolean) {
  Object.defineProperty(document, "hidden", { value: hidden, configurable: true });
}

afterEach(() => {
  window.localStorage.clear();
  setDocumentHidden(false);
});

describe("useUnreadTasks", () => {
  it("markUnread sets a task unread even with no attention reason", () => {
    const { result } = renderHook(() => useUnreadTasks(new Map() as TaskAttention, null, null));

    act(() => {
      result.current.markUnread(9);
    });

    expect(result.current.unread.has(9)).toBe(true);
  });

  it("persists unread state across a remount", () => {
    const { result, rerender, unmount } = renderHook(
      ({ attention }: { attention: TaskAttention }) => useUnreadTasks(attention, null, null),
      { initialProps: { attention: new Map() as TaskAttention } },
    );
    act(() => {
      rerender({ attention: new Map([[7, new Set(["error"])]]) });
    });
    expect(result.current.unread.has(7)).toBe(true);
    unmount();

    const { result: second } = renderHook(() => useUnreadTasks(new Map() as TaskAttention, null, null));
    expect(second.current.unread.has(7)).toBe(true);
  });

  it("does not re-add a task to unread once it's been read, even if the same reason is still present", () => {
    const { result, rerender } = renderHook(
      ({ attention, selectedTaskId }: { attention: TaskAttention; selectedTaskId: number | null }) =>
        useUnreadTasks(attention, selectedTaskId, null),
      { initialProps: { attention: new Map() as TaskAttention, selectedTaskId: null as number | null } },
    );

    act(() => {
      rerender({ attention: new Map([[1, new Set(["error"])]]), selectedTaskId: null });
    });
    expect(result.current.unread.has(1)).toBe(true);

    act(() => {
      rerender({ attention: new Map([[1, new Set(["error"])]]), selectedTaskId: 1 });
    });
    expect(result.current.unread.has(1)).toBe(false);

    act(() => {
      rerender({ attention: new Map([[1, new Set(["error"])]]), selectedTaskId: null });
    });
    expect(result.current.unread.has(1)).toBe(false);
  });

  describe("pruning against the live task list (review fix)", () => {
    it("an archived unread task drops out of the count once the live task list loads without it", () => {
      writeUnreadTasks(new Set([42]));
      const { result, rerender } = renderHook(
        ({ liveTaskIds }: { liveTaskIds: ReadonlySet<number> | null }) =>
          useUnreadTasks(new Map() as TaskAttention, null, liveTaskIds),
        { initialProps: { liveTaskIds: null as ReadonlySet<number> | null } },
      );
      expect(result.current.unread.has(42)).toBe(true);

      act(() => {
        rerender({ liveTaskIds: new Set([1, 2, 3]) });
      });

      expect(result.current.unread.has(42)).toBe(false);
    });
  });
});
