import * as React from "react"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Slot } from "@/components/ui/slot"
import { cn } from "@/lib/utils"
import { Icons } from "@/lib/icons"

type Option = { value: string; children: React.ReactNode; disabled?: boolean; textValue?: string }
type SelectState = {
  value: string; open: boolean; disabled?: boolean; options: Option[]
  setValue: (value: string) => void; setOpen: (open: boolean) => void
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
function Select({ children, value: valueProp, defaultValue = "", onValueChange, open: openProp,
  defaultOpen = false, onOpenChange, disabled, name, required, dir,
}: { children?: React.ReactNode; value?: string; defaultValue?: string; onValueChange?: (value: string) => void
  open?: boolean; defaultOpen?: boolean; onOpenChange?: (open: boolean) => void
  disabled?: boolean; name?: string; required?: boolean; dir?: "ltr" | "rtl" }) {
  const [innerValue, setInnerValue] = React.useState(defaultValue)
  const [innerOpen, setInnerOpen] = React.useState(defaultOpen)
  const trigger = React.useRef<HTMLButtonElement | null>(null)
  const focusLast = React.useRef(false)
  const value = valueProp ?? innerValue
  const open = openProp ?? innerOpen
  const options = collectOptions(children)
  const setOpen = (next: boolean) => {
    if (next === open) return
    if (openProp === undefined) setInnerOpen(next)
    onOpenChange?.(next)
  }
  return <Context.Provider value={{ value, open, disabled, options, trigger, focusLast, setOpen,
    setValue: (next) => {
      if (valueProp === undefined) setInnerValue(next)
      if (next !== value) onValueChange?.(next)
      setOpen(false)
      // Radix returned focus to the trigger when a selection closed the list
      // (Astryx leaves it on the unmounting option; jsdom cannot see either).
      if (open) trigger.current?.focus()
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
      if (["ArrowDown", "ArrowUp", " ", "Enter"].includes(e.key)) {
        e.preventDefault()
        ctx.focusLast.current = e.key === "ArrowUp"
        ctx.setOpen(true)
      } else if (!ctx.open && e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) {
        const now = Date.now()
        search.current.text = (now - search.current.time < 500 ? search.current.text : "") + e.key.toLowerCase()
        search.current.time = now
        const options = ctx.options.filter((o) => !o.disabled)
        const index = options.findIndex((o) => o.value === ctx.value)
        const query = /^(.)(\1)*$/.test(search.current.text) ? search.current.text[0] : search.current.text
        const next = [...options.slice(index + 1), ...options.slice(0, index + 1)].find((o) => (o.textValue ?? textOf(o.children)).toLowerCase().startsWith(query))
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
        const target = all.find((el) => el.dataset.value === ctx.value) ?? (ctx.focusLast.current ? all[all.length - 1] : all[0])
        target?.focus()
        return target
      }
      const target = focus()
      // The native popover is still hidden during the marker's layout effect.
      // Focus again after Astryx shows it; jsdom can take focus immediately.
      if (target && document.activeElement !== target) requestAnimationFrame(focus)
    }}>
    <div ref={content} onKeyDown={(e) => {
      onKeyDown?.(e)
      if (e.defaultPrevented) return
      const all = items(); const index = all.indexOf(document.activeElement as HTMLElement)
      let target: HTMLElement | undefined
      if (e.key === "ArrowDown") target = all[Math.min(index + 1, all.length - 1)]
      else if (e.key === "ArrowUp") target = all[Math.max(index - 1, 0)]
      else if (e.key === "Home") target = all[0]
      else if (e.key === "End") target = all[all.length - 1]
      else if (e.key === "Enter" || e.key === " ") { e.preventDefault(); (document.activeElement as HTMLElement)?.click(); return }
      else if (e.key === "Tab") { e.preventDefault(); ctx.setOpen(false); ctx.trigger.current?.focus(); return }
      else if (e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) {
        const now = Date.now(); search.current.text = (now - search.current.time < 500 ? search.current.text : "") + e.key.toLowerCase(); search.current.time = now
        target = [...all.slice(index + 1), ...all.slice(0, index + 1)].find((el) => (el.dataset.textValue ?? "").toLowerCase().startsWith(search.current.text))
      }
      if (target) { e.preventDefault(); target.focus() }
    }}><SelectIsolation />{children}</div>
  </PopoverContent>
}
// Match the modal listbox's accessibility isolation while Astryx owns its layer.
function SelectIsolation() {
  const { setOpen, trigger } = useSelect()
  React.useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.isComposing) return
      event.preventDefault()
      event.stopImmediatePropagation()
      setOpen(false)
      trigger.current?.focus()
    }
    document.addEventListener("keydown", onKey, true)
    return () => document.removeEventListener("keydown", onKey, true)
  }, [setOpen, trigger])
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
