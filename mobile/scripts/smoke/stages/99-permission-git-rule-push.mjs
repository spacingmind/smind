// Mobile permission card for a git push approval rule (issue #1051), driven on a real run via the fake agent's
// `permission-git-push` scenario. Frames (<name>-<light|dark>.png): permission-git-rule-push (rule line visible,
// bordered parsed command, remote/branch, no always-allow control, zero horizontal overflow at 390 px).

import * as lib from '../lib.mjs';

const title = 'Git push approval task';

const bodyText = (page) => page.evaluate(() => document.body.innerText).catch(() => '');
const overflows = (page) => page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth);

const PORT = Number(process.env.SMOKE_PORT ?? 8931);

export default {
  name: 'permission-git-rule-push',
  harness: { args: ['-window-max', '1', '-allowed-origin', `http://127.0.0.1:${PORT}`], fakeAgent: true },
  full: true,
  run: async ({ browser, url, harness }) => {
    const context = await browser.newContext({ ...lib.contextViewport(), colorScheme: 'light', ignoreHTTPSErrors: true });
    const page = await context.newPage();
    lib.trackErrors(page, 'permission-git-rule-push');
    await page.goto(url, { waitUntil: 'load' });
    await page.getByText('smind pairing', { exact: true }).waitFor({ timeout: 20_000 });

    const seeded = await harness.cmd(`seed-live permission-git-push ${title}`);
    if (!seeded.ok) {
      lib.fail(`seeding failed: ${JSON.stringify(seeded)}`);
      await context.close();
      return;
    }

    await page.fill('textarea, input[type="text"]', harness.pairingUrl);
    await page.getByRole('button', { name: 'Connect', exact: true }).click();
    await page.getByText(title, { exact: true }).waitFor({ timeout: 30_000 });
    await page.getByText(title, { exact: true }).click();

    try {
      await page.getByText(/always needs your approval/i).waitFor({ timeout: 30_000 });
    } catch {
      lib.fail(`git rule line never appeared; page says: ${JSON.stringify((await bodyText(page)).slice(0, 600))}`);
      await context.close();
      return;
    }

    const text = await bodyText(page);
    if (!text.includes('git push origin main')) {
      lib.fail(`parsed git command missing from card; page says: ${JSON.stringify(text.slice(0, 600))}`);
    }
    if (!text.includes('Remote origin')) {
      lib.fail(`remote missing from card; page says: ${JSON.stringify(text.slice(0, 600))}`);
    }
    if (/always allow/i.test(text)) {
      lib.fail(`always-allow control must not appear on a git rule card; page says: ${JSON.stringify(text.slice(0, 600))}`);
    }
    if (await overflows(page)) {
      lib.fail('permission-git-rule-push: horizontal overflow at 390 px');
    }

    await lib.shootBothSchemes(page, 'permission-git-rule-push');
    await context.close();
  },
};