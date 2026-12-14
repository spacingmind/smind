/**
 * A profile's glyph (issue 1130), derived only from fields a profile already has -- its name and its id. No stored
 * icon or colour exists (that would be a new profile field and needs its own Proposal), so the glyph tells profiles
 * apart without colour: the name's initials, on one of two shapes picked from the id. The picker rows, the profile
 * editor's preview and the command palette all render it through `ProfileGlyph` (components/provider-icon.tsx).
 */

const LETTER_OR_DIGIT = /[\p{L}\p{N}]/u;

/**
 * Up to two characters: the first letters of the first two words ("Quick Fixes" -> "QF"), or the first two of a
 * single word ("Reviewer" -> "Re"). Punctuation, emoji and separators are skipped. "" when the name has no letter or
 * digit at all (the caller then falls back to the generic profile mark).
 */
export function profileInitials(name: string): string {
  const words = name
    .split(/[\s_\-./:]+/)
    .map((word) => Array.from(word).filter((ch) => LETTER_OR_DIGIT.test(ch)))
    .filter((chars) => chars.length > 0);
  const [first, second] = words;
  if (!first) return "";
  if (second) return `${first[0]!}${second[0]!}`.toUpperCase();
  return `${first[0]!.toUpperCase()}${(first[1] ?? "").toLowerCase()}`;
}

export type ProfileGlyphShape = "square" | "circle";

/** A stable, colour-free second cue from the id, so two profiles with the same initials usually still differ. */
export function profileGlyphShape(id: string): ProfileGlyphShape {
  let hash = 0;
  for (const ch of id) hash = (hash * 31 + ch.codePointAt(0)!) >>> 0;
  return hash % 2 === 0 ? "square" : "circle";
}
