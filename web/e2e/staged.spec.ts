import { expect, test, type Page } from '@playwright/test';
import { openStubbed } from './screenStubs';

// The screens of a staged analysis from the built web app with made-up API answers and no service
// (scripts/browser_smoke.py runs it): the report of the repository's example, one without problems and
// one of the tools alone, the running analysis and the place it is chosen. No page scrolls sideways at
// phone and desktop width, and what a reader needs is reached with the keyboard.
const sideways = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
const report = async (page: Page, run: string) => {
  await openStubbed(page, `#/projects/p1/runs/${run}`);
  const article = page.getByRole('article', { name: '분석 보고서' });
  await expect(article).toBeVisible({ timeout: 15_000 });
  return article;
};
const TABS = ['요약', '에러', '취약점', '구현 수준', '문서와 구현 차이', '보강할 부분', '못 한 것과 이유', '단계별 기록', '이전 실행과 비교'];

for (const width of [390, 1440]) {
  test.describe(`${width}px`, () => {
    test.use({ viewport: { width, height: 900 } });

    test('no page of the three reports scrolls sideways, opened out or not', async ({ page }) => {
      test.setTimeout(60_000);
      for (const run of ['run-staged', 'run-clean', 'run-tools']) {
        const article = await report(page, run);
        await expect(article.locator('.an-card')).toHaveCount(6);
        await expect(article.locator('.an-stage-index > li')).toHaveCount(13);
        for (const name of TABS) {
          await article.getByRole('tab', { name, exact: true }).click();
          if (name === '단계별 기록') for (const stage of await article.locator('.an-stages > li h6 button').all()) await stage.click();
          await page.evaluate(() => document.querySelectorAll<HTMLDetailsElement>('.staged-report [role="tabpanel"]:not([hidden]) details').forEach(d => { d.open = true; }));
          expect(await sideways(page), `${run} ${name}`).toBeLessThanOrEqual(0);
        }
      }
    });

    test('the first page tells what is wrong, what was looked at and what was not done', async ({ page }) => {
      const article = await report(page, 'run-staged');
      await expect(article.locator('.an-card[data-item="error"]')).toContainText('5건');
      await expect(article.locator('[data-stage="structure"]').first()).toContainText('못 함');
      const clean = await report(page, 'run-clean');
      await expect(clean.locator('.an-card[data-item="error"]')).toContainText('찾은 것 없음');
      await expect(clean.locator('.an-card[data-item="error"]')).toContainText('본 것');
      const tools = await report(page, 'run-tools');
      await expect(tools.locator('.an-card[data-item="error"]')).toContainText('보지 못함');
      await expect(tools.locator('.an-tool-results')).toBeVisible();
    });

    test('the problems that are rare or do not happen now wait in a fold that an address opens', async ({ page }) => {
      const article = await report(page, 'run-staged');
      const card = article.locator('.an-card[data-item="improvement"]');
      await expect(card).toContainText('3건');
      await expect(card).toContainText('드물거나 지금은 생기지 않음 2');
      await card.getByRole('button').press('Enter');
      const fold = article.locator('details[data-problems="folded"]');
      const first = fold.locator('[data-finding-id="problem_review-list-books-page-over-end"]');
      await expect(fold.locator(':scope > summary')).toHaveText('드물거나 지금은 생기지 않는 문제 2개');
      await expect(first).toBeHidden();
      await fold.locator(':scope > summary').press('Enter');
      await expect(first.locator(':scope > summary')).toContainText('드물게 생김');
      expect(await sideways(page)).toBeLessThanOrEqual(0);

      await page.goto('about:blank');
      const named = await report(page, 'run-staged/findings/problem_test-import-books-untested');
      await expect(named.getByRole('tab', { name: '보강할 부분', exact: true })).toHaveAttribute('aria-selected', 'true');
      await expect(named.locator('details[data-problems="folded"]')).toHaveAttribute('open', '');
      const problem = named.locator('details[data-finding-id="problem_test-import-books-untested"]');
      await expect(problem).toHaveAttribute('open', '');
      await expect(problem.locator('.finding-body')).toBeInViewport();
      await expect(problem.locator(':scope > summary')).toContainText('지금은 생기지 않음');
    });

    test('a problem, its command and the whole output open with the keyboard alone', async ({ page }) => {
      const article = await report(page, 'run-staged');
      await article.getByRole('tab', { name: '요약', exact: true }).focus();
      await page.keyboard.press('ArrowDown');
      await expect(article.getByRole('tab', { name: '에러', exact: true })).toBeFocused();
      const problem = article.locator('details[data-finding-id="problem_review-create-loan-double-lend"]');
      await problem.locator(':scope > summary').focus();
      await page.keyboard.press('Enter');
      await expect(problem).toHaveAttribute('open', '');
      const command = problem.getByRole('button', { name: /^명령 C\d+ 보기$/ }).first();
      await command.focus();
      await page.keyboard.press('Enter');
      await expect(command).toHaveAttribute('aria-expanded', 'true');
      await expect(problem.getByRole('region', { name: /^명령 C\d+ 보기$/ })).toBeVisible();
      const whole = problem.getByRole('button', { name: '전부 보기' });
      await whole.focus();
      await page.keyboard.press('Enter');
      await expect(problem.getByRole('button', { name: '앞뒤만 보기' })).toBeVisible();
      expect(await sideways(page)).toBeLessThanOrEqual(0);
    });

    test('a running staged analysis shows its thirteen stages in order', async ({ page }) => {
      await openStubbed(page, '#/projects/p1/runs/run-staged-live');
      const stages = page.locator('ol.stages-numbered > li');
      await expect(stages).toHaveCount(14);
      const now = page.locator('ol.stages-numbered > li[aria-current="step"]');
      await expect(now).toHaveCount(1);
      await expect(now).toContainText('코드 검토');
      await expect(now).toContainText('8묶음 중 3번째');
      await expect(stages.filter({ hasText: '✕ 못 함' })).toHaveCount(1);
      const tops = await stages.evaluateAll(rows => rows.map(r => r.getBoundingClientRect().top));
      expect(tops).toEqual([...tops].sort((a, b) => a - b));
      expect(await sideways(page)).toBeLessThanOrEqual(0);
    });

    test('an analysis starts with what it could not do now in view', async ({ page }) => {
      await openStubbed(page, '#/projects/p1');
      await page.getByRole('button', { name: '새로 분석', exact: true }).press('Enter');
      const group = page.getByRole('group', { name: '새로 분석' });
      await expect(group.getByRole('button', { name: '분석 시작' })).toBeFocused();
      await expect(group).toContainText('몇 시간');
      await expect(group.locator('[data-staged-off="code"]')).toBeVisible();
      expect(await sideways(page)).toBeLessThanOrEqual(0);
    });
  });
}
