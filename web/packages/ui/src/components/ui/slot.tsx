import * as React from "react"
import { cn } from "@/lib/utils"

function composeRefs<T>(...refs: Array<React.Ref<T> | undefined>) {
  return (node: T | null) => {
    for (const r of refs) {
      if (typeof r === "function") r(node)
      else if (r) (r as React.RefObject<T | null>).current = node
    }
  }
}

function SlotRoot({
  children,
  ref,
  ...slotProps
}: React.HTMLAttributes<HTMLElement> & {
  children?: React.ReactNode
  ref?: React.Ref<HTMLElement>
}) {
  if (!React.isValidElement<Record<string, unknown>>(children)) return null
  const childProps = children.props
  const merged: Record<string, unknown> = { ...slotProps, ...childProps }
  for (const key of Object.keys(slotProps)) {
    const slotVal = (slotProps as Record<string, unknown>)[key]
    const childVal = childProps[key]
    if (key === "className") {
      merged[key] = cn(slotVal as string | undefined, childVal as string | undefined)
    } else if (key === "style") {
      merged[key] = { ...(slotVal as React.CSSProperties), ...(childVal as React.CSSProperties) }
    } else if (
      /^on[A-Z]/.test(key) &&
      typeof slotVal === "function"
    ) {
      merged[key] = (...args: unknown[]) => {
        if (typeof childVal === "function") (childVal as (...a: unknown[]) => void)(...args)
        ;(slotVal as (...a: unknown[]) => void)(...args)
      }
    }
  }
  const childRef = (childProps as { ref?: React.Ref<HTMLElement> }).ref
  return React.cloneElement(children, {
    ...merged,
    ref: composeRefs(ref, childRef),
  })
}


export const Slot = { Root: SlotRoot }
