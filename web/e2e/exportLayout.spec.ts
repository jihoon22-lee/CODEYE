import { expect, test, type Locator, type Page } from '@playwright/test';
import { existsSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

// The saved HTML report opened from disk, as a user opens a downloaded file: the four exports of
// examples/report.json ("HTML" and "HTML 전체", with and without code), which the Go test
// TestExportedHTMLExampleFiles writes to CODEYE_TEST_EXPORT_DIR (scripts/browser_smoke.py does both).
// At phone and desktop width the page does not scroll sideways and every limit marker is in view
// without opening anything (the reference rows of the finding list stay behind their one fold); at phone width the finding list comes before the items to check first, at
// desktop width the overview has two columns (TC-1087). Printed, every finding and marker is on the page (TC-1088).
const dir = process.env.CODEYE_TEST_EXPORT_DIR;
const FILES = ['report-summary.html', 'report-summary-nocode.html', 'report-full.html', 'report-full-nocode.html'];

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
// Seen: visible, not folded, and inside the page width.
async function inView(page: Page, marker: Locator) {
  await expect(marker).toBeVisible();
  expect(await unfolded(marker)).toBe(true);
  const box = (await marker.boundingBox())!;
  const width = page.viewportSize()!.width;
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(width + 0.5);
}

for (const file of ['assessment-summary.html', 'assessment-summary-nocode.html']) {
  for (const width of [390, 1440]) {
    test(`${file} at ${width}px follows the priority to its evidence and back`, async ({ page }) => {
      test.skip(!dir, 'CODEYE_TEST_EXPORT_DIR가 없습니다 (scripts/browser_smoke.py가 만든다)');
      await page.setViewportSize({ width, height: 900 });
      await page.goto(pathToFileURL(join(dir!, file)).href);
      await expect(page.locator('#analysis h2')).toHaveText('요약 결과');
      await expect(page.locator('#analysis-stages')).toHaveCount(0);
      await expect(page.locator('#analysis-results h2')).toContainText('상세 결과');
      const target = page.locator('#problem_loan-limit');
      const link = page.locator('#analysis a[href="#problem_loan-limit"]');
      await link.focus();
      await link.press('Enter');
      const inspector = page.locator('.report-export-workbench[data-inspecting] .export-inspector');
      const heading = inspector.locator('h6');
      await expect(heading).toBeFocused();
      await expect(heading).toBeInViewport();
      await expect(heading).toHaveText(await target.locator('strong').innerText());
      await expect(inspector).toContainText('C3');
      await expect(inspector).toContainText('C2');
      expect(await sideways(page)).toBeLessThanOrEqual(0);
      if (width === 390) {
        await expect(target).toBeHidden();
        await inspector.locator('[data-report-inspector-close]').click();
        await expect(target).toBeFocused();
        await expect(target).toBeInViewport();
      }
    });
  }
}

for (const file of FILES) {
  for (const width of [390, 1440]) {
    test(`saved report ${file} at ${width}px keeps the markers in view without sideways scrolling`, async ({ page }) => {
      test.skip(!dir, 'CODEYE_TEST_EXPORT_DIR가 없습니다 (scripts/browser_smoke.py가 만든다)');
      const path = join(dir!, file);
      expect(existsSync(path)).toBe(true);
      await page.setViewportSize({ width, height: 900 });
      await page.goto(pathToFileURL(path).href);
      expect(await sideways(page)).toBeLessThanOrEqual(0);

      await inView(page, page.locator('.report-verdict .badge'));
      await inView(page, page.locator('.report-hero-note[role="status"]'));
      if (file.includes('nocode')) await inView(page, page.locator('.report-hero-note:not([role])'));
      const facts = page.getByLabel('결과 요약');
      await inView(page, facts);
      await inView(page, facts.locator('[data-keyfact="gaps"]'));
      await expect(facts.locator('.kf-gaps')).toHaveClass(/kf-warn/);
      const coverage = page.locator('.report-coverage-note');
      await inView(page, coverage.locator('summary .rcn-count'));
      await expect(coverage.locator('summary')).toContainText(/분석 범위의 한계\s*\d+건/);
      await inView(page, coverage.locator('a[href="#coverage"]'));
      expect(await coverage.locator('details').evaluate(d => (d as HTMLDetailsElement).open)).toBe(false);
      for (const badge of await page.locator('.report-overview-results .report-status-badge').all()) await inView(page, badge);
      const guide = page.locator('details.export-reading-guide');
      await expect(guide.locator(':scope > summary')).toHaveText(/^읽는 법 · 문단 \d+개$/);
      expect(await guide.evaluate(d => (d as HTMLDetailsElement).open)).toBe(false);

      const index = page.locator('.report-finding-index');
      const actions = page.locator('.report-actions');
      // The default list is open; the reference rows wait behind one closed fold whose line is in view.
      const rows = index.locator(':scope > ul > li');
      expect(await rows.count()).toBeGreaterThan(0);
      for (const row of await rows.all()) await inView(page, row);
      const reference = index.locator(':scope > details.fi-fold[data-fold="reference"]');
      await inView(page, reference.locator(':scope > summary'));
      await expect(reference.locator(':scope > summary')).toHaveText(/^참고 \d+건$/);
      expect(await reference.evaluate(d => (d as HTMLDetailsElement).open)).toBe(false);
      // The items to check first come before the finding list at every width.
      expect(await top(actions)).toBeLessThan(await top(index));
      if (width >= 640) {
        const side = (await page.locator('.report-overview-side').boundingBox())!;
        const first = (await actions.boundingBox())!;
        expect(side.x).toBeGreaterThan(first.x + first.width - 1);
        await inView(page, page.locator('.report-keyfacts'));
        // The counts sit beside the title, not under it.
        const title = (await page.locator('.report-name').boundingBox())!;
        expect((await facts.boundingBox())!.y).toBeLessThan(title.y + title.height);
      }
      // A row of the finding list opens the folds around its finding and brings it into view.
      const link = rows.locator('a.fi-title').last();
      const id = (await link.getAttribute('href'))!.slice(1);
      const target = page.locator(`[id="${id}"]`);
      await link.click();
      // The page handles the fragment after the click, on hashchange: wait until it opened the finding.
      await expect.poll(() => target.evaluate((element, id) => location.hash === `#${id}`
        && ((element.closest('details.report-result-details') as HTMLDetailsElement | null)?.open ?? true), id)).toBe(true);
      expect(await unfolded(target)).toBe(true);
      // A narrow page shows an AI item in the compact inspector in place of the list it sits in.
      const compact = await target.evaluate(element => element.closest('.report-export-workbench')?.getAttribute('data-inspecting') === 'compact');
      const shown = compact ? page.locator('.report-export-workbench[data-inspecting="compact"] .export-inspector h6') : target;
      await expect(shown).toBeVisible();
      await expect(shown).toBeInViewport();
      // Opened, the long paths and code wrap or scroll in their own boxes: the page still does not widen.
      await page.evaluate(() => { for (const fold of document.querySelectorAll('main details')) (fold as HTMLDetailsElement).open = true; });
      expect(await sideways(page)).toBeLessThanOrEqual(0);
    });
  }

  test(`saved report ${file} prints every finding and marker`, async ({ page }) => {
    test.skip(!dir, 'CODEYE_TEST_EXPORT_DIR가 없습니다 (scripts/browser_smoke.py가 만든다)');
    await page.setViewportSize({ width: 1000, height: 1400 });
    await page.goto(pathToFileURL(join(dir!, file)).href);
    // Printing fires beforeprint, on which the page opens its folds; emulating print media alone does not.
    await page.evaluate(() => dispatchEvent(new Event('beforeprint')));
    await page.emulateMedia({ media: 'print' });
    for (const selector of ['.report-keyfacts', '.report-coverage-note', '.report-finding-index', '.report-overview-results', '#gaps table']) {
      await expect(page.locator(selector).first()).toBeVisible();
    }
    for (const finding of await page.locator('[data-finding]').all()) await expect(finding).toBeVisible();
    for (const row of await page.locator('.report-finding-index li').all()) await expect(row).toBeVisible();
    expect(await page.locator('main details:not([open])').count()).toBe(0);
    await page.evaluate(() => dispatchEvent(new Event('afterprint')));
  });
}
