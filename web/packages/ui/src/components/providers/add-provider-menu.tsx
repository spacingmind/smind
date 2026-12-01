import type { JSX } from "react";

import { Icons } from "@/lib/icons";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";

/** The list page's single "Add provider" menu: one trigger, the three ways in (issue 1080). */
export function AddProviderMenu({ onOpen }: { onOpen: (kind: "account" | "instance" | "recipe") => void }): JSX.Element {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button size="sm" data-testid="providers-add-menu">
          <Icons.add />
          Add provider
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem data-testid="providers-add-account" onSelect={() => onOpen("account")}>
          Connect an account
        </DropdownMenuItem>
        <DropdownMenuItem data-testid="providers-add-instance" onSelect={() => onOpen("instance")}>
          Add an instance
        </DropdownMenuItem>
        <DropdownMenuItem data-testid="providers-add-recipe" onSelect={() => onOpen("recipe")}>
          Add from a recipe
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
