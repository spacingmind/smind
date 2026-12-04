import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { ValidationHistory } from "@/components/validation/validation-history";
import type { ValidationView } from "@/lib/validation-types";

afterEach(() => cleanup());

const v = (id: number): ValidationView => ({
  id,
  taskId: 1,
  contractId: 1,
  contractVersion: 1,
  commitSha: "a".repeat(40),
  status: id === 1 ? "pass" : "fail",
  mergeReady: id === 1,
  createdAt: "2026-01-01T00:00:00Z",
});

describe("ValidationHistory", () => {
  it("renders collapsed then expands", () => {
    render(<ValidationHistory validations={[v(1), v(2)]} />);
    expect(screen.getByTestId("validation-history")).toBeTruthy();
    const toggle = screen.getByTestId("validation-history-toggle");
    fireEvent.click(toggle);
    expect(screen.getByTestId("validation-history-list")).toBeTruthy();
  });
});
