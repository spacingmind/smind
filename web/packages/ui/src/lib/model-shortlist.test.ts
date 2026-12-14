import { afterEach, describe, expect, it } from "vitest";

import {
  isModelShortlists,
  readModelShortlists,
  shortlistFor,
  splitByShortlist,
  withModelShownFirst,
  withShortlistReset,
  writeModelShortlists,
  type ModelShortlists,
} from "@/lib/model-shortlist";
import { STORAGE_KEYS } from "@/lib/storage";

const DAEMON_A = "ws://127.0.0.1:7420";
const DAEMON_B = "desktop:remote-1:relay:https://relay.example";

const rows = (...ids: string[]) => ids.map((modelId) => ({ modelId }));

afterEach(() => {
  window.localStorage.clear();
});

describe("model shortlist storage", () => {
  it("reads nothing marked when the key is absent, corrupt or the wrong shape", () => {
    expect(readModelShortlists()).toEqual({});
    window.localStorage.setItem(STORAGE_KEYS.modelShortlist, "{not json");
    expect(readModelShortlists()).toEqual({});
    window.localStorage.setItem(STORAGE_KEYS.modelShortlist, JSON.stringify({ [DAEMON_A]: { claude: "opus" } }));
    expect(readModelShortlists()).toEqual({});
    window.localStorage.setItem(STORAGE_KEYS.modelShortlist, JSON.stringify([["opus"]]));
    expect(readModelShortlists()).toEqual({});
  });

  it("round-trips what was written, and writing nothing marked removes the key", () => {
    const value: ModelShortlists = { [DAEMON_A]: { claude: ["opus", "sonnet"] } };
    writeModelShortlists(value);
    expect(readModelShortlists()).toEqual(value);
    writeModelShortlists({});
    expect(window.localStorage.getItem(STORAGE_KEYS.modelShortlist)).toBeNull();
  });

  it("validates the nested daemon -> provider -> ids shape", () => {
    expect(isModelShortlists({})).toBe(true);
    expect(isModelShortlists({ [DAEMON_A]: { claude: [] } })).toBe(true);
    expect(isModelShortlists({ [DAEMON_A]: { claude: [1] } })).toBe(false);
    expect(isModelShortlists({ [DAEMON_A]: null })).toBe(false);
    expect(isModelShortlists(null)).toBe(false);
  });
});

describe("composer_picker_local_shown_first_selected_model_retained", () => {
  it("marks per daemon and per provider, in the order marked, without touching other scopes", () => {
    let all: ModelShortlists = {};
    all = withModelShownFirst(all, DAEMON_A, "claude", "sonnet", true);
    all = withModelShownFirst(all, DAEMON_A, "claude", "opus", true);
    all = withModelShownFirst(all, DAEMON_A, "glm", "glm-5.3", true);
    expect(shortlistFor(all, DAEMON_A, "claude")).toEqual(["sonnet", "opus"]);
    expect(shortlistFor(all, DAEMON_A, "glm")).toEqual(["glm-5.3"]);
    // Another daemon (or another provider) starts with nothing marked.
    expect(shortlistFor(all, DAEMON_B, "claude")).toEqual([]);
    expect(shortlistFor(all, DAEMON_A, "codex")).toEqual([]);
  });

  it("is idempotent and never marks the provider's default row", () => {
    const once = withModelShownFirst({}, DAEMON_A, "claude", "opus", true);
    expect(withModelShownFirst(once, DAEMON_A, "claude", "opus", true)).toBe(once);
    expect(withModelShownFirst({}, DAEMON_A, "claude", "", true)).toEqual({});
    expect(withModelShownFirst({}, DAEMON_A, "claude", "opus", false)).toEqual({});
  });

  it("unmarking the last model drops the provider and then the daemon", () => {
    let all = withModelShownFirst({}, DAEMON_A, "claude", "opus", true);
    all = withModelShownFirst(all, DAEMON_B, "claude", "opus", true);
    all = withModelShownFirst(all, DAEMON_A, "claude", "opus", false);
    expect(all).toEqual({ [DAEMON_B]: { claude: ["opus"] } });
  });

  it("reset restores the catalog order for one provider of one daemon only", () => {
    let all = withModelShownFirst({}, DAEMON_A, "claude", "opus", true);
    all = withModelShownFirst(all, DAEMON_A, "glm", "glm-5.3", true);
    all = withModelShownFirst(all, DAEMON_B, "claude", "sonnet", true);
    const reset = withShortlistReset(all, DAEMON_A, "claude");
    expect(shortlistFor(reset, DAEMON_A, "claude")).toEqual([]);
    expect(shortlistFor(reset, DAEMON_A, "glm")).toEqual(["glm-5.3"]);
    expect(shortlistFor(reset, DAEMON_B, "claude")).toEqual(["sonnet"]);
    const catalog = rows("", "opus", "sonnet", "haiku");
    expect(splitByShortlist(catalog, shortlistFor(reset, DAEMON_A, "claude"))).toEqual({ first: [], rest: catalog });
  });

  it("splits rows into the marked ones and the rest, both in catalog order", () => {
    const catalog = rows("", "opus", "sonnet", "haiku");
    const { first, rest } = splitByShortlist(catalog, ["haiku", "opus"]);
    expect(first.map((r) => r.modelId)).toEqual(["opus", "haiku"]);
    expect(rest.map((r) => r.modelId)).toEqual(["", "sonnet"]);
  });

  it("with nothing marked the default view is the catalog's own order", () => {
    const catalog = rows("", "opus", "sonnet");
    const { first, rest } = splitByShortlist(catalog, []);
    expect(first).toEqual([]);
    expect(rest).toEqual(catalog);
    expect(rest).not.toBe(catalog);
  });
});

describe("composer_picker_catalog_refresh_and_missing_pinned_model", () => {
  it("a marked id the refreshed catalog no longer lists is kept in storage but shows nothing", () => {
    const all = withModelShownFirst({}, DAEMON_A, "claude", "opus-4", true);
    const refreshed = rows("", "opus-5-5", "sonnet-5-5");
    const { first, rest } = splitByShortlist(refreshed, shortlistFor(all, DAEMON_A, "claude"));
    expect(first).toEqual([]);
    expect(rest).toEqual(refreshed);
    // The mark survives, so the model is shown first again if the catalog brings it back.
    expect(shortlistFor(all, DAEMON_A, "claude")).toEqual(["opus-4"]);
  });

  it("a provider that disappears loses nothing and selects nothing: its marks stay under its id", () => {
    const all = withModelShownFirst({}, DAEMON_A, "glm", "glm-5.3", true);
    writeModelShortlists(all);
    expect(readModelShortlists()).toEqual({ [DAEMON_A]: { glm: ["glm-5.3"] } });
  });
});
