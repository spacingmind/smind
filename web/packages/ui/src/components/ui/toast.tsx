import { useEffect, useState } from "react";

import { cn } from "@/lib/utils";
import type { AlertVariant } from "@/components/ui/alert";
import { Icons } from "@/lib/icons";

export interface ToastOptions {
  id?: string;
  variant?: AlertVariant;
  title: string;
  description?: string;
  /** Auto-dismiss after this many ms; 0 disables auto-dismiss. Defaults to 4000. */
  durationMs?: number;
  /** One quiet text button under the message; pressing it runs `onClick` and dismisses the toast. */
  action?: { label: string; onClick: () => void };
  /** "bottom-center" shows a small toast centred over the composer instead of the bottom-right stack. */
  placement?: "bottom-right" | "bottom-center";
}

interface ToastItem {
  id: string;
  variant: AlertVariant;
  title: string;
  description?: string;
  durationMs: number;
  action?: { label: string; onClick: () => void };
  placement: "bottom-right" | "bottom-center";
}

const VARIANT_ICON: Record<AlertVariant, typeof Icons.info> = {
  default: Icons.info,
  info: Icons.info,
  success: Icons.success,
  warning: Icons.warning,
  error: Icons.error,
};

const VARIANT_CLASSES: Record<AlertVariant, string> = {
  default: "border-border text-foreground",
  info: "border-warning/40 text-warning-text",
  success: "border-success/40 text-success",
  warning: "border-warning/40 text-warning-text",
  error: "border-destructive/40 text-destructive",
};

/*
 * A module-level pub-sub, not React state -- `toast(...)` is meant to be
 * callable from anywhere (an RPC success handler, a keyboard action, a
 * hook that has no JSX of its own), the same shape as every other
 * fire-and-forget toast API. `<Toaster />` (mounted once, near main.tsx's
 * root) is the sole subscriber that turns this into rendered DOM; nothing
 * about this primitive depends on where in the tree it's called from.
 *
 * No consumer wires this up yet (see docs/plans/active/ui-redesign-parity.md's
 * Item 2 Decisions) -- it's infrastructure for later items (commit/PR
 * success, composer errors) to adopt without inventing their own toast
 * shape first.
 */
let toasts: ToastItem[] = [];
const listeners = new Set<(items: ToastItem[]) => void>();
let nextId = 0;

function emit() {
  for (const listener of listeners) listener(toasts);
}

/** Queues a toast; returns its id (for an early `dismissToast` call). */
export function toast(options: ToastOptions): string {
  const id = options.id ?? `toast-${++nextId}`;
  toasts = [
    ...toasts,
    {
      id,
      variant: options.variant ?? "default",
      title: options.title,
      description: options.description,
      durationMs: options.durationMs ?? 4000,
      action: options.action,
      placement: options.placement ?? "bottom-right",
    },
  ];
  emit();
  return id;
}

export function dismissToast(id: string): void {
  toasts = toasts.filter((t) => t.id !== id);
  emit();
}

/** Test-only: clears every queued toast so one test's `toast()` calls can't leak into the next -- there is no React tree to unmount this module-level queue. */
export function clearToasts(): void {
  toasts = [];
  emit();
}

/**
 * The toast host: subscribes to the module-level queue above and renders
 * whatever's currently queued, bottom-right, auto-dismissing each on its
 * own timer. Mount exactly one of these (main.tsx, alongside
 * ThemeProvider/TooltipProvider) -- a second instance would just render
 * the same queue twice.
 */
export function Toaster() {
  const [items, setItems] = useState<ToastItem[]>(toasts);

  useEffect(() => {
    listeners.add(setItems);
    return () => {
      listeners.delete(setItems);
    };
  }, []);

  useEffect(() => {
    const timers = items
      .filter((t) => t.durationMs > 0)
      .map((t) => setTimeout(() => dismissToast(t.id), t.durationMs));
    return () => {
      for (const timer of timers) clearTimeout(timer);
    };
  }, [items]);

  if (items.length === 0) return null;

  const renderItems = (list: ToastItem[]) =>
      list.map((t) => {
        const Icon = VARIANT_ICON[t.variant];
        return (
          <div
            key={t.id}
            data-testid="toast"
            data-variant={t.variant}
            role={t.variant === "error" ? "alert" : "status"}
            className={cn(
              "pointer-events-auto flex gap-2 rounded-2xl border bg-toast px-3 py-2 text-ui-base shadow-lg",
              VARIANT_CLASSES[t.variant],
            )}
          >
            <Icon className="mt-0.5 size-4 shrink-0" />
            <div className="min-w-0 flex-1">
              <div className="font-medium text-foreground">{t.title}</div>
              {t.description && <div className="text-foreground-muted">{t.description}</div>}
              {t.action && (
                <button
                  type="button"
                  data-testid="toast-action"
                  className="mt-1 rounded text-ui-sm font-medium text-foreground underline underline-offset-2 outline-none hover:text-foreground-muted focus-visible:ring-2 focus-visible:ring-ring"
                  onClick={() => {
                    t.action?.onClick();
                    dismissToast(t.id);
                  }}
                >
                  {t.action.label}
                </button>
              )}
            </div>
          </div>
        );
      });
  const right = items.filter((t) => t.placement === "bottom-right");
  const center = items.filter((t) => t.placement === "bottom-center");
  return (
    <>
      {right.length > 0 && (
        <div data-testid="toast-host" className="pointer-events-none fixed bottom-4 right-4 z-50 flex w-80 flex-col gap-2">
          {renderItems(right)}
        </div>
      )}
      {center.length > 0 && (
        <div data-testid="toast-host-center" className="pointer-events-none fixed bottom-24 left-1/2 z-50 flex w-[min(24rem,calc(100vw-2rem))] -translate-x-1/2 flex-col gap-2">
          {renderItems(center)}
        </div>
      )}
    </>
  );
}
