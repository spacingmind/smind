import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { Button } from "@/components/ui/button";
import { Icons } from "@/lib/icons";

import { AttachMenu } from "@/components/composer/attach-menu";
import { COMPOSER_ACTION_BUTTON_CLASS, COMPOSER_CARD_CLASS, COMPOSER_TOOLBAR_CONTROL_FOCUS_CLASS, COMPOSER_TOOLBAR_GAP_CLASS } from "@/lib/composer-shell";

describe("composer shell classes", () => {
  it("card and send classes are shared constants", () => {
    expect(COMPOSER_CARD_CLASS).toContain("rounded-2xl");
    expect(COMPOSER_CARD_CLASS).toContain("border-input-border");
    expect(COMPOSER_ACTION_BUTTON_CLASS).toContain("rounded-lg");
    expect(COMPOSER_ACTION_BUTTON_CLASS).toContain("md:size-8");
  });

  it("action buttons carry no padding, so the 16px icon is not squeezed into a 12px content box (#1355)", () => {
    expect(COMPOSER_ACTION_BUTTON_CLASS.split(/\s+/)).toContain("p-0");
  });

  it("a Send button built from the class has zero padding after class merge and the icon fits its box (#1355)", () => {
    render(
      <Button type="submit" aria-label="Send" className={COMPOSER_ACTION_BUTTON_CLASS}>
        <Icons.send aria-hidden />
      </Button>,
    );
    const btn = screen.getByRole("button", { name: "Send" });
    const classes = btn.className.split(/\s+/);
    // tailwind-merge must have dropped the default size's px-2.5 in favour of p-0.
    expect(classes).toContain("p-0");
    expect(classes).not.toContain("px-2.5");
  });

  it("the Attach button has no padding either, so the paperclip is centred (#1355)", () => {
    render(<AttachMenu disabled={false} onPickFiles={() => {}} />);
    const classes = screen.getByTestId("composer-attach-button").className.split(/\s+/);
    expect(classes).toContain("p-0");
    expect(classes).not.toContain("px-2.5");
  });

  it("the toolbar gap does not depend on a (pointer: fine) media query (#1355)", () => {
    expect(COMPOSER_TOOLBAR_GAP_CLASS).toBe("gap-0 sm:gap-1");
    expect(COMPOSER_TOOLBAR_GAP_CLASS).not.toContain("pointer-fine");
  });

  it("the zero gap below sm is paired with an inset focus ring, and the Attach button uses it (#1355)", () => {
    expect(COMPOSER_TOOLBAR_CONTROL_FOCUS_CLASS).toBe("max-sm:focus-visible:ring-inset");
    render(<AttachMenu disabled={false} onPickFiles={() => {}} />);
    expect(screen.getByTestId("composer-attach-button").className).toContain("max-sm:focus-visible:ring-inset");
  });
});
