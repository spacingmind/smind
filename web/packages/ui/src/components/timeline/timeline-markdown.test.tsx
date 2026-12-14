import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { TimelineMarkdown } from "@/components/timeline/timeline-markdown";

// The element styling lives in child-selector classes on the wrapper (no
// `prose` plugin in this project), so these assert the wrapper's own
// className rather than inspecting parsed markdown output.
describe("TimelineMarkdown styling", () => {
  it("inline code is a chip", () => {
    render(<TimelineMarkdown content="use `x` here" />);
    const wrapper = screen.getByTestId("timeline-markdown");
    expect(wrapper.className).toContain("[&_code]:rounded-md");
    expect(wrapper.className).toContain("[&_code]:bg-surface");
    expect(wrapper.className).toContain("[&_code]:px-1.5");
    expect(wrapper.className).toContain("[&_code]:py-0.5");
  });

  it("headings keep the type scale", () => {
    render(<TimelineMarkdown content="# Title" />);
    const wrapper = screen.getByTestId("timeline-markdown");
    expect(wrapper.className).toContain("[&_h1]:text-ui-xl");
    expect(wrapper.className).toContain("[&_h2]:text-ui-lg");
    expect(wrapper.className).toContain("[&_h3]:text-ui-base");
  });

  // Audit item 15 of the reference-parity plan (heading and inline-code spacing), as shipped in its timeline stage.
  it("headings, blocks and the code well keep their spacing", () => {
    render(<TimelineMarkdown content={"# Title\n\ntext"} />);
    const classes = screen.getByTestId("timeline-markdown").className.split(/\s+/);
    for (const c of [
      "[&_h1]:mt-4",
      "[&_h1]:mb-1.5",
      "[&_h2]:mt-4",
      "[&_h2]:mb-1.5",
      "[&_h3]:mt-2",
      "[&_h3]:mb-1",
      "[&_p]:my-1.5",
      "[&_ul]:my-1.5",
      "[&_ol]:my-1.5",
      "[&_li]:my-0.5",
      "[&_pre]:my-2",
      "[&_pre]:rounded-lg",
      "[&_pre]:border",
      "[&_pre]:p-3",
      "[&_pre_code]:p-0",
      "[&_th]:bg-surface",
      "[&>*:first-child]:mt-0",
      "[&>*:last-child]:mb-0",
    ]) {
      expect(classes, c).toContain(c);
    }
  });
});
