import * as React from "react"
import { createPortal } from "react-dom"
import { Slot } from "radix-ui"
import {
  DropdownMenu as AstryxDropdownMenu,
  DropdownMenuDivider as AstryxDropdownMenuDivider,
  DropdownMenuGroup as AstryxDropdownMenuGroup,
  DropdownMenuItem as AstryxDropdownMenuItem,
  DropdownMenuSubMenu as AstryxDropdownMenuSubMenu,
  useDropdownMenuContext,
  type DropdownMenuTriggerProps,
} from "@astryxdesign/core/DropdownMenu"

import { OverlayContainerProvider, useOverlayContainer } from "@/components/ui/overlay-container"
import { MenuItemBody } from "@/components/ui/menu-item-body"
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
  onCloseAutoFocusRef: React.RefObject<((event: Event) => void) | undefined>
}

const DropdownMenuCtx = React.createContext<DropdownMenuContextValue | null>(null)

function useDropdownMenuCtx(name: string): DropdownMenuContextValue {
  const ctx = React.useContext(DropdownMenuCtx)
  if (!ctx) throw new Error(`${name} must be used within <DropdownMenu>`)
  return ctx
}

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
      onCloseAutoFocusRef,
    }),
    [open, phase, setOpen, setTrigger, contentId]
  )

  return <DropdownMenuCtx.Provider value={value}>{children}</DropdownMenuCtx.Provider>
}

function DropdownMenuPortal({ children }: { children?: React.ReactNode; container?: HTMLElement | null; forceMount?: true }) {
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
        setOpen(!open)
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

function TriggerBridge({
  triggerProps,
  triggerRef,
}: {
  triggerProps: DropdownMenuTriggerProps
  triggerRef: React.RefObject<HTMLElement | null>
}) {
  React.useLayoutEffect(() => {
    const node = triggerRef.current
    if (node) triggerProps.ref(node)
    return () => {
      triggerProps.ref(null)
    }
  }, [triggerProps.ref, triggerRef])
  return null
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
  const { open, phase, setOpen, triggerRef, contentId, menuRef, openModalityRef, focusLastRef, closedByActionRef, onCloseAutoFocusRef } =
    useDropdownMenuCtx("DropdownMenuContent")
  const container = useOverlayContainer()
  const [overlayRoot, setOverlayRoot] = React.useState<HTMLElement | null>(null)

  onCloseAutoFocusRef.current = onCloseAutoFocus

  if (!open && phase === "closed") return null

  return createPortal(
    <AstryxDropdownMenu
      presentation="popover"
      placement={PLACEMENT[side]}
      alignment={align}
      isMenuOpen={open || phase === "animating"}
      onOpenChange={(next) => {
        if (!next) setOpen(false)
      }}
      renderTrigger={(tp) => <TriggerBridge triggerProps={tp} triggerRef={triggerRef} />}
      className={cn(className, "flex flex-col gap-0.5 bg-transparent! p-0! border-0! shadow-none! rounded-none! max-h-none!")}
    >
      <MenuSurfaceMarker
        slot="dropdown-menu-content"
        id={contentId}
        side={side}
        open={open}
        menuRef={menuRef}
        className={cn(SURFACE_CLASSES, className)}
        style={style}
        extra={props as Record<string, unknown>}
        openModalityRef={openModalityRef}
        focusLastRef={focusLastRef}
        onOpenAutoFocus={onOpenAutoFocus}
        onEscapeKeyDown={onEscapeKeyDown}
        onClose={() => {
          closedByActionRef.current = true
          setOpen(false)
        }}
      >
        <OverlayContainerProvider value={overlayRoot}>
          {children}
        </OverlayContainerProvider>
        <div ref={setOverlayRoot} data-slot="overlay-root" className="absolute" />
      </MenuSurfaceMarker>
    </AstryxDropdownMenu>,
    container ?? document.body
  )
}

function MenuSurfaceMarker({
  slot,
  id,
  side,
  open,
  menuRef,
  className,
  style,
  extra,
  openModalityRef,
  focusLastRef,
  onOpenAutoFocus,
  onEscapeKeyDown,
  onClose,
  children,
}: {
  slot: "dropdown-menu-content" | "context-menu-content"
  id: string
  side: Side
  open: boolean
  menuRef: React.RefObject<HTMLElement | null>
  className: string
  style?: React.CSSProperties
  extra: Record<string, unknown>
  openModalityRef: React.RefObject<OpenModality>
  focusLastRef: React.RefObject<boolean>
  onOpenAutoFocus?: (event: Event) => void
  onEscapeKeyDown?: (event: Event) => void
  onClose: () => void
  children: React.ReactNode
}) {
  const ref = React.useRef<HTMLSpanElement>(null)
  const applied = React.useRef<string[]>([])
  const focused = React.useRef(false)
  const onEscapeRef = React.useRef(onEscapeKeyDown)
  onEscapeRef.current = onEscapeKeyDown

  React.useLayoutEffect(() => {
    const inner = ref.current
    const menu = inner?.closest<HTMLElement>('[role="menu"]')
    if (!inner || !menu) return
    menuRef.current = menu
    menu.dataset.state = open ? "open" : "closed"
    const surface = menu.parentElement
    const layer = surface?.parentElement
    if (!surface || !layer) return

    // Chromium 131 (the e2e browser) crashes the tab when the layer root carries
    // `position-try-fallbacks` and opens in a 390px viewport.
    layer.style.setProperty("position-try-fallbacks", "none")
    layer.style.pointerEvents = "auto"

    const next = className.split(/\s+/).filter(Boolean)
    surface.classList.remove(...applied.current.filter((c) => !next.includes(c)))
    surface.classList.add(...next)
    applied.current = next
    surface.dataset.slot = slot
    surface.dataset.state = open ? "open" : "closed"
    surface.dataset.side = side
    if (!surface.id) surface.id = id
    if (style) Object.assign(surface.style, style)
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
        const items = Array.from(menu.querySelectorAll<HTMLElement>(MENU_ITEM_SELECTOR)).filter(
          (el) => el.closest('[role="menu"]') === menu && !el.hasAttribute("data-disabled")
        )
        const target = focusLastRef.current ? items[items.length - 1] : items[0]
        ;(target ?? menu).focus({ preventScroll: true })
      } else if (modality === "pointer") {
        menu.focus({ preventScroll: true })
      }
    }
  })

  React.useEffect(() => {
    const inner = ref.current
    const menu = inner?.closest<HTMLElement>('[role="menu"]')
    if (!menu) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return
      if (onEscapeRef.current) {
        const ev = new Event("escapekeydown", { cancelable: true })
        onEscapeRef.current(ev)
        if (ev.defaultPrevented) {
          e.stopPropagation()
          e.preventDefault()
          return
        }
      }
      // Ensure Escape closes even in jsdom where native popover hide does not fire toggle events.
      if (e.target instanceof Node && menu.contains(e.target)) {
        const closestMenu = (e.target as Element).closest?.('[role="menu"]')
        if (closestMenu === menu) {
          onClose()
        }
      }
    }
    menu.addEventListener("keydown", onKeyDown, true)
    return () => menu.removeEventListener("keydown", onKeyDown, true)
  }, [onClose])

  return (
    <span ref={ref} className="contents">
      {children}
    </span>
  )
}

function DropdownMenuGroup({
  className,
  ...props
}: React.ComponentProps<"div">) {
  return <AstryxDropdownMenuGroup data-slot="dropdown-menu-group" className={className} {...props} />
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
  textValue: _textValue,
  icon,
  description,
  shortcut,
  role,
  "aria-disabled": ariaDisabled,
  children,
  ...props
}: DropdownMenuItemProps) {
  const astryxMenu = useDropdownMenuContext()
  const rootCtx = React.useContext(DropdownMenuCtx)
  const itemRef = React.useRef<HTMLElement | null>(null)
  const isReachableDisabled = !disabled && (ariaDisabled === true || ariaDisabled === "true")

  React.useLayoutEffect(() => {
    const el = itemRef.current
    if (!el) return
    if (role && role !== "menuitem") {
      el.setAttribute("role", role)
    }
    if (isReachableDisabled) {
      el.setAttribute("aria-disabled", "true")
    } else if (!disabled) {
      el.removeAttribute("aria-disabled")
    }
    stripLiveRegions(el)
  })

  const handleClick = React.useCallback(
    (e: React.MouseEvent) => {
      if (disabled) {
        e.preventDefault()
        return
      }
      onClick?.(e as React.MouseEvent<HTMLDivElement>)
      const selectEvent = new Event("select", { cancelable: true })
      onSelect?.(selectEvent)
      if (!selectEvent.defaultPrevented && !e.defaultPrevented) {
        if (rootCtx) rootCtx.closedByActionRef.current = true
        astryxMenu?.closeMenu()
        rootCtx?.setOpen(false)
      }
    },
    [disabled, onClick, onSelect, astryxMenu, rootCtx]
  )

  return (
    <AstryxDropdownMenuItem
      ref={itemRef}
      data-slot="dropdown-menu-item"
      data-inset={inset || undefined}
      data-disabled={disabled ? "" : undefined}
      isDisabled={disabled}
      hasCloseOnSelect={false}
      onClick={handleClick}
      className={cn(ITEM_CLASSES, className)}
      label={
        <span className="flex w-full items-center gap-2 [&>svg]:size-4 [&>svg]:shrink-0">
          <MenuItemBody icon={icon} description={description} shortcut={shortcut}>
            {children}
          </MenuItemBody>
        </span>
      }
      {...props}
    />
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

function DropdownMenuSeparator({
  className,
  ...props
}: React.ComponentProps<"div">) {
  return (
    <AstryxDropdownMenuDivider
      data-slot="dropdown-menu-separator"
      className={cn("-mx-1 my-1 h-px bg-border", className)}
      {...props}
    />
  )
}

type DropdownMenuSubTriggerProps = React.ComponentProps<"div"> & {
  inset?: boolean
  disabled?: boolean
}

function DropdownMenuSubTrigger(_props: DropdownMenuSubTriggerProps) {
  return null
}
DropdownMenuSubTrigger.displayName = "DropdownMenuSubTrigger"

type DropdownMenuSubContentProps = React.ComponentProps<"div"> & {
  sideOffset?: number
  alignOffset?: number
  forceMount?: true
}

function DropdownMenuSubContent(_props: DropdownMenuSubContentProps) {
  return null
}
DropdownMenuSubContent.displayName = "DropdownMenuSubContent"

function SubContentMarker({
  slot,
  className,
  children,
}: {
  slot: "dropdown-menu-sub-content" | "context-menu-sub-content"
  className?: string
  children?: React.ReactNode
}) {
  const ref = React.useRef<HTMLSpanElement>(null)
  const applied = React.useRef<string[]>([])
  React.useLayoutEffect(() => {
    const inner = ref.current
    const menu = inner?.closest<HTMLElement>('[role="menu"]')
    if (!inner || !menu) return
    const layer = menu.closest<HTMLElement>("[popover]")
    if (layer) {
      layer.style.setProperty("position-try-fallbacks", "none")
      layer.style.pointerEvents = "auto"
      stripLiveRegions(layer)
    }
    const cls = cn(SURFACE_CLASSES, className)
    const next = cls.split(/\s+/).filter(Boolean)
    menu.classList.remove(...applied.current.filter((c) => !next.includes(c)))
    menu.classList.add(...next)
    applied.current = next
    menu.dataset.slot = slot
    menu.dataset.state = "open"
  })
  return (
    <span ref={ref} className="contents">
      {children}
    </span>
  )
}

function extractSubParts(children: React.ReactNode): {
  trigger?: DropdownMenuSubTriggerProps
  content?: DropdownMenuSubContentProps
} {
  let trigger: DropdownMenuSubTriggerProps | undefined
  let content: DropdownMenuSubContentProps | undefined
  const walk = (nodes: React.ReactNode) => {
    React.Children.forEach(nodes, (child) => {
      if (!React.isValidElement(child)) return
      if (child.type === React.Fragment) {
        walk((child.props as { children?: React.ReactNode }).children)
        return
      }
      if (child.type === DropdownMenuSubTrigger) {
        trigger = child.props as DropdownMenuSubTriggerProps
      } else if (child.type === DropdownMenuSubContent) {
        content = child.props as DropdownMenuSubContentProps
      }
    })
  }
  walk(children)
  return { trigger, content }
}

function DropdownMenuSub({
  onOpenChange,
  children,
}: {
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  children?: React.ReactNode
}) {
  const { trigger, content } = extractSubParts(children)
  if (!trigger) return null
  const {
    className: triggerClassName,
    inset,
    disabled,
    children: triggerChildren,
    ...triggerRest
  } = trigger

  return (
    <AstryxDropdownMenuSubMenu
      presentation="flyout"
      isDisabled={disabled}
      onOpenChange={onOpenChange}
      data-slot="dropdown-menu-sub-trigger"
      data-inset={inset || undefined}
      className={cn(SUB_TRIGGER_CLASSES, triggerClassName)}
      label={
        <span className="flex w-full items-center gap-2 [&>svg]:size-4 [&>svg]:shrink-0">
          {triggerChildren}
        </span>
      }
      {...triggerRest}
    >
      <SubContentMarker slot="dropdown-menu-sub-content" className={content?.className}>
        {content?.children}
      </SubContentMarker>
    </AstryxDropdownMenuSubMenu>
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
