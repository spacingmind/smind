import * as React from "react"
import { createPortal } from "react-dom"
import { Slot } from "@/components/ui/slot"
import { useHoverCard } from "@astryxdesign/core/HoverCard"

import { OverlayContainerProvider, useOverlayContainer } from "@/components/ui/overlay-container"
import { cn } from "@/lib/utils"

type Side = "top" | "right" | "bottom" | "left"
type Align = "start" | "center" | "end"

const PLACEMENT = { top: "above", bottom: "below", left: "start", right: "end" } as const

const SURFACE_CLASSES =
  "z-50 w-72 rounded-md border bg-popover p-3 text-popover-foreground shadow-md outline-hidden pointer-events-auto data-[side=bottom]:slide-in-from-top-2 data-[side=left]:slide-in-from-right-2 data-[side=right]:slide-in-from-left-2 data-[side=top]:slide-in-from-bottom-2 data-closed:animate-out data-closed:fade-out-0 data-closed:zoom-out-95 data-open:animate-in data-open:fade-in-0 data-open:zoom-in-95"

interface HoverCardContextValue {
  hoverCard: ReturnType<typeof useHoverCard>
  open: boolean
}
const HoverCardContext = React.createContext<HoverCardContextValue | null>(null)

function useHoverCardContext(name: string): HoverCardContextValue {
  const ctx = React.useContext(HoverCardContext)
  if (!ctx) throw new Error(`${name} must be used within <HoverCard>`)
  return ctx
}

type HoverCardProps = {
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  /** Radix's openDelay default. */
  openDelay?: number
  /** Radix's closeDelay default. */
  closeDelay?: number
  children?: React.ReactNode
}

/**
 * Compound API kept from Radix on Astryx's useHoverCard: hover opens after
 * `openDelay`, a leave closes after `closeDelay`, the pointer on the card keeps
 * it open, focus opens it at once, Escape dismisses it, and a controlled `open`
 * wins over the hover triggers. The trigger stays the call site's own element
 * (Astryx's listeners are attached to it through the ref; the Astryx HoverCard
 * component's own display:contents wrapper and its always-on aria-describedby
 * are not used, so a closed trigger carries no reference to a missing id, as
 * Radix kept it).
 */
function HoverCard({ open: openProp, defaultOpen, onOpenChange, openDelay, closeDelay, children }: HoverCardProps) {
  const controlled = openProp !== undefined
  const onOpenChangeRef = React.useRef(onOpenChange)
  onOpenChangeRef.current = onOpenChange
  const handleShow = React.useCallback(() => onOpenChangeRef.current?.(true), [])
  const handleHide = React.useCallback(() => onOpenChangeRef.current?.(false), [])
  // No `isOpen` here: Astryx's controlled false also silences the hover and
  // focus triggers, while Radix's controlled `open` only pinned visibility and
  // kept the events flowing (the sidebar's hover-open state depends on that).
  // The layer stays self-managed; a controlled prop forces it below.
  const hoverCard = useHoverCard({
    delay: openDelay ?? 700,
    hideDelay: closeDelay ?? 300,
    // Radix's hover card never opened on touch; a tap must reach the trigger's own action.
    touchTrigger: "none",
    // Astryx's own focus opening is off: a card opened by the focus a mouse click puts on a row inside the 390px
    // sidebar sheet (a Radix modal with a focus trap) made the page hang. The trigger below opens it on KEYBOARD
    // focus (not a press) only, as Radix's card did for keyboard users.
    focusTrigger: "never",
    isDefaultOpen: controlled ? undefined : defaultOpen,
    onShow: handleShow,
    onHide: handleHide,
  })
  const hoverCardRef = React.useRef(hoverCard)
  hoverCardRef.current = hoverCard
  React.useLayoutEffect(() => {
    if (!controlled) return
    if (openProp) hoverCardRef.current.show()
    else if (hoverCardRef.current.isOpen) hoverCardRef.current.hide()
  }, [controlled, openProp, hoverCard.isOpen])
  const open = controlled ? !!openProp : hoverCard.isOpen
  const value = React.useMemo(() => ({ hoverCard, open }), [hoverCard, open])
  return <HoverCardContext.Provider value={value}>{children}</HoverCardContext.Provider>
}

function composeRefs<T>(...refs: Array<React.Ref<T> | undefined>) {
  return (node: T | null) => {
    for (const r of refs) {
      if (typeof r === "function") r(node)
      else if (r) (r as React.RefObject<T | null>).current = node
    }
  }
}

function HoverCardTrigger({
  asChild = false,
  ref,
  onPointerEnter,
  onPointerLeave,
  onFocus,
  onBlur,
  ...props
}: React.ComponentProps<"button"> & { asChild?: boolean }) {
  const { hoverCard, open } = useHoverCardContext("HoverCardTrigger")
  // A press puts focus on the trigger just before the focus event: that focus is the pointer's, not the keyboard's.
  const pressed = React.useRef(false)
  const Comp = asChild ? Slot.Root : "button"
  return (
    <Comp
      data-slot="hover-card-trigger"
      data-state={open ? "open" : "closed"}
      {...(asChild ? {} : { type: "button" })}
      {...props}
      // Astryx listens for mouseenter / mouseleave; Radix listened for pointer
      // events. A real mouse fires both (the repeat just restarts the delay),
      // a pointer-only source (pen, synthetic pointer events) gets the mouse
      // events made from its pointer events.
      onPointerEnter={(e: React.PointerEvent<HTMLElement>) => {
        onPointerEnter?.(e as never)
        if (e.pointerType === "mouse") e.currentTarget.dispatchEvent(new MouseEvent("mouseenter"))
      }}
      onPointerLeave={(e: React.PointerEvent<HTMLElement>) => {
        onPointerLeave?.(e as never)
        if (e.pointerType === "mouse") e.currentTarget.dispatchEvent(new MouseEvent("mouseleave"))
      }}
      onPointerDownCapture={() => {
        pressed.current = true
      }}
      onFocus={(e: React.FocusEvent<HTMLElement>) => {
        onFocus?.(e as never)
        const byPointer = pressed.current
        pressed.current = false
        if (!byPointer) hoverCard.show()
      }}
      onBlur={(e: React.FocusEvent<HTMLElement>) => {
        onBlur?.(e as never)
        if (open) hoverCard.hide()
      }}
      aria-describedby={open ? hoverCard.describedBy : undefined}
      ref={composeRefs<HTMLElement>(ref as React.Ref<HTMLElement>, hoverCard.ref)}
    />
  )
}

type HoverCardContentProps = Omit<React.ComponentProps<"div">, "ref"> & {
  side?: Side
  sideOffset?: number
  align?: Align
  alignOffset?: number
  openDelay?: number
  closeDelay?: number
  onOpenAutoFocus?: (event: Event) => void
  onCloseAutoFocus?: (event: Event) => void
  onEscapeKeyDown?: (event: Event) => void
  collisionPadding?: number | Partial<Record<Side, number>>
  avoidCollisions?: boolean
  hideWhenDetached?: boolean
}

/**
 * The Astryx hover-card layer, portalled as Radix's content was (to <body>, or
 * into the overlay container a Dialog provides). The layer element is the
 * themed surface, so the old Tailwind classes go on it directly through
 * `className`, and the Radix-era attributes are set on it by the SurfaceMarker
 * from inside the content. A Radix overlay opened from inside the card lands
 * in the overlay root this provides instead of behind the top-layer surface.
 */
function HoverCardContent({
  className,
  style,
  children,
  side = "bottom",
  align = "center",
  sideOffset: _sideOffset,
  alignOffset: _alignOffset,
  openDelay: _openDelay,
  closeDelay: _closeDelay,
  onOpenAutoFocus: _onOpenAutoFocus,
  onCloseAutoFocus: _onCloseAutoFocus,
  onEscapeKeyDown: _onEscapeKeyDown,
  collisionPadding: _collisionPadding,
  avoidCollisions: _avoidCollisions,
  hideWhenDetached: _hideWhenDetached,
  ...props
}: HoverCardContentProps) {
  const { hoverCard } = useHoverCardContext("HoverCardContent")
  const container = useOverlayContainer()
  const [overlayRoot, setOverlayRoot] = React.useState<HTMLElement | null>(null)
  return createPortal(
    hoverCard.renderHoverCard(
      <SurfaceMarker side={side} extra={props as Record<string, unknown>}>
        <OverlayContainerProvider value={overlayRoot}>
          {children}
        </OverlayContainerProvider>
        <div ref={setOverlayRoot} data-slot="overlay-root" className="absolute" />
      </SurfaceMarker>,
      {
        placement: PLACEMENT[side],
        alignment: align,
        className: cn(SURFACE_CLASSES, className),
        style,
      }
    ),
    container ?? document.body
  )
}

/**
 * A child of the content that reaches the Astryx layer above it (the [popover]
 * element that paints the card) and puts the Radix-era attributes on it:
 * data-slot, data-state, data-side and every prop the call site passed that
 * the hook takes no prop for. The content box Astryx puts between the layer
 * and this marker is made display:contents so the call site's layout classes
 * on the layer see its real children (its own padding folds away; the p-3
 * utility on the layer provides the padding).
 */
function SurfaceMarker({
  side,
  extra,
  children,
}: {
  side: Side
  extra: Record<string, unknown>
  children: React.ReactNode
}) {
  const ref = React.useRef<HTMLSpanElement>(null)
  React.useLayoutEffect(() => {
    const inner = ref.current
    if (!inner) return
    const layer = inner.closest<HTMLElement>("[popover]")
    if (!layer) return
    // Chromium 131 crashes the tab when an anchored layer root carries `position-try-fallbacks` next to a
    // narrow or crowded anchor (found on the Popover, see popover.tsx); the card stays where its placement puts it.
    layer.style.setProperty("position-try-fallbacks", "none")
    layer.dataset.slot = "hover-card-content"
    layer.dataset.state = "open"
    layer.dataset.side = side
    if (inner.parentElement && inner.parentElement !== layer) inner.parentElement.style.display = "contents"
    for (const [k, v] of Object.entries(extra)) {
      if (k === "style" || k === "children") continue
      if (typeof v === "string" || typeof v === "number" || typeof v === "boolean") layer.setAttribute(k, String(v))
    }
    // Astryx may leave a hidden aria-live / status region: Radix's hideOthers
    // never hides a node that holds a live region, so drop it.
    layer.querySelectorAll('[aria-live], [role="status"]').forEach((n) => {
      n.removeAttribute("aria-live")
      if (n.getAttribute("role") === "status") n.setAttribute("role", "presentation")
    })
  })
  return (
    <span ref={ref} className="contents">
      {children}
    </span>
  )
}

export { HoverCard, HoverCardContent, HoverCardTrigger }
