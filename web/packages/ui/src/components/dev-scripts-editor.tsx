import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import type { DevScript } from "@/lib/types";

/** The workspace's named dev scripts (#1776), edited as a list and saved with the setup and teardown scripts. */
export function DevScriptsEditor({
  scripts,
  onChange,
  disabled,
}: {
  scripts: DevScript[];
  onChange: (scripts: DevScript[]) => void;
  disabled: boolean;
}) {
  const update = (index: number, patch: Partial<DevScript>) =>
    onChange(scripts.map((s, i) => (i === index ? { ...s, ...patch } : s)));
  return (
    <fieldset className="grid gap-1.5">
      <legend className="mb-1.5 text-ui-base font-medium">Dev scripts</legend>
      <p className="text-ui-sm text-muted-foreground">
        Start one with <code>smind script start &lt;task&gt; &lt;name&gt;</code>. A service gets its own port in SMIND_PORT.
      </p>
      {scripts.map((s, i) => (
        <div key={i} className="flex items-center gap-2">
          <Input aria-label={`Script ${i + 1} name`} placeholder="web" className="w-28" value={s.name} disabled={disabled} spellCheck={false} onChange={(e) => update(i, { name: e.target.value })} />
          <Input aria-label={`Script ${i + 1} command`} placeholder="npm run dev -- --port $SMIND_PORT" className="flex-1 font-mono" value={s.command} disabled={disabled} spellCheck={false} onChange={(e) => update(i, { command: e.target.value })} />
          <label className="flex items-center gap-1.5 text-ui-sm">
            <Checkbox checked={s.service} disabled={disabled} onCheckedChange={(v) => update(i, { service: v === true })} />
            service
          </label>
          <Button type="button" variant="quiet" disabled={disabled} aria-label={`Remove script ${i + 1}`} onClick={() => onChange(scripts.filter((_, j) => j !== i))}>
            Remove
          </Button>
        </div>
      ))}
      <div>
        <Button type="button" variant="quiet" disabled={disabled} onClick={() => onChange([...scripts, { name: "", command: "", service: false }])}>
          Add script
        </Button>
      </div>
    </fieldset>
  );
}
