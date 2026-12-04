import * as React from "react"
import { createPortal } from "react-dom"
import { Slot } from "@/components/ui/slot"
import { Popover as AstryxPopover } from "@astryxdesign/core/Popover"

import { OverlayContainerProvider, useOverlayContainer } from "@/components/ui/overlay-container"
import { hasTransformedAncestor, positionLayerFromRect } from "@/components/ui/overlay-position"
import { cn } from "@/lib/utils"

type Side = "top" | "right" | "bottom" | "left"
type Align = "start" | "center" | "end"

const PLACEMENT = { top: "above", bottom: "below", left: "start", right: "end" } as const

/** The button Astryx's sibling-mode anchor looks for and wires as the trigger. */
const BUTTON_SELECTOR = "button, [role='button']"

const SURFACE_CLASSES =
  "z-50 w-72 rounded-md border bg-popover p-3 text-popover-foreground shadow-md outline-hidden pointer-events-auto data-[side=bottom]:slide-in-from-top-2 data-[side=left]:slide-in-from-right-2 data-[side=right]:slide-in-from-left-2 data-[side=top]:slide-in-from-bottom-2 data-closed:animate-out data-closed:fade-out-0 data-closed:zoom-out-95 data-open:animate-in data-open:fade-in-0 data-open:zoom-in-95"

/**
 * Bounds the exit-animation wait. A layer whose exit animation never fires
 * `animationend` (jsdom, a `display:none` surface) still unmounts.
 */
const EXIT_ANIMATION_MS = 200

const FOCUSABLE_SELECTOR =
  "button:not(:disabled), [href], input:not(:disabled), select:not(:disabled), textarea:not(:disabled), [tabindex]:not([tabindex='-1'])"

/**
 * The layer's lifecycle, driven by `open`:
 * - "closed": nothing rendered (Radix unmounted its content when closed).
 * - "shown": the Astryx layer is open.
 * - "animating": open turned false but the surface's exit animation is still
 *   running; the layer stays open so the fade plays (Radix's Presence) and
 *   unmounts after it.
 * - "hiding": the Astryx layer hides (focus returns to the trigger), for one
 *   commit, before the content unmounts.
 */
type LayerPhase = "closed" | "shown" | "animating" | "hiding"

interface PopoverContextValue {
  role: "dialog" | "listbox"
  open: boolean
  setOpen: (next: boolean) => void
  phase: LayerPhase
  setTrigger: (node: HTMLElement | null) => void
  setAnchor: (node: HTMLElement | null) => void
  /** The element the Astryx layer anchors to: the trigger, else PopoverAnchor's node. */
  anchorRef: React.RefObject<HTMLElement | null>
  contentId: string
  surfaceRef: React.RefObject<HTMLElement | null>
}
const PopoverContext = React.createContext<PopoverContextValue | null>(null)

function usePopoverContext(name: string): PopoverContextValue {
  const ctx = React.useContext(PopoverContext)
  if (!ctx) throw new Error(`${name} must be used within <Popover>`)
  return ctx
}

type PopoverProps = {
  role?: "dialog" | "listbox"
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  /** Radix's `modal` was never passed by a call site (every popover is non-modal); Astryx's own isModal stays off too. */
  modal?: boolean
  children?: React.ReactNode
}

/**
 * Compound API kept from Radix. The root owns the open state (controlled or
 * not); the Astryx Popover is mounted only while a surface is present, so a
 * closed popover leaves no hidden copy of its content in the DOM, exactly as
 * Radix's unmounting portal did.
 */
function Popover({ open: openProp, defaultOpen = false, onOpenChange, modal: _modal, children, role = "dialog" }: PopoverProps) {
  const [inner, setInner] = React.useState(!!defaultOpen)
  const controlled = openProp !== undefined
  const open = controlled ? !!openProp : inner
  const [phase, setPhase] = React.useState<LayerPhase>("closed")
  const latest = React.useRef({ open, controlled, onOpenChange })
  latest.current = { open, controlled, onOpenChange }

  const setOpen = React.useCallback((next: boolean) => {
    const cur = latest.current
    if (next === cur.open) return
    cur.open = next
    if (!cur.controlled) setInner(next)
    cur.onOpenChange?.(next)
  }, [])

  const triggerNodeRef = React.useRef<HTMLElement | null>(null)
  const anchorNodeRef = React.useRef<HTMLElement | null>(null)
  const anchorRef = React.useRef<HTMLElement | null>(null)
  const syncAnchor = React.useCallback(() => {
    anchorRef.current = triggerNodeRef.current ?? anchorNodeRef.current
  }, [])
  const setTrigger = React.useCallback(
    (node: HTMLElement | null) => {
      triggerNodeRef.current = node
      syncAnchor()
    },
    [syncAnchor]
  )
  const setAnchor = React.useCallback(
    (node: HTMLElement | null) => {
      anchorNodeRef.current = node
      syncAnchor()
    },
    [syncAnchor]
  )

  const contentId = React.useId()
  const surfaceRef = React.useRef<HTMLElement | null>(null)

  // The aria state of the button Astryx wired inside a PopoverAnchor, read before the popover mounts.
  const anchorSnapshot = React.useRef<{
    el: HTMLElement
    haspopup: string | null
    expanded: string | null
    controls: string | null
  } | null>(null)
  if (open && anchorSnapshot.current === null && triggerNodeRef.current == null && anchorNodeRef.current != null) {
    // Read during the render that opens the popover: Astryx's wiring has not run yet.
    const anchor = anchorNodeRef.current
    const button = anchor.matches(BUTTON_SELECTOR) ? anchor : anchor.querySelector<HTMLElement>(BUTTON_SELECTOR)
    if (button) {
      anchorSnapshot.current = {
        el: button,
        haspopup: button.getAttribute("aria-haspopup"),
        expanded: button.getAttribute("aria-expanded"),
        controls: button.getAttribute("aria-controls"),
      }
    }
  }

  // The trigger's ARIA, as Radix kept it: aria-haspopup always, aria-expanded
  // always, aria-controls only while open, pointing at the surface. Astryx's
  // own wiring writes these three on the button it finds inside the anchor and
  // REMOVES them when its popover unmounts, behind React's back, so they are
  // re-asserted here: this effect runs after the Astryx layer's own effects
  // (children first, and the deletion destroys run before any effect updates).
  // A PopoverAnchor with no trigger instead gets Astryx's wiring on a button it
  // does not own (the composer's attach menu): the state that button had before
  // the popover mounted is put back, so its dropdown semantics survive.
  React.useEffect(() => {
    const trigger = triggerNodeRef.current
    if (trigger) {
      const sync = () => {
        if (trigger.getAttribute("aria-haspopup") !== role) trigger.setAttribute("aria-haspopup", role)
        if (trigger.getAttribute("aria-expanded") !== String(open)) trigger.setAttribute("aria-expanded", String(open))
        if (open && trigger.getAttribute("aria-controls") !== contentId) trigger.setAttribute("aria-controls", contentId)
        else if (!open) trigger.removeAttribute("aria-controls")
      }
      sync()
      // Astryx rewires role=none popups as generic menus after its layer mounts.
      // The compatibility listbox owns these attributes throughout that lifetime.
      if (role === "listbox") {
        const observer = new MutationObserver(sync)
        observer.observe(trigger, { attributes: true, attributeFilter: ["aria-haspopup", "aria-expanded", "aria-controls"] })
        return () => observer.disconnect()
      }
      return
    }
    const snap = anchorSnapshot.current
    if (snap?.el.isConnected) {
      if (snap.haspopup) snap.el.setAttribute("aria-haspopup", snap.haspopup)
      else snap.el.removeAttribute("aria-haspopup")
      if (snap.expanded) snap.el.setAttribute("aria-expanded", snap.expanded)
      else snap.el.removeAttribute("aria-expanded")
      if (snap.controls) snap.el.setAttribute("aria-controls", snap.controls)
      else snap.el.removeAttribute("aria-controls")
    }
    if (phase === "closed") anchorSnapshot.current = null
  }, [open, phase, contentId, role])

  React.useLayoutEffect(() => {
    if (open) {
      setPhase((p) => (p === "shown" ? p : "shown"))
      return
    }
    if (phase === "shown") {
      // A closed surface stays hidden in the Astryx layer, but its declared
      // exit animation is still readable: keep the layer open while it plays.
      const surface = surfaceRef.current
      const animation = surface?.isConnected ? window.getComputedStyle(surface).animationName : ""
      setPhase(surface && animation && animation !== "none" ? "animating" : "hiding")
      return
    }
    if (phase === "hiding") {
      setPhase("closed")
    }
  }, [open, phase])

  React.useLayoutEffect(() => {
    if (phase !== "animating") return
    const surface = surfaceRef.current
    if (!surface) {
      setPhase("hiding")
      return
    }
    const finish = () => setPhase("hiding")
    surface.addEventListener("animationend", finish)
    const timer = window.setTimeout(finish, EXIT_ANIMATION_MS)
    return () => {
      surface.removeEventListener("animationend", finish)
      window.clearTimeout(timer)
    }
  }, [phase])

  const value = React.useMemo(
    () => ({ role, open, setOpen, phase, setTrigger, setAnchor, anchorRef, contentId, surfaceRef }),
    [role, open, setOpen, phase, setTrigger, setAnchor, contentId]
  )
  return <PopoverContext.Provider value={value}>{children}</PopoverContext.Provider>
}

function composeRefs<T>(...refs: Array<React.Ref<T> | undefined>) {
  return (node: T | null) => {
    for (const r of refs) {
      if (typeof r === "function") r(node)
      else if (r) (r as React.RefObject<T | null>).current = node
    }
  }
}

function PopoverTrigger({
  asChild = false,
  ref,
  onClick,
  ...props
}: React.ComponentProps<"button"> & { asChild?: boolean }) {
  const ctx = usePopoverContext("PopoverTrigger")
  const { open, setOpen, setTrigger } = ctx
  const Comp = asChild ? Slot.Root : "button"
  return (
    <Comp
      data-slot="popover-trigger"
      data-state={open ? "open" : "closed"}
      {...(asChild ? {} : { type: "button" })}
      {...props}
      ref={composeRefs<HTMLElement>(ref as React.Ref<HTMLElement>, setTrigger)}
      onClick={(e: React.MouseEvent<HTMLButtonElement>) => {
        onClick?.(e)
        // While open the mounted Astryx layer owns the toggle on the trigger
        // (its own listener); closed, only this handler exists.
        if (!open) setOpen(true)
      }}
    />
  )
}

function PopoverAnchor({ asChild = false, ref, ...props }: React.ComponentProps<"div"> & { asChild?: boolean }) {
  const { setAnchor } = usePopoverContext("PopoverAnchor")
  const Comp = asChild ? Slot.Root : "div"
  return (
    <Comp
      data-slot="popover-anchor"
      {...props}
      ref={composeRefs<HTMLElement>(ref as React.Ref<HTMLElement>, setAnchor)}
    />
  )
}

type PopoverContentProps = Omit<React.ComponentProps<"div">, "ref"> & {
  side?: Side
  sideOffset?: number
  align?: Align
  alignOffset?: number
  onOpenAutoFocus?: (event: Event) => void
  onCloseAutoFocus?: (event: Event) => void
  onEscapeKeyDown?: (event: Event) => void
  onPointerDownOutside?: (event: Event) => void
  onInteractOutside?: (event: Event) => void
  onFocusOutside?: (event: Event) => void
  collisionPadding?: number | Partial<Record<Side, number>>
  avoidCollisions?: boolean
  hideWhenDetached?: boolean
  sticky?: "partial" | "always"
}

/**
 * The Astryx Popover surface. Astryx paints background, radius, shadow and
 * padding on its own surface; the old Tailwind classes go on it through the
 * `className` prop (utilities win over Astryx's cascade layers) and the data
 * attributes are set on it by the SurfaceMarker from inside the content. The
 * layer is portalled into the overlay container a Dialog provides, and
 * provides one itself, so a Radix overlay opened from inside this popover
 * lands inside it instead of behind the top-layer surface.
 */
function PopoverContent({
  className,
  style,
  children,
  side = "bottom",
  align = "center",
  sideOffset = 4,
  alignOffset: _alignOffset,
  onOpenAutoFocus,
  onCloseAutoFocus,
  onEscapeKeyDown: _onEscapeKeyDown,
  onPointerDownOutside: _onPointerDownOutside,
  onInteractOutside: _onInteractOutside,
  onFocusOutside: _onFocusOutside,
  collisionPadding: _collisionPadding,
  avoidCollisions: _avoidCollisions,
  hideWhenDetached: _hideWhenDetached,
  sticky: _sticky,
  ...props
}: PopoverContentProps) {
  const ctx = usePopoverContext("PopoverContent")
  const { open, setOpen, phase, anchorRef, contentId, surfaceRef } = ctx
  const container = useOverlayContainer()
  const [overlayRoot, setOverlayRoot] = React.useState<HTMLElement | null>(null)
  const onCloseAutoFocusRef = React.useRef(onCloseAutoFocus)
  onCloseAutoFocusRef.current = onCloseAutoFocus

  // Radix's onCloseAutoFocus ran after its layer returned focus to the trigger
  // (Astryx returns it while hiding, in a child effect, before this one), so
  // whatever the handler focuses wins. `preventDefault` alone cannot stop the
  // return; no call site relies on that.
  React.useLayoutEffect(() => {
    if (phase !== "hiding") return
    const ev = new Event("closeautofocus", { cancelable: true })
    onCloseAutoFocusRef.current?.(ev)
  }, [phase])

  if (phase === "closed") return null

  // "shown" with open false is the one render before the layout effect picks
  // animating or hiding: the layer stays open so it is not hidden and re-shown.
  const layerOpen = open || phase === "animating" || phase === "shown"
  return createPortal(
    <AstryxPopover
      label={props["aria-label"]}
      anchorRef={anchorRef as React.RefObject<HTMLElement>}
      content={
        <SurfaceMarker
          id={contentId}
          side={side}
          open={open}
          surfaceRef={surfaceRef}
          anchorRef={anchorRef}
          align={align}
          sideOffset={sideOffset}
          extra={props as Record<string, unknown>}
          onAutoFocus={onOpenAutoFocus}
        >
          <OverlayContainerProvider value={overlayRoot}>
            {children}
          </OverlayContainerProvider>
          <div ref={setOverlayRoot} data-slot="overlay-root" className="absolute" />
        </SurfaceMarker>
      }
      placement={PLACEMENT[side]}
      alignment={align}
      isOpen={layerOpen}
      onOpenChange={(next) => {
        // The layer never opens itself: the trigger's click (or the root's
        // `open`) does. Its `true` while we are closing is the exit animation's
        // re-show, not a user request.
        if (!next) setOpen(false)
      }}
      role={ctx.role === "listbox" ? "none" : "dialog"}
      isModal={false}
      hasCloseButton={false}
      // While the exit animation plays the layer reopens already-closed: it must not steal focus.
      hasAutoFocus={onOpenAutoFocus == null && phase !== "animating"}
      className={cn(SURFACE_CLASSES, className)}
      style={style}
    />,
    container ?? document.body
  )
}

/**
 * A child of the content that reaches the Astryx surface above it (the painted
 * box that carries the wrapper's classes) and puts the Radix-era attributes on
 * it: data-slot, data-state, data-side, the content id and every prop the call
 * site passed that Astryx takes no prop for. The wrapper div Astryx puts
 * between the surface and this marker is made display:contents so the call
 * site's layout classes on the surface see its real children.
 */
function SurfaceMarker({
  id,
  side,
  open,
  surfaceRef,
  anchorRef,
  align,
  sideOffset,
  extra,
  onAutoFocus,
  children,
}: {
  id: string
  side: Side
  open: boolean
  surfaceRef: React.RefObject<HTMLElement | null>
  anchorRef: React.RefObject<HTMLElement | null>
  align: Align
  sideOffset: number
  extra: Record<string, unknown>
  onAutoFocus?: (event: Event) => void
  children: React.ReactNode
}) {
  const ref = React.useRef<HTMLSpanElement>(null)
  const focused = React.useRef(false)
  React.useLayoutEffect(() => {
    const position = () => {
      const layer = ref.current?.closest<HTMLElement>("[popover]")
      const anchor = anchorRef.current
      if (layer && anchor && hasTransformedAncestor(anchor)) positionLayerFromRect(layer, anchor, side, align, sideOffset)
    }
    position()
    window.addEventListener("resize", position)
    document.addEventListener("scroll", position, true)
    return () => {
      window.removeEventListener("resize", position)
      document.removeEventListener("scroll", position, true)
    }
  }, [anchorRef, side, align, sideOffset])
  React.useLayoutEffect(() => {
    const inner = ref.current
    if (!inner) return
    // The surface is the box under the [popover] layer: climb until the parent is the layer.
    let surface = inner.parentElement
    while (surface && surface.parentElement && !surface.parentElement.hasAttribute("popover")) {
      surface = surface.parentElement
    }
    if (!surface || !surface.parentElement) return
    surfaceRef.current = surface
    // Chromium 131 (the e2e browser) crashes the tab when the layer root carries `position-try-fallbacks` and opens
    // in a 390px viewport (any fallback list, even `flip-block` alone). The layer stays where its placement puts
    // it: Radix's collision flipping is therefore not reproduced.
    surface.parentElement.style.setProperty("position-try-fallbacks", "none")
    surface.dataset.slot = "popover-content"
    surface.dataset.state = open ? "open" : "closed"
    surface.dataset.side = side
    if (!surface.id) surface.id = id
    // Radix exposed the room around the popover to call-site styles; the layer's own viewport cap is the same room.
    surface.style.setProperty("--radix-popover-content-available-height", "calc(100dvh - 2 * var(--spacing-4, 1rem))")
    surface.style.setProperty("--radix-popover-content-available-width", "calc(100dvw - 2 * var(--spacing-4, 1rem))")
    if (inner.parentElement && inner.parentElement !== surface) inner.parentElement.style.display = "contents"
    for (const [k, v] of Object.entries(extra)) {
      if (k === "style" || k === "children") continue
      if (typeof v === "string" || typeof v === "number" || typeof v === "boolean") surface.setAttribute(k, String(v))
    }
    // Astryx may leave a hidden aria-live / status region: Radix's hideOthers
    // never hides a node that holds a live region, so drop it.
    surface.querySelectorAll('[aria-live], [role="status"]').forEach((n) => {
      n.removeAttribute("aria-live")
      if (n.getAttribute("role") === "status") n.setAttribute("role", "presentation")
    })
    // Radix's onOpenAutoFocus: a cancelable event, the default being focus on
    // the first focusable control (Astryx's own autofocus is off in that case).
    if (!focused.current) {
      focused.current = true
      if (onAutoFocus) {
        const ev = new Event("openautofocus", { cancelable: true })
        onAutoFocus(ev)
        if (ev.defaultPrevented) return
        const first = surface.querySelector<HTMLElement>(FOCUSABLE_SELECTOR)
        ;(first ?? surface).focus()
      }
    }
  })
  return (
    <span ref={ref} className="contents">
      {children}
    </span>
  )
}

export { Popover, PopoverAnchor, PopoverContent, PopoverTrigger }
