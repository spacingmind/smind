/**
 * Class strings shared by the task composer and the home landing composer, so the two
 * surfaces stay visually identical. Send buttons are rounded squares (radius 8): 44px touch targets below md
 * (Item 21), 32px from md up.
 */
export const COMPOSER_CARD_CLASS =
  "relative flex flex-col rounded-2xl border border-input-border bg-input transition-colors hover:border-input-border-hover focus-within:border-input-border-focused focus-within:bg-input-focused";

// `[&_svg]:overflow-visible`: the button can land on a half pixel (a centred column of odd width); an
// SVG's default overflow:hidden then clips the icon's anti-aliased stroke edge on 1x displays.
//
// `p-0`: the default Button size carries px-2.5, which leaves a 12px content box in the 32px button for a
// 16px icon, so the icon sat 3px right of centre and its right edge hit the clip. Icon-only means no padding.
export const COMPOSER_ACTION_BUTTON_CLASS = "size-11 rounded-lg p-0 md:size-8 [&_svg]:overflow-visible";

// Gap between the toolbar's controls (Attach, model picker). Unconditional: it used to be `pointer-fine:gap-1`, which
// leaves the controls touching wherever the webview's `(pointer: fine)` query does not match (#1355). A 4px gap clears
// the 3px focus ring of either control. Below sm the controls keep the old zero gap: at a 390px phone width a 4px gap
// wraps the row, growing the composer and squeezing the timeline.
export const COMPOSER_TOOLBAR_GAP_CLASS = "gap-0 sm:gap-1";

// With the zero gap below sm the 3px focus ring of one control would paint over its neighbour, so the controls draw
// it inside their own box there; from sm the 4px gap clears an outside ring (#1355).
export const COMPOSER_TOOLBAR_CONTROL_FOCUS_CLASS = "max-sm:focus-visible:ring-inset";
