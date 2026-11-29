import * as React from "react"
import { createPortal } from "react-dom"
import { Slot } from "radix-ui"
import {
  DropdownMenu as AstryxDropdownMenu,
  DropdownMenuDivider as AstryxDropdownMenuDivider,
  DropdownMenuItem as AstryxDropdownMenuItem,
  DropdownMenuSubMenu as AstryxDropdownMenuSubMenu,
  useDropdownMenuContext,
  type DropdownMenuTriggerProps,
} from "@astryxdesign/core/DropdownMenu"

import { OverlayContainerProvider, useOverlayContainer } from "@/components/ui/overlay-container"
import { MenuItemBody } from "@/components/ui/menu-item-body"
import { cn } from "@/lib/utils"

const SURFACE_CLASSES =
  "bg-menu data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0 z-50 flex min-w-[10rem] flex-col gap-0.5 overflow-hidden rounded-lg border p-1 shadow-md pointer-events-auto"

const SUB_SURFACE_CLASSES =
  "bg-menu data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0 z-50 flex min-w-[8rem] flex-col gap-0.5 overflow-hidden rounded-lg border p-1 shadow-md pointer-events-auto"

const ITEM_CLASSES =
  "focus:bg-menu-hover data-[disabled]:pointer-events-none data-[disabled]:opacity-50 relative flex cursor-default items-center gap-2 rounded-md px-2 py-1.5 text-ui-base outline-hidden select-none [&_svg]:size-4 [&_svg]:shrink-0"

const SUB_TRIGGER_CLASSES =
  "focus:bg-menu-hover data-[state=open]:bg-menu-hover flex cursor-default items-center gap-2 rounded-md px-2 py-1.5 text-ui-base outline-hidden select-none [&>svg]:size-4 [&>svg]:shrink-0"

const MENU_ITEM_SELECTOR = '[role="menuitem"], [role="menuitemradio"], [role="menuitemcheckbox"]'

interface ContextMenuContextValue {
  open: boolean
  setOpen: (next: boolean) => void
  point: { x: number; y: number }
  openAt: (point: { x: number; y: number }, modality: "pointer" | "keyboard") => void
  triggerRef: React.RefObject<HTMLElement | null>
  setTrigger: (node: HTMLElement | null) => void
  contentId: string
  openModalityRef: React.RefObject<"pointer" | "keyboard">
  onCloseAutoFocusRef: React.RefObject<((event: Event) => void) | undefined>
}

const ContextMenuCtx = React.createContext<ContextMenuContextValue | null>(null)

function useContextMenuCtx(name: string): ContextMenuContextValue {
  const ctx = React.useContext(ContextMenuCtx)
  if (!ctx) throw new Error(`${name} must be used within <ContextMenu>`)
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

/**
 * Compound API kept from Radix on top of Astryx's menu surface. ContextMenuTrigger
 * uses Slot.Root (no extra wrapper div around row surfaces) and ContextMenuContent
 * portals a 1x1 fixed cursor anchor + Astryx menu into useOverlayContainer() ?? document.body.
 */
function ContextMenu({
  onOpenChange,
  modal: _modal,
  dir: _dir,
  children,
}: {
  onOpenChange?: (open: boolean) => void
  modal?: boolean
  dir?: "ltr" | "rtl"
  children?: React.ReactNode
}) {
  const [open, setOpenState] = React.useState(false)
  const [point, setPoint] = React.useState({ x: 0, y: 0 })
  const latest = React.useRef({ open, onOpenChange })
  latest.current = { open, onOpenChange }

  const setOpen = React.useCallback((next: boolean) => {
    const cur = latest.current
    if (next === cur.open) return
    cur.open = next
    setOpenState(next)
    cur.onOpenChange?.(next)
  }, [])

  const openModalityRef = React.useRef<"pointer" | "keyboard">("pointer")
  const openAt = React.useCallback(
    (nextPoint: { x: number; y: number }, modality: "pointer" | "keyboard") => {
      openModalityRef.current = modality
      setPoint(nextPoint)
      setOpen(true)
    },
    [setOpen]
  )

  const triggerRef = React.useRef<HTMLElement | null>(null)
  const setTrigger = React.useCallback((node: HTMLElement | null) => {
    triggerRef.current = node
  }, [])

  const contentId = React.useId()
  const onCloseAutoFocusRef = React.useRef<((event: Event) => void) | undefined>(undefined)
  const prevOpenRef = React.useRef(open)

  React.useLayoutEffect(() => {
    const wasOpen = prevOpenRef.current
    prevOpenRef.current = open
    if (wasOpen && !open) {
      const ev = new Event("closeautofocus", { cancelable: true })
      onCloseAutoFocusRef.current?.(ev)
      if (!ev.defaultPrevented && triggerRef.current?.isConnected) {
        const active = document.activeElement
        if (active == null || active === document.body || active === document.documentElement) {
          triggerRef.current.focus({ preventScroll: true })
        }
      }
    }
  }, [open])

  const value = React.useMemo<ContextMenuContextValue>(
    () => ({
      open,
      setOpen,
      point,
      openAt,
      triggerRef,
      setTrigger,
      contentId,
      openModalityRef,
      onCloseAutoFocusRef,
    }),
    [open, setOpen, point, openAt, setTrigger, contentId]
  )

  return <ContextMenuCtx.Provider value={value}>{children}</ContextMenuCtx.Provider>
}

function ContextMenuTrigger({
  asChild = false,
  disabled = false,
  ref,
  onContextMenu,
  onKeyDown,
  ...props
}: React.ComponentProps<"span"> & { asChild?: boolean; disabled?: boolean }) {
  const { open, openAt, setTrigger } = useContextMenuCtx("ContextMenuTrigger")
  const Comp = asChild ? Slot.Root : "span"

  return (
    <Comp
      data-slot="context-menu-trigger"
      data-state={open ? "open" : "closed"}
      {...props}
      ref={composeRefs<HTMLElement>(ref as React.Ref<HTMLElement>, setTrigger)}
      onContextMenu={(e: React.MouseEvent<HTMLElement>) => {
        onContextMenu?.(e)
        if (e.defaultPrevented || disabled) return
        e.preventDefault()
        openAt({ x: e.clientX, y: e.clientY }, "pointer")
      }}
      onKeyDown={(e: React.KeyboardEvent<HTMLElement>) => {
        onKeyDown?.(e)
        if (e.defaultPrevented || disabled) return
        if (e.key === "ContextMenu" || (e.shiftKey && e.key === "F10")) {
          e.preventDefault()
          const rect = e.currentTarget.getBoundingClientRect()
          openAt({ x: Math.max(0, rect.left + 8), y: Math.max(0, rect.bottom) }, "keyboard")
        }
      }}
    />
  )
}

function AnchorBridge({
  triggerProps,
  anchorRef,
}: {
  triggerProps: DropdownMenuTriggerProps
  anchorRef: React.RefObject<HTMLElement | null>
}) {
  React.useLayoutEffect(() => {
    const node = anchorRef.current
    if (node) triggerProps.ref(node)
    return () => {
      triggerProps.ref(null)
    }
  }, [triggerProps.ref, anchorRef])
  return null
}

type ContextMenuContentProps = Omit<React.ComponentProps<"div">, "ref"> & {
  loop?: boolean
  onCloseAutoFocus?: (event: Event) => void
  onEscapeKeyDown?: (event: Event) => void
  onPointerDownOutside?: (event: Event) => void
  onInteractOutside?: (event: Event) => void
  onFocusOutside?: (event: Event) => void
  collisionPadding?: number | Partial<Record<"top" | "right" | "bottom" | "left", number>>
  avoidCollisions?: boolean
  hideWhenDetached?: boolean
  sticky?: "partial" | "always"
  forceMount?: true
}

function ContextMenuContent({
  className,
  style,
  children,
  loop: _loop,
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
}: ContextMenuContentProps) {
  const { open, setOpen, point, contentId, openModalityRef, onCloseAutoFocusRef } =
    useContextMenuCtx("ContextMenuContent")
  const container = useOverlayContainer()
  const anchorRef = React.useRef<HTMLSpanElement | null>(null)
  const [overlayRoot, setOverlayRoot] = React.useState<HTMLElement | null>(null)

  onCloseAutoFocusRef.current = onCloseAutoFocus

  if (!open) return null

  return createPortal(
    <>
      <span
        ref={anchorRef}
        aria-hidden="true"
        style={{
          position: "fixed",
          left: `${point.x}px`,
          top: `${point.y}px`,
          width: "1px",
          height: "1px",
          pointerEvents: "none",
        }}
      />
      <AstryxDropdownMenu
        presentation="popover"
        placement="below"
        alignment="start"
        isMenuOpen
        onOpenChange={(next) => {
          if (!next) setOpen(false)
        }}
        renderTrigger={(tp) => <AnchorBridge triggerProps={tp} anchorRef={anchorRef} />}
        className="flex flex-col gap-0.5 bg-transparent! p-0! border-0! shadow-none! rounded-none! max-h-none!"
      >
        <ContextSurfaceMarker
          id={contentId}
          className={cn(SURFACE_CLASSES, className)}
          style={style}
          extra={props as Record<string, unknown>}
          openModalityRef={openModalityRef}
          onEscapeKeyDown={onEscapeKeyDown}
          onClose={() => setOpen(false)}
        >
          <OverlayContainerProvider value={overlayRoot}>
            {children}
          </OverlayContainerProvider>
          <div ref={setOverlayRoot} data-slot="overlay-root" className="absolute" />
        </ContextSurfaceMarker>
      </AstryxDropdownMenu>
    </>,
    container ?? document.body
  )
}

function ContextSurfaceMarker({
  id,
  className,
  style,
  extra,
  openModalityRef,
  onEscapeKeyDown,
  onClose,
  children,
}: {
  id: string
  className: string
  style?: React.CSSProperties
  extra: Record<string, unknown>
  openModalityRef: React.RefObject<"pointer" | "keyboard">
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
    const surface = menu.parentElement
    const layer = surface?.parentElement
    if (!surface || !layer) return

    layer.style.setProperty("position-try-fallbacks", "none")
    layer.style.pointerEvents = "auto"

    const next = className.split(/\s+/).filter(Boolean)
    surface.classList.remove(...applied.current.filter((c) => !next.includes(c)))
    surface.classList.add(...next)
    applied.current = next
    surface.dataset.slot = "context-menu-content"
    surface.dataset.state = "open"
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
      if (openModalityRef.current === "keyboard") {
        const first = Array.from(menu.querySelectorAll<HTMLElement>(MENU_ITEM_SELECTOR)).find(
          (el) => el.closest('[role="menu"]') === menu && !el.hasAttribute("data-disabled")
        )
        ;(first ?? menu).focus({ preventScroll: true })
      } else {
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

type ContextMenuItemProps = Omit<React.ComponentProps<"div">, "onSelect"> & {
  disabled?: boolean
  onSelect?: (event: Event) => void
  textValue?: string
  icon?: React.ReactNode
  description?: React.ReactNode
  shortcut?: string
}

function ContextMenuItem({
  className,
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
}: ContextMenuItemProps) {
  const astryxMenu = useDropdownMenuContext()
  const rootCtx = React.useContext(ContextMenuCtx)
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
        astryxMenu?.closeMenu()
        rootCtx?.setOpen(false)
      }
    },
    [disabled, onClick, onSelect, astryxMenu, rootCtx]
  )

  return (
    <AstryxDropdownMenuItem
      ref={itemRef}
      data-slot="context-menu-item"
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

function ContextMenuSeparator({
  className,
  ...props
}: React.ComponentProps<"div">) {
  return (
    <AstryxDropdownMenuDivider
      data-slot="context-menu-separator"
      className={cn("bg-border -mx-1 my-1 h-px", className)}
      {...props}
    />
  )
}

type ContextMenuSubTriggerProps = React.ComponentProps<"div"> & {
  disabled?: boolean
}

function ContextMenuSubTrigger(_props: ContextMenuSubTriggerProps) {
  return null
}
ContextMenuSubTrigger.displayName = "ContextMenuSubTrigger"

type ContextMenuSubContentProps = React.ComponentProps<"div"> & {
  sideOffset?: number
  alignOffset?: number
  forceMount?: true
}

function ContextMenuSubContent(_props: ContextMenuSubContentProps) {
  return null
}
ContextMenuSubContent.displayName = "ContextMenuSubContent"

function SubContentMarker({
  className,
  children,
}: {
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
    const cls = cn(SUB_SURFACE_CLASSES, className)
    const next = cls.split(/\s+/).filter(Boolean)
    menu.classList.remove(...applied.current.filter((c) => !next.includes(c)))
    menu.classList.add(...next)
    applied.current = next
    menu.dataset.slot = "context-menu-sub-content"
    menu.dataset.state = "open"
  })
  return (
    <span ref={ref} className="contents">
      {children}
    </span>
  )
}

function extractSubParts(children: React.ReactNode): {
  trigger?: ContextMenuSubTriggerProps
  content?: ContextMenuSubContentProps
} {
  let trigger: ContextMenuSubTriggerProps | undefined
  let content: ContextMenuSubContentProps | undefined
  const walk = (nodes: React.ReactNode) => {
    React.Children.forEach(nodes, (child) => {
      if (!React.isValidElement(child)) return
      if (child.type === React.Fragment) {
        walk((child.props as { children?: React.ReactNode }).children)
        return
      }
      if (child.type === ContextMenuSubTrigger) {
        trigger = child.props as ContextMenuSubTriggerProps
      } else if (child.type === ContextMenuSubContent) {
        content = child.props as ContextMenuSubContentProps
      }
    })
  }
  walk(children)
  return { trigger, content }
}

function ContextMenuSub({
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
    disabled,
    children: triggerChildren,
    ...triggerRest
  } = trigger

  return (
    <AstryxDropdownMenuSubMenu
      presentation="flyout"
      isDisabled={disabled}
      onOpenChange={onOpenChange}
      data-slot="context-menu-sub-trigger"
      className={cn(SUB_TRIGGER_CLASSES, triggerClassName)}
      label={
        <span className="flex w-full items-center gap-2 [&>svg]:size-4 [&>svg]:shrink-0">
          {triggerChildren}
        </span>
      }
      {...triggerRest}
    >
      <SubContentMarker className={content?.className}>
        {content?.children}
      </SubContentMarker>
    </AstryxDropdownMenuSubMenu>
  )
}

export {
  ContextMenu,
  ContextMenuTrigger,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuSub,
  ContextMenuSubContent,
  ContextMenuSubTrigger,
}
