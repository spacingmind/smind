import * as React from "react"

import { cn } from "@/lib/utils"

function ScrollArea({
  className,
  children,
  type: _type,
  scrollHideDelay: _scrollHideDelay,
  dir,
  ...props
}: React.ComponentProps<"div"> & {
  type?: "auto" | "always" | "scroll" | "hover"
  scrollHideDelay?: number
  dir?: "ltr" | "rtl"
}) {
  return (
    <div
      data-slot="scroll-area"
      dir={dir}
      className={cn("group/scroll-area relative overflow-hidden", className)}
      {...props}
    >
      {/*
       * Native overflow scrolling matches index.css's global scrollbar (8px
       * track, rounded foreground-alpha thumb). `[&>div]:block!` stays on
       * the viewport so any child wrapper fills the viewport width instead of
       * shrink-to-fit (pinned by app-sidebar.test.tsx).
       */}
      <div
        data-slot="scroll-area-viewport"
        className="size-full overflow-auto rounded-[inherit] transition-[color,box-shadow] outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-1 [&>div]:block!"
      >
        {children}
      </div>
    </div>
  )
}

function ScrollBar({
  className,
  orientation = "vertical",
  ...props
}: React.ComponentProps<"div"> & {
  orientation?: "vertical" | "horizontal"
}) {
  return (
    <div
      data-slot="scroll-area-scrollbar"
      data-orientation={orientation}
      aria-hidden="true"
      className={cn(
        "z-30 flex touch-none p-px transition-colors select-none data-horizontal:h-2 data-horizontal:flex-col data-horizontal:border-t data-horizontal:border-t-transparent data-vertical:h-full data-vertical:w-2 data-vertical:border-l data-vertical:border-l-transparent",
        className
      )}
      {...props}
    >
      <div
        data-slot="scroll-area-thumb"
        className="relative flex-1 rounded-full bg-foreground/20 transition-colors group-hover/scroll-area:bg-foreground/30 hover:bg-foreground/40"
      />
    </div>
  )
}

export { ScrollArea, ScrollBar }
