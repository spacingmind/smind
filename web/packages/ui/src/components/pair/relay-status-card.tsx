import { useId, useRef, type FormEvent, type ReactNode } from "react";
import type { ControllerState } from "@smind/relay-web";

import { Button } from "@/components/ui/button";
import { InlineSpinner } from "@/components/ui/inline-spinner";
import { Input } from "@/components/ui/input";

export function RelayStatusCard({ state, onSubmitPassword, onUnpair, onRepair, onRetry, compact = false }: {
  state: ControllerState;
  onSubmitPassword: (p: string) => void;
  onUnpair: () => void;
  onRepair: () => void;
  onRetry: () => void;
  compact?: boolean;
}) {
  const inputRef = useRef<HTMLInputElement>(null);
  const passwordId = useId();
  const noticeId = useId();

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const input = inputRef.current;
    if (!input || input.value === "") return;
    const password = input.value;
    try {
      onSubmitPassword(password);
    } finally {
      input.value = "";
    }
  }

  let content: ReactNode;
  switch (state.kind) {
    case "connected":
    case "unpaired":
      return null;
    case "connecting":
      content = <InlineSpinner label="Connecting to your sMind…" />;
      break;
    case "reconnecting":
      content = <InlineSpinner label={`Connection lost. Reconnecting… (attempt ${state.attempt})`} />;
      break;
    case "pending":
      content = <>
        <h1 className="text-ui-lg font-medium">Waiting for approval</h1>
        <p className="text-ui-base text-muted-foreground">Approve this browser on your machine:</p>
        <pre className="whitespace-pre-wrap break-all rounded-md bg-muted p-3 text-ui-sm">
          <code data-testid="relay-pending-command">{`smind relay devices approve ${state.deviceId}`}</code>
        </pre>
        <p className="text-ui-base text-muted-foreground">Device: {state.label}</p>
      </>;
      break;
    case "password":
      content = <form onSubmit={submit} className="flex flex-col gap-4" noValidate>
        <div className="flex flex-col gap-1">
          <h1 className="text-ui-lg font-medium">Sign in to sMind</h1>
          <p id={noticeId} role={state.reason === "incorrect" ? "alert" : undefined}
            className="text-ui-base text-muted-foreground">
            {state.reason === "incorrect" ? "Wrong password" : "This daemon requires a password"}
          </p>
        </div>
        <div className="flex flex-col gap-1.5">
          <label htmlFor={passwordId} className="text-ui-base font-medium">Password</label>
          <Input ref={inputRef} id={passwordId} name="password" type="password"
            autoComplete="current-password" autoFocus required
            aria-invalid={state.reason === "incorrect"} aria-describedby={noticeId} />
        </div>
        <Button type="submit">Sign in</Button>
      </form>;
      break;
    case "revoked":
    case "needs-repair":
      content = <>
        <h1 className="text-ui-lg font-medium">
          {state.kind === "revoked" ? "This browser was removed" : "Pairing key missing"}
        </h1>
        <p className="text-ui-base text-muted-foreground">
          {state.kind === "revoked" ? "Pair again to reconnect." : "This browser's pairing key is gone."}
        </p>
        <Button onClick={onRepair} data-testid="relay-repair">Pair again</Button>
      </>;
      break;
    case "failed":
      content = <>
        <h1 className="text-ui-lg font-medium">Can't connect</h1>
        <p role="alert" className="text-ui-base text-muted-foreground">{state.message}</p>
        {state.versionMismatch && <p className="text-ui-base text-muted-foreground">
          Update sMind on your machine or reload this page.
        </p>}
        <Button onClick={onRetry}>Try again</Button>
        <Button onClick={onUnpair}>Remove pairing</Button>
      </>;
      break;
  }

  if (compact) {
    return <div data-testid="relay-status"
      className="flex w-full max-w-xs flex-col gap-4 rounded-2xl border bg-card p-6 text-foreground shadow-md">
      {content}
    </div>;
  }
  return <main data-testid="relay-status"
    className="flex min-h-svh items-center justify-center bg-background p-6 text-foreground">
    <div className="flex w-full max-w-xs flex-col gap-4">{content}</div>
  </main>;
}
