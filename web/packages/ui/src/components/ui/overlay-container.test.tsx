import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";

// Our Dialog is a native <dialog> in the browser's top layer, which paints above everything outside it, whatever the z-index.
// A Radix overlay portalled to <body> would open behind the dialog that holds its trigger. Inside a dialog the overlays portal
// into the dialog (its overlay-root node); outside a dialog they keep going to <body>.
describe("overlay container", () => {
  it("radix_overlays_opened_inside_a_dialog_portal_into_it", () => {
    render(
      <Dialog open>
        <DialogContent>
          <DialogTitle>T</DialogTitle>
          <Select open value="a">
            <SelectTrigger><SelectValue /></SelectTrigger>
            <SelectContent><SelectItem value="a">Alpha</SelectItem></SelectContent>
          </Select>
          <DropdownMenu open>
            <DropdownMenuTrigger>Menu</DropdownMenuTrigger>
            <DropdownMenuContent><DropdownMenuItem>Item</DropdownMenuItem></DropdownMenuContent>
          </DropdownMenu>
          <Popover open>
            <PopoverTrigger>Pop</PopoverTrigger>
            <PopoverContent>Body</PopoverContent>
          </Popover>
        </DialogContent>
      </Dialog>,
    );
    for (const slot of ["select-content", "dropdown-menu-content", "popover-content"]) {
      const el = document.querySelector(`[data-slot="${slot}"]`);
      expect(el, slot).not.toBeNull();
      expect(el!.closest('[data-slot="overlay-root"]'), `${slot} is inside the dialog's overlay root`).not.toBeNull();
      expect(el!.closest('[data-slot="dialog-content"]'), `${slot} is inside the dialog`).not.toBeNull();
    }
  });

  it("radix_overlays_outside_a_dialog_still_portal_to_body", () => {
    render(
      <DropdownMenu open>
        <DropdownMenuTrigger>Menu</DropdownMenuTrigger>
        <DropdownMenuContent><DropdownMenuItem>Item</DropdownMenuItem></DropdownMenuContent>
      </DropdownMenu>,
    );
    const el = document.querySelector('[data-slot="dropdown-menu-content"]')!;
    expect(el.closest('[data-slot="overlay-root"]')).toBeNull();
    expect(el.parentElement?.parentElement).toBe(document.body);
  });
});
