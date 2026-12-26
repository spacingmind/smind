import assert from 'node:assert/strict'
import fs from 'node:fs'
import test from 'node:test'
import redirect from '../redirect.mjs'

test('redirects_path_and_query_301', () => {
  const response = redirect.fetch(new Request('https://docs.spacingmind.com/guide/x?y=1'))
  assert.equal(response.status, 301)
  assert.equal(response.headers.get('Location'), 'https://www.spacingmind.com/docs/guide/x?y=1')
})

test('root_redirects_to_docs_index', () => {
  const response = redirect.fetch(new Request('https://docs.spacingmind.com/'))
  assert.equal(response.status, 301)
  assert.equal(response.headers.get('Location'), 'https://www.spacingmind.com/docs/')
})

test('apex_docs_redirects_to_www_docs_301', () => {
  for (const suffix of ['/docs', '/docs/', '/docs/guide/x?y=1', '/docs/a%2Fb?q=1&q=2']) {
    const response = redirect.fetch(new Request('https://spacingmind.com' + suffix))
    assert.equal(response.status, 301)
    assert.equal(response.headers.get('Location'), 'https://www.spacingmind.com' + suffix)
  }
})

test('redirect keeps encoded paths, repeated query keys and cannot change destination host', () => {
  for (const suffix of ['/a%2Fb?q=a%2Fb&x=1&x=2', '//evil.example/path?next=https://evil.example/', '/?q=1']) {
    const response = redirect.fetch(new Request('https://docs.spacingmind.com' + suffix))
    assert.equal(response.status, 301)
    assert.equal(response.headers.get('Location'), 'https://www.spacingmind.com/docs' + suffix)
  }
})

test('redirect Worker owns the legacy Custom Domain and apex docs route', () => {
  const cfg = JSON.parse(fs.readFileSync(new URL('../wrangler.redirect.jsonc', import.meta.url), 'utf8'))
  assert.equal(cfg.name, 'smind-docs-redirect')
  assert.equal(cfg.main, './redirect.mjs')
  assert.deepEqual(cfg.routes, [
    { pattern: 'docs.spacingmind.com', custom_domain: true },
    { pattern: 'spacingmind.com/docs*', zone_name: 'spacingmind.com' },
  ])
  assert.equal(cfg.workers_dev, false)
  assert.equal(cfg.preview_urls, false)
})
