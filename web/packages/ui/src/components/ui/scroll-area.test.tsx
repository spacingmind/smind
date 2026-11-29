import { render } from "@testing-library/react"
import { describe, expect, it } from "vitest"

import { ScrollArea, ScrollBar } from "@/components/ui/scroll-area"

describe("ScrollArea", () => {
  it("scroll_area_keeps_viewport_contract_and_scrollbar_export", () => {
    const { container } = render(
      <ScrollArea className="h-40">
        <div>Scrollable content</div>
      </ScrollArea>
    )

    const root = container.querySelector('[data-slot="scroll-area"]')
    const viewport = container.querySelector('[data-slot="scroll-area-viewport"]')
    expect(root).not.toBeNull()
    expect(viewport).not.toBeNull()
    expect(viewport?.className).toContain("[&>div]:block!")
    expect(viewport?.className).toContain("overflow-auto")
    expect(viewport).toHaveTextContent("Scrollable content")

    const bar = render(<ScrollBar orientation="horizontal" />)
    const scrollbar = bar.container.querySelector('[data-slot="scroll-area-scrollbar"]')
    expect(scrollbar).not.toBeNull()
    expect(scrollbar).toHaveAttribute("data-orientation", "horizontal")
  })
})
