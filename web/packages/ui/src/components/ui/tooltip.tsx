"use client"

import * as React from "react"
import { createPortal } from "react-dom"
import { Slot } from "@/components/ui/slot"
import { Tooltip as AstryxTooltip } from "@astryxdesign/core/Tooltip"

import { cn } from "@/lib/utils"

type Side = "top" | "right" | "bottom" | "left"
type Align = "start" | "center" | "end"

const PLACEMENT = { top: "above", bottom: "below", left: "start", right: "end" } as const

interface TooltipProviderValue {
  delayDuration: number
}
// Only one tooltip is open at a time (Radix's Provider did this): opening one closes the other.
let closeActiveTooltip: (() => void) | null = null

const ProviderContext = React.createContext<TooltipProviderValue>({ delayDuration: 0 })

interface TooltipContextValue {
  open: boolean
  setOpen: (next: boolean) => void
  /** Open after the delay (hover); focus opens at once. */
  scheduleOpen: () => void
  cancelOpen: () => void
  triggerRef: React.RefObject<HTMLElement | null>
  setTrigger: (node: HTMLElement | null) => void
  contentId: string
}
const TooltipContext = React.createContext<TooltipContextValue | null>(null)

function useTooltipContext(name: string): TooltipContextValue {
  const ctx = React.useContext(TooltipContext)
  if (!ctx) throw new Error(`${name} must be used within <Tooltip>`)
  return ctx
}

function TooltipProvider({
  delayDuration = 0,
  children,
}: {
  delayDuration?: number
  skipDelayDuration?: number
  disableHoverableContent?: boolean
  children?: React.ReactNode
}) {
  const value = React.useMemo(() => ({ delayDuration }), [delayDuration])
  return <ProviderContext.Provider value={value}>{children}</ProviderContext.Provider>
}

type TooltipProps = {
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  delayDuration?: number
  children?: React.ReactNode
}

/**
 * Compound API kept from Radix. The Astryx Tooltip renders only the surface
 * (positioning, top layer, Escape) while this root owns the open state, so a
 * controlled `open` with a grace window (useMenuTooltip) works: Astryx's own
 * controlled mode never opens on hover. The Astryx tooltip is mounted only
 * while open, so closed tooltips leave no hidden description copy in the DOM.
 */
function Tooltip({ open: openProp, defaultOpen = false, onOpenChange, delayDuration, children }: TooltipProps) {
  const provider = React.useContext(ProviderContext)
  const delay = delayDuration ?? provider.delayDuration
  const [inner, setInner] = React.useState(defaultOpen)
  const controlled = openProp !== undefined
  const open = controlled ? openProp : inner
  const triggerRef = React.useRef<HTMLElement | null>(null)
  const timer = React.useRef<ReturnType<typeof setTimeout> | null>(null)
  const latest = React.useRef({ open, controlled, onOpenChange })
  latest.current = { open, controlled, onOpenChange }
  const contentId = React.useId()
  const closeSelf = React.useRef<(() => void) | null>(null)
  React.useEffect(
    () => () => {
      if (closeActiveTooltip === closeSelf.current) closeActiveTooltip = null
    },
    []
  )

  const setOpen = React.useCallback((next: boolean) => {
    const cur = latest.current
    if (next === cur.open) return
    const self = (closeSelf.current ??= () => setOpen(false))
    if (next) {
      const prev = closeActiveTooltip
      closeActiveTooltip = self
      if (prev && prev !== self) prev()
    } else if (closeActiveTooltip === self) {
      closeActiveTooltip = null
    }
    // Updated now, not at the next render: a pointerdown that follows a pointerenter in the same tick (a click right
    // after a hover, which is what a test or a fast user does) must see the tooltip as open, or its close is skipped
    // and the tooltip stays open over the screen the click just opened.
    cur.open = next
    if (!cur.controlled) setInner(next)
    cur.onOpenChange?.(next)
  }, [])
  const cancelOpen = React.useCallback(() => {
    if (timer.current) clearTimeout(timer.current)
    timer.current = null
  }, [])
  const scheduleOpen = React.useCallback(() => {
    cancelOpen()
    if (delay <= 0) return setOpen(true)
    timer.current = setTimeout(() => {
      timer.current = null
      setOpen(true)
    }, delay)
  }, [cancelOpen, delay, setOpen])
  React.useEffect(() => cancelOpen, [cancelOpen])
  // Escape closes it (Astryx also handles this as the top-most layer; this
  // covers environments without the layer stack and keeps the Radix contract).
  React.useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false)
    }
    document.addEventListener("keydown", onKey)
    return () => document.removeEventListener("keydown", onKey)
  }, [open, setOpen])
  const setTrigger = React.useCallback((node: HTMLElement | null) => {
    triggerRef.current = node
  }, [])

  const value = React.useMemo(
    () => ({ open, setOpen, scheduleOpen, cancelOpen, triggerRef, setTrigger, contentId }),
    [open, setOpen, scheduleOpen, cancelOpen, setTrigger, contentId]
  )
  return <TooltipContext.Provider value={value}>{children}</TooltipContext.Provider>
}

function composeRefs<T>(...refs: Array<React.Ref<T> | undefined>) {
  return (node: T | null) => {
    for (const r of refs) {
      if (typeof r === "function") r(node)
      else if (r) (r as React.RefObject<T | null>).current = node
    }
  }
}

function TooltipTrigger({
  asChild = false,
  ref,
  onPointerEnter,
  onPointerLeave,
  onPointerDown,
  onFocus,
  onBlur,
  onClick,
  ...props
}: React.ComponentProps<"button"> & { asChild?: boolean }) {
  const ctx = useTooltipContext("TooltipTrigger")
  const { open, setOpen, scheduleOpen, cancelOpen, setTrigger, contentId } = ctx
  const pointerFocus = React.useRef(false)
  const nodeRef = React.useRef<HTMLElement | null>(null)

  // aria-describedby is set on the element, not as a prop: the Astryx Tooltip
  // also merges into and restores this attribute while it is mounted.
  React.useEffect(() => {
    const el = nodeRef.current
    if (!el) return
    const tokens = (el.getAttribute("aria-describedby") ?? "").split(/\s+/).filter((t) => t && t !== contentId)
    if (open) tokens.push(contentId)
    if (tokens.length) el.setAttribute("aria-describedby", tokens.join(" "))
    else el.removeAttribute("aria-describedby")
  }, [open, contentId])

  const Comp = asChild ? Slot.Root : "button"
  return (
    <Comp
      data-slot="tooltip-trigger"
      data-state={open ? "delayed-open" : "closed"}
      {...(asChild ? {} : { type: "button" })}
      {...props}
      ref={composeRefs<HTMLElement>(ref as React.Ref<HTMLElement>, setTrigger, nodeRef)}
      onPointerEnter={(e: React.PointerEvent<HTMLButtonElement>) => {
        onPointerEnter?.(e)
        if (e.pointerType !== "touch") scheduleOpen()
      }}
      onPointerLeave={(e: React.PointerEvent<HTMLButtonElement>) => {
        onPointerLeave?.(e)
        cancelOpen()
        setOpen(false)
      }}
      onPointerDown={(e: React.PointerEvent<HTMLButtonElement>) => {
        onPointerDown?.(e)
        pointerFocus.current = true
        cancelOpen()
        setOpen(false)
      }}
      onFocus={(e: React.FocusEvent<HTMLButtonElement>) => {
        onFocus?.(e)
        // A focus that follows a pointer press does not open it.
        if (pointerFocus.current) return
        cancelOpen()
        setOpen(true)
      }}
      onBlur={(e: React.FocusEvent<HTMLButtonElement>) => {
        onBlur?.(e)
        pointerFocus.current = false
        cancelOpen()
        setOpen(false)
      }}
      onClick={(e: React.MouseEvent<HTMLButtonElement>) => {
        onClick?.(e)
        cancelOpen()
        setOpen(false)
      }}
    />
  )
}

/** How long after a menu closes a focus-opened tooltip on its trigger is ignored. */
const MENU_CLOSE_TOOLTIP_GRACE_MS = 400

/**
 * For an icon button that is both a tooltip trigger and a menu/popover
 * trigger: Radix returns focus to the trigger when the menu closes, and a
 * tooltip trigger opens on focus, so without this the tooltip pops up after
 * every menu selection and stays until blur. Spread `tooltip` on <Tooltip>
 * and call `onMenuOpenChange` from the menu root's `onOpenChange`: opening
 * the menu hides the tooltip, and a tooltip open requested right after the
 * menu closed is dropped (hovering the trigger later opens it normally).
 */
function useMenuTooltip() {
  const [open, setOpen] = React.useState(false)
  const closedAt = React.useRef(0)
  return {
    tooltip: {
      open,
      onOpenChange: (next: boolean) => {
        if (next && Date.now() - closedAt.current < MENU_CLOSE_TOOLTIP_GRACE_MS) return
        setOpen(next)
      },
    },
    onMenuOpenChange: (menuOpen: boolean) => {
      if (menuOpen) setOpen(false)
      else closedAt.current = Date.now()
    },
  }
}

const SURFACE_CLASSES =
  "z-50 pointer-events-none inline-flex w-fit max-w-xs items-center gap-1.5 rounded-md bg-foreground px-3 py-1.5 text-ui-sm leading-[1.5]! text-background has-data-[slot=kbd]:pr-1.5 **:data-[slot=kbd]:relative **:data-[slot=kbd]:isolate **:data-[slot=kbd]:z-50 **:data-[slot=kbd]:rounded-sm data-open:animate-in data-open:fade-in-0 data-open:zoom-in-95 data-[side=bottom]:slide-in-from-top-2 data-[side=left]:slide-in-from-right-2 data-[side=right]:slide-in-from-left-2 data-[side=top]:slide-in-from-bottom-2"

type TooltipContentProps = Omit<React.ComponentProps<"div">, "ref"> & {
  side?: Side
  sideOffset?: number
  align?: Align
  alignOffset?: number
  hideWhenDetached?: boolean
  avoidCollisions?: boolean
  arrowPadding?: number
  collisionPadding?: number
  sticky?: "partial" | "always"
}

/**
 * The Astryx surface is painted by Astryx (inverse fill, radius, padding) and
 * takes no className, so the old Tailwind classes are put on it (and on the
 * data-* attributes) from inside its content: utilities win over its layers.
 * sideOffset and the Radix arrow cannot be expressed and are dropped.
 */
function TooltipContent({
  className,
  side = "top",
  sideOffset: _sideOffset,
  align = "center",
  children,
  alignOffset: _a,
  hideWhenDetached: _h,
  avoidCollisions: _v,
  arrowPadding: _p,
  collisionPadding: _c,
  sticky: _s,
  ...props
}: TooltipContentProps) {
  const { open, setOpen, triggerRef, contentId } = useTooltipContext("TooltipContent")
  // SidebarMenuButton passes `hidden` to turn the tooltip off (expanded sidebar).
  if (!open || (props as { hidden?: boolean }).hidden) return null
  // Portaled to <body> like the Radix content was: Astryx renders its layer in place, and a
  // layer mounted inside the transcript changes its DOM on every hover (autoscroll and
  // hover groups there then flip the pointer on and off the trigger, a render loop).
  return createPortal(
    <AstryxTooltip
      anchorRef={triggerRef as React.RefObject<HTMLElement | null>}
      content={
        <SurfaceMarker id={contentId} anchor={triggerRef.current} side={side} className={cn(SURFACE_CLASSES, className)} extra={props}>
          {children}
        </SurfaceMarker>
      }
      placement={PLACEMENT[side]}
      alignment={align}
      delay={0}
      isOpen
      onOpenChange={(next) => {
        if (!next) setOpen(false)
      }}
    />,
    document.body
  )
}

function inScrollContainer(el: HTMLElement | null): boolean {
  for (let n = el?.parentElement; n && n !== document.body; n = n.parentElement) {
    const cs = getComputedStyle(n)
    if (/(auto|scroll)/.test(cs.overflowY + cs.overflowX)) return true
  }
  return false
}

function SurfaceMarker({
  id,
  anchor,
  side,
  className,
  extra,
  children,
}: {
  id: string
  anchor: HTMLElement | null
  side: Side
  className: string
  extra: Record<string, unknown>
  children: React.ReactNode
}) {
  const ref = React.useRef<HTMLSpanElement>(null)
  const applied = React.useRef<string[]>([])
  const { style, ...attrs } = extra as { style?: React.CSSProperties } & Record<string, unknown>
  React.useLayoutEffect(() => {
    const inner = ref.current
    const surface = inner?.closest<HTMLElement>("[popover]")
    if (!inner || !surface) return
    const next = className.split(/\s+/).filter(Boolean)
    surface.classList.remove(...applied.current.filter((c) => !next.includes(c)))
    surface.classList.add(...next)
    applied.current = next
    surface.dataset.slot = "tooltip-content"
    surface.dataset.state = "delayed-open"
    surface.dataset.open = ""
    surface.dataset.side = side
    // The Astryx content box paints its own padding and width: let the
    // surface's classes lay the content out instead.
    if (inner.parentElement && inner.parentElement !== surface) inner.parentElement.style.display = "contents"
    // Chromium 131 (the e2e browser) crashes the renderer when a popover anchored to an element
    // inside a scroll container re-evaluates its try-fallbacks while that container scrolls
    // (a message action button in the transcript). Such anchors keep their placement fixed.
    if (inScrollContainer(anchor)) surface.style.setProperty("position-try-fallbacks", "none")
    if (style) Object.assign(surface.style, style)
    for (const [k, v] of Object.entries(attrs)) {
      if (typeof v === "string" || typeof v === "number") surface.setAttribute(k, String(v))
    }
    // Astryx may leave a hidden aria-live / status region: Radix's hideOthers
    // never hides a node that holds one, so drop it.
    surface.querySelectorAll('[aria-live], [role="status"]').forEach((n) => {
      n.removeAttribute("aria-live")
      if (n.getAttribute("role") === "status") n.setAttribute("role", "presentation")
    })
  })
  return (
    <span ref={ref} id={id} className="contents">
      {children}
    </span>
  )
}

export { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger, useMenuTooltip }
