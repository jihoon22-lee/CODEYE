import { expect, test, type Locator, type Page } from '@playwright/test';
import { openStubbed, type Who } from './screenStubs';

// Every screen of the web app, from the built web app (web/dist) with made-up API answers and no service
// (scripts/browser_smoke.py runs it): the project list, a running run, a finished run with its report and
// (TC-1081) the tools, the diagnostic file, the project tabs, the administrator tabs, the account and the
// report's static analysis page, each with one help link. At phone width the page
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

    // Every other screen: one help link to its guide section, no sideways scrolling, and its failure,
    // limit or not-run markers in view while the explanations are in the guide or folded.
    type Screen = { name: string; hash: string; who?: Who; anchor: string; markers: (page: Page) => Locator[]; folded?: (page: Page) => Locator[]; before?: (page: Page) => Promise<void> };
    const SCREENS: Screen[] = [
      { name: 'tools (administrator)', hash: '#/tools', anchor: '사용할-수-있는-도구-확인',
        markers: p => [p.locator('[data-tool="gitleaks"]').getByText('이 검사의 0건은 통과가 아닙니다.'), p.locator('details[data-group="python"] > summary').getByText(/개 중 \d+개 찾음/)],
        folded: p => [p.locator('details[data-add-after]')] },
      { name: 'tools (member)', hash: '#/tools', who: 'member', anchor: '사용할-수-있는-도구-확인',
        markers: p => [p.getByText('도구의 위치와 설치 방법은 관리자에게만 보입니다.'), p.locator('[data-tool="gitleaks"]').getByText('이 검사의 0건은 통과가 아닙니다.')] },
      { name: 'diagnostic file', hash: '#/doctor', anchor: '환경-진단-파일-보기',
        markers: p => [p.getByText('진단 파일에 기록된 환경과 검사마다 확인한 범위를 보여 줍니다.')] },
      { name: 'run history', hash: '#/projects/p1/runs', anchor: '지난-실행-찾기',
        markers: p => [p.locator('.run-history-list .badge.s-failed'), p.locator('.run-history-list .badge.s-skipped'), p.locator('.run-history-list .badge.s-partial')] },
      { name: 'trend', hash: '#/projects/p1/trend', anchor: '지난-실행-찾기',
        markers: p => [p.locator('.project-trend table').getByText('실패한 실행').first()] },
      { name: 'members (viewer)', hash: '#/projects/p6/members', who: 'member', anchor: '구성원과-감사-기록',
        markers: p => [p.getByText('🔒 구성원 목록과 변경은 소유자와 관리 담당(manager)만 할 수 있습니다.')] },
      { name: 'project audit', hash: '#/projects/p1/audit', anchor: '구성원과-감사-기록', markers: p => [p.locator('.panel table, .panel ol, .panel ul').first()] },
      { name: 'project settings', hash: '#/projects/p1/manage', anchor: '이름-바꾸기-보관-삭제',
        markers: p => [p.getByText('삭제하면 되돌릴 수 없습니다. 다음이 모두 지워집니다.'), p.getByRole('button', { name: '영구 삭제' })],
        folded: p => [p.locator('details[data-repository-settings-explain]')] },
      { name: 'admin users', hash: '#/admin', anchor: '사용자-더하기', markers: p => [p.getByText(/관리자 권한으로는 프로젝트를 볼 수 없습니다/), p.getByText('⊘ 비활성').first()] },
      { name: 'admin service', hash: '#/admin/service', anchor: '다른-사람이-분석할-수-있는-것',
        markers: p => [p.getByText(/관리자 권한으로는 프로젝트를 볼 수 없습니다/), p.locator('#switch-others-build-scripts')], folded: p => [p.locator('details[data-retention-intro]')] },
      { name: 'admin language tool paths', hash: '#/admin/runtimes', anchor: '언어-도구-경로', markers: p => [p.getByLabel('JDK', { exact: true })] },
      { name: 'admin OpenCode', hash: '#/admin/opencode', anchor: '관리자-화면에서-연결하기',
        markers: p => [p.getByText(/플러그인·MCP 서버가 함께 동작합니다/), p.getByText(/시험하지 않은 버전/)] },
      { name: 'admin Git providers', hash: '#/admin/providers', anchor: 'git-공급자와-플랫폼-토큰',
        markers: p => [p.getByText('저장한 토큰 값은 어디에도 보이지 않습니다.'), p.getByText(/^다시 확인은 토큰이 유효한지만 봅니다/), p.getByText(/○ 토큰 없음/).first()] },
      { name: 'admin audit', hash: '#/admin/audit', anchor: '구성원과-감사-기록', markers: p => [p.getByRole('heading', { name: '감사 기록', exact: true })] },
      { name: 'account', hash: '#/account', who: 'member', anchor: '내-비공개-저장소-분석',
        markers: p => [p.getByText('내가 소유한 프로젝트의 소스를 이 토큰으로 읽습니다. 저장한 값은 다시 보이지 않습니다.'), p.getByText(/✗ 거부됨/), p.getByText(/다른 모든 세션이 로그아웃되고/)] },
      { name: 'report static analysis page', hash: '#/projects/p1/runs/run-done', anchor: '보고서-읽기',
        before: async p => { await p.getByRole('tab', { name: /^정적 분석/ }).click(); },
        markers: p => [p.locator('#report-section-static_analysis').getByText(/✕ 실패/).first()] },
    ];
    for (const screen of SCREENS) {
      test(`${screen.name}: one help link, markers in view, no sideways scrolling`, async ({ page }) => {
        await open(page, screen.hash, screen.who);
        await screen.before?.(page);
        const help = page.getByRole('link', { name: '사용 안내' }).filter({ visible: true });
        await expect(help).toHaveCount(1);
        expect(decodeURIComponent((await help.getAttribute('href'))!)).toMatch(new RegExp(`GUIDE\\.md#${screen.anchor}$`));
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
  });
}

