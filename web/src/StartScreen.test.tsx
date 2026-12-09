// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, screen, within } from '@testing-library/react';
import sectioned from '../../examples/report.json';
import { backend, flush, renderApp } from './harness';
import { ko as t } from './locales/ko';
import { runProgressKo as rp } from './locales/run-progress-ko';
import { PROJECT, SESSION, apiError, inView, json, runView, type Call } from './test-utils';

beforeEach(() => vi.useFakeTimers());
afterEach(() => { cleanup(); vi.useRealTimers(); });

const SETUP = {
  is_admin: true,
  service_origin: null,
  model: { configured: false, id: null, probe: null },
  git: { available: true, hosts: ['github.com'] },
  readable_folders: ['/home/me'],
  analysis_defaults: { local: { send_source_to_model: true, run_build_scripts: true }, git: { send_source_to_model: true, run_build_scripts: false } },
  tools: {
    schema_version: '0.1', detected_at: '2026-11-19T01:00:00Z', python_both_type_checkers: false,
    tools: [
      { name: 'go', status: 'found', version: '1.27.4', path: '/usr/local/go/bin/go', version_tested: true },
      { name: 'cppcheck', status: 'not_found', version_tested: false, hint: 'apt install cppcheck' },
    ],
  },
  github: { enabled: true, host: 'github.com', token: false, account: null, source: null, reason: null },
  offline: false,
};
// What a user who is not an administrator gets by default: no folder, no build scripts.
const MEMBER_SETUP = {
  ...SETUP, is_admin: false, readable_folders: [], tools: null,
  analysis_defaults: { local: { send_source_to_model: true, run_build_scripts: false }, git: { send_source_to_model: true, run_build_scripts: false } },
  available: {
    git_url: { available: true, reason: null }, local_path: { available: true, reason: null },
    pull_requests: { available: true, reason: null },
    model_review: { available: true, reason: null }, build_scripts: { available: false, reason: 'not_offered' },
    fetch_dependencies: { available: true, reason: null },
  },
};
// SETUP above and the projects below leave fetch_dependencies out, as older servers do: it reads as on.
const ANALYSIS_ON = { send_source_to_model: true, run_build_scripts: true };
const FOLDER = { ...PROJECT, id: 'p-folder', name: 'app', source: { kind: 'local', source_root_id: 'root1', relative_path: 'app' }, analysis: ANALYSIS_ON };
const REPO = { ...PROJECT, id: 'p-repo', name: 'r', source: { kind: 'git', provider_id: 'gh', repository_url: 'https://github.com/o/r' }, analysis: { send_source_to_model: true, run_build_scripts: false } };
const ack = (id: string, status = 'queued') => json(202, { id, status, version: 1, url: `/api/v1/runs/${id}` });
const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });

// A published partial report whose gaps are a missing tool, no model and a Rust check that needs the build scripts.
function report(runId: string) {
  const doc = structuredClone(sectioned) as Record<string, any>;
  doc.demo = false;
  doc.run_id = runId;
  doc.gaps = [
    { section: 'static_analysis', code: 'task_unsupported', subject: 'cargo-check.m01', detail: 'repository_code_not_allowed' },
    { section: 'static_analysis', code: 'task_unsupported', subject: 'cppcheck', detail: 'tool_not_configured' },
    { section: 'code_review', code: 'role_not_succeeded', subject: 'review.interpret', detail: 'model_not_configured' },
  ];
  doc.overview.sections.find((s: { key: string }) => s.key === 'gaps').counts.gaps = 3;
  return doc;
}

function service(over: Record<string, (call: Call) => Response | undefined> = {}) {
  return backend({
    'GET /api/v1/setup': () => json(200, SETUP),
    'GET /api/v1/projects': () => json(200, { items: [], next_cursor: null }),
    'POST /api/v1/projects': call => json(201, (call.body as { local_path?: string }).local_path ? FOLDER : REPO),
    'POST /api/v1/projects/p-folder/runs': () => ack('run-f'),
    'POST /api/v1/projects/p-repo/runs': () => ack('run-r'),
    'GET /api/v1/runs/run-f': () => json(200, runView({ id: 'run-f', project_id: 'p-folder', status: 'running' })),
    'GET /api/v1/projects/p-folder/schedules': () => json(200, { items: [], can_manage: true }),
    'GET /api/v1/projects/p-repo/schedules': () => json(200, { items: [], can_manage: true }),
    ...over,
  });
}

describe('the start screen', () => {
  it('requests existing tests for a folder when repository execution is enabled', async () => {
    const app = renderApp(service());
    await flush();
    type(t.quick.field, '/home/me/app');
    const tests = screen.getByLabelText<HTMLInputElement>(t.quick.withTests);
    expect(tests.disabled).toBe(false);
    fireEvent.click(tests);
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    expect(app.calls.find(c => c.method === 'POST' && c.url.endsWith('/runs'))?.body).toMatchObject({ profile: 'with-tests' });
  });

  it('analyzes a folder from one field and opens its run', async () => {
    const app = renderApp(service());
    await flush();
    // The root form is folded away.
    expect((screen.getByLabelText(t.projects.localPath).closest('details') as HTMLDetailsElement).open).toBe(false);
    type(t.quick.field, '/home/me/app');
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    const created = app.calls.find(c => c.method === 'POST' && c.url === '/api/v1/projects')!;
    expect(created.body).toEqual({ local_path: '/home/me/app', analysis: { ...ANALYSIS_ON, fetch_dependencies: true }, open_existing: true });
    expect(app.calls.some(c => c.method === 'POST' && c.url === '/api/v1/projects/p-folder/runs')).toBe(true);
    expect(screen.getByRole('heading', { level: 1, name: 'app' })).toBeTruthy();
    expect(screen.getByText(t.runs.statusLabels.running!)).toBeTruthy();
  });

  it('takes a GitHub /tree/ address with its branch and the repository defaults, and shows a refused host', async () => {
    const app = renderApp(service());
    await flush();
    type(t.quick.field, 'https://gitlab.com/o/r');
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    expect(screen.getByRole('alert').textContent).toBe(t.quick.validation.hostNotAllowed('gitlab.com'));
    type(t.quick.field, 'https://github.com/o/r/tree/dev');
    expect((screen.getByLabelText(t.quick.branch) as HTMLInputElement).value).toBe('dev');
    expect((screen.getByLabelText(t.quick.runBuildScripts) as HTMLInputElement).checked).toBe(false);
    expect((screen.getByLabelText(t.quick.sendSource) as HTMLInputElement).checked).toBe(true);
    expect((screen.getByLabelText(t.quick.fetchDependencies) as HTMLInputElement).checked).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    const created = app.calls.find(c => c.method === 'POST' && c.url === '/api/v1/projects')!;
    expect(created.body).toEqual({ source: { kind: 'git', provider_id: 'gh', repository_url: 'https://github.com/o/r', branch: 'dev' }, analysis: { send_source_to_model: true, run_build_scripts: false, fetch_dependencies: true }, open_existing: true });
  });

  it('sends the dependency choice the user turned off', async () => {
    const current = { ...SETUP, analysis_defaults: { local: { ...ANALYSIS_ON, fetch_dependencies: true }, git: { send_source_to_model: true, run_build_scripts: false, fetch_dependencies: true } } };
    const app = renderApp(service({ 'GET /api/v1/setup': () => json(200, current) }));
    await flush();
    type(t.quick.field, '/home/me/app');
    const box = screen.getByLabelText(t.quick.fetchDependencies) as HTMLInputElement;
    expect(box.checked).toBe(true);
    fireEvent.click(box);
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    const created = app.calls.find(c => c.method === 'POST' && c.url === '/api/v1/projects')!;
    expect(created.body).toEqual({ local_path: '/home/me/app', analysis: { ...ANALYSIS_ON, fetch_dependencies: false }, open_existing: true });
  });

  it('submits a readable path without a per-user folder grant', async () => {
    const app = renderApp(service({ 'GET /api/v1/setup': () => json(200, MEMBER_SETUP) }));
    await flush();
    expect(document.getElementById('start-unavailable')!.textContent).toContain(t.quick.reasons.not_offered);
    type(t.quick.field, '/srv/team/app');
    const box = screen.getByLabelText(t.quick.runBuildScripts) as HTMLInputElement;
    expect(box.checked).toBe(false);
    expect(box.disabled).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    expect(app.calls.find(c => c.method === 'POST' && c.url === '/api/v1/projects')!.body).toMatchObject({ local_path: '/srv/team/app', analysis: { run_build_scripts: false } });
  });

  it('explains when the service account cannot read a path', async () => {
    renderApp(service({ 'POST /api/v1/projects': () => apiError(422, 'FOLDER_NOT_READABLE', 'permission denied') }));
    await flush();
    type(t.quick.field, '/opt/elsewhere');
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    expect(screen.getByRole('alert').textContent).toContain(t.errors.codes.FOLDER_NOT_READABLE);
  });

  it('opens the run still going for a folder registered before instead of requesting another', async () => {
    const going = { ...FOLDER, activity: { stages: [], last_event_at: null, checked_at: null, detail: 'recorded', run: { id: 'run-f', status: 'running', requested_at: '2026-11-19T01:00:00Z' }, other_active_runs: 0, last_report: null } };
    const app = renderApp(service({ 'POST /api/v1/projects': () => json(200, going) }));
    await flush();
    type(t.quick.field, '/home/me/app');
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    expect(app.calls.some(c => c.method === 'POST' && c.url === '/api/v1/projects/p-folder/runs')).toBe(false);
    expect(screen.getByText(t.runs.statusLabels.running!)).toBeTruthy();
  });

  it('names the folder that holds CODEYE data', async () => {
    renderApp(service({ 'POST /api/v1/projects': () => apiError(422, 'FOLDER_HOLDS_CODEYE_DATA', 'the folder /home/me contains CODEYE\'s data directory /home/me/.local/state/codeye (database password, model key); pick a subfolder that holds the project instead') }));
    await flush();
    type(t.quick.field, '/home/me');
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    const alert = screen.getByRole('alert');
    expect(alert.textContent).toContain(t.errors.codes.FOLDER_HOLDS_CODEYE_DATA!);
    expect(alert.textContent).toContain('/home/me/.local/state/codeye');
  });
});

describe('retry, report and hints', () => {
  it('retries a failed run and follows the new run', async () => {
    const app = renderApp(service({
      'GET /api/v1/runs/run-f': () => json(200, runView({ id: 'run-f', project_id: 'p-folder', status: 'failed', version: 3 }, { stages: undefined, detail: 'recorded', stages_list: undefined })),
      'POST /api/v1/runs/run-f/retry': () => json(202, { id: 'run-n', status: 'queued', version: 1, url: '/api/v1/runs/run-n', retry: 'new_run' }),
      'GET /api/v1/runs/run-n': () => json(200, runView({ id: 'run-n', project_id: 'p-folder', status: 'queued' })),
    }));
    await flush();
    type(t.quick.field, '/home/me/app');
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    fireEvent.click(screen.getByRole('button', { name: t.runs.retry }));
    await flush();
    expect(app.calls.some(c => c.method === 'POST' && c.url === '/api/v1/runs/run-f/retry')).toBe(true);
    expect(screen.getByText(t.runs.retried('new_run'))).toBeTruthy();
    expect(screen.getByText('run-n')).toBeTruthy();
    expect(screen.queryByRole('button', { name: t.runs.retry })).toBeNull();
  });

  it('a recovery_required run runs again only after the user checks that no process is left', async () => {
    const app = renderApp(service({
      'GET /api/v1/runs/run-f': () => json(200, runView({ id: 'run-f', project_id: 'p-folder', status: 'recovery_required', version: 4, raw_evidence_removed_at: '2026-11-19T01:00:00Z' })),
      'POST /api/v1/runs/run-f/recover': () => json(202, { id: 'run-n', status: 'queued', version: 1, url: '/api/v1/runs/run-n', retry: 'new_run', attempt_id: 'a1', epoch: 1 }),
      'GET /api/v1/runs/run-n': () => json(200, runView({ id: 'run-n', project_id: 'p-folder', status: 'queued' })),
    }));
    await flush();
    type(t.quick.field, '/home/me/app');
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    expect(screen.getByText(rp.recovery.title)).toBeTruthy();
    expect(screen.getByRole('note').textContent).toContain('원시 증거가 삭제됨');
    // No cancel for a run that needs recovery; the button waits for the check box.
    expect(screen.queryByRole('button', { name: t.runs.cancel })).toBeNull();
    const recover = screen.getByRole('button', { name: t.runs.recover }) as HTMLButtonElement;
    expect(recover.disabled).toBe(true);
    fireEvent.click(screen.getByLabelText(rp.recovery.check));
    fireEvent.click(recover);
    await flush();
    const call = app.calls.find(c => c.method === 'POST' && c.url === '/api/v1/runs/run-f/recover');
    expect(call?.body).toEqual({ cleanup_confirmed: true });
    expect(screen.getByText(t.runs.recovered('new_run'))).toBeTruthy();
    expect(screen.getByText('run-n')).toBeTruthy();
  });

  it('opens the published report by itself and lists what would make it better, turning the build scripts on with a retry', async () => {
    const app = renderApp(service({
      'GET /api/v1/runs/run-r': () => json(200, runView({ id: 'run-r', project_id: 'p-repo', status: 'partial', version: 4, report: { revision: 1 } })),
      'GET /api/v1/runs/run-r/report': () => json(200, report('run-r')),
      'PUT /api/v1/projects/p-repo/analysis': call => json(200, { ...REPO, revision: 2, analysis: call.body }),
      'POST /api/v1/runs/run-r/retry': () => json(202, { id: 'run-r2', status: 'queued', version: 1, url: '/api/v1/runs/run-r2', retry: 'new_run' }),
      'GET /api/v1/runs/run-r2': () => json(200, runView({ id: 'run-r2', project_id: 'p-repo', status: 'queued' })),
    }));
    await flush();
    type(t.quick.field, 'https://github.com/o/r');
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush(10);
    expect(screen.getByRole('article', { name: '분석 보고서' })).toBeTruthy();
    const hints = screen.getByText(new RegExp(`^${t.improve.title}`)).closest('details')!;
    hints.open = true;
    const items = within(hints).getAllByRole('listitem').map(li => li.textContent);
    expect(items[0]).toContain(t.improve.tool('cppcheck', 'apt install cppcheck'));
    expect(items[1]).toContain(t.improve.model);
    expect(items[2]).toContain(t.improve.buildScriptsCrates('cargo-check'));
    fireEvent.click(within(hints).getByRole('button', { name: t.improve.buildScriptsAction }));
    await flush();
    const put = app.calls.find(c => c.method === 'PUT')!;
    expect(put.url).toBe('/api/v1/projects/p-repo/analysis');
    expect(put.body).toEqual({ send_source_to_model: true, run_build_scripts: true, fetch_dependencies: true });
    expect(app.calls.some(c => c.method === 'POST' && c.url === '/api/v1/runs/run-r/retry')).toBe(true);
    expect(screen.getByText('run-r2')).toBeTruthy();
  });

  it('turns dependency fetching on with a retry when an analyzer could not resolve the imports', async () => {
    const repo = { ...REPO, analysis: { send_source_to_model: true, run_build_scripts: false, fetch_dependencies: false } };
    const doc = report('run-r');
    doc.gaps = [{ section: 'environment', code: 'dependencies_not_fetched', subject: 'go-vet', detail: 'dependency_unavailable' }];
    doc.overview.sections.find((s: { key: string }) => s.key === 'gaps').counts.gaps = 1;
    const app = renderApp(service({
      'POST /api/v1/projects': () => json(201, repo),
      'GET /api/v1/runs/run-r': () => json(200, runView({ id: 'run-r', project_id: 'p-repo', status: 'partial', version: 4, report: { revision: 1 } })),
      'GET /api/v1/runs/run-r/report': () => json(200, doc),
      'PUT /api/v1/projects/p-repo/analysis': call => json(200, { ...repo, revision: 2, analysis: call.body }),
      'POST /api/v1/runs/run-r/retry': () => json(202, { id: 'run-r2', status: 'queued', version: 1, url: '/api/v1/runs/run-r2', retry: 'new_run' }),
      'GET /api/v1/runs/run-r2': () => json(200, runView({ id: 'run-r2', project_id: 'p-repo', status: 'queued' })),
    }));
    await flush();
    type(t.quick.field, 'https://github.com/o/r');
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush(10);
    const hints = screen.getByText(new RegExp(`^${t.improve.title}`)).closest('details')!;
    hints.open = true;
    expect(within(hints).getByText(t.improve.fetchDependencies('go-vet'))).toBeTruthy();
    fireEvent.click(within(hints).getByRole('button', { name: t.improve.fetchDependenciesAction }));
    await flush();
    const put = app.calls.find(c => c.method === 'PUT')!;
    expect(put.body).toEqual({ send_source_to_model: true, run_build_scripts: false, fetch_dependencies: true });
    expect(app.calls.some(c => c.method === 'POST' && c.url === '/api/v1/runs/run-r/retry')).toBe(true);
  });
});

describe('tools panel', () => {
  it('shows the tools found and how to add a missing one, with the model and Git', async () => {
    renderApp(service());
    await flush();
    fireEvent.click(screen.getByRole('button', { name: t.nav.doctor }));
    await flush();
    // One table per language group (ToolsView.test.tsx covers the grouping).
    const go = document.querySelector('[data-tool="go"]')!.textContent;
    // Each tool's row is headed by the tool's name.
    expect(within(document.querySelector<HTMLElement>('[data-tool="go"]')!).getByRole('rowheader').textContent).toBe('go');
    const cppcheck = document.querySelector('[data-tool="cppcheck"]')!.textContent;
    expect(go).toContain(t.tools.statuses.found!);
    expect(cppcheck).toContain(t.tools.statuses.not_found!);
    expect(cppcheck).toContain('apt install cppcheck');
    expect(screen.getByText(t.tools.modelNone)).toBeTruthy();
    expect(screen.getByText(t.tools.gitOn('github.com'))).toBeTruthy();
    expect(screen.getByText(t.tools.foldersNote)).toBeTruthy();
  });

  it('hides the tool hints from a user who is not an administrator', async () => {
    const member = { ...SETUP, is_admin: false, tools: { ...SETUP.tools, tools: [{ name: 'cppcheck', status: 'not_found', version_tested: false }] } };
    renderApp(service({ 'GET /api/v1/setup': () => json(200, member) }));
    await flush();
    fireEvent.click(screen.getByRole('button', { name: t.nav.doctor }));
    await flush();
    expect(screen.getByText(t.tools.pathsAdminOnly)).toBeTruthy();
    expect(screen.queryByText(t.tools.addAfter)).toBeNull();
  });

  it('shows members overall model availability and gives only administrators the OpenCode shortcut', async () => {
    const title = t.accounts.admin.tabs.opencode;
    const model = { configured: true, id: 'local/internal', probe: 'verified' };
    let admin = false;
    const { calls } = renderApp(service({
      'GET /api/v1/session': () => json(200, { ...SESSION, is_admin: admin }),
      'GET /api/v1/setup': () => json(200, { ...SETUP, is_admin: admin, model }),
    }));
    await flush();
    fireEvent.click(screen.getByRole('button', { name: t.nav.doctor }));
    await flush();
    expect(screen.getByText(t.tools.modelAvailable)).toBeTruthy();
    expect(screen.queryByText(/local\/internal/)).toBeNull();
    expect(screen.queryByRole('button', { name: title })).toBeNull();
    expect(calls.some(c => c.url.includes('/admin/opencode'))).toBe(false);

    cleanup();
    admin = true;
    renderApp(service({
      'GET /api/v1/session': () => json(200, { ...SESSION, is_admin: admin }),
      'GET /api/v1/setup': () => json(200, { ...SETUP, is_admin: admin, model }),
      'GET /api/v1/admin/opencode': () => json(200, { editable: true, executable: '', config_file: '', credential_file: '', model: '', configured: true, effective_model: model.id, probe: model.probe }),
    }));
    await flush();
    fireEvent.click(screen.getByRole('button', { name: t.nav.doctor }));
    await flush();
    fireEvent.click(screen.getByRole('button', { name: title }));
    await flush();
    expect(screen.getByRole('heading', { name: title })).toBeTruthy();
    expect(screen.getByLabelText(t.accounts.admin.opencode.fields.executable.label)).toBeTruthy();
  });

  it('keeps the doctor file view on a controller that recorded no setup', async () => {
    renderApp(backend({ 'GET /api/v1/setup': () => json(200, { ...SETUP, model: null, git: null, tools: null, readable_folders: [] }) }));
    await flush();
    fireEvent.click(screen.getByRole('button', { name: t.nav.doctor }));
    await flush();
    expect(screen.getByLabelText(t.open)).toBeTruthy();
  });
});

describe('the project list folds its guidance and keeps its limits in view', () => {
  const stage = (key: string, state: string, reasons: string[] = []) => ({ key, state, planned: 1, finished: 1, succeeded: state === 'succeeded' ? 1 : 0,
    counts: state === 'failed' ? { failed: 1 } : {}, reasons, started_at: null, finished_at: null });
  const FAILED = { ...REPO, activity: { run: { id: 'r1', status: 'partial', requested_at: '2026-12-01T00:00:00Z' }, other_active_runs: 0, detail: 'recorded',
    stages: [stage('source', 'succeeded'), stage('documents', 'skipped', ['no_documents']), stage('build', 'failed', ['toolchain_unavailable']), stage('static_analysis', 'partial')],
    last_event_at: null, checked_at: '2026-12-01T00:00:00Z', last_report: { run_id: 'r1', revision: 1, published_at: '2026-12-01T00:00:00Z' } } };

  it('shows the unavailable options as one line with their count, the reasons folded under it', async () => {
    renderApp(service({ 'GET /api/v1/setup': () => json(200, MEMBER_SETUP) }));
    await flush();
    const limits = document.getElementById('start-unavailable') as HTMLDetailsElement;
    expect(limits.tagName).toBe('DETAILS');
    expect(limits.open).toBe(false);
    const summary = limits.querySelector(':scope > summary')!;
    expect(inView(summary)).toBe(true);
    expect(summary.textContent).toBe(`${t.quick.limitsTitle} · ${t.quick.limitsCount(1)}`);
    // The reason is written, folded: it is not on the screen until the line is opened.
    const reason = limits.querySelector('[data-unavailable="build_scripts"]')!;
    expect(reason.textContent).toContain(t.quick.reasons.not_offered);
    expect(inView(reason)).toBe(false);
  });

  it('has no introduction paragraph; a help link leads to the guide, and the failed and partial stages of a row are in view', async () => {
    renderApp(service({ 'GET /api/v1/setup': () => json(200, MEMBER_SETUP), 'GET /api/v1/projects': () => json(200, { items: [FAILED], next_cursor: null }) }));
    await flush();
    const head = document.querySelector('.page-head')!;
    expect(head.querySelector('p')).toBeNull();
    expect(within(head as HTMLElement).getByRole('link', { name: t.help.label }).getAttribute('href')).toBe(t.help.projects);
    const row = document.querySelector('ul.projects > li')!;
    const marker = within(row as HTMLElement).getByText(/빌드 ✕ 실패/);
    expect(marker.textContent).toContain('정적 분석 △ 일부 수행');
    expect(inView(marker)).toBe(true);
  });
});
