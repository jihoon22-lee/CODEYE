import { expect, test, type Locator } from '@playwright/test';
import { readFileSync } from 'node:fs';

// One finding of a real published report (scripts/node_smoke.py): opened from its link, its link
// and fix request copied, judged a false positive from its card and reopened. The reviews and the
// unchanged report counts are checked again through the API by the smoke script.
const env = process.env;

test('a finding opens from its link, copies its fix request and is judged from its card', async ({ page, context }) => {
  test.skip(!env.CODEYE_TEST_FINDING_LOGIN, 'scripts/node_smoke.py가 게시한 보고서로 실행한다');
  test.setTimeout(80_000);
  const project = env.CODEYE_TEST_FINDING_PROJECT!;
  const run = env.CODEYE_TEST_FINDING_RUN!;
  const id = env.CODEYE_TEST_FINDING_ID!;
  const revision = env.CODEYE_TEST_FINDING_REVISION!;
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await page.goto(readFileSync(env.CODEYE_TEST_FINDING_LOGIN!, 'utf8').trim());
  await expect(page.getByRole('heading', { name: '프로젝트', exact: true })).toBeVisible();

  const route = `/#/projects/${project}/runs/${run}/findings/${encodeURIComponent(id)}`;
  await page.goto(route);
  // The linked card is opened inside its collapsed fold, scrolled to and marked in words.
  const card = page.locator('.report-finding[data-linked]');
  await expect(card).toHaveCount(1);
  await expect(card.locator(`details[data-finding-id="${id}"]`)).toHaveAttribute('open', '');
  await expect(card.getByText('링크한 발견', { exact: true })).toBeVisible();
  await expect(card).toBeInViewport();
  const actions = card.getByRole('group', { name: /^발견 처리:/ });
  const value = (scope: Locator, name: string) => scope.locator('dt', { hasText: name }).locator('xpath=following-sibling::dd[1]');
  const atPublication = `이 보고서(리비전 ${revision}) 게시 시점`;
  await expect(value(actions, atPublication)).toHaveText('열림');
  await expect(value(actions, '현재 프로젝트 판정')).toHaveText('열림');

  // The link is this page's address of the finding; the fix request is built from the report.
  // The local finding has no GitHub repository, so its issue fold says so instead of a button.
  await actions.locator('details.finding-issue > summary').click();
  await expect(actions.getByText(/GitHub 저장소가 아니어서/)).toBeVisible();
  await expect(actions.getByRole('button', { name: /GitHub 이슈 만들기/ })).toHaveCount(0);
  await actions.getByRole('button', { name: /^발견 링크 복사:/ }).click();
  await expect(actions.getByText('발견 링크를 복사했습니다.', { exact: true })).toBeVisible();
  const link = await page.evaluate(() => navigator.clipboard.readText());
  expect(link).toBe(new URL(route, page.url()).href);
  await actions.getByRole('button', { name: /^수정 요청문 복사:/ }).click();
  await expect(actions.getByText(/수정 요청문을 복사했습니다/)).toBeVisible();
  const request = await page.evaluate(() => navigator.clipboard.readText());
  // The server builds it; its link is on the service's public address when one is set.
  for (const line of [`- 발견 ID: ${id}`, '- 링크: ', `/#/projects/${project}/runs/${run}/findings/`, `리비전 ${revision}`, '- 출처 구분: 도구 진단: 정적 분석 도구가 보고한 진단', '## 고친 뒤 확인할 것'])
    expect(request).toContain(line);

  // A false positive with no reason written: the card shows both judgements and stays in view.
  const review = () => page.waitForResponse(r => r.request().method() === 'POST' && new URL(r.url()).pathname === `/api/v1/projects/${project}/finding-reviews`);
  let posted = review();
  await actions.getByRole('button', { name: /^오탐:/ }).click();
  await actions.getByRole('form', { name: '오탐 판정 기록' }).getByRole('button', { name: '판정 기록', exact: true }).click();
  expect((await posted).status()).toBe(201);
  await expect(value(actions, '현재 프로젝트 판정')).toHaveText('오탐');
  await expect(value(actions, atPublication)).toHaveText('열림');
  await expect(actions.getByRole('note')).toContainText('게시 뒤 판정이 바뀌었습니다');
  await expect(card.locator('summary').first()).toContainText('게시 시점 열림 → 현재 오탐');
  await expect(card).toBeInViewport();

  // The link survives a reload; the judgement is the project's now.
  await page.reload();
  await expect(card).toHaveCount(1);
  await expect(value(actions, '현재 프로젝트 판정')).toHaveText('오탐');

  // Reopened by keyboard with a reason, at phone width.
  await page.setViewportSize({ width: 390, height: 844 });
  const reopen = actions.getByRole('button', { name: /^다시 열기:/ });
  await reopen.focus();
  await page.keyboard.press('Enter');
  const form = actions.getByRole('form', { name: '다시 열기 판정 기록' });
  await expect(form.getByLabel('사유(선택)')).toBeFocused();
  await page.keyboard.type('브라우저 시험 재확인');
  posted = review();
  await form.getByRole('button', { name: '판정 기록', exact: true }).press('Enter');
  expect((await posted).status()).toBe(201);
  await expect(value(actions, '현재 프로젝트 판정')).toHaveText('열림');
  const report = page.getByRole('article', { name: '분석 보고서' });
  await expect.poll(() => report.evaluate(element => element.scrollWidth - element.clientWidth)).toBeLessThanOrEqual(1);

  // A finding this revision does not have is named, not ignored.
  await page.goto(`/#/projects/${project}/runs/${run}/findings/fnd_not_in_this_revision`);
  await expect(page.getByRole('alert').filter({ hasText: '링크한 발견(fnd_not_in_this_revision)이 없습니다' })).toBeVisible();
});
