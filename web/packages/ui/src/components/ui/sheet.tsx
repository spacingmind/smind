import * as React from "react"
import { createPortal } from "react-dom"
import { Dialog as AstryxDialog } from "@astryxdesign/core/Dialog"

import { Button } from "@/components/ui/button"
import { OverlayContainerProvider } from "@/components/ui/overlay-container"
import { Icons } from "@/lib/icons"
import { cn } from "@/lib/utils"

// jsdom lacks HTMLDialogElement.showModal/close, which Astryx Drawer calls.
if (typeof HTMLDialogElement !== "undefined") {
  const proto = HTMLDialogElement.prototype
  if (typeof proto.showModal !== "function") {
    proto.showModal = function showModal(this: HTMLDialogElement) {
      this.setAttribute("open", "")
    }
  }
  if (typeof proto.close !== "function") {
    proto.close = function close(this: HTMLDialogElement) {
      this.removeAttribute("open")
    }
  }
}

const FOCUSABLE_SELECTOR =
  "button:not(:disabled), [href], input:not(:disabled), select:not(:disabled), textarea:not(:disabled), [tabindex]:not([tabindex='-1'])"

interface SheetContextValue {
  open: boolean
  setOpen: (open: boolean) => void
  titleId: string
  descriptionId: string
}

const SheetContext = React.createContext<SheetContextValue>({
  open: false,
  setOpen: () => {},
  titleId: "",
  descriptionId: "",
})

function composeRefs<T>(...refs: Array<React.Ref<T> | undefined>) {
  return (node: T | null) => {
    for (const r of refs) {
      if (typeof r === "function") r(node)
      else if (r) (r as React.RefObject<T | null>).current = node
    }
  }
}

function mergeSlotProps(
  slotProps: Record<string, unknown>,
  childProps: Record<string, unknown>
): Record<string, unknown> {
  const merged: Record<string, unknown> = { ...slotProps, ...childProps }
  for (const key of Object.keys(slotProps)) {
    const slotVal = slotProps[key]
    const childVal = childProps[key]
    if (key === "className") {
      merged[key] = cn(slotVal as string | undefined, childVal as string | undefined)
    } else if (key === "style") {
      merged[key] = { ...(slotVal as React.CSSProperties), ...(childVal as React.CSSProperties) }
    } else if (
      /^on[A-Z]/.test(key) &&
      typeof slotVal === "function" &&
      typeof childVal === "function"
    ) {
      merged[key] = (...args: unknown[]) => {
        ;(childVal as (...a: unknown[]) => void)(...args)
        ;(slotVal as (...a: unknown[]) => void)(...args)
      }
    }
  }
  return merged
}

function SheetSlot({
  children,
  ref,
  ...props
}: React.HTMLAttributes<HTMLElement> & {
  children?: React.ReactNode
  ref?: React.Ref<HTMLElement>
}) {
  if (!React.isValidElement<Record<string, unknown>>(children)) return null
  const childRef = (children.props as { ref?: React.Ref<HTMLElement> }).ref
  return React.cloneElement(children, {
    ...mergeSlotProps(props as Record<string, unknown>, children.props),
    ref: composeRefs(ref, childRef),
  })
}

function Sheet({
  open: openProp,
  defaultOpen = false,
  onOpenChange,
  children,
}: {
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  modal?: boolean
  children?: React.ReactNode
}) {
  const [inner, setInner] = React.useState(!!defaultOpen)
  const controlled = openProp !== undefined
  const open = controlled ? !!openProp : inner
  const baseId = React.useId()

  const setOpen = React.useCallback(
    (next: boolean) => {
      if (!controlled) setInner(next)
      onOpenChange?.(next)
    },
    [controlled, onOpenChange]
  )

  const ctx = React.useMemo<SheetContextValue>(
    () => ({
      open,
      setOpen,
      titleId: `${baseId}-title`,
      descriptionId: `${baseId}-description`,
    }),
    [open, setOpen, baseId]
  )

  return <SheetContext.Provider value={ctx}>{children}</SheetContext.Provider>
}

function SheetTrigger({
  asChild = false,
  onClick,
  ref,
  ...props
}: React.ComponentProps<"button"> & { asChild?: boolean }) {
  const { open, setOpen } = React.useContext(SheetContext)
  const handleClick = (e: React.MouseEvent<HTMLButtonElement>) => {
    onClick?.(e)
    if (!e.defaultPrevented) setOpen(true)
  }

  if (asChild) {
    return (
      <SheetSlot
        data-slot="sheet-trigger"
        data-state={open ? "open" : "closed"}
        ref={ref as React.Ref<HTMLElement>}
        onClick={handleClick as unknown as React.MouseEventHandler<HTMLElement>}
        {...(props as React.HTMLAttributes<HTMLElement>)}
      />
    )
  }

  return (
    <button
      type="button"
      ref={ref}
      data-slot="sheet-trigger"
      data-state={open ? "open" : "closed"}
      onClick={handleClick}
      {...props}
    />
  )
}

function SheetClose({
  asChild = false,
  onClick,
  ref,
  ...props
}: React.ComponentProps<"button"> & { asChild?: boolean }) {
  const { setOpen } = React.useContext(SheetContext)
  const handleClick = (e: React.MouseEvent<HTMLButtonElement>) => {
    onClick?.(e)
    if (!e.defaultPrevented) setOpen(false)
  }

  if (asChild) {
    return (
      <SheetSlot
        data-slot="sheet-close"
        ref={ref as React.Ref<HTMLElement>}
        onClick={handleClick as unknown as React.MouseEventHandler<HTMLElement>}
        {...(props as React.HTMLAttributes<HTMLElement>)}
      />
    )
  }

  return (
    <button
      type="button"
      ref={ref}
      data-slot="sheet-close"
      onClick={handleClick}
      {...props}
    />
  )
}

type SheetContentProps = Omit<React.ComponentProps<"div">, "ref"> & {
  ref?: React.Ref<HTMLDialogElement>
  side?: "top" | "right" | "bottom" | "left"
  showCloseButton?: boolean
  onOpenAutoFocus?: (event: Event) => void
  onCloseAutoFocus?: (event: Event) => void
  onEscapeKeyDown?: (event: Event) => void
  onPointerDownOutside?: (event: Event) => void
  onInteractOutside?: (event: Event) => void
  forceMount?: true
}

function SheetContent({
  className,
  children,
  side = "right",
  showCloseButton = true,
  ref,
  onOpenAutoFocus,
  onCloseAutoFocus,
  onEscapeKeyDown,
  onPointerDownOutside: _onPointerDownOutside,
  onInteractOutside: _onInteractOutside,
  forceMount: _forceMount,
  "aria-label": ariaLabel,
  ...props
}: SheetContentProps) {
  const { open, setOpen, titleId } = React.useContext(SheetContext)
  const innerRef = React.useRef<HTMLDialogElement | null>(null)
  const [overlayRoot, setOverlayRoot] = React.useState<HTMLElement | null>(null)
  const beforeRef = React.useRef<HTMLElement | null>(null)
  if (open && !beforeRef.current) {
    beforeRef.current = document.activeElement as HTMLElement | null
  }
  if (!open) beforeRef.current = null

  const onOpenAutoFocusRef = React.useRef(onOpenAutoFocus)
  onOpenAutoFocusRef.current = onOpenAutoFocus
  const onCloseAutoFocusRef = React.useRef(onCloseAutoFocus)
  onCloseAutoFocusRef.current = onCloseAutoFocus
  const onEscapeKeyDownRef = React.useRef(onEscapeKeyDown)
  onEscapeKeyDownRef.current = onEscapeKeyDown

  const setRef = React.useCallback(
    (node: HTMLDialogElement | null) => {
      innerRef.current = node
      if (typeof ref === "function") ref(node)
      else if (ref) (ref as React.RefObject<HTMLDialogElement | null>).current = node
    },
    [ref]
  )

  // Wire aria-labelledby / aria-describedby from SheetTitle / SheetDescription
  // and strip any aria-live / role="status" region inside the dialog (Rule #2).
  React.useLayoutEffect(() => {
    const el = innerRef.current
    if (!el || !open) return
    const title = el.querySelector<HTMLElement>('[data-slot="sheet-title"]')
    const desc = el.querySelector<HTMLElement>('[data-slot="sheet-description"]')
    if (title?.id) {
      el.setAttribute("aria-labelledby", title.id)
      if (!ariaLabel) el.removeAttribute("aria-label")
    } else if (!ariaLabel && el.getAttribute("aria-labelledby") === titleId) {
      el.removeAttribute("aria-labelledby")
    }
    if (desc?.id && !el.hasAttribute("aria-describedby")) {
      el.setAttribute("aria-describedby", desc.id)
    }
    el.querySelectorAll('[aria-live], [role="status"]').forEach((n) => {
      n.removeAttribute("aria-live")
      if (n.getAttribute("role") === "status") n.setAttribute("role", "presentation")
    })
  })

  // Handle onOpenAutoFocus on open.
  React.useLayoutEffect(() => {
    const el = innerRef.current
    if (!el || !open || !onOpenAutoFocusRef.current) return
    const ev = new Event("openautofocus", { cancelable: true })
    onOpenAutoFocusRef.current(ev)
    if (ev.defaultPrevented) return
    const first = el.querySelector<HTMLElement>(FOCUSABLE_SELECTOR)
    ;(first ?? el).focus()
  }, [open])

  // Return focus to the element focused before the sheet opened.
  React.useLayoutEffect(() => {
    if (!open) return
    const before = beforeRef.current
    return () => {
      const ev = new Event("closeautofocus", { cancelable: true })
      onCloseAutoFocusRef.current?.(ev)
      if (ev.defaultPrevented) return
      if (before && before !== document.body && before.isConnected) before.focus()
    }
  }, [open])

  // Hide siblings outside the modal from assistive tech in jsdom (real browsers
  // already mark inert via showModal()).
  React.useLayoutEffect(() => {
    const el = innerRef.current
    if (!el || !open) return
    const hidden: Element[] = []
    for (let node: Element = el; node.parentElement; node = node.parentElement) {
      for (const sib of Array.from(node.parentElement.children)) {
        if (
          sib !== node &&
          !sib.hasAttribute("aria-hidden") &&
          !["SCRIPT", "STYLE"].includes(sib.tagName)
        ) {
          sib.setAttribute("aria-hidden", "true")
          hidden.push(sib)
        }
      }
    }
    return () => hidden.forEach((n) => n.removeAttribute("aria-hidden"))
  }, [open])

  // Escape closes only the top-most open <dialog>, and yields to an open Astryx
  // dropdown/context menu portalled inside this sheet's overlay-root.
  React.useEffect(() => {
    const el = innerRef.current
    if (!el || !open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.isComposing) return
      const all = document.querySelectorAll("dialog[open]")
      if (all[all.length - 1] !== el) return
      if (
        el.querySelector(
          '[data-slot="dropdown-menu-content"], [data-slot="context-menu-content"], [data-slot="dropdown-menu-sub-content"], [data-slot="context-menu-sub-content"]'
        )
      ) {
        return
      }
      const ev = new Event("escapekeydown", { cancelable: true })
      onEscapeKeyDownRef.current?.(ev)
      // A page inside the sheet can consume Escape. Suppress native dialog dismissal too.
      e.stopImmediatePropagation()
      e.preventDefault()
      if (!ev.defaultPrevented) setOpen(false)
    }
    window.addEventListener("keydown", onKey, true)
    return () => window.removeEventListener("keydown", onKey, true)
  }, [open, setOpen])

  if (!open) return null

  const hideCloseViaClass = (className ?? "").includes("[&>button]:hidden")

  return createPortal(
    <AstryxDialog
      data-slot="sheet-content"
      {...(props as object)}
      ref={setRef}
      isOpen={open}
      onOpenChange={(next) => setOpen(next)}
      padding={0}
      aria-label={ariaLabel}
      aria-labelledby={ariaLabel ? undefined : titleId}
      role="dialog"
      data-side={side}
      data-state="open"
      className={cn(
        "pointer-events-auto fixed z-50 m-0 flex max-h-none max-w-none animate-none flex-col gap-4 rounded-none bg-popover bg-clip-padding text-ui-sm text-popover-foreground shadow-md",
        "data-[side=left]:inset-y-0 data-[side=left]:left-0 data-[side=left]:right-auto data-[side=left]:h-full data-[side=left]:w-3/4 data-[side=left]:border-r data-[side=left]:sm:max-w-sm",
        "data-[side=right]:inset-y-0 data-[side=right]:right-0 data-[side=right]:left-auto data-[side=right]:h-full data-[side=right]:w-3/4 data-[side=right]:border-l data-[side=right]:sm:max-w-sm",
        "data-[side=bottom]:inset-x-0 data-[side=bottom]:top-auto data-[side=bottom]:bottom-0 data-[side=bottom]:h-auto data-[side=bottom]:w-full data-[side=bottom]:border-t",
        "data-[side=top]:inset-x-0 data-[side=top]:top-0 data-[side=top]:bottom-auto data-[side=top]:h-auto data-[side=top]:w-full data-[side=top]:border-b",
        "[&>div]:flex [&>div]:flex-col [&>div]:gap-[inherit] [&>div]:bg-transparent",
        className
      )}
    >
      <OverlayContainerProvider value={overlayRoot}>
        {children}
      </OverlayContainerProvider>
      <div ref={setOverlayRoot} data-slot="overlay-root" />
      {showCloseButton && !hideCloseViaClass && (
        <Button
          variant="ghost"
          data-slot="sheet-close"
          className="absolute top-3 right-3"
          size="icon-sm"
          onClick={() => setOpen(false)}
        >
          <Icons.close />
          <span className="sr-only">Close</span>
        </Button>
      )}
    </AstryxDialog>,
    document.body
  )
}

function SheetHeader({ className, ...props }: React.ComponentProps<"div">) {
  return (
    <div
      data-slot="sheet-header"
      className={cn("flex flex-col gap-0.5 p-4", className)}
      {...props}
    />
  )
}

function SheetFooter({ className, ...props }: React.ComponentProps<"div">) {
  return (
    <div
      data-slot="sheet-footer"
      className={cn("mt-auto flex flex-col gap-2 p-4", className)}
      {...props}
    />
  )
}

function SheetTitle({
  className,
  id,
  ...props
}: React.ComponentProps<"h2">) {
  const { titleId } = React.useContext(SheetContext)
  return (
    <h2
      id={id ?? titleId}
      data-slot="sheet-title"
      className={cn(
        "text-ui-lg font-medium text-foreground",
        className
      )}
      {...props}
    />
  )
}

function SheetDescription({
  className,
  id,
  ...props
}: React.ComponentProps<"p">) {
  const { descriptionId } = React.useContext(SheetContext)
  return (
    <p
      id={id ?? descriptionId}
      data-slot="sheet-description"
      className={cn("text-ui-sm text-muted-foreground", className)}
      {...props}
    />
  )
}

export {
  Sheet,
  SheetTrigger,
  SheetClose,
  SheetContent,
  SheetHeader,
  SheetFooter,
  SheetTitle,
  SheetDescription,
}
