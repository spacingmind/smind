import { rmSync, writeFileSync } from "node:fs";
import path from "node:path";
import type { Plugin } from "vite";

import { bundleHash } from "./hosted-bundle-hash.mjs";
import { cspMetaTag, headersFile, inlineScriptHashes } from "./hosted-csp.mjs";

/**
 * Hosted build only: mirrors vite-plugin-demo-security.ts — injects the CSP <meta> (the sha256 of the inline theme
 * bootstrap is computed from the final index.html, so editing the script cannot ship without a matching hash) and
 * writes the `_headers` file with the full policy including frame-ancestors — then writes `bundle-sha256.txt`, the
 * hash of everything else in the output, so check-hosted-build can verify the deployed bytes.
 */
export function hostedSecurityPlugin(): Plugin {
  let hashes: string[] = [];
  let outDir = "";
  return {
    name: "smind-hosted-security",
    apply: "build",
    configResolved(config) {
      outDir = path.resolve(config.root, config.build.outDir);
    },
    transformIndexHtml: {
      order: "post",
      handler(html) {
        hashes = inlineScriptHashes(html);
        return html.replace("<head>", `<head>\n    ${cspMetaTag(hashes)}`);
      },
    },
    writeBundle() {
      writeFileSync(path.join(outDir, "_headers"), headersFile(hashes));
      // public/pdf-viewer.html is the PDF preview's page; the hosted client has no file preview, so it must not ship.
      rmSync(path.join(outDir, "pdf-viewer.html"), { force: true });
    },
    // closeBundle, not writeBundle: Vite copies public/ into the output after writeBundle, and the hash must cover the
    // bundle exactly as it ships (minus the hash file and _headers themselves).
    closeBundle: {
      order: "post",
      handler() {
        writeFileSync(path.join(outDir, "bundle-sha256.txt"), `${bundleHash(outDir)}\n`);
      },
    },
  };
}
