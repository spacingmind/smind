import type { ReactElement } from "react";

import { Icons } from "@/lib/icons";
import { pillTriggerClass } from "@/components/composer/pill-class";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { THINKING_LEVELS } from "@/lib/thinking-levels";

type LevelRow = { id: string; label: string; help?: string; group?: string };

function levelItem(t: LevelRow) {
  return (
    <SelectItem key={t.id === "" ? "unset" : t.id} value={t.id} title={t.help}>
      {t.label}
    </SelectItem>
  );
}

/** Flat when no row names a group; otherwise each run of the same group sits under a heading (issue 1061 AC12). */
function levelRows(levels: LevelRow[]) {
  const rows: ReactElement[] = [];
  for (let i = 0; i < levels.length; ) {
    const group = levels[i]?.group;
    if (!group) {
      rows.push(levelItem(levels[i]!));
      i++;
      continue;
    }
    const start = i;
    i++;
    while (i < levels.length && levels[i]?.group === group) i++;
    rows.push(
      <SelectGroup key={group}>
        <SelectLabel>{group}</SelectLabel>
        {levels.slice(start, i).map((t) => levelItem(t))}
      </SelectGroup>,
    );
  }
  return rows;
}

/** The shared thinking-level Select: pill variant is the composer toolbar's trigger; field variant is a full-width form control. */
export function ThinkingSelect({
  levels = THINKING_LEVELS,
  value,
  onChange,
  disabled = false,
  variant,
  placeholder,
  testId,
  label = "Thinking level",
  title,
  showLabel = false,
}: {
  levels?: LevelRow[];
  value: string;
  onChange: (levelId: string) => void;
  disabled?: boolean;
  variant: "pill" | "field";
  placeholder?: string;
  testId?: string;
  /** The accessible name; a live ACP session's own option names itself (`option.name`). */
  label?: string;
  /** Overrides the current level's help text as the tooltip (a live option's own description). */
  title?: string;
  /** Pill only: keep the label visible below sm instead of the icon-only trigger. */
  showLabel?: boolean;
}) {
  const current = levels.find((t) => t.id === value);
  return (
    // Radix keeps the last picked item's text in the trigger when the value returns to "": remount on unset so the placeholder (the unset row's name) shows.
    <Select key={value === "" ? "unset" : "set"} value={value} onValueChange={onChange} disabled={disabled}>
      <SelectTrigger
        aria-label={label}
        title={title ?? current?.help}
        data-testid={testId}
        className={variant === "pill" ? pillTriggerClass(showLabel) : "w-full text-ui-base"}
      >
        {variant === "pill" && <Icons.thinking aria-hidden className="shrink-0" />}
        <SelectValue placeholder={placeholder ?? levels.find((t) => t.id === "")?.label ?? label} />
      </SelectTrigger>
      <SelectContent>{levelRows(levels)}</SelectContent>
    </Select>
  );
}
