import { render, screen } from "@testing-library/react"
import { describe, expect, it } from "vitest"

import { Separator } from "@/components/ui/separator"

describe("Separator", () => {
  it("separator_renders_decorative_and_semantic_orientations", () => {
    const { container, rerender } = render(<Separator />)
    const sep = container.querySelector('[data-slot="separator"]')
    expect(sep).not.toBeNull()
    expect(sep).toHaveAttribute("role", "none")
    expect(sep).toHaveAttribute("data-orientation", "horizontal")
    expect(sep).not.toHaveAttribute("aria-orientation")
    expect(sep?.className).toContain("bg-border")

    rerender(<Separator decorative={false} orientation="vertical" />)
    const semantic = screen.getByRole("separator")
    expect(semantic).toHaveAttribute("aria-orientation", "vertical")
    expect(semantic).toHaveAttribute("data-orientation", "vertical")
  })
})
