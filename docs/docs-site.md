# Public documentation hosting

The public docs site lives at <https://www.spacingmind.com/docs/>. `public-docs/` is its content; `docs-site/` owns the VitePress configuration, theme and Cloudflare Worker configuration. The site's neutral palette, typography and light/dark modes follow the product site. Missing-page recovery returns to the documentation overview; the mobile menu contains scroll gestures.

## URL and build contract

VitePress uses `/docs/` as its base. Canonicals, Open Graph URLs, JSON-LD article/application URLs, sitemap entries, Markdown alternates and `llms` indexes use `https://www.spacingmind.com/docs`. Header/footer product links deliberately use absolute product URLs; root-relative docs links must carry `/docs/`.

The post-build script nests every generated public file in `.vitepress/dist/docs/`, including page HTML, hashed assets, local search chunks, sitemap, raw `.md` files, `llms.txt` and `llms-full.txt`. Only `_headers` is at the asset root. A clean build replaces the previous output. `check-dist.mjs` checks actual HTML links and targets, the URL metadata and sitemap, discovery files and CSP. The docs build emits no root `robots.txt`; the landing site owns root discovery.

## Workers and routing

`smind-docs` serves static assets on the zone route `www.spacingmind.com/docs*` (`docs-site/wrangler.docs.jsonc`). Cloudflare routes take precedence over a Worker's Custom Domain on the same hostname, so the landing Worker continues to own other paths. The route requires a proxied DNS record. Static Assets resolves the full request path: `/docs/` looks up `index.html` inside the generated docs subtree, and `/docs/getting-started` looks up `getting-started.html` in that same directory. Automatic HTML handling redirects `/docs` to `/docs/`, retaining the query. A missing docs page returns the nested 404 page.

The old docs Custom Domain (`docs.spacingmind.com`) and the apex docs route (`spacingmind.com/docs*`) belong to `smind-docs-redirect` (`docs-site/wrangler.redirect.jsonc`). Its tiny Worker returns a permanent 301 to the new origin and prefix, retaining pathname and query. The hostname is kept only in that configuration and its regression tests. This redirect preserves existing links; it does not proxy content.

## Verification and cutover

Run the commands in [docs-site/README.md](../docs-site/README.md). Unit tests cover URL generation, escaping links, deployment gating and redirects; post-build checks inspect the actual output. Wrangler `deploy --dry-run` and `dev --local` check packaging and routing without deploying.

`.github/workflows/docs-deploy.yml` builds and checks on PRs and pushes. Production deploys only for a release caller or an explicit manual ref and requires the Human's Cloudflare secrets. The gated step deploys the docs Worker, then the redirect Worker. These operations are sequential, not atomic: on a partial failure, check the logs and rerun the same ref. The token needs zone-route and Worker/Custom Domain permissions. The Human owns the cutover and coordinates the landing change; agents never deploy or merge.

The separate landing repo must link `/docs` from nav/footer, include the docs sitemap in its root discovery, link both docs `llms` files from root `llms.txt`, and leave `/docs` unclaimed by Next routes. The docs Worker supplies neither the landing's root `robots.txt` nor root sitemap/`llms.txt`.
