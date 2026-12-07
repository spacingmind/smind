import * as React from "react"
import { createPortal } from "react-dom"
import { Slot } from "@/components/ui/slot"
import { Dialog as AstryxDialog } from "@astryxdesign/core/Dialog"

import { OverlayContainerProvider } from "@/components/ui/overlay-container"
import { cn } from "@/lib/utils"
import { Icons } from "@/lib/icons";

// jsdom lacks HTMLDialogElement.showModal/close, which Astryx calls. A no-op
// browser never takes this branch; it only keeps component tests rendering.
// (Belongs in src/test/setup.ts; moved there when that file is in scope.)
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

// Shared compound API backed by Astryx native modal content.
const DialogOpenContext = React.createContext<{
  open: boolean
  contentId: string
  setOpen: (open: boolean) => void
}>({ open: false, contentId: "", setOpen: () => {} })

function Dialog({
  open: openProp,
  defaultOpen,
  onOpenChange,
  ...props
}: { open?: boolean; defaultOpen?: boolean; onOpenChange?: (open: boolean) => void; children?: React.ReactNode; modal?: boolean }) {
  const contentId = React.useId()
  const [inner, setInner] = React.useState(!!defaultOpen)
  const controlled = openProp !== undefined
  const open = controlled ? !!openProp : inner
  const setOpen = React.useCallback(
    (next: boolean) => {
      if (!controlled) setInner(next)
      onOpenChange?.(next)
    },
    [controlled, onOpenChange]
  )
  return (
    <DialogOpenContext.Provider value={{ open, setOpen, contentId }}>
      {props.children}
    </DialogOpenContext.Provider>
  )
}

function dispatchFocusEvent(el: HTMLElement | null, type: string, handler?: (event: Event) => void) {
  const ev = new Event(type, { cancelable: true })
  if (!handler) return ev
  if (el) {
    el.addEventListener(type, handler, { once: true })
    el.dispatchEvent(ev)
  } else {
    handler(ev)
  }
  return ev
}

type ActionProps = React.ComponentProps<"button"> & { asChild?: boolean }
function DialogAction({ asChild, onClick, ...props }: ActionProps & { action: "open" | "close" }) {
  const { open, setOpen, contentId } = React.useContext(DialogOpenContext)
  const { action, ...rest } = props
  const Comp = asChild ? Slot.Root : "button"
  return <Comp {...(asChild ? {} : { type: "button" })}
    aria-haspopup={action === "open" ? "dialog" : undefined}
    aria-expanded={action === "open" ? open : undefined}
    aria-controls={action === "open" && open ? contentId : undefined}
    data-state={action === "open" ? (open ? "open" : "closed") : undefined}
    data-slot={action === "open" ? "dialog-trigger" : "dialog-close"} {...rest}
    onClick={(event: React.MouseEvent<HTMLButtonElement>) => { onClick?.(event); if (!event.defaultPrevented) setOpen(action === "open") }} />
}
function DialogTrigger(props: ActionProps) { return <DialogAction action="open" {...props} /> }
function DialogClose(props: ActionProps) { return <DialogAction action="close" {...props} /> }
function DialogPortal({ children, container }: { children?: React.ReactNode; container?: Element | DocumentFragment | null }) {
  const { open } = React.useContext(DialogOpenContext)
  return open ? createPortal(children, container ?? document.body) : null
}
function DialogOverlay({ className, ...props }: React.ComponentProps<"div">) {
  const { open, setOpen } = React.useContext(DialogOpenContext)
  return open ? <div data-slot="dialog-overlay" className={cn("fixed inset-0 z-50 bg-black/50", className)} {...props}
    onClick={(e) => { props.onClick?.(e); if (!e.defaultPrevented) setOpen(false) }} /> : null
}
type ContentProps = React.ComponentProps<"div"> & {
  showCloseButton?: boolean
  unstyled?: boolean
  onOpenAutoFocus?: (event: Event) => void
  onCloseAutoFocus?: (event: Event) => void
  onEscapeKeyDown?: (event: KeyboardEvent) => void
  onPointerDownOutside?: (event: Event) => void
  onInteractOutside?: (event: Event) => void
  forceMount?: true
}

function DialogContent({
  className,
  children,
  showCloseButton = true,
  unstyled = false,
  ref,
  ...props
}: ContentProps) {
  const { open, setOpen, contentId } = React.useContext(DialogOpenContext)
  const innerRef = React.useRef<HTMLDialogElement | null>(null)
  // A node inside the dialog for the Radix overlays opened from its content (see overlay-container.tsx).
  const [overlayRoot, setOverlayRoot] = React.useState<HTMLElement | null>(null)
  const beforeRef = React.useRef<HTMLElement | null>(null)
  if (open && !beforeRef.current) beforeRef.current = document.activeElement as HTMLElement | null
  if (!open) beforeRef.current = null
  const escapeVeto = React.useRef(false)
  const onOpenAutoFocusRef = React.useRef(props.onOpenAutoFocus)
  onOpenAutoFocusRef.current = props.onOpenAutoFocus
  const onCloseAutoFocusRef = React.useRef(props.onCloseAutoFocus)
  onCloseAutoFocusRef.current = props.onCloseAutoFocus
  const setRef = React.useCallback(
    (node: HTMLDialogElement | null) => {
      innerRef.current = node
      if (typeof ref === "function") ref(node as unknown as HTMLDivElement)
      else if (ref) (ref as React.RefObject<unknown>).current = node
    },
    [ref]
  )

  // Name the dialog from DialogTitle / DialogDescription (Radix wires these
  // ids only for its own Content).
  React.useLayoutEffect(() => {
    const el = innerRef.current
    if (!el || !open) return
    const title = el.querySelector<HTMLElement>('[data-slot="dialog-title"]')
    const desc = el.querySelector<HTMLElement>('[data-slot="dialog-description"]')
    if (title?.id) el.setAttribute("aria-labelledby", title.id)
    if (desc?.id) el.setAttribute("aria-describedby", desc.id)
  })

  const {
    onOpenAutoFocus: _a,
    onCloseAutoFocus: _b, // handled above
    onEscapeKeyDown: _c,
    onPointerDownOutside: _d,
    onInteractOutside: _e,
    forceMount: _f,
    ...rest
  } = props

  // Radix gave focus back to whatever had it before the dialog opened. The
  // content unmounts on close here (no native close()), so do it explicitly.
  React.useLayoutEffect(() => {
    if (!open) return
    // Captured while rendering (below): children's autoFocus has already moved
    // focus by the time any effect runs.
    const before = beforeRef.current
    return () => {
      const ev = dispatchFocusEvent(innerRef.current, "closeautofocus", onCloseAutoFocusRef.current)
      if (ev.defaultPrevented) return
      if (before && before !== document.body && before.isConnected) before.focus()
    }
  }, [open])

  // Radix hid everything outside the modal from assistive tech (and from
  // role queries); a native modal <dialog> only does so in real browsers.
  React.useLayoutEffect(() => {
    const el = innerRef.current
    if (!el || !open) return
    const hidden: Element[] = []
    for (let node: Element = el; node.parentElement; node = node.parentElement) {
      for (const sib of Array.from(node.parentElement.children)) {
        if (sib !== node && !sib.hasAttribute("aria-hidden") && !["SCRIPT", "STYLE"].includes(sib.tagName)) {
          sib.setAttribute("aria-hidden", "true")
          hidden.push(sib)
        }
      }
    }
    return () => hidden.forEach((n) => n.removeAttribute("aria-hidden"))
  }, [open])

  // Escape closes only the top-most dialog. A Radix layer opened earlier (the
  // settings sheet) would otherwise take the key first. Capture on window runs
  // before any document-level listener.
  React.useEffect(() => {
    const el = innerRef.current
    if (!el || !open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.isComposing) return
      const all = document.querySelectorAll('[data-slot="dialog-content"]')
      if (all[all.length - 1] !== el) return
      // Astryx's dismissal stack owns any popover above this dialog.
      if (el.querySelector('[popover]:popover-open')) return
      props.onEscapeKeyDown?.(e)
      escapeVeto.current = e.defaultPrevented
      queueMicrotask(() => { escapeVeto.current = false })
      if (e.defaultPrevented) return
      e.stopImmediatePropagation()
      e.preventDefault()
      setOpen(false)
    }
    window.addEventListener("keydown", onKey, true)
    return () => window.removeEventListener("keydown", onKey, true)
  }, [open, setOpen, props.onEscapeKeyDown])

  React.useEffect(() => {
    if (!open || !onOpenAutoFocusRef.current) return
    dispatchFocusEvent(innerRef.current, "openautofocus", onOpenAutoFocusRef.current)
  }, [open])

  // Unmount when closed (Radix did): a closed native <dialog> stays in the DOM
  // and keeps its children queryable. Costs the exit animation.
  if (!open) return null

  // Portal to <body>, as Radix's DialogContent did. An Astryx <dialog> renders in place; inside the app root it
  // would sit under the `aria-hidden` that a Radix modal (Settings, the mobile sidebar sheet) puts on that root,
  // and so be hidden from assistive tech while it is the thing on top. A node added to <body> later is not hidden.
  return createPortal(
    <AstryxDialog
      {...(rest as object)}
      ref={setRef}
      isOpen={open}
      padding={0} // our DialogHeader/Body/Footer wrapper carries p-6, as before
      onOpenChange={(next) => { if (escapeVeto.current) { escapeVeto.current = false; return }; setOpen(next) }}
      id={rest.id ?? contentId}
      data-slot="dialog-content"
      aria-labelledby={rest["aria-labelledby"]}
      role="dialog" // explicit, as Radix had it (a native <dialog> only has the implicit role)
      // Positioning, animation and focus handling now belong to Astryx; the
      // surface keeps our radius and grid so child layout is unchanged.
      // m-auto: the Tailwind preflight `* { margin: 0 }` outranks Astryx's margin:auto
      // when the cascade layers are mis-ordered; the utility centers it either way.
      // pointer-events-auto: a Radix modal layer (the mobile sidebar sheet, a popover) sets
      // `body { pointer-events: none }` and each Radix content restores `auto` on itself. A native
      // <dialog> in the top layer inherits `none` from the body, so every click inside it would land on
      // <html>. Restoring `auto` here is the Radix DialogContent behaviour this wrapper replaces.
      // border bg-background shadow-md: the surface the Radix DialogContent had. Astryx paints its own (a whiter fill, no
      // border, its own shadow), which made every dialog lighter than the page it opens over and left our own
      // controls (their fill is the page background) looking grey inside it.
      // The contents wrapper is Astryx's own overflow:hidden box; contents
      // never clips, but that empty-rect hidden box reads as clipping every
      // descendant to axe (a11y B-05 judged 0 nodes until overflow is visible).
      className={cn(unstyled ? "pointer-events-auto m-0 max-w-none max-h-none animate-none [&>div]:contents [&>div]:overflow-visible" : "pointer-events-auto m-auto w-full max-w-[calc(100%-2rem)] rounded-2xl border bg-background text-foreground shadow-md sm:max-w-lg", className, sheetResets(className))}
    >
      <OverlayContainerProvider value={overlayRoot}>
        {unstyled ? children : <div className={cn("grid grid-cols-[minmax(0,1fr)] gap-4 p-6", childLayoutClasses(className))}>{children}</div>}
      </OverlayContainerProvider>
      <div ref={setOverlayRoot} data-slot="overlay-root" />
      {showCloseButton && (
        <DialogClose
          data-slot="dialog-close"
          className="absolute top-3.5 right-3.5 flex size-7 items-center justify-center rounded-lg text-foreground-muted opacity-70 transition-opacity hover:bg-muted hover:opacity-100 focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:outline-hidden disabled:pointer-events-none [&>svg]:size-4 [&>svg]:shrink-0"
        >
          <Icons.close />
          <span className="sr-only">Close</span>
        </DialogClose>
      )}
    </AstryxDialog>,
    document.body
  )
}

/**
 * A call site that pins the dialog to the viewport (`inset-0`, optionally under a
 * variant) means the old fixed content element: it filled the area with auto size.
 * The native <dialog> additionally caps its height and keeps an auto margin, so under
 * the same variant drop both. Tailwind only emits classes it finds as literals in the
 * source, hence the explicit table of the variants call sites use.
 */
const SHEET_RESETS: Record<string, string> = {
  "inset-0": "max-h-none m-0",
  "max-[860px]:inset-0": "max-[860px]:max-h-none max-[860px]:m-0",
  "[@media(max-height:560px)]:inset-0": "[@media(max-height:560px)]:max-h-none [@media(max-height:560px)]:m-0",
}

function sheetResets(className: string | undefined): string {
  return (className ?? "")
    .split(/\s+/)
    .map((t) => SHEET_RESETS[t])
    .filter(Boolean)
    .join(" ")
}

/** Astryx wraps the children in our body grid; the `[&>*]:` child-selector utilities a call site puts on DialogContent must target that wrapper's children. */
function childLayoutClasses(className: string | undefined): string {
  return (className ?? "").split(/\s+/).filter((t) => t.startsWith("[&>")).join(" ")
}

function DialogHeader({ className, ...props }: React.ComponentProps<"div">) {
  return (
    <div
      data-slot="dialog-header"
      className={cn("flex flex-col gap-2 text-center sm:text-left pr-6", className)}
      {...props}
    />
  )
}

function DialogBody({ className, ...props }: React.ComponentProps<"div">) {
  return (
    <div
      data-slot="dialog-body"
      className={cn("grid gap-4", className)}
      {...props}
    />
  )
}

function DialogFooter({ className, ...props }: React.ComponentProps<"div">) {
  return (
    <div
      data-slot="dialog-footer"
      className={cn(
        "flex flex-col-reverse gap-2 sm:flex-row sm:justify-end",
        className
      )}
      {...props}
    />
  )
}

function DialogTitle({
  className,
  asChild,
  ...props
}: React.ComponentProps<"h2"> & { asChild?: boolean }) {
  const Comp = asChild ? Slot.Root : "h2"
  return (
    <Comp
      id={React.useId()}
      data-slot="dialog-title"
      className={cn("text-ui-lg font-semibold", className)}
      {...props}
    />
  )
}

function DialogDescription({
  className,
  asChild,
  ...props
}: React.ComponentProps<"p"> & { asChild?: boolean }) {
  const Comp = asChild ? Slot.Root : "p"
  return (
    <Comp
      id={React.useId()}
      data-slot="dialog-description"
      className={cn("text-ui-base text-muted-foreground", className)}
      {...props}
    />
  )
}

export {
  Dialog,
  DialogBody,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogOverlay,
  DialogPortal,
  DialogTitle,
  DialogTrigger,
}
