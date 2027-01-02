import { providerIdentity, providerShortName, type ProviderIdentity } from "@/lib/provider-catalog";
import { useProviderFamilies } from "@/stores/provider-families-store";
import { Icons } from "@/lib/icons";
import { profileGlyphShape, profileInitials } from "@/lib/profile-glyph";
import { cn } from "@/lib/utils";

interface GlyphProps {
  size?: number;
  className?: string;
}

/** `testId: null` drops the default `provider-glyph` test id (a glyph repeated inside an aria-hidden measuring copy must not duplicate ids). */
interface TestIdProps {
  testId?: string | null;
}

interface IconProps extends GlyphProps, TestIdProps {
  provider: string;
  /** What to render for providers with no brand mark: the family monogram (default) or a usage gauge. */
  fallback?: "agent" | "usage";
}

function MarkSvg({
  size = 16,
  className,
  d,
  testId = "provider-glyph",
  viewBox = "0 0 24 24",
}: GlyphProps & TestIdProps & { d: string; viewBox?: string }) {
  return (
    <svg
      aria-hidden
      width={size}
      height={size}
      viewBox={viewBox}
      fill="currentColor"
      fillRule="evenodd"
      className={className}
      data-testid={testId ?? undefined}
    >
      <path d={d} />
    </svg>
  );
}

// Brand marks (issue 1088): each family with a logo wears it at every size,
// in light and dark, monochrome via currentColor. Sources:
// - Claude and Codex: the marks this file always had.
// - simple-icons (CC0 paths, single 24x24 fill path each): Kimi, OpenCode,
//   GitHub Copilot, Cline, Cursor. OpenCode's mark was cross-checked against
//   sst/opencode's own logo (the same double-rect frame).
// - GLM: Z.AI's official logo.svg (https://z-cdn.chatglm.cn/z-ai/static/logo.svg):
//   the 30x30 rounded square with the knocked-out Z, verbatim path data, the
//   white stroke dropped. Fill-rule evenodd turns the Z into the hole.
// Goose, Antigravity, Oh My Pi and Mistral Vibe have no canonical monochrome mark that reads at 16px;
// they keep the letter monogram, like every custom ACP agent.
const CLAUDE_PATH =
  "M4.709 15.955l4.72-2.647.08-.23-.08-.128H9.2l-.79-.048-2.698-.073-2.339-.097-2.266-.122-.571-.121L0 11.784l.055-.352.48-.321.686.06 1.52.103 2.278.158 1.652.097 2.449.255h.389l.055-.157-.134-.098-.103-.097-2.358-1.596-2.552-1.688-1.336-.972-.724-.491-.364-.462-.158-1.008.656-.722.881.06.225.061.893.686 1.908 1.476 2.491 1.833.365.304.145-.103.019-.073-.164-.274-1.355-2.446-1.446-2.49-.644-1.032-.17-.619a2.97 2.97 0 01-.104-.729L6.283.134 6.696 0l.996.134.42.364.62 1.414 1.002 2.229 1.555 3.03.456.898.243.832.091.255h.158V9.01l.128-1.706.237-2.095.23-2.695.08-.76.376-.91.747-.492.584.28.48.685-.067.444-.286 1.851-.559 2.903-.364 1.942h.212l.243-.242.985-1.306 1.652-2.064.73-.82.85-.904.547-.431h1.033l.76 1.129-.34 1.166-1.064 1.347-.881 1.142-1.264 1.7-.79 1.36.073.11.188-.02 2.856-.606 1.543-.28 1.841-.315.833.388.091.395-.328.807-1.969.486-2.309.462-3.439.813-.042.03.049.061 1.549.146.662.036h1.622l3.02.225.79.522.474.638-.079.485-1.215.62-1.64-.389-3.829-.91-1.312-.329h-.182v.11l1.093 1.068 2.006 1.81 2.509 2.33.127.578-.322.455-.34-.049-2.205-1.657-.851-.747-1.926-1.62h-.128v.17l.444.649 2.345 3.521.122 1.08-.17.353-.608.213-.668-.122-1.374-1.925-1.415-2.167-1.143-1.943-.14.08-.674 7.254-.316.37-.729.28-.607-.461-.322-.747.322-1.476.389-1.924.315-1.53.286-1.9.17-.632-.012-.042-.14.018-1.434 1.967-2.18 2.945-1.726 1.845-.414.164-.717-.37.067-.662.401-.589 2.388-3.036 1.44-1.882.93-1.086-.006-.158h-.055L4.132 18.56l-1.13.146-.487-.456.061-.746.231-.243 1.908-1.312-.006.006z";
const CODEX_PATH =
  "M21.55 10.004a5.416 5.416 0 00-.478-4.501c-1.217-2.09-3.662-3.166-6.05-2.66A5.59 5.59 0 0010.831 1C8.39.995 6.224 2.546 5.473 4.838A5.553 5.553 0 001.76 7.496a5.487 5.487 0 00.691 6.5 5.416 5.416 0 00.477 4.502c1.217 2.09 3.662 3.165 6.05 2.66A5.586 5.586 0 0013.168 23c2.443.006 4.61-1.546 5.361-3.84a5.553 5.553 0 003.715-2.66 5.488 5.488 0 00-.693-6.497v.001zm-8.381 11.558a4.199 4.199 0 01-2.675-.954c.034-.018.093-.05.132-.074l4.44-2.53a.71.71 0 00.364-.623v-6.176l1.877 1.069c.02.01.033.029.036.05v5.115c-.003 2.274-1.87 4.118-4.174 4.123zM4.192 17.78a4.059 4.059 0 01-.498-2.763c.032.02.09.055.131.078l4.44 2.53c.225.13.504.13.73 0l5.42-3.088v2.138a.068.068 0 01-.027.057L9.9 19.288c-1.999 1.136-4.552.46-5.707-1.51h-.001zM3.023 8.216A4.15 4.15 0 015.198 6.41l-.002.151v5.06a.711.711 0 00.364.624l5.42 3.087-1.876 1.07a.067.067 0 01-.063.005l-4.489-2.559c-1.995-1.14-2.679-3.658-1.53-5.63h.001zm15.417 3.54l-5.42-3.088L14.896 7.6a.067.067 0 01.063-.006l4.489 2.557c1.998 1.14 2.683 3.662 1.529 5.633a4.163 4.163 0 01-2.174 1.807V12.38a.71.71 0 00-.363-.623zm1.867-2.773a6.04 6.04 0 00-.132-.078l-4.44-2.53a.731.731 0 00-.729 0l-5.42 3.088V7.325a.068.068 0 01.027-.057L14.1 4.713c2-1.137 4.555-.46 5.707 1.513.487.833.664 1.809.499 2.757h.001zm-11.741 3.81l-1.877-1.068a.065.065 0 01-.036-.051V6.559c.001-2.277 1.873-4.122 4.181-4.12.976 0 1.92.338 2.671.954-.034.018-.092.05-.131.073l-4.44 2.53a.71.71 0 00-.365.623l-.003 6.173v.002zm1.02-2.168L12 9.25l2.414 1.375v2.75L12 14.75l-2.415-1.375v-2.75z";
const ZAI_PATH =
  "M24.51 28.51H5.49c-2.21 0-4-1.79-4-4V5.49c0-2.21 1.79-4 4-4h19.03c2.21 0 4 1.79 4 4v19.03C28.51 26.72 26.72 28.51 24.51 28.51zM15.47 7.1l-1.3 1.85c-.2.29-.54.47-.9.47h-7.1V7.09C6.16 7.1 15.47 7.1 15.47 7.1zM24.3 7.1L13.14 22.91H5.7L16.86 7.1zM14.53 22.91l1.31-1.86c.2-.29.54-.47.9-.47h7.09v2.33H14.53z";
const ZAI_VIEWBOX = "0 0 30 30";
const KIMI_PATH =
  "M21.765.351C22.998.351 24 1.353 24 2.586S22.998 4.82 21.765 4.82h-1.974c-.15 0-.26-.12-.26-.26V2.586A2.237 2.237 0 0 1 21.765.35M9.41 13.388l8.447-8.377c.16-.16.07-.471-.14-.471h-4.55s-.1.02-.14.06l-9.099 9.029c-.14.14-.35.02-.35-.21V4.81c0-.15-.1-.27-.221-.27H.22c-.12 0-.22.12-.22.27v18.57c0 .15.1.27.22.27h3.137c.12 0 .22-.12.22-.27v-3.79c0-.08.03-.16.08-.21l2.826-2.796c.07-.07.16-.08.241-.03l7.546 5.551a8.9 8.9 0 0 0 4.018 1.493c.12.01.23-.11.23-.27V19.76c0-.14-.08-.25-.19-.26a5.8 5.8 0 0 1-2.355-.942l-6.533-4.73c-.14-.09-.15-.32-.03-.441";
const OPENCODE_PATH = "M22 24H2V0h20zM17 4.8H7v14.4h10z";
const COPILOT_PATH =
  "M23.922 16.997C23.061 18.492 18.063 22.02 12 22.02 5.937 22.02.939 18.492.078 16.997A.641.641 0 0 1 0 16.741v-2.869a.883.883 0 0 1 .053-.22c.372-.935 1.347-2.292 2.605-2.656.167-.429.414-1.055.644-1.517a10.098 10.098 0 0 1-.052-1.086c0-1.331.282-2.499 1.132-3.368.397-.406.89-.717 1.474-.952C7.255 2.937 9.248 1.98 11.978 1.98c2.731 0 4.767.957 6.166 2.093.584.235 1.077.546 1.474.952.85.869 1.132 2.037 1.132 3.368 0 .368-.014.733-.052 1.086.23.462.477 1.088.644 1.517 1.258.364 2.233 1.721 2.605 2.656a.841.841 0 0 1 .053.22v2.869a.641.641 0 0 1-.078.256Zm-11.75-5.992h-.344a4.359 4.359 0 0 1-.355.508c-.77.947-1.918 1.492-3.508 1.492-1.725 0-2.989-.359-3.782-1.259a2.137 2.137 0 0 1-.085-.104L4 11.746v6.585c1.435.779 4.514 2.179 8 2.179 3.486 0 6.565-1.4 8-2.179v-6.585l-.098-.104s-.033.045-.085.104c-.793.9-2.057 1.259-3.782 1.259-1.59 0-2.738-.545-3.508-1.492a4.359 4.359 0 0 1-.355-.508Zm2.328 3.25c.549 0 1 .451 1 1v2c0 .549-.451 1-1 1-.549 0-1-.451-1-1v-2c0-.549.451-1 1-1Zm-5 0c.549 0 1 .451 1 1v2c0 .549-.451 1-1 1-.549 0-1-.451-1-1v-2c0-.549.451-1 1-1Zm3.313-6.185c.136 1.057.403 1.913.878 2.497.442.544 1.134.938 2.344.938 1.573 0 2.292-.337 2.657-.751.384-.435.558-1.15.558-2.361 0-1.14-.243-1.847-.705-2.319-.477-.488-1.319-.862-2.824-1.025-1.487-.161-2.192.138-2.533.529-.269.307-.437.808-.438 1.578v.021c0 .265.021.562.063.893Zm-1.626 0c.042-.331.063-.628.063-.894v-.02c-.001-.77-.169-1.271-.438-1.578-.341-.391-1.046-.69-2.533-.529-1.505.163-2.347.537-2.824 1.025-.462.472-.705 1.179-.705 2.319 0 1.211.175 1.926.558 2.361.365.414 1.084.751 2.657.751 1.21 0 1.902-.394 2.344-.938.475-.584.742-1.44.878-2.497Z";
const CLINE_PATH =
  "m23.365 13.556-1.442-2.895V8.994c0-2.764-2.218-5.002-4.954-5.002h-2.464c.178-.367.276-.779.276-1.213A2.77 2.77 0 0 0 12.018 0a2.77 2.77 0 0 0-2.763 2.779c0 .434.098.846.276 1.213H7.067c-2.736 0-4.954 2.238-4.954 5.002v1.667L.64 13.549c-.149.29-.149.636 0 .927l1.472 2.855v1.667C2.113 21.762 4.33 24 7.067 24h9.902c2.736 0 4.954-2.238 4.954-5.002V17.33l1.44-2.865c.143-.286.143-.622.002-.91m-12.854 2.36a2.27 2.27 0 0 1-2.261 2.273 2.27 2.27 0 0 1-2.261-2.273v-4.042A2.27 2.27 0 0 1 8.249 9.6a2.267 2.267 0 0 1 2.262 2.274zm7.285 0a2.27 2.27 0 0 1-2.26 2.273 2.27 2.27 0 0 1-2.262-2.273v-4.042A2.267 2.267 0 0 1 15.535 9.6a2.267 2.267 0 0 1 2.261 2.274z";
const CURSOR_PATH =
  "M11.503.131 1.891 5.678a.84.84 0 0 0-.42.726v11.188c0 .3.162.575.42.724l9.609 5.55a1 1 0 0 0 .998 0l9.61-5.55a.84.84 0 0 0 .42-.724V6.404a.84.84 0 0 0-.42-.726L12.497.131a1.01 1.01 0 0 0-.996 0M2.657 6.338h18.55c.263 0 .43.287.297.515L12.23 22.918c-.062.107-.229.064-.229-.06V12.335a.59.59 0 0 0-.295-.51l-9.11-5.257c-.109-.063-.064-.23.061-.23";

/** The brand-mark families: everything except "agent" wears its own SVG. */
type BrandMark = Exclude<ProviderIdentity["mark"], "agent">;

/** One row per family with a real logo; `mark: "agent"` (Goose, Antigravity, Oh My Pi, Mistral Vibe, custom ACP agents) falls back. */
const BRAND_MARKS: Record<BrandMark, { d: string; viewBox?: string }> = {
  claude: { d: CLAUDE_PATH },
  codex: { d: CODEX_PATH },
  glm: { d: ZAI_PATH, viewBox: ZAI_VIEWBOX },
  kimi: { d: KIMI_PATH },
  opencode: { d: OPENCODE_PATH },
  copilot: { d: COPILOT_PATH },
  cline: { d: CLINE_PATH },
  cursor: { d: CURSOR_PATH },
};

/** Whether the provider wears a real brand mark (its own SVG), not a fallback glyph or monogram. */
export function useHasBrandMark(provider: string): boolean {
  const base = useProviderFamilies((s) => s.extendsById[provider]) ?? provider;
  const mark = provider.includes("/") ? undefined : markOf(base);
  return mark !== undefined && mark !== "agent";
}

/** The mark a known family without a brand SVG wears (issue 1080): its initial in a small rounded chip, so Goose, Antigravity and any unknown or custom ACP agent are told apart at a glance. */
function MonogramChip({ base, size = 16, className, testId = "provider-glyph" }: GlyphProps & TestIdProps & { base: string }) {
  const initial = providerShortName(base).charAt(0).toUpperCase();
  return (
    <span
      aria-hidden
      data-testid={testId ?? undefined}
      className={cn("grid place-items-center rounded-md bg-muted font-medium leading-none text-ui-xs text-foreground", className)}
      style={{ width: size, height: size }}
    >
      {initial}
    </span>
  );
}

/** Resolves the mark the way ProviderIcon and useHasBrandMark both do: the family's identity mark, else the name-based claude/codex guess. */
function markOf(base: string): ProviderIdentity["mark"] | undefined {
  const lower = base.toLowerCase();
  return providerIdentity(base)?.mark ?? (lower.includes("claude") ? "claude" : lower.includes("codex") ? "codex" : undefined);
}

/**
 * Provider mark (Paseo's useProviderIcon): every family with a brand SVG wears
 * it (Claude, Codex, GLM/Z.AI, Kimi, OpenCode, Copilot, Cline, Cursor — both id
 * vocabularies), the initial monogram for the agent-mark families (Goose,
 * Antigravity, ...), the generic provider icon only for ids the catalog does not
 * know (any providers.custom ACP agent).
 */
export function ProviderIcon({ provider, size = 16, className, testId = "provider-glyph", fallback = "agent" }: IconProps) {
  // The identity table covers both id vocabularies; an ACP agent that merely *names* a family
  // ("claude-code-acp", "codex-acp") still wears that family's mark, as before.
  // An instance (providers.custom `extends`) wears its base provider's mark whatever its own id is.
  const base = useProviderFamilies((s) => s.extendsById[provider]) ?? provider;
  const mark = provider.includes("/") ? undefined : markOf(base);
  const fallbackIcon =
    fallback === "usage" ? (
      <Icons.usage aria-hidden size={size} className={className} data-testid={testId ?? undefined} />
    ) : (
      <Icons.providerGeneric aria-hidden size={size} className={className} data-testid={testId ?? undefined} />
    );
  // The usage gauge stays the mark-less answer for usage surfaces (a family with no brand mark there).
  if (mark !== undefined && mark !== "agent") {
    const brand = BRAND_MARKS[mark];
    return <MarkSvg size={size} className={className} testId={testId} d={brand.d} viewBox={brand.viewBox} />;
  }
  if (mark === "agent" && fallback === "agent") return <MonogramChip base={base} size={size} className={className} testId={testId} />;
  return fallbackIcon;
}

/** Profile icon: Paseo's default profile mark (a star) -- the generic mark ("Edit profiles") and ProfileGlyph's fallback. */
export function ProfileIcon({ size = 16, className, testId = "profile-glyph" }: GlyphProps & TestIdProps) {
  return <Icons.defaultAgent aria-hidden size={size} className={className} data-testid={testId ?? undefined} />;
}

/**
 * One profile's own glyph (issue 1130), the same in the model picker's rows, the profile editor's preview and the
 * command palette: its initials on a square or a round chip chosen from its id (lib/profile-glyph.ts). Colour-free on
 * purpose -- it reads the same in light, dark and high contrast -- and decorative (aria-hidden): the profile's name is
 * always written beside it. A name with no letter or digit falls back to the generic star. The chip is at least `size`
 * square and widens for two wide letters rather than clipping them.
 */
export function ProfileGlyph({
  name,
  id,
  size = 16,
  className,
  testId = "profile-glyph",
}: GlyphProps & TestIdProps & { name: string; id?: string }) {
  const initials = profileInitials(name);
  if (!initials) return <ProfileIcon size={size} className={className} testId={testId} />;
  const shape = profileGlyphShape(id ?? name);
  return (
    <span
      aria-hidden
      data-testid={testId ?? undefined}
      data-initials={initials}
      data-shape={shape}
      className={cn(
        "inline-grid shrink-0 place-items-center bg-muted px-px font-medium leading-none tracking-tighter text-ui-xs text-foreground",
        shape === "circle" ? "rounded-full" : "rounded-md",
        className,
      )}
      style={{ minWidth: size, height: size }}
    >
      {initials}
    </span>
  );
}
