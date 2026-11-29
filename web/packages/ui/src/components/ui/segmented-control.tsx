import * as React from "react";
import type { ReactNode } from "react";

import { cn } from "@/lib/utils";

/**
 * A small single-choice segmented control (used for Used / Remaining and
 * similar settings). Native WAI-ARIA radio group: arrow keys and Home/End
 * move between segments, Space/Enter select, and a click on the selected
 * segment never clears the choice.
 */
export function SegmentedControl<T extends string>({
  options,
  value,
  onChange,
  label,
  className,
  itemClassName,
  disabled,
  testId,
  instant = false,
}: {
  /** `icon` makes the segment icon-only: `label` becomes its aria-label (and tooltip). */
  /** `shortLabel` replaces `label` below `sm`; `label` stays the accessible name and tooltip. */
  options: { value: T; label: string; shortLabel?: string; icon?: ReactNode; testId?: string }[];
  value: T;
  onChange: (value: T) => void;
  /** Accessible name of the whole group. */
  label: string;
  className?: string;
  /** Extra classes for every segment (e.g. a larger tap target below sm). */
  itemClassName?: string;
  disabled?: boolean;
  testId?: string;
  /** Selection changes without the colour fade, so text derived from the same value never leads the highlight. */
  instant?: boolean;
}) {
  const itemRefs = React.useRef<Array<HTMLButtonElement | null>>([]);
  const selectedIndex = options.findIndex((opt) => opt.value === value);

  const handleKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    if (disabled || options.length === 0) return;
    const currentIndex = itemRefs.current.findIndex((el) => el === document.activeElement);
    const baseIndex = currentIndex >= 0 ? currentIndex : Math.max(selectedIndex, 0);

    let nextIndex: number | null = null;
    if (event.key === "ArrowRight" || event.key === "ArrowDown") {
      nextIndex = (baseIndex + 1) % options.length;
    } else if (event.key === "ArrowLeft" || event.key === "ArrowUp") {
      nextIndex = (baseIndex - 1 + options.length) % options.length;
    } else if (event.key === "Home") {
      nextIndex = 0;
    } else if (event.key === "End") {
      nextIndex = options.length - 1;
    }

    if (nextIndex === null) return;
    event.preventDefault();
    itemRefs.current[nextIndex]?.focus();
    const nextOpt = options[nextIndex];
    if (nextOpt && nextOpt.value !== value) {
      onChange(nextOpt.value);
    }
  };

  return (
    <div
      role="radiogroup"
      aria-label={label}
      aria-disabled={disabled || undefined}
      data-disabled={disabled ? "" : undefined}
      data-testid={testId}
      onKeyDown={handleKeyDown}
      className={cn("inline-flex rounded-lg border border-input-border p-0.5 data-[disabled]:opacity-50", className)}
    >
      {options.map((opt, index) => {
        const isSelected = opt.value === value;
        const isTabStop = isSelected || (selectedIndex === -1 && index === 0);
        return (
          <button
            key={opt.value}
            ref={(el) => {
              itemRefs.current[index] = el;
            }}
            type="button"
            role="radio"
            aria-checked={isSelected}
            aria-label={opt.icon || opt.shortLabel ? opt.label : undefined}
            title={opt.icon || opt.shortLabel ? opt.label : undefined}
            disabled={disabled}
            tabIndex={disabled ? -1 : isTabStop ? 0 : -1}
            data-state={isSelected ? "on" : "off"}
            data-disabled={disabled ? "" : undefined}
            data-testid={opt.testId}
            onClick={() => {
              if (!disabled && opt.value !== value) {
                onChange(opt.value);
              }
            }}
            className={cn(
              "h-7 rounded-md px-3 text-ui-sm text-muted-foreground outline-none",
              !instant && "transition-colors",
              "hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50",
              "data-[state=on]:bg-selected data-[state=on]:text-foreground",
              opt.icon && "inline-flex items-center justify-center px-1.5",
              itemClassName,
            )}
          >
            {opt.icon ??
              (opt.shortLabel ? (
                <>
                  <span className="sm:hidden">{opt.shortLabel}</span>
                  <span className="hidden sm:inline">{opt.label}</span>
                </>
              ) : (
                opt.label
              ))}
          </button>
        );
      })}
    </div>
  );
}
