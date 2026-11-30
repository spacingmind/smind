import * as React from "react"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Slot } from "@/components/ui/slot"
import { cn } from "@/lib/utils"
import { Icons } from "@/lib/icons"

type Option = { value: string; children: React.ReactNode; disabled?: boolean; textValue?: string }
type SearchBuf = { text: string; time: number }
type SelectState = {
  value: string; open: boolean; disabled?: boolean; options: Option[]
  setValue: (value: string) => void; setOpen: (open: boolean, returnFocus?: boolean) => void
  registerOption: (option: Option) => void
  trigger: React.RefObject<HTMLButtonElement | null>; focusLast: React.RefObject<boolean>
}
const Context = React.createContext<SelectState | null>(null)
function useSelect() {
  const ctx = React.useContext(Context)
  if (!ctx) throw new Error("Select parts must be inside Select")
  return ctx
}
function textOf(node: React.ReactNode): string {
  if (typeof node === "string" || typeof node === "number") return String(node)
  if (React.isValidElement<{ children?: React.ReactNode }>(node)) return textOf(node.props.children)
  return React.Children.toArray(node).map(textOf).join("")
}
function collectOptions(children: React.ReactNode): Option[] {
  return React.Children.toArray(children).flatMap((child) => {
    if (!React.isValidElement<{ children?: React.ReactNode }>(child)) return []
    return child.type === SelectItem ? [child.props as Option] : collectOptions(child.props.children)
  })
}
function isTypeaheadActive(buf: SearchBuf, now: number) {
  return buf.text.length > 0 && now - buf.time < 500
}
function matchTypeahead<T>(items: T[], currentIndex: number, key: string, buf: SearchBuf, labelOf: (item: T) => string): T | undefined {
  const now = Date.now()
  buf.text = (isTypeaheadActive(buf, now) ? buf.text : "") + key.toLowerCase()
  buf.time = now
  const repeated = buf.text.length > 1 && /^(.)\1+$/.test(buf.text)
  const query = repeated ? buf.text[0] : buf.text
  // Multi-character prefixes keep matching the current item; single-character / repeated presses cycle forward.
  const start = query.length > 1 && currentIndex >= 0 ? currentIndex : currentIndex + 1
  const ordered = [...items.slice(start), ...items.slice(0, start)]
  return ordered.find((item) => labelOf(item).toLowerCase().startsWith(query))
}
function Select({ children, value: valueProp, defaultValue = "", onValueChange, open: openProp,
  defaultOpen = false, onOpenChange, disabled, name, required, dir,
}: { children?: React.ReactNode; value?: string; defaultValue?: string; onValueChange?: (value: string) => void
  open?: boolean; defaultOpen?: boolean; onOpenChange?: (open: boolean) => void
  disabled?: boolean; name?: string; required?: boolean; dir?: "ltr" | "rtl" }) {
  const [innerValue, setInnerValue] = React.useState(defaultValue)
  const [innerOpen, setInnerOpen] = React.useState(defaultOpen)
  const [registered, setRegistered] = React.useState<Map<string, Option>>(() => new Map())
  const trigger = React.useRef<HTMLButtonElement | null>(null)
  const focusLast = React.useRef(false)
  const pendingFocus = React.useRef(false)
  const value = valueProp ?? innerValue
  const open = openProp ?? innerOpen
  const wasOpen = React.useRef(open)
  const jsxOptions = React.useMemo(() => collectOptions(children), [children])
  const options = React.useMemo(() => {
    if (registered.size === 0) return jsxOptions
    const seen = new Set(jsxOptions.map((o) => o.value))
    const merged = [...jsxOptions]
    for (const [k, o] of registered) if (!seen.has(k)) merged.push(o)
    return merged
  }, [jsxOptions, registered])
  const registerOption = React.useCallback((option: Option) => {
    // Declarative options already supply current metadata while the popup is closed.
    // Only component-wrapped options need the runtime registry; caching direct
    // options would retain old provider labels and removed typeahead candidates.
    if (jsxOptions.some((o) => o.value === option.value)) return
    setRegistered((prev) => {
      const cur = prev.get(option.value)
      if (cur && cur.disabled === option.disabled && cur.textValue === option.textValue && textOf(cur.children) === textOf(option.children)) return prev
      const next = new Map(prev)
      next.set(option.value, option)
      return next
    })
  }, [jsxOptions])
  const setOpen = React.useCallback((next: boolean, returnFocus = false) => {
    if (next === open) return
    if (!next && returnFocus) pendingFocus.current = true
    if (openProp === undefined) setInnerOpen(next)
    onOpenChange?.(next)
  }, [open, openProp, onOpenChange])
  // Return focus to the trigger only when `open` actually transitions from true -> false.
  React.useLayoutEffect(() => {
    if (wasOpen.current && !open && pendingFocus.current) {
      pendingFocus.current = false
      trigger.current?.focus()
    } else if (open) {
      pendingFocus.current = false
    }
    wasOpen.current = open
  }, [open])
  return <Context.Provider value={{ value, open, disabled, options, trigger, focusLast, setOpen, registerOption,
    setValue: (next) => {
      if (valueProp === undefined) setInnerValue(next)
      if (next !== value) onValueChange?.(next)
      setOpen(false, open)
    },
  }}>
    <Popover role="listbox" open={open} onOpenChange={setOpen}>
      <div className="contents" dir={dir}>{children}</div>
    </Popover>
    {name && <select aria-hidden tabIndex={-1} className="sr-only" name={name} required={required} disabled={disabled}
      value={value} onChange={(e) => { if (valueProp === undefined) setInnerValue(e.target.value); onValueChange?.(e.target.value) }}>
      <option value="" />{options.map((o) => <option key={o.value} value={o.value} disabled={o.disabled}>{textOf(o.children)}</option>)}
    </select>}
  </Context.Provider>
}
function SelectGroup(props: React.ComponentProps<"div">) { return <div role="group" data-slot="select-group" {...props} /> }
function SelectValue({ placeholder, children, ...props }: React.ComponentProps<"span"> & { placeholder?: React.ReactNode }) {
  const { value, options } = useSelect()
  return <span data-slot="select-value" {...props}>{children ?? (value ? options.find((o) => o.value === value)?.children : placeholder)}</span>
}
function SelectTrigger({ className, children, asChild, ref, onKeyDown, ...props }: React.ComponentProps<"button"> & { asChild?: boolean }) {
  const ctx = useSelect()
  const search = React.useRef({ text: "", time: 0 })
  const Comp = asChild ? Slot.Root : "button"
  return <PopoverTrigger asChild><Comp type="button" role="combobox" aria-expanded={ctx.open} aria-haspopup="listbox"
    disabled={ctx.disabled} data-slot="select-trigger" data-state={ctx.open ? "open" : "closed"}
    data-placeholder={!ctx.value ? "" : undefined}
    {...props} ref={(node: HTMLButtonElement | null) => { ctx.trigger.current = node; if (typeof ref === "function") ref(node); else if (ref) ref.current = node }}
    onKeyDown={(e: React.KeyboardEvent<HTMLButtonElement>) => {
      onKeyDown?.(e)
      if (e.defaultPrevented || e.nativeEvent.isComposing) return
      if (e.key === " " && !ctx.open && isTypeaheadActive(search.current, Date.now())) {
        e.preventDefault()
        const options = ctx.options.filter((o) => !o.disabled)
        const index = options.findIndex((o) => o.value === ctx.value)
        const next = matchTypeahead(options, index, e.key, search.current, (o) => o.textValue ?? textOf(o.children))
        if (next) ctx.setValue(next.value)
      } else if (["ArrowDown", "ArrowUp", " ", "Enter"].includes(e.key)) {
        e.preventDefault()
        ctx.focusLast.current = e.key === "ArrowUp"
        ctx.setOpen(true)
      } else if (!ctx.open && e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) {
        const options = ctx.options.filter((o) => !o.disabled)
        const index = options.findIndex((o) => o.value === ctx.value)
        const next = matchTypeahead(options, index, e.key, search.current, (o) => o.textValue ?? textOf(o.children))
        if (next) ctx.setValue(next.value)
      }
    }}
    className={cn("flex h-8 w-fit items-center justify-between gap-2 rounded-lg border border-input-border bg-input px-2.5 py-1 text-ui-lg whitespace-nowrap transition-colors outline-none placeholder:text-foreground-subtlest hover:border-input-border-hover focus-visible:border-input-border-focused focus-visible:bg-input-focused disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-destructive aria-invalid:ring-destructive/20 md:text-ui-base dark:aria-invalid:ring-destructive/40 [&>span]:line-clamp-1", className)}>
    {children}<Icons.chevronDown className="size-4 opacity-50" />
  </Comp></PopoverTrigger>
}
function SelectContent({ className, children, position: _position = "popper", onKeyDown, ...props }:
  React.ComponentProps<typeof PopoverContent> & { position?: "popper" | "item-aligned" }) {
  const ctx = useSelect()
  const content = React.useRef<HTMLDivElement>(null)
  const search = React.useRef({ text: "", time: 0 })
  const items = () => Array.from(content.current?.querySelectorAll<HTMLElement>('[role="option"]:not([data-disabled])') ?? [])
  return <PopoverContent {...props} role="listbox" data-slot="select-content" align="start"
    className={cn("z-50 max-h-[calc(100dvh-2rem)] w-auto min-w-[8rem] overflow-x-hidden overflow-y-auto rounded-lg border bg-menu p-1 text-foreground shadow-md", className)}
    style={{ minWidth: ctx.trigger.current?.getBoundingClientRect().width, ...props.style }}
    onOpenAutoFocus={(e) => {
      e.preventDefault()
      const focus = () => {
        const all = items()
        const target = all.find((el) => el.dataset.value === ctx.value) ?? (ctx.focusLast.current ? all[all.length - 1] : all[0]) ?? content.current ?? undefined
        target?.focus()
        return target
      }
      const target = focus()
      // The native popover is still hidden during the marker's layout effect.
      // Focus again after Astryx shows it; jsdom can take focus immediately.
      if (target && document.activeElement !== target) requestAnimationFrame(focus)
    }}>
    <div ref={content} tabIndex={-1} className="outline-none" onKeyDown={(e) => {
      onKeyDown?.(e)
      if (e.defaultPrevented || e.nativeEvent.isComposing) return
      const all = items(); const index = all.indexOf(document.activeElement as HTMLElement)
      let target: HTMLElement | undefined
      if (e.key === "ArrowDown") target = all[Math.min(index + 1, all.length - 1)]
      else if (e.key === "ArrowUp") target = all[Math.max(index - 1, 0)]
      else if (e.key === "Home") target = all[0]
      else if (e.key === "End") target = all[all.length - 1]
      else if (e.key === " " && isTypeaheadActive(search.current, Date.now())) {
        e.preventDefault()
        target = matchTypeahead(all, index, e.key, search.current, (el) => el.dataset.textValue ?? "")
      } else if (e.key === "Enter" || e.key === " ") {
        e.preventDefault()
        if (index >= 0) all[index].click()
        return
      } else if (e.key === "Tab") { e.preventDefault(); ctx.setOpen(false, true); return }
      else if (e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) {
        target = matchTypeahead(all, index, e.key, search.current, (el) => el.dataset.textValue ?? "")
      }
      if (target) { e.preventDefault(); target.focus() }
    }}><SelectIsolation />{children}</div>
  </PopoverContent>
}
// Match the modal listbox's accessibility isolation while Astryx owns its layer.
function SelectIsolation() {
  const { setOpen } = useSelect()
  React.useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.isComposing) return
      event.preventDefault()
      event.stopImmediatePropagation()
      setOpen(false, true)
    }
    document.addEventListener("keydown", onKey, true)
    return () => document.removeEventListener("keydown", onKey, true)
  }, [setOpen])
  const marker = React.useRef<HTMLSpanElement>(null)
  React.useLayoutEffect(() => {
    const list = marker.current?.closest("[popover]")
    if (!list) return
    const hidden: Element[] = []
    for (let node: Element = list; node.parentElement; node = node.parentElement) {
      for (const sibling of Array.from(node.parentElement.children)) {
        if (sibling !== node && !sibling.hasAttribute("aria-hidden") && !["SCRIPT", "STYLE"].includes(sibling.tagName)) {
          sibling.setAttribute("aria-hidden", "true")
          hidden.push(sibling)
        }
      }
    }
    return () => hidden.forEach((node) => node.removeAttribute("aria-hidden"))
  }, [])
  return <span ref={marker} hidden />
}
function SelectLabel({ className, ...props }: React.ComponentProps<"div">) {
  return <div data-slot="select-label" className={cn("px-2 py-1.5 text-ui-sm text-muted-foreground", className)} {...props} />
}
function SelectItem({ className, children, icon, description, value, disabled, textValue, onClick, onPointerMove, ...props }:
  React.ComponentProps<"div"> & { value: string; disabled?: boolean; textValue?: string; icon?: React.ReactNode; description?: React.ReactNode }) {
  const ctx = useSelect(); const rich = icon !== undefined || description !== undefined
  const { registerOption } = ctx
  React.useLayoutEffect(() => {
    registerOption({ value, children, disabled, textValue })
  }, [registerOption, value, children, disabled, textValue])
  return <div {...props} role="option" tabIndex={disabled ? undefined : -1} aria-selected={ctx.value === value}
    aria-disabled={disabled || undefined} aria-label={props["aria-label"] ?? (rich ? textOf(children) : undefined)}
    data-slot="select-item" data-value={value} data-text-value={textValue ?? textOf(children)} data-state={ctx.value === value ? "checked" : "unchecked"} data-disabled={disabled ? "" : undefined}
    onClick={(e) => { onClick?.(e); if (!e.defaultPrevented && !disabled) ctx.setValue(value) }}
    onFocus={(e) => { props.onFocus?.(e); e.currentTarget.scrollIntoView({ block: "nearest" }) }}
    onPointerMove={(e) => { onPointerMove?.(e); if (!e.defaultPrevented && !disabled && e.pointerType !== "touch") e.currentTarget.focus() }}
    className={cn("relative flex w-full cursor-default items-center gap-2 rounded-md py-1.5 pr-8 pl-2 text-ui-base outline-hidden select-none focus:bg-menu-hover data-[disabled]:pointer-events-none data-[disabled]:opacity-50 [&>svg]:size-4 [&>svg]:shrink-0", className)}>
    <span className="absolute right-2 flex size-3.5 items-center justify-center">{ctx.value === value && <Icons.check className="size-4" />}</span>
    {rich ? <>{icon}<span className="flex min-w-0 flex-col"><span>{children}</span>{description && <span className="text-ui-sm text-foreground-muted">{description}</span>}</span></> : <span>{children}</span>}
  </div>
}
function SelectScrollUpButton(props: React.ComponentProps<"div">) { return <div data-slot="select-scroll-up-button" {...props} /> }
function SelectScrollDownButton(props: React.ComponentProps<"div">) { return <div data-slot="select-scroll-down-button" {...props} /> }
export { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectScrollDownButton, SelectScrollUpButton, SelectTrigger, SelectValue }
