import { fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "./select"
import { Dialog, DialogContent, DialogTitle } from "./dialog"

function Options() {
  return <><SelectItem value="a">Alpha</SelectItem><SelectItem disabled value="b">Beta</SelectItem><SelectItem value="c" description="A detailed explanation">Charlie</SelectItem></>
}
describe("Select on Astryx", () => {
  it("select_keyboard_selection_and_rich_label", () => {
    const change = vi.fn()
    render(<Select defaultValue="a" onValueChange={change}><SelectTrigger aria-label="Choice"><SelectValue /></SelectTrigger><SelectContent><SelectItem value="a">Alpha</SelectItem><SelectItem disabled value="b">Beta</SelectItem><SelectItem value="c" description="A detailed explanation">Charlie</SelectItem></SelectContent></Select>)
    const trigger = screen.getByRole("combobox")
    expect(trigger).toHaveTextContent("Alpha")
    fireEvent.keyDown(trigger, { key: "ArrowDown" })
    expect(document.activeElement).toBe(screen.getByRole("option", { name: "Alpha" }))
    fireEvent.keyDown(document.activeElement!, { key: "ArrowDown" })
    expect(document.activeElement).toBe(screen.getByRole("option", { name: "Charlie" }))
    fireEvent.keyDown(document.activeElement!, { key: "Home" })
    fireEvent.keyDown(document.activeElement!, { key: "c" })
    expect(document.activeElement).toBe(screen.getByRole("option", { name: "Charlie" }))
    fireEvent.keyDown(document.activeElement!, { key: "Enter" })
    expect(change).toHaveBeenCalledWith("c")
    expect(trigger).toHaveTextContent("Charlie")
    expect(trigger).not.toHaveTextContent("A detailed explanation")
  })
  it("select_controlled_placeholder_and_portal", () => {
    const change = vi.fn()
    const view = render(<Dialog open><DialogContent><DialogTitle>Form</DialogTitle><Select open value="" onValueChange={change}><SelectTrigger><SelectValue placeholder="Choose" /></SelectTrigger><SelectContent><Options /></SelectContent></Select></DialogContent></Dialog>)
    expect(screen.getByRole("combobox", { hidden: true })).toHaveTextContent("Choose")
    const list = screen.getByRole("listbox")
    expect(list.closest('[data-slot="dialog-content"]')).not.toBeNull()
    fireEvent.click(screen.getByRole("option", { name: "Charlie" }))
    expect(change).toHaveBeenCalledWith("c")
    expect(screen.getByRole("combobox", { hidden: true })).toHaveTextContent("Choose")
    view.unmount()
  })
  it("select_trigger_aria_and_live_region_parity", () => {
    const change = vi.fn()
    render(<Select defaultValue="a" onValueChange={change}><SelectTrigger aria-label="Choice"><SelectValue /></SelectTrigger><SelectContent><SelectItem value="a">Alpha</SelectItem><SelectItem value="c">Charlie</SelectItem></SelectContent></Select>)
    const trigger = screen.getByRole("combobox")
    // Combobox semantics the Radix trigger kept: haspopup always, expanded with the open state.
    expect(trigger).toHaveAttribute("aria-haspopup", "listbox")
    expect(trigger).toHaveAttribute("aria-expanded", "false")
    fireEvent.keyDown(trigger, { key: "ArrowDown" })
    const list = screen.getByRole("listbox")
    expect(trigger).toHaveAttribute("aria-expanded", "true")
    // aria-controls names the element that holds the surface, as Radix's did.
    const controlled = document.getElementById(trigger.getAttribute("aria-controls") ?? "")
    expect(controlled).not.toBeNull()
    expect(controlled!.contains(list)).toBe(true)
    // No live region is left on the layer: Radix's Select announced nothing either,
    // and a live node would keep the page visible behind a modal (ADR-0064 W0 finding 5).
    expect(document.querySelectorAll('[aria-live], [role="status"]')).toHaveLength(0)
    fireEvent.keyDown(document.activeElement!, { key: "ArrowDown" })
    fireEvent.keyDown(document.activeElement!, { key: "Enter" })
    expect(change).toHaveBeenCalledWith("c")
    expect(trigger).toHaveTextContent("Charlie")
    expect(trigger).toHaveAttribute("aria-expanded", "false")
    expect(trigger.getAttribute("aria-controls")).toBeNull()
  })
})
