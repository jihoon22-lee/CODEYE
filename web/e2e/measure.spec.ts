import { expect, test } from '@playwright/test';
import { readFileSync, statSync } from 'node:fs';
import { openStubbed } from './screenStubs';

// Record every entry script, including dependencies split into separate chunks.
test('project entry and checklist editing costs', async ({ browser }) => {
  test.setTimeout(80_000);
  const entry = await browser.newPage();
  const scripts = new Set<string>();
  entry.on('response', r => {
    const path = new URL(r.url()).pathname;
    if (path.startsWith('/assets/') && path.endsWith('.js')) scripts.add(path);
  });
  await openStubbed(entry, '#/projects');
  await expect(entry.locator('#start-target')).toBeVisible();
  await entry.evaluate(() => document.fonts.ready);
  await entry.close();
  expect(scripts.size).toBeGreaterThan(0);
  for (const path of scripts) {
    const file = new URL('../dist' + path, import.meta.url);
    console.log('MEASURE ' + JSON.stringify({ file: path, bytes: statSync(file).size, gzip: statSync(new URL(file.href + '.gz')).size }));
  }

  // Repeat in reverse order. Wait for the next frame outside the measured
  // interval. This measures the synchronous update and layout, not paint.
  const cases = [[5, 0], [200, 0], [200, 400]];
  for (const [size, removed] of [...cases, ...cases.toReversed()]) {
    const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
    await openStubbed(page, '#/projects');
    await expect(page.locator('#start-target')).toBeVisible();
    const data = JSON.parse(readFileSync(new URL('../../examples/project-checklist.json', import.meta.url), 'utf8')).checklist;
    data.last_analysis = null;
    data.items = Array.from({ length: size }, (_, i) => ({ ...data.items[0], id: 'entry-' + i, name: '항목' + i }));
    data.removed = Array.from({ length: removed }, (_, i) => ({ ...data.removed[0], id: 'old-' + i, name: '제거' + i }));
    await page.route('**/projects/p1/checklist', r => r.fulfill({ json: data }));
    await page.evaluate(() => { location.hash = '#/projects/p1/checklist'; });
    await page.getByRole('button', { name: '항목0 고치기', exact: true }).click();
    await page.evaluate(() => document.fonts.ready);
    const times = await page.getByLabel('이름', { exact: true }).first().evaluate(async (el: HTMLInputElement) => {
      const rows = [];
      const setter = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(el), 'value')!.set!;
      for (let i = -5; i < 25; i++) {
        await new Promise(requestAnimationFrame);
        const start = performance.now();
        const value = '이름' + i;
        setter.call(el, value);
        el.dispatchEvent(new Event('input', { bubbles: true }));
        await Promise.resolve();
        void document.body.offsetHeight;
        if (el.value !== value || !document.querySelector('.checklist-save .primary')) throw new Error('input not applied');
        if (i >= 0) rows.push(performance.now() - start);
      }
      return rows;
    });
    for (const ms of times) console.log('MEASURE ' + JSON.stringify({ size, removed, ms }));
    await page.close();
  }
});
