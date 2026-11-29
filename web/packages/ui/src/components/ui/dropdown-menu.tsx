import * as React from "react"
import { createPortal } from "react-dom"
import { Slot } from "radix-ui"
import { Popover as AstryxPopover } from "@astryxdesign/core/Popover"

import { OverlayContainerProvider, useOverlayContainer } from "@/components/ui/overlay-container"
import { MenuItemBody } from "@/components/ui/menu-item-body"
import { Icons } from "@/lib/icons"
import { cn } from "@/lib/utils"

type Side = "top" | "right" | "bottom" | "left"
type Align = "start" | "center" | "end"

const PLACEMENT = { top: "above", bottom: "below", left: "start", right: "end" } as const

const SURFACE_CLASSES =
  "z-50 flex min-w-[8rem] flex-col gap-0.5 overflow-hidden rounded-lg border bg-menu p-1 shadow-md pointer-events-auto data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0 data-[state=closed]:zoom-out-95 data-[state=open]:zoom-in-95 duration-(--duration-menu)"

const ITEM_CLASSES =
  "relative flex cursor-default items-center gap-2 rounded-md px-2 py-1.5 text-ui-base outline-hidden select-none focus:bg-menu-hover data-[disabled]:pointer-events-none data-[disabled]:opacity-50 data-[inset]:pl-8 [&>svg]:size-4 [&>svg]:shrink-0"

const SUB_TRIGGER_CLASSES =
  "flex cursor-default items-center gap-2 rounded-md px-2 py-1.5 text-ui-base outline-hidden select-none focus:bg-menu-hover data-[state=open]:bg-menu-hover data-[inset]:pl-8 [&>svg]:size-4 [&>svg]:shrink-0"

const MENU_ITEM_SELECTOR = '[role="menuitem"], [role="menuitemradio"], [role="menuitemcheckbox"]'
const EXIT_ANIMATION_MS = 200
const TYPEAHEAD_RESET_MS = 500

type OpenModality = "pointer" | "keyboard" | "controlled"
type LayerPhase = "closed" | "shown" | "animating"

interface DropdownMenuContextValue {
  open: boolean
  phase: LayerPhase
  setOpen: (next: boolean) => void
  triggerRef: React.RefObject<HTMLElement | null>
  setTrigger: (node: HTMLElement | null) => void
  contentId: string
  menuRef: React.RefObject<HTMLElement | null>
  openModalityRef: React.RefObject<OpenModality>
  focusLastRef: React.RefObject<boolean>
  closedByActionRef: React.RefObject<boolean>
  openedByPointerDownRef: React.RefObject<boolean>
  onCloseAutoFocusRef: React.RefObject<((event: Event) => void) | undefined>
}

const DropdownMenuCtx = React.createContext<DropdownMenuContextValue | null>(null)

function useDropdownMenuCtx(name: string): DropdownMenuContextValue {
  const ctx = React.useContext(DropdownMenuCtx)
  if (!ctx) throw new Error(`${name} must be used within <DropdownMenu>`)
  return ctx
}

interface SubMenuContextValue {
  open: boolean
  setOpen: (next: boolean) => void
  triggerRef: React.RefObject<HTMLElement | null>
  setTrigger: (node: HTMLElement | null) => void
  openModalityRef: React.RefObject<"pointer" | "keyboard">
}

const SubMenuCtx = React.createContext<SubMenuContextValue | null>(null)

function composeRefs<T>(...refs: Array<React.Ref<T> | undefined>) {
  return (node: T | null) => {
    for (const r of refs) {
      if (typeof r === "function") r(node)
      else if (r) (r as React.RefObject<T | null>).current = node
    }
  }
}

function stripLiveRegions(root: HTMLElement) {
  root.querySelectorAll('[aria-live], [role="status"]').forEach((n) => {
    n.removeAttribute("aria-live")
    if (n.getAttribute("role") === "status") n.setAttribute("role", "presentation")
  })
}

function hasTransformedAncestor(el: HTMLElement | null): boolean {
  for (let cur = el?.parentElement; cur && cur !== document.documentElement; cur = cur.parentElement) {
    const cs = window.getComputedStyle(cur)
    if ((cs.transform && cs.transform !== "none") || (cs.translate && cs.translate !== "none")) return true
  }
  return false
}

function positionLayerFromRect(layer: HTMLElement, trigger: HTMLElement, side: Side, align: Align, sideOffset: number) {
  const r = trigger.getBoundingClientRect()
  if (r.width === 0 && r.height === 0) return
  layer.style.setProperty("position-anchor", "none", "important")
  layer.style.setProperty("margin", "0", "important")
  layer.style.setProperty("inset", "auto", "important")
  const vw = window.innerWidth
  const vh = window.innerHeight
  if (side === "bottom") {
    layer.style.setProperty("top", `${Math.max(8, Math.round(r.bottom + sideOffset))}px`, "important")
  } else if (side === "top") {
    layer.style.setProperty("bottom", `${Math.max(8, Math.round(vh - r.top + sideOffset))}px`, "important")
  } else if (side === "right") {
    layer.style.setProperty("left", `${Math.max(8, Math.round(r.right + sideOffset))}px`, "important")
    layer.style.setProperty("top", `${Math.max(8, Math.round(r.top))}px`, "important")
    return
  } else if (side === "left") {
    layer.style.setProperty("right", `${Math.max(8, Math.round(vw - r.left + sideOffset))}px`, "important")
    layer.style.setProperty("top", `${Math.max(8, Math.round(r.top))}px`, "important")
    return
  }
  if (align === "end") {
    layer.style.setProperty("right", `${Math.max(8, Math.round(vw - r.right))}px`, "important")
  } else if (align === "center") {
    layer.style.setProperty("left", `${Math.max(8, Math.round(r.left + r.width / 2))}px`, "important")
    layer.style.setProperty("transform", "translateX(-50%)", "important")
  } else {
    layer.style.setProperty("left", `${Math.max(8, Math.round(r.left))}px`, "important")
  }
}

function getFocusableMenuItems(menu: HTMLElement): HTMLElement[] {
  return Array.from(menu.querySelectorAll<HTMLElement>(MENU_ITEM_SELECTOR)).filter(
    (el) => el.closest('[role="menu"]') === menu && !el.hasAttribute("data-disabled")
  )
}

function useMenuKeyboard({
  menuRef,
  onClose,
  onEscapeKeyDown,
  onArrowLeft,
}: {
  menuRef: React.RefObject<HTMLElement | null>
  onClose: () => void
  onEscapeKeyDown?: (event: Event) => void
  onArrowLeft?: () => void
}) {
  const typeaheadRef = React.useRef({ query: "", timer: 0 as ReturnType<typeof setTimeout> | number })
  const onEscapeRef = React.useRef(onEscapeKeyDown)
  onEscapeRef.current = onEscapeKeyDown

  React.useEffect(() => {
    const ta = typeaheadRef.current
    return () => {
      if (ta.timer) window.clearTimeout(ta.timer)
    }
  }, [])

  return React.useCallback(
    (e: React.KeyboardEvent<HTMLDivElement>) => {
      const menu = menuRef.current
      if (!menu) return
      if (e.target instanceof Element && e.target.closest('[role="menu"]') !== menu) return

      if (e.key === "Escape") {
        if (onEscapeRef.current) {
          const ev = new Event("escapekeydown", { cancelable: true })
          onEscapeRef.current(ev)
          if (ev.defaultPrevented) {
            e.preventDefault()
            e.stopPropagation()
            return
          }
        }
        e.preventDefault()
        e.stopPropagation()
        onClose()
        return
      }

      if (e.key === "ArrowLeft" && onArrowLeft) {
        e.preventDefault()
        e.stopPropagation()
        onArrowLeft()
        return
      }

      if (e.key === "Tab") {
        onClose()
        return
      }

      const items = getFocusableMenuItems(menu)
      if (items.length === 0) return
      const active = document.activeElement as HTMLElement | null
      const idx = active ? items.indexOf(active) : -1

      if (e.key === "ArrowDown") {
        e.preventDefault()
        e.stopPropagation()
        const next = idx < 0 ? 0 : (idx + 1) % items.length
        items[next]?.focus({ preventScroll: true })
        return
      }
      if (e.key === "ArrowUp") {
        e.preventDefault()
        e.stopPropagation()
        const prev = idx < 0 ? items.length - 1 : (idx - 1 + items.length) % items.length
        items[prev]?.focus({ preventScroll: true })
        return
      }
      if (e.key === "Home") {
        e.preventDefault()
        e.stopPropagation()
        items[0]?.focus({ preventScroll: true })
        return
      }
      if (e.key === "End") {
        e.preventDefault()
        e.stopPropagation()
        items[items.length - 1]?.focus({ preventScroll: true })
        return
      }
      if ((e.key === "Enter" || e.key === " ") && idx >= 0) {
        e.preventDefault()
        e.stopPropagation()
        items[idx]?.click()
        return
      }

      if (e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) {
        const ta = typeaheadRef.current
        if (ta.timer) window.clearTimeout(ta.timer)
        ta.query += e.key.toLowerCase()
        ta.timer = window.setTimeout(() => {
          ta.query = ""
        }, TYPEAHEAD_RESET_MS)
        const start = idx >= 0 ? idx + 1 : 0
        for (let offset = 0; offset < items.length; offset++) {
          const candidate = items[(start + offset) % items.length]
          if (candidate?.textContent?.trim().toLowerCase().startsWith(ta.query)) {
            candidate.focus({ preventScroll: true })
            break
          }
        }
      }
    },
    [menuRef, onClose, onArrowLeft]
  )
}

type DropdownMenuProps = {
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  modal?: boolean
  dir?: "ltr" | "rtl"
  children?: React.ReactNode
}

function DropdownMenu({
  open: openProp,
  defaultOpen = false,
  onOpenChange,
  modal: _modal,
  dir: _dir,
  children,
}: DropdownMenuProps) {
  const [inner, setInner] = React.useState(!!defaultOpen)
  const controlled = openProp !== undefined
  const open = controlled ? !!openProp : inner
  const [phase, setPhase] = React.useState<LayerPhase>(open ? "shown" : "closed")
  const latest = React.useRef({ open, controlled, onOpenChange })
  latest.current = { open, controlled, onOpenChange }

  const setOpen = React.useCallback((next: boolean) => {
    const cur = latest.current
    if (next === cur.open) return
    cur.open = next
    if (!cur.controlled) setInner(next)
    cur.onOpenChange?.(next)
  }, [])

  const triggerRef = React.useRef<HTMLElement | null>(null)
  const setTrigger = React.useCallback((node: HTMLElement | null) => {
    triggerRef.current = node
  }, [])

  const contentId = React.useId()
  const menuRef = React.useRef<HTMLElement | null>(null)
  const openModalityRef = React.useRef<OpenModality>("controlled")
  const focusLastRef = React.useRef(false)
  const closedByActionRef = React.useRef(false)
  const openedByPointerDownRef = React.useRef(false)
  const onCloseAutoFocusRef = React.useRef<((event: Event) => void) | undefined>(undefined)
  const prevPhaseRef = React.useRef<LayerPhase>(phase)

  React.useLayoutEffect(() => {
    if (open) {
      setPhase((p) => (p === "shown" ? p : "shown"))
      return
    }
    if (phase === "shown") {
      const menu = menuRef.current
      const animation = menu?.isConnected ? window.getComputedStyle(menu).animationName : ""
      setPhase(menu && animation && animation !== "none" ? "animating" : "closed")
    }
  }, [open, phase])

  React.useLayoutEffect(() => {
    if (phase !== "animating") return
    const menu = menuRef.current
    if (!menu) {
      setPhase("closed")
      return
    }
    const finish = () => setPhase("closed")
    menu.addEventListener("animationend", finish)
    const timer = window.setTimeout(finish, EXIT_ANIMATION_MS)
    return () => {
      menu.removeEventListener("animationend", finish)
      window.clearTimeout(timer)
    }
  }, [phase])

  React.useLayoutEffect(() => {
    const trigger = triggerRef.current
    if (!trigger) return
    trigger.setAttribute("aria-haspopup", "menu")
    trigger.setAttribute("aria-expanded", String(open))
    if (open) trigger.setAttribute("aria-controls", contentId)
    else trigger.removeAttribute("aria-controls")
  }, [open, phase, contentId])

  React.useLayoutEffect(() => {
    const prevPhase = prevPhaseRef.current
    prevPhaseRef.current = phase
    if (prevPhase !== "closed" && phase === "closed") {
      const ev = new Event("closeautofocus", { cancelable: true })
      onCloseAutoFocusRef.current?.(ev)
      if (!ev.defaultPrevented) {
        const active = document.activeElement
        const wasInsideMenu = active != null && menuRef.current?.contains(active) === true
        const shouldReturn =
          openModalityRef.current !== "controlled" &&
          (closedByActionRef.current ||
            active == null ||
            active === document.body ||
            active === document.documentElement ||
            wasInsideMenu)
        if (shouldReturn && triggerRef.current?.isConnected) {
          triggerRef.current.focus({ preventScroll: true })
        }
      }
      openModalityRef.current = "controlled"
      focusLastRef.current = false
      closedByActionRef.current = false
    }
  }, [phase])

  const value = React.useMemo<DropdownMenuContextValue>(
    () => ({
      open,
      phase,
      setOpen,
      triggerRef,
      setTrigger,
      contentId,
      menuRef,
      openModalityRef,
      focusLastRef,
      closedByActionRef,
      openedByPointerDownRef,
      onCloseAutoFocusRef,
    }),
    [open, phase, setOpen, setTrigger, contentId]
  )

  return <DropdownMenuCtx.Provider value={value}>{children}</DropdownMenuCtx.Provider>
}

function DropdownMenuPortal({
  children,
}: {
  children?: React.ReactNode
  container?: HTMLElement | null
  forceMount?: true
}) {
  return <>{children}</>
}

function DropdownMenuTrigger({
  asChild = false,
  ref,
  onPointerDown,
  onClick,
  onKeyDown,
  disabled,
  ...props
}: React.ComponentProps<"button"> & { asChild?: boolean }) {
  const { open, setOpen, setTrigger, contentId, openModalityRef, focusLastRef } =
    useDropdownMenuCtx("DropdownMenuTrigger")
  const handledByPointerDown = React.useRef(false)
  const Comp = asChild ? Slot.Root : "button"

  return (
    <Comp
      data-slot="dropdown-menu-trigger"
      data-state={open ? "open" : "closed"}
      aria-haspopup="menu"
      aria-expanded={open}
      aria-controls={open ? contentId : undefined}
      {...(asChild ? {} : { type: "button" })}
      disabled={disabled}
      {...props}
      ref={composeRefs<HTMLElement>(ref as React.Ref<HTMLElement>, setTrigger)}
      onPointerDown={(e: React.PointerEvent<HTMLButtonElement>) => {
        onPointerDown?.(e)
        if (e.defaultPrevented || disabled || e.button !== 0 || e.ctrlKey) return
        // In browsers with native popover="auto", opening during pointerdown causes the
        // subsequent pointerup on the trigger to light-dismiss the popover immediately;
        // there, onClick opens it (matching popover.tsx). In jsdom (no showPopover),
        // open on pointerDown so Radix-era pointerDown unit tests keep working.
        if (typeof HTMLElement.prototype.showPopover === "function") return
        handledByPointerDown.current = true
        window.setTimeout(() => {
          handledByPointerDown.current = false
        }, 0)
        openModalityRef.current = "pointer"
        setOpen(!open)
      }}
      onClick={(e: React.MouseEvent<HTMLButtonElement>) => {
        onClick?.(e)
        if (e.defaultPrevented || disabled) return
        if (handledByPointerDown.current) {
          handledByPointerDown.current = false
          return
        }
        openModalityRef.current = e.detail === 0 ? "keyboard" : "pointer"
        // While open, AstryxPopover owns the toggle on the trigger (its own click listener);
        // when closed, only this handler exists.
        if (!open) setOpen(true)
      }}
      onKeyDown={(e: React.KeyboardEvent<HTMLButtonElement>) => {
        onKeyDown?.(e)
        if (e.defaultPrevented || disabled) return
        if (!open && (e.key === "Enter" || e.key === " " || e.key === "ArrowDown" || e.key === "ArrowUp")) {
          e.preventDefault()
          openModalityRef.current = "keyboard"
          focusLastRef.current = e.key === "ArrowUp"
          setOpen(true)
        }
      }}
    />
  )
}

type DropdownMenuContentProps = Omit<React.ComponentProps<"div">, "ref"> & {
  side?: Side
  sideOffset?: number
  align?: Align
  alignOffset?: number
  loop?: boolean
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
  forceMount?: true
}

function DropdownMenuContent({
  className,
  style,
  children,
  side = "bottom",
  align = "center",
  sideOffset: _sideOffset = 4,
  alignOffset: _alignOffset,
  loop: _loop,
  onOpenAutoFocus,
  onCloseAutoFocus,
  onEscapeKeyDown,
  onPointerDownOutside: _onPointerDownOutside,
  onInteractOutside: _onInteractOutside,
  onFocusOutside: _onFocusOutside,
  collisionPadding: _collisionPadding,
  avoidCollisions: _avoidCollisions,
  hideWhenDetached: _hideWhenDetached,
  sticky: _sticky,
  forceMount: _forceMount,
  ...props
}: DropdownMenuContentProps) {
  const {
    open,
    phase,
    setOpen,
    triggerRef,
    contentId,
    menuRef,
    openModalityRef,
    focusLastRef,
    closedByActionRef,
    openedByPointerDownRef,
    onCloseAutoFocusRef,
  } = useDropdownMenuCtx("DropdownMenuContent")
  const container = useOverlayContainer()
  const [overlayRoot, setOverlayRoot] = React.useState<HTMLElement | null>(null)

  onCloseAutoFocusRef.current = onCloseAutoFocus

  const closeByAction = React.useCallback(() => {
    closedByActionRef.current = true
    setOpen(false)
  }, [closedByActionRef, setOpen])

  const onEscapeRef = React.useRef(onEscapeKeyDown)
  onEscapeRef.current = onEscapeKeyDown

  React.useEffect(() => {
    if (!open) return
    const onDocKeyDown = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return
      if (onEscapeRef.current) {
        const ev = new Event("escapekeydown", { cancelable: true })
        onEscapeRef.current(ev)
        if (ev.defaultPrevented) {
          e.preventDefault()
          e.stopPropagation()
          return
        }
      }
      e.preventDefault()
      e.stopPropagation()
      closeByAction()
    }
    document.addEventListener("keydown", onDocKeyDown, true)
    return () => document.removeEventListener("keydown", onDocKeyDown, true)
  }, [open, closeByAction])

  const handleKeyDown = useMenuKeyboard({
    menuRef,
    onClose: closeByAction,
    onEscapeKeyDown,
  })

  if (!open && phase === "closed") return null

  const layerOpen = open || phase === "animating"
  return createPortal(
    <AstryxPopover
      anchorRef={triggerRef as React.RefObject<HTMLElement>}
      placement={PLACEMENT[side]}
      alignment={align}
      isOpen={layerOpen}
      onOpenChange={(next) => {
        if (!next) setOpen(false)
      }}
      role="none"
      isModal={false}
      hasCloseButton={false}
      hasAutoFocus={false}
      className={cn(SURFACE_CLASSES, className)}
      style={style}
      content={
        <MenuSurfaceMarker
          id={contentId}
          side={side}
          align={align}
          sideOffset={_sideOffset}
          open={open}
          menuRef={menuRef}
          className={className}
          extra={props as Record<string, unknown>}
          openModalityRef={openModalityRef}
          focusLastRef={focusLastRef}
          triggerRef={triggerRef}
          openedByPointerDownRef={openedByPointerDownRef}
          onOpenAutoFocus={onOpenAutoFocus}
          onKeyDown={handleKeyDown}
        >
          <OverlayContainerProvider value={overlayRoot}>
            {children}
          </OverlayContainerProvider>
          <div ref={setOverlayRoot} data-slot="overlay-root" className="absolute" />
        </MenuSurfaceMarker>
      }
    />,
    container ?? document.body
  )
}

function MenuSurfaceMarker({
  id,
  side,
  align,
  sideOffset,
  open,
  menuRef,
  className,
  extra,
  openModalityRef,
  focusLastRef,
  triggerRef,
  openedByPointerDownRef,
  onOpenAutoFocus,
  onKeyDown,
  children,
}: {
  id: string
  side: Side
  align: Align
  sideOffset: number
  open: boolean
  menuRef: React.RefObject<HTMLElement | null>
  className?: string
  extra: Record<string, unknown>
  openModalityRef: React.RefObject<OpenModality>
  focusLastRef: React.RefObject<boolean>
  triggerRef: React.RefObject<HTMLElement | null>
  openedByPointerDownRef: React.RefObject<boolean>
  onOpenAutoFocus?: (event: Event) => void
  onKeyDown: React.KeyboardEventHandler<HTMLDivElement>
  children: React.ReactNode
}) {
  const localMenuRef = React.useRef<HTMLDivElement>(null)
  const focused = React.useRef(false)

  React.useLayoutEffect(() => {
    const menu = localMenuRef.current
    if (!menu) return
    menuRef.current = menu
    let surface = menu.parentElement
    while (surface && surface.parentElement && !surface.parentElement.hasAttribute("popover")) {
      surface = surface.parentElement
    }
    if (!surface || !surface.parentElement) return
    const layer = surface.parentElement
    // Chromium 131 crashes the tab when the layer root carries `position-try-fallbacks` at 390px.
    layer.style.setProperty("position-try-fallbacks", "none")
    layer.style.pointerEvents = "auto"

    // Chromium 131's CSS anchor() ignores ancestor `transform` (e.g. a centered modal's
    // `-translate-x-1/2 -translate-y-1/2`), shifting the menu by half the modal's size.
    // Fall back to viewport-space getBoundingClientRect() when the trigger sits inside a transform.
    if (triggerRef.current && hasTransformedAncestor(triggerRef.current)) {
      positionLayerFromRect(layer, triggerRef.current, side, align, sideOffset)
    }

    // Keep the trigger as the popover's invoker until pointerup completes, so native
    // popover="auto" light dismiss does not immediately close a pointerdown-opened menu.
    if (openedByPointerDownRef.current && triggerRef.current && layer.id) {
      openedByPointerDownRef.current = false
      const control = triggerRef.current
      control.setAttribute("popovertarget", layer.id)
      const release = () => {
        document.removeEventListener("pointerup", release, true)
        document.removeEventListener("pointercancel", release, true)
        window.setTimeout(() => {
          control.removeAttribute("popovertarget")
        }, 0)
      }
      document.addEventListener("pointerup", release, true)
      document.addEventListener("pointercancel", release, true)
    }

    surface.dataset.slot = "dropdown-menu-content"
    surface.dataset.state = open ? "open" : "closed"
    surface.dataset.side = side
    if (!surface.id) surface.id = id
    if (menu.parentElement && menu.parentElement !== surface) {
      menu.parentElement.style.display = "contents"
    }
    for (const [k, v] of Object.entries(extra)) {
      if (k === "style" || k === "children") continue
      if (typeof v === "string" || typeof v === "number" || typeof v === "boolean") {
        surface.setAttribute(k, String(v))
      }
    }

    stripLiveRegions(layer)

    if (!focused.current) {
      focused.current = true
      if (onOpenAutoFocus) {
        const ev = new Event("openautofocus", { cancelable: true })
        onOpenAutoFocus(ev)
        if (ev.defaultPrevented) return
      }
      const modality = openModalityRef.current
      if (modality === "keyboard") {
        const items = getFocusableMenuItems(menu)
        const target = focusLastRef.current ? items[items.length - 1] : items[0]
        ;(target ?? menu).focus({ preventScroll: true })
      } else if (modality === "pointer") {
        menu.focus({ preventScroll: true })
      }
    }
  })

  return (
    <div
      ref={localMenuRef}
      role="menu"
      tabIndex={-1}
      data-state={open ? "open" : "closed"}
      onKeyDown={onKeyDown}
      className={cn(className, "flex flex-col gap-0.5 bg-transparent! p-0! border-0! shadow-none! rounded-none! outline-none!")}
    >
      {children}
    </div>
  )
}

function DropdownMenuGroup({ className, ...props }: React.ComponentProps<"div">) {
  return <div role="group" data-slot="dropdown-menu-group" className={className} {...props} />
}

type DropdownMenuItemProps = Omit<React.ComponentProps<"div">, "onSelect"> & {
  inset?: boolean
  disabled?: boolean
  onSelect?: (event: Event) => void
  textValue?: string
  icon?: React.ReactNode
  description?: React.ReactNode
  shortcut?: string
}

function DropdownMenuItem({
  className,
  inset,
  disabled = false,
  onSelect,
  onClick,
  onPointerMove,
  textValue: _textValue,
  icon,
  description,
  shortcut,
  role = "menuitem",
  "aria-disabled": ariaDisabled,
  children,
  ...props
}: DropdownMenuItemProps) {
  const rootCtx = React.useContext(DropdownMenuCtx)
  const subCtx = React.useContext(SubMenuCtx)
  const isReachableDisabled = !disabled && (ariaDisabled === true || ariaDisabled === "true")

  const handleClick = React.useCallback(
    (e: React.MouseEvent<HTMLDivElement>) => {
      if (disabled) {
        e.preventDefault()
        return
      }
      onClick?.(e)
      const selectEvent = new Event("select", { cancelable: true })
      onSelect?.(selectEvent)
      if (!selectEvent.defaultPrevented && !e.defaultPrevented) {
        subCtx?.setOpen(false)
        if (rootCtx) rootCtx.closedByActionRef.current = true
        rootCtx?.setOpen(false)
      }
    },
    [disabled, onClick, onSelect, rootCtx, subCtx]
  )

  return (
    <div
      role={role}
      tabIndex={-1}
      data-slot="dropdown-menu-item"
      data-inset={inset || undefined}
      data-disabled={disabled ? "" : undefined}
      aria-disabled={disabled || isReachableDisabled ? "true" : undefined}
      onClick={handleClick}
      onPointerMove={(e) => {
        onPointerMove?.(e)
        if (!disabled && e.pointerType === "mouse") {
          e.currentTarget.focus({ preventScroll: true })
        }
      }}
      className={cn(ITEM_CLASSES, className)}
      {...props}
    >
      <MenuItemBody icon={icon} description={description} shortcut={shortcut}>
        {children}
      </MenuItemBody>
    </div>
  )
}

function DropdownMenuLabel({
  className,
  inset,
  ...props
}: React.ComponentProps<"div"> & {
  inset?: boolean
}) {
  return (
    <div
      data-slot="dropdown-menu-label"
      data-inset={inset || undefined}
      className={cn("px-2 py-1.5 text-ui-base font-medium data-[inset]:pl-8", className)}
      {...props}
    />
  )
}

function DropdownMenuSeparator({ className, ...props }: React.ComponentProps<"div">) {
  return (
    <div
      role="separator"
      aria-orientation="horizontal"
      data-slot="dropdown-menu-separator"
      className={cn("-mx-1 my-1 h-px bg-border", className)}
      {...props}
    />
  )
}

function DropdownMenuSub({
  open: openProp,
  defaultOpen = false,
  onOpenChange,
  children,
}: {
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  children?: React.ReactNode
}) {
  const [inner, setInner] = React.useState(!!defaultOpen)
  const controlled = openProp !== undefined
  const open = controlled ? !!openProp : inner
  const latest = React.useRef({ open, controlled, onOpenChange })
  latest.current = { open, controlled, onOpenChange }

  const setOpen = React.useCallback((next: boolean) => {
    const cur = latest.current
    if (next === cur.open) return
    cur.open = next
    if (!cur.controlled) setInner(next)
    cur.onOpenChange?.(next)
  }, [])

  const triggerRef = React.useRef<HTMLElement | null>(null)
  const setTrigger = React.useCallback((node: HTMLElement | null) => {
    triggerRef.current = node
  }, [])
  const openModalityRef = React.useRef<"pointer" | "keyboard">("pointer")

  const value = React.useMemo<SubMenuContextValue>(
    () => ({ open, setOpen, triggerRef, setTrigger, openModalityRef }),
    [open, setOpen, setTrigger]
  )

  return <SubMenuCtx.Provider value={value}>{children}</SubMenuCtx.Provider>
}

function DropdownMenuSubTrigger({
  className,
  inset,
  disabled = false,
  onClick,
  onKeyDown,
  onPointerEnter,
  onPointerMove,
  children,
  ...props
}: React.ComponentProps<"div"> & {
  inset?: boolean
  disabled?: boolean
}) {
  const sub = React.useContext(SubMenuCtx)
  if (!sub) throw new Error("DropdownMenuSubTrigger must be used within <DropdownMenuSub>")

  return (
    <div
      ref={sub.setTrigger}
      role="menuitem"
      tabIndex={-1}
      aria-haspopup="menu"
      aria-expanded={sub.open}
      data-slot="dropdown-menu-sub-trigger"
      data-state={sub.open ? "open" : "closed"}
      data-inset={inset || undefined}
      data-disabled={disabled ? "" : undefined}
      aria-disabled={disabled ? "true" : undefined}
      onClick={(e) => {
        onClick?.(e)
        if (disabled || e.defaultPrevented) return
        sub.openModalityRef.current = e.detail === 0 ? "keyboard" : "pointer"
        sub.setOpen(true)
      }}
      onPointerEnter={(e) => {
        onPointerEnter?.(e)
        if (!disabled && e.pointerType === "mouse") {
          sub.openModalityRef.current = "pointer"
          sub.setOpen(true)
        }
      }}
      onPointerMove={(e) => {
        onPointerMove?.(e)
        if (!disabled && e.pointerType === "mouse") {
          e.currentTarget.focus({ preventScroll: true })
        }
      }}
      onKeyDown={(e) => {
        onKeyDown?.(e)
        if (disabled || e.defaultPrevented) return
        if (e.key === "ArrowRight" || e.key === "Enter" || e.key === " ") {
          e.preventDefault()
          e.stopPropagation()
          sub.openModalityRef.current = "keyboard"
          sub.setOpen(true)
        }
      }}
      className={cn(SUB_TRIGGER_CLASSES, className)}
      {...props}
    >
      {children}
      <Icons.chevronRight className="ml-auto size-4" />
    </div>
  )
}

function DropdownMenuSubContent({
  className,
  style,
  children,
  sideOffset: _sideOffset,
  alignOffset: _alignOffset,
  forceMount: _forceMount,
  ...props
}: Omit<React.ComponentProps<"div">, "ref"> & {
  sideOffset?: number
  alignOffset?: number
  forceMount?: true
}) {
  const sub = React.useContext(SubMenuCtx)
  if (!sub) throw new Error("DropdownMenuSubContent must be used within <DropdownMenuSub>")
  const container = useOverlayContainer()
  const subMenuRef = React.useRef<HTMLElement | null>(null)
  const [overlayRoot, setOverlayRoot] = React.useState<HTMLElement | null>(null)

  const closeSub = React.useCallback(() => {
    sub.setOpen(false)
    sub.triggerRef.current?.focus({ preventScroll: true })
  }, [sub])

  const handleKeyDown = useMenuKeyboard({
    menuRef: subMenuRef,
    onClose: closeSub,
    onArrowLeft: closeSub,
  })

  if (!sub.open) return null

  return createPortal(
    <AstryxPopover
      anchorRef={sub.triggerRef as React.RefObject<HTMLElement>}
      placement="end"
      alignment="start"
      isOpen
      onOpenChange={(next) => {
        if (!next) sub.setOpen(false)
      }}
      role="none"
      isModal={false}
      hasCloseButton={false}
      hasAutoFocus={false}
      className={cn(SURFACE_CLASSES, className)}
      style={style}
      content={
        <SubSurfaceMarker
          slot="dropdown-menu-sub-content"
          menuRef={subMenuRef}
          extra={props as Record<string, unknown>}
          openModalityRef={sub.openModalityRef}
          onKeyDown={handleKeyDown}
        >
          <OverlayContainerProvider value={overlayRoot}>
            {children}
          </OverlayContainerProvider>
          <div ref={setOverlayRoot} data-slot="overlay-root" className="absolute" />
        </SubSurfaceMarker>
      }
    />,
    container ?? document.body
  )
}

function SubSurfaceMarker({
  slot,
  menuRef,
  extra,
  openModalityRef,
  onKeyDown,
  children,
}: {
  slot: "dropdown-menu-sub-content" | "context-menu-sub-content"
  menuRef: React.RefObject<HTMLElement | null>
  extra: Record<string, unknown>
  openModalityRef: React.RefObject<"pointer" | "keyboard">
  onKeyDown: React.KeyboardEventHandler<HTMLDivElement>
  children: React.ReactNode
}) {
  const localRef = React.useRef<HTMLDivElement>(null)
  const focused = React.useRef(false)

  React.useLayoutEffect(() => {
    const menu = localRef.current
    if (!menu) return
    menuRef.current = menu
    let surface = menu.parentElement
    while (surface && surface.parentElement && !surface.parentElement.hasAttribute("popover")) {
      surface = surface.parentElement
    }
    if (!surface || !surface.parentElement) return
    const layer = surface.parentElement
    layer.style.setProperty("position-try-fallbacks", "none")
    layer.style.pointerEvents = "auto"
    surface.dataset.slot = slot
    surface.dataset.state = "open"
    if (menu.parentElement && menu.parentElement !== surface) {
      menu.parentElement.style.display = "contents"
    }
    for (const [k, v] of Object.entries(extra)) {
      if (k === "style" || k === "children") continue
      if (typeof v === "string" || typeof v === "number" || typeof v === "boolean") {
        surface.setAttribute(k, String(v))
      }
    }
    stripLiveRegions(layer)
    if (!focused.current) {
      focused.current = true
      if (openModalityRef.current === "keyboard") {
        const items = getFocusableMenuItems(menu)
        ;(items[0] ?? menu).focus({ preventScroll: true })
      }
    }
  })

  return (
    <div
      ref={localRef}
      role="menu"
      tabIndex={-1}
      onKeyDown={onKeyDown}
      className="flex flex-col gap-0.5 bg-transparent! p-0! border-0! shadow-none! rounded-none! outline-none!"
    >
      {children}
    </div>
  )
}

export {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuPortal,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
}
