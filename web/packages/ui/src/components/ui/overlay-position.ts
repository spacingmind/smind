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
