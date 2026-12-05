import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { ValidationCard } from "@/components/validation/validation-card";
import type { ValidationView } from "@/lib/validation-types";

afterEach(() => cleanup());

const base: ValidationView = {
  id: 1,
  taskId: 1,
  contractId: 1,
  contractVersion: 2,
  commitSha: "a".repeat(40),
  status: "pass",
  mergeReady: true,
  validatorProfile: "validator",
  createdAt: "2026-01-01T00:00:00Z",
  finishedAt: "2026-01-01T00:01:00Z",
  evidenceDir: "/tmp/ev",
  validatorTaskId: 9,
};

describe("ValidationCard", () => {
  it("pass", () => {
    render(<ValidationCard validation={base} headSha={"a".repeat(40)} />);
    expect(screen.getByTestId("validation-card")).toBeTruthy();
    expect(screen.getByTestId("validation-verdict").textContent).toContain("pass");
    expect(screen.getByTestId("validation-verdict").className).toContain("text-success");
    expect(screen.getByTestId("validation-merge-ready").textContent).toContain("Merge ready");
  });
  it("fail", () => {
    render(<ValidationCard validation={{ ...base, status: "fail", mergeReady: false, notReadyReason: "the latest verdict is not a pass" }} headSha={"a".repeat(40)} />);
    expect(screen.getByTestId("validation-verdict").textContent).toContain("fail");
    expect(screen.getByTestId("validation-verdict").className).toContain("text-destructive");
  });
  it("blocked", () => {
    render(<ValidationCard validation={{ ...base, status: "blocked", mergeReady: false, notReadyReason: "the latest verdict is not a pass" }} headSha={"a".repeat(40)} />);
    expect(screen.getByTestId("validation-verdict").textContent).toContain("blocked");
    expect(screen.getByTestId("validation-verdict").className).toContain("text-warning-text");
  });
  it("stale head", () => {
    render(<ValidationCard validation={{ ...base, mergeReady: false, notReadyReason: "stale: the branch head moved after this verdict" }} headSha={"b".repeat(40)} />);
    expect(screen.getByTestId("validation-stale-head")).toBeTruthy();
    expect(screen.getByTestId("validation-merge-ready").textContent).toContain("stale");
  });
  it("scope violation", () => {
    render(<ValidationCard validation={{ ...base, scopeViolation: true, mergeReady: false, notReadyReason: "the validator changed the lead's worktree (scope violation)" }} headSha={"a".repeat(40)} />);
    expect(screen.getByTestId("validation-merge-ready").textContent).toContain("scope violation");
  });
});
