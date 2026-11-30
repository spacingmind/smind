import { describe, expect, it } from "vitest"
import { positionLayerFromRect } from "./overlay-position"

describe("positionLayerFromRect", () => {
  it("overlay_position_clamps_flips_and_clears_transform", () => {
    const prevW = window.innerWidth
    const prevH = window.innerHeight
    Object.defineProperty(window, "innerWidth", { value: 390, configurable: true })
    Object.defineProperty(window, "innerHeight", { value: 844, configurable: true })
    try {
      const layer = document.createElement("div")
      const trigger = document.createElement("button")
      trigger.getBoundingClientRect = () => ({ left: 280, right: 380, top: 780, bottom: 812, width: 100, height: 32, x: 280, y: 780, toJSON() {} })
      layer.getBoundingClientRect = () => ({ left: 0, right: 200, top: 0, bottom: 160, width: 200, height: 160, x: 0, y: 0, toJSON() {} })

      positionLayerFromRect(layer, trigger, "bottom", "start", 4)
      const left = parseInt(layer.style.getPropertyValue("left"), 10)
      const top = parseInt(layer.style.getPropertyValue("top"), 10)
      expect(left + 200).toBeLessThanOrEqual(390 - 8)
      expect(top + 160).toBeLessThanOrEqual(780) // flipped above trigger
      expect(top).toBeGreaterThanOrEqual(8)

      // Center alignment with unmeasured layer sets translateX(-50%); switching to start must clear it.
      layer.getBoundingClientRect = () => ({ left: 0, right: 0, top: 0, bottom: 0, width: 0, height: 0, x: 0, y: 0, toJSON() {} })
      positionLayerFromRect(layer, trigger, "bottom", "center", 4)
      expect(layer.style.getPropertyValue("transform")).toBe("translateX(-50%)")
      positionLayerFromRect(layer, trigger, "bottom", "start", 4)
      expect(layer.style.getPropertyValue("transform")).toBe("")
    } finally {
      Object.defineProperty(window, "innerWidth", { value: prevW, configurable: true })
      Object.defineProperty(window, "innerHeight", { value: prevH, configurable: true })
    }
  })
})
