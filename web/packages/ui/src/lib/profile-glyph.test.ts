import { describe, expect, it } from "vitest";

import { profileGlyphShape, profileInitials } from "@/lib/profile-glyph";

describe("profileInitials", () => {
  it("takes the first letters of the first two words", () => {
    expect(profileInitials("Quick Fixes")).toBe("QF");
    expect(profileInitials("ui work")).toBe("UW");
    expect(profileInitials("code-review bot")).toBe("CR");
    expect(profileInitials("plan_mode")).toBe("PM");
  });

  it("takes the first two characters of a single word", () => {
    expect(profileInitials("Reviewer")).toBe("Re");
    expect(profileInitials("GLM")).toBe("Gl");
    expect(profileInitials("x")).toBe("X");
  });

  it("skips punctuation and emoji, keeps digits and non-Latin letters", () => {
    expect(profileInitials("  (Reviewer)  ")).toBe("Re");
    expect(profileInitials("🚀 Launch Prep")).toBe("LP");
    expect(profileInitials("2nd opinion")).toBe("2O");
    expect(profileInitials("Ревьюер")).toBe("Ре");
  });

  it("returns empty for a name with no letter or digit (the caller falls back to the generic mark)", () => {
    expect(profileInitials("")).toBe("");
    expect(profileInitials("   ")).toBe("");
    expect(profileInitials("🚀 --")).toBe("");
  });

  it("a long name still yields at most two characters", () => {
    expect(profileInitials("A very long profile name that goes on and on")).toBe("AV");
  });
});

describe("profileGlyphShape", () => {
  it("is stable for the same id", () => {
    expect(profileGlyphShape("42")).toBe(profileGlyphShape("42"));
  });

  it("yields both shapes across ids, so duplicate initials can still differ", () => {
    const shapes = new Set(["1", "2", "3", "4", "5", "6", "7", "8"].map(profileGlyphShape));
    expect(shapes).toEqual(new Set(["square", "circle"]));
  });
});
