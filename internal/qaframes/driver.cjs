// Embedded driver: reads one JSON job on stdin, drives ONE browser through every shot sequentially,
// writes one JSON event per line on stdout. Never installs anything. Closes the browser on exit/SIGTERM/SIGINT.
'use strict';
const fs = require('fs');
const path = require('path');
let input = '';
process.stdin.setEncoding('utf8');
process.stdin.on('data', (d) => (input += d));
process.stdin.on('end', () => run(JSON.parse(input)).then(() => process.exit(0), (e) => { emit({ event: 'fatal', error: String(e && e.stack || e) }); process.exit(1); }));
const emit = (o) => process.stdout.write(JSON.stringify(o) + '\n');
let browser = null;
const bye = async () => { try { if (browser) await browser.close(); } catch (_) {} process.exit(143); };
process.on('SIGTERM', bye);
process.on('SIGINT', bye);

async function run(job) {
  const pw = require(path.join(job.playwrightDir, job.playwrightPkg));
  browser = await pw.chromium.launch({ executablePath: job.chrome });
  const proc = browser.process && browser.process();
  emit({ event: 'browser', pid: proc ? proc.pid : 0 });
  for (const shot of job.shots) {
    const res = { event: 'shot', key: shot.key, files: [], steps: [], error: '' };
    const ctx = await browser.newContext({ viewport: { width: shot.viewport[0], height: shot.viewport[1] }, colorScheme: shot.theme });
    const page = await ctx.newPage();
    seq = 0;
    shot._currentRoute = shot.route || '';
    fs.mkdirSync(shot.dir, { recursive: true });
    try {
      for (const st of shot.steps) await step(page, st, shot, res, job);
    } catch (e) {
      res.error = String(e && e.message || e);
    }
    emit(res);
    await ctx.close();
  }
  await browser.close();
  browser = null;
  emit({ event: 'done' });
}

let seq = 0;
async function snap(page, shot, res, name, t0) {
  const file = path.join(shot.dir, `${String(seq++).padStart(3, '0')}-${name}.png`);
  try {
    await page.screenshot({ path: file });
  } catch (_) {
    return; // mid-navigation frames can fail; the sheet shows the gap
  }
  res.files.push({ file, name, tMs: t0 === undefined ? 0 : Date.now() - t0 });
}

async function checkUnexpectedEmptyState(page, shot, st) {
  if (st.allowEmptyState) return;
  const notFound = page.locator('[data-testid="task-not-found"]');
  if (await notFound.count() > 0 && await notFound.first().isVisible()) {
    const txt = (await notFound.first().innerText()).split('\n')[0].trim() || 'task not found';
    throw new Error('unexpected empty state: ' + txt);
  }
  const route = String(shot._currentRoute || '').trim();
  const isHomeRoute = route === '' || route === '/' || route === '#/' || route === '#';
  if (!isHomeRoute) {
    const home = page.locator('[data-testid="app-empty-state"]');
    if (await home.count() > 0 && await home.first().isVisible()) {
      throw new Error('unexpected empty state: landed on home screen for route ' + route);
    }
  }
}

async function step(page, st, shot, res, job) {
  res.steps.push(describe(st));
  switch (st.do) {
    case 'goto': {
      const r = st.route || shot.route || '';
      shot._currentRoute = r;
      await page.goto(job.base + '/' + r);
      break;
    }
    case 'reload': await page.reload(); break;
    case 'wait': await page.waitForTimeout(st.ms || 500); break;
    case 'waitFor': await page.waitForSelector(st.sel, { timeout: st.timeoutMs || 10000 }); break;
    case 'click': await page.click(st.sel); break;
    case 'clickText': await page.getByText(st.text, { exact: !!st.exact }).first().click(); break;
    case 'fill': await page.fill(st.sel || 'textarea', st.text); break;
    case 'type': await page.keyboard.type(st.text); break;
    case 'press': await page.keyboard.press(st.key); break;
    case 'expectText': {
      const body = await page.locator('body').innerText();
      if (!body.includes(st.text)) throw new Error('expected text not on page: ' + st.text);
      break;
    }
    case 'expectNotText': {
      const body = await page.locator('body').innerText();
      const needle = String(st.text || '');
      const matched = st.exact ? body.includes(needle) : body.toLowerCase().includes(needle.toLowerCase());
      if (needle && matched) throw new Error('unexpected text on page: ' + st.text);
      break;
    }
    case 'shot': {
      await snap(page, shot, res, st.name || 'shot');
      await checkUnexpectedEmptyState(page, shot, st);
      break;
    }
    case 'eval': await page.evaluate(st.script || ''); break;
    case 'burst': {
      // timed screenshots at a fixed step while an action runs: the transition frames
      const n = Math.min(st.frames || 12, 12), gap = st.gapMs || 80, t0 = Date.now();
      const action = st.then ? step(page, st.then, shot, res, job).catch(() => {}) : Promise.resolve();
      for (let i = 0; i < n; i++) {
        await snap(page, shot, res, `${st.name || 'burst'}-t${String(i).padStart(2, '0')}`, t0);
        await page.waitForTimeout(gap);
      }
      await action;
      break;
    }
    case 'send': {
      // the Go side already refused unless sends are allowed and the model is pinned; check again here
      if (!job.allowSend || job.model !== 'claude-haiku-5-5') throw new Error('send refused: not allowed or model not haiku');
      await page.fill(st.sel || 'textarea', st.text);
      await page.click(st.sendSel || '[aria-label="Send now"], [aria-label="Send"]');
      break;
    }
    case 'mockRpc': {
      const mocks = st.mocks || {};
      const pick = (mock, req) => {
        if (mock && typeof mock === 'object' && Array.isArray(mock.__cases)) {
          for (const c of mock.__cases) {
            const when = c.when || {};
            const ok = Object.keys(when).every(k => JSON.stringify((req.params || {})[k]) === JSON.stringify(when[k]));
            if (ok) return c.result;
          }
          return mock.__default !== undefined ? mock.__default : null;
        }
        return mock;
      };
      await page.routeWebSocket(/\/ws(\?|$)/, ws => {
        ws.onMessage(msg => {
          let req; try { req = JSON.parse(String(msg)); } catch { return; }
          const id = req.id, method = req.method;
          if (Object.prototype.hasOwnProperty.call(mocks, method)) {
            ws.send(JSON.stringify({ id, result: pick(mocks[method], req) }));
          } else {
            const fallback = (method || '').endsWith('.list') ? [] : (method || '').endsWith('.get') ? null : null;
            ws.send(JSON.stringify({ id, result: fallback }));
          }
        });
      });
      break;
    }
    case 'emulateMedia': {
      const media = { colorScheme: shot.theme };
      if (st.reducedMotion !== undefined && st.reducedMotion !== null) media.reducedMotion = st.reducedMotion ? 'reduce' : 'no-preference';
      await page.emulateMedia(media);
      break;
    }
    default: throw new Error('unknown step: ' + st.do);
  }
}
function describe(st) { return st.do + (st.sel ? ' ' + st.sel : st.text ? ' ' + JSON.stringify(st.text).slice(0, 40) : st.route ? ' ' + st.route : st.script ? ' eval' : ''); }
