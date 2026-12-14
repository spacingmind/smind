import { act } from "react";
import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { ITheme } from "@xterm/xterm";

import { TerminalPane, type TerminalCreateOptions, type TerminalFont, type TerminalHandle } from "@/components/terminal-pane";
import { BUILT_IN_TERMINAL_THEMES, CODE_FONT_FAMILY } from "@/lib/terminal-appearance";
import type { Task } from "@/lib/types";
import { useFontSizesStore } from "@/stores/font-sizes-store";
import { useTerminalAppearanceStore } from "@/stores/terminal-appearance-store";

const TASK = { ID: 7, WorkspaceID: 1, Title: "Task", Status: "active" } as unknown as Task;

/** Records what the pane hands the emulator: the create options, every theme and every font change. */
class RecordingTerminal implements TerminalHandle {
  themes: ITheme[] = [];
  fonts: TerminalFont[] = [];
  open(): void {}
  onData(): { dispose(): void } {
    return { dispose() {} };
  }
  onResize(): { dispose(): void } {
    return { dispose() {} };
  }
  write(): void {}
  fit(): void {}
  setTheme(theme: ITheme): void {
    this.themes.push(theme);
  }
  setFont(font: TerminalFont): void {
    this.fonts.push(font);
  }
  dispose(): void {}
}

function mount() {
  const term = new RecordingTerminal();
  let options: TerminalCreateOptions | undefined;
  render(
    <TerminalPane
      client={null}
      task={TASK}
      createTerminal={(o) => {
        options = o;
        return term;
      }}
    />,
  );
  return { term, options: () => options };
}

const darkTheme = BUILT_IN_TERMINAL_THEMES.find((t) => t.id === "builtin:dark")!;

describe("TerminalPane appearance (#1159)", () => {
  it("appearance_terminal_follows_code_font: by default the terminal uses the code font at the Code size step", () => {
    act(() => useFontSizesStore.getState().set({ interface: "medium", content: "medium", code: "large" }));
    const { options } = mount();
    expect(options()).toMatchObject({ fontFamily: CODE_FONT_FAMILY, fontSize: 15 });
  });

  it("appearance_terminal_font_independent_of_code: its own family and size, and a live change reaches an open terminal", () => {
    act(() =>
      useTerminalAppearanceStore
        .getState()
        .set({ followCodeFont: false, fontFamily: "JetBrains Mono", fontSize: 16, theme: null }),
    );
    const { term, options } = mount();
    expect(options()).toMatchObject({ fontFamily: `JetBrains Mono, ${CODE_FONT_FAMILY}`, fontSize: 16 });

    // The Code step no longer moves the terminal.
    act(() => useFontSizesStore.getState().set({ interface: "medium", content: "medium", code: "small" }));
    expect(term.fonts.at(-1)).toEqual({ fontFamily: `JetBrains Mono, ${CODE_FONT_FAMILY}`, fontSize: 16 });

    act(() => useTerminalAppearanceStore.getState().set({ ...useTerminalAppearanceStore.getState().value, fontSize: 20 }));
    expect(term.fonts.at(-1)).toEqual({ fontFamily: `JetBrains Mono, ${CODE_FONT_FAMILY}`, fontSize: 20 });
  });

  it("appearance_terminal_theme_select_and_preview: a chosen terminal theme reaches xterm and paints the inset", () => {
    const { term } = mount();
    expect(term.themes.at(-1)?.background).toBe("var(--color-panel)");
    expect(screen.getByTestId("terminal-inset").style.backgroundColor).toBe("");

    act(() => useTerminalAppearanceStore.getState().set({ ...useTerminalAppearanceStore.getState().value, theme: darkTheme }));
    const applied = term.themes.at(-1)!;
    expect(applied.background).not.toBe("var(--color-panel)");
    expect(applied.foreground).not.toBe("var(--color-terminal-fg)");
    expect(screen.getByTestId("terminal-inset").style.backgroundColor).not.toBe("");
  });
});
