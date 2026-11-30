type Side = "top" | "right" | "bottom" | "left"
type Align = "start" | "center" | "end"

export function hasTransformedAncestor(el: HTMLElement | null): boolean {
  for (let cur = el?.parentElement; cur && cur !== document.documentElement; cur = cur.parentElement) {
    const cs = window.getComputedStyle(cur)
    if ((cs.transform && cs.transform !== "none") || (cs.translate && cs.translate !== "none")) return true
  }
  return false
}

export function positionLayerFromRect(layer: HTMLElement, trigger: HTMLElement, side: Side, align: Align, sideOffset: number) {
  const r = trigger.getBoundingClientRect()
  if (r.width === 0 && r.height === 0) return
  layer.style.setProperty("position-anchor", "none", "important")
  layer.style.setProperty("margin", "0", "important")
  for (const prop of ["top", "bottom", "left", "right", "transform"]) layer.style.removeProperty(prop)
  // Clear stale coordinates before the shorthand: removing a longhand afterwards
  // also removes that edge from inset, exposing Astryx's anchor positioning again.
  layer.style.setProperty("inset", "auto", "important")
  const vw = window.innerWidth
  const vh = window.innerHeight
  const pad = 8
  const lr = layer.getBoundingClientRect()
  const lw = lr.width || layer.offsetWidth
  const lh = lr.height || layer.offsetHeight
  let resolvedSide = side
  if (side === "bottom" && lh > 0 && r.bottom + sideOffset + lh > vh - pad && r.top - sideOffset > vh - r.bottom - sideOffset) {
    resolvedSide = "top"
  } else if (side === "top" && lh > 0 && r.top - sideOffset - lh < pad && vh - r.bottom - sideOffset > r.top - sideOffset) {
    resolvedSide = "bottom"
  }
  const clampTop = (y: number) => Math.max(pad, lh > 0 ? Math.min(y, Math.max(pad, vh - lh - pad)) : y)
  const clampLeft = (x: number) => Math.max(pad, lw > 0 ? Math.min(x, Math.max(pad, vw - lw - pad)) : x)
  if (resolvedSide === "right" || resolvedSide === "left") {
    const x = resolvedSide === "right" ? r.right + sideOffset : r.left - sideOffset - lw
    layer.style.setProperty("left", `${Math.round(clampLeft(x))}px`, "important")
    layer.style.setProperty("top", `${Math.round(clampTop(r.top))}px`, "important")
    return
  }
  if (resolvedSide === "bottom") {
    layer.style.setProperty("top", `${Math.round(clampTop(r.bottom + sideOffset))}px`, "important")
  } else {
    const y = lh > 0 ? clampTop(r.top - sideOffset - lh) : undefined
    if (y !== undefined) layer.style.setProperty("top", `${Math.round(y)}px`, "important")
    else layer.style.setProperty("bottom", `${Math.max(pad, Math.round(vh - r.top + sideOffset))}px`, "important")
  }
  if (align === "end") {
    if (lw > 0) layer.style.setProperty("left", `${Math.round(clampLeft(r.right - lw))}px`, "important")
    else layer.style.setProperty("right", `${Math.max(pad, Math.round(vw - r.right))}px`, "important")
  } else if (align === "center") {
    if (lw > 0) {
      layer.style.setProperty("left", `${Math.round(clampLeft(r.left + r.width / 2 - lw / 2))}px`, "important")
    } else {
      layer.style.setProperty("left", `${Math.max(pad, Math.round(r.left + r.width / 2))}px`, "important")
      layer.style.setProperty("transform", "translateX(-50%)", "important")
    }
  } else {
    layer.style.setProperty("left", `${Math.round(clampLeft(r.left))}px`, "important")
  }
}
