/** The headline numbers for a task's whole diff: how many files it touches and how many lines it adds/removes. */
export interface DiffStat {
  files: number;
  additions: number;
  deletions: number;
}

export const EMPTY_DIFF_STAT: DiffStat = { files: 0, additions: 0, deletions: 0 };

/**
 * Counts files/+lines/-lines out of a unified diff (ui-redesign-parity
 * plan, Item 19's "a diff stat surfaced outside this pane").
 *
 * Derived client-side from the `task.diff` text rather than added as a
 * daemon numstat RPC: the diff pane already has to fetch that text for
 * its whole-diff view, so this costs nothing extra on the surface that
 * needs it most, and it stays additive (no wire change, no rule-(d)
 * gate). A per-row stat for every task in the sidebar (Item 12) would be
 * a different tradeoff -- see the plan's Item 19 decisions.
 *
 * `+++ `/`--- ` file headers are excluded from the line counts, and a
 * `diff --git` header is what counts as a file; a diff produced without
 * those headers falls back to counting `+++ ` lines, so a stat is never
 * silently zero for a diff that plainly has content.
 */
export function parseDiffStat(diff: string): DiffStat {
  if (!diff) return EMPTY_DIFF_STAT;

  let files = 0;
  let headerFiles = 0;
  let additions = 0;
  let deletions = 0;

  for (const line of diff.split("\n")) {
    if (line.startsWith("diff --git ")) {
      files++;
    } else if (line.startsWith("+++ ")) {
      headerFiles++;
    } else if (line.startsWith("--- ")) {
      // A file header, not a deletion.
    } else if (line.startsWith("+")) {
      additions++;
    } else if (line.startsWith("-")) {
      deletions++;
    }
  }

  return { files: files || headerFiles, additions, deletions };
}

/** "3 files +42 −7" -- the one place this is spelled, so the pane header and any later consumer (sidebar, composer) read identically. */
export function formatDiffStat(stat: DiffStat): string {
  return `${stat.files} file${stat.files === 1 ? "" : "s"} +${stat.additions} −${stat.deletions}`;
}

/**
 * Splits a unified multi-file diff into per-file chunks keyed by path.
 * Maps both the a/ and b/ names so renames and deletes resolve either way.
 */
export function splitDiffByFile(diff: string): Map<string, string> {
  const out = new Map<string, string>();
  if (!diff) return out;
  const chunks = diff.split(/^(?=diff --git )/m);
  for (const chunk of chunks) {
    if (!chunk.startsWith("diff --git ")) continue;
    const nl = chunk.indexOf("\n");
    const header = nl === -1 ? chunk : chunk.slice(0, nl);
    const paths = parseDiffGitHeader(header);
    if (!paths) continue;
    out.set(paths.b, chunk);
    if (paths.a !== paths.b) out.set(paths.a, chunk);
  }
  return out;
}

function parseDiffGitHeader(header: string): { a: string; b: string } | null {
  // Handles quoted and unquoted paths: diff --git a/foo b/foo
  const m = header.match(/^diff --git (?:"a\/((?:[^"\\]|\\.)*)"|a\/(\S+)) (?:"b\/((?:[^"\\]|\\.)*)"|b\/(\S+))\s*$/);
  if (m) {
    const unquote = (s: string) => s.replace(/\\(.)/g, "$1");
    const a = m[1] !== undefined ? unquote(m[1]) : (m[2] ?? "");
    const b = m[3] !== undefined ? unquote(m[3]) : (m[4] ?? "");
    if (a || b) return { a, b };
  }
  // Fallback: take the two last space-separated tokens (best effort).
  const parts = header.split(" ");
  if (parts.length >= 4) {
    const a = parts[parts.length - 2].replace(/^a\//, "");
    const b = parts[parts.length - 1].replace(/^b\//, "");
    return { a, b };
  }
  return null;
}
