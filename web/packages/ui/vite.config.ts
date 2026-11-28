import path from "node:path";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { astryxStylex } from "@astryxdesign/build/vite";
import { demoSecurityPlugin } from "./scripts/vite-plugin-demo-security";
import { hostedSecurityPlugin } from "./scripts/vite-plugin-hosted-security";

// `vite build --mode demo` (ADR-0051) builds the real UI against the scripted in-browser daemon in
// src/demo/. __SMIND_DEMO__ is a build-time constant: every other mode (the daemon-embedded and the
// desktop build) drops src/demo/**, and the demo build drops the daemon connect code.
export default defineConfig(({ mode }) => {
  const demo = mode === "demo";
  // `vite build --mode hosted` builds the hosted web client (ADR-0052): the real UI over the relay, no daemon proxy.
  const hosted = mode === "hosted";
  return {
    plugins: [
      // Astryx source build (ADR-0064). rootDir is the workspace root: the packages are hoisted into web/node_modules,
      // and the plugin resolves and class-prefixes @astryxdesign/* from <rootDir>/node_modules/@astryxdesign.
      ...astryxStylex({ rootDir: path.resolve(__dirname, "../..") }),
      react(),
      tailwindcss(), ...(demo ? [demoSecurityPlugin()] : []), ...(hosted ? [hostedSecurityPlugin()] : []),
    ],
    base: "./",
    define: { __SMIND_DEMO__: JSON.stringify(demo), __SMIND_HOSTED__: JSON.stringify(hosted) },
    resolve: {
      alias: {
        "@": path.resolve(__dirname, "./src"),
      },
    },
    build: demo
      ? { outDir: "dist-demo", emptyOutDir: true }
      : hosted
        ? { outDir: "dist-hosted", emptyOutDir: true }
        : {},
    server: demo || hosted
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
