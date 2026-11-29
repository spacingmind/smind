import * as React from "react"

/**
 * Where the Radix overlays (select, dropdown menu, context menu, popover, hover card) portal to. Outside a dialog that is
 * `document.body` (Radix's default, `undefined` here). Inside one of our dialogs it is a node inside the dialog itself.
 *
 * Why (ADR-0064, Wave 2): our Dialog is a native `<dialog>` shown with `showModal()`, which puts it in the browser's top layer, and
 * the top layer paints above everything that is not in it, whatever its z-index. A Radix overlay portalled to `<body>` therefore
 * opened BEHIND the dialog that contained its trigger: the list was there and invisible. Portalling into the dialog puts the
 * overlay in the same top-layer element, above its content.
 */
const OverlayContainerContext = React.createContext<HTMLElement | null>(null)

export const OverlayContainerProvider = OverlayContainerContext.Provider

export function useOverlayContainer(): HTMLElement | undefined {
  return React.useContext(OverlayContainerContext) ?? undefined
}
