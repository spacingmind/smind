import { readdirSync, readFileSync } from "node:fs"
import { resolve } from "node:path"
import { describe, expect, it } from "vitest"

function sources(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = resolve(dir, entry.name)
    return entry.isDirectory() ? sources(path) : /\.[cm]?[jt]sx?$/.test(path) ? [path] : []
  })
}
describe("ADR-0064 dependency drift", () => {
  it("forbids_retired_ui_imports_and_astryx_barrels", () => {
    const forbidden = /(?:from\s*|import\s*\(|require\s*\(|import\s*)["'](?:radix-ui|@radix-ui\/[^"']+|class-variance-authority|@astryxdesign\/core)["']/g
    for (const file of sources(resolve("src"))) {
      expect(readFileSync(file, "utf8").match(forbidden), file).toBeNull()
    }
    const pkg = JSON.parse(readFileSync(resolve("package.json"), "utf8"))
    for (const dependencies of [pkg.dependencies, pkg.devDependencies, pkg.peerDependencies, pkg.optionalDependencies]) {
      expect(Object.keys(dependencies ?? {}).filter((name) => /^(radix-ui|@radix-ui\/|class-variance-authority$)/.test(name))).toEqual([])
    }
  })

  it("forbids_native_select_outside_select_wrapper", () => {
    const allowed = resolve("src/components/ui/select.tsx")
    for (const file of sources(resolve("src"))) {
      if (file === allowed || /\.test\.[jt]sx?$/.test(file)) continue
      expect(readFileSync(file, "utf8").match(/<select\b/g), file).toBeNull()
    }
  })
})
