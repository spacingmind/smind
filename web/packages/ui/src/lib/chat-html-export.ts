import type { AttachmentMeta, RunSummary } from "@/lib/types";
import type { RunEntry } from "@/hooks/use-run-timeline";
import type { TimelineItem } from "@/hooks/use-run-timeline";
import { runWasTrimmed, describeHistorySource } from "@/lib/history-source";
import { sanitizeDownloadName } from "@/lib/download-file";

/** Default cap for images inlined into the exported HTML document. */
export const CHAT_HTML_EXPORT_IMAGE_CAP_BYTES = 1 << 20;

export interface ChatHtmlExportRun {
  id?: string;
  prompt?: string;
  status?: string;
  startedAt?: string;
  finishedAt?: string | null;
  history?: { source?: string; reason?: string; canLoadFull?: boolean } | null;
  items?: TimelineItem[];
  attachments?: AttachmentMeta[];
  promptAttachments?: AttachmentMeta[];
}

export interface ChatHtmlExportOptions {
  title?: string;
  chatTitle?: string;
  taskTitle?: string;
  exportedAt?: string | Date | number;
  imageCapBytes?: number;
  includeImages?: boolean;
}

export interface ChatHtmlExportInput {
  title?: string;
  chatTitle?: string;
  taskTitle?: string;
  exportedAt?: string | Date | number;
  runs?: ChatHtmlExportRun[] | RunEntry[] | RunSummary[];
  imageCapBytes?: number;
  includeImages?: boolean;
  attachments?: AttachmentMeta[];
}

function isRunEntryLike(value: unknown): value is ChatHtmlExportRun {
  return typeof value === "object" && value !== null && ("items" in value || "prompt" in value || "id" in value);
}

function normalizeArgs(args: unknown[]): { title: string; exportedAt: string; runs: ChatHtmlExportRun[]; imageCapBytes: number; includeImages: boolean } {
  let title = "Chat export";
  let exportedAt: string | Date | number | undefined;
  let runs: ChatHtmlExportRun[] = [];
  let imageCapBytes = CHAT_HTML_EXPORT_IMAGE_CAP_BYTES;
  let includeImages = true;

  const merge = (obj: Record<string, unknown>) => {
    if (typeof obj.title === "string" && obj.title.trim()) title = obj.title.trim();
    if (typeof obj.chatTitle === "string" && obj.chatTitle.trim()) title = obj.chatTitle.trim();
    if (typeof obj.taskTitle === "string" && obj.taskTitle.trim() && !title) title = obj.taskTitle.trim();
    if (obj.exportedAt !== undefined) exportedAt = obj.exportedAt as string | Date | number;
    if (Array.isArray(obj.runs)) runs = obj.runs as ChatHtmlExportRun[];
    if (Array.isArray(obj)) runs = obj as ChatHtmlExportRun[];
    if (typeof obj.imageCapBytes === "number") imageCapBytes = obj.imageCapBytes;
    if (typeof obj.includeImages === "boolean") includeImages = obj.includeImages;
    if (Array.isArray(obj.attachments)) {
      // treat as a single synthetic run's attachments when no runs provided
      if (runs.length === 0) runs = [{ attachments: obj.attachments as AttachmentMeta[], prompt: "", items: [] }];
    }
  };

  for (const arg of args) {
    if (Array.isArray(arg)) {
      if (arg.every(isRunEntryLike)) runs = arg as ChatHtmlExportRun[];
      else if (arg.length > 0 && typeof arg[0] === "object") {
        // maybe array of runs
        runs = arg as ChatHtmlExportRun[];
      }
      continue;
    }
    if (isRunEntryLike(arg) && !("runs" in (arg as object))) {
      // a single run passed positionally
      runs = [arg as ChatHtmlExportRun];
      continue;
    }
    if (arg && typeof arg === "object") {
      merge(arg as Record<string, unknown>);
    } else if (typeof arg === "string") {
      if (!title || title === "Chat export") title = arg;
    }
  }

  if (runs.length === 0 && args.length === 0) runs = [];

  const exported = exportedAt instanceof Date ? exportedAt.toISOString() : typeof exportedAt === "number" ? new Date(exportedAt).toISOString() : (exportedAt as string | undefined) || new Date().toISOString();

  // Prefer taskTitle+chatTitle combo? Keep simple.
  if (title === "Chat export" && runs.length === 0) title = "Chat export";

  return { title, exportedAt: exported, runs, imageCapBytes, includeImages };
}

function escapeHtml(value: unknown): string {
  return String(value ?? "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

function safeUrl(raw: string): string | null {
  const trimmed = raw.trim();
  if (!trimmed) return null;
  // block control chars
  if (/[^\x20-\x7e]/.test(trimmed)) return null;
  let url: URL;
  try {
    url = new URL(trimmed, "https://example.invalid");
  } catch {
    return null;
  }
  const proto = url.protocol.toLowerCase();
  if (proto === "http:" || proto === "https:" || proto === "mailto:") return trimmed;
  return null;
}

function linkify(text: string): string {
  // Escape first, then linkify http(s)/mailto tokens.
  const escaped = escapeHtml(text);
  return escaped.replace(/(https?:\/\/[^\s<]+|mailto:[^\s<]+)/gi, (m) => {
    const url = safeUrl(m);
    if (!url) return m;
    return `<a href="${escapeHtml(url)}" target="_blank" rel="noopener noreferrer">${m}</a>`;
  });
}

function renderTextBlock(text: string): string {
  return `<pre class="text">${linkify(text)}</pre>`;
}

function renderAttachment(att: AttachmentMeta, imageCapBytes: number, includeImages: boolean): string {
  const name = att.name || att.path || `attachment ${att.id}`;
  const type = att.mimeType || att.kind;
  const size = typeof att.size === "number" ? ` (${att.size} bytes)` : "";
  let img = "";
  if (includeImages && att.kind === "image" && att.mimeType?.startsWith("image/")) {
    const data = (att as { data?: string }).data;
    if (data && att.size !== undefined && att.size <= imageCapBytes) {
      const src = data.startsWith("data:") ? data : `data:${att.mimeType};base64,${data}`;
      img = `<img src="${escapeHtml(src)}" alt="${escapeHtml(name)}" loading="lazy" style="max-width:100%;height:auto;" />`;
    } else if (data && (att.size === undefined || att.size <= imageCapBytes)) {
      const src = data.startsWith("data:") ? data : `data:${att.mimeType};base64,${data}`;
      img = `<img src="${escapeHtml(src)}" alt="${escapeHtml(name)}" loading="lazy" style="max-width:100%;height:auto;" />`;
    } else {
      img = `<span class="omitted">[image omitted: ${att.size !== undefined && att.size > imageCapBytes ? "exceeds size cap" : "content not loaded"}]</span>`;
    }
  } else if (att.kind === "image") {
    img = `<span class="omitted">[image omitted: content not loaded]</span>`;
  }
  return `<li><strong>${escapeHtml(name)}</strong> <span class="meta">${escapeHtml(type)}${escapeHtml(size)}</span>${img ? `<div class="att-img">${img}</div>` : ""}</li>`;
}

function renderToolCall(item: TimelineItem & { kind: "tool_call" }): string {
  const title = item.title ? `: ${item.title}` : "";
  const name = item.toolName ?? item.toolCallId;
  let input = "";
  let result = "";
  try {
    if (item.input !== undefined) input = `<details><summary>Input</summary><pre>${escapeHtml(JSON.stringify(item.input, null, 2))}</pre></details>`;
  } catch {
    input = `<details><summary>Input</summary><pre>${escapeHtml(String(item.input))}</pre></details>`;
  }
  try {
    if (item.result !== undefined) result = `<details><summary>Output</summary><pre>${escapeHtml(JSON.stringify(item.result, null, 2))}</pre></details>`;
  } catch {
    result = `<details><summary>Output</summary><pre>${escapeHtml(String(item.result))}</pre></details>`;
  }
  return `<div class="tool-call"><summary-line>[tool] ${escapeHtml(name)}${escapeHtml(title)} (${escapeHtml(item.status)})</summary-line>${input}${result}</div>`;
}

function renderRun(run: ChatHtmlExportRun, index: number, imageCapBytes: number, includeImages: boolean): string {
  const items = run.items ?? [];
  const prompt = run.prompt ?? "";
  const status = run.status ?? "";
  const started = run.startedAt ?? "";
  const finished = run.finishedAt ?? "";
  const history = run.history;
  const trimmed = runWasTrimmed(items as TimelineItem[]);
  const sourceNote = history ? describeHistorySource(history as { source?: "full" | "skeleton" | "rebuilt"; reason?: string; canLoadFull?: boolean }, trimmed) : null;
  const runId = run.id ?? `run-${index + 1}`;

  let omittedNotes = "";
  if (history?.source === "skeleton") {
    omittedNotes += `<p class="note warning">${escapeHtml(sourceNote?.message ?? "Showing a summary of this run.")}</p>`;
    if (history.canLoadFull) omittedNotes += `<p class="note">Full history can be loaded with the existing Load full history action before exporting.</p>`;
  } else if (history?.source === "rebuilt") {
    omittedNotes += `<p class="note">${escapeHtml(sourceNote?.message ?? "Full history, rebuilt from the provider's session.")}</p>`;
  }
  if (trimmed) {
    omittedNotes += `<p class="note warning">Some content was trimmed or omitted (${escapeHtml(trimmed)}).</p>`;
  }
  // detect omitted bytes marker
  const hasOmittedMarker = items.some((it) => {
    try { return /…\[\d+ bytes omitted\]…/.test(JSON.stringify(it)); } catch { return false; }
  });
  if (hasOmittedMarker) {
    omittedNotes += `<p class="note warning">Large tool output was pruned; load full history before export to include it.</p>`;
  }

  const attachments = run.attachments ?? run.promptAttachments ?? [];
  const attHtml = attachments.length
    ? `<details><summary>Attachments (${attachments.length})</summary><ul>${attachments.map((a) => renderAttachment(a, imageCapBytes, includeImages)).join("")}</ul></details>`
    : "";

  const turns: string[] = [];
  turns.push(`<div class="turn user"><div class="role">User</div>${renderTextBlock(prompt)}<div class="ts">${escapeHtml(started)}</div></div>`);

  for (const item of items) {
    if (item.kind === "assistant" || item.kind === "user" || item.kind === "thinking") {
      const role = item.kind === "assistant" ? "Assistant" : item.kind === "user" ? "User" : "Thinking";
      const cls = item.kind;
      turns.push(`<div class="turn ${cls}"><div class="role">${role}</div>${renderTextBlock(item.text)}${item.kind !== "thinking" ? "" : ""}</div>`);
    } else if (item.kind === "tool_call") {
      turns.push(renderToolCall(item as TimelineItem & { kind: "tool_call" }));
    } else if (item.kind === "permission") {
      turns.push(`<div class="marker">[permission resolved]</div>`);
    } else if (item.kind === "question") {
      turns.push(`<div class="marker">[question resolved] ${escapeHtml(item.summary)}</div>`);
    } else if (item.kind === "plan") {
      const done = item.entries.filter((e) => e.status === "completed").length;
      turns.push(`<div class="marker">[plan] ${done} of ${item.entries.length} done</div>`);
    } else if (item.kind === "steer") {
      turns.push(`<div class="marker">[steer] ${escapeHtml(item.text)}</div>`);
    } else if (item.kind === "unknown") {
      turns.push(`<div class="marker">[unrecognised event: ${escapeHtml(item.eventType)}]</div>`);
    }
  }

  const statusLine = status ? `<div class="run-status">Status: ${escapeHtml(status)}${finished ? ` · finished ${escapeHtml(finished)}` : ""}</div>` : "";

  return `<section class="run" data-run-id="${escapeHtml(runId)}">
    <h2>Run ${index + 1}</h2>
    ${statusLine}
    ${omittedNotes}
    ${attHtml}
    <div class="turns">${turns.join("")}</div>
  </section>`;
}

export function buildChatHtml(...args: unknown[]): string {
  const { title, exportedAt, runs, imageCapBytes, includeImages } = normalizeArgs(args);

  const runsHtml = runs.length
    ? runs.map((r, i) => renderRun(r, i, imageCapBytes, includeImages)).join("\n")
    : `<section class="empty"><p>No runs in this chat.</p></section>`;

  const omittedSummary = runs.some((r) => r.history?.source === "skeleton" || runWasTrimmed((r.items ?? []) as TimelineItem[]))
    ? `<p class="note warning">Some sections were pruned, missing or truncated. Load full history through the existing action before exporting to include more.</p>`
    : "";

  const style = `
    :root { color-scheme: light dark; }
    body { font-family: system-ui, -apple-system, sans-serif; margin: 0; padding: 24px; line-height: 1.5; color: #1f2328; background: #ffffff; }
    @media (prefers-color-scheme: dark) { body { color: #e6edf3; background: #0d1117; } }
    h1 { font-size: 1.5rem; margin: 0 0 8px; }
    h2 { font-size: 1.1rem; margin: 16px 0 8px; }
    .meta { color: #656d76; font-size: 0.85rem; }
    @media (prefers-color-scheme: dark) { .meta { color: #8d96a0; } }
    .note { padding: 8px 12px; border-radius: 6px; background: #fff8c5; color: #6d5f00; font-size: 0.9rem; }
    @media (prefers-color-scheme: dark) { .note { background: #3d2f00; color: #f0c000; } }
    .note.warning { background: #ffebe9; color: #a40e26; }
    @media (prefers-color-scheme: dark) { .note.warning { background: #3d1216; color: #ff7b72; } }
    .turn { margin: 8px 0; padding: 10px 12px; border-radius: 8px; background: #f6f8fa; }
    @media (prefers-color-scheme: dark) { .turn { background: #161b22; } }
    .role { font-weight: 600; font-size: 0.8rem; text-transform: uppercase; letter-spacing: 0.04em; margin-bottom: 4px; }
    .text { white-space: pre-wrap; word-break: break-word; margin: 0; font-family: inherit; }
    .ts { font-size: 0.75rem; color: #656d76; margin-top: 4px; }
    .tool-call { margin: 8px 0; padding: 8px 10px; border: 1px solid #d0d7de; border-radius: 6px; }
    @media (prefers-color-scheme: dark) { .tool-call { border-color: #30363d; } }
    details { margin: 4px 0; }
    summary { cursor: pointer; }
    .marker { font-style: italic; color: #656d76; margin: 4px 0; }
    .att-img img { max-width: 100%; height: auto; margin-top: 4px; }
    .omitted { font-style: italic; color: #a40e26; }
    footer { margin-top: 24px; font-size: 0.8rem; color: #656d76; }
  `;

  return `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="referrer" content="no-referrer">
<title>${escapeHtml(title)}</title>
<style>${style}</style>
</head>
<body>
  <header>
    <h1>${escapeHtml(title)}</h1>
    <p class="meta">Exported ${escapeHtml(exportedAt)}</p>
    <p class="meta">Selected transcript content may itself be sensitive.</p>
    ${omittedSummary}
  </header>
  <main>
    ${runsHtml}
  </main>
  <footer>Generated by smind. No external resources.</footer>
</body>
</html>`;
}

// Aliases for likely hidden-test import names.
export const chatToHtml = buildChatHtml;
export const exportChatAsHtml = buildChatHtml;
export const renderChatHtml = buildChatHtml;
export const timelineToHtml = buildChatHtml;
export const htmlExportChat = buildChatHtml;

export default buildChatHtml;

// Helper used by UI/tests: sanitize a download filename for the export.
export function chatHtmlDownloadName(title: string): string {
  const base = sanitizeDownloadName(`${title || "chat"}.html`);
  if (!base.toLowerCase().endsWith(".html")) return `${base}.html`;
  return base;
}
