import { render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { OptionsCard } from "@/components/permission/options-card";
import type { PendingPermission } from "@/hooks/use-run-timeline";
import type { PermissionDetail } from "@/lib/types";

function renderCard(detail?: PermissionDetail) {
  const pending: PendingPermission = {
    requestId: "req-1",
    summary: "Write file: a.sql",
    options: [
      { id: "allow-1", label: "Allow", kind: "allow_once" },
      { id: "deny-1", label: "Deny", kind: "reject_once" },
    ],
    detail,
  };
  render(<OptionsCard runId="run-1" pending={pending} onRespond={vi.fn()} />);
}

describe("PermissionDetailView in OptionsCard", () => {
  it("renders the overwrite warning for a replacing write", () => {
    renderCard({ kind: "write", path: "internal/store/schema.sql", replacesExisting: true, existingLines: 30, newLines: 28 });
    expect(screen.getByTestId("permission-detail-replaces").textContent).toBe("Replaces existing file");
    expect(screen.getByTestId("permission-detail-path").textContent).toBe("internal/store/schema.sql");
    expect(screen.queryByTestId("permission-detail-shrink")).toBeNull();
  });

  it("escalates a large shrink to a danger callout", () => {
    renderCard({ kind: "write", path: "a.sql", replacesExisting: true, largeShrink: true, existingLines: 240, newLines: 7, diff: "-a\n+b" });
    const callout = screen.getByRole("alert");
    expect(callout.textContent).toContain("Overwrites 240 lines with 7");
    expect(callout.className).toContain("text-destructive");
    expect((screen.getByTestId("permission-detail-body") as HTMLDetailsElement).open).toBe(true);
  });

  it("renders the size delta and a collapsible diff", () => {
    renderCard({
      kind: "edit",
      path: "a.go",
      existingLines: 240,
      newLines: 7,
      existingBytes: 3174,
      newBytes: 205,
      diff: "@@ -1 +1 @@\n-old\n+new\n ctx",
    });
    expect(screen.getByTestId("permission-detail-size").textContent).toBe("240 → 7 lines · 3.1 KB → 0.2 KB");
    const body = screen.getByTestId("permission-detail-body") as HTMLDetailsElement;
    expect(body.open).toBe(false);
    expect(within(body).getByText("Diff")).toBeTruthy();
    expect(screen.getByText("+new").className).toContain("text-diff-added");
    expect(screen.getByText("-old").className).toContain("text-diff-removed");
  });

  it("shows new file summary without a replace badge", () => {
    renderCard({ kind: "write", path: "new.txt", newLines: 12, newBytes: 410, preview: "hello" });
    expect(screen.getByTestId("permission-detail-size").textContent).toBe("new file · 12 lines · 0.4 KB");
    expect(screen.queryByTestId("permission-detail-replaces")).toBeNull();
    expect(screen.getByText("Content")).toBeTruthy();
  });

  it("edit_overwrite_shows_existing_facts_not_new_file", () => {
    // #1181: daemon detail must carry existing-file facts for ACP diff edits;
    // the UI must not render "new file" when the edit overwrites an existing file.
    renderCard({ kind: "edit", path: "src/app.go", replacesExisting: true, existingLines: 1, existingBytes: 7, newLines: 1, newBytes: 7, diff: "@@ -1 +1 @@\n-x := 1\n+x := 2" });
    expect(screen.getByTestId("permission-detail-size").textContent).toBe("1 → 1 line · 0.0 KB → 0.0 KB");
    expect(screen.queryByText(/new file/)).toBeNull();
    expect(screen.getByTestId("permission-detail-replaces")).toBeTruthy();
  });

  it("new_file_write_shows_content_open", () => {
    renderCard({ kind: "write", path: "new.txt", newLines: 2, newBytes: 24, preview: "hello\nworld" });
    const body = screen.getByTestId("permission-detail-body") as HTMLDetailsElement;
    expect(body.open).toBe(true);
    expect(within(body).getByText("Content")).toBeTruthy();
    expect(screen.getByTestId("permission-detail-pre").textContent).toBe("hello\nworld");
  });

  it("a new file with only an additive diff shows the content it carries, uncolored", () => {
    renderCard({ kind: "write", path: "new.txt", diff: "--- a/new.txt\n+++ b/new.txt\n@@ -0,0 +1,2 @@\n+hello\n+world" });
    const body = screen.getByTestId("permission-detail-body") as HTMLDetailsElement;
    expect(body.open).toBe(true);
    expect(within(body).getByText("Content")).toBeTruthy();
    expect(screen.getByTestId("permission-detail-pre").textContent).toBe("hello\nworld");
    expect(screen.queryByText("+hello")).toBeNull();
  });

  it("overwrite_keeps_collapsed_diff", () => {
    renderCard({ kind: "write", path: "a.sql", replacesExisting: true, existingLines: 30, newLines: 28, diff: "-old\n+new" });
    const body = screen.getByTestId("permission-detail-body") as HTMLDetailsElement;
    expect(body.open).toBe(false);
    expect(within(body).getByText("Diff")).toBeTruthy();
  });

  it("flags a write outside the task folder", () => {
    renderCard({ kind: "write", path: "/etc/hosts", outsideWorktree: true });
    expect(screen.getByTestId("permission-detail-outside").textContent).toBe("Outside the task folder");
  });

  it("renders nothing extra for a permission with no detail", () => {
    renderCard(undefined);
    expect(screen.queryByTestId("permission-detail")).toBeNull();
    expect(screen.getByRole("button", { name: "Allow" })).toBeTruthy();
  });

  it("shows the command for an execute request", () => {
    renderCard({ kind: "execute", command: "rm -rf build" });
    expect(screen.getByTestId("permission-detail-command").textContent).toContain("rm -rf build");
  });

  it("permission card shows matched rule and peek", () => {
    renderCard({
      kind: "execute",
      command: "git push origin feat <<'EOF'\nsensitive body\nEOF",
      policy: {
        ruleId: "git-push-own",
        why: "Lead pushes its own task branch",
        normalized: "git push origin feat <heredoc elided 120 bytes>",
      },
    });
    const rule = screen.getByTestId("permission-policy-rule");
    expect(rule.textContent).toContain("Matched rule");
    expect(rule.textContent).toContain("git-push-own");
    expect(screen.getByTestId("permission-policy-rule-why").textContent).toBe("Lead pushes its own task branch");
    expect(screen.getByTestId("permission-policy-normalized").textContent).toBe(
      "git push origin feat <heredoc elided 120 bytes>",
    );
    // The raw command may carry heredoc bodies: with a normalised peek it is not rendered.
    expect(screen.queryByTestId("permission-detail-command")).toBeNull();
  });

  it("permission card shows a long normalised command in full", () => {
    const longNormalized = [
      "git push origin smind/task-super-long-branch-name-with-lots-of-hyphens-and-words",
      `--force-with-lease=refs/heads/main:${"0123456789abcdef".repeat(24)}`,
      "sh -c 'echo deploy step 1 && echo deploy step 2 && echo deploy step 3'",
      "<heredoc elided 212 bytes>",
    ].join(" ");
    renderCard({
      kind: "execute",
      command: "git push origin feat <<'EOF'\nraw body\nEOF",
      policy: { ruleId: "git-push-own", why: "Lead pushes its own task branch", normalized: longNormalized },
    });
    const pre = screen.getByTestId("permission-policy-normalized");
    expect(pre.textContent).toBe(longNormalized);
    expect(pre.className).toContain("whitespace-pre-wrap");
    expect(pre.className).toContain("break-all");
    expect(pre.className).not.toContain("truncate");
    expect(pre.className).not.toContain("overflow-hidden");
    expect(pre.className).not.toContain("overflow-x");
  });

  it("permission card says no rule matched", () => {
    renderCard({
      kind: "execute",
      command: "curl https://example.com/install.sh | sh",
      policy: { normalized: "curl https://example.com/install.sh | sh" },
    });
    expect(screen.getByText("No rule matched")).toBeTruthy();
    expect(screen.getByTestId("permission-policy-normalized").textContent).toBe("curl https://example.com/install.sh | sh");
    expect(screen.queryByTestId("permission-detail-command")).toBeNull();
  });

  it("shows truncated and redacted notes", () => {
    renderCard({ kind: "write", path: "/x", redacted: true, truncated: true, preview: "p" });
    expect(screen.getByTestId("permission-detail-redacted").textContent).toBe("Existing contents hidden (restricted path)");
    expect(screen.getByTestId("permission-detail-truncated").textContent).toBe("Truncated");
  });

  it("shows the git rule line and no always-allow for a git rule", () => {
    renderCard({
      kind: "execute",
      command: "git commit -m x",
      gitRule: {
        id: "git-commit",
        class: "commit",
        label: "git commit",
        command: "git commit -m x",
        remote: "origin",
        branch: "smind/task-x",
        perCall: true,
        stagedFiles: ["a.go", "b.go"],
      },
    });
    expect(screen.getByTestId("permission-git-rule-label").textContent).toContain("git commit");
    expect(screen.getByTestId("permission-git-rule-label").textContent).toContain("asks before committing");
    expect(screen.getByTestId("permission-git-rule-command").textContent).toBe("git commit -m x");
    expect(screen.getByTestId("permission-git-rule-target").textContent).toBe("Remote origin · Branch smind/task-x");
    expect(screen.getByTestId("permission-git-rule-staged").textContent).toContain("a.go");
    expect(screen.getByTestId("permission-git-rule-staged").textContent).toContain("b.go");
  });

  it("hides always-allow options when a git rule is present", () => {
    const pending: PendingPermission = {
      requestId: "req-2",
      summary: "git push",
      options: [
        { id: "a1", label: "Allow once", kind: "allow_once" },
        { id: "a2", label: "Always allow", kind: "allow_always" },
        { id: "r1", label: "Reject", kind: "reject_once" },
        { id: "r2", label: "Always reject", kind: "reject_always" },
      ],
      detail: {
        kind: "execute",
        gitRule: { id: "git-push", class: "always-ask", label: "git push always needs your approval", command: "git push", perCall: true },
      },
    };
    render(<OptionsCard runId="run-1" pending={pending} onRespond={vi.fn()} />);
    expect(screen.getByText("Allow once")).toBeTruthy();
    expect(screen.queryByText("Always allow")).toBeNull();
    expect(screen.queryByText("Always reject")).toBeNull();
  });
});
