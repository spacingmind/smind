import path from "node:path";
import { defineConfig } from "vitest/config";

export default defineConfig({
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "./src"),
    },
  },
  test: {
    // jsdom (not "node") so component tests can render real DOM trees via
    // @testing-library/react -- ws-client.test.ts doesn't need a DOM, but
    // running it under jsdom too is harmless, and Vitest only supports one
    // environment per config short of per-file overrides.
    environment: "jsdom",
    // Two tiers (#1240): "unit" is pure logic and the default; "integration"
    // (*.int.test.ts[x]) may start a process or open a listener. A bare
    // `vitest run` runs both; `--project unit` runs the fast tier.
    projects: [
      {
        extends: true,
        test: {
          name: "unit",
          include: ["src/**/*.test.{ts,tsx}"],
          exclude: ["src/**/*.int.test.{ts,tsx}", "node_modules/**"],
          setupFiles: ["./src/test/setup.ts"],
        },
      },
      {
        extends: true,
        test: {
          name: "integration",
          include: ["src/**/*.int.test.{ts,tsx}"],
          setupFiles: ["./src/test/setup.ts"],
        },
      },
    ],
  },
});
