import * as React from "react"
import { createPortal } from "react-dom"
import { Slot } from "@/components/ui/slot"
import { Popover as AstryxPopover } from "@astryxdesign/core/Popover"

import { OverlayContainerProvider, useOverlayContainer } from "@/components/ui/overlay-container"
import { MenuItemBody } from "@/components/ui/menu-item-body"
import { Icons } from "@/lib/icons"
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
const TYPEAHEAD_RESET_MS = 500

interface ContextMenuContextValue {
  open: boolean
  setOpen: (next: boolean) => void
  point: { x: number; y: number }
  openAt: (point: { x: number; y: number }, modality: "pointer" | "keyboard") => void
  triggerRef: React.RefObject<HTMLElement | null>
  setTrigger: (node: HTMLElement | null) => void
  contentId: string
  menuRef: React.RefObject<HTMLElement | null>
  openModalityRef: React.RefObject<"pointer" | "keyboard">
  onCloseAutoFocusRef: React.RefObject<((event: Event) => void) | undefined>
}

const ContextMenuCtx = React.createContext<ContextMenuContextValue | null>(null)

function useContextMenuCtx(name: string): ContextMenuContextValue {
  const ctx = React.useContext(ContextMenuCtx)
  if (!ctx) throw new Error(`${name} must be used within <ContextMenu>`)
  return ctx
}

interface SubContextValue {
  open: boolean
  setOpen: (next: boolean) => void
  triggerRef: React.RefObject<HTMLElement | null>
  setTrigger: (node: HTMLElement | null) => void
  openModalityRef: React.RefObject<"pointer" | "keyboard">
}

const SubCtx = React.createContext<SubContextValue | null>(null)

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

/**
 * Compound API kept from Radix on top of Astryx's Popover top-layer surface.
 * ContextMenuTrigger uses Slot.Root (zero extra wrapper div around row surfaces)
 * and ContextMenuContent portals a 1x1 fixed cursor anchor + Astryx Popover into
 * useOverlayContainer() ?? document.body.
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
  const menuRef = React.useRef<HTMLElement | null>(null)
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
      menuRef,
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
  const { open, setOpen, point, contentId, menuRef, openModalityRef, onCloseAutoFocusRef } =
    useContextMenuCtx("ContextMenuContent")
  const container = useOverlayContainer()
  const anchorRef = React.useRef<HTMLButtonElement | null>(null)
  const [overlayRoot, setOverlayRoot] = React.useState<HTMLElement | null>(null)

  onCloseAutoFocusRef.current = onCloseAutoFocus

  const closeMenu = React.useCallback(() => setOpen(false), [setOpen])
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
      closeMenu()
    }
    document.addEventListener("keydown", onDocKeyDown, true)
    return () => document.removeEventListener("keydown", onDocKeyDown, true)
  }, [open, closeMenu])

  const handleKeyDown = useMenuKeyboard({
    menuRef,
    onClose: closeMenu,
    onEscapeKeyDown,
  })

  if (!open) return null

  return createPortal(
    <>
      <button
        ref={anchorRef}
        type="button"
        tabIndex={-1}
        aria-hidden="true"
        style={{
          position: "fixed",
          left: `${point.x}px`,
          top: `${point.y}px`,
          width: "1px",
          height: "1px",
          padding: 0,
          border: 0,
          opacity: 0,
          pointerEvents: "none",
        }}
      />
      <AstryxPopover
        anchorRef={anchorRef as React.RefObject<HTMLElement>}
        placement="below"
        alignment="start"
        isOpen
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
          <ContextSurfaceMarker
            id={contentId}
            menuRef={menuRef}
            extra={props as Record<string, unknown>}
            openModalityRef={openModalityRef}
            onKeyDown={handleKeyDown}
          >
            <OverlayContainerProvider value={overlayRoot}>
              {children}
            </OverlayContainerProvider>
            <div ref={setOverlayRoot} data-slot="overlay-root" className="absolute" />
          </ContextSurfaceMarker>
        }
      />
    </>,
    container ?? document.body
  )
}

function ContextSurfaceMarker({
  id,
  menuRef,
  extra,
  openModalityRef,
  onKeyDown,
  children,
}: {
  id: string
  menuRef: React.RefObject<HTMLElement | null>
  extra: Record<string, unknown>
  openModalityRef: React.RefObject<"pointer" | "keyboard">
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
    layer.style.setProperty("position-try-fallbacks", "none")
    layer.style.pointerEvents = "auto"

    surface.dataset.slot = "context-menu-content"
    surface.dataset.state = "open"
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
      if (openModalityRef.current === "keyboard") {
        const items = getFocusableMenuItems(menu)
        ;(items[0] ?? menu).focus({ preventScroll: true })
      } else {
        menu.focus({ preventScroll: true })
      }
    }
  })

  return (
    <div
      ref={localMenuRef}
      role="menu"
      tabIndex={-1}
      data-state="open"
      onKeyDown={onKeyDown}
      onContextMenu={(e) => e.preventDefault()}
      className="flex flex-col gap-0.5 bg-transparent! p-0! border-0! shadow-none! rounded-none! outline-none!"
    >
      {children}
    </div>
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
  onPointerMove,
  textValue: _textValue,
  icon,
  description,
  shortcut,
  role = "menuitem",
  "aria-disabled": ariaDisabled,
  children,
  ...props
}: ContextMenuItemProps) {
  const rootCtx = React.useContext(ContextMenuCtx)
  const subCtx = React.useContext(SubCtx)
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
        rootCtx?.setOpen(false)
      }
    },
    [disabled, onClick, onSelect, rootCtx, subCtx]
  )

  return (
    <div
      role={role}
      tabIndex={-1}
      data-slot="context-menu-item"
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

function ContextMenuSeparator({ className, ...props }: React.ComponentProps<"div">) {
  return (
    <div
      role="separator"
      aria-orientation="horizontal"
      data-slot="context-menu-separator"
      className={cn("bg-border -mx-1 my-1 h-px", className)}
      {...props}
    />
  )
}

function ContextMenuSub({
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

  const value = React.useMemo<SubContextValue>(
    () => ({ open, setOpen, triggerRef, setTrigger, openModalityRef }),
    [open, setOpen, setTrigger]
  )

  return <SubCtx.Provider value={value}>{children}</SubCtx.Provider>
}

function ContextMenuSubTrigger({
  className,
  disabled = false,
  onClick,
  onKeyDown,
  onPointerEnter,
  onPointerMove,
  children,
  ...props
}: React.ComponentProps<"div"> & { disabled?: boolean }) {
  const sub = React.useContext(SubCtx)
  if (!sub) throw new Error("ContextMenuSubTrigger must be used within <ContextMenuSub>")

  return (
    <div
      ref={sub.setTrigger}
      role="menuitem"
      tabIndex={-1}
      aria-haspopup="menu"
      aria-expanded={sub.open}
      data-slot="context-menu-sub-trigger"
      data-state={sub.open ? "open" : "closed"}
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

function ContextMenuSubContent({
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
  const sub = React.useContext(SubCtx)
  if (!sub) throw new Error("ContextMenuSubContent must be used within <ContextMenuSub>")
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
      className={cn(SUB_SURFACE_CLASSES, className)}
      style={style}
      content={
        <SubSurfaceMarker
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
  menuRef,
  extra,
  openModalityRef,
  onKeyDown,
  children,
}: {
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
    surface.dataset.slot = "context-menu-sub-content"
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
  ContextMenu,
  ContextMenuTrigger,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuSub,
  ContextMenuSubContent,
  ContextMenuSubTrigger,
}
