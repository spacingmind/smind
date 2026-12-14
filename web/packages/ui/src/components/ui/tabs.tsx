import * as React from "react"
import { variants, type VariantProps } from "@/lib/variants"

import { cn } from "@/lib/utils"

interface TabsContextValue {
  value: string | undefined
  onValueChange: (value: string) => void
  orientation: "horizontal" | "vertical"
  activationMode: "automatic" | "manual"
  baseId: string
}

const TabsContext = React.createContext<TabsContextValue | null>(null)

function useTabsContext(name: string): TabsContextValue {
  const ctx = React.useContext(TabsContext)
  if (!ctx) throw new Error(`${name} must be used within <Tabs>`)
  return ctx
}

function makeTriggerId(baseId: string, value: string) {
  return `${baseId}-trigger-${value}`
}

function makeContentId(baseId: string, value: string) {
  return `${baseId}-content-${value}`
}

function Tabs({
  className,
  value: valueProp,
  defaultValue,
  onValueChange,
  orientation = "horizontal",
  dir,
  activationMode = "automatic",
  ...props
}: React.ComponentProps<"div"> & {
  value?: string
  defaultValue?: string
  onValueChange?: (value: string) => void
  orientation?: "horizontal" | "vertical"
  dir?: "ltr" | "rtl"
  activationMode?: "automatic" | "manual"
}) {
  const [innerValue, setInnerValue] = React.useState(defaultValue)
  const controlled = valueProp !== undefined
  const value = controlled ? valueProp : innerValue
  const baseId = React.useId()

  const handleValueChange = React.useCallback(
    (next: string) => {
      if (!controlled) setInnerValue(next)
      onValueChange?.(next)
    },
    [controlled, onValueChange]
  )

  const ctx = React.useMemo<TabsContextValue>(
    () => ({
      value,
      onValueChange: handleValueChange,
      orientation,
      activationMode,
      baseId,
    }),
    [value, handleValueChange, orientation, activationMode, baseId]
  )

  return (
    <TabsContext.Provider value={ctx}>
      <div
        data-slot="tabs"
        data-orientation={orientation}
        dir={dir}
        className={cn(
          "group/tabs flex gap-2 data-horizontal:flex-col",
          className
        )}
        {...props}
      />
    </TabsContext.Provider>
  )
}

const tabsListVariants = variants(
  "group/tabs-list inline-flex w-fit items-center justify-center rounded-lg p-[3px] text-muted-foreground group-data-horizontal/tabs:h-8 group-data-vertical/tabs:h-fit group-data-vertical/tabs:flex-col data-[variant=line]:rounded-none",
  {
    variants: {
      variant: {
        default: "bg-muted",
        line: "gap-1 bg-transparent",
        // Paseo-style tab row: no box, no padding, tabs are the only fills.
        flat: "w-auto justify-start gap-1 rounded-none bg-transparent p-0 group-data-horizontal/tabs:h-7",
      },
    },
    defaultVariants: {
      variant: "default",
    },
  }
)

function TabsList({
  className,
  variant = "default",
  loop = true,
  onKeyDown,
  ...props
}: React.ComponentProps<"div"> &
  VariantProps<typeof tabsListVariants> & {
    loop?: boolean
  }) {
  const { orientation, activationMode, onValueChange } = useTabsContext("TabsList")

  const handleKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    onKeyDown?.(event)
    if (event.defaultPrevented) return

    const nextKey = orientation === "vertical" ? "ArrowDown" : "ArrowRight"
    const prevKey = orientation === "vertical" ? "ArrowUp" : "ArrowLeft"

    if (
      event.key !== nextKey &&
      event.key !== prevKey &&
      event.key !== "Home" &&
      event.key !== "End"
    ) {
      return
    }

    const tabs = Array.from(
      event.currentTarget.querySelectorAll<HTMLElement>(
        '[role="tab"]:not(:disabled):not([aria-disabled="true"])'
      )
    )
    if (tabs.length === 0) return

    const activeIndex = tabs.findIndex(
      (t) => t === document.activeElement || t.contains(document.activeElement)
    )
    const current = activeIndex >= 0 ? activeIndex : 0

    let targetIndex: number
    if (event.key === "Home") {
      targetIndex = 0
    } else if (event.key === "End") {
      targetIndex = tabs.length - 1
    } else if (event.key === nextKey) {
      targetIndex = loop ? (current + 1) % tabs.length : Math.min(current + 1, tabs.length - 1)
    } else {
      targetIndex = loop ? (current - 1 + tabs.length) % tabs.length : Math.max(current - 1, 0)
    }

    const target = tabs[targetIndex]
    if (!target) return

    event.preventDefault()
    target.focus()
    if (activationMode === "automatic") {
      const nextVal = target.dataset.value
      if (nextVal !== undefined) {
        onValueChange(nextVal)
      }
    }
  }

  return (
    <div
      role="tablist"
      aria-orientation={orientation}
      data-slot="tabs-list"
      data-orientation={orientation}
      data-variant={variant}
      onKeyDown={handleKeyDown}
      className={cn(tabsListVariants({ variant }), className)}
      {...props}
    />
  )
}

function TabsTrigger({
  className,
  value,
  disabled,
  onMouseDown,
  onClick,
  onKeyDown,
  ref,
  ...props
}: React.ComponentProps<"button"> & {
  value: string
}) {
  const ctx = useTabsContext("TabsTrigger")
  const isActive = ctx.value === value
  const triggerId = makeTriggerId(ctx.baseId, value)
  const contentId = makeContentId(ctx.baseId, value)

  return (
    <button
      ref={ref}
      type="button"
      role="tab"
      id={triggerId}
      aria-selected={isActive}
      aria-controls={contentId}
      disabled={disabled}
      tabIndex={isActive ? 0 : -1}
      data-slot="tabs-trigger"
      data-state={isActive ? "active" : "inactive"}
      data-active={isActive ? "" : undefined}
      data-orientation={ctx.orientation}
      data-value={value}
      data-disabled={disabled ? "" : undefined}
      onMouseDown={(event) => {
        onMouseDown?.(event)
        // Match Radix Tabs.Trigger: activate on primary mouse press.
        if (!event.defaultPrevented && !disabled && event.button === 0 && !event.ctrlKey) {
          if (ctx.value !== value) ctx.onValueChange(value)
        }
      }}
      onClick={(event) => {
        onClick?.(event)
        if (!event.defaultPrevented && !disabled) {
          if (ctx.value !== value) ctx.onValueChange(value)
        }
      }}
      onKeyDown={(event) => {
        onKeyDown?.(event)
        if (
          !event.defaultPrevented &&
          !disabled &&
          ctx.activationMode === "manual" &&
          (event.key === " " || event.key === "Enter")
        ) {
          event.preventDefault()
          ctx.onValueChange(value)
        }
      }}
      className={cn(
        "relative inline-flex h-[calc(100%-1px)] flex-1 items-center justify-center gap-1.5 rounded-md border border-transparent px-1.5 py-0.5 text-ui-base font-medium whitespace-nowrap text-foreground/60 transition group-data-vertical/tabs:w-full group-data-vertical/tabs:justify-start hover:text-foreground focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-1 focus-visible:outline-ring disabled:pointer-events-none disabled:opacity-50 has-data-[icon=inline-end]:pr-1 has-data-[icon=inline-start]:pl-1 dark:text-muted-foreground dark:hover:text-foreground group-data-[variant=default]/tabs-list:data-active:shadow-sm group-data-[variant=line]/tabs-list:data-active:shadow-none [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
        "group-data-[variant=line]/tabs-list:bg-transparent group-data-[variant=line]/tabs-list:data-active:bg-transparent dark:group-data-[variant=line]/tabs-list:data-active:border-transparent dark:group-data-[variant=line]/tabs-list:data-active:bg-transparent",
        "data-active:bg-background data-active:text-foreground dark:data-active:border-input-border dark:data-active:bg-input/30 dark:data-active:text-foreground",
        "group-data-[variant=flat]/tabs-list:h-7 group-data-[variant=flat]/tabs-list:min-w-20 group-data-[variant=flat]/tabs-list:flex-none group-data-[variant=flat]/tabs-list:justify-start group-data-[variant=flat]/tabs-list:px-2 group-data-[variant=flat]/tabs-list:font-normal group-data-[variant=flat]/tabs-list:text-muted-foreground group-data-[variant=flat]/tabs-list:hover:bg-hover group-data-[variant=flat]/tabs-list:hover:text-foreground group-data-[variant=flat]/tabs-list:aria-selected:bg-selected group-data-[variant=flat]/tabs-list:aria-selected:text-foreground group-data-[variant=flat]/tabs-list:aria-selected:shadow-none dark:group-data-[variant=flat]/tabs-list:aria-selected:border-transparent dark:group-data-[variant=flat]/tabs-list:aria-selected:bg-selected",
        "after:absolute after:bg-foreground after:opacity-0 after:transition-opacity group-data-horizontal/tabs:after:inset-x-0 group-data-horizontal/tabs:after:bottom-[-5px] group-data-horizontal/tabs:after:h-0.5 group-data-vertical/tabs:after:inset-y-0 group-data-vertical/tabs:after:-right-1 group-data-vertical/tabs:after:w-0.5 group-data-[variant=line]/tabs-list:data-active:after:opacity-100",
        className
      )}
      {...props}
    />
  )
}

function TabsContent({
  className,
  value,
  forceMount,
  ...props
}: React.ComponentProps<"div"> & {
  value: string
  forceMount?: true
}) {
  const ctx = useTabsContext("TabsContent")
  const isActive = ctx.value === value
  if (!isActive && !forceMount) return null

  const triggerId = makeTriggerId(ctx.baseId, value)
  const contentId = makeContentId(ctx.baseId, value)

  return (
    <div
      role="tabpanel"
      id={contentId}
      aria-labelledby={triggerId}
      data-slot="tabs-content"
      data-state={isActive ? "active" : "inactive"}
      data-orientation={ctx.orientation}
      hidden={!isActive}
      tabIndex={isActive ? 0 : undefined}
      // B-11 (#1077): the active panel is a Tab stop, so it needs a ring a person can see. A box-shadow ring sits
      // outside the box and is clipped wherever the panel fills an overflow-hidden pane (the chat tab does), so the
      // ring is an outline drawn just inside the edge, which paints above the panel's own content.
      className={cn(
        "flex-1 text-ui-base outline-none focus-visible:outline-solid focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring",
        className
      )}
      {...props}
    />
  )
}

export { Tabs, TabsList, TabsTrigger, TabsContent, tabsListVariants }
