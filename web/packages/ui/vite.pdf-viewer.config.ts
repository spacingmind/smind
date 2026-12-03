import fs from "node:fs";
import path from "node:path";
import { defineConfig, type Plugin } from "vite";

/**
 * The sandboxed PDF viewer (ADR-0049 section 3.3), built as a separate classic IIFE script next to the app: `pdf-viewer.html`
 * (public/) loads `pdf-viewer.js` with a plain <script src>, which an opaque-origin iframe may do without CORS. The app build runs
 * first and owns the output directory; this build adds one file to it (the `build` scripts pass --outDir).
 *
 * The main Astryx/stylex build post-process injects a shared stylesheet link into every HTML file in outDir
 * (linkStylesheetsForEveryPage). That breaks the sandboxed opaque-origin viewer (CORS) and violates its strict CSP.
 * Restore the standalone public/pdf-viewer.html after this build writes its bundle so the viewer stays self-contained.
 */
function restoreStandalonePdfViewerHtml(): Plugin {
  const src = path.resolve(__dirname, "public/pdf-viewer.html");
  return {
    name: "smind-restore-pdf-viewer-html",
    apply: "build",
    writeBundle(options) {
      const outDir = options.dir;
      if (!outDir) return;
      fs.copyFileSync(src, path.join(outDir, "pdf-viewer.html"));
    },
  };
}

export default defineConfig({
  publicDir: false,
  resolve: { alias: { "@": path.resolve(__dirname, "./src") } },
  plugins: [restoreStandalonePdfViewerHtml()],
  build: {
    emptyOutDir: false,
    target: "es2022",
    minify: true,
    lib: {
      entry: path.resolve(__dirname, "src/components/pdf-preview/viewer/main.ts"),
      formats: ["iife"],
      name: "SmindPdfViewer",
      fileName: () => "pdf-viewer.js",
    },
    rollupOptions: { output: { inlineDynamicImports: true } },
  },
});
