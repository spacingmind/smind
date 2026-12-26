# docs-site

The VitePress site at <https://www.spacingmind.com/docs/>. It reads `../public-docs/`; theme, SEO metadata, crawler Markdown and hosting config live here. See [docs/docs-site.md](../docs/docs-site.md) for routing and cutover ownership.

```sh
cd docs-site
npm ci
npm run build                     # VitePress build, then nests public files in .vitepress/dist/docs/
npm test                          # Node unit tests, including redirect Worker and URL guards
node scripts/check-dist.mjs        # checks the actual build: content, base path, metadata, files and CSP
npm run dev                       # VitePress dev server at /docs/
```

The post-build script moves the generated output into `dist/docs/` after the VitePress process exits (its sitemap stream must finish first). This matches Cloudflare Static Assets' full request-path lookup. `dist/_headers` is the only asset-root file; it scopes security headers and immutable caching to `/docs/*` and `/docs/assets/*`. The docs build emits no `robots.txt`: the landing Worker owns the hostname's root discovery files.

## Hosting and local verification

`wrangler.docs.jsonc` configures static-assets-only `smind-docs` on the zone route `www.spacingmind.com/docs*`. `auto-trailing-slash` serves the generated `index.html` inside the docs subtree at `/docs/` and redirects `/docs` there (query retained). Clean page URLs such as `/docs/getting-started` map to `.html` files. The nested `404.html` handles missing docs pages.

`wrangler.redirect.jsonc` configures a separate redirect Worker for the legacy Custom Domain (`docs.spacingmind.com`) and apex docs route (`spacingmind.com/docs*`). Its source redirects to `https://www.spacingmind.com/docs`, using 301 responses. Its tests cover the root, nested and encoded paths, repeated query keys and paths beginning with `//`.

Local checks require no Cloudflare mutation:

```sh
npx wrangler@4.156.0 deploy --dry-run --config wrangler.docs.jsonc
npx wrangler@4.156.0 deploy --dry-run --config wrangler.redirect.jsonc
npx wrangler@4.156.0 dev --local --config wrangler.docs.jsonc --ip 127.0.0.1 --port 8789
# Visit http://127.0.0.1:8789/docs/ (not /).
```

Use Wrangler local or a static server rooted at `.vitepress/dist` for the built site. VitePress preview expects its flat output; the post-build nesting is specific to Worker hosting.

## Deployment is the Human's cutover

The repository workflow `.github/workflows/docs-deploy.yml` builds, tests and checks on PRs and pushes. Only a release caller or a manually supplied ref enables deployment, and both repository secrets must be present. That existing gated deploy step deploys the docs route first, then the legacy redirect Worker. A failure of the second operation leaves the first deployed: rerun the same ref to complete the cutover, after checking the logs. The two Workers are not an atomic deployment.

The Human coordinates the separate landing PR and the Cloudflare cutover after the release hold. Changes here are built and tested, not deployed by agents. The API token needs permission to edit zone routes as well as Workers/Custom Domains. No credentials or account settings are changed by this PR.

`_headers` is generated from every executable inline script's hash (`lib/headers.mjs`). Rebuild after any inline-script change; never edit the generated policy by hand.
