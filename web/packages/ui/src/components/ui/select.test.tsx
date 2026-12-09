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
  it("select_typeahead_prefix_repeat_space_and_ime", () => {
    const change = vi.fn()
    render(
      <Select defaultValue="a" onValueChange={change}>
        <SelectTrigger aria-label="Choice"><SelectValue /></SelectTrigger>
        <SelectContent>
          <SelectItem value="a">Alpha</SelectItem>
          <SelectItem value="b1">Beta</SelectItem>
          <SelectItem value="b2">Berry</SelectItem>
          <SelectItem value="c1">Charlie</SelectItem>
          <SelectItem value="c2">Cherry</SelectItem>
          <SelectItem value="n1">New task</SelectItem>
          <SelectItem value="n2">New workspace</SelectItem>
        </SelectContent>
      </Select>,
    )
    const trigger = screen.getByRole("combobox")
    // Extending a multi-character prefix stays on Beta instead of skipping to Berry.
    fireEvent.keyDown(trigger, { key: "b" })
    expect(trigger).toHaveTextContent("Beta")
    fireEvent.keyDown(trigger, { key: "e" })
    expect(trigger).toHaveTextContent("Beta")

    // Open list: repeated single letter cycles; multiword space extends buffer without closing; IME Enter is ignored.
    fireEvent.keyDown(trigger, { key: "ArrowDown" })
    const list = screen.getByRole("listbox")
    fireEvent.keyDown(document.activeElement!, { key: "c" })
    expect(document.activeElement).toBe(screen.getByRole("option", { name: "Charlie" }))
    fireEvent.keyDown(document.activeElement!, { key: "c" })
    expect(document.activeElement).toBe(screen.getByRole("option", { name: "Cherry" }))

    // IME composing Enter must not select or close.
    const ime = new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true })
    Object.defineProperty(ime, "isComposing", { value: true })
    document.activeElement!.dispatchEvent(ime)
    expect(screen.getByRole("listbox")).toBe(list)
    expect(change).not.toHaveBeenCalledWith("c2")

    // Multiword typeahead with Space inside an active buffer does not commit.
    vi.useFakeTimers()
    try {
      vi.advanceTimersByTime(600)
      for (const key of ["n", "e", "w", " ", "w"]) {
        fireEvent.keyDown(document.activeElement!, { key })
      }
      expect(screen.getByRole("listbox")).toBe(list)
      expect(document.activeElement).toBe(screen.getByRole("option", { name: "New workspace" }))
    } finally {
      vi.useRealTimers()
    }
  })
  it("select_catalog_updates_replace_labels_and_remove_old_typeahead_options", () => {
    const change = vi.fn()
    const catalog = (next: boolean) => (
      <Select value="default" onValueChange={change}>
        <SelectTrigger aria-label="Mode"><SelectValue /></SelectTrigger>
        <SelectContent>
          <SelectItem value="default">{next ? "Default" : "Always ask"}</SelectItem>
          {next ? <SelectItem value="edit">Accept Edits</SelectItem> : <SelectItem value="plan">Plan mode</SelectItem>}
        </SelectContent>
      </Select>
    )
    const view = render(catalog(false))
    // Populate the runtime registry, then close before switching providers.
    fireEvent.keyDown(screen.getByRole("combobox"), { key: "ArrowDown" })
    fireEvent.click(screen.getByRole("option", { name: "Always ask" }))
    view.rerender(catalog(true))
    const trigger = screen.getByRole("combobox")
    expect(trigger).toHaveTextContent("Default")
    fireEvent.keyDown(trigger, { key: "p" })
    expect(change).not.toHaveBeenCalledWith("plan")
    fireEvent.keyDown(trigger, { key: "ArrowDown" })
    expect(screen.queryByRole("option", { name: "Plan mode" })).not.toBeInTheDocument()
    expect(screen.getByRole("option", { name: "Default" })).toBeInTheDocument()
  })
  it("select_controlled_open_empty_focus_and_wrapped_options", () => {
    const change = vi.fn()
    const view = render(
      <Select open value="c" onValueChange={change}>
        <SelectTrigger aria-label="Wrapped"><SelectValue placeholder="Choose" /></SelectTrigger>
        <SelectContent><Options /></SelectContent>
      </Select>,
    )
    // Component-wrapped <Options /> registers metadata so SelectValue renders "Charlie".
    expect(screen.getByRole("combobox", { hidden: true })).toHaveTextContent("Charlie")
    // Controlled open={true} declining close must not steal focus back to trigger.
    const alpha = screen.getByRole("option", { name: "Alpha" })
    alpha.focus()
    fireEvent.click(alpha)
    expect(change).toHaveBeenCalledWith("a")
    expect(document.activeElement).not.toBe(screen.getByRole("combobox", { hidden: true }))
    view.unmount()

    // Empty/all-disabled list focuses the listbox container instead of leaving focus outside aria-hidden.
    render(
      <Select defaultOpen>
        <SelectTrigger aria-label="Empty"><SelectValue placeholder="None" /></SelectTrigger>
        <SelectContent><SelectItem disabled value="x">Only disabled</SelectItem></SelectContent>
      </Select>,
    )
    const listbox = screen.getByRole("listbox")
    expect(listbox.contains(document.activeElement)).toBe(true)
  })
})
