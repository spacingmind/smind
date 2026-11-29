import { fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"

import { useOverlayContainer } from "@/components/ui/overlay-container"
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from "@/components/ui/sheet"

describe("Sheet (Astryx Drawer wrapper)", () => {
  it("sheet_opens_closes_wires_aria_and_returns_focus", () => {
    render(
      <Sheet>
        <SheetTrigger>Open sheet</SheetTrigger>
        <SheetContent>
          <SheetHeader>
            <SheetTitle>Inspector</SheetTitle>
            <SheetDescription>Inspect item details</SheetDescription>
          </SheetHeader>
          <SheetFooter>
            <SheetClose>Done</SheetClose>
          </SheetFooter>
        </SheetContent>
      </Sheet>
    )

    const trigger = screen.getByRole("button", { name: "Open sheet" })
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument()

    trigger.focus()
    fireEvent.click(trigger)

    const dialog = screen.getByRole("dialog", { name: "Inspector" })
    expect(dialog).toBeInTheDocument()
    expect(dialog.tagName).toBe("DIALOG")
    expect(dialog).toHaveAttribute("data-slot", "sheet-content")
    expect(dialog).toHaveAttribute("data-state", "open")
    expect(dialog).toHaveAccessibleDescription("Inspect item details")

    // Escape closes and returns focus to trigger.
    fireEvent.keyDown(window, { key: "Escape" })
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
    expect(document.activeElement).toBe(trigger)
  })

  it("sheet_supports_all_sides_and_keeps_surface_classes", () => {
    for (const side of ["left", "right", "top", "bottom"] as const) {
      const { unmount } = render(
        <Sheet open>
          <SheetContent side={side} className="custom-sheet">
            <SheetTitle>Side {side}</SheetTitle>
            <SheetDescription>Description</SheetDescription>
          </SheetContent>
        </Sheet>
      )

      const dialog = screen.getByRole("dialog")
      expect(dialog).toHaveAttribute("data-side", side)
      expect(dialog.className).toContain("bg-popover")
      expect(dialog.className).toContain("shadow-md")
      expect(dialog.className).toContain("pointer-events-auto")
      expect(dialog.className).toContain("custom-sheet")
      unmount()
    }
  })

  it("sheet_leaves_no_live_region_that_defeats_aria_hidden", () => {
    render(
      <Sheet open>
        <SheetContent>
          <SheetTitle>Live check</SheetTitle>
          <SheetDescription>No live regions allowed</SheetDescription>
          <div aria-live="polite" role="status">
            Announcement
          </div>
        </SheetContent>
      </Sheet>
    )

    const dialog = screen.getByRole("dialog")
    expect(dialog.querySelectorAll('[aria-live], [role="status"]')).toHaveLength(0)
  })

  it("sheet_nested_radix_overlay_portals_into_the_sheet", () => {
    const onContainer = vi.fn()

    function Probe() {
      const container = useOverlayContainer()
      onContainer(container)
      return <span data-testid="probe">{container ? "mounted" : "pending"}</span>
    }

    render(
      <Sheet open>
        <SheetContent>
          <SheetTitle>Container check</SheetTitle>
          <SheetDescription>Provides overlay container</SheetDescription>
          <Probe />
        </SheetContent>
      </Sheet>
    )

    const dialog = screen.getByRole("dialog")
    const overlayRoot = dialog.querySelector('[data-slot="overlay-root"]')
    expect(overlayRoot).not.toBeNull()
    expect(screen.getByTestId("probe")).toHaveTextContent("mounted")
    expect(onContainer).toHaveBeenLastCalledWith(overlayRoot)
  })
})
