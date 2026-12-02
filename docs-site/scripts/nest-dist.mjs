// Run only after VitePress exits: 1.6.4 doesn't await the sitemap write stream
// before buildEnd. Static Assets needs the entire public build under /docs/.
import fs from 'node:fs'

const root = new URL('../.vitepress/dist/', import.meta.url)
const nested = new URL('docs/', root)
fs.mkdirSync(nested)
for (const entry of fs.readdirSync(root)) {
  if (entry !== 'docs' && entry !== '_headers') fs.renameSync(new URL(entry, root), new URL(entry, nested))
}
