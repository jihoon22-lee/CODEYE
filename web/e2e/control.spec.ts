import { readFileSync } from 'node:fs';
import { test, expect } from '@playwright/test';

test('real session, project registration, durable request and cancellation', async ({ page }) => {
  const file = process.env.CODEYE_TEST_LOGIN_FILE;
  if (!file) throw new Error('run scripts/test_postgres.py --web to provide an isolated real server');
  const launch = readFileSync(file, 'utf8').trim();
  const secret = new URL(launch).hash.slice('#launch='.length);
  // The generated fixture token is never printed or saved in traces/screenshots.
  await page.goto(launch);
  await expect(page.getByRole('heading', { name: '프로젝트', exact: true })).toBeVisible();
  expect(new URL(page.url()).hash).toBe('');
  expect(await page.content()).not.toContain(secret);
  await page.reload();
  await expect(page.getByRole('heading', { name: '프로젝트', exact: true })).toBeVisible();
  // The quick-start field leads; the register-only form accepts an absolute path.
  await page.getByText('프로젝트 등록만 하기', { exact: true }).click();
  await page.getByLabel('이름 (선택)', { exact: true }).fill('browser-fixture');
  await page.getByLabel('서버 폴더의 절대 경로').fill(process.env.CODEYE_TEST_SOURCE_PATH!);
  await page.getByRole('button', { name: '프로젝트 등록', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'browser-fixture', exact: true })).toBeVisible();
  const enqueued = page.waitForResponse(r => r.request().method() === 'POST' && /\/projects\/[^/]+\/runs$/.test(new URL(r.url()).pathname));
  await page.getByRole('button', { name: '새로 분석', exact: true }).click();
  await page.getByRole('button', { name: '분석 시작', exact: true }).click();
  const response = await enqueued;
  expect(response.status()).toBe(202);
  const run = await response.json();
  expect(run.status).toBe('queued');
  await expect(page.locator('.run-sentence')).toHaveText('분석 에이전트가 아직 연결되지 않아 시작하지 못했습니다.');
  // Chromium has EventSource, so the panel follows the run's event stream (same origin,
  // session cookie, CSP connect-src 'self') instead of polling.
  await expect(page.getByText('실시간 갱신', { exact: true })).toBeVisible();
  // Stages come from the same server aggregation for detail and list. A queued
  // run has not started source acquisition and has no plan yet.
  const source = page.getByRole('button', { name: '소스 준비 ◷ 대기', exact: true });
  await expect(source).toBeVisible();
  const phases = page.getByRole('list', { name: '분석 단계', exact: true });
  await expect(phases.locator(':scope > li')).toHaveCount(6);
  await phases.locator('summary').filter({ hasText: '빌드·기본 검사' }).press('Enter');
  await expect(page.getByRole('button', { name: '정적 분석 ◷ 대기', exact: true })).toBeVisible();
  await source.focus();
  await page.keyboard.press('Enter');
  await expect(source).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByText('시작 기록 없음', { exact: true }).first()).toBeVisible();
  await page.getByRole('button', { name: '취소 요청', exact: true }).click();
  await page.getByRole('button', { name: '취소 요청 보내기' }).click();
  await expect(page.getByText('취소됨', { exact: true })).toBeVisible();
  await page.reload();
  // The run screen leads back to the list through its breadcrumb; selecting the project there
  // opens its latest run.
  await expect(page.getByRole('navigation', { name: '프로젝트 화면' })).toHaveCount(0);
  await page.getByRole('navigation', { name: '현재 위치' }).getByRole('link', { name: '프로젝트', exact: true }).click();
  await page.getByRole('button', { name: /browser-fixture/ }).click();
  await expect(page.getByText('취소됨', { exact: true })).toBeVisible();
  // After a reload the cancelled run keeps its recorded stages: source never completed.
  await expect(page.getByRole('button', { name: '소스 준비 ■ 취소됨', exact: true })).toBeVisible();
  // The owner manages members and reads the project's audit log from the real server.
  const tabs = page.getByRole('navigation', { name: '프로젝트 화면' });
  await tabs.getByRole('button', { name: '구성원', exact: true }).click();
  const members = page.getByRole('table', { name: '구성원 목록' });
  await expect(members).toContainText('Browser fixture');
  await expect(members).toContainText('🔒 소유자는 바꾸거나 제거할 수 없습니다.');
  await tabs.getByRole('button', { name: '감사 기록', exact: true }).click();
  const audit = page.getByRole('table', { name: '감사 기록(최신순)' });
  await expect(audit).toContainText('프로젝트 등록');
  await expect(audit).toContainText('취소 요청');
  await page.getByLabel('작업').selectOption('project.registered');
  await page.getByRole('button', { name: '적용', exact: true }).click();
  await expect(audit).not.toContainText('취소 요청');
  await expect(audit).toContainText('프로젝트 등록');

  // Every screen has its own address: tabs, Back and Forward, a reload and an address typed in.
  const projectHash = /^#\/projects\/([0-9a-f-]+)\/audit$/.exec(new URL(page.url()).hash);
  expect(projectHash).not.toBeNull();
  const projectId = projectHash![1]!;
  await tabs.getByRole('button', { name: '실행 기록', exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`#/projects/${projectId}/runs$`));
  const history = page.getByRole('region', { name: '실행 기록' });
  await expect(history.locator('.run-history-item')).toHaveCount(1);
  await expect(history.locator('.run-history-item')).toContainText('취소됨');
  await page.goBack();
  await expect(audit).toBeVisible();
  await page.goForward();
  await expect(history).toBeVisible();
  await history.getByRole('link', { name: /^열기/ }).click();
  await expect(page).toHaveURL(new RegExp(`#/projects/${projectId}/runs/${run.id}$`));
  await page.reload();
  await expect(page.getByRole('heading', { name: '현재 실행', exact: true })).toBeVisible();
  await expect(page.getByText('취소됨', { exact: true })).toBeVisible();

  // Rename and archive: the archived project leaves the default list and takes no new run.
  await page.goto(`/#/projects/${projectId}/manage`);
  await page.getByLabel('프로젝트 이름', { exact: true }).fill('browser-renamed');
  await page.getByRole('button', { name: '이름 저장', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'browser-renamed', exact: true })).toBeVisible();
  await page.getByRole('button', { name: '프로젝트 보관', exact: true }).click();
  await expect(page.getByText(/에 보관되었습니다/)).toBeVisible();
  await tabs.getByRole('button', { name: '분석', exact: true }).click();
  await expect(page.getByText('보관된 프로젝트는 새 분석을 시작할 수 없습니다.', { exact: false })).toBeVisible();
  await expect(page.getByRole('button', { name: '새로 분석', exact: true })).toBeDisabled();
  await page.goto('/#/projects');
  const list = page.locator('ul.projects');
  await expect(page.getByRole('heading', { name: '프로젝트', exact: true })).toBeVisible();
  await expect(list.getByText('browser-renamed')).toHaveCount(0);
  await page.getByLabel('보관된 프로젝트', { exact: true }).check();
  await expect(list.getByText('browser-renamed', { exact: true })).toBeVisible();

  // Deletion asks for the exact name; the project goes at once and the server removes its rows in the
  // background, the list showing the deletion until it is complete.
  await page.goto(`/#/projects/${projectId}/manage`);
  const remove = page.getByRole('button', { name: '영구 삭제', exact: true });
  await expect(remove).toBeDisabled();
  await page.getByLabel(/프로젝트 이름 ‘browser-renamed’/).fill('browser-renamed');
  await remove.click();
  await expect(page.getByText('‘browser-renamed’ 프로젝트 삭제를 시작했습니다.', { exact: false })).toBeVisible();
  expect(new URL(page.url()).hash).toBe('#/projects');
  const deletions = page.getByRole('region', { name: '프로젝트 삭제', exact: true });
  await expect(deletions.getByText('삭제 완료', { exact: true })).toBeVisible({ timeout: 30_000 });
  expect((await page.request.get(`/api/v1/runs/${run.id}`)).status()).toBe(404);
  await page.goto(`/#/projects/${projectId}`);
  await expect(page.getByText('이 프로젝트를 찾을 수 없습니다. 삭제되었거나 볼 권한이 없습니다.')).toBeVisible();

  await page.getByRole('button', { name: /^내 계정/ }).click();
  await page.getByRole('button', { name: '로그아웃', exact: true }).click();
  await expect(page.getByRole('heading', { name: '로그인이 필요합니다' })).toBeVisible();
  expect((await page.request.get(`/api/v1/runs/${run.id}`)).status()).toBe(401);
});
