import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  clampRightPanelWidth,
  RIGHT_PANEL_DEFAULT_WIDTH,
  RIGHT_PANEL_MAX_WIDTH,
  RIGHT_PANEL_MIN_WIDTH,
  rightPanel,
  sanitizePersisted,
  windowKey,
} from "@/lib/right-panel";
import { STORAGE_KEYS } from "@/lib/storage";

function setWindowLabel(label: string | undefined) {
  (window as unknown as { __TAURI_INTERNALS__?: unknown }).__TAURI_INTERNALS__ = label === undefined ? undefined : { metadata: { currentWindow: { label } } };
}

beforeEach(() => {
  window.localStorage.clear();
  setWindowLabel(undefined);
  rightPanel.resetForTests();
});
afterEach(() => {
  setWindowLabel(undefined);
  rightPanel.resetForTests();
  window.localStorage.clear();
});

describe("right panel store", () => {
  it("starts closed on Files at the default width", () => {
    expect(rightPanel.get()).toEqual({ open: false, width: RIGHT_PANEL_DEFAULT_WIDTH, tab: "files", filePath: null });
  });

  it("keys the window by its Tauri label, main on the web", () => {
    expect(windowKey()).toBe("main");
    setWindowLabel("task-2");
    expect(windowKey()).toBe("task-2");
  });

  it("persists open, width and tab per window label, and a second window does not see them", () => {
    rightPanel.show("changes");
    rightPanel.setWidth(500);
    const stored = JSON.parse(window.localStorage.getItem(STORAGE_KEYS.rightPanel)!);
    expect(stored).toEqual({ main: { open: true, width: 500, tab: "changes" } });

    setWindowLabel("task-1");
    rightPanel.resetForTests();
    expect(rightPanel.get().open).toBe(false);
    rightPanel.toggle();
    expect(Object.keys(JSON.parse(window.localStorage.getItem(STORAGE_KEYS.rightPanel)!))).toEqual(["main", "task-1"]);

    setWindowLabel(undefined);
    rightPanel.resetForTests();
    expect(rightPanel.get()).toMatchObject({ open: true, width: 500, tab: "changes" });
  });

  it("never persists the open file", () => {
    rightPanel.openFile("src/a.ts");
    expect(rightPanel.get()).toMatchObject({ open: true, tab: "files", filePath: "src/a.ts" });
    rightPanel.resetForTests();
    expect(rightPanel.get().filePath).toBeNull();
    expect(rightPanel.get().open).toBe(true);
  });

  it("show() and setTab() leave the file view; closeFile() keeps the panel open", () => {
    rightPanel.openFile("a.ts");
    rightPanel.setTab("changes");
    expect(rightPanel.get().filePath).toBeNull();
    rightPanel.openFile("a.ts");
    rightPanel.closeFile();
    expect(rightPanel.get()).toMatchObject({ open: true, filePath: null });
  });

  it("notifies subscribers once per real change", () => {
    let calls = 0;
    const off = rightPanel.subscribe(() => calls++);
    rightPanel.toggle();
    rightPanel.show("files");
    rightPanel.show("files");
    off();
    rightPanel.toggle();
    expect(calls).toBe(1);
  });

  it("caps remembered windows so the map cannot grow without bound", () => {
    for (let i = 0; i < 30; i++) {
      setWindowLabel(`task-${i}`);
      rightPanel.resetForTests();
      rightPanel.toggle();
    }
    expect(Object.keys(JSON.parse(window.localStorage.getItem(STORAGE_KEYS.rightPanel)!))).toHaveLength(20);
  });
});

describe("width and payload hygiene", () => {
  it("clamps to the min and max, and to half the region when it is narrower", () => {
    expect(clampRightPanelWidth(10)).toBe(RIGHT_PANEL_MIN_WIDTH);
    expect(clampRightPanelWidth(5000)).toBe(RIGHT_PANEL_MAX_WIDTH);
    expect(clampRightPanelWidth(700, 1000)).toBe(500);
    expect(clampRightPanelWidth(700, 400)).toBe(RIGHT_PANEL_MIN_WIDTH);
    expect(clampRightPanelWidth(Number.NaN)).toBe(RIGHT_PANEL_DEFAULT_WIDTH);
  });

  it("reads a bad payload as the defaults, keeping only the good fields", () => {
    expect(sanitizePersisted("nope")).toEqual({ open: false, width: RIGHT_PANEL_DEFAULT_WIDTH, tab: "files" });
    expect(sanitizePersisted({ open: "yes", width: "wide", tab: "pr" })).toEqual({ open: false, width: RIGHT_PANEL_DEFAULT_WIDTH, tab: "files" });
    expect(sanitizePersisted({ open: true, width: 9999, tab: "changes" })).toEqual({ open: true, width: RIGHT_PANEL_MAX_WIDTH, tab: "changes" });
    window.localStorage.setItem(STORAGE_KEYS.rightPanel, "{not json");
    rightPanel.resetForTests();
    expect(rightPanel.get().open).toBe(false);
  });
});
