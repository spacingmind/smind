import { useEffect, useRef, useState, type JSX } from "react";

import { Icons } from "@/lib/icons";
import { Button } from "@/components/ui/button";

const COPY_LABEL_MS = 1500;

export function ProviderDiagnostics(props: {
  text: string;
  /** Re-runs `provider.test` for the provider this text describes; absent when the detail has no single provider to test. */
  onRerun?: () => void;
  /** A `provider.test` call is in flight. */
  rerunPending?: boolean;
}): JSX.Element {
  const { text, onRerun, rerunPending } = props;
  const [open, setOpen] = useState(false);
  const [copied, setCopied] = useState<"copied" | "failed" | null>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    return () => {
      if (timer.current) clearTimeout(timer.current);
    };
  }, []);

  const flash = (outcome: "copied" | "failed") => {
    setCopied(outcome);
    if (timer.current) clearTimeout(timer.current);
    timer.current = setTimeout(() => setCopied(null), COPY_LABEL_MS);
  };

  const onCopy = () => {
    const write = navigator.clipboard?.writeText(text);
    if (!write) {
      flash("failed");
      return;
    }
    write.then(() => flash("copied"), () => flash("failed"));
  };

  return (
    <div className="flex flex-col gap-2">
      <button
        type="button"
        aria-expanded={open}
        data-testid="provider-diagnostics-toggle"
        onClick={() => setOpen((v) => !v)}
        className="flex items-center gap-1 text-ui-base text-muted-foreground hover:text-foreground"
      >
        {open ? (
          <Icons.chevronDown className="size-3" />
        ) : (
          <Icons.chevronRight className="size-3" />
        )}
        Diagnostics
      </button>
      <span className="text-ui-xs text-muted-foreground">Copyable text for bug reports</span>
      {open ? (
        <div className="flex flex-col gap-2">
          <pre
            data-testid="provider-diagnostics-text"
            className="max-h-64 overflow-auto rounded-md border bg-muted/50 p-3 font-mono text-ui-xs"
          >
            {text}
          </pre>
          <div className="flex flex-wrap items-center gap-2">
            <Button
              variant="outline"
              size="xs"
              data-testid="provider-diagnostics-copy"
              onClick={onCopy}
              className="self-start"
            >
              {copied === "copied" ? "Copied" : copied === "failed" ? "Couldn't copy" : "Copy"}
            </Button>
            {onRerun ? (
              <Button
                variant="outline"
                size="xs"
                data-testid="provider-diagnostics-rerun"
                disabled={rerunPending}
                onClick={onRerun}
                className="self-start"
              >
                {rerunPending ? "Checking…" : "Re-run check"}
              </Button>
            ) : null}
          </div>
        </div>
      ) : null}
    </div>
  );
}
