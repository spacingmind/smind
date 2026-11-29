import { clsx, type ClassValue } from "clsx"

type Selection<T extends Record<string, Record<string, string>>> = {
  [K in keyof T]?: keyof T[K] | null
}

/** Static class tables for the three compatibility wrappers. Null omits a variant. */
export function variants<T extends Record<string, Record<string, string>>>(
  base: string,
  config: { variants: T; defaultVariants: Selection<T> },
) {
  return (props?: Selection<T> & { className?: ClassValue; class?: ClassValue }) =>
    clsx(base, Object.keys(config.variants).map((key) => {
      const value = props?.[key] === undefined ? config.defaultVariants[key] : props[key]
      return value == null ? undefined : config.variants[key][String(value)]
    }), props?.class, props?.className)
}

export type VariantProps<T extends (...args: never[]) => unknown> =
  Omit<NonNullable<Parameters<T>[0]>, "class" | "className">
