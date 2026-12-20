// ESLint for @smind/ui (issue #1417), run by `bun run lint` here and `task lint:web` at the root.
// Only two rules for now: the React hooks rules, which catch real bugs (a hook called conditionally, an effect
// that reads a value it does not list). Findings that existed when this landed are in eslint-suppressions.json
// (ESLint's bulk suppressions): a new one fails, and a suppression whose finding is gone fails too until
// `bun run lint:prune` removes it, so the file only shrinks.
// no-floating-promises needs type information; it waits until the baseline can be made where the workspace's
// dependencies are installed (see issue #1417).
import tseslint from "typescript-eslint";
import reactHooks from "eslint-plugin-react-hooks";

export default [
  { ignores: ["dist/**", "public/**", "scripts/**", "*.config.ts", "*.config.mjs"] },
  {
    files: ["src/**/*.{ts,tsx}"],
    languageOptions: {
      parser: tseslint.parser,
      parserOptions: { ecmaFeatures: { jsx: true } },
    },
    plugins: { "react-hooks": reactHooks },
    linterOptions: { reportUnusedDisableDirectives: "off" },
    rules: {
      "react-hooks/rules-of-hooks": "error",
      "react-hooks/exhaustive-deps": "error",
    },
  },
];
