import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { Icons } from "@/lib/icons";
import { registerSettingsSection, type SettingsSectionContext } from "@/components/settings/settings-registry";
import { SettingsGroup, SettingsRow } from "@/components/settings/settings-layout";
import { Button } from "@/components/ui/button";
import { FormError } from "@/components/ui/form-error";
import { LoadingRows } from "@/components/ui/loading-rows";
import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";
import type { CompanyProfile, CompanyProfileView } from "@/lib/types";

const FIELD_CLASS =
  "min-h-20 w-full resize-y rounded-lg border border-input-border bg-input px-2.5 py-1.5 text-ui-base outline-none placeholder:text-foreground-subtlest hover:border-input-border-hover focus-visible:border-input-border-focused focus-visible:bg-input-focused";

const EMPTY_PROFILE: CompanyProfile = { product: "", customers: "", voice: "", neverDo: "", links: "" };

/** The profile's fields in prompt order. */
const FIELDS: { key: keyof CompanyProfile; label: string; description: string; placeholder: string }[] = [
  { key: "product", label: "Product", description: "What the company sells.", placeholder: "For example: invoicing software for small bakeries." },
  { key: "customers", label: "Customers", description: "Who buys it and what they care about.", placeholder: "For example: owners of one to three shops, busy on weekends." },
  { key: "voice", label: "Voice", description: "How the company speaks to people.", placeholder: "For example: warm, short sentences, no jargon." },
  { key: "neverDo", label: "Never do", description: "What an agent must never do or promise.", placeholder: "For example: never promise refunds or delivery dates." },
  { key: "links", label: "Links", description: "Pages an agent may point to.", placeholder: "For example: the pricing page and the help center." },
];

function byteLength(s: string): number {
  return new TextEncoder().encode(s).length;
}

function sameProfile(a: CompanyProfile, b: CompanyProfile): boolean {
  return FIELDS.every((f) => a[f.key] === b[f.key]);
}

/**
 * Settings -> Company profile (#1573): the Human's description of the company every agent works for. A new chat's
 * first prompt starts with it, ahead of the workspace context, cut at the daemon's size cap. Only the Human edits it;
 * the preview is the daemon's own text for the saved profile.
 */
function CompanyProfileSection(_ctx: SettingsSectionContext) {
  const { client } = useDaemonConnection();
  const queryClient = useQueryClient();
  const [draft, setDraft] = useState<CompanyProfile | null>(null);
  const [error, setError] = useState<string | null>(null);

  const stored = useQuery({
    queryKey: queryKeys.companyProfile(),
    enabled: client !== null,
    queryFn: async (): Promise<CompanyProfileView> => {
      if (!client) throw new Error("no daemon connection");
      return client.call<CompanyProfileView>("company.profile.get", {});
    },
  });

  useEffect(() => {
    if (stored.data) setDraft({ ...EMPTY_PROFILE, ...stored.data.profile });
  }, [stored.data]);

  const save = useMutation({
    mutationFn: async (p: CompanyProfile) => {
      if (!client) throw new Error("no daemon connection");
      return client.call<CompanyProfileView>("company.profile.set", { profile: p });
    },
    onSuccess: (v) => {
      setError(null);
      queryClient.setQueryData(queryKeys.companyProfile(), v);
    },
    onError: (e) => setError(e instanceof Error ? e.message : String(e)),
  });

  const maxField = stored.data?.maxFieldBytes ?? 4096;
  const maxTotal = stored.data?.maxBytes ?? 8192;
  const promptCap = stored.data?.promptCapBytes ?? 3072;
  const sizes = draft ? FIELDS.map((f) => byteLength(draft[f.key].trim())) : [];
  const total = sizes.reduce((a, b) => a + b, 0);
  const fieldOver = FIELDS.find((_, i) => sizes[i] > maxField);
  const totalOver = total > maxTotal;
  const unchanged = draft && stored.data ? sameProfile({ ...EMPTY_PROFILE, ...stored.data.profile }, draft) : true;

  return (
    <div className="flex min-w-0 flex-col gap-6" data-testid="settings-section-company-profile">
      {stored.isError ? (
        <FormError message="Could not load the company profile." testId="company-profile-error" />
      ) : stored.isPending || !draft ? (
        <LoadingRows />
      ) : (
        <>
          <SettingsGroup
            title="Company profile"
            description="Added to the first prompt of every new chat, in every workspace, ahead of the workspace context. Empty fields are left out. Agents cannot change it."
            testId="company-profile-fields"
          >
            {FIELDS.map((f, i) => (
              <SettingsRow key={f.key} label={f.label} description={`${f.description} ${sizes[i]} of ${maxField} bytes.`}>
                <textarea
                  aria-label={f.label}
                  data-testid={`company-profile-${f.key}`}
                  className={FIELD_CLASS}
                  placeholder={f.placeholder}
                  value={draft[f.key]}
                  onChange={(e) => setDraft({ ...draft, [f.key]: e.target.value })}
                />
              </SettingsRow>
            ))}
          </SettingsGroup>

          <SettingsGroup
            title="Preview"
            description={`Exactly what a new chat's first prompt starts with, for the saved profile. New chats get at most ${promptCap} bytes; a longer profile is cut.`}
            testId="company-profile-preview-group"
          >
            <SettingsRow label="First prompt adds">
              {stored.data?.preview ? (
                <pre data-testid="company-profile-preview" className="max-h-80 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-muted px-3 py-2 font-mono text-ui-sm text-foreground">
                  {stored.data.preview}
                </pre>
              ) : (
                <p data-testid="company-profile-preview-empty" className="text-ui-sm text-foreground-muted">
                  Nothing: new chats start without a company profile.
                </p>
              )}
            </SettingsRow>
          </SettingsGroup>

          {fieldOver && <FormError message={`${fieldOver.label} is over the ${maxField} byte limit.`} testId="company-profile-field-over" />}
          {totalOver && <FormError message={`The profile is ${total} bytes; the limit is ${maxTotal}.`} testId="company-profile-total-over" />}
          {error && <FormError message={error} testId="company-profile-save-error" />}
          <div className="flex gap-2">
            <Button data-testid="company-profile-save" onClick={() => save.mutate(draft)} disabled={save.isPending || unchanged || Boolean(fieldOver) || totalOver}>
              Save company profile
            </Button>
          </div>
        </>
      )}
    </div>
  );
}

registerSettingsSection({
  id: "company-profile",
  label: "Company profile",
  description: "What the company sells, who its customers are, its voice and what agents must never do. Every new chat starts with it.",
  groupLabel: "Agents",
  icon: <Icons.home aria-hidden className="size-3.5" />,
  order: 183,
  render: (ctx) => <CompanyProfileSection {...ctx} />,
});
