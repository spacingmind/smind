import { describe, expect, it } from "vitest";

import { workspaceErrorMessage } from "@/components/add-project/workspace-error";

describe("workspaceErrorMessage (UAT A-15)", () => {
  it("turns a missing path's raw stat error into a plain sentence", () => {
    const raw = 'workspace.create: workspace path "/Users/me/.nope": stat /Users/me/.nope: no such file or directory';
    expect(workspaceErrorMessage(raw)).toBe("That folder doesn't exist on this host.");
  });

  it.each([
    [
      'workspace path "/tmp/file.txt" is not a directory',
      "That path is a file, not a folder.",
    ],
    ['workspace path "relative/dir" must be absolute', "Use an absolute path, or start with ~."],
    [
      'workspace.create: workspace path "/root/secret": open /root/secret: permission denied',
      "You don't have permission to open that folder.",
    ],
    [
      'workspace path "/repo" is refused: this folder is already a project, or is inside or contains another project',
      "That folder is already a project, or overlaps another project.",
    ],
    [
      'workspace path "/" is refused: the filesystem root',
      "The filesystem root can't be a project. Choose a folder inside it.",
    ],
    [
      'workspace path "/Users/me" is refused: your home folder itself or a folder that contains it',
      "Choose a folder inside your home folder, not the home folder itself.",
    ],
    [
      "workspace path \"/Users/me/.smind\" is refused: sMind's own data folder",
      "sMind's own data folder can't be a project. Choose another folder.",
    ],
    [
      'parent folder "/tmp/file.txt" is not a directory',
      "The parent is a file, not a folder. Choose a folder to hold the new project.",
    ],
  ])("maps %s", (raw, want) => {
    expect(workspaceErrorMessage(raw)).toBe(want);
  });

  it("keeps an unknown daemon message but drops its method label", () => {
    const message = workspaceErrorMessage("workspace.create: cannot register this project right now");
    expect(message).toBe("Cannot register this project right now.");
    expect(message).not.toContain("workspace.create");
    expect(message).not.toContain("workspace path");
  });

  it("never leaves raw filesystem or internal wording in a mapped error", () => {
    for (const raw of [
      'workspace.create: workspace path "/x": stat /x: no such file or directory',
      'workspace path "/x": lstat /x: no such file or directory',
    ]) {
      const message = workspaceErrorMessage(raw);
      expect(message).not.toMatch(/workspace\.create|workspace path|stat |lstat /);
    }
  });
});
