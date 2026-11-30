import * as React from "react"
import { CheckboxInput } from "@astryxdesign/core/CheckboxInput"

import { Icons } from "@/lib/icons"
import { cn } from "@/lib/utils"

// Astryx is controlled and requires a rendered label. Keep Radix's props,
// track uncontrolled state, and use a blank hidden label so the caller's
// aria-label or associated <label> remains the only name.
// The control is now a native input, rather than Radix's button. Attributes
// queried by callers stay together on that input; className styles its box.
function Checkbox({
  className,
  hint,
  disabled,
  checked,
  defaultChecked,
  onCheckedChange,
  name,
  value,
  required,
  ref,
  ...props
}: Omit<React.ComponentProps<"button">, "checked" | "defaultChecked" | "onChange"> & { checked?: boolean | "indeterminate"; defaultChecked?: boolean | "indeterminate"; onCheckedChange?: (checked: boolean | "indeterminate") => void; required?: boolean } & { hint?: string }) {
  const [inner, setInner] = React.useState<boolean | "indeterminate">(defaultChecked ?? false)
  const controlled = checked !== undefined
  const current = controlled ? checked : inner
  const state = current === "indeterminate" ? "indeterminate" : current ? "checked" : "unchecked"
  const rootRef = React.useRef<HTMLSpanElement>(null)
  const inputRef = React.useRef<HTMLInputElement>(null)
  const previousAria = React.useRef<string[]>([])
  const setRef = React.useCallback((node: HTMLInputElement | null) => {
    inputRef.current = node
    // Preserve the public Radix ref type, as in the Switch wrapper.
    if (typeof ref === "function") ref(node as unknown as HTMLButtonElement)
    else if (ref) (ref as React.RefObject<unknown>).current = node
  }, [ref])

  React.useLayoutEffect(() => {
    const input = inputRef.current
    if (input) {
      input.disabled = !!disabled // Astryx otherwise uses only aria-disabled.
      input.name = name ?? ""
      input.value = String(value ?? "on") // Astryx's value prop represents checked state.
      // Astryx derives some aria attributes itself; caller-provided metadata
      // keeps Radix's pass-through semantics (checked always reflects state).
      for (const key of previousAria.current) {
        if (!(key in props)) input.removeAttribute(key)
      }
      previousAria.current = []
      for (const [key, val] of Object.entries(props)) {
        if (key.startsWith("aria-") && key !== "aria-checked") {
          previousAria.current.push(key)
          if (val == null) input.removeAttribute(key)
          else input.setAttribute(key, String(val))
        }
      }
    }
    // Even idle Astryx indicators may contain live announcements. Radix's
    // hideOthers leaves any ancestor of a live region visible behind a modal.
    rootRef.current?.querySelectorAll('[aria-live], [role="status"]').forEach((node) => {
      node.removeAttribute("aria-live")
      if (node.getAttribute("role") === "status") node.setAttribute("role", "presentation")
    })
  })

  return (
    <span
      ref={rootRef}
      data-state={state}
      data-disabled={disabled ? "" : undefined}
      className={cn(
        // Utilities outrank Astryx layers. Draw our 16px box and Icons.check,
        // hiding Astryx's indicator, focus ring and transient press overlay.
        "peer relative inline-flex size-4 shrink-0 items-center justify-center rounded-md border border-input-border bg-background text-primary-foreground transition-colors outline-none hover:border-input-border-hover has-[:focus-visible]:ring-3 has-[:focus-visible]:ring-ring/50 data-[disabled]:cursor-not-allowed data-[disabled]:opacity-50 data-[state=checked]:border-primary data-[state=checked]:bg-primary data-[state=indeterminate]:border-primary data-[state=indeterminate]:bg-primary",
        className
      )}
    >
      <CheckboxInput
        {...(props as object)}
        ref={setRef}
        data-slot="checkbox"
        data-state={state}
        role="checkbox"
        aria-checked={current === "indeterminate" ? "mixed" : current}
        {...({ title: disabled ? hint : props.title } as object)}
        label={"\u00a0"}
        isLabelHidden
        size="sm"
        value={current}
        isDisabled={disabled}
        isRequired={required}
        htmlName={name}
        className="absolute inset-0 [&>div]:size-full [&>div>div:first-child]:size-full [&>div>div:first-child]:after:hidden [&_input]:inset-0 [&_input]:m-0 [&_input]:size-full [&_input]:min-h-0 [&_input]:min-w-0 [&_input]:transform-none [&_input]:opacity-0 [&_input+span]:hidden"
        onChange={(next, event) => {
          if (disabled) return
          if (!controlled) setInner(next)
          onCheckedChange?.(next)
          // A native click clears mixed immediately. Controlled callers may
          // keep mixed; restore it until their next checked prop commits.
          if (controlled) event.currentTarget.indeterminate = current === "indeterminate"
        }}
      />
      {/* A mixed box shows a dash on the primary fill, like a checked one shows its check (before this, an indeterminate box was drawn
          with the check in the primary-foreground colour on the page background: invisible). */}
      {current === "indeterminate" ? (
        <Icons.dash aria-hidden className="pointer-events-none size-3" />
      ) : (
        current !== false && <Icons.check aria-hidden className="pointer-events-none size-3" />
      )}
    </span>
  )
}

export { Checkbox }
