// Permission and question cards on a real run (the fake agent's permission-command and
// question-single / question-multi / question-text scenarios). Frames (<name>-<light|dark>.png):
// permission-pending, permission-reason-open, permission-reason-collapsed, permission-resolved,
// question-single, question-multi, question-text, question-error (typed answer kept, error above
// the buttons), permission-error (plain sentence plus the technical detail).
// A failed answer is the relay held down (relay-stop) before the tap, then brought back.

import * as lib from '../lib.mjs';

const title = 'Permission cards task';
const REASON = 'Run the unit tests only and leave the config alone.';
const ANSWER = 'Ship the mobile frames only.';
const RECONNECTING = 'Reconnecting to the daemon…';

const bodyText = (page) => page.evaluate(() => document.body.innerText).catch(() => '');
const overflows = (page) => page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth);

async function seed(harness, scenario, taskTitle) {
  const seeded = await harness.cmd(`seed-live ${scenario} ${taskTitle}`);
  if (!seeded.ok) {
    lib.fail(`seeding ${scenario} failed: ${JSON.stringify(seeded)}`);
    return false;
  }
  return true;
}

async function openTask(page, taskTitle) {
  const row = page.getByText(taskTitle, { exact: true }).first();
  try {
    await row.waitFor({ timeout: 30_000 });
  } catch {
    lib.fail(`"${taskTitle}" did not appear; the page says: ${JSON.stringify((await bodyText(page)).slice(0, 400))}`);
    return false;
  }
  await row.scrollIntoViewIfNeeded().catch(() => {});
  await row.click();
  return true;
}

async function backToList(page, marker) {
  const back = page.getByRole('link', { name: /(, back|^Go back)$/ });
  try {
    await back.waitFor({ timeout: 15_000 });
  } catch {
    lib.fail(`no back link before returning to the list; the page says: ${JSON.stringify((await bodyText(page)).slice(0, 300))}`);
    return false;
  }
  await back.click();
  try {
    await page.getByText(marker, { exact: true }).first().waitFor({ timeout: 20_000 });
  } catch {
    lib.fail(`did not return to the task list (looking for "${marker}")`);
    return false;
  }
  return true;
}

/** Holds the relay down, then waits until the task screen says it is reconnecting, so the next tap cannot reach the daemon. */
async function holdRelay(page, harness) {
  const stopped = await harness.cmd('relay-stop');
  if (!stopped.ok) {
    lib.fail(`relay-stop failed: ${JSON.stringify(stopped)}`);
    return false;
  }
  // FadeIn can leave the banner at opacity 0, so a visibility wait misses text that is already in the page.
  try {
    await page.waitForFunction((text) => document.body.innerText.includes(text), RECONNECTING, { timeout: 20_000 });
  } catch {
    lib.fail(`the reconnecting banner did not appear after relay-stop; the page says: ${JSON.stringify((await bodyText(page)).slice(0, 400))}`);
    return false;
  }
  return true;
}

async function releaseRelay(page, harness) {
  const started = await harness.cmd('relay-restart');
  if (!started.ok) {
    lib.fail(`relay-restart failed: ${JSON.stringify(started)}`);
    return false;
  }
  try {
    await page.waitForFunction((text) => !document.body.innerText.includes(text), RECONNECTING, { timeout: 60_000 });
  } catch {
    lib.fail(`the relay did not come back; the page says: ${JSON.stringify((await bodyText(page)).slice(0, 400))}`);
    return false;
  }
  return true;
}

/** The error sentence's top is above the named button. */
async function assertAbove(page, errorText, buttonName) {
  const errorBox = await page.getByText(errorText, { exact: true }).first().boundingBox();
  const buttonBox = await page.getByRole('button', { name: buttonName, exact: true }).first().boundingBox();
  if (!errorBox || !buttonBox) {
    lib.fail(`could not measure "${errorText}" against ${buttonName}`);
    return;
  }
  if (errorBox.y >= buttonBox.y) lib.fail(`"${errorText}" is not above ${buttonName}`);
}

async function permissionCards(page) {
  if (!(await openTask(page, title))) return false;
  const toggle = page.getByRole('button', { name: 'Deny with reason', exact: true });
  try {
    await toggle.waitFor({ timeout: 30_000 });
  } catch {
    lib.fail(`the permission card never showed "Deny with reason"; the page says: ${JSON.stringify((await bodyText(page)).slice(0, 600))}`);
    return false;
  }
  const reasonField = page.getByLabel('Reason for denying (optional)');
  if (await reasonField.count()) lib.fail('the reason field is on screen before "Deny with reason" was pressed');
  if (await overflows(page)) lib.fail('pending card: horizontal overflow');
  await lib.shootBothSchemes(page, 'permission-pending');

  await toggle.click();
  await reasonField.first().waitFor({ timeout: 10_000 });
  await reasonField.first().fill(REASON);
  if (await overflows(page)) lib.fail('reason open: horizontal overflow');
  await lib.shootBothSchemes(page, 'permission-reason-open');

  await page.getByRole('button', { name: 'Hide reason', exact: true }).click();
  await page.waitForTimeout(300);
  if (await reasonField.count()) lib.fail('the reason field is still on screen after "Hide reason"');
  await lib.shootBothSchemes(page, 'permission-reason-collapsed');

  await page.getByRole('button', { name: 'Deny with reason', exact: true }).click();
  await reasonField.first().waitFor({ timeout: 10_000 });
  const kept = await reasonField.first().inputValue().catch(() => '');
  if (kept !== REASON) lib.fail(`the reason text did not survive a collapse and re-open: ${JSON.stringify(kept)}`);

  const deny = page.getByRole('button', { name: /^Deny$/ }).first();
  await deny.click();
  try {
    await page.getByText('You denied this', { exact: true }).waitFor({ timeout: 15_000 });
  } catch {
    lib.fail(`after Deny the card did not read "You denied this"; the page says: ${JSON.stringify((await bodyText(page)).slice(0, 600))}`);
    return false;
  }
  const text = await bodyText(page);
  if (/chose|chosen|deny-1|\?$/m.test(text.split('You denied this')[0].slice(-80))) lib.fail('the resolved row carries a raw option id');
  await lib.shootBothSchemes(page, 'permission-resolved');
  return true;
}

async function questionSingle(page) {
  if (!(await openTask(page, 'Question single'))) return false;
  try {
    await page.getByRole('radio', { name: 'Staging', exact: true }).waitFor({ timeout: 30_000 });
  } catch {
    lib.fail(`the single question never showed Staging; the page says: ${JSON.stringify((await bodyText(page)).slice(0, 600))}`);
    return false;
  }
  // The ask and the field title share one text node ("Choose a deploy target\nEnvironment").
  if (!(await page.getByText(/Choose a deploy target/).first().isVisible().catch(() => false))) lib.fail('single question: the ask is missing');
  if (!(await page.getByRole('radio', { name: 'Production', exact: true }).isVisible().catch(() => false))) lib.fail('single question: Production is not a radio');
  if (await page.getByRole('checkbox').count()) lib.fail('single question renders checkboxes');
  if ((await page.getByRole('radio').count()) !== 2) lib.fail(`single question: expected 2 radios, got ${await page.getByRole('radio').count()}`);
  if (await overflows(page)) lib.fail('question-single: horizontal overflow');
  await lib.shootBothSchemes(page, 'question-single');
  return true;
}

async function questionMulti(page) {
  if (!(await openTask(page, 'Question multi'))) return false;
  try {
    await page.getByRole('checkbox', { name: 'unit', exact: true }).waitFor({ timeout: 30_000 });
  } catch {
    lib.fail(`the multi question never showed unit; the page says: ${JSON.stringify((await bodyText(page)).slice(0, 600))}`);
    return false;
  }
  if (!(await page.getByText(/Select checks to run/).first().isVisible().catch(() => false))) lib.fail('multi question: the ask is missing');
  for (const name of ['lint', 'e2e']) {
    if (!(await page.getByRole('checkbox', { name, exact: true }).isVisible().catch(() => false))) lib.fail(`multi question: "${name}" is not a checkbox`);
  }
  if (await page.getByRole('radio').count()) lib.fail('multi question renders radios');
  if ((await page.getByRole('checkbox').count()) !== 3) lib.fail(`multi question: expected 3 checkboxes, got ${await page.getByRole('checkbox').count()}`);
  if (await overflows(page)) lib.fail('question-multi: horizontal overflow');
  await lib.shootBothSchemes(page, 'question-multi');
  return true;
}

async function questionText(page) {
  if (!(await openTask(page, 'Question text'))) return false;
  const field = page.getByRole('textbox', { name: /Answer: Add a release note/ });
  try {
    await field.waitFor({ timeout: 30_000 });
  } catch {
    lib.fail(`the text question never showed its answer field; the page says: ${JSON.stringify((await bodyText(page)).slice(0, 600))}`);
    return false;
  }
  if (!(await page.getByText(/Add a release note/).first().isVisible().catch(() => false))) lib.fail('text question: the ask is missing');
  if (await page.getByRole('radio').count()) lib.fail('text question renders radios');
  if (await page.getByRole('checkbox').count()) lib.fail('text question renders checkboxes');
  if (await overflows(page)) lib.fail('question-text: horizontal overflow');
  await lib.shootBothSchemes(page, 'question-text');
  return true;
}

async function permissionError(page, harness) {
  if (!(await openTask(page, 'Permission error'))) return false;
  const deny = page.getByRole('button', { name: /^Deny$/ }).first();
  try {
    await deny.waitFor({ timeout: 30_000 });
  } catch {
    lib.fail(`the permission-error card never showed Deny; the page says: ${JSON.stringify((await bodyText(page)).slice(0, 600))}`);
    return false;
  }
  if (!(await holdRelay(page, harness))) return false;
  await deny.click();
  const headline = 'Could not send your answer. Try again.';
  try {
    await page.getByText(headline, { exact: true }).waitFor({ timeout: 15_000 });
  } catch {
    lib.fail(`a failed Deny did not show the plain sentence; the page says: ${JSON.stringify((await bodyText(page)).slice(0, 600))}`);
    return false;
  }
  const detail = await page.getByText(headline, { exact: true }).evaluate((el) => {
    let node = el.parentElement;
    for (let i = 0; i < 5 && node; i += 1, node = node.parentElement) {
      const texts = [];
      const walker = document.createTreeWalker(node, NodeFilter.SHOW_TEXT);
      let current;
      while ((current = walker.nextNode())) {
        const value = current.textContent.trim();
        if (value) texts.push(value);
      }
      const at = texts.indexOf('Could not send your answer. Try again.');
      if (at >= 0 && texts[at + 1]) return texts[at + 1];
    }
    return '';
  });
  if (!detail || detail === headline) lib.fail(`the failed permission answer has no technical detail: ${JSON.stringify(detail)}`);
  if (!(await page.getByRole('button', { name: /^Deny$/ }).first().isVisible().catch(() => false))) lib.fail('Deny did not come back after the failed send');
  await assertAbove(page, headline, 'Deny');
  if (await overflows(page)) lib.fail('permission-error: horizontal overflow');
  await page.getByText(headline, { exact: true }).evaluate((el) => el.scrollIntoView({ block: 'center', inline: 'nearest' })).catch(() => {});
  await lib.shootBothSchemes(page, 'permission-error');
  return true;
}

async function questionError(page, harness) {
  if (!(await openTask(page, 'Question error'))) return false;
  const field = page.getByRole('textbox', { name: /Answer: Add a release note/ });
  try {
    await field.waitFor({ timeout: 30_000 });
  } catch {
    lib.fail(`the question-error card never showed its answer field; the page says: ${JSON.stringify((await bodyText(page)).slice(0, 600))}`);
    return false;
  }
  await field.fill(ANSWER);
  if (!(await holdRelay(page, harness))) return false;
  await page.getByRole('button', { name: 'Submit', exact: true }).click();
  const headline = "Couldn't send the answer.";
  try {
    await page.getByText(headline, { exact: true }).waitFor({ timeout: 15_000 });
  } catch {
    lib.fail(`a failed Submit did not show the error; the page says: ${JSON.stringify((await bodyText(page)).slice(0, 600))}`);
    return false;
  }
  const kept = await field.inputValue().catch(() => '');
  if (kept !== ANSWER) lib.fail(`the question did not keep the typed answer: ${JSON.stringify(kept)}`);
  if (await page.getByRole('button', { name: 'Submit', exact: true }).isDisabled()) lib.fail('Submit stayed disabled after the failed send');
  await assertAbove(page, headline, 'Submit');
  if (await overflows(page)) lib.fail('question-error: horizontal overflow');
  await page.getByText(headline, { exact: true }).evaluate((el) => el.scrollIntoView({ block: 'center', inline: 'nearest' })).catch(() => {});
  await lib.shootBothSchemes(page, 'question-error');
  return true;
}

async function drive(page, harness) {
  const tasks = [
    ['permission-command', title],
    ['question-single', 'Question single'],
    ['question-multi', 'Question multi'],
    ['question-text', 'Question text'],
    ['permission-command', 'Permission error'],
    ['question-text', 'Question error'],
  ];
  for (const [scenario, taskTitle] of tasks) {
    if (!(await seed(harness, scenario, taskTitle))) return;
  }
  await page.fill('textarea, input[type="text"]', harness.pairingUrl);
  await page.getByRole('button', { name: 'Connect', exact: true }).click();
  if (!(await permissionCards(page))) return;
  if (!(await backToList(page, 'Question single'))) return;
  if (!(await questionSingle(page))) return;
  if (!(await backToList(page, 'Question multi'))) return;
  if (!(await questionMulti(page))) return;
  if (!(await backToList(page, 'Question text'))) return;
  if (!(await questionText(page))) return;
  if (!(await backToList(page, 'Permission error'))) return;
  if (!(await permissionError(page, harness))) return;
  if (!(await releaseRelay(page, harness))) return;
  if (!(await backToList(page, 'Question error'))) return;
  await questionError(page, harness);
}

const smokeOrigin = `http://127.0.0.1:${process.env.SMOKE_PORT ?? 8931}`;

export default {
  name: 'permission-cards',
  // The relay refuses a browser origin that is not named. The static server binds this port.
  harness: { args: ['-window-max', '1', '-allowed-origin', smokeOrigin], fakeAgent: true },
  full: true,
  run: async ({ browser, url, harness }) => {
    const context = await browser.newContext({ ...lib.contextViewport(), colorScheme: 'light', ignoreHTTPSErrors: true });
    const page = await context.newPage();
    lib.trackErrors(page, 'permission-cards');
    await page.goto(url, { waitUntil: 'load' });
    await page.getByText('smind pairing', { exact: true }).waitFor({ timeout: 20_000 });
    await drive(page, harness);
    // relay-stop drops the socket. The browser logs that refusal; other console errors still fail the stage.
    for (let i = lib.pageErrors.length - 1; i >= 0; i -= 1) {
      if (lib.pageErrors[i].includes('net::ERR_CONNECTION_REFUSED')) lib.pageErrors.splice(i, 1);
    }
    await context.close();
  },
};
