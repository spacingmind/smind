import { afterEach, describe, expect, it } from "vitest";

import { readModelShortlists, withModelShownFirst } from "@/lib/model-shortlist";
import { STORAGE_KEYS } from "@/lib/storage";
import { useModelShortlistStore } from "@/stores/model-shortlist-store";

const DAEMON = "ws://127.0.0.1:7420";

afterEach(() => {
  window.localStorage.clear();
  useModelShortlistStore.getState().reload();
});

describe("useModelShortlistStore", () => {
  it("starts with nothing marked", () => {
    expect(useModelShortlistStore.getState().value).toEqual({});
  });

  it("persists every change through lib/model-shortlist and shares one copy", () => {
    const seen: unknown[] = [];
    const unsubscribe = useModelShortlistStore.subscribe((s) => seen.push(s.value));
    const next = withModelShownFirst(useModelShortlistStore.getState().value, DAEMON, "claude", "opus", true);
    useModelShortlistStore.getState().set(next);
    expect(useModelShortlistStore.getState().value).toEqual({ [DAEMON]: { claude: ["opus"] } });
    expect(readModelShortlists()).toEqual({ [DAEMON]: { claude: ["opus"] } });
    expect(seen).toEqual([{ [DAEMON]: { claude: ["opus"] } }]);
    unsubscribe();
  });

  it("reload picks up a value another tab wrote", () => {
    window.localStorage.setItem(STORAGE_KEYS.modelShortlist, JSON.stringify({ [DAEMON]: { glm: ["glm-5.3"] } }));
    useModelShortlistStore.getState().reload();
    expect(useModelShortlistStore.getState().value).toEqual({ [DAEMON]: { glm: ["glm-5.3"] } });
  });
});
