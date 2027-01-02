import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";

import type { SpeechStatus } from "@/components/composer/dictation";
import { SettingsGroup } from "@/components/settings/settings-layout";
import { Button } from "@/components/ui/button";
import { FormError } from "@/components/ui/form-error";
import { Input } from "@/components/ui/input";
import { daemonSentence } from "@/lib/daemon-sentence";
import { useDaemonConnection } from "@/lib/query/daemon-query-provider";

const FIELDS = [
  { name: "endpoint", label: "Endpoint", placeholder: "http://127.0.0.1:8000/v1" },
  { name: "model", label: "Model", placeholder: "whisper-1" },
  { name: "language", label: "Language (optional)", placeholder: "en" },
] as const;

const messageOf = (error: unknown) => daemonSentence(error instanceof Error ? error.message : String(error));

/** Settings > Tools: the transcription service the dictation button uses. The key is write-only. */
export function DictationGroup() {
  const { client } = useDaemonConnection();
  const queryClient = useQueryClient();
  const queryKey = ["speech.status"];
  const status = useQuery({
    queryKey,
    enabled: client !== null,
    retry: false,
    queryFn: () => client!.call<SpeechStatus>("speech.status", {}),
  });
  const [edits, setEdits] = useState<Partial<Record<(typeof FIELDS)[number]["name"], string>>>({});
  const [apiKey, setApiKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const data = status.data;
  const save = async (key: string | undefined) => {
    if (!client || !data) return;
    setBusy(true);
    setError(null);
    setApiKey("");
    try {
      const { endpoint, model, language } = { ...data, ...edits };
      const next = await client.call<SpeechStatus>("speech.configure", { endpoint, model, language, apiKey: key });
      queryClient.setQueryData(queryKey, next);
      setEdits({});
    } catch (err) {
      setError(messageOf(err));
    } finally {
      setBusy(false);
    }
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    void save(apiKey === "" ? undefined : apiKey);
  };

  return (
    <SettingsGroup
      title="Dictation service"
      description="Any OpenAI-compatible transcription service, including a local one without a key. Changing its address removes the stored key."
      testId="dictation-settings"
    >
      <form onSubmit={submit} className="flex flex-col gap-3 p-3">
        {FIELDS.map((field) => (
          <label key={field.name} className="flex flex-col gap-1 text-ui-sm">
            {field.label}
            <Input
              aria-label={field.label}
              placeholder={field.placeholder}
              value={edits[field.name] ?? data?.[field.name] ?? ""}
              onChange={(e) => setEdits((prev) => ({ ...prev, [field.name]: e.target.value }))}
              disabled={!data}
            />
          </label>
        ))}
        <label className="flex flex-col gap-1 text-ui-sm">
          API key
          <Input
            type="password"
            aria-label="API key"
            autoComplete="off"
            placeholder={data?.keySet ? `Set · ••••${data.fingerprint ?? ""} (leave empty to keep)` : "Not set"}
            value={apiKey}
            onChange={(e) => setApiKey(e.target.value)}
            disabled={!data}
          />
        </label>
        <FormError message={error ?? (status.error ? messageOf(status.error) : null)} testId="dictation-settings-error" size="sm" />
        <div className="flex gap-2">
          <Button type="submit" size="sm" disabled={!data || busy} data-testid="dictation-save">
            Save
          </Button>
          {data?.keySet && (
            <Button type="button" variant="outline" size="sm" disabled={busy} data-testid="dictation-clear-key" onClick={() => void save("")}>
              Clear key
            </Button>
          )}
        </div>
      </form>
    </SettingsGroup>
  );
}
