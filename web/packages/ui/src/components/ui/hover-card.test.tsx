import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { HoverCard, HoverCardContent, HoverCardTrigger } from "@/components/ui/hover-card";

function Harness({ open }: { open?: boolean }) {
  return (
    <HoverCard {...(open === undefined ? {} : { open })}>
      <HoverCardTrigger asChild>
        <button type="button">Hover me</button>
      </HoverCardTrigger>
      <HoverCardContent>Card body</HoverCardContent>
    </HoverCard>
  );
}

const card = () => document.querySelector('[data-slot="hover-card-content"]') as HTMLElement | null;

describe("hover card on Astryx", () => {
  afterEach(() => vi.useRealTimers());

  it("hover_card_opens_after_the_delay_and_stays_open_on_the_card", () => {
    vi.useFakeTimers();
    render(<Harness />);
    const trigger = screen.getByRole("button", { name: "Hover me" });
    expect(card()).toBeNull();

    fireEvent.mouseEnter(trigger);
    act(() => void vi.advanceTimersByTime(699));
    expect(card()).toBeNull();
    act(() => void vi.advanceTimersByTime(2));
    expect(card()).not.toBeNull();

    // Leaving the trigger for the card keeps it open past the close delay.
    fireEvent.mouseLeave(trigger);
    fireEvent.mouseEnter(screen.getByText("Card body"));
    act(() => void vi.advanceTimersByTime(1000));
    expect(card()).not.toBeNull();

    // Leaving the card closes it after the close delay.
    fireEvent.mouseLeave(screen.getByText("Card body"));
    act(() => void vi.advanceTimersByTime(299));
    expect(card()).not.toBeNull();
    act(() => void vi.advanceTimersByTime(400));
    expect(card()).toBeNull();
  });

  it("hover_card_surface_keeps_the_old_classes", () => {
    render(<Harness open />);
    const el = card();
    expect(el).not.toBeNull();
    for (const c of ["bg-popover", "border", "shadow-md", "rounded-md", "p-3", "w-72", "pointer-events-auto"]) {
      expect(el!.classList.contains(c), c).toBe(true);
    }
    expect(document.querySelectorAll('[aria-live], [role="status"]')).toHaveLength(0);
    expect(el!.querySelector('[data-slot="overlay-root"]')).not.toBeNull();
  });
});
