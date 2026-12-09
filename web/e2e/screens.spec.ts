import { expect, test, type Locator, type Page } from '@playwright/test';
import { openStubbed, type Who } from './screenStubs';

// The project list, a running run and a finished run with its report, from the built web app (web/dist)
// with made-up API answers and no service (scripts/browser_smoke.py runs it). At phone width the page
// does not scroll sideways and the counts and the finding list come first; at desktop width the overview
// uses two columns. At both widths every failure, partial or limit marker is visible without opening
// anything, while the explanation behind it stays folded.
async function open(page: Page, hash: string, who: Who = 'admin') {
  await openStubbed(page, hash, { who });
}

const sideways = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
// Not inside a closed details, unless it is that details' own summary line.
const unfolded = (marker: Locator) => marker.evaluate(element => {
  for (let fold = element.closest('details'); fold; fold = fold.parentElement?.closest('details') ?? null) {
    if (fold.open) continue;
    if (!fold.querySelector(':scope > summary')?.contains(element)) return false;
  }
  return true;
});
const top = async (l: Locator) => (await l.boundingBox())!.y;

for (const width of [390, 1440]) {
  test.describe(`${width}px`, () => {
    test.use({ viewport: { width, height: 900 } });

    test('the project list keeps the limit line and the stage markers in view', async ({ page }) => {
      await open(page, '#/projects');
      await expect(page.getByRole('heading', { name: '프로젝트', exact: true })).toBeVisible();
      // The field's label is not drawn, but it still names the field.
      await expect(page.getByLabel('폴더 경로 또는 Git 주소', { exact: true })).toBeVisible();
      const limits = page.locator('#start-unavailable');
      await expect(limits.locator('summary')).toBeVisible();
      await expect(limits.locator('summary')).toContainText('쓸 수 없는 기능 1건');
      expect(await limits.evaluate(d => (d as HTMLDetailsElement).open)).toBe(false);
      const failed = page.locator('ul.projects > li').filter({ hasText: 'order-service' });
      await expect(failed.getByText(/빌드 ✕ 실패/)).toBeVisible();
      await expect(page.getByRole('link', { name: '사용 안내' })).toHaveAttribute('href', /GUIDE\.md#/);
      expect(await sideways(page)).toBeLessThanOrEqual(0);
    });

    test('a running run shows its failed and partial stages with their reasons', async ({ page }) => {
      await open(page, '#/projects/p1/runs/run-live');
      await expect(page.getByRole('heading', { name: '현재 실행', exact: true })).toBeVisible();
      for (const state of ['failed', 'partial', 'skipped']) {
        const card = page.locator(`li.stage.st-${state}`);
        await expect(card).toBeVisible();
        expect(await unfolded(card)).toBe(true);
      }
      await expect(page.locator('li.stage.st-failed')).toContainText('사유');
      await expect(page.getByRole('link', { name: '사용 안내' })).toHaveAttribute('href', /GUIDE\.md#/);
      expect(await sideways(page)).toBeLessThanOrEqual(0);
    });

    test('a finished run with its report: markers in view, explanations folded, result first', async ({ page }) => {
      await open(page, '#/projects/p1/runs/run-done');
      const article = page.getByRole('article', { name: '분석 보고서' });
      await expect(article).toBeVisible({ timeout: 15_000 });
      // The stages that did not succeed stay named beside the closed stage list.
      const digest = page.locator('.run .stage-digest');
      await expect(digest).toBeVisible();
      await expect(digest).toContainText('빌드');
      await expect(digest.locator('.stage-chip.st-failed')).toBeVisible();
      expect(await digest.evaluate(d => (d.closest('details') as HTMLDetailsElement).open)).toBe(false);
      // The result in numbers, the gap count included.
      const facts = article.getByLabel('결과 요약');
      await expect(facts).toBeVisible();
      await expect(facts).toContainText('분석 공백');
      // The limits of the analysis: lead and count on one visible line, the sentences folded.
      const coverage = article.locator('.report-coverage-note');
      await expect(coverage.locator('summary')).toBeVisible();
      await expect(coverage.locator('summary')).toContainText(/분석 범위의 한계\s*\d+건/);
      expect(await coverage.locator('details').evaluate(d => (d as HTMLDetailsElement).open)).toBe(false);
      // The hints to improve the next run: title and count visible, the list folded.
      const hints = page.getByRole('group', { name: /^더 나은 결과를 얻으려면 · \d+건$/ });
      await expect(hints.locator(':scope > summary')).toBeVisible();
      expect(await hints.evaluate(d => (d as HTMLDetailsElement).open)).toBe(false);
      // The reading guide is behind the help link, not on the overview.
      await expect(article.getByText('읽는 법', { exact: true })).toHaveCount(0);
      await expect(article.getByRole('link', { name: '사용 안내' })).toHaveAttribute('href', /GUIDE\.md#/);

      const index = article.locator('.report-finding-index');
      const actions = article.locator('.report-actions');
      await expect(index).toBeVisible();
      if (width < 640) expect(await top(index)).toBeLessThan(await top(actions));
      else {
        expect(await top(actions)).toBeLessThan(await top(index));
        // Two columns: the items to check first and the side column start on the same band.
        const side = (await article.locator('.report-overview-side').boundingBox())!;
        const first = (await actions.boundingBox())!;
        expect(side.x).toBeGreaterThan(first.x + first.width - 1);
      }
      expect(await sideways(page)).toBeLessThanOrEqual(0);
    });

    test('the service tab names its saved notice apart from the copy button of the address', async ({ page }) => {
      await open(page, '#/admin/service');
      await expect(page.locator('#service-address-value')).toContainText('codeye.example.com');
      // The copy button carries an empty live region of its own: an unfiltered status locator would
      // match it (and pass on it) before the switch is saved.
      await expect(page.getByRole('status')).toHaveCount(1);
      await page.locator('#switch-others-build-scripts').click();
      await expect(page.getByRole('status').filter({ hasText: '저장했습니다' })).toBeVisible();
      await expect(page.locator('#switch-others-build-scripts')).toBeChecked();
      expect(await sideways(page)).toBeLessThanOrEqual(0);
    });
  });
}
