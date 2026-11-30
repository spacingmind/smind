import * as React from "react"
import { Switch as AstryxSwitch } from "@astryxdesign/core/Switch"

import { cn } from "@/lib/utils"

// Astryx Switch (Wave 0) renders the control. It is a controlled field
// (`value: boolean`, `label` required) whose role=switch element is a native
// checkbox <input>, so this wrapper:
//   - keeps the Radix prop names (checked/defaultChecked/onCheckedChange/
//     disabled/name/required/aria-label/aria-labelledby) and tracks its own
//     state when uncontrolled,
//   - hides the Astryx label and uses aria-label as the accessible name,
//   - mirrors aria-checked and data-state (checked|unchecked) onto the input
//     (Astryx only sets the native `checked`), keeping Radix's DOM contract.
// Astryx disables with aria-disabled (still focusable) instead of `disabled`.
type SwitchProps = React.ComponentProps<"button"> & { checked?: boolean; defaultChecked?: boolean; onCheckedChange?: (checked: boolean) => void; required?: boolean }

function Switch({
  className,
  checked,
  defaultChecked,
  onCheckedChange,
  disabled,
  name,
  required,
  id,
  value: _value,
  ref,
  "aria-labelledby": ariaLabelledBy,
  ...restAll
}: SwitchProps) {
  // Radix put every data-*/aria-* prop (data-testid, aria-describedby, ...) on
  // the role=switch element. Astryx sends rest props to the field wrapper, so
  // those are applied to the input instead; the rest stays on the wrapper.
  const forwarded: Record<string, unknown> = {}
  const rest: Record<string, unknown> = {}
  for (const [k, v] of Object.entries(restAll)) {
    if (k.startsWith("data-") || k.startsWith("aria-")) forwarded[k] = v
    else rest[k] = v
  }
  const [inner, setInner] = React.useState(!!defaultChecked)
  const controlled = checked !== undefined
  const on = controlled ? !!checked : inner
  const inputRef = React.useRef<HTMLInputElement | null>(null)

  React.useLayoutEffect(() => {
    const el = inputRef.current
    if (!el) return
    el.setAttribute("data-slot", "switch") // the role=switch element, as with Radix
    // Astryx's sm switch is 32x20; the previous look was a 36x20 track (16px thumb), primary
    // when on and input-border when off. Utilities win over Astryx's layers, so the look
    // holds whatever order they load in (the hidden native input must also stay invisible).
    el.classList.add("w-9", "h-5", "opacity-0")
    const track = el.nextElementSibling as HTMLElement | null
    if (track) {
      track.classList.add("w-9", "h-5", "p-0.5", "transition-colors")
      track.classList.toggle("bg-primary", on)
      track.classList.toggle("bg-input-border", !on)
    }
    el.setAttribute("aria-checked", String(on))
    el.setAttribute("data-state", on ? "checked" : "unchecked")
    if (id) el.id = id
    // Astryx disables with aria-disabled only; mirror Radix's native attribute.
    el.disabled = !!disabled
    for (const [k, v] of Object.entries(forwarded)) {
      if (v === undefined || v === false || v === null) el.removeAttribute(k)
      else el.setAttribute(k, String(v))
    }
  })

  const setRef = React.useCallback(
    (node: HTMLInputElement | null) => {
      inputRef.current = node
      if (typeof ref === "function") ref(node as unknown as HTMLButtonElement)
      else if (ref) (ref as React.RefObject<unknown>).current = node
    },
    [ref]
  )

  return (
    <AstryxSwitch
      {...(rest as object)}
      ref={setRef}
      data-state={on ? "checked" : "unchecked"}
      label={"\u00a0"} // empty label: its text would duplicate the visible one; aria-label is forwarded to the input
      isLabelHidden
      size="sm"
      aria-labelledby={ariaLabelledBy}
      value={on}
      isDisabled={disabled}
      isRequired={required}
      htmlName={name}
      onChange={(next) => {
        if (!controlled) setInner(next)
        onCheckedChange?.(next)
      }}
      className={cn("peer", className)}
    />
  )
}

export { Switch }
