import { useState, type ChangeEvent } from "react";

import { SettingsGroup, SettingsRow } from "@/components/settings/settings-layout";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { saveBlob } from "@/lib/download-file";
import {
  MAX_THEME_FILE_BYTES,
  MAX_THEME_FILES_PER_IMPORT,
  exportThemeFile,
  exportThemeFileName,
  mergeImportedThemes,
  parseThemeFile,
  type ThemeImportResult,
} from "@/lib/imported-themes";
import type { PluginTheme, ThemeScheme } from "@/lib/plugin-contrib";
import { Icons } from "@/lib/icons";
import { cn } from "@/lib/utils";
import { useImportedThemesStore } from "@/stores/imported-themes-store";
import { usePluginThemeStore } from "@/stores/plugin-theme-store";

const SCHEMES: readonly ThemeScheme[] = ["light", "dark"];

/** The file's text, read as plain text (never as a script, module or stylesheet). */
function readText(file: File): Promise<string> {
  if (typeof file.text === "function") return file.text();
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result ?? ""));
    reader.onerror = () => reject(reader.error);
    reader.readAsText(file);
  });
}

/** The name shown for a picked file: its path inside the folder when it came from a folder pick. */
function displayName(file: File): string {
  return file.webkitRelativePath || file.name;
}

/**
 * Reads and validates the picked files. From a folder only `.json`, `.yaml` and `.yml` files are considered (a folder may also hold a
 * README or images); a single picked file is always checked so a wrong pick shows why it was refused.
 */
export async function readThemeFiles(files: File[], fromFolder: boolean): Promise<ThemeImportResult[]> {
  const candidates = (fromFolder ? files.filter((f) => /\.(json|ya?ml)$/i.test(f.name)) : files).slice(
    0,
    MAX_THEME_FILES_PER_IMPORT,
  );
  const results: ThemeImportResult[] = [];
  for (const file of candidates) {
    const name = displayName(file);
    if (file.size > MAX_THEME_FILE_BYTES) {
      results.push({ ok: false, fileName: name, errors: [`The file is larger than ${MAX_THEME_FILE_BYTES / 1024} KB.`] });
      continue;
    }
    try {
      results.push(parseThemeFile(name, await readText(file)));
    } catch {
      results.push({ ok: false, fileName: name, errors: ["The file could not be read."] });
    }
  }
  return results;
}

function missingNote(theme: PluginTheme): string | null {
  const missing = SCHEMES.filter((s) => theme.schemes[s] === undefined);
  if (missing.length === 0) return null;
  return `No ${missing.join(" or ")} variant: the default ${missing.join(" and ")} theme stays.`;
}

/** A small swatch of one scheme: background, a text bar, primary and accent dots. Values were validated on import. */
function PreviewTile({ theme, scheme }: { theme: PluginTheme; scheme: ThemeScheme }) {
  const set = theme.schemes[scheme];
  if (!set) {
    return (
      <span
        className="flex h-8 w-14 items-center justify-center rounded-md border border-dashed border-border text-ui-xs text-foreground-muted"
        data-testid={`imported-theme-preview-${theme.id}-${scheme}`}
        title={`No ${scheme} variant`}
      >
        {scheme}
      </span>
    );
  }
  return (
    <span
      className="flex h-8 w-14 flex-col justify-center gap-1 rounded-md border px-1.5"
      style={{ backgroundColor: set["--background"], borderColor: set["--border"] }}
      data-testid={`imported-theme-preview-${theme.id}-${scheme}`}
      title={`${theme.label}, ${scheme}`}
      aria-hidden
    >
      <span className="block h-1 w-8 rounded-full" style={{ backgroundColor: set["--foreground"] }} />
      <span className="flex gap-1">
        <span className="block size-2 rounded-full" style={{ backgroundColor: set["--primary"] }} />
        <span className="block size-2 rounded-full" style={{ backgroundColor: set["--accent"] }} />
        <span className="block size-2 rounded-full" style={{ backgroundColor: set["--card"] }} />
      </span>
    </span>
  );
}

function ImportResults({ results }: { results: ThemeImportResult[] }) {
  if (results.length === 0) return null;
  return (
    <SettingsRow label="Import result" testId="imported-theme-results" className="sm:flex-col sm:items-stretch">
      <ul className="flex flex-col gap-2">
        {results.map((r, i) => (
          <li
            key={`${r.fileName}-${i}`}
            className="flex flex-col gap-0.5"
            data-testid="imported-theme-result"
            data-supported={r.ok ? "true" : "false"}
          >
            <p className="text-ui-sm text-foreground">
              <span className={cn("font-medium", r.ok ? "text-success" : "text-destructive")}>
                {r.ok ? "Supported" : "Unsupported"}
              </span>{" "}
              <span className="break-all">{r.fileName}</span>
              {r.ok ? ` (${r.theme.label})` : null}
            </p>
            {r.ok ? (
              r.missingSchemes.length > 0 ? (
                <p className="text-ui-sm text-foreground-muted">{missingNote(r.theme)}</p>
              ) : null
            ) : (
              r.errors.map((e) => (
                <p key={e} className="text-ui-sm text-foreground-muted">
                  {e}
                </p>
              ))
            )}
          </li>
        ))}
      </ul>
    </SettingsRow>
  );
}

/**
 * Settings > Appearance > Custom themes (#1157): import smind theme files from a file or a folder, see what was
 * accepted, then enable, disable, use, remove or export them. Enabled themes also appear in the theme picker next to
 * plugin themes. Files are parsed as data only (`lib/imported-themes.ts`).
 */
export function ImportedThemesGroup() {
  const list = useImportedThemesStore((s) => s.value);
  const setList = useImportedThemesStore((s) => s.set);
  const selected = usePluginThemeStore((s) => s.value);
  const setSelected = usePluginThemeStore((s) => s.set);
  const [results, setResults] = useState<ThemeImportResult[]>([]);
  const [busy, setBusy] = useState(false);

  const onPick = (fromFolder: boolean) => async (event: ChangeEvent<HTMLInputElement>) => {
    const input = event.currentTarget;
    const files = Array.from(input.files ?? []);
    input.value = "";
    if (files.length === 0) return;
    setBusy(true);
    try {
      const read = await readThemeFiles(files, fromFolder);
      const folder = (files[0]?.webkitRelativePath ?? "").split("/")[0] || "folder";
      setResults(read.length > 0 ? read : [{ ok: false, fileName: folder, errors: ["The folder has no .json, .yaml or .yml theme files."] }]);
      const accepted = read.flatMap((r) => (r.ok ? [r.theme] : []));
      if (accepted.length > 0) {
        const current = useImportedThemesStore.getState().value;
        setList(mergeImportedThemes(current, accepted));
        // Re-importing the theme in use refreshes what is on the page.
        const inUse = usePluginThemeStore.getState().value;
        const replaced = accepted.find((t) => t.qualified === inUse?.id);
        if (replaced) setSelected({ id: replaced.qualified, theme: replaced });
      }
    } finally {
      setBusy(false);
    }
  };

  const setEnabled = (qualified: string, enabled: boolean) => {
    setList(list.map((e) => (e.theme.qualified === qualified ? { ...e, enabled } : e)));
    if (!enabled && selected?.id === qualified) setSelected(null);
  };

  const remove = (qualified: string) => {
    setList(list.filter((e) => e.theme.qualified !== qualified));
    if (selected?.id === qualified) setSelected(null);
  };

  const exportCurrent = () => {
    if (!selected) return;
    saveBlob(new Blob([exportThemeFile(selected.theme)], { type: "application/json" }), exportThemeFileName(selected.theme));
  };

  return (
    <SettingsGroup
      title="Custom themes"
      description="Import smind theme files (.json with a light and/or dark token set) or Warp themes (.yaml). Files are read as data only; nothing in them runs."
      testId="settings-imported-themes"
    >
      <SettingsRow
        label="Import"
        description="Pick one or more theme files, or a folder of them."
        control={
          <div className="flex flex-wrap gap-2">
            <Button asChild variant="outline" size="sm">
              <label data-testid="imported-theme-import-file">
                <Icons.push aria-hidden />
                File…
                <input
                  type="file"
                  accept=".json,application/json,.yaml,.yml"
                  multiple
                  disabled={busy}
                  className="sr-only"
                  aria-label="Import theme files"
                  data-testid="imported-theme-file-input"
                  onChange={onPick(false)}
                />
              </label>
            </Button>
            <Button asChild variant="outline" size="sm">
              <label data-testid="imported-theme-import-folder">
                <Icons.folderOpen aria-hidden />
                Folder…
                <input
                  type="file"
                  multiple
                  disabled={busy}
                  className="sr-only"
                  aria-label="Import a folder of theme files"
                  data-testid="imported-theme-folder-input"
                  ref={(el) => {
                    el?.setAttribute("webkitdirectory", "");
                  }}
                  onChange={onPick(true)}
                />
              </label>
            </Button>
          </div>
        }
      />
      <ImportResults results={results} />
      {list.map(({ theme, enabled }) => {
        const inUse = selected?.id === theme.qualified;
        const note = missingNote(theme);
        return (
          <SettingsRow
            key={theme.qualified}
            testId={`imported-theme-${theme.id}`}
            label={
              <span className="flex items-center gap-3">
                <span className="flex gap-1">
                  {SCHEMES.map((scheme) => (
                    <PreviewTile key={scheme} theme={theme} scheme={scheme} />
                  ))}
                </span>
                <span className="min-w-0 truncate">{theme.label}</span>
                {inUse ? <span className="text-ui-sm text-foreground-muted">In use</span> : null}
              </span>
            }
            description={note ?? undefined}
            control={
              <div className="flex items-center gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  disabled={!enabled || inUse}
                  onClick={() => setSelected({ id: theme.qualified, theme })}
                  data-testid={`imported-theme-use-${theme.id}`}
                >
                  Use
                </Button>
                <Switch
                  checked={enabled}
                  onCheckedChange={(next) => setEnabled(theme.qualified, next)}
                  aria-label={`Enable ${theme.label}`}
                  data-testid={`imported-theme-enabled-${theme.id}`}
                />
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label={`Remove ${theme.label}`}
                  title={`Remove ${theme.label}`}
                  onClick={() => remove(theme.qualified)}
                  data-testid={`imported-theme-remove-${theme.id}`}
                >
                  <Icons.delete aria-hidden />
                </Button>
              </div>
            }
          />
        );
      })}
      <SettingsRow
        label="Export current theme"
        description={
          selected
            ? `Save ${selected.theme.label} as a smind theme file.`
            : "Choose a plugin or custom theme first. The built-in theme is not a theme file."
        }
        control={
          <Button
            variant="outline"
            size="sm"
            disabled={!selected}
            onClick={exportCurrent}
            data-testid="imported-theme-export"
          >
            <Icons.download aria-hidden />
            Export
          </Button>
        }
      />
    </SettingsGroup>
  );
}
