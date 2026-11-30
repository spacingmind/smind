import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { Checkbox } from "@/components/ui/checkbox";

describe("checkbox", () => {
  it("Checkbox toggles and reports checked state", () => {
    const onCheckedChange = vi.fn();
    render(<Checkbox aria-label="Agree" onCheckedChange={onCheckedChange} />);

    const box = screen.getByRole("checkbox", { name: "Agree" });
    expect(box).toHaveAttribute("aria-checked", "false");
    fireEvent.click(box);
    expect(box).toHaveAttribute("aria-checked", "true");
    expect(onCheckedChange).toHaveBeenCalledWith(true);
  });

  it("Checkbox is keyboard operable (Space) and focusable", () => {
    const onCheckedChange = vi.fn();
    render(<Checkbox aria-label="Agree" onCheckedChange={onCheckedChange} />);

    const box = screen.getByRole("checkbox", { name: "Agree" });
    box.focus();
    expect(box).toHaveFocus();
    // jsdom does not synthesize the click a real browser fires when Space
    // activates a <button>, so the keydown and the activation it produces
    // are both dispatched here.
    fireEvent.keyDown(box, { key: " " });
    fireEvent.click(box);
    expect(box).toHaveAttribute("aria-checked", "true");
    expect(onCheckedChange).toHaveBeenCalledWith(true);
  });

  it("Checkbox disabled does not toggle and exposes its hint as title", () => {
    const onCheckedChange = vi.fn();
    render(<Checkbox aria-label="Read" disabled hint="Reading is always allowed" onCheckedChange={onCheckedChange} />);

    const box = screen.getByRole("checkbox", { name: "Read" });
    fireEvent.click(box);
    expect(onCheckedChange).not.toHaveBeenCalled();
    expect(box).toHaveAttribute("aria-checked", "false");
    expect(box).toHaveAttribute("title", "Reading is always allowed");
  });

  it("a label click toggles the checkbox", () => {
    const onCheckedChange = vi.fn();
    render(
      <>
        <Checkbox id="c" onCheckedChange={onCheckedChange} />
        <label htmlFor="c">Allow cleartext</label>
      </>
    );

    fireEvent.click(screen.getByText("Allow cleartext"));
    expect(screen.getByRole("checkbox", { name: "Allow cleartext" })).toHaveAttribute("aria-checked", "true");
    expect(onCheckedChange).toHaveBeenCalledWith(true);
  });

  it("checked and disabled keeps aria-checked true", () => {
    render(<Checkbox aria-label="Read" checked disabled />);
    expect(screen.getByRole("checkbox", { name: "Read" })).toHaveAttribute("aria-checked", "true");
  });
  it("checkbox_toggles_and_keeps_data_state_and_aria_checked", () => {
    const onCheckedChange = vi.fn();
    render(<Checkbox aria-label="Toggle" onCheckedChange={onCheckedChange} />);
    const box = screen.getByRole("checkbox", { name: "Toggle" });
    expect(box).toHaveAttribute("data-slot", "checkbox");
    expect(box).toHaveAttribute("data-state", "unchecked");
    expect(box).toHaveAttribute("aria-checked", "false");
    fireEvent.click(box);
    expect(box).toHaveAttribute("data-state", "checked");
    expect(box).toHaveAttribute("aria-checked", "true");
    fireEvent.click(box);
    expect(box).toHaveAttribute("data-state", "unchecked");
    expect(box).toHaveAttribute("aria-checked", "false");
    expect(onCheckedChange.mock.calls).toEqual([[true], [false]]);
  });

  it("checkbox_indeterminate_reports_mixed", () => {
    const onCheckedChange = vi.fn();
    render(<Checkbox aria-label="Mixed" defaultChecked="indeterminate" onCheckedChange={onCheckedChange} />);
    const box = screen.getByRole("checkbox", { name: "Mixed" });
    expect(box).toHaveAttribute("aria-checked", "mixed");
    expect(box).toHaveAttribute("data-state", "indeterminate");
    expect((box as HTMLInputElement).indeterminate).toBe(true);
    fireEvent.click(box);
    expect(box).toHaveAttribute("data-state", "checked");
    expect(box).toHaveAttribute("aria-checked", "true");
    expect(onCheckedChange).toHaveBeenCalledWith(true);
  });

  it("checkbox_disabled_blocks_and_shows_the_hint_as_title", () => {
    const onCheckedChange = vi.fn();
    render(<Checkbox aria-label="Locked" checked disabled hint="Always allowed" onCheckedChange={onCheckedChange} />);
    const box = screen.getByRole("checkbox", { name: "Locked" });
    expect(box).toBeDisabled();
    expect(box).toHaveAttribute("title", "Always allowed");
    fireEvent.click(box);
    fireEvent.keyDown(box, { key: " " });
    expect(box).toHaveAttribute("aria-checked", "true");
    expect(box).toHaveAttribute("data-state", "checked");
    expect(onCheckedChange).not.toHaveBeenCalled();
  });

  it("checkbox_leaves_no_live_region_that_defeats_aria_hidden", () => {
    const { container, rerender } = render(<Checkbox aria-label="Quiet" />);
    expect(container.querySelector('[aria-live], [role="status"]')).toBeNull();
    // Simulate an Astryx announcement inside the control before the wrapper's
    // layout effect. Idle versions may not emit one, so also exercise removal.
    rerender(<Checkbox aria-label="Quiet" ref={(node) => {
      if (!node) return;
      const region = document.createElement("span");
      region.setAttribute("aria-live", "polite");
      region.setAttribute("role", "status");
      node.parentElement?.append(region);
    }} />);
    expect(container.querySelector('[aria-live], [role="status"]')).toBeNull();
    fireEvent.click(screen.getByRole("checkbox", { name: "Quiet" }));
    expect(container.querySelector('[aria-live], [role="status"]')).toBeNull();
  });

  it("checkbox_label_text_is_rendered_once", () => {
    render(<><Checkbox id="only-label" aria-describedby="help" /><label htmlFor="only-label">Allow action</label><p id="help">Details</p></>);
    expect(screen.getAllByText("Allow action")).toHaveLength(1);
    const box = screen.getByRole("checkbox", { name: "Allow action" });
    expect(box).toHaveAccessibleDescription("Details");
    fireEvent.click(screen.getByText("Allow action"));
    expect(box).toHaveAttribute("aria-checked", "true");
  });

  it("controlled state and native form props survive rerenders", () => {
    const onCheckedChange = vi.fn();
    const { rerender } = render(<Checkbox id="form-box" aria-label="Form" name="permission" value="allow" required checked={false} onCheckedChange={onCheckedChange} />);
    const box = screen.getByRole("checkbox", { name: "Form" });
    expect(box).toHaveAttribute("id", "form-box");
    expect(box).toHaveAttribute("name", "permission");
    expect(box).toHaveAttribute("value", "allow");
    expect(box).toBeRequired();
    fireEvent.click(box);
    expect(onCheckedChange).toHaveBeenCalledWith(true);
    expect(box).toHaveAttribute("aria-checked", "false");
    rerender(<Checkbox aria-label="Form" checked="indeterminate" aria-invalid="true" />);
    expect(box).toHaveAttribute("aria-checked", "mixed");
    expect(box).toHaveAttribute("aria-invalid", "true");
    fireEvent.click(box);
    expect(box).toHaveAttribute("aria-checked", "mixed");
    expect((box as HTMLInputElement).indeterminate).toBe(true);
    rerender(<Checkbox aria-label="Form" checked />);
    expect(box).not.toHaveAttribute("aria-invalid");
    expect(box).toHaveAttribute("aria-checked", "true");
    expect(box).toHaveAttribute("data-state", "checked");
  });

  it("checkbox_indeterminate_draws_a_dash_on_the_primary_fill", () => {
    const { container } = render(<Checkbox checked="indeterminate" aria-label="Mixed" />)
    const box = container.querySelector('span[data-state="indeterminate"]') as HTMLElement
    expect(box).not.toBeNull()
    // The primary fill is applied for the mixed state, as for checked.
    expect(box.className).toContain("data-[state=indeterminate]:bg-primary")
    expect(box.className).toContain("data-[state=indeterminate]:border-primary")
    // A dash (the minus icon), not the check mark, is drawn inside it.
    const icon = box.querySelector("svg.pointer-events-none")
    expect(icon).not.toBeNull()
    expect(icon!.getAttribute("class")).toContain("lucide-minus")
    expect(box.querySelector("svg.pointer-events-none.lucide-check")).toBeNull()
  });
});
