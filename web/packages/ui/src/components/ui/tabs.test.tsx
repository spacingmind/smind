import { fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"

import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"

describe("Tabs", () => {
  it("tabs_switches_panels_with_click_and_arrow_keys", () => {
    const onValueChange = vi.fn()
    render(
      <Tabs defaultValue="one" onValueChange={onValueChange}>
        <TabsList aria-label="Demo tabs">
          <TabsTrigger value="one">One</TabsTrigger>
          <TabsTrigger value="two" disabled>
            Two
          </TabsTrigger>
          <TabsTrigger value="three">Three</TabsTrigger>
        </TabsList>
        <TabsContent value="one">Panel one</TabsContent>
        <TabsContent value="two">Panel two</TabsContent>
        <TabsContent value="three">Panel three</TabsContent>
      </Tabs>
    )

    const tabOne = screen.getByRole("tab", { name: "One" })
    const tabThree = screen.getByRole("tab", { name: "Three" })

    expect(tabOne).toHaveAttribute("aria-selected", "true")
    expect(tabOne).toHaveAttribute("data-state", "active")
    expect(screen.getByRole("tabpanel")).toHaveTextContent("Panel one")

    // ArrowRight skips disabled tabTwo and activates tabThree.
    tabOne.focus()
    fireEvent.keyDown(tabOne, { key: "ArrowRight" })
    expect(document.activeElement).toBe(tabThree)
    expect(tabThree).toHaveAttribute("aria-selected", "true")
    expect(onValueChange).toHaveBeenCalledWith("three")
    expect(screen.getByRole("tabpanel")).toHaveTextContent("Panel three")

    // Home returns to first enabled tab.
    fireEvent.keyDown(tabThree, { key: "Home" })
    expect(document.activeElement).toBe(tabOne)
    expect(tabOne).toHaveAttribute("aria-selected", "true")

    // Click switches to tabThree.
    fireEvent.click(tabThree)
    expect(tabThree).toHaveAttribute("aria-selected", "true")
    expect(screen.getByRole("tabpanel")).toHaveTextContent("Panel three")
  })

  it("tabs_keeps_force_mount_panel_in_dom_when_inactive", () => {
    render(
      <Tabs value="chat">
        <TabsList>
          <TabsTrigger value="chat">Chat</TabsTrigger>
          <TabsTrigger value="terminal">Terminal</TabsTrigger>
        </TabsList>
        <TabsContent value="chat">Chat body</TabsContent>
        <TabsContent value="terminal" forceMount data-testid="terminal-panel">
          Terminal body
        </TabsContent>
      </Tabs>
    )

    const terminalPanel = screen.getByTestId("terminal-panel")
    expect(terminalPanel).toBeInTheDocument()
    expect(terminalPanel).toHaveAttribute("data-state", "inactive")
    expect(terminalPanel).toHaveAttribute("hidden")
  })

  it("tabs_panel_draws_a_visible_keyboard_focus_ring_b11", () => {
    render(
      <Tabs defaultValue="chat">
        <TabsList>
          <TabsTrigger value="chat">Chat</TabsTrigger>
        </TabsList>
        <TabsContent value="chat">Chat body</TabsContent>
      </Tabs>
    )

    const panel = screen.getByRole("tabpanel")
    const classes = panel.className.split(/\s+/)
    // The panel is focusable (tabIndex 0): a keyboard stop with no ring is the B-11 bug. The ring rides on focus-visible
    // so a mouse click on the log never paints it, and it sits inset over the scrolling content.
    expect(panel).toHaveAttribute("tabindex", "0")
    expect(classes).toContain("focus-visible:ring-2")
    expect(classes).toContain("focus-visible:ring-inset")
    expect(classes).not.toContain("outline-none")
  })

  it("tabs_preserves_variants_and_data_attributes", () => {
    const { container } = render(
      <Tabs value="a" orientation="vertical">
        <TabsList variant="flat">
          <TabsTrigger value="a">Alpha</TabsTrigger>
          <TabsTrigger value="b">Beta</TabsTrigger>
        </TabsList>
        <TabsContent value="a">Alpha body</TabsContent>
      </Tabs>
    )

    const root = container.querySelector('[data-slot="tabs"]')
    const list = container.querySelector('[data-slot="tabs-list"]')
    const activeTab = screen.getByRole("tab", { name: "Alpha" })
    const panel = screen.getByRole("tabpanel")

    expect(root).toHaveAttribute("data-orientation", "vertical")
    expect(list).toHaveAttribute("data-variant", "flat")
    expect(list).toHaveAttribute("aria-orientation", "vertical")
    expect(activeTab).toHaveAttribute("data-slot", "tabs-trigger")
    expect(activeTab).toHaveAttribute("data-active", "")
    expect(activeTab.getAttribute("aria-controls")).toBe(panel.id)
    expect(panel.getAttribute("aria-labelledby")).toBe(activeTab.id)
  })
})
