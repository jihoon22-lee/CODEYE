import { expect, test, type Locator, type Page } from '@playwright/test';
import { checkEntry } from './entry';
import { openStubbed, stubTrend, type Who } from './screenStubs';

// Every screen of the web app, from the built web app (web/dist) with made-up API answers and no service
// (scripts/browser_smoke.py runs it): the project list, a running run, a finished run with its report and
// (TC-1081) the tools, the diagnostic file, the project tabs, the administrator tabs, the account and the
// report's static analysis page, each with one help link. At phone width the page
// does not scroll sideways and the counts and the finding list come first; at desktop width the overview
// uses two columns. At both widths every failure, partial or limit marker is visible without opening
// anything, while the explanation behind it stays folded.
async function open(page: Page, hash: string, who: Who = 'admin', opts: { fail?: RegExp; hang?: RegExp } = {}) {
  await openStubbed(page, hash, { who, ...opts });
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
      const verifySize = checkEntry(page);
      await open(page, '#/projects');
      await expect(page.getByRole('heading', { name: '프로젝트', exact: true })).toBeVisible();
      // The field's label is not drawn, but it still names the field.
      await expect(page.getByLabel('폴더 경로 또는 Git 주소', { exact: true })).toBeVisible();
      verifySize();
      const limits = page.locator('#start-unavailable');
      await expect(limits.locator('summary')).toBeVisible();
      await expect(limits.locator('summary')).toContainText('쓸 수 없는 기능 1건');
      expect(await limits.evaluate(d => (d as HTMLDetailsElement).open)).toBe(false);
      const failed = page.locator('ul.projects > li').filter({ hasText: 'order-service' });
      await expect(failed.getByText(/빌드 ✕ 실패/)).toBeVisible();
      await expect(page.getByRole('link', { name: '사용 안내' })).toHaveAttribute('href', /GUIDE\.md#/);
      expect(await sideways(page)).toBeLessThanOrEqual(0);
    });

    test('invalid branch input stays editable with a separate error line', async ({ page }) => {
      await open(page, '#/projects');
      const input = page.locator('#start-target');
      await input.fill('github.com/example/sample/tree/%');
      await page.locator('#start-submit').click();
      const error = page.locator('.quick-form .field [role=alert]');
      await expect(error).toBeVisible();
      for (const scale of ['100%', '200%']) {
        await page.evaluate(size => { document.documentElement.style.fontSize = size; }, scale);
        const help = (await page.locator('.quick-form > .field > small.small').boundingBox())!;
        expect(await top(error)).toBeGreaterThanOrEqual(help.y + help.height);
        await expect(input).toHaveValue('github.com/example/sample/tree/%');
      }
      await input.fill('github.com/example/sample/tree/topic');
      await expect(error).toHaveCount(0);
    });

    test('the start shortcut waits for the first load of the analysis tab before moving focus', async ({ page }) => {
      await open(page, '#/projects/p1/members');
      const shortcut = page.getByRole('button', { name: '새로 분석…', exact: true });
      await shortcut.focus();
      await page.keyboard.press('Enter');
      await expect(page.getByRole('button', { name: '새로 분석', exact: true })).toBeFocused();
      expect(await sideways(page)).toBeLessThanOrEqual(0);
    });

    test('focus follows a newly loaded screen and leaves no hidden project form', async ({ page }) => {
      await open(page, '#/projects');
      await expect(page.locator('#start-target')).toBeVisible();
      await page.getByRole('button', { name: '도구', exact: true }).click();
      await expect(page.locator('#tools-title')).toBeFocused();
      await expect(page.locator('#start-target')).toHaveCount(0);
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
      // The items to check first come before the finding list at every width.
      expect(await top(actions)).toBeLessThan(await top(index));
      if (width >= 640) {
        // Two columns: the items to check first and the side column start on the same band.
        const side = (await article.locator('.report-overview-side').boundingBox())!;
        const first = (await actions.boundingBox())!;
        expect(side.x).toBeGreaterThan(first.x + first.width - 1);
      }
      expect(await sideways(page)).toBeLessThanOrEqual(0);
    });

    test('the checklist keeps edits made while a new revision is loading', async ({ page }) => {
      await open(page, '#/projects/p1/checklist');
      await page.getByRole('button', { name: '로그인 고치기' }).click();
      const name = page.getByLabel('이름', { exact: true }).first();
      const save = page.getByRole('button', { name: '저장', exact: true });
      const reload = page.getByRole('button', { name: /새 목록 불러오기/ });
      let release!: () => void;
      const waiting = new Promise<void>(resolve => { release = resolve; });
      await page.route('**/projects/p1/checklist', async route => {
        if (route.request().method() === 'PUT') {
          return route.fulfill({ status: 409, json: { error: { code: 'CONFLICT', message: 'conflict', retryable: false, request_id: 'x' } } });
        }
        await waiting;
        return route.fallback();
      });
      await name.fill('먼저 고친 이름');
      await save.click();
      const reading = page.waitForRequest(r => r.method() === 'GET' && r.url().endsWith('/checklist'));
      await reload.click();
      await reading;
      try {
        await expect(save).toBeDisabled();
        await name.fill('다시 고친 이름');
      } finally {
        release();
      }
      await expect(reload).toBeEnabled();
      await expect(name).toHaveValue('다시 고친 이름');
      await expect(page.getByText('저장하지 않은 변경이 있습니다.')).toBeVisible();
      expect(await sideways(page)).toBeLessThanOrEqual(0);
      await reload.click();
      await expect(page.getByRole('button', { name: '로그인 고치기' })).toBeVisible();
      await expect(save).toHaveCount(0);
    });

    test('the service tab names its saved notice apart from the copy button of the address', async ({ page }) => {
      await open(page, '#/admin/service');
      await expect(page.locator('#service-address-value')).toContainText('codeye.example.com');
      const queue = page.getByRole('region', { name: '에이전트 대기열' });
      await expect(queue).toContainText('전체 4자리 중 2자리 사용');
      await expect(queue).toContainText('모델 연결 대기');
      await expect(queue).toContainText('분석 노드');
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBeTruthy();
      // The copy button carries an empty live region of its own: an unfiltered status locator would
      // match it (and pass on it) before the switch is saved.
      await expect(page.getByRole('status')).toHaveCount(1);
      await page.locator('#switch-others-build-scripts').click();
      await expect(page.getByRole('status').filter({ hasText: '저장했습니다' })).toBeVisible();
      await expect(page.locator('#switch-others-build-scripts')).toBeChecked();
      expect(await sideways(page)).toBeLessThanOrEqual(0);
    });

    // Every other screen: one help link to its guide section, no sideways scrolling, and its failure,
    // limit or not-run markers in view while the explanations are in the guide or folded.
    type Screen = { name: string; hash: string; who?: Who; opts?: { fail?: RegExp; hang?: RegExp }; anchor?: string; markers: (page: Page) => Locator[]; folded?: (page: Page) => Locator[]; before?: (page: Page) => Promise<void> };
    const SCREENS: Screen[] = [
      { name: 'tools (administrator)', hash: '#/tools', anchor: '사용할-수-있는-도구-확인',
        markers: p => [p.locator('[data-tool="gitleaks"]').getByText(/^(✕ 없음|△ 쓸 수 없음)$/), p.locator('details[data-group="python"] > summary').getByText(/개 중 \d+개 찾음/)],
        folded: p => [p.locator('details[data-add-after]')] },
      { name: 'tools (member)', hash: '#/tools', who: 'member', anchor: '사용할-수-있는-도구-확인',
        markers: p => [p.getByText('도구의 위치와 설치 방법은 관리자에게만 보입니다.'), p.locator('[data-tool="gitleaks"]').getByText(/^(✕ 없음|△ 쓸 수 없음)$/)] },
      { name: 'diagnostic file', hash: '#/doctor', anchor: '환경-진단-파일-보기',
        markers: p => [p.getByText('진단 파일에 기록된 환경과 검사마다 확인한 범위를 보여 줍니다.')] },
      { name: 'run history', hash: '#/projects/p1/runs', anchor: '지난-실행-찾기',
        markers: p => [p.locator('.run-history-list .badge.s-failed'), p.locator('.run-history-list .badge.s-skipped'), p.locator('.run-history-list .badge.s-partial')] },
      { name: 'trend', hash: '#/projects/p1/trend', anchor: '지난-실행-찾기',
        markers: p => [p.locator('.project-trend table').getByText('실패한 실행').first()] },
      { name: 'checklist', hash: '#/projects/p1/checklist', anchor: '점검-목록',
        markers: p => [p.getByText('코드에서 찾지 못함: 이 이름의 명령이 코드에 없다'), p.getByText('안 됨', { exact: true }).first(), p.getByText('npm install --offline')],
        folded: p => [p.locator('.checklist details')] },
      { name: 'members (viewer)', hash: '#/projects/p6/members', who: 'member', anchor: '구성원과-감사-기록',
        markers: p => [p.getByText('🔒 구성원 목록과 변경은 소유자와 관리 담당(manager)만 할 수 있습니다.')] },
      { name: 'project audit', hash: '#/projects/p1/audit', anchor: '구성원과-감사-기록', markers: p => [p.locator('.panel table, .panel ol, .panel ul').first()] },
      { name: 'project settings', hash: '#/projects/p1/manage', anchor: '이름-바꾸기-보관-삭제',
        markers: p => [p.getByText('삭제하면 되돌릴 수 없습니다. 다음이 모두 지워집니다.'), p.getByRole('button', { name: '영구 삭제' })],
        folded: p => [p.locator('details[data-repository-settings-explain]')] },
      { name: 'admin users', hash: '#/admin', anchor: '사용자-더하기', markers: p => [p.getByText(/관리자 권한으로는 프로젝트를 볼 수 없습니다/), p.getByText('⊘ 비활성').first()] },
      { name: 'admin service', hash: '#/admin/service', anchor: '다른-사람이-분석할-수-있는-것',
        markers: p => [p.getByText(/관리자 권한으로는 프로젝트를 볼 수 없습니다/), p.locator('#switch-others-build-scripts'), p.locator('[data-cert="expiring"]'),
          p.locator('[data-gave-up]'), p.locator('[data-self-recovery] tr[data-outcome="failed"]'), p.locator('[data-recovery-failed-count]')],
        folded: p => [p.locator('details[data-retention-intro]')] },
      { name: 'admin language tool paths', hash: '#/admin/runtimes', anchor: '언어-도구-경로', markers: p => [p.getByLabel('JDK', { exact: true })] },
      { name: 'admin OpenCode', hash: '#/admin/opencode', anchor: '관리자-화면에서-연결하기',
        markers: p => [p.getByText(/플러그인·MCP 서버가 함께 동작합니다/), p.getByText(/시험하지 않은 버전/)] },
      { name: 'admin Git providers', hash: '#/admin/providers', anchor: 'git-공급자와-플랫폼-토큰',
        markers: p => [p.getByText('저장한 토큰 값은 어디에도 보이지 않습니다.'), p.getByText(/^다시 확인은 토큰이 유효한지만 봅니다/), p.getByText(/○ 토큰 없음/).first()] },
      { name: 'admin audit', hash: '#/admin/audit', anchor: '구성원과-감사-기록', markers: p => [p.getByRole('heading', { name: '감사 기록', exact: true })] },
      { name: 'account', hash: '#/account', who: 'member', anchor: '내-비공개-저장소-분석',
        markers: p => [p.getByText('내가 소유한 프로젝트의 소스를 이 토큰으로 읽습니다. 저장한 값은 다시 보이지 않습니다.'), p.getByText(/✗ 거부됨/), p.getByText(/다른 모든 세션이 로그아웃되고/)] },
      { name: 'report static analysis page', hash: '#/projects/p1/runs/run-done', anchor: '이전-방식의-보고서',
        before: async p => { await p.getByRole('tab', { name: /^정적 분석/ }).click(); },
        markers: p => [p.locator('#report-section-static_analysis').getByText(/✕ 실패/).first()] },
      { name: 'report environment page', hash: '#/projects/p1/runs/run-done', anchor: '이전-방식의-보고서',
        before: async p => { await p.getByRole('tab', { name: /^환경/ }).click(); },
        markers: p => [p.locator('#report-section-environment').getByText('✕ 받지 못함')], folded: p => [p.locator('details[data-dependencies-lead]')] },
      { name: 'report structure page', hash: '#/projects/p1/runs/run-done', anchor: '이전-방식의-보고서',
        before: async p => { await p.getByRole('tab', { name: /^구조/ }).click(); },
        markers: p => [p.getByText('기준값을 넘은 측정값입니다.', { exact: true })] },
      { name: 'report gaps page', hash: '#/projects/p1/runs/run-done', anchor: '이전-방식의-보고서',
        before: async p => { await p.getByRole('tab', { name: /^분석 공백/ }).click(); },
        markers: p => [p.getByText('분석하지 못했거나 일부만 분석한 범위입니다.', { exact: true })] },
      { name: 'report finding page', hash: '#/projects/p1/runs/run-done/findings/review_investigate_1', anchor: '이전-방식의-보고서',
        markers: p => [p.getByText('문제 아님 · 보통')] },
      { name: 'pull request run', hash: '#/projects/p1/runs/run-pr', anchor: '이전-방식의-보고서',
        markers: p => [p.getByText(/게시하지 못함 \(GitHub가 요청을 거부함\)/), p.getByText(/변경 파일 3개를 먼저 검토하고/)] },
      { name: 'project list that failed to load, with a failed deletion', hash: '#/projects', anchor: '프로젝트와-source-root', opts: { fail: /^\/api\/v1\/projects$/ },
        markers: p => [p.getByText('삭제하지 못함'), p.getByText(/프로젝트 목록을 불러오지 못했습니다/)] },
      { name: 'run history while loading', hash: '#/projects/p1/runs', anchor: '지난-실행-찾기', opts: { hang: /\/runs$/ },
        markers: p => [p.locator('.skeleton').first()] },
      { name: 'first password', hash: '#/projects', who: 'forced',
        markers: p => [p.getByText(/비밀번호를 정하기 전에는 다른 화면을 쓸 수 없습니다/), p.getByText(/다른 모든 세션이 로그아웃되고/)] },
    ];
    for (const screen of SCREENS) {
      test(`${screen.name}: one help link, markers in view, no sideways scrolling`, async ({ page }) => {
        await open(page, screen.hash, screen.who, screen.opts);
        await screen.before?.(page);
        const help = page.getByRole('link', { name: '사용 안내' }).filter({ visible: true });
        if (screen.anchor) {
          // Retried as a whole: while a report is still loading, the run's own help link is the one
          // in view, and the report's link replaces it once the report is drawn.
          await expect(async () => {
            await expect(help).toHaveCount(1);
            expect(decodeURIComponent((await help.getAttribute('href'))!)).toMatch(new RegExp(`GUIDE\\.md#${screen.anchor}$`));
          }).toPass({ timeout: 10_000 });
        }
        for (const marker of screen.markers(page)) {
          await expect(marker).toBeVisible();
          expect(await unfolded(marker)).toBe(true);
        }
        for (const fold of screen.folded?.(page) ?? []) {
          await expect(fold.locator(':scope > summary')).toBeVisible();
          expect(await fold.evaluate(d => (d as HTMLDetailsElement).open)).toBe(false);
        }
        expect(await sideways(page)).toBeLessThanOrEqual(0);
      });
    }
    // TC-1845: the project's GitHub permissions are asked for by the button alone, and the list reads
    // without a table and without sideways scrolling: every state in view, the reason under it.
    test('project settings: the GitHub permissions after pressing the button', async ({ page }) => {
      const asked: string[] = [];
      page.on('request', r => { if (r.url().endsWith('/github-permissions')) asked.push(r.method()); });
      await open(page, '#/projects/p1/manage');
      const place = page.getByRole('region', { name: 'GitHub 권한' });
      await expect(place.getByRole('button', { name: '권한 확인' })).toBeVisible();
      await expect(place.getByRole('listitem')).toHaveCount(0);
      expect(asked).toEqual([]);
      await place.getByRole('button', { name: '권한 확인' }).click();
      await expect(place.getByRole('listitem')).toHaveCount(6);
      expect(asked).toEqual(['GET']);
      const refused = place.locator('[data-capability="read_pull_requests"]');
      for (const text of ['✗ 없음', 'PR 분석을 요청할 수 없습니다.', /^주는 곳: /]) await expect(refused.getByText(text)).toBeVisible();
      await expect(place.locator('[data-capability="write_pull_request_comments"]').getByText('? 확인할 수 없음')).toBeVisible();
      await expect(place.getByText(/^플랫폼 토큰\(계정 example-platform\)/)).toBeVisible();
      for (const row of await place.getByRole('listitem').all()) expect(await row.evaluate(li => li.scrollWidth - li.clientWidth)).toBeLessThanOrEqual(0);
      expect(await sideways(page)).toBeLessThanOrEqual(0);
    });
    // The long forms share one layout (.form-grid): at desktop width the fields take more than one
    // column and no input or submit button is wider than the input cap; at phone width one column without sideways scrolling.
    // A settings panel's related status sits beside its form (.form-with-side), first in reading order.
    const FORMS: { name: string; hash: string; who?: Who; form: string; before?: (page: Page) => Promise<void> }[] = [
      { name: 'OpenCode connection', hash: '#/admin/opencode', form: 'form.form-grid' },
      { name: 'language tool paths', hash: '#/admin/runtimes', form: 'form.form-grid' },
      { name: 'new user', hash: '#/admin', form: 'form.form-grid' },
      { name: 'password', hash: '#/account', who: 'member', form: 'form.form-grid' },
      { name: 'project registration', hash: '#/projects', form: 'form.form-grid',
        before: async p => { for (const name of ['고급', '프로젝트 등록만 하기']) await p.locator('summary').filter({ hasText: name }).first().click(); } },
      { name: 'project settings', hash: '#/projects/p1/manage', form: '.form-grid' },
      { name: 'analysis choices', hash: '#/projects', form: 'details > .form-grid',
        before: async p => { await p.locator('summary').filter({ hasText: '고급' }).first().click(); } },
    ];
    for (const f of FORMS) {
      test(`${f.name}: the shared form layout`, async ({ page }) => {
        await open(page, f.hash, f.who);
        await f.before?.(page);
        const form = page.locator(f.form).filter({ visible: true }).first();
        await expect(form).toBeVisible();
        const cells = await form.evaluate(el => [...el.children]
          .filter(c => c.matches('.field, .form-cell, fieldset') && (c as HTMLElement).offsetParent !== null)
          .map(c => Math.round(c.getBoundingClientRect().left)));
        expect(cells.length).toBeGreaterThan(1);
        const widest = await form.evaluate(el => Math.max(...[...el.querySelectorAll('.field input:not([type=checkbox]):not([type=radio]), .field select, :scope > button')]
          .filter(i => (i as HTMLElement).offsetParent !== null).map(i => i.getBoundingClientRect().width)));
        const rem = await page.evaluate(() => parseFloat(getComputedStyle(document.documentElement).fontSize));
        if (width >= 1000) {
          expect(new Set(cells).size).toBeGreaterThan(1);
          expect(widest).toBeLessThanOrEqual(32 * rem + 1);
        } else {
          expect(new Set(cells).size).toBe(1);
        }
        expect(await sideways(page)).toBeLessThanOrEqual(0);
      });
    }

    test('the OpenCode status sits beside its form and Tab follows the reading order', async ({ page }) => {
      await open(page, '#/admin/opencode');
      const side = page.locator('.form-with-side').first();
      const [status, form] = [side.locator(':scope > :first-child'), side.locator(':scope > form')];
      const [s, f] = [(await status.boundingBox())!, (await form.boundingBox())!];
      if (width >= 1000) expect(s.x + s.width).toBeLessThanOrEqual(f.x + 1);
      else expect(s.y + s.height).toBeLessThanOrEqual(f.y + 1);
      // Tab from the first field: each next field starts below the row of the last one or, in the
      // same row, to its right.
      await form.locator('input, select, textarea').filter({ visible: true }).first().focus();
      const seen: { top: number; left: number }[] = [];
      for (let i = 0; i < 8; i++) {
        const at = await page.evaluate(() => {
          const a = document.activeElement as HTMLElement | null;
          const cell = a?.closest('form.form-grid') ? a.closest('.field, .form-cell, fieldset') ?? a : null;
          if (!cell) return null;
          const r = cell.getBoundingClientRect();
          return { top: Math.round(r.top + scrollY), left: Math.round(r.left + scrollX) };
        });
        if (!at) break;
        const last = seen[seen.length - 1];
        if (!last || last.top !== at.top || last.left !== at.left) seen.push(at);
        await page.keyboard.press('Tab');
      }
      expect(seen.length).toBeGreaterThan(1);
      for (let i = 1; i < seen.length; i++) {
        const [a, b] = [seen[i - 1], seen[i]];
        expect(b.top > a.top + 2 || (Math.abs(b.top - a.top) <= 2 && b.left > a.left)).toBe(true);
      }
    });

    test('an opened finding keeps its conditions and checks at the width of their column', async ({ page }) => {
      await open(page, '#/projects/p1/runs/run-done/findings/review_investigate_1');
      const item = page.locator('.finding-body dd li').filter({ hasText: 'svc/b' }).first();
      await expect(item).toBeVisible();
      // The text itself, not the item's box: a grid rule from another list once squeezed it to one word a line.
      const lines = await item.evaluate(li => { const r = document.createRange(); r.selectNodeContents(li); return r.getClientRects().length; });
      expect(lines).toBeLessThanOrEqual(2);
      expect(await sideways(page)).toBeLessThanOrEqual(0);
    });
  });
}

// TC-1830: a strip that scrolls sideways keeps the chosen tab in view and has an arrow at the edge with
// more behind it; a strip that shows everything has none.
const arrows = (strip: Locator) => strip.evaluate(el => ['::before', '::after'].map(side => getComputedStyle(el, side).content !== 'none'));
test.describe('strips wider than a phone', () => {
  test.use({ viewport: { width: 390, height: 900 } });
  const inside = (item: Locator) => item.evaluate(el => {
    const a = el.getBoundingClientRect(), b = el.parentElement!.getBoundingClientRect();
    return a.left >= b.left - 1 && a.right <= b.right + 1;
  });
  const STRIPS: { name: string; hash: string; strip: string; chosen: string }[] = [
    { name: 'project tabs', hash: '#/projects/p1/manage', strip: '.tabs', chosen: '[aria-current="page"]' },
    { name: 'administrator tabs', hash: '#/admin/audit', strip: '.tabs', chosen: '[aria-current="page"]' },
    { name: 'report of an earlier form', hash: '#/projects/p1/runs/run-done', strip: '.report-tabs', chosen: '[aria-selected="true"]' },
    { name: 'report', hash: '#/projects/p1/runs/run-staged', strip: '.report-tabs', chosen: '[aria-selected="true"]' },
  ];
  for (const s of STRIPS) {
    test(`${s.name}: the chosen tab is in view and the edges say where more is`, async ({ page }) => {
      await open(page, s.hash);
      const strip = page.locator(s.strip);
      await expect(strip).toBeVisible({ timeout: 15_000 });
      expect(await strip.evaluate(el => el.scrollWidth > el.clientWidth)).toBe(true);
      const last = strip.locator('button').last();
      await last.click();
      expect(await inside(strip.locator(s.chosen))).toBe(true);
      await expect(strip).toHaveAttribute('data-more-before', '');
      await expect(strip).not.toHaveAttribute('data-more-after', '');
      expect(await arrows(strip)).toEqual([true, false]);
      await strip.evaluate(el => { el.scrollLeft = 0; });
      await expect(strip).toHaveAttribute('data-more-after', '');
      await expect(strip).not.toHaveAttribute('data-more-before', '');
      expect(await arrows(strip)).toEqual([false, true]);
    });
  }
  test('an address that opens a tab outside the first screenful shows that tab', async ({ page }) => {
    for (const hash of ['#/projects/p1/manage', '#/admin/audit']) {
      await open(page, hash);
      const chosen = page.locator('.tabs [aria-current="page"]');
      await expect(chosen).toBeVisible();
      await expect.poll(() => inside(chosen)).toBe(true);
    }
  });
});
test('a strip that fits has no arrows', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page, '#/projects/p1/manage');
  const strip = page.locator('.tabs');
  await expect(strip).toBeVisible();
  await expect(strip).not.toHaveAttribute('data-more-before', '');
  await expect(strip).not.toHaveAttribute('data-more-after', '');
  expect(await arrows(strip)).toEqual([false, false]);
});

// TC-1831: on a phone the trend chart opens at the latest runs with its panel names and axis numbers
// in view, stays where the reader is when older runs are added, and a few runs fit without scrolling.
test.describe('the trend chart on a phone', () => {
  test.use({ viewport: { width: 390, height: 900 } });
  const seen = (l: Locator) => l.evaluate(el => {
    const a = el.getBoundingClientRect(), b = el.closest('.trend-chart-box')!.getBoundingClientRect();
    return a.width > 0 && a.left >= b.left - 1 && a.right <= b.right + 1;
  });
  test('opens at the latest run and keeps the place when older runs come', async ({ page }) => {
    await open(page, 'about');
    await stubTrend(page, limit => limit);
    await page.goto('http://codeye.test/#/projects/p1/trend');
    const box = page.locator('.trend-chart-box');
    const points = box.locator('.trend-point .trend-hit');
    await expect(points).toHaveCount(20);
    await expect.poll(() => seen(points.last())).toBe(true);
    expect(await seen(points.first())).toBe(false);
    for (const name of ['먼저 확인할 항목', '새로 생긴 것 · 해결된 것']) expect(await seen(box.getByText(name, { exact: true }))).toBe(true);
    // The reader goes back a few runs; the larger window adds older runs on the left.
    const scroll = box.locator('.trend-scroll');
    await scroll.evaluate(el => { el.scrollLeft -= 200; });
    const left = () => points.last().evaluate(el => el.getBoundingClientRect().left);
    const before = await left();
    await page.getByRole('button', { name: '최근 50개 보기' }).click();
    await expect(points).toHaveCount(50);
    await expect.poll(async () => Math.abs(await left() - before)).toBeLessThan(2);
    expect(await sideways(page)).toBeLessThanOrEqual(0);
  });
  test('a few runs fit the screen', async ({ page }) => {
    await open(page, 'about');
    await stubTrend(page, () => 6);
    await page.goto('http://codeye.test/#/projects/p1/trend');
    const points = page.locator('.trend-chart-box .trend-point .trend-hit');
    await expect(points).toHaveCount(6);
    expect(await page.locator('.trend-scroll').evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0);
    expect(await seen(points.first())).toBe(true);
    expect(await seen(points.last())).toBe(true);
  });
});

// TC-1081: at intermediate widths the account label used to cover the
// last navigation button, even when the page itself did not scroll.
test('account and administration share a line without hiding either button', async ({ page }) => {
  await open(page, '#/projects');
  const admin = page.getByRole('navigation', { name: '주 메뉴' }).getByRole('button', { name: '관리', exact: true });
  const toggle = page.locator('.account-toggle');
  await expect(admin).toBeVisible();
  await page.evaluate(() => document.fonts.ready);
  for (const [width, scale] of [[390, 1], [641, 1], [720, 1], [1440, 1], [768, 2]]) {
    await page.setViewportSize({ width, height: 900 });
    await page.evaluate(z => { document.documentElement.style.zoom = String(z); }, scale);
    const a = (await admin.boundingBox())!;
    const b = (await toggle.boundingBox())!;
    expect(a.x + a.width).toBeLessThanOrEqual(b.x);
    expect(b.x + b.width).toBeLessThanOrEqual(width);
    expect(Math.abs(a.y + a.height / 2 - b.y - b.height / 2)).toBeLessThan(1);
    await admin.click({ trial: true });
    await admin.focus();
    await page.keyboard.press('Tab');
    await expect(toggle).toBeFocused();
    await page.keyboard.press('Enter');
    const panel = page.locator('.account-panel');
    await expect(panel).toBeVisible();
    const box = (await panel.boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(width);
    await page.keyboard.press('Escape');
    await expect(panel).toBeHidden();
    await expect(toggle).toBeFocused();
  }
});

// A focused button can have a visible centre but a clipped name.
test('zoomed navigation exposes the whole focused label in both directions', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 900 });
  await open(page, '#/projects');
  const entries = page.getByRole('navigation', { name: '주 메뉴' }).getByRole('button');
  await expect(entries).toHaveCount(3);
  await page.evaluate(async () => {
    await document.fonts.ready;
    document.documentElement.style.zoom = '2';
  });
  await entries.first().focus();
  for (const key of ['Tab', 'Tab', 'Shift+Tab', 'Shift+Tab']) {
    await page.keyboard.press(key);
    const focused = entries.and(page.locator(':focus'));
    await expect(focused).toHaveCount(1);
    expect(await focused.evaluate(el => {
      const region = el.parentElement!.getBoundingClientRect();
      const range = document.createRange();
      range.selectNodeContents(el);
      const text = range.getBoundingClientRect();
      return Math.max(0, region.left - text.left, text.right - region.right);
    })).toBeLessThan(1);
  }
  await expect(entries.first()).toBeFocused();
});
