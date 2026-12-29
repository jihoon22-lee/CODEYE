import { expect, test, type Page } from '@playwright/test';
import { openStubbed } from './screenStubs';

// The screens of a staged analysis from the built web app with made-up API answers and no service
// (scripts/browser_smoke.py runs it): the report of the repository's example, the one after it, one
// without problems and one of the tools alone, the running analysis and the place it is chosen. No page
// scrolls sideways at phone and desktop width, and what a reader needs is reached with the keyboard.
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

    // TC-1980
    test('a long overview keeps the counts in view and the full text above the action list', async ({ page }) => {
      if (width === 390) await page.setViewportSize({ width: 320, height: 640 });
      const article = await report(page, 'run-long-overview');
      const hero = article.locator('.assessment-hero');
      const tally = hero.locator('.assessment-tally');
      await expect(tally).toBeInViewport({ ratio: 1 });
      const summary = hero.locator('p');
      expect(await summary.count()).toBeGreaterThan(1);
      expect(await summary.last().evaluate(p => p.getBoundingClientRect().bottom)).toBeLessThanOrEqual(
        await article.locator('.assessment-action').first().evaluate(a => a.getBoundingClientRect().top));
      expect(await tally.evaluate(row => row.getBoundingClientRect().bottom)).toBeLessThanOrEqual(
        await summary.first().evaluate(p => p.getBoundingClientRect().top));
      expect(await sideways(page)).toBeLessThanOrEqual(1);
    });

    // TC-1955
    test('assessment keeps the decision, both observations, keyboard focus and the search query', async ({ page }) => {
      test.setTimeout(60_000);
      const article = await report(page, 'run-assessment');
      const summary = article.getByRole('tab', { name: '요약 결과', exact: true });
      const detail = article.getByRole('tab', { name: '상세 결과', exact: true });
      await expect(summary).toHaveAttribute('aria-selected', 'true');
      await expect(article.locator('.assessment-phases li')).toHaveCount(6);
      await expect(article.locator('.assessment-limits')).toContainText('분관 연결이 없어');
      await expect(article.locator('.assessment-grid')).toHaveCount(2);
      expect(await sideways(page)).toBeLessThanOrEqual(1);
      const jump = article.locator('[data-summary-id="problem_loan-limit"] .assessment-jump');
      await jump.focus();
      await jump.press('Enter');
      await expect(detail).toHaveAttribute('aria-selected', 'true');
      const card = article.locator('details[data-finding-id="problem_loan-limit"]');
      await expect(card).toHaveAttribute('open', '');
      await expect(card.locator(':scope > summary')).toBeFocused();
      await expect(card.locator('.assessment-trial')).toContainText('승인되어 6권으로 늘어남');
      await expect(card.locator('.assessment-trial')).toContainText('승인되어 5권이 됨');
      await expect(card.locator('.assessment-dissent li')).toHaveCount(2);
      expect(await sideways(page)).toBeLessThanOrEqual(1);
      await card.locator('.assessment-return').click();
      await expect(jump).toBeFocused();
      await expect(jump).toBeInViewport();
      await summary.press('ArrowRight');
      await expect(detail).toBeFocused();
      await expect(article.getByRole('tab', { name: '에러', exact: true })).toHaveAttribute('aria-selected', 'true');
      await detail.press('Home');
      await expect(summary).toBeFocused();
      await article.locator('.report-search-toggle').click();
      const input = article.getByRole('searchbox');
      await input.fill('한도 직전의 대출');
      await input.press('Enter');
      await expect(card).toHaveAttribute('open', '');
      await article.locator('.report-search-toggle').click();
      await expect(input).toHaveValue('한도 직전의 대출');
      await input.press('Escape');
      expect(await sideways(page)).toBeLessThanOrEqual(1);
    });

    // TC-1977
    test('a related question and confirmed behavior have separate details and one return point', async ({ page }) => {
      const article = await report(page, 'run-related');
      await article.locator('details.assessment-more > summary').filter({ hasText: '드물게' }).click();
      const pair = article.locator('.assessment-pair');
      await expect(pair).toHaveCount(1);
      await expect(pair.locator('[data-summary-id]')).toHaveCount(2);
      const question = pair.getByRole('button', { name: /같은 동작에서 확인할 조건/ });
      await question.press('Enter');
      const detail = article.locator('details[data-finding-id="problem_branch-delay"]');
      await expect(detail).toHaveAttribute('open', '');
      await detail.locator('.assessment-related button').press('Enter');
      const confirmed = article.locator('details[data-finding-id="problem_extend-closed"]');
      await expect(confirmed).toHaveAttribute('open', '');
      await expect(confirmed.locator('.assessment-related')).toContainText('같은 동작에서 확인할 조건');
      await confirmed.locator('.assessment-return').press('Enter');
      await expect(question).toBeFocused();
      await expect(question).toBeInViewport();
      expect(await sideways(page)).toBeLessThanOrEqual(1);
    });

    // TC-1974
    test('a citation opens its folded evidence and returns to the selected link', async ({ page }) => {
      const article = await report(page, 'run-folded-source');
      const citation = article.getByRole('navigation', { name: '소견의 근거 보기' }).getByRole('button');
      const row = article.locator('[data-summary-id="problem_extend-closed"] .assessment-jump');
      const card = article.locator('details[data-finding-id="problem_extend-closed"]');
      await expect(row).toBeHidden();
      await expect(article.locator('[data-summary-id]')).toHaveCount(3);
      await expect(article.locator('.assessment-tally')).toContainText('접힌 항목 1건');
      await citation.press('Enter');
      await expect(card).toHaveAttribute('open', '');
      await expect(card.locator(':scope > summary')).toBeFocused();
      await card.locator('.assessment-return').press('Enter');
      await expect(citation).toBeFocused();
      await expect(citation).toBeInViewport();
      await expect(row).toBeHidden();
      await article.locator('details.assessment-more > summary').filter({ hasText: '드물게' }).click();
      await row.press('Enter');
      await card.locator('.assessment-return').click();
      await expect(row).toBeFocused();
      await expect(row).toBeInViewport();
      expect(await sideways(page)).toBeLessThanOrEqual(1);
    });

    test('a shared assessment opens the exact problem and keeps its basis', async ({ page }) => {
      await openStubbed(page, '#/projects/p1/runs/run-assessment/findings/problem_branch-delay');
      const detail = page.locator('details[data-finding-id="problem_branch-delay"]');
      await expect(detail).toHaveAttribute('open', '', { timeout: 15_000 });
      await expect(detail.locator('[data-verdict="unconfirmed"]').first()).toBeVisible();
      await expect(detail.locator('.assessment-case')).toContainText('분관 연결이 없어');
      await detail.locator('.assessment-return').click();
      await expect(page.locator('[data-summary-id="problem_branch-delay"] .assessment-jump')).toBeFocused();
    });

    test('no page of the reports scrolls sideways, opened out or not', async ({ page }) => {
      test.setTimeout(60_000);
      for (const run of ['run-staged', 'run-continued', 'run-clean', 'run-tools']) {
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
      await expect(card).toContainText('펼쳐 둔 문제 1');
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

    // TC-1934
    test('a problem of the last analysis says what became of it and leads to the report that judged it', async ({ page }) => {
      const article = await report(page, 'run-continued');
      await expect(article.locator('.an-earlier')).toContainText('새로 찾음 1 · 이어짐 8(그대로 5, 다시 확인함 2, 다시 확인 못 함 1) · 고쳐짐 1');
      const card = article.locator('.an-card[data-item="error"]');
      await expect(card).toContainText('4건');
      await expect(card).toContainText('고쳐짐 1');
      await card.getByRole('button').press('Enter');
      const problem = (id: string) => page.locator(`.staged-report details[data-finding-id="${id}"]`);
      await expect(problem('problem_review-return-loan-fee-one-day-short').locator(':scope > summary')).toContainText('새로 찾음');
      const left = problem('problem_test-create-loan-limit');
      await expect(left.locator(':scope > summary')).toContainText(/이어짐 · 다시 확인 못 함 · 처음 찾음 2026-12-2\d/);
      const fixed = article.locator('details[data-problems="fixed"]');
      await expect(fixed.locator(':scope > summary')).toHaveText('고쳐진 문제 1건');
      await fixed.locator(':scope > summary').press('Enter');
      await expect(fixed.locator('.an-fixed-by')).toBeVisible();
      expect(await sideways(page)).toBeLessThanOrEqual(0);

      await left.locator(':scope > summary').press('Enter');
      await left.getByRole('link', { name: '그 분석의 보고서에서 보기' }).press('Enter');
      await expect(page).toHaveURL(/run-staged.*problem_test-create-loan-limit/);
      const judged = problem('problem_test-create-loan-limit');
      await expect(judged).toHaveAttribute('open', '');
      await expect(judged.locator('.finding-body')).toBeInViewport();
      await expect(judged.locator('[data-since]')).toHaveCount(0);
    });

    test('search and a shared address focus the same finding after loading the report', async ({ page }) => {
      const article = await report(page, 'run-staged');
      const id = 'problem_review-create-loan-double-lend';
      const problem = article.locator(`details[data-finding-id="${id}"]`);
      await article.getByRole('button', { name: '보고서 검색' }).click();
      const input = article.getByRole('searchbox');
      await expect(input).toBeFocused();
      await input.fill('같은 책이 두 회원에게 동시에 대여된다');
      await input.press('Enter');
      await expect(problem).toHaveAttribute('open', '');
      await expect(problem.locator(':scope > summary')).toBeFocused();
      await page.evaluate(key => { location.hash = `#/projects/p1/runs/run-staged/findings/${key}`; }, id);
      await page.reload();
      await expect(problem).toHaveAttribute('open', '');
      await expect(problem.locator(':scope > summary')).toBeFocused();
      await expect(problem).toBeInViewport();
      expect(await sideways(page)).toBeLessThanOrEqual(0);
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

// The contrast of an element's text with what is painted behind it (WCAG 2.2).
const contrast = (element: Element) => {
  const parts = (colour: string) => (colour.match(/[\d.]+/g) ?? []).map(Number);
  const light = (colour: string) => {
    const [r, g, b] = parts(colour).map(v => v / 255).map(v => v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
    return 0.2126 * r! + 0.7152 * g! + 0.0722 * b!;
  };
  let behind: Element | null = element;
  while (behind && parts(getComputedStyle(behind).backgroundColor)[3] === 0) behind = behind.parentElement;
  const [low, high] = [light(getComputedStyle(element).color), light(behind ? getComputedStyle(behind).backgroundColor : 'rgb(255, 255, 255)')].sort((a, b) => a - b);
  return (high! + 0.05) / (low! + 0.05);
};

for (const colorScheme of ['light', 'dark'] as const) {
  test.describe(`${colorScheme} page`, () => {
    test.use({ viewport: { width: 1440, height: 900 }, colorScheme });

    test('assessment summary and controlled observations are readable in both themes', async ({ page }) => {
      const a = await report(page, 'run-folded-source');
      const inspect = async (selectors: string[]) => {
        for (const selector of selectors) {
          const el = a.locator(selector).first();
          await expect(el).toBeVisible();
          expect(await el.evaluate(contrast), selector).toBeGreaterThanOrEqual(4.5);
        }
      };
      await inspect(['.assessment-hero h2', '.assessment-hero p', '.assessment-hero > span', '.assessment-topic',
        '.assessment-sources strong', '[data-lead-finding]', '.assessment-action blockquote', '.assessment-action .assessment-jump',
        '.assessment-tabs [aria-selected="true"]']);
      await a.locator('[data-summary-id="problem_loan-limit"] .assessment-jump').click();
      await inspect(['.assessment-trial dt', '.assessment-trial [data-difference] dd', '.assessment-case p',
        '.assessment-return', '.assessment-original > summary', '.assessment-dissent li']);
    });

    // TC-1934
    test('what became of a problem of the last analysis is read as well as the rest', async ({ page }) => {
      const article = await report(page, 'run-continued');
      const readable = async (marks: string[]) => {
        for (const mark of marks) expect(await article.locator(mark).first().evaluate(contrast), mark).toBeGreaterThanOrEqual(4.5);
      };
      await readable(['.an-earlier', '.an-priorities [data-since="new"]', '.an-priorities [data-since="kept"]']);
      await article.getByRole('tab', { name: '에러', exact: true }).click();
      await article.locator('details[data-problems="fixed"] > summary').click();
      await readable(['[data-since="new"]', '[data-since="not_checked"]', '[data-verdict="fixed"]', '[data-since="fixed"]', '.an-fixed-by']);
      await article.locator('details[data-finding-id="problem_test-create-loan-limit"] > summary').click();
      await readable(['details[open] .an-row a']);
    });
  });
}
