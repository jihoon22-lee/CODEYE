import { expect, test, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';

// The project trend of a real project (scripts/node_smoke.py): three go vet runs, the second with
// a new printf misuse and the third with the original misuse fixed. The source is not approved for
// the model, so the AI review was not requested and every report is completed (docs/DECISIONS.md
// A181): the points carry no partial note. The numbers themselves are checked against
// the trend API by the smoke script; this checks what the screen makes of them.
const env = process.env;

test('the trend tab draws the runs, links them to their comparison and fits a phone', async ({ page }) => {
  test.skip(!env.CODEYE_TEST_TREND_LOGIN, 'scripts/node_smoke.py가 게시한 세 실행으로 실행한다');
  test.setTimeout(80_000);
  const project = env.CODEYE_TEST_TREND_PROJECT!;
  const [first, second, third] = env.CODEYE_TEST_TREND_RUNS!.split(',');
  await page.goto(readFileSync(env.CODEYE_TEST_TREND_LOGIN!, 'utf8').trim());
  await expect(page.getByRole('heading', { name: '프로젝트', exact: true })).toBeVisible();

  await page.goto(`/#/projects/${project}/trend`);
  const trend = page.getByRole('region', { name: '추세', exact: true });
  const chart = trend.getByRole('group', { name: '실행별 추세 그래프' });
  await expect(chart).toBeVisible();
  // One link per run; a compared run's link opens its comparison with its baseline.
  const point = (run: string, base?: string) => chart.locator(base ? `a[href$="/runs/${run}/compare/${base}/comparison"]` : `a[href$="/runs/${run}"]`);
  await expect(point(first!)).toHaveCount(1);
  await expect(point(second!, first)).toHaveCount(1);
  await expect(point(third!, second)).toHaveCount(1);
  // A point's name is its SVG <title> (also its tooltip).
  await expect(point(first!)).toHaveAccessibleName(/같은 조건의 이전 실행이 없음/);
  for (const [run, base, numbers] of [[second!, first!, '새로 생긴 것 1개 · 해결된 것 0개'], [third!, second!, '새로 생긴 것 0개 · 해결된 것 1개']] as const) {
    const label = await point(run, base).locator('title').textContent();
    await expect(point(run, base)).toHaveAccessibleName(label!);
    expect(label).toContain(numbers);
    expect(label).toContain('완료');
    expect(label).not.toContain('일부 완료');
  }
  // The drawn signs agree with the names: +1 for the new misuse, −1 for the fix.
  await expect(point(second!, first).locator('text', { hasText: '+1' })).toHaveCount(1);
  await expect(point(third!, second).locator('text', { hasText: '−1' })).toHaveCount(1);

  // The table holds the same numbers.
  const table = trend.getByRole('table');
  const row = (run: string) => table.getByRole('row').filter({ has: page.getByRole('rowheader').filter({ has: page.locator(`a[href$="/runs/${run}"]`) }) });
  const cells = (run: string) => row(run).getByRole('cell');
  // Cells: status, action items, new, resolved, left out, time, baseline.
  await expect(cells(second!).nth(2)).toHaveText('1');
  await expect(cells(second!).nth(3)).toHaveText('0');
  await expect(cells(third!).nth(2)).toHaveText('0');
  await expect(cells(third!).nth(3)).toHaveText('1');
  await expect(cells(third!).nth(4)).not.toContainText('일부 완료');
  await expect(row(first!)).toContainText('같은 조건의 이전 실행이 없음');

  // Keyboard: from one point Tab reaches the next run's point, and Enter opens that run at its
  // comparison, in view and focused.
  const links = chart.getByRole('link');
  const order = await links.evaluateAll(as => as.map(a => a.getAttribute('href')));
  const at = order.findIndex(h => h?.endsWith(`/runs/${second}/compare/${first}/comparison`));
  expect(at).toBeGreaterThan(0);
  await links.nth(at - 1).focus();
  await page.keyboard.press('Tab');
  await expect(links.nth(at)).toBeFocused();

  // At phone width the page does not scroll sideways; the chart scrolls inside its own box.
  await page.setViewportSize({ width: 390, height: 844 });
  await expect.poll(() => sideways(page)).toBeLessThanOrEqual(1);
  await expect(table).toBeVisible();
  await expect(cells(second!).nth(2)).toHaveText('1');

  await links.nth(at).focus();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(new RegExp(`#/projects/${project}/runs/${second}/compare/${first}/comparison$`));
  const heading = page.getByRole('heading', { name: '이전 실행과 비교', exact: true });
  await expect(heading).toBeFocused({ timeout: 20_000 });
  await expect(heading).toBeInViewport();
  await expect.poll(() => sideways(page)).toBeLessThanOrEqual(1);
});

function sideways(page: Page): Promise<number> {
  return page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
}
