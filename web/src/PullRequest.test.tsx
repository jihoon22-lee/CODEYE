// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, screen } from '@testing-library/react';
import { backend, flush, renderApp } from './harness';
import { ko as t } from './locales/ko';
import { parseRunPullRequest, pullRequestOf } from './pullRequest';
import { parseTarget } from './quickStart';
import { PROJECT, apiError, json, runView, type Call } from './test-utils';

beforeEach(() => vi.useFakeTimers());
afterEach(() => { cleanup(); vi.useRealTimers(); });

const SETUP = {
  model: { configured: false, id: null, probe: null },
  git: { available: true, hosts: ['github.com'] },
  readable_folders: ['/home/me'],
  analysis_defaults: { local: { send_source_to_model: true, run_build_scripts: true, fetch_dependencies: true }, git: { send_source_to_model: true, run_build_scripts: false, fetch_dependencies: true } },
  tools: null,
  github: { enabled: true, host: 'github.com', token: true, account: 'octo', source: 'gh', reason: null },
};
const REPO = { ...PROJECT, id: 'p-repo', name: 'widget', can_manage: true, source: { kind: 'git', provider_id: 'gh', repository_url: 'https://github.com/acme/widget' }, analysis: { send_source_to_model: true, run_build_scripts: false, fetch_dependencies: true } };
const PR = {
  number: 7, url: 'https://github.com/acme/widget/pull/7', repository: 'github.com/acme/widget', title: 'Fix', base_ref: 'main', base_sha: 'a'.repeat(40),
  head_ref: 'fix', head_sha: 'b'.repeat(40), head_repository: 'someone/widget', changed_files: 3, resolved_at: '2026-11-20T00:00:00Z',
  comment: { requested: true, state: 'posted', attempts: 1, next_attempt_at: null, reason: null, url: 'https://github.com/acme/widget/pull/7#issuecomment-9', updated_at: '2026-11-20T00:01:00Z' },
};
const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });

function app(over: Record<string, (call: Call) => Response | undefined> = {}) {
  return backend({
    'GET /api/v1/setup': () => json(200, SETUP),
    'GET /api/v1/projects': () => json(200, { items: [], next_cursor: null }),
    'POST /api/v1/projects': () => json(201, REPO),
    'PATCH /api/v1/projects/p-repo/analysis': call => json(200, { ...REPO, analysis: { ...REPO.analysis, ...(call.body as object) } }),
    'POST /api/v1/projects/p-repo/runs': () => json(202, { id: 'run-p', status: 'queued', version: 1, url: '/api/v1/runs/run-p' }),
    'GET /api/v1/runs/run-p': () => json(200, { ...runView({ id: 'run-p', project_id: 'p-repo', status: 'running' }), pull_request: PR }),
    'GET /api/v1/projects/p-repo/schedules': () => json(200, { items: [], can_manage: true }),
    ...over,
  });
}

describe('pull-request addresses', () => {
  it('reads /pull/N (and its tabs) as a pull request of the repository', () => {
    expect(parseTarget('https://github.com/acme/widget/pull/7').target).toEqual({ kind: 'git', url: 'https://github.com/acme/widget', host: 'github.com', branch: null, pullRequest: 7 });
    expect(parseTarget('github.com/acme/widget/pull/12/files').target).toMatchObject({ url: 'https://github.com/acme/widget', pullRequest: 12 });
    expect(pullRequestOf('/acme/widget/pull/0')).toBeNull();
    expect(pullRequestOf('/acme/widget/pulls')).toBeNull();
    expect(parseTarget('https://github.com/acme/widget').target).not.toHaveProperty('pullRequest');
  });

  it('queues a pull-request run with the comment the user turned on and remembers it', async () => {
    const a = renderApp(app());
    await flush();
    type(t.quick.field, 'https://github.com/acme/widget/pull/7');
    const box = screen.getByLabelText(t.pullRequest.commentBox) as HTMLInputElement;
    expect(box.checked).toBe(false);
    fireEvent.click(box);
    fireEvent.change(screen.getByLabelText('댓글의 보고서 링크'), {target: {value: 'omit'}});
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    const created = a.calls.find(c => c.method === 'POST' && c.url === '/api/v1/projects')!;
    expect(created.body).toMatchObject({ source: { kind: 'git', repository_url: 'https://github.com/acme/widget' } });
    expect(a.calls.find(c => c.method === 'PATCH')!.body).toEqual({ comment_on_pull_request: true, omit_comment_report_link: true });
    const run = a.calls.find(c => c.method === 'POST' && c.url === '/api/v1/projects/p-repo/runs')!;
    expect(run.body).toEqual({ profile: 'stages', source_policy: 'latest_at_acquire', scope: { kind: 'full' }, pull_request: { number: 7, comment: true } });
    // The run shows its pull request and comment state.
    expect(screen.getByText(t.pullRequest.line(7, 'acme/widget'))).toBeTruthy();
    expect(screen.getByText(t.pullRequest.commentStates.posted!, { exact: false })).toBeTruthy();
  });

  it('leaves the comment to the project when untouched and shows GitHub refusals', async () => {
    const a = renderApp(app({ 'POST /api/v1/projects/p-repo/runs': () => apiError(422, 'PULL_REQUEST_NOT_FOUND') }));
    await flush();
    type(t.quick.field, 'https://github.com/acme/widget/pull/8');
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    const run = a.calls.find(c => c.method === 'POST' && c.url === '/api/v1/projects/p-repo/runs')!;
    expect(run.body).toMatchObject({ pull_request: { number: 8 } });
    expect((run.body as { pull_request: object }).pull_request).not.toHaveProperty('comment');
    expect(a.calls.some(c => c.url.endsWith('/analysis'))).toBe(false);
    expect(screen.getByText(t.pullRequest.errors.PULL_REQUEST_NOT_FOUND!, { exact: false })).toBeTruthy();
  });

  it('remembers the line-comment choice with the comment and leaves it to the project by default', async () => {
    const a = renderApp(app());
    await flush();
    type(t.quick.field, 'https://github.com/acme/widget/pull/7');
    fireEvent.click(screen.getByLabelText(t.pullRequest.commentBox));
    expect((screen.getByLabelText(t.pullRequest.inlineLabel) as HTMLSelectElement).value).toBe('project');
    fireEvent.change(screen.getByLabelText(t.pullRequest.inlineLabel), { target: { value: 'off' } });
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    expect(a.calls.find(c => c.method === 'PATCH')!.body).toEqual({ comment_on_pull_request: true, inline_comment_limit: 0 });
  });

  // TC-1882: a choice the project already has is not sent again.
  it('sends only the pull-request choices the project does not have yet', async () => {
    const a = renderApp(app({ 'POST /api/v1/projects': () => json(200, { ...REPO, analysis: { ...REPO.analysis, comment_on_pull_request: true } }) }));
    await flush();
    type(t.quick.field, 'https://github.com/acme/widget/pull/7');
    fireEvent.click(screen.getByLabelText(t.pullRequest.commentBox));
    fireEvent.change(screen.getByLabelText(t.pullRequest.inlineLabel), { target: { value: 'off' } });
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    expect(a.calls.filter(c => c.method === 'PATCH').map(c => c.body)).toEqual([{ inline_comment_limit: 0 }]);
    expect(a.calls.find(c => c.url === '/api/v1/projects/p-repo/runs')!.body).toMatchObject({ pull_request: { number: 7, comment: true } });
  });

  it('shows what the line comments came to, with the reason and the review', async () => {
    const inline = { state: 'partial', limit: 10, posted: 2, already_posted: 1, outside_changes: 3, over_limit: 0, not_posted: 1, reason: 'review_rejected', review_url: 'https://github.com/acme/widget/pull/7#pullrequestreview-5' };
    renderApp(app({ 'GET /api/v1/runs/run-p': () => json(200, { ...runView({ id: 'run-p', project_id: 'p-repo', status: 'completed' }), pull_request: { ...PR, comment: { ...PR.comment, inline } } }) }));
    await flush();
    type(t.quick.field, 'https://github.com/acme/widget/pull/7');
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    const line = document.querySelector('[data-inline-state="partial"]')!;
    expect(line.textContent).toContain(t.pullRequest.inlineStates.partial!);
    expect(line.textContent).toContain(t.pullRequest.inlineCounts(2, 1, 4));
    expect(line.textContent).toContain(t.pullRequest.inlineReasons.review_rejected!);
    expect((screen.getByText(t.pullRequest.openReview) as HTMLAnchorElement).href).toBe(inline.review_url);
  });

  it('shows a result comment that is up while its line comments wait', async () => {
    const inline = { state: 'pending', limit: 10, posted: 0, already_posted: 0, outside_changes: 0, over_limit: 0, not_posted: 2, reason: 'github_rate_limited', review_url: null };
    const comment = { ...PR.comment, state: 'pending', url: 'https://github.com/acme/widget/pull/7#issuecomment-88', inline };
    renderApp(app({ 'GET /api/v1/runs/run-p': () => json(200, { ...runView({ id: 'run-p', project_id: 'p-repo', status: 'completed' }), pull_request: { ...PR, comment } }) }));
    await flush();
    type(t.quick.field, 'https://github.com/acme/widget/pull/7');
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    expect(screen.getByText(t.pullRequest.commentPostedLinesPending, { exact: false })).toBeTruthy();
    expect((screen.getByText(t.pullRequest.openComment) as HTMLAnchorElement).href).toBe(comment.url);
    expect(document.querySelector('[data-inline-state="pending"]')!.textContent).toContain(t.pullRequest.inlineReasons.github_rate_limited!);
  });

  it('says in words why the result comment failed, and shows a reason it does not know as it is', async () => {
    for (const [reason, shown] of [['github_forbidden', t.pullRequest.inlineReasons.github_forbidden!], ['github_token_missing', t.pullRequest.inlineReasons.github_token_missing!], ['something_new', 'something_new']]) {
      const comment = { ...PR.comment, state: 'failed', url: null, reason, inline: null };
      renderApp(app({ 'GET /api/v1/runs/run-p': () => json(200, { ...runView({ id: 'run-p', project_id: 'p-repo', status: 'completed' }), pull_request: { ...PR, comment } }) }));
      await flush();
      type(t.quick.field, 'https://github.com/acme/widget/pull/7');
      fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
      await flush();
      const line = screen.getByText(t.pullRequest.commentStates.failed!, { exact: false });
      expect(line.textContent).toContain(`(${shown})`);
      cleanup();
    }
  });

  it('says nothing of line comments before an attempt reached them, and no counts when off', async () => {
    renderApp(app({ 'GET /api/v1/runs/run-p': () => json(200, { ...runView({ id: 'run-p', project_id: 'p-repo', status: 'running' }), pull_request: { ...PR, comment: { ...PR.comment, inline: null } } }) }));
    await flush();
    type(t.quick.field, 'https://github.com/acme/widget/pull/7');
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    expect(document.querySelector('[data-inline-state]')).toBeNull();
    expect(parseRunPullRequest({ ...PR, comment: { ...PR.comment, inline: { state: 'off', limit: 0, posted: 0, already_posted: 0, outside_changes: 0, over_limit: 0, not_posted: 0, reason: null, review_url: 'javascript:alert(1)' } } }).comment.inline)
      .toMatchObject({ state: 'off', review_url: null });
  });

  it('previews the comment of a reported run without posting', async () => {
    const reported = { ...runView({ id: 'run-p', project_id: 'p-repo', status: 'completed' }), report: { revision: 1, status: 'completed', sha256: 'c'.repeat(64), url: '/api/v1/runs/run-p/report?revision=1' }, pull_request: PR };
    const a = renderApp(app({
      'GET /api/v1/runs/run-p': () => json(200, reported),
      'GET /api/v1/runs/run-p/report': () => apiError(404, 'NOT_FOUND'),
      'GET /api/v1/runs/run-p/pull-request-comment': () => json(200, { run_id: 'run-p', report_revision: 1, format: 'markdown', body: '### CODEYE 분석 결과\n- 분석한 head', head_sha: PR.head_sha, current_head_sha: 'd'.repeat(40), head_moved: true, comment: PR.comment }),
    }));
    await flush();
    type(t.quick.field, 'https://github.com/acme/widget/pull/7');
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    fireEvent.click(screen.getByRole('button', { name: t.pullRequest.preview }));
    await flush();
    expect(screen.getByLabelText(t.pullRequest.preview).textContent).toContain('CODEYE 분석 결과');
    expect(screen.getByText(t.pullRequest.headMoved('ddddddd'), { exact: false })).toBeTruthy();
    expect(a.calls.filter(c => c.url.includes('pull-request-comment')).every(c => c.method === 'GET')).toBe(true);
  });
});
