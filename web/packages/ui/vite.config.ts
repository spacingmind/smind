import { createHash } from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { astryxStylex } from "@astryxdesign/build/vite";
import { hostedSecurityPlugin } from "./scripts/vite-plugin-hosted-security";
import { stylexTransformCache } from "./scripts/stylex-cache.mjs";

const workspaceRoot = path.resolve(__dirname, "../..");

// Versions of every package whose output ends up in a cached StyleX transform result.
function packageVersions(): Record<string, string> {
  const out: Record<string, string> = {};
  const read = (dir: string, name: string) => {
    try {
      out[name] = JSON.parse(fs.readFileSync(path.join(dir, "package.json"), "utf8")).version;
    } catch {
      out[name] = "unknown";
    }
  };
  const astryxDir = path.join(workspaceRoot, "node_modules/@astryxdesign");
  if (fs.existsSync(astryxDir)) {
    for (const name of fs.readdirSync(astryxDir).filter((n) => !n.startsWith(".")).sort()) read(path.join(astryxDir, name), `@astryxdesign/${name}`);
  }
  for (const name of ["stylex", "babel-plugin", "unplugin"]) read(path.join(workspaceRoot, "node_modules/@stylexjs", name), `@stylexjs/${name}`);
  return out;
}

// `vite build --mode hosted` builds the hosted web client (ADR-0052): the real UI over the relay, no daemon proxy.
export default defineConfig(({ mode, command }) => {
  const hosted = mode === "hosted";
  const astryxOptions = { rootDir: workspaceRoot };
  const stylexCache = stylexTransformCache({
    cacheDir: path.join(workspaceRoot, "node_modules/.cache/smind-stylex"),
    rootDir: workspaceRoot,
    keyParts: {
      versions: packageVersions(),
      node: process.versions.node.split(".")[0],
      options: createHash("sha256").update(JSON.stringify({ ...astryxOptions, rootDir: path.relative(workspaceRoot, astryxOptions.rootDir) })).digest("hex"),
      mode,
      command,
    },
  });
  return {
    plugins: [
      // Astryx source build (ADR-0064). rootDir is the workspace root: the packages are hoisted into web/node_modules,
      // and the plugin resolves and class-prefixes @astryxdesign/* from <rootDir>/node_modules/@astryxdesign.
      //
      // The plugin also injects `@layer reset, astryx-base, astryx-theme, product;` as the first style in <head>
      // (plugin "astryx-css-layer-order"). The first declaration of a layer name wins, so that would put Tailwind's
      // preflight (`base`) above `astryx-base` and every Astryx style used without Tailwind utilities on top would
      // lose to it. index.html declares the full order itself, first; drop the plugin's statement.
      //
      // The StyleX transform of node_modules/@astryxdesign/** is cached on disk (scripts/stylex-cache.mjs): the
      // `pre` plugin must come before the StyleX plugin, the `post` plugin after it. SMIND_STYLEX_CACHE=0 disables it.
      stylexCache.pre,
      ...astryxStylex(astryxOptions).filter((plugin) => plugin.name !== "astryx-css-layer-order"),
      stylexCache.post,
      react(),
      tailwindcss(), ...(hosted ? [hostedSecurityPlugin()] : []),
      {
        name: "smind-restore-pdf-viewer-html",
        apply: "build" as const,
        writeBundle(options: { dir?: string }) {
          if (!options.dir) return;
          const src = path.resolve(__dirname, "public/pdf-viewer.html");
          const dest = path.join(options.dir, "pdf-viewer.html");
          if (fs.existsSync(src) && fs.existsSync(path.dirname(dest))) fs.copyFileSync(src, dest);
        },
      },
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
