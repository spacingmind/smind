// The shape of the app-deploy workflow (ADR-0052: the hosted web client, deployed immutably from a release tag with its
// bundle hash published on the release) and how release-please.yml calls it and docs-deploy. Run by the required `ci` job
// (`node --test scripts/*.test.mjs`); the docs workflow's own details are tested in docs-site/scripts/docs-site.test.mjs.
import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { test } from "node:test";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../../../..");
const wf = (name) => readFileSync(path.join(ROOT, ".github", "workflows", name), "utf8");
const code = (text) => text.replace(/^\s*#.*$/gm, "");

// The text of one job, from its key line to the next job's key line (or the end of the file).
const job = (text, name) => {
  const start = text.indexOf(`\n  ${name}:\n`);
  assert.ok(start >= 0, `${name} job exists`);
  const rest = text.slice(start + 1);
  const next = rest.slice(1).search(/\n {2}[a-z][a-z-]*:\n/);
  return next < 0 ? rest : rest.slice(0, next + 1);
};

test("app_deploy_never_overwrites_a_published_build", () => {
  const c = code(wf("app-deploy.yml"));
  assert.ok(!c.includes("--clobber"), "a published asset is never replaced");
  const lines = c.split("\n");
  const uploads = lines.filter((l) => l.includes("gh release upload"));
  assert.equal(uploads.length, 3, "the three assets, and only those, are uploaded");
  assert.ok(uploads.some((l) => l.includes('"out/smind-web-${TAG}.tar.gz"')), "the tarball is uploaded");
  assert.ok(uploads.some((l) => l.includes('"out/smind-web-${TAG}.tar.gz.sha256"')), "the tarball's sha256 is uploaded");
  assert.ok(uploads.some((l) => l.includes('"out/bundle-sha256.txt"')), "the bundle hash is uploaded");
  // the hash goes up last: anyone reading bundle-sha256.txt off the release finds the bytes it pins already there
  assert.ok(
    lines.indexOf(uploads.find((l) => l.includes("bundle-sha256.txt"))) >
      lines.indexOf(uploads.find((l) => l.includes(".tar.gz.sha256"))),
    "bundle-sha256.txt is uploaded after the tarball and its sha256",
  );
  // a re-run of an already-published tag: the published hash is downloaded, compared, and a different hash is refused
  assert.match(c, /gh release download "\$TAG" -p bundle-sha256\.txt -D published/);
  assert.match(c, /cmp -s published\/bundle-sha256\.txt out\/bundle-sha256\.txt/);
  assert.match(c, /refusing to overwrite a published build/);
});

test("app_deploy_publishes_the_bundle_hash_in_the_release", () => {
  const c = code(wf("app-deploy.yml"));
  assert.ok(c.includes('gh release upload "$TAG" "out/bundle-sha256.txt"'), "bundle-sha256.txt is a release asset");
  // one line in the notes, once: the append happens only behind the grep guard, and the notes travel via files,
  // never through the command line
  const guard = c.indexOf('grep -Fq "Web client bundle sha256:" notes.md');
  const append = c.indexOf("Web client bundle sha256: %s");
  const edit = c.indexOf('gh release edit "$TAG" --notes-file notes.md');
  assert.ok(guard >= 0 && append > guard && edit > append, "the hash line is appended once, behind the grep guard");
  assert.match(c, /gh release view "\$TAG" --json body -q \.body > notes\.md/);
  assert.doesNotMatch(c, /--notes(?!-)/, "release text is never interpolated into a command line");
});

test("app_deploy_hardening", () => {
  const w = wf("app-deploy.yml");
  const c = code(w);

  // the workflow's own token is read-only; publish (below) is the only job that escalates
  assert.match(w.slice(0, w.indexOf("\njobs:")), /permissions:\n\s+contents: read/);
  assert.equal(c.split("\n").filter((l) => l.includes("contents: write")).length, 1, "exactly one job, publish, can write");

  // called or dispatched with a required ref, never on a push, a release event or a pull request, and never with a default
  const on = w.slice(w.indexOf("\non:"), w.indexOf("\npermissions:"));
  assert.match(on, /workflow_call:\n\s+inputs:\n\s+ref:[^]*?required: true/);
  assert.match(on, /workflow_dispatch:\n\s+inputs:\n\s+ref:[^]*?required: true/);
  assert.ok(!on.includes("default:"), "no default ref: a deploy is never implicit");
  for (const trigger of ["push:", "pull_request:", "release:", "schedule:"]) assert.ok(!on.includes(trigger), `no ${trigger} trigger`);
  assert.match(w, /ref: \$\{\{ inputs\.ref \}\}/);

  assert.match(w, /concurrency:\n\s+group: app-deploy\n\s+cancel-in-progress: false/);

  // the tag-only gate runs before anything is checked out: a branch or a commit is refused before it is even fetched
  const tag = c.indexOf("'^v[0-9]+\\.[0-9]+\\.[0-9]+$'");
  assert.ok(tag >= 0, "the release-tag regex is present");
  assert.ok(tag < c.indexOf("actions/checkout@"), "the tag check runs before checkout");
  assert.match(c, /app-deploy deploys release tags only/);

  // per-job permissions: only publish writes; build sees no secret at all, publish holds no Cloudflare secret
  const build = job(c, "build");
  const publish = job(c, "publish");
  const deploy = job(c, "deploy");
  assert.match(build, /permissions:\n\s+contents: read/);
  assert.ok(!build.includes("contents: write"), "the build job cannot write");
  assert.ok(!build.includes("secrets."), "the build job sees no secret");
  assert.match(publish, /permissions:\n\s+contents: write/);
  assert.ok(!publish.includes("secrets.CLOUDFLARE_"), "publishing needs no Cloudflare access");
  assert.match(deploy, /needs: \[build, publish\]/, "nothing is deployed that was not published");
  assert.match(deploy, /permissions:\n\s+contents: read/);
  assert.ok(!deploy.includes("contents: write"), "the deploy job cannot write");
  for (const [name, section] of [["build", build], ["publish", publish], ["deploy", deploy]]) {
    assert.match(section, /timeout-minutes: \d+/, `${name} has a timeout`);
  }

  for (const [, u] of w.matchAll(/uses: (\S+)/g)) assert.match(u, /@[0-9a-f]{40}$/, `${u} is not pinned by SHA`);
  assert.match(w, /bunx wrangler@\d+\.\d+\.\d+ deploy --config wrangler\.app\.jsonc/);

  // the two Cloudflare secrets live in exactly two steps of the deploy job, never at job level, and nowhere else
  const secretLines = c.split("\n").filter((l) => /secrets\.CLOUDFLARE_/.test(l));
  assert.equal(secretLines.length, 4, "two secrets in two steps");
  assert.ok(c.indexOf("secrets.CLOUDFLARE_API_TOKEN") > c.indexOf("\n  deploy:\n"), "the secrets appear only inside the deploy job");
  assert.ok(deploy.indexOf("secrets.CLOUDFLARE_API_TOKEN") > deploy.indexOf("steps:"), "not mapped at job level");
  // the artifact's hash is re-verified before anything is deployed
  assert.ok(deploy.indexOf("bundleHash") < deploy.indexOf("wrangler@"), "the bundle is verified before wrangler runs");
});

test("release_please_deploys_the_app_from_the_new_tag", () => {
  const w = wf("release-please.yml");
  const app = job(w, "deploy-app");
  assert.match(app, /needs: \[release-please, publish\]/);
  assert.match(app, /if: needs\.release-please\.outputs\.release_created == 'true' && needs\.publish\.result == 'success'/);
  // app-deploy's publish job writes to the release, and a called workflow cannot exceed the caller's permissions
  assert.match(app, /permissions:\n\s+contents: write/);
  assert.match(app, /uses: \.\/\.github\/workflows\/app-deploy\.yml/);
  assert.match(app, /ref: \$\{\{ needs\.release-please\.outputs\.tag_name \}\}/);
  assert.match(app, /CLOUDFLARE_API_TOKEN: \$\{\{ secrets\.CLOUDFLARE_API_TOKEN \}\}/);
  assert.match(app, /CLOUDFLARE_ACCOUNT_ID: \$\{\{ secrets\.CLOUDFLARE_ACCOUNT_ID \}\}/);
  assert.doesNotMatch(app, /secrets: inherit/);

  const docs = job(w, "deploy-docs");
  assert.match(docs, /needs: \[release-please, publish\]/);
  assert.match(docs, /if: needs\.release-please\.outputs\.release_created == 'true' && needs\.publish\.result == 'success'/);
  assert.match(docs, /permissions:\n\s+contents: read/);
  assert.match(docs, /uses: \.\/\.github\/workflows\/docs-deploy\.yml/);
  assert.match(docs, /ref: \$\{\{ needs\.release-please\.outputs\.tag_name \}\}/);
  assert.match(docs, /CLOUDFLARE_API_TOKEN: \$\{\{ secrets\.CLOUDFLARE_API_TOKEN \}\}/);
  assert.match(docs, /CLOUDFLARE_ACCOUNT_ID: \$\{\{ secrets\.CLOUDFLARE_ACCOUNT_ID \}\}/);
  assert.doesNotMatch(docs, /secrets: inherit/);

  // leaves: no other job waits for them, so a failed deploy cannot hold back or undo anything of the release
  for (const [, needs] of w.matchAll(/\n {4}needs: (.*)\n/g)) assert.doesNotMatch(needs, /deploy-app|deploy-docs/);
});

test("the Cloudflare secrets reach only the check step and the deploy step of the docs workflow", () => {
  const w = code(wf("docs-deploy.yml"));
  const lines = w.split("\n").filter((l) => /secrets\.CLOUDFLARE_/.test(l));
  assert.equal(lines.length, 4, "docs-deploy.yml: two secrets in two steps");
  // not in a job-level env: every use sits under a step's own env, after the first step starts
  assert.ok(w.indexOf("secrets.CLOUDFLARE_API_TOKEN") > w.indexOf("steps:"), "docs-deploy.yml: not mapped at job level");
});

test("the demo workflows are gone: app-deploy and hosted-build replace them (ADR-0052)", () => {
  for (const name of ["demo-deploy.yml", "demo-build.yml"]) {
    assert.ok(!existsSync(path.join(ROOT, ".github", "workflows", name)), `${name} must not exist`);
  }
});
