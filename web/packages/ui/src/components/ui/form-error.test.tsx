import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { FormError } from "@/components/ui/form-error";

describe("FormError", () => {
  it("renders nothing for a null message", () => {
    const { container } = render(<FormError message={null} />);
    expect(container).toBeEmptyDOMElement();
  });

  it("renders nothing for an undefined message", () => {
    const { container } = render(<FormError message={undefined} />);
    expect(container).toBeEmptyDOMElement();
  });

  it("renders nothing for an empty-string message", () => {
    const { container } = render(<FormError message="" />);
    expect(container).toBeEmptyDOMElement();
  });

  it("renders the message with role=alert and a testid", () => {
    render(<FormError message="Something failed" testId="form-error" />);
    const el = screen.getByTestId("form-error");
    expect(el).toHaveRole("alert");
    expect(el).toHaveTextContent("Something failed");
  });

  it("silent renders no alert role, and as=span renders a span (for a message inside a label)", () => {
    const { container } = render(<FormError message="Too long" silent as="span" testId="v" />);
    const el = screen.getByTestId("v");
    expect(el.tagName).toBe("SPAN");
    expect(el).not.toHaveAttribute("role");
    expect(container.querySelector("p")).toBeNull();
  });
});
