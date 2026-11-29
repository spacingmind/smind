import path from "node:path";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { astryxStylex } from "@astryxdesign/build/vite";
import { hostedSecurityPlugin } from "./scripts/vite-plugin-hosted-security";

export default defineConfig(({ mode }) => {
  // `vite build --mode hosted` builds the hosted web client (ADR-0052): the real UI over the relay, no daemon proxy.
  const hosted = mode === "hosted";
  return {
    plugins: [
      // Astryx source build (ADR-0064). rootDir is the workspace root: the packages are hoisted into web/node_modules,
      // and the plugin resolves and class-prefixes @astryxdesign/* from <rootDir>/node_modules/@astryxdesign.
      ...astryxStylex({ rootDir: path.resolve(__dirname, "../..") }),
      react(),
      tailwindcss(), ...(hosted ? [hostedSecurityPlugin()] : []),
    ],
    base: "./",
    define: { __SMIND_HOSTED__: JSON.stringify(hosted) },
    resolve: {
      alias: {
        "@": path.resolve(__dirname, "./src"),
      },
    },
    build: hosted ? { outDir: "dist-hosted", emptyOutDir: true } : {},
    server: hosted
      ? {}
      : {
          proxy: {
            "/healthz": "http://127.0.0.1:4648",
            "/api": "http://127.0.0.1:4648",
            "/ws": {
              target: "ws://127.0.0.1:4648",
              ws: true,
            },
          },
        },
    preview: { host: "127.0.0.1", port: 4173, strictPort: true },
  };
});
