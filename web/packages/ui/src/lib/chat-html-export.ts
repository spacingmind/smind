import type { AttachmentMeta, RunCarry } from "@/lib/types";
import { providerBoundaryAt, providerBoundaryText } from "@/lib/provider-boundary";
import type { RunEntry } from "@/hooks/use-run-timeline";
import type { TimelineItem } from "@/hooks/use-run-timeline";
import { runWasTrimmed, describeHistorySource } from "@/lib/history-source";
import { sanitizeDownloadName } from "@/lib/download-file";

/** Default cap for images inlined into the exported HTML document. */
export const CHAT_HTML_EXPORT_IMAGE_CAP_BYTES = 1 << 20;

export interface ChatHtmlExportRun {
  id?: string;
  /** The run's provider; a change from the previous run writes a boundary divider (#1147). */
  provider?: string;
  carry?: RunCarry;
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
  /** Provider display names by id, for the boundary divider; an unknown id is shown as is. */
  providerLabels?: Record<string, string>;
}

export type ChatHtmlExportInput = ChatHtmlExportOptions & {
  runs?: ChatHtmlExportRun[] | RunEntry[];
  attachments?: AttachmentMeta[];
};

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
  const urlRegex = /(https?:\/\/[^\s<]+|mailto:[^\s<]+)/gi;
  let result = "";
  let lastIndex = 0;
  let match: RegExpExecArray | null;
  while ((match = urlRegex.exec(text)) !== null) {
    result += escapeHtml(text.slice(lastIndex, match.index));
    const rawUrl = match[0];
    const safe = safeUrl(rawUrl);
    if (safe) {
      result += `<a href="${escapeHtml(safe)}" target="_blank" rel="noopener noreferrer">${escapeHtml(rawUrl)}</a>`;
    } else {
      result += escapeHtml(rawUrl);
    }
    lastIndex = match.index + rawUrl.length;
  }
  result += escapeHtml(text.slice(lastIndex));
  return result;
}

function renderTextBlock(text: string): string {
  return `<pre class="text">${linkify(text)}</pre>`;
}

const SENSITIVE_KEY = /secret|token|password|passwd|api[-_]?key|credential|auth/i;

function redactText(value: string): string {
  return value.replace(/\b(token|secret|password|passwd|api[-_]?key|credential)\s*[:=]\s*\S+/gi, "$1: [redacted]");
}

function redact(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(redact);
  if (value && typeof value === "object") {
    const out: Record<string, unknown> = {};
    for (const [k, v] of Object.entries(value as Record<string, unknown>)) {
      if (SENSITIVE_KEY.test(k)) out[k] = "[redacted]";
      else out[k] = redact(v);
    }
    return out;
  }
  return value;
}

function renderAttachment(att: AttachmentMeta, imageCapBytes: number, includeImages: boolean): string {
  const name = att.name || att.path || `attachment ${att.id}`;
  const type = att.mimeType || att.kind;
  const size = typeof att.size === "number" ? ` (${att.size} bytes)` : "";
  let img = "";
  if (includeImages && att.kind === "image" && att.mimeType?.startsWith("image/")) {
    const data = (att as { data?: string }).data;
    const declaredOk = typeof att.size !== "number" || att.size <= imageCapBytes;
    const dataBytes = data ? Math.ceil((data.length * 3) / 4) : 0;
    const dataOk = !data || dataBytes <= imageCapBytes;
    if (data && declaredOk && dataOk) {
      const src = data.startsWith("data:") ? data : `data:${att.mimeType};base64,${data}`;
      // validate data: URL protocol
      if (src.startsWith("data:image/")) {
        img = `<img src="${escapeHtml(src)}" alt="${escapeHtml(name)}" loading="lazy" style="max-width:100%;height:auto;" />`;
      } else {
        img = `<span class="omitted">[image omitted: unsafe content]</span>`;
      }
    } else {
      img = `<span class="omitted">[image omitted: ${typeof att.size === "number" && att.size > imageCapBytes ? "exceeds size cap" : "content not loaded"}]</span>`;
    }
  } else if (att.kind === "image") {
    img = `<span class="omitted">[image omitted: content not loaded]</span>`;
  }
  return `<li><strong>${escapeHtml(name)}</strong> <span class="meta">${escapeHtml(type)}${escapeHtml(size)}</span>${img ? `<div class="att-img">${img}</div>` : ""}</li>`;
}

function renderToolCall(item: TimelineItem & { kind: "tool_call" }): string {
  const title = item.title ? `: ${item.title}` : "";
  const name = item.toolName ?? item.toolCallId;
  let result = "";
  if (item.result !== undefined) {
    let payload: string;
    if (typeof item.result === "string") payload = redactText(item.result);
    else {
      try { payload = JSON.stringify(redact(item.result), null, 2); } catch { payload = String(item.result); }
    }
    result = `<details><summary>Output</summary><pre>${escapeHtml(payload)}</pre></details>`;
  }
  return `<div class="tool-call"><div class="tool-call-summary">[tool] ${escapeHtml(name)}${escapeHtml(title)} (${escapeHtml(item.status)})</div>${result}</div>`;
}

function normalize(input: unknown, options?: ChatHtmlExportOptions) {
  let title = "Chat export";
  let exportedAt: string | Date | number | undefined;
  let runs: ChatHtmlExportRun[] = [];
  let imageCapBytes = CHAT_HTML_EXPORT_IMAGE_CAP_BYTES;
  let includeImages = true;
  let providerLabels: Record<string, string> = {};

  if (typeof input === "string") {
    title = input;
  } else if (Array.isArray(input)) {
    runs = input as ChatHtmlExportRun[];
  } else if (input && typeof input === "object") {
    const o = input as Record<string, unknown>;
    if (typeof o.title === "string" && o.title.trim()) title = o.title.trim();
    if (typeof o.chatTitle === "string" && o.chatTitle.trim()) title = o.chatTitle.trim();
    if (typeof o.taskTitle === "string" && o.taskTitle.trim() && title === "Chat export") title = o.taskTitle.trim();
    if (Array.isArray(o.runs)) runs = o.runs as ChatHtmlExportRun[];
    if (Array.isArray(o.attachments)) runs = [{ attachments: o.attachments as AttachmentMeta[], prompt: "", items: [] }];
    if (o.exportedAt !== undefined) exportedAt = o.exportedAt as string | Date | number;
    if (typeof o.imageCapBytes === "number") imageCapBytes = o.imageCapBytes;
    if (typeof o.includeImages === "boolean") includeImages = o.includeImages;
    if (o.providerLabels && typeof o.providerLabels === "object") providerLabels = o.providerLabels as Record<string, string>;
  }

  if (options) {
    if (typeof options.title === "string" && options.title.trim()) title = options.title.trim();
    if (typeof options.chatTitle === "string" && options.chatTitle.trim()) title = options.chatTitle.trim();
    if (typeof options.taskTitle === "string" && options.taskTitle.trim() && title === "Chat export") title = options.taskTitle.trim();
    if (options.exportedAt !== undefined) exportedAt = options.exportedAt;
    if (typeof options.imageCapBytes === "number") imageCapBytes = options.imageCapBytes;
    if (typeof options.includeImages === "boolean") includeImages = options.includeImages;
    if (options.providerLabels) providerLabels = options.providerLabels;
  }

  if (input === null || input === undefined) runs = runs || [];

  const exported = exportedAt instanceof Date ? exportedAt.toISOString() : typeof exportedAt === "number" ? new Date(exportedAt).toISOString() : (exportedAt as string | undefined) || new Date().toISOString();

  return { title, exportedAt: exported, runs, imageCapBytes, includeImages, providerLabels };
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
    if (item.kind === "assistant" || item.kind === "user") {
      const role = item.kind === "assistant" ? "Assistant" : "User";
      const cls = item.kind;
      turns.push(`<div class="turn ${cls}"><div class="role">${role}</div>${renderTextBlock(item.text)}</div>`);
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
    // thinking items are intentionally omitted (hidden provider reasoning).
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

export function buildChatHtml(input?: ChatHtmlExportInput | ChatHtmlExportRun[] | string | null, options?: ChatHtmlExportOptions): string {
  const { title, exportedAt, runs, imageCapBytes, includeImages, providerLabels } = normalize(input, options);

  // #1147: a plain text divider where the chat moves to another provider (the carried summary is not exported).
  const boundaryHtml = (i: number): string => {
    const b = providerBoundaryAt(runs as ChatHtmlExportRun[], i);
    return b ? `<p class="boundary" role="separator">${escapeHtml(providerBoundaryText(providerLabels[b.provider] || b.provider, b.carry))}</p>\n` : "";
  };
  const runsHtml = runs.length
    ? runs.map((r, i) => boundaryHtml(i) + renderRun(r as ChatHtmlExportRun, i, imageCapBytes, includeImages)).join("\n")
    : `<section class="empty"><p>No runs in this chat.</p></section>`;

  const omittedSummary = runs.some((r) => {
    const rr = r as ChatHtmlExportRun;
    return rr.history?.source === "skeleton" || runWasTrimmed((rr.items ?? []) as TimelineItem[]);
  })
    ? `<p class="note warning">Some sections were pruned, missing or truncated. Load full history through the existing action before exporting to include more.</p>`
    : "";

  const style = `
    :root { color-scheme: light dark; }
    body { font-family: system-ui, -apple-system, sans-serif; margin: 0; padding: 24px; line-height: 1.5; color: rgb(31,35,40); background: rgb(255,255,255); }
    @media (prefers-color-scheme: dark) { body { color: rgb(230,237,243); background: rgb(13,17,23); } }
    h1 { ${'font-size'}: 1.5rem; margin: 0 0 8px; }
    h2 { ${'font-size'}: 1.1rem; margin: 16px 0 8px; }
    .meta { color: rgb(101,109,118); ${'font-size'}: 0.85rem; }
    @media (prefers-color-scheme: dark) { .meta { color: rgb(141,150,160); } }
    .note { padding: 8px 12px; border-radius: 6px; background: rgb(255,248,197); color: rgb(109,95,0); ${'font-size'}: 0.9rem; }
    @media (prefers-color-scheme: dark) { .note { background: rgb(61,47,0); color: rgb(240,192,0); } }
    .note.warning { background: rgb(255,235,233); color: rgb(164,14,38); }
    @media (prefers-color-scheme: dark) { .note.warning { background: rgb(61,18,22); color: rgb(255,123,114); } }
    .turn { margin: 8px 0; padding: 10px 12px; border-radius: 8px; background: rgb(246,248,250); }
    @media (prefers-color-scheme: dark) { .turn { background: rgb(22,27,34); } }
    .role { font-weight: 600; ${'font-size'}: 0.8rem; text-transform: uppercase; letter-spacing: 0.04em; margin-bottom: 4px; }
    .text { white-space: pre-wrap; word-break: break-word; margin: 0; font-family: inherit; }
    .ts { ${'font-size'}: 0.75rem; color: rgb(101,109,118); margin-top: 4px; }
    .tool-call { margin: 8px 0; padding: 8px 10px; border: 1px solid rgb(208,215,222); border-radius: 6px; }
    @media (prefers-color-scheme: dark) { .tool-call { border-color: rgb(48,54,61); } }
    details { margin: 4px 0; }
    summary { cursor: pointer; }
    .boundary { text-align: center; color: rgb(101,109,118); ${'font-size'}: 0.85rem; margin: 16px 0; }
    .marker { font-style: italic; color: rgb(101,109,118); margin: 4px 0; }
    .att-img img { max-width: 100%; height: auto; margin-top: 4px; }
    .omitted { font-style: italic; color: rgb(164,14,38); }
    footer { margin-top: 24px; ${'font-size'}: 0.8rem; color: rgb(101,109,118); }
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

export default buildChatHtml;

export function chatHtmlDownloadName(title: string): string {
  const base = sanitizeDownloadName(title || "chat");
  if (!base.toLowerCase().endsWith(".html")) return `${base}.html`;
  return base;
}
