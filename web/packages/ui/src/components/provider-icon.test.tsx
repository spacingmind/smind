import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { ProfileGlyph, ProfileIcon, ProviderIcon } from "@/components/provider-icon";
import { Icons } from "@/lib/icons";
import { useProviderFamilies } from "@/stores/provider-families-store";

/** The brand-mark families (issue 1088): each renders its own single-path SVG, distinct from every other mark. */
const BRAND_FAMILIES = ["claude-native", "codex-native", "glm", "kimi", "opencode", "copilot", "cline", "cursor"] as const;

const markPath = (provider: string) =>
  render(<ProviderIcon provider={provider} />).container.querySelector('[data-testid="provider-glyph"] path')?.getAttribute("d");

describe("provider-icon", () => {
  it.each(["claude-native", "codex-native", "something-unknown"])("renders an aria-hidden svg for %s", (provider) => {
    const { container } = render(<ProviderIcon provider={provider} />);
    const svg = container.querySelector("svg");
    expect(svg).not.toBeNull();
    expect(svg).toHaveAttribute("aria-hidden", "true");
  });

  it("every brand family wears its own distinct logo path, never a fallback", () => {
    const paths = BRAND_FAMILIES.map((id) => markPath(id));
    for (const [id, d] of BRAND_FAMILIES.map((id, i) => [id, paths[i]] as const)) {
      expect(d, `${id} renders a brand mark path`).toBeTruthy();
    }
    expect(new Set(paths).size).toBe(BRAND_FAMILIES.length);
    // Each is a real drawn mark, not the generic glyph in disguise.
    const generic = render(<Icons.providerGeneric aria-hidden size={16} />).container.querySelector("path")?.getAttribute("d");
    for (const d of paths) expect(d).not.toBe(generic);
  });

  it("the Z.AI mark (GLM) keeps its own 30x30 viewBox; the others draw in 24x24", () => {
    const viewBox = (provider: string) =>
      render(<ProviderIcon provider={provider} />).container.querySelector('[data-testid="provider-glyph"]')?.getAttribute("viewBox");
    expect(viewBox("glm")).toBe("0 0 30 30");
    for (const id of ["claude-native", "codex-native", "kimi", "opencode", "copilot", "cline", "cursor"]) {
      expect(viewBox(id)).toBe("0 0 24 24");
    }
  });

  it("agent-mark families (no logo) render an aria-hidden monogram chip instead of the agent glyph", () => {
    for (const provider of ["goose", "antigravity", "omp", "mistral-vibe"]) {
      const { container } = render(<ProviderIcon provider={provider} />);
      const chip = container.querySelector('[data-testid="provider-glyph"]');
      expect(chip).not.toBeNull();
      expect(chip?.tagName).toBe("SPAN");
      expect(chip).toHaveAttribute("aria-hidden", "true");
      expect(chip?.textContent).toMatch(/^[A-Z]$/);
      expect(container.querySelector("svg")).toBeNull();
    }
  });

  it("goose renders a G monogram, an unknown id the generic glyph, claude still the brand mark, glm now the Z.AI logo", () => {
    const { container } = render(<ProviderIcon provider="goose" size={16} />);
    const chip = container.querySelector('[data-testid="provider-glyph"]') as HTMLElement;
    expect(chip.tagName).toBe("SPAN");
    expect(chip).toHaveTextContent("G");
    expect(chip.className).toContain("rounded-md");
    expect(chip.style.width).toBe("16px");
    const unknown = render(<ProviderIcon provider="acme-agent" size={16} />).container.innerHTML.replace(/ data-testid="[^"]*"/, "");
    const generic = render(<Icons.providerGeneric aria-hidden size={16} />).container.innerHTML;
    expect(unknown).toBe(generic);
    const mark = (provider: string) => render(<ProviderIcon provider={provider} />).container.querySelector("path")?.getAttribute("d");
    expect(mark("claude-native")).toBe(mark("anthropic"));
    expect(mark("glm")).toBeTruthy();
    expect(mark("glm")).not.toBe(mark("claude-native"));
  });

  it("uses distinct marks for claude, codex and the fallback", () => {
    const sig = (p: string) => render(<ProviderIcon provider={p} />).container.innerHTML;
    expect(sig("claude-native")).not.toBe(sig("codex-native"));
    expect(sig("glm")).not.toBe(sig("claude-native"));
  });

  it("maps both id vocabularies to the same family mark", () => {
    const sig = (p: string) => render(<ProviderIcon provider={p} />).container.innerHTML;
    expect(sig("anthropic")).toBe(sig("claude-native"));
    expect(sig("openai")).toBe(sig("codex-native"));
  });

  it("renders the agent fallback for unknown providers and the usage fallback on demand", () => {
    const sig = (p: string, fallback?: "agent" | "usage") =>
      render(<ProviderIcon provider={p} fallback={fallback} />).container.innerHTML;
    expect(sig("kimi")).not.toBe(sig("something-unknown"));
    expect(sig("xai", "usage")).not.toBe(sig("xai"));
    expect(sig("anthropic", "usage")).toBe(sig("claude-native", "usage"));
  });

  it("honours size and renders the profile icon", () => {
    const { container } = render(<ProfileIcon size={20} />);
    expect(container.querySelector("svg")).toHaveAttribute("width", "20");
  });

  it("an ACP agent that names a family keeps that family's mark", () => {
    const mark = (provider: string) => render(<ProviderIcon provider={provider} />).container.querySelector("path")?.getAttribute("d");
    expect(mark("claude-code-acp")).toBe(mark("claude-native"));
    expect(mark("codex-acp")).toBe(mark("codex-native"));
    expect(mark("gemini-acp")).not.toBe(mark("claude-native"));
  });

  it("renders the generic provider icon from the registry for an id nothing describes", () => {
    const generic = render(<Icons.providerGeneric aria-hidden size={16} />).container.innerHTML;
    const unknown = render(<ProviderIcon provider="acme-agent" size={16} />).container.innerHTML;
    expect(unknown.replace(/ data-testid="[^"]*"/, "")).toBe(generic);
  });

  it("built-ins keep distinct marks: claude, codex, the Z.AI square and the Kimi logo, never the generic one", () => {
    const html = (p: string) => render(<ProviderIcon provider={p} size={16} />).container.innerHTML.replace(/ data-testid="[^"]*"/, "");
    const generic = render(<Icons.providerGeneric aria-hidden size={16} />).container.innerHTML;
    const agent = render(<Icons.agent aria-hidden size={16} />).container.innerHTML;
    expect(new Set([html("claude-native"), html("codex-native"), html("glm"), html("kimi")]).size).toBe(4);
    expect(html("glm")).not.toBe(html("kimi"));
    expect(html("glm")).not.toBe(agent);
    for (const id of ["claude-native", "codex-native", "glm", "kimi"]) expect(html(id)).not.toBe(generic);
    for (const id of ["acme-agent", "my-custom-acp"]) expect(html(id)).toBe(generic);
  });

  // TestIcons_NewACPProvidersRegistered
  it("new ACP providers wear their family mark: a logo where one exists, the monogram initial otherwise, never the generic one", () => {
    const html = (p: string) => render(<ProviderIcon provider={p} size={16} />).container.innerHTML.replace(/ data-testid="[^"]*"/, "");
    const generic = render(<Icons.providerGeneric aria-hidden size={16} />).container.innerHTML;
    // Logos (issue 1088): OpenCode, Copilot, Cline, Cursor draw their own svg.
    for (const id of ["opencode", "copilot", "cline", "cursor"]) {
      expect(html(id)).toContain("<svg");
      expect(html(id)).not.toBe(generic);
      expect(html(id)).not.toBe(html("zzz-unknown"));
    }
    // No canonical mark at 16px (yet): Goose, Antigravity, Oh My Pi and Mistral Vibe keep the initial chip.
    const initials: Record<string, string> = { goose: "G", antigravity: "A", omp: "O", "mistral-vibe": "M" };
    for (const [id, letter] of Object.entries(initials)) {
      expect(html(id)).toContain(`>${letter}<`);
      expect(html(id)).not.toBe(generic);
      expect(html(id)).not.toBe(html("zzz-unknown"));
    }
  });

  it("an instance of glm wears glm's logo, not the generic one", () => {
    const html = (p: string) => render(<ProviderIcon provider={p} size={16} />).container.innerHTML;
    useProviderFamilies.getState().setFromCatalog([{ id: "glm-work", extends: "glm", custom: true }]);
    try {
      expect(html("glm-work")).toBe(html("glm"));
      expect(html("glm-work")).toContain("<svg");
    } finally {
      useProviderFamilies.getState().setFromCatalog([]);
    }
  });

  it("an instance with an unrelated id wears the mark of the provider it extends", () => {
    const mark = (provider: string) => render(<ProviderIcon provider={provider} />).container.querySelector("path")?.getAttribute("d");
    expect(mark("work")).not.toBe(mark("claude-native"));
    useProviderFamilies.getState().setFromCatalog([{ id: "work", extends: "claude-native", custom: true }]);
    try {
      expect(mark("work")).toBe(mark("claude-native"));
    } finally {
      useProviderFamilies.getState().setFromCatalog([]);
    }
  });
});

describe("ProfileGlyph (issue 1130)", () => {
  it("shows the profile's initials on a shape chosen from its id, hidden from assistive tech", () => {
    const glyph = render(<ProfileGlyph name="Quick Fixes" id="7" />).getByTestId("profile-glyph");
    expect(glyph).toHaveTextContent("QF");
    expect(glyph).toHaveAttribute("aria-hidden");
    expect(["square", "circle"]).toContain(glyph.getAttribute("data-shape"));
  });

  it("tells two profiles with different names apart without colour", () => {
    const a = render(<ProfileGlyph name="Reviewer" id="1" testId="a" />).getByTestId("a");
    const b = render(<ProfileGlyph name="Coder" id="2" testId="b" />).getByTestId("b");
    expect(a.textContent).not.toBe(b.textContent);
    expect(a.getAttribute("style")).not.toContain("color");
  });

  it("is the same for the same profile wherever it renders", () => {
    const a = render(<ProfileGlyph name="Reviewer" id="1" testId="a" />).getByTestId("a");
    const b = render(<ProfileGlyph name="Reviewer" id="1" testId="b" />).getByTestId("b");
    expect(a.outerHTML.replace('"a"', "")).toBe(b.outerHTML.replace('"b"', ""));
  });

  it("falls back to the generic profile mark for a name with no letter or digit", () => {
    const { container } = render(<ProfileGlyph name="🚀" id="1" />);
    expect(container.querySelector("svg")).not.toBeNull();
    expect(container.textContent).toBe("");
  });
});
