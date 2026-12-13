import { describe, expect, it, vi } from "vitest";
import { createElement } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { ChatHtmlExportDialog } from "@/components/chat-html-export-dialog";

import { buildChatHtml, chatHtmlDownloadName, CHAT_HTML_EXPORT_IMAGE_CAP_BYTES } from "@/lib/chat-html-export";

describe("chat html export", () => {
  it("chat_html_export_multi_run_order", () => {
    const html = buildChatHtml({
      title: "My chat",
      exportedAt: "2024-01-01T00:00:00Z",
      runs: [
        { id: "r1", prompt: "first", items: [{ kind: "assistant", id: "a", text: "answer one" } as any], startedAt: "t1" },
        { id: "r2", prompt: "second", items: [{ kind: "assistant", id: "b", text: "answer two" } as any], startedAt: "t2" },
      ],
    });
    const i1 = html.indexOf("first");
    const i2 = html.indexOf("second");
    const a1 = html.indexOf("answer one");
    const a2 = html.indexOf("answer two");
    expect(i1).toBeGreaterThan(-1);
    expect(i1).toBeLessThan(i2);
    expect(a1).toBeLessThan(a2);
    expect(html).toContain("Run 1");
    expect(html).toContain("Run 2");
  });

  it("chat_html_export_offline_no_network", () => {
    const html = buildChatHtml({ title: "x", runs: [] });
    expect(html).toContain("<!DOCTYPE html>");
    expect(html).not.toMatch(/<script/i);
    expect(html).not.toMatch(/<link[^>]+rel=["']stylesheet/i);
    expect(html).not.toMatch(/https?:\/\//i);
    expect(html).toContain('charset="utf-8"');
  });

  it("chat_html_export_untrusted_markup_and_link_protocols", () => {
    const html = buildChatHtml({
      title: "<img src=x onerror=alert(1)>",
      runs: [{ prompt: "<script>alert(2)</script>", items: [{ kind: "assistant", id: "a", text: "click javascript:alert(3) and https://example.com/x?a=1 and https://example.com/a?x=1&y=2" } as any] }],
    });
    expect(html).not.toContain("<script>");
    expect(html).toContain("&lt;script&gt;alert(2)&lt;/script&gt;");
    expect(html).not.toMatch(/href\s*=\s*["']?\s*javascript:/i);
    expect(html).toContain('href="https://example.com/a?x=1&amp;y=2"');    expect(html).toContain("https://example.com/x?a=1");
  });

  it("chat_html_export_pruned_history_marked", () => {
    const html = buildChatHtml({
      title: "x",
      runs: [{ prompt: "p", items: [{ kind: "assistant", id: "a", text: "hi…[5 bytes omitted]…" } as any], history: { source: "skeleton", reason: "rebuild_not_requested", canLoadFull: true } }],
    });
    expect(html.toLowerCase()).toContain("summary");
    expect(html.toLowerCase()).toContain("load full history");
  });

  it("chat_html_export_attachments_and_size_cap", () => {
    const small = "AAAA";
    const bigSize = CHAT_HTML_EXPORT_IMAGE_CAP_BYTES + 10;
    const html = buildChatHtml({
      title: "x",
      runs: [
        {
          prompt: "p",
          items: [{ kind: "tool_call", id: "t", toolCallId: "tc", toolName: "x", status: "completed", result: { token: "secret123" } } as any],
          attachments: [
            { id: "1", kind: "image", name: "small.png", mimeType: "image/png", size: 4, data: small } as any,
            { id: "2", kind: "image", name: "big.png", mimeType: "image/png", size: bigSize, data: "BBBB" } as any,
            { id: "3", kind: "file", name: "doc.txt", mimeType: "text/plain", size: 10 } as any,
            { id: "4", kind: "image", name: "missing.png", mimeType: "image/png", size: 4 } as any,
          ],
        },
      ],
      imageCapBytes: CHAT_HTML_EXPORT_IMAGE_CAP_BYTES,
    });
    expect(html).toContain("small.png");
    expect(html).toContain("data:image/png;base64,AAAA");
    expect(html).toContain("big.png");
    expect(html).toContain("exceeds size cap");
    expect(html).toContain("missing.png");
    expect(html).toContain("content not loaded");
    expect(html).toContain("doc.txt");
    expect(html).toContain("[redacted]");
    expect(html).not.toContain("secret123");
  });

  it("chat_html_export_empty_unicode_and_filename", () => {
    const html = buildChatHtml({ title: "Café — 日本", runs: [] });
    expect(html).toContain("Café");
    expect(html).toContain("日本");
    expect(html).toContain("No runs");
    expect(html).toContain("Selected transcript content may itself be sensitive.");
    expect(chatHtmlDownloadName("Café — 日本")).toMatch(/\.html$/);
    expect(chatHtmlDownloadName("../../")).toBe("download.html");
  });

  it("chat_html_export_cancel_and_read_failure", () => {
    expect(() => buildChatHtml(null as any)).not.toThrow();
    expect(() => buildChatHtml()).not.toThrow();
    expect(buildChatHtml()).toContain("<!DOCTYPE html>");
    const onOpenChange = vi.fn();
    render(createElement(ChatHtmlExportDialog, { open: true, onOpenChange, title: "t", runs: [] }));
    fireEvent.click(screen.getByTestId("chat-html-export-cancel"));
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  // #1147 (the Human decision recommended in the issue): a provider change is a plain text divider; the summary is not exported.
  it("writes a plain text divider where the chat moves to another provider, and none for the same provider", () => {
    const html = buildChatHtml({
      title: "Switch",
      exportedAt: "2024-01-01T00:00:00Z",
      providerLabels: { glm: "GLM" },
      runs: [
        { id: "r1", provider: "claude-native", prompt: "first", items: [] },
        { id: "r2", provider: "claude-native", carry: "native", prompt: "second", items: [] },
        { id: "r3", provider: "glm", carry: "summary", prompt: "third", items: [] },
      ],
    });
    const dividers = html.match(/<p class="boundary" role="separator">[^<]*<\/p>/g) ?? [];
    expect(dividers).toEqual(['<p class="boundary" role="separator">Continued on GLM · earlier turns carried as a summary</p>']);
    expect(html.indexOf("second")).toBeLessThan(html.indexOf("Continued on GLM"));
    expect(html.indexOf("Continued on GLM")).toBeLessThan(html.indexOf("third"));
    expect(html).not.toContain("Summary sent to the agent");
  });
});
