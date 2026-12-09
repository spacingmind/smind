import { useState, type FormEvent } from "react";

import { Button } from "@/components/ui/button";
import { FormError } from "@/components/ui/form-error";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { accountProviderLabel } from "@/lib/provider-catalog";
import type { ProviderInfo } from "@/lib/types";
import type { WsClient } from "@/lib/ws-client";

/** Providers that accept a stored API-key credential. */
export function credentialProviders(providers: ProviderInfo[]): ProviderInfo[] {
  return providers.filter((p) => p.credentialKind === "api-key");
}

export interface ConnectAccountPanelProps {
  client: WsClient | null;
  providers: ProviderInfo[];
  initialProviderId?: string;
  onClose: () => void;
  onConnected?: () => void;
}

/**
 * Minimal API-key account form (subscription OAuth login was removed in #1442).
 * Calls `account.add` with an API key and optional base URL / model globs.
 */
export function ConnectAccountPanel({
  client,
  providers,
  initialProviderId,
  onClose,
  onConnected,
}: ConnectAccountPanelProps) {
  const apiKeyProviders = credentialProviders(providers);
  const [provider, setProvider] = useState(
    initialProviderId ?? apiKeyProviders[0]?.accountProvider ?? "",
  );
  const [label, setLabel] = useState("");
  const [credential, setCredential] = useState("");
  const [baseUrl, setBaseUrl] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    if (!client) {
      setError("Daemon is not connected.");
      return;
    }
    if (!provider || !label.trim() || !credential.trim()) {
      setError("Provider, label, and API key are required.");
      return;
    }
    setSaving(true);
    setError(null);
    try {
      await client.call("account.add", {
        provider,
        label: label.trim(),
        credential: credential.trim(),
        ...(baseUrl.trim() ? { baseUrl: baseUrl.trim() } : {}),
      });
      onConnected?.();
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  }

  return (
    <form onSubmit={(e) => void handleSubmit(e)} className="flex flex-col gap-3 p-1" data-testid="connect-account-panel">
      <div className="flex flex-col gap-1">
        <h4 className="text-ui-lg font-medium">Add API key</h4>
        <p className="text-ui-sm text-muted-foreground">
          Store an API key for a provider. CLI providers use their own CLI login instead.
        </p>
      </div>
      {!initialProviderId ? (
        <Select value={provider} onValueChange={setProvider}>
          <SelectTrigger aria-label="Provider" data-testid="account-provider-select">
            <SelectValue placeholder="Choose provider" />
          </SelectTrigger>
          <SelectContent>
            {apiKeyProviders.map((p) => {
              const ap = p.accountProvider ?? p.id;
              return (
                <SelectItem key={ap} value={ap}>
                  {accountProviderLabel(ap, providers)}
                </SelectItem>
              );
            })}
          </SelectContent>
        </Select>
      ) : null}
      <Input
        aria-label="Label"
        placeholder="Label (e.g. work)"
        value={label}
        onChange={(e) => setLabel(e.target.value)}
        data-testid="account-label-input"
      />
      <Input
        aria-label="API key"
        type="password"
        placeholder="API key"
        value={credential}
        onChange={(e) => setCredential(e.target.value)}
        data-testid="account-credential-input"
      />
      <Input
        aria-label="Base URL (optional)"
        placeholder="Base URL (optional)"
        value={baseUrl}
        onChange={(e) => setBaseUrl(e.target.value)}
        data-testid="account-baseurl-input"
      />
      <FormError message={error} />
      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" size="sm" onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" size="sm" disabled={saving} data-testid="account-save-button">
          {saving ? "Saving…" : "Save key"}
        </Button>
      </div>
    </form>
  );
}
