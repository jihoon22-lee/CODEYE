// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, screen, within } from '@testing-library/react';
import { act } from 'react';
import { backend, flush, renderApp } from './harness';
import { ko as t } from './locales/ko';
import { PROJECT, SESSION, apiError, json, runView } from './test-utils';

// Every screen has an address (router.ts): Back and Forward, reload, shared links, the older
// codeye up link, focus on the new screen's heading, and the project management screens.

beforeEach(() => vi.useFakeTimers());
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  window.history.replaceState(null, '', '/');
});

const click = (name: string | RegExp) => fireEvent.click(screen.getByRole('button', { name }));
// What the browser does on Back or Forward: the address changes, then popstate.
const goTo = async (hash: string) => {
  window.history.replaceState(null, '', '/' + hash);
  await act(async () => { window.dispatchEvent(new PopStateEvent('popstate')); });
  await flush();
};

const RUNS = {
  items: [
    { id: 'run2', status: 'running', trigger: { kind: 'schedule', schedule_id: 's1', scheduled_for: '2026-11-30T00:00:00Z' }, pull_request: null, created_at: '2026-11-30T00:00:01Z',
      started_at: '2026-11-30T00:00:05Z', finished_at: null, duration_seconds: null, source_revision: null, quality_verdict: null, has_report: false, report_revision: null },
    { id: 'run1', status: 'completed', trigger: { kind: 'manual' }, pull_request: 7, created_at: '2026-11-29T00:00:00Z', started_at: '2026-11-29T00:00:02Z',
      finished_at: '2026-11-29T00:01:32Z', duration_seconds: 90, source_revision: 'a'.repeat(40), quality_verdict: 'no_actionable_findings', has_report: true, report_revision: 1 },
  ],
  next_cursor: null,
};

describe('addresses for every screen', () => {
  it('records screens and tabs in the address; Back and Forward return to them', async () => {
    renderApp(backend({ 'GET /api/v1/projects/p1/runs': () => json(200, RUNS) }));
    await flush();
    click(/sample/);
    await flush();
    expect(window.location.hash).toBe('#/projects/p1');
    click(t.accounts.tabs.runs);
    await flush();
    expect(window.location.hash).toBe('#/projects/p1/runs');
    expect(screen.getByRole('heading', { name: t.runHistory.title })).toBeTruthy();
    click(t.nav.doctor);
    await flush();
    expect(window.location.hash).toBe('#/tools');
    await goTo('#/projects/p1/runs');
    expect(screen.getByRole('heading', { name: t.runHistory.title })).toBeTruthy();
    await goTo('#/projects/p1');
    expect(screen.getByRole('button', { name: t.accounts.tabs.run }).getAttribute('aria-current')).toBe('page');
    await goTo('#/projects');
    expect(screen.queryByRole('heading', { name: 'sample' })).toBeNull();
  });

  it('opens the same screen from its address after a reload', async () => {
    window.history.replaceState(null, '', '/#/projects/p1/members');
    renderApp(backend({ 'GET /api/v1/projects/p1/members': () => json(200, { items: [], owner: null }) }), { hash: '#/projects/p1/members' });
    await flush();
    expect(screen.getByRole('heading', { name: 'sample' })).toBeTruthy();
    expect(screen.getByRole('button', { name: t.accounts.tabs.members }).getAttribute('aria-current')).toBe('page');
  });

  it('opens a shared project that is not in the first page of the list, and says plainly when it cannot', async () => {
    const other = { ...PROJECT, id: 'p9', name: 'elsewhere', archived_at: '2026-11-01T00:00:00Z' };
    renderApp(backend({ 'GET /api/v1/projects/p9': () => json(200, other) }), { hash: '#/projects/p9' });
    await flush();
    expect(screen.getByRole('heading', { name: /elsewhere/ })).toBeTruthy();
    expect(screen.getAllByText(t.projectList.archivedBadge).length).toBeGreaterThan(0);
    cleanup();
    renderApp(backend(), { hash: '#/projects/p404' });
    await flush();
    expect(screen.getByRole('heading', { name: t.projectList.notFound })).toBeTruthy();
  });

  it('turns the codeye up link into the run address and keeps it after the launch token is removed', async () => {
    const P = '01969cc2-a4dc-7b69-bc31-0a784675c954';
    const R = '01969cc2-a4dc-7b69-bc31-0a784675c955';
    const project = { ...PROJECT, id: P, last_run: { id: R, status: 'running' } };
    const handlers = {
      'GET /api/v1/projects': () => json(200, { items: [project], next_cursor: null }),
      [`GET /api/v1/projects/${P}/schedules`]: () => json(200, { items: [], can_manage: false }),
      [`GET /api/v1/projects/${P}/runs`]: () => json(200, { items: [], next_cursor: null }),
      [`GET /api/v1/runs/${R}`]: () => json(200, runView({ id: R, project_id: P, status: 'running' })),
    };
    renderApp(backend(handlers), { hash: `#project=${P}&run=${R}` });
    await flush();
    expect(window.location.hash).toBe(`#/projects/${P}/runs/${R}`);
    expect(screen.getByRole('heading', { name: t.runs.current })).toBeTruthy();
    cleanup();
    // With the launch token the session controller clears the fragment and keeps the run's address.
    const { replaceState } = renderApp(backend(handlers), { hash: `#launch=SECRET&project=${P}&run=${R}` });
    expect(replaceState).toHaveBeenCalledWith(null, '', `/#/projects/${P}/runs/${R}`);
    await flush();
    expect(screen.getByRole('heading', { name: t.runs.current })).toBeTruthy();
  });

  it('moves keyboard focus to the new screen heading on a screen change, but not on a tab change', async () => {
    renderApp(backend({ 'GET /api/v1/projects/p1/runs': () => json(200, RUNS) }));
    await flush();
    expect(document.activeElement).toBe(document.body);
    click(/sample/);
    await flush();
    expect(document.activeElement).toBe(screen.getByRole('heading', { name: 'sample' }));
    const tab = screen.getByRole('button', { name: t.accounts.tabs.runs });
    tab.focus();
    fireEvent.click(tab);
    await flush();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: t.accounts.tabs.runs }));
    await goTo('#/projects');
    expect(document.activeElement).toBe(screen.getByRole('heading', { level: 1, name: t.projects.title }));
  });
});

describe('the admin area by address', () => {
  it('opens an admin tab from its address for an admin, and the project list for anyone else', async () => {
    const settings = { others_model_review: true, others_build_scripts: false, updated_at: '2026-11-20T00:00:00Z', service_origin: null, service_addresses: [] };
    renderApp(backend({ 'GET /api/v1/session': () => json(200, { ...SESSION, is_admin: true }), 'GET /api/v1/admin/settings': () => json(200, settings) }), { hash: '#/admin/service' });
    await flush();
    const tabs = screen.getByRole('navigation', { name: t.accounts.admin.tabs.label });
    expect(within(tabs).getByRole('button', { name: t.accounts.admin.tabs.service }).getAttribute('aria-current')).toBe('page');
    fireEvent.click(within(tabs).getByRole('button', { name: t.accounts.admin.tabs.audit }));
    await flush();
    expect(window.location.hash).toBe('#/admin/audit');
    cleanup();
    const { calls } = renderApp(backend(), { hash: '#/admin/service' });
    await flush();
    expect(screen.queryByRole('navigation', { name: t.accounts.admin.tabs.label })).toBeNull();
    expect(screen.getByRole('heading', { level: 1, name: t.projects.title })).toBeTruthy();
    expect(calls.some(c => c.url.startsWith('/api/v1/admin') || c.url.startsWith('/api/v1/audit'))).toBe(false);
  });
});

describe('the run list', () => {
  it('lists runs newest first, each opening its own address, without raw IDs', async () => {
    renderApp(backend({ 'GET /api/v1/projects/p1/runs': () => json(200, RUNS), 'GET /api/v1/runs/run1': () => json(200, runView({ status: 'completed' })) }), { hash: '#/projects/p1/runs' });
    await flush();
    const rows = screen.getAllByRole('listitem').filter(li => li.classList.contains('run-history-item'));
    expect(rows).toHaveLength(2);
    expect(rows[0]!.textContent).toContain(t.runs.statusLabels.running!);
    expect(rows[1]!.textContent).toContain(t.runHistory.pullRequest(7));
    expect(rows[1]!.textContent).toContain(t.runHistory.duration(90));
    expect(rows[1]!.textContent).toContain(t.runs.verdictLabels.no_actionable_findings!);
    expect(rows.map(r => r.textContent).join(' ')).not.toContain('run1');
    const open = rows[1]!.querySelector('a')!;
    expect(open.getAttribute('href')).toBe('#/projects/p1/runs/run1');
    // The address names the run; the run screen shows it with the comparison base choice.
    await goTo('#/projects/p1/runs/run1');
    expect(screen.getByRole('heading', { name: t.runs.current })).toBeTruthy();
  });

  it('puts a chosen comparison base into the address', async () => {
    const withTwoReports = { items: [{ ...RUNS.items[1], id: 'run0', created_at: '2026-11-28T00:00:00Z' }, RUNS.items[1]], next_cursor: null };
    renderApp(backend({ 'GET /api/v1/projects/p1/runs': () => json(200, withTwoReports), 'GET /api/v1/runs/run1': () => json(200, runView({ status: 'completed' })) }), { hash: '#/projects/p1/runs/run1' });
    await flush();
    fireEvent.change(screen.getByLabelText(t.runHistory.baselineLabel), { target: { value: 'run0' } });
    await flush();
    expect(window.location.hash).toBe('#/projects/p1/runs/run1/compare/run0');
  });
});

describe('project management', () => {
  it('renames, archives and unarchives through the server and shows the new state', async () => {
    let current: Record<string, unknown> = { ...PROJECT, can_delete: true, archived_at: null };
    const { calls } = renderApp(backend({
      'GET /api/v1/projects/p1': () => json(200, current),
      'GET /api/v1/projects': call => json(200, { items: (current.archived_at != null) === call.url.includes('archived=true') ? [current] : [], next_cursor: null }),
      'PATCH /api/v1/projects/p1': call => { current = { ...current, name: (call.body as { name: string }).name }; return json(200, current); },
      'PUT /api/v1/projects/p1/archived': call => { current = { ...current, archived_at: (call.body as { archived: boolean }).archived ? '2026-12-01T00:00:00Z' : null }; return json(200, current); },
    }), { hash: '#/projects/p1/manage' });
    await flush();
    fireEvent.change(screen.getByLabelText(t.projectManage.renameLabel), { target: { value: '  결제 서비스 ' } });
    click(t.projectManage.renameSave);
    await flush();
    expect(calls.find(c => c.method === 'PATCH')!.body).toEqual({ name: '결제 서비스' });
    expect(screen.getByRole('heading', { level: 2, name: /결제 서비스/ })).toBeTruthy();
    click(t.projectManage.archive);
    await flush();
    expect(calls.find(c => c.method === 'PUT')!.body).toEqual({ archived: true });
    // The archived project leaves the default list; its screen stays open.
    expect(document.querySelector('ul.projects')!.textContent).not.toContain('결제 서비스');
    expect(screen.getByRole('heading', { level: 2, name: /결제 서비스/ })).toBeTruthy();
    expect(screen.getByText(t.projectManage.archived(new Date('2026-12-01T00:00:00Z').getFullYear() + '-12-01 ' + '09:00:00').slice(0, 10), { exact: false })).toBeTruthy();
    click(t.accounts.tabs.run);
    await flush();
    expect((screen.getByRole('button', { name: t.runs.start }) as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText(t.projectManage.archivedNoRun)).toBeTruthy();
  });

  it('deletes only after the exact name is typed, then returns to the list and says what happened', async () => {
    const { calls } = renderApp(backend({
      'GET /api/v1/projects': () => json(200, { items: [{ ...PROJECT, can_delete: true }], next_cursor: null }),
      'DELETE /api/v1/projects/p1': () => json(200, { id: 'p1', name: 'sample', runs: 3, artifact_files_removed: 4, artifact_files_left: 0 }),
    }), { hash: '#/projects/p1/manage' });
    await flush();
    for (const item of t.projectManage.deleteItems) expect(screen.getByText(item)).toBeTruthy();
    const remove = screen.getByRole('button', { name: t.projectManage.delete }) as HTMLButtonElement;
    expect(remove.disabled).toBe(true);
    fireEvent.change(screen.getByLabelText(t.projectManage.deleteConfirmLabel('sample')), { target: { value: 'sampl' } });
    expect(remove.disabled).toBe(true);
    fireEvent.change(screen.getByLabelText(t.projectManage.deleteConfirmLabel('sample')), { target: { value: 'sample' } });
    expect(remove.disabled).toBe(false);
    click(t.projectManage.delete);
    await flush();
    expect(calls.some(c => c.method === 'DELETE' && c.url === '/api/v1/projects/p1')).toBe(true);
    expect(window.location.hash).toBe('#/projects');
    expect(screen.getByRole('status').textContent).toContain(t.projectList.deleted('sample'));
  });

  it('explains a refused deletion while a run is still going, and hides deletion from a manager', async () => {
    renderApp(backend({
      'GET /api/v1/projects': () => json(200, { items: [{ ...PROJECT, can_delete: true }], next_cursor: null }),
      'DELETE /api/v1/projects/p1': () => apiError(409, 'PROJECT_HAS_ACTIVE_RUNS'),
    }), { hash: '#/projects/p1/manage' });
    await flush();
    fireEvent.change(screen.getByLabelText(t.projectManage.deleteConfirmLabel('sample')), { target: { value: 'sample' } });
    click(t.projectManage.delete);
    await flush();
    expect(screen.getByRole('alert').textContent).toContain(t.errors.codes.PROJECT_HAS_ACTIVE_RUNS);
    expect(window.location.hash).toBe('#/projects/p1/manage');
    cleanup();
    renderApp(backend({ 'GET /api/v1/projects': () => json(200, { items: [{ ...PROJECT, role: 'manager', can_delete: false }], next_cursor: null }) }), { hash: '#/projects/p1/manage' });
    await flush();
    expect(screen.queryByRole('button', { name: t.projectManage.delete })).toBeNull();
    expect(screen.getByText(t.projectManage.ownerOnly)).toBeTruthy();
  });

  it('filters the list by name and shows archived projects on request', async () => {
    const { calls } = renderApp();
    await flush();
    fireEvent.change(screen.getByLabelText(t.projectList.filterLabel), { target: { value: '결제' } });
    await flush();
    await act(async () => { await vi.advanceTimersByTimeAsync(400); });
    await flush();
    fireEvent.click(screen.getByLabelText(t.projectList.archivedToggle));
    await flush();
    const urls = calls.filter(c => c.method === 'GET' && c.url.startsWith('/api/v1/projects?')).map(c => c.url);
    expect(urls).toContain('/api/v1/projects?name=%EA%B2%B0%EC%A0%9C');
    expect(urls).toContain('/api/v1/projects?name=%EA%B2%B0%EC%A0%9C&archived=true');
  });
});
