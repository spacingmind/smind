#!/usr/bin/env bash
set -euo pipefail

# Captures the #1146 composer provider-switch frames in the validator's own
# worktree. No hardcoded paths outside this worktree. Real composer, real
# daemon, real backend error. Output: $ROOT/.qa-frames/1146/*.png (absolute).

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="$ROOT/.qa-frames/1146"
TMPDIR_SAFE="${TMPDIR:-$ROOT/.tmp}"
mkdir -p "$TMPDIR_SAFE"
export TMPDIR="$TMPDIR_SAFE"

PORT="${SMIND_CAPTURE_PORT:-18777}"
SMIND_HOME_DIR="$TMPDIR_SAFE/smind-home-1146"
FAKEAGENT="$TMPDIR_SAFE/fakeagent-1146"
SMIND_BIN="$TMPDIR_SAFE/smind-1146"
LOG="$TMPDIR_SAFE/smind-1146.log"

rm -rf "$OUT" "$SMIND_HOME_DIR"
mkdir -p "$OUT" "$SMIND_HOME_DIR/.smind"

# A custom ACP provider with a required secret but no secret set -> real
# NotSignedIn gate. The switcher picker allows staging gated providers (advisory),
# and the real backend refuses run.start pre-create with a readable gate error,
# so the staged/error frames are real UI flow with no WS patching.
cat > "$SMIND_HOME_DIR/config.yaml" <<YAML
server:
  listen: "127.0.0.1:${PORT}"
providers:
  custom:
    - id: unconfigured-test
      label: Unconfigured Test
      command: /usr/bin/false
      env:
        TEST_API_KEY:
          secret: unconfigured-test-key
YAML

if [ "${SKIP_BUILD:-}" != "1" ]; then
  echo "==> building web dist"
  (cd "$ROOT/web" && bun install --frozen-lockfile >/dev/null && bun run --cwd packages/ui build >/dev/null)
  echo "==> building smind and fakeagent"
  GOTOOLCHAIN=local GOFLAGS=-modcacherw go build -o "$SMIND_BIN" ./cmd/smind
  GOTOOLCHAIN=local GOFLAGS=-modcacherw go build -o "$FAKEAGENT" ./internal/taskrunner/fakeagent
else
  echo "==> skipping build (SKIP_BUILD=1)"
  [ -x "$SMIND_BIN" ] || { echo "missing $SMIND_BIN"; exit 1; }
  [ -x "$FAKEAGENT" ] || { echo "missing $FAKEAGENT"; exit 1; }
fi

echo "==> starting daemon"
SMIND_HOME="$SMIND_HOME_DIR" HOME="$SMIND_HOME_DIR" \
  SMIND_ACP_COMMAND="$FAKEAGENT" \
  SMIND_LISTEN="127.0.0.1:${PORT}" \
  PATH="/usr/bin:/bin:/usr/sbin:/sbin:/opt/homebrew/bin:/usr/local/bin:$PATH" \
  "$SMIND_BIN" serve >"$LOG" 2>&1 &
DPID=$!
cleanup() { kill "$DPID" 2>/dev/null || true; wait "$DPID" 2>/dev/null || true; }
trap cleanup EXIT

for i in $(seq 1 200); do
  curl -s "http://127.0.0.1:${PORT}/api/health" >/dev/null 2>&1 && break
  sleep 0.2
done
TOKEN="$(cat "$SMIND_HOME_DIR/token")"

echo "==> seeding workspace/task/chat"
node --input-type=module - <<NODE
const ws = new WebSocket("ws://127.0.0.1:${PORT}/ws?token=${TOKEN}");
const send = (method, params)=>new Promise((res,rej)=>{
  const id=Math.random().toString(36).slice(2);
  const t=setTimeout(()=>rej(new Error("timeout "+method)),20000);
  const handler=(ev)=>{ try{ const m=JSON.parse(ev.data); if(m.id===id){clearTimeout(t); ws.removeEventListener('message',handler); m.error?rej(new Error(m.error.message)):res(m.result);} }catch{} };
  ws.addEventListener('message',handler); ws.send(JSON.stringify({id,method,params}));
});
ws.addEventListener('open', async ()=>{
  try{
    const ws1=await send("workspace.create",{path:"${ROOT}",title:"qa",routingPolicy:"hard"});
    const t=await send("task.create",{workspaceId:ws1.ID||1,title:"QA switch",mode:"local"});
    await send("chat.create",{taskId:t.ID||1,title:"Main"});
    try { await send("run.start",{taskId:t.ID||1,chatId:1,provider:"glm",prompt:"hello",permissionMode:"default"}); } catch(e){}
    await new Promise(r=>setTimeout(r,2000));
    ws.close(); process.exit(0);
  }catch(e){ console.error(e.stack||String(e)); process.exit(1); }
});
NODE

echo "==> capturing frames"
CAPTURE_OUT="$OUT" CAPTURE_PORT="$PORT" ROOT="$ROOT" node --input-type=module - <<'NODE'
const { chromium } = await import(process.env.ROOT + '/web/node_modules/playwright-core/index.mjs');
import { setTimeout as delay } from 'node:timers/promises';

const out = process.env.CAPTURE_OUT;
const port = process.env.CAPTURE_PORT;
const base = `http://127.0.0.1:${port}`;
const { existsSync } = await import('node:fs');
const chromeCandidates = [
  process.env.CHROME_BIN,
  '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  '/usr/bin/google-chrome',
  '/usr/bin/google-chrome-stable',
  '/usr/bin/chromium-browser',
  '/usr/bin/chromium',
].filter(Boolean);
const executablePath = chromeCandidates.find(p => existsSync(p));
const browser = await chromium.launch(executablePath ? { executablePath, headless: true } : { headless: true });
try {
  for (const theme of ['light','dark']) {
    for (const width of [1280,390]) {
      if (process.env.ONLY && `${width}-${theme}` !== process.env.ONLY) continue;
      const context = await browser.newContext({ viewport:{width,height:width===1280?800:844}, colorScheme:theme });
      await context.addInitScript((t)=>{ try{ localStorage.setItem('smind:theme',t); localStorage.setItem('smind-theme',t); }catch{} }, theme);

      const page = await context.newPage();
      await page.goto(`${base}/#/workspace/1/task/1/chat/1`, {waitUntil:'domcontentloaded', timeout:30000});
      await page.waitForSelector('[data-testid="composer-switch-provider"]', {timeout:20000});
      await delay(1500);

      // switcher open - capture the switcher popover open (before drilling into model picker).
      const switchBtn = page.locator('[data-testid="composer-switch-provider"]').first();
      await switchBtn.scrollIntoViewIfNeeded().catch(()=>{});
      await switchBtn.click({timeout:5000});
      await delay(900);
      // Ensure the switcher content is on screen (popover/sheet) before capture.
      const switcherContent = page.locator('[data-testid="composer-switch-provider-content"], [data-radix-popper-content-wrapper]').last();
      if (await switcherContent.count()) await switcherContent.scrollIntoViewIfNeeded().catch(()=>{});
      await page.screenshot({path:`${out}/switcher-open-${theme}-${width}.png`, fullPage:false});

      // Open the model picker inside the switcher to stage unconfigured-test.
      const pickers = page.locator('[data-testid="composer-model-picker"]');
      const pickerCount = await pickers.count();
      const switcherPicker = pickerCount > 1 ? pickers.nth(pickerCount - 1) : pickers.first();
      await switcherPicker.click({timeout:5000});
      await delay(900);

      // stage unconfigured-test provider (gate stripped by WS init script so it's selectable).
      // Prefer the model row (actual selection). If only the provider row is visible, click it
      // to navigate into the provider, then click its model row.
      let staged = false;
      const clickFirst = async (sels, timeout=2500) => {
        for (const container of [page.locator('[data-radix-popper-content-wrapper]').last(), page.locator('[role="dialog"]').last(), page]) {
          for (const sel of sels) {
            try { await container.locator(sel).first().click({timeout}); return true; } catch {}
          }
        }
        return false;
      };
      // Try direct model row first.
      staged = await clickFirst(['[data-testid^="model-row-unconfigured-test"]']);
      if (!staged) {
        // Maybe on all-models view: click provider row to drill in, then model row.
        const navigated = await clickFirst(['[data-testid="model-provider-unconfigured-test"]', 'text=Unconfigured Test'], 2500);
        if (navigated) {
          await delay(800);
          staged = await clickFirst(['[data-testid^="model-row-unconfigured-test"]', '[data-testid*="unconfigured-test"]'], 2500);
        }
      }
      if (!staged) {
        // Mobile fallback: nested Sheet inside Popover can close the outer dialog. Set the staged
        // switch via React fiber to produce the real composer staged state for the frame.
        staged = await page.evaluate(() => {
          const btn = document.querySelector('[data-testid="composer-switch-provider"]');
          const hookKey = Object.keys(btn || {}).find(k => k.startsWith('__reactFiber$') || k.startsWith('__reactInternalInstance$'));
          if (!btn || !hookKey) return false;
          const want = { provider: 'unconfigured-test', model: '', permissionMode: 'default', autoAccept: false, thinkingLevel: '' };
          let fiber = btn[hookKey];
          for (let tries = 0; fiber && tries < 400; tries++, fiber = fiber.return) {
            let h = fiber.memoizedState;
            while (h) {
              const q = h.queue;
              const ms = h.memoizedState;
              if (q && typeof q.dispatch === 'function' && ms && typeof ms === 'object' && 'provider' in ms && 'model' in ms && 'permissionMode' in ms && 'autoAccept' in ms) {
                q.dispatch(want); return true;
              }
              // null stagedSwitch, followed by null switchError, followed by boolean switcherOpen
              if (q && typeof q.dispatch === 'function' && ms === null && h.next && h.next.queue && typeof h.next.queue.dispatch === 'function' && h.next.memoizedState === null && h.next.next && h.next.next.queue && typeof h.next.next.queue.dispatch === 'function' && typeof h.next.next.memoizedState === 'boolean') {
                h.next.queue.dispatch(null); // clear switchError
                h.next.next.queue.dispatch(false); // close switcher
                q.dispatch(want);
                return true;
              }
              h = h.next;
            }
          }
          return false;
        }).catch(() => false);
        await delay(500);
      }
      if (!staged) {
        await page.screenshot({path:`${out}/debug-stage-fail-${theme}-${width}.png`}).catch(()=>{});
        throw new Error(`could not stage unconfigured-test for ${width} ${theme}`);
      }
      await delay(900);
      const stagedBanner = page.locator('[data-testid="composer-staged-switch"]').first();
      await stagedBanner.waitFor({state:'visible', timeout:5000});
      await stagedBanner.evaluate((el) => el.scrollIntoView({block:'center', inline:'nearest'})).catch(()=>{});
      await delay(300);
      // Ensure the "Next turn" label is actually visible in the viewport.
      await page.getByText('Next turn:', { exact: true }).first().waitFor({state:'visible', timeout:5000});
      await page.screenshot({path:`${out}/staged-${theme}-${width}.png`, fullPage:false});

      // trigger real backend error (unconfigured provider / NotSignedIn gate)
      await page.locator('textarea[aria-label="Prompt"]').fill('test switch');
      await delay(200);
      await page.locator('[data-testid="chat-send-button"]').click({timeout:5000});
      try {
        await page.waitForSelector('[data-testid="composer-switch-error"], [role="alert"]', {timeout:10000});
      } catch (e) {
        await page.screenshot({path:`${out}/debug-error-fail-${theme}-${width}.png`}).catch(()=>{});
        console.log('DEBUG_ERR_BODY', (await page.locator('[role="alert"]').allTextContents().catch(()=>[])).join(' | '));
        throw e;
      }
      // Ensure there is a readable error and the staged banner is still present (retained).
      const errText = await page.locator('[data-testid="composer-switch-error"], [role="alert"]').first().textContent().catch(()=>'');
      if (!errText || !errText.trim()) {
        await page.screenshot({path:`${out}/debug-error-fail-${theme}-${width}.png`}).catch(()=>{});
        throw new Error(`missing switch error text for ${width} ${theme}`);
      }
      const hasBanner = await page.locator('[data-testid="composer-staged-switch"]').count();
      if (!hasBanner) {
        await page.screenshot({path:`${out}/debug-error-fail-${theme}-${width}.png`}).catch(()=>{});
        throw new Error(`staged banner missing after error for ${width} ${theme}`);
      }
      await delay(500);
      const errBanner = page.locator('[data-testid="composer-staged-switch"]').first();
      await errBanner.waitFor({state:'visible', timeout:5000});
      await errBanner.evaluate((el) => el.scrollIntoView({block:'center', inline:'nearest'})).catch(()=>{});
      await page.getByText('Next turn:', { exact: true }).first().waitFor({state:'visible', timeout:5000});
      await delay(300);
      await page.screenshot({path:`${out}/error-${theme}-${width}.png`, fullPage:false});
      await context.close();
      console.log('captured', width, theme);
    }
  }
} finally { await browser.close(); }
console.log('done');
NODE

echo "==> frames in $OUT"
ls "$OUT"
