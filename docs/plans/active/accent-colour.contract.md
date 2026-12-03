---
{
  "v": 1,
  "milestone": "Issue 1156: choose an accent colour in Appearance settings",
  "base": "origin/develop",
  "planRef": "https://github.com/spacingmind/smind/issues/1156",
  "acs": [
    {
      "id": "AC1",
      "text": "User can choose an accent from six curated hue swatches (Neutral default) in Appearance settings; the choice is one for the whole app and separate from light/dark theme.",
      "covers": {
        "tests": [
          "accent_persists_choice",
          "appearance_shows_accent_swatches"
        ],
        "frames": [
          "accent-default",
          "accent-blue"
        ]
      }
    },
    {
      "id": "AC2",
      "text": "The chosen accent applies to interactive elements (buttons, links, focus rings, selection) in both light and dark by overriding primary/ring accent tokens for the resolved scheme.",
      "covers": {
        "tests": [
          "accent_applies_tokens",
          "accent_switches_with_scheme"
        ],
        "frames": [
          "accent-default",
          "accent-blue"
        ]
      }
    },
    {
      "id": "AC3",
      "text": "The choice persists in localStorage and restores before first render; neutral default does not stomp plugin theme tokens.",
      "covers": {
        "tests": [
          "accent_persists_choice",
          "accent_prepaint_sync"
        ],
        "frames": []
      }
    },
    {
      "id": "AC4",
      "text": "Accent primary/primary-foreground has AA contrast and primary/ring are visible against both light and dark theme backgrounds.",
      "covers": {
        "tests": [
          "accent_contrast_light_dark"
        ],
        "frames": []
      }
    }
  ],
  "tests": [
    {
      "name": "accent_persists_choice",
      "run": "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/lib/accent.test.ts -t \"defaults to neutral|round-trips|falls back\"",
      "timeoutSec": 600
    },
    {
      "name": "accent_applies_tokens",
      "run": "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/lib/accent.test.ts -t \"sets the accent tokens\"",
      "timeoutSec": 600
    },
    {
      "name": "accent_switches_with_scheme",
      "run": "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/lib/accent.test.ts -t \"switches token values when the scheme changes\"",
      "timeoutSec": 600
    },
    {
      "name": "accent_contrast_light_dark",
      "run": "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/lib/accent.test.ts -t \"contrast\"",
      "timeoutSec": 600
    },
    {
      "name": "accent_prepaint_sync",
      "run": "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/lib/accent.test.ts -t \"pre-paint accent map\"",
      "timeoutSec": 600
    },
    {
      "name": "appearance_shows_accent_swatches",
      "run": "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/settings/appearance-section.test.tsx -t \"shows six accent swatches\"",
      "timeoutSec": 600
    }
  ],
  "mutations": [
    {
      "id": "M1",
      "file": "web/packages/ui/src/lib/accent.ts",
      "change": "Make applyAccent a no-op (return without setting tokens)",
      "expectFail": [
        "accent_applies_tokens",
        "accent_switches_with_scheme"
      ]
    },
    {
      "id": "M2",
      "file": "web/packages/ui/src/lib/accent.ts",
      "change": "Change DEFAULT_ACCENT_ID to 'blue'",
      "expectFail": [
        "accent_persists_choice"
      ]
    }
  ],
  "frames": [
    {
      "id": "accent-default",
      "surface": "web /",
      "state": "Settings > Appearance open, Neutral (default) accent selected",
      "viewport": [1280, 390],
      "theme": ["light", "dark"]
    },
    {
      "id": "accent-blue",
      "surface": "web /",
      "state": "Settings > Appearance open, Blue accent selected (non-default)",
      "viewport": [1280, 390],
      "theme": ["light", "dark"]
    }
  ]
}
---

# Accent colour (issue #1156)

Validation contract for the accent colour Appearance setting. Neutral is the default; six hue swatches; one app-wide choice separate from light/dark; persisted and pre-painted; contrast covered for both themes.

Frame scenarios for qaframes: `docs/plans/active/accent-colour.scenarios.json` (open settings appearance; select blue for accent-blue). Stills should be kept as readable PNGs.
