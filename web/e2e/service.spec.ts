import { expect, test, type Browser, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

// Two web accounts use the same installation and its platform source access.
const env = process.env;
const linkFile = env.CODEYE_TEST_SERVICE_LINK_FILE;
const full = env.CODEYE_TEST_SERVICE_FLOW === 'full';
const tls = env.CODEYE_TEST_SERVICE_TLS === '1';
const shots = env.CODEYE_TEST_SCREENSHOTS;
const variant = tls ? 'tls' : 'plain';
test.use({ actionTimeout: 15_000 });

async function shot(page: Page, name: string) {
  if (shots) await page.screenshot({ path: join(shots, `${variant}-${name}.png`), fullPage: true });
}

async function adminTab(page: Page, name: string) {
  await page.getByRole('navigation', { name: '관리 화면' }).getByRole('button', { name, exact: true }).click();
}

async function register(browser: Browser) {
  const context = await browser.newContext({ baseURL: env.CODEYE_TEST_BASE_URL, ignoreHTTPSErrors: tls });
  const page = await context.newPage();
  await page.goto('/');
  await page.getByRole('button', { name: '회원가입', exact: true }).click();
  await page.getByLabel('이메일', { exact: true }).fill('bob@example.test');
  await page.getByLabel('비밀번호', { exact: true }).fill('bob-service-password-42');
  await page.getByRole('button', { name: '가입하기', exact: true }).click();
  await expect(page.getByRole('heading', { name: '프로젝트', exact: true })).toBeVisible();
  return { context, page };
}

test('two people on one codeye up service', async ({ browser }) => {
  test.skip(!linkFile, 'scripts/web_service_smoke.py가 띄운 서비스로 실행한다');
  test.setTimeout(420_000);
  const adminContext = await browser.newContext({ baseURL: env.CODEYE_TEST_BASE_URL, ignoreHTTPSErrors: tls });
  const admin = await adminContext.newPage();
  await admin.goto(readFileSync(linkFile!, 'utf8').trim());
  await expect(admin.getByRole('button', { name: /^내 계정/ })).toBeVisible();
  expect(admin.url()).not.toContain('launch=');
  if (tls) {
    const cookies = await adminContext.cookies();
    expect(cookies.some(c => c.name === '__Host-codeye_session' && c.secure && c.httpOnly)).toBe(true);
  }

  // The address to share is the public origin.
  await admin.getByRole('button', { name: '관리', exact: true }).click();
  await admin.getByRole('navigation', { name: '관리 화면' }).getByRole('button', { name: '서비스', exact: true }).click();
  await expect(admin.locator('#service-address-value')).toContainText(env.CODEYE_TEST_BASE_URL!);

  const { context: bobContext, page: bob } = await register(browser);
  try {
    await expect(bob.locator('#start-target')).toBeVisible();
    // The limit is one visible line with its count; the reason is in the fold under it.
    await expect(bob.locator('#start-unavailable > summary')).toBeVisible();
    await expect(bob.locator('#start-unavailable > summary')).toContainText(/쓸 수 없는 기능 \d+건/);
    await expect(bob.locator('#start-unavailable [data-unavailable="build_scripts"]')).toContainText('관리자가 다른 사용자에게 허용하지 않았습니다');
    await shot(bob, 'second-user-start');
    await bob.locator('#start-target').fill(env.CODEYE_TEST_SERVICE_ROOT!);
    await bob.locator('#start-submit').click();
    await expect(bob.getByRole('heading', { name: '현재 실행', exact: true })).toBeVisible();
    if (!full) return;
    await expect(bob.getByRole('article', { name: '분석 보고서' })).toBeVisible({ timeout: 240_000 });
    await shot(bob, 'second-user-report');

    await adminTab(admin, 'Git 공급자');
    await admin.locator('#add-provider-host').fill('ghe.example.com');
    await admin.locator('#add-provider-submit').click();
    await expect(admin.getByText('ghe.example.com').first()).toBeVisible();
    await adminTab(admin, '서비스');
    await expect(admin.locator('#switch-others-model-review')).toBeChecked();
    await expect(admin.locator('#switch-others-build-scripts')).not.toBeChecked();
    // A controlled box: it turns on once the server accepted the change.
    await admin.locator('#switch-others-build-scripts').click();
    // The saved notice by its words: the copy button of the service address has its own (empty) live region.
    await expect(admin.getByRole('status').filter({ hasText: '저장했습니다' })).toBeVisible();
    await expect(admin.locator('#switch-others-build-scripts')).toBeChecked();
    await shot(admin, 'admin-settings');

    await bob.reload();
    // The start form lives on the project list only; bob is on his run's screen.
    await bob.getByRole('navigation', { name: '주 메뉴' }).getByRole('button', { name: '프로젝트', exact: true }).click();
    await expect(bob.locator('#start-target')).toBeVisible();
    await expect(bob.locator('#start-unavailable [data-unavailable="build_scripts"]')).toHaveCount(0);
    await bob.locator('#start-target').fill(env.CODEYE_TEST_SERVICE_STATE!);
    await bob.locator('#start-submit').click();
    await expect(bob.getByRole('alert').filter({ hasText: 'CODEYE' })).toBeVisible();
    await bob.getByRole('button', { name: '도구', exact: true }).click();
    await expect(bob.getByText('계정 codeye-platform')).toBeVisible();
    await expect(bob.locator('#menu-github')).toHaveCount(0);

    await bob.getByRole('navigation', { name: '주 메뉴' }).getByRole('button', { name: '프로젝트', exact: true }).click();
    await bob.locator('#start-target').fill(env.CODEYE_TEST_SERVICE_PRIVATE_PR!);
    const enqueued = bob.waitForResponse(r => r.request().method() === 'POST' && /\/projects\/[^/]+\/runs$/.test(new URL(r.url()).pathname));
    await bob.locator('#start-submit').click();
    expect((await enqueued).status()).toBe(202);
    await expect(bob.getByRole('article', { name: '분석 보고서' })).toBeVisible({ timeout: 240_000 });

    // TC-481: the platform credential as codeye status sees it, with the start's check, and a re-check
    // (at most once a minute per host, so either the new result or the wait).
    await adminTab(admin, 'Git 공급자');
    const github = admin.getByRole('table', { name: '호스트별 플랫폼 GitHub 인증정보' }).getByRole('row').filter({ hasText: 'github.com' });
    await expect(github).toContainText('✓ 저장됨');
    await expect(github).toContainText('계정 codeye-platform');
    await github.getByRole('button', { name: 'github.com 다시 확인' }).click();
    await expect(github.getByText(/github\.com를 다시 확인했습니다|초 뒤에 다시 확인할 수 있습니다/)).toBeVisible();
    await shot(admin, 'admin-github-credentials');

    // TC-482: disabling bob ends his session; enabled again with the password reset turned off (it is on by
    // default), he signs in with his earlier password. The admin screen opened before bob registered; opening
    // the users tab re-reads the list, so he is there without reloading the page.
    await adminTab(admin, '사용자');
    const bobRow = admin.getByRole('row').filter({ hasText: 'bob@example.test' });
    await bobRow.getByRole('button', { name: /비활성화$/ }).click();
    await bobRow.getByRole('button', { name: '비활성화하기', exact: true }).click();
    await expect(bobRow).toContainText('⊘ 비활성');
    await bobRow.getByRole('button', { name: /다시 사용하게 하기$/ }).click();
    const resetChoice = bobRow.getByRole('checkbox', { name: '비밀번호를 다시 정하게 합니다(권장)' });
    await expect(resetChoice).toBeChecked();
    await resetChoice.uncheck();
    await bobRow.getByRole('button', { name: '다시 사용하게 하기', exact: true }).click();
    await expect(bobRow).toContainText('✓ 활성');
    await bob.reload();
    await expect(bob.getByRole('heading', { name: '로그인이 필요합니다' })).toBeVisible();
    await bob.getByLabel('이메일 또는 사용자 이름', { exact: true }).fill('bob@example.test');
    await bob.getByLabel('비밀번호', { exact: true }).fill('bob-service-password-42');
    await bob.getByRole('button', { name: '로그인', exact: true }).click();
    await expect(bob.getByRole('group', { name: '내 계정' })).toContainText('bob@example.test');

    // TC-480: the link-only first administrator chooses an email and a password and signs in with them.
    const ownerPassword = 'owner-service-password-42';
    await admin.locator('#login-email-prompt').getByRole('button').click();
    await admin.getByLabel('이메일', { exact: true }).fill('owner@example.test');
    await admin.getByLabel('새 비밀번호', { exact: true }).fill(ownerPassword);
    await admin.getByLabel('새 비밀번호 확인').fill(ownerPassword);
    await admin.getByRole('button', { name: '이메일과 비밀번호 저장', exact: true }).click();
    await expect(admin.getByText(/이메일과 비밀번호를 정했습니다/)).toBeVisible();
    await expect(admin.locator('#login-email-prompt')).toHaveCount(0);
    expect(await admin.content()).not.toContain(ownerPassword);
    await admin.getByRole('button', { name: /^내 계정/ }).click();
    await admin.getByRole('button', { name: '로그아웃', exact: true }).click();
    await admin.getByLabel('이메일 또는 사용자 이름', { exact: true }).fill('owner@example.test');
    await admin.getByLabel('비밀번호', { exact: true }).fill(ownerPassword);
    await admin.getByRole('button', { name: '로그인', exact: true }).click();
    await expect(admin.getByRole('group', { name: '내 계정' })).toContainText('★ 관리자');
  } finally {
    await bobContext.close();
    await adminContext.close();
  }
});
