import { Icons } from "@/lib/icons";
import { pillTriggerClass } from "@/components/composer/pill-class";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { cn } from "@/lib/utils";
import type { ModeInfo } from "@/lib/types";

/**
 * The shared permission-mode Select (ADR-0019): pill variant is the
 * composer toolbar's label-less trigger; field variant is a full-width
 * form control (the Settings profile form's shape), optionally with
 * leading extra items such as "Provider default".
 */
export function ModeSelect({
  modes,
  value,
  onChange,
  disabled = false,
  dangerous = false,
  variant,
  showLabel = false,
  testId,
  extraItems,
}: {
  modes: ModeInfo[];
  value: string;
  onChange: (modeId: string) => void;
  disabled?: boolean;
  /** The mode auto-approves (or ACP Auto-accept is on) -- warn without changing semantics. */
  dangerous?: boolean;
  variant: "pill" | "field";
  /** Pill only: keep the label visible below sm instead of the icon-only trigger. */
  showLabel?: boolean;
  testId?: string;
  /** Rendered before the provider's own modes (field variant's "Provider default" sentinel). */
  extraItems?: ModeInfo[];
}) {
  const current = modes.find((m) => m.id === value);
  const items = [...(extraItems ?? []), ...modes];
  return (
    <Select value={value} onValueChange={onChange} disabled={disabled}>
      <SelectTrigger
        aria-label="Permission mode"
        title={current?.description}
        data-testid={testId}
        data-danger={dangerous ? "true" : undefined}
        className={variant === "pill" ? cn(pillTriggerClass(showLabel), "focus-visible:ring-3 focus-visible:ring-ring/50", dangerous && "text-warning-text hover:text-warning-text") : cn("w-full text-ui-base", dangerous && "text-warning-text")}
      >
        {variant === "pill" &&
          (dangerous ? <Icons.permissionDanger aria-hidden className="shrink-0" /> : <Icons.permission aria-hidden className="shrink-0" />)}
        {/* Radix shows the placeholder, not the item, for an empty value: name the "Provider default" entry here. */}
        <SelectValue placeholder={extraItems?.find((m) => m.id === "")?.label ?? (variant === "pill" ? "Select mode" : "Permission mode")} />
      </SelectTrigger>
      <SelectContent className={variant === "pill" ? "min-w-[220px] rounded-xl" : undefined}>
        {items.map((m) => (
          <SelectItem
            key={m.id}
            value={m.id}
            disabled={m.disabled === true}
            title={m.disabledReason || m.description}
            className={m.autoApproves ? "text-warning-text" : undefined}
            icon={
              variant === "pill" ? (
                m.autoApproves ? <Icons.permissionDanger aria-hidden className="text-foreground-muted" /> : <Icons.permission aria-hidden className="text-foreground-muted" />
              ) : undefined
            }
            description={m.disabledReason ?? (variant === "pill" ? m.description : undefined)}
          >
            {m.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
