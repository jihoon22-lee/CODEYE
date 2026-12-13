import { expect, test, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';

// The service `codeye up` starts, in the browser (scripts/instance_smoke.py): one field to a folder's and a
// repository's report, the improvement hints, a failed run retried, and the tools panel.
// One sign-in (the link works once) is shared by the steps, in order.
const env = process.env;
test.describe.configure({ mode: 'serial' });
test.skip(!env.CODEYE_TEST_START_LINK_FILE, 'codeye up 설치의 로그인 링크로 실행한다');

let page: Page;
test.beforeAll(async ({ browser }) => {
  page = await browser.newPage();
  await page.goto(readFileSync(env.CODEYE_TEST_START_LINK_FILE!, 'utf8').trim());
  await expect(page.getByRole('button', { name: /^내 계정/ })).toBeVisible();
});
test.afterAll(async () => { await page?.close(); });

// The project opens under the name of the folder or repository (its last path segment).
// choose runs between typing the address and starting (the advanced choices).
async function analyze(target: string, choose?: () => Promise<void>) {
  await page.getByRole('navigation', { name: '주 메뉴' }).getByRole('button', { name: '프로젝트', exact: true }).click();
  await page.getByLabel('폴더 경로 또는 Git 주소', { exact: true }).fill(target);
  if (choose) await choose();
  await page.getByRole('button', { name: '분석', exact: true }).click();
  const name = target.replace(/\/+$/, '').split('/').pop()!;
  await expect(page.getByRole('heading', { level: 1, name, exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: '현재 실행', exact: true })).toBeVisible();
}

test('the tools panel lists what was found and how to add the rest', async () => {
  await page.getByRole('button', { name: '도구', exact: true }).click();
  // One table per language group; the go row says the tool was found.
  await expect(page.locator('details[data-group="go"] [data-tool="go"]')).toContainText('찾음');
  // That CODEYE installs no tool is said in the guide section the screen's one help link opens.
  await expect(page.getByRole('link', { name: '사용 안내' })).toHaveAttribute('href', /GUIDE\.md#사용할-수-있는-도구-확인$/);
  await expect(page.getByText('서버 폴더', { exact: true })).toBeVisible();
  await expect(page.getByText(/연결할 수 있는 호스트: github\.com/)).toBeVisible();
});

test('a folder path goes straight to its run, and the report opens with what would make it better', async () => {
  // Allow the report wait plus navigation and the hint check.
  test.setTimeout(180_000);
  await analyze(env.CODEYE_TEST_START_FOLDER!);
  await expect(page.getByRole('article', { name: '분석 보고서' })).toBeVisible({ timeout: 150_000 });
  // An installation without a model directs its administrator to the connection settings.
  // The hints are folded under a line with their count; opened, they name the connection settings.
  const hints = page.getByRole('group', { name: /^더 나은 결과를 얻으려면 · \d+건$/ });
  await expect(hints.locator(':scope > summary')).toBeVisible();
  await expect(hints).toContainText('관리 화면의 OpenCode 연결');
  await hints.locator(':scope > summary').click();
  await expect(hints.locator('li').filter({ hasText: '관리 화면의 OpenCode 연결' }).first()).toBeVisible();
});

test('a GitHub address is analyzed the same way; turning the build scripts on retries it', async () => {
  // Two analyses end to end (the waits below allow 150 s each).
  test.setTimeout(330_000);
  // The owner's Git repository runs build scripts by default (A157); the hint is checked on a
  // registration that turned them off.
  const buildHint = !!env.CODEYE_TEST_START_BUILD_HINT;
  await analyze(env.CODEYE_TEST_START_REPO!, async () => {
    await page.locator('summary').filter({ hasText: /^고급$/ }).click();
    const box = page.getByRole('checkbox', { name: '저장소의 빌드 스크립트 실행' });
    await expect(box).toBeChecked();
    if (buildHint) await box.uncheck();
  });
  await expect(page.getByRole('article', { name: '분석 보고서' })).toBeVisible({ timeout: 150_000 });
  if (!buildHint) return;
  const hints = page.getByRole('group', { name: /^더 나은 결과를 얻으려면 · \d+건$/ });
  await expect(hints.locator(':scope > summary')).toBeVisible();
  await expect(hints).toContainText('저장소의 빌드 스크립트 실행');
  await hints.locator(':scope > summary').click();
  await expect(hints.locator('li').filter({ hasText: '저장소의 빌드 스크립트 실행' }).first()).toBeVisible();
  await hints.getByRole('button', { name: '켜고 다시 시도', exact: true }).click();
  await expect(page.getByText('소스를 다시 받아 새 실행을 시작했습니다.', { exact: true })).toBeVisible();
  await expect(page.getByRole('article', { name: '분석 보고서' })).toBeVisible({ timeout: 150_000 });
  await expect(page.getByRole('group', { name: /^더 나은 결과를 얻으려면/ })).not.toContainText('저장소의 빌드 스크립트 실행');
});

test('a run that could not read its source says why and can be retried', async () => {
  test.setTimeout(240_000);
  await analyze(env.CODEYE_TEST_START_MISSING_REPO!);
  await expect(page.getByText('실패', { exact: true }).first()).toBeVisible({ timeout: 90_000 });
  const retry = page.getByRole('button', { name: '다시 시도', exact: true });
  await retry.click();
  await expect(page.getByText(/같은 입력으로 다시 실행합니다\.|소스를 다시 받아 새 실행을 시작했습니다\./)).toBeVisible();
  await expect(page.getByRole('button', { name: '다시 시도', exact: true })).toBeVisible({ timeout: 90_000 });
});
