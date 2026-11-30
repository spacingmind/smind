import { createRef } from "react"
import { fireEvent, render, screen } from "@testing-library/react"
import { expect, it } from "vitest"
import { Slot } from "./slot"
it("slot_composes_handlers_styles_and_refs", () => {
  const calls: string[] = []; const outer = createRef<HTMLElement>(); const inner = createRef<HTMLButtonElement>()
  render(<Slot.Root ref={outer} className="outer" style={{ color: "red", padding: 2 }} onClick={() => calls.push("outer")}><button ref={inner} className="inner" style={{ color: "blue" }} onClick={() => calls.push("inner")}>Act</button></Slot.Root>)
  const button = screen.getByRole("button")
  fireEvent.click(button)
  expect(calls).toEqual(["inner", "outer"])
  expect(outer.current).toBe(button); expect(inner.current).toBe(button)
  expect(button).toHaveClass("outer", "inner"); expect(button.style.color).toBe("blue"); expect(button.style.padding).toBe("2px")
})
it("slot_keeps_parent_handler_when_child_handler_is_undefined", () => {
  const calls: string[] = []
  render(<Slot.Root onClick={() => calls.push("outer")}><button onClick={undefined}>Act</button></Slot.Root>)
  fireEvent.click(screen.getByRole("button")); expect(calls).toEqual(["outer"])
})
