// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, screen, within } from '@testing-library/react';
import { act } from 'react';
import { backend, flush, renderApp } from './harness';
import { analysisStagesKo } from './locales/analysis-stages-ko';
import { ko as t } from './locales/ko';
import { PROJECT, SESSION, apiError, json, runView } from './test-utils';
import comparisonExample from '../../examples/comparison.json';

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
    { id: 'run2', status: 'running', profile: 'stages', trigger: { kind: 'schedule', schedule_id: 's1', scheduled_for: '2026-11-30T00:00:00Z' }, pull_request: null, created_at: '2026-11-30T00:00:01Z',
      started_at: '2026-11-30T00:00:05Z', finished_at: null, duration_seconds: null, source_revision: null, quality_verdict: null, has_report: false, report_revision: null },
    { id: 'run1', status: 'completed', profile: 'deep-review', trigger: { kind: 'manual' }, pull_request: 7, created_at: '2026-11-29T00:00:00Z', started_at: '2026-11-29T00:00:02Z',
      finished_at: '2026-11-29T00:01:32Z', duration_seconds: 90, source_revision: 'a'.repeat(40), quality_verdict: 'no_actionable_findings', has_report: true, report_revision: 1 },
  ],
  next_cursor: null,
};

const DELETION = {
  project_id: 'p1', project_name: 'sample', requested_at: '2026-12-01T00:00:00Z', state: 'running', phase: 'cancelling_runs', step: 0, steps: 23,
  runs_total: 3, rows_deleted: 0, files_total: 0, files_removed: 0, files_kept: 0, files_failed: 0, retries: 0,
  waiting_reason: null, failure_reason: null, conflict_table: null, blocking_runs: [], updated_at: '2026-12-01T00:00:00Z', finished_at: null,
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

  it('hands a launch link that arrives by an address change to the session controller', async () => {
    const { controller } = renderApp();
    await flush();
    const take = vi.spyOn(controller, 'takeLaunch');
    await goTo('#launch=PASTED');
    expect(take).toHaveBeenCalled();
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

describe('each screen shows only its own content', () => {
  const tabs = () => document.querySelector(`nav[aria-label="${t.accounts.tabs.label}"]`);
  const crumbs = () => screen.queryByRole('navigation', { name: t.nav.breadcrumb });

  it('keeps the register form and the project list on the project list alone', async () => {
    renderApp(backend());
    await flush();
    expect(screen.getByRole('heading', { level: 1, name: t.projects.title })).toBeTruthy();
    expect(document.getElementById('create-title')!.textContent).toBe(t.projects.createTitle);
    expect(document.querySelector('ul.projects')!.textContent).toContain('sample');
    expect(tabs()).toBeNull();
    expect(crumbs()).toBeNull();
  });

  it('shows a project with its breadcrumb, header and tabs, and neither the form nor the list', async () => {
    renderApp(backend(), { hash: '#/projects/p1' });
    await flush();
    expect(screen.getByRole('heading', { level: 1, name: 'sample' })).toBeTruthy();
    expect(within(crumbs()!).getByRole('link', { name: t.projects.title }).getAttribute('href')).toBe('#/projects');
    expect(tabs()).not.toBeNull();
    expect(document.getElementById('create-title')).toBeNull();
    expect(document.querySelector('ul.projects')).toBeNull();
    expect(screen.getByRole('heading', { name: t.schedules.title })).toBeTruthy();
    // The start of an analysis is the project's primary action and sits in its header.
    expect(within(document.querySelector('.project-head')! as HTMLElement).getByRole('button', { name: t.runs.start })).toBeTruthy();
    // On another tab the header's action leads back to the analysis tab and its start button.
    click(t.accounts.tabs.members);
    await flush();
    click(t.projects.toStart);
    await flush();
    expect(window.location.hash).toBe('#/projects/p1');
    expect(document.activeElement).toBe(screen.getByRole('button', { name: t.runs.start }));
    // That request moves focus once: opening the analysis tab later from the tabs leaves focus on the tab.
    click(t.accounts.tabs.members);
    await flush();
    const runTab = screen.getByRole('button', { name: t.accounts.tabs.run });
    runTab.focus();
    fireEvent.click(runTab);
    await flush();
    expect(window.location.hash).toBe('#/projects/p1');
    expect(document.activeElement).not.toBe(screen.getByRole('button', { name: t.runs.start }));
  });

  it('puts the start buttons and the settings straight into the header, never first in the panel', async () => {
    let inPanel = false;
    // The first render inserts the screen as one subtree; a start button or the settings shown
    // there in the panel first would show up as a later removal from the panel.
    const seen = new MutationObserver(records => {
      for (const r of records) for (const n of r.removedNodes) {
        const at = r.target as Element;
        if (n instanceof Element && (at.closest?.('.run-head') && (n.matches('button') || n.querySelector('button')) || at.matches?.('.run-panel') && n.matches('details'))) inPanel = true;
      }
    });
    seen.observe(document.body, { childList: true, subtree: true });
    renderApp(backend(), { hash: '#/projects/p1' });
    await flush();
    seen.disconnect();
    expect(within(document.querySelector('.project-actions') as HTMLElement).getByRole('button', { name: t.runs.start })).toBeTruthy();
    expect(document.querySelector('.disclosure-row')!.textContent).toContain(t.runs.settings);
    expect(inPanel).toBe(false);
  });

  it('shows a run without the tabs or the schedules; the breadcrumb leads back to the project and its run history', async () => {
    renderApp(backend({ 'GET /api/v1/runs/run1': () => json(200, runView({ created_at: '2026-12-02T03:22:00Z' })) }), { hash: '#/projects/p1/runs/run1' });
    await flush();
    expect(screen.getByRole('heading', { name: t.runs.current })).toBeTruthy();
    expect(tabs()).toBeNull();
    expect(screen.queryByRole('heading', { name: t.schedules.title })).toBeNull();
    expect(document.querySelector('ul.projects')).toBeNull();
    const nav = crumbs()!;
    expect(within(nav).getByRole('link', { name: 'sample' }).getAttribute('href')).toBe('#/projects/p1');
    expect(within(nav).getByRole('link', { name: t.accounts.tabs.runs }).getAttribute('href')).toBe('#/projects/p1/runs');
    // The run is named by when it was requested, never by its ID.
    expect(nav.querySelector('[aria-current="page"]')!.textContent).toBe(t.projects.runCrumb(new Date('2026-12-02T03:22:00Z'), new Date()));
    expect(nav.textContent).not.toContain('run1');
    // The project details and the analysis settings share one row under the header.
    const row = document.querySelector('.project-head .disclosure-row')!;
    expect([...row.querySelectorAll('summary')].map(x => x.textContent)).toEqual([t.projects.details, t.runs.settings]);
  });

  it('names the run neutrally while it loads, and adds the year only for another year', async () => {
    renderApp(backend({ 'GET /api/v1/runs/run1': () => new Promise<Response>(() => {}) }), { hash: '#/projects/p1/runs/run1' });
    await flush();
    expect(screen.getByRole('navigation', { name: t.nav.breadcrumb }).querySelector('[aria-current="page"]')!.textContent).toBe(t.projects.runCrumbLoading);
    expect(t.projects.runCrumb(new Date(2026, 11, 2, 9, 5), new Date(2026, 11, 3))).toBe('12월 2일 09:05 실행');
    expect(t.projects.runCrumb(new Date(2025, 2, 4, 13, 40), new Date(2026, 0, 1))).toBe('2025년 3월 4일 13:40 실행');
  });
});

describe('opening a project by address', () => {
  it('says the project could not be read, with a retry, when the server fails; not found only for a 404', async () => {
    let fail = true;
    const other = { ...PROJECT, id: 'p9', name: 'elsewhere' };
    renderApp(backend({ 'GET /api/v1/projects/p9': () => (fail ? apiError(503, 'UNAVAILABLE', 'm', true) : json(200, other)) }), { hash: '#/projects/p9' });
    await flush();
    expect(screen.getByRole('heading', { name: t.projectList.loadFailedTitle })).toBeTruthy();
    expect(screen.queryByRole('heading', { name: t.projectList.notFound })).toBeNull();
    fail = false;
    click(t.projects.reload);
    await flush();
    expect(screen.getByRole('heading', { name: 'elsewhere' })).toBeTruthy();
  });

  it('re-reads a listed project when it is opened and drops it when the server no longer has it', async () => {
    renderApp(backend({ 'GET /api/v1/projects/p1': () => apiError(404, 'NOT_FOUND') }));
    await flush();
    click(/sample/);
    await flush();
    expect(screen.getByRole('heading', { name: t.projectList.notFound })).toBeTruthy();
    await goTo('#/projects');
    expect(document.querySelector('ul.projects')!.textContent).not.toContain('sample');
  });

  it('drops listed projects the fresh first page no longer holds (deleted or archived elsewhere)', async () => {
    const running = { ...PROJECT, last_run: { id: 'run1', status: 'running' } };
    const gone = { ...PROJECT, id: 'p2', name: 'removed-elsewhere' };
    let page = [running, gone];
    renderApp(backend({ 'GET /api/v1/projects': () => json(200, { items: page, next_cursor: null }) }));
    await flush();
    expect(document.querySelector('ul.projects')!.textContent).toContain('removed-elsewhere');
    page = [running];
    await act(async () => { await vi.advanceTimersByTimeAsync(6000); });
    await flush();
    expect(document.querySelector('ul.projects')!.textContent).not.toContain('removed-elsewhere');
  });
});

describe('a run address naming another project', () => {
  it('shows neither its status nor its title under this project, and stops reading it', async () => {
    const { calls } = renderApp(backend({ 'GET /api/v1/runs/runX': () => json(200, runView({ id: 'runX', project_id: 'p9', status: 'running' })) }), { hash: '#/projects/p1/runs/runX' });
    await flush();
    expect(screen.getByRole('alert').textContent).toContain(t.projectManage.runNotInProject);
    expect(document.title).not.toContain(t.runs.statusLabels.running!);
    const reads = () => calls.filter(c => c.url === '/api/v1/runs/runX').length;
    const before = reads();
    await act(async () => { await vi.advanceTimersByTimeAsync(30_000); });
    expect(reads()).toBe(before);
  });
});

describe('schedules of an archived project', () => {
  it('shows them as stopped by the archive and offers no new schedule', async () => {
    const schedule = {
      id: 's1', project_id: 'p1', cron: '0 12 * * 1-5', timezone: 'Asia/Seoul', overlap: 'coalesce_latest', misfire: 'latest_once', enabled: true,
      run: { profile: 'deep-review', source_policy: 'latest_at_acquire', scope: { kind: 'full' } }, version: 2,
      next_run_at: '2026-12-02T03:00:00Z', created_at: '2026-11-10T08:30:00Z', updated_at: '2026-11-10T08:30:00Z', last_occurrence: null, pending_occurrence: null,
    };
    renderApp(backend({
      'GET /api/v1/projects': () => json(200, { items: [{ ...PROJECT, archived_at: '2026-12-01T00:00:00Z' }], next_cursor: null }),
      'GET /api/v1/projects/p1/schedules': () => json(200, { items: [schedule], can_manage: true }),
    }), { hash: '#/projects/p1' });
    await flush();
    const panel = screen.getByRole('heading', { name: t.schedules.title }).closest('section')!;
    expect(panel.textContent).toContain(t.schedules.pausedByArchive);
    expect(panel.textContent).not.toContain(t.schedules.next(''));
    expect(panel.textContent).toContain(t.schedules.archivedNote);
    expect(within(panel).queryByRole('form', { name: t.schedules.create })).toBeNull();
  });
});

describe('quick start on an archived project', () => {
  it('says the matching project is archived and links to it (and to unarchiving for those who may), without asking for a run', async () => {
    for (const manage of [true, false]) {
      const archived = { ...PROJECT, archived_at: '2026-12-01T00:00:00Z', can_manage: manage, role: manage ? 'owner' : 'runner' };
      const { calls } = renderApp(backend({ 'POST /api/v1/projects': () => json(200, archived) }));
      await flush();
      fireEvent.change(screen.getByLabelText(t.quick.field), { target: { value: '/srv/team/service' } });
      fireEvent.submit(screen.getByLabelText(t.quick.field).closest('form')!);
      await flush();
      const note = screen.getByRole('alert');
      expect(note.textContent).toContain(t.quick.archivedMatch('sample'));
      expect(within(note).getByRole('link', { name: t.quick.openArchived }).getAttribute('href')).toBe('#/projects/p1');
      if (manage) expect(within(note).getByRole('link', { name: t.quick.unarchiveLink }).getAttribute('href')).toBe('#/projects/p1/manage');
      else {
        expect(within(note).queryByRole('link', { name: t.quick.unarchiveLink })).toBeNull();
        expect(note.textContent).toContain(t.projectManage.archivedAskManager);
      }
      expect(calls.some(c => c.method === 'POST' && c.url.endsWith('/runs'))).toBe(false);
      cleanup();
    }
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
    // TC-1775: the kind of analysis, by the name it is chosen with.
    const kinds = () => [...document.querySelectorAll('.run-history-item')].map(r => [...r.querySelectorAll('dt')].find(d => d.textContent === analysisStagesKo.choice.label)?.nextElementSibling?.textContent);
    expect(kinds()).toEqual(['단계별 분석', '기본 분석']);
    const open = rows[1]!.querySelector('a')!;
    expect(open.getAttribute('href')).toBe('#/projects/p1/runs/run1');
    // The address names the run; the run screen shows it with the comparison base choice.
    await goTo('#/projects/p1/runs/run1');
    expect(screen.getByRole('heading', { name: t.runs.current })).toBeTruthy();
  });

  it('leaves the kind of analysis out when the server does not say and shows one it does not know as it came', async () => {
    const [a, b] = RUNS.items;
    renderApp(backend({ 'GET /api/v1/projects/p1/runs': () => json(200, { items: [{ ...a, profile: 'quick-look' }, { ...b, profile: undefined }], next_cursor: null }) }), { hash: '#/projects/p1/runs' });
    await flush();
    const rows = document.querySelectorAll('.run-history-item');
    expect(rows[0]!.textContent).toContain('quick-look');
    expect(rows[1]!.textContent).not.toContain(analysisStagesKo.choice.label);
  });

  it('puts a chosen comparison base into the address', async () => {
    const withTwoReports = { items: [{ ...RUNS.items[1], id: 'run0', created_at: '2026-11-28T00:00:00Z' }, RUNS.items[1]], next_cursor: null };
    renderApp(backend({ 'GET /api/v1/projects/p1/runs': () => json(200, withTwoReports), 'GET /api/v1/runs/run1': () => json(200, runView({ status: 'completed', report: { revision: 1 } })) }), { hash: '#/projects/p1/runs/run1' });
    await flush();
    fireEvent.change(screen.getByLabelText(t.runHistory.baselineLabel), { target: { value: 'run0' } });
    await flush();
    expect(window.location.hash).toBe('#/projects/p1/runs/run1/compare/run0');
  });

  it('keeps the open finding in the address when another base is chosen, and copies links with that base', async () => {
    const withTwoReports = { items: [{ ...RUNS.items[1], id: 'run0', created_at: '2026-11-28T00:00:00Z' }, RUNS.items[1]], next_cursor: null };
    const comparison = { ...structuredClone(comparisonExample), run_id: 'run1', revision: 1 };
    const finding = comparisonExample.findings[1]!.finding_id;
    const report = {
      schema_version: '0.1', demo: false, run_id: 'run1', revision: 1, status: 'completed', quality_verdict: 'issues_found', inputs: { snapshot_id: 'snap1' },
      summary: { total_findings: 1, actionable_findings: 0, pending_candidates: 1, refuted_findings: 0, raw_observations: 0 },
      coverage: { ai_review: { status: 'not_requested' } }, observations: [], tasks: [], limitations: [],
      findings: [{ id: finding, title: '링크한 진단', category: 'correctness', severity: 'medium', validation: 'unreviewed', disposition: 'open',
        severity_reason: '도구 진단', impact: '검토 필요', conditions: [{ statement: '도구 진단' }], recommendation: { summary: '확인' }, verification: ['재실행'],
        limitations: [], counterevidence_ids: [], claims: [], evidence: [], locations: [{ snapshot_id: 'snap1', path: 'a.go', start_line: 1, end_line: 1 }] }],
    };
    const writes: string[] = [];
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: async (text: string) => { writes.push(text); } } });
    try {
      renderApp(backend({
        'GET /api/v1/projects/p1/runs': () => json(200, withTwoReports),
        'GET /api/v1/runs/run1': () => json(200, runView({ status: 'completed', report: { revision: 1 } })),
        'GET /api/v1/runs/run1/report': () => json(200, report),
        'GET /api/v1/runs/run1/comparison': () => json(200, comparison),
      }), { hash: `#/projects/p1/runs/run1/findings/${finding}` });
      await flush(12);
      fireEvent.change(screen.getByLabelText(t.runHistory.baselineLabel), { target: { value: 'run0' } });
      await flush(12);
      expect(window.location.hash).toBe(`#/projects/p1/runs/run1/compare/run0/findings/${finding}`);
      fireEvent.click(await vi.waitFor(() => screen.getByRole('button', { name: /^발견 링크 복사:/ })));
      await flush();
      expect(writes).toEqual([`${window.location.origin}/#/projects/p1/runs/run1/compare/run0/findings/${finding}`]);
      // The default base keeps the short form.
      fireEvent.change(screen.getByLabelText(t.runHistory.baselineLabel), { target: { value: '' } });
      await flush(12);
      expect(window.location.hash).toBe(`#/projects/p1/runs/run1/findings/${finding}`);
      fireEvent.click(screen.getByRole('button', { name: /^발견 링크 복사:/ }));
      await flush();
      expect(writes[1]).toBe(`${window.location.origin}/#/projects/p1/runs/run1/findings/${finding}`);
    } finally {
      Reflect.deleteProperty(navigator, 'clipboard');
    }
  });

  it('offers a comparison base only once the run has finished with a report', async () => {
    const withReports = { items: [{ ...RUNS.items[1], id: 'run0' }], next_cursor: null };
    renderApp(backend({ 'GET /api/v1/projects/p1/runs': () => json(200, withReports), 'GET /api/v1/runs/run1': () => json(200, runView({ status: 'running' })) }), { hash: '#/projects/p1/runs/run1' });
    await flush();
    expect(screen.getByRole('heading', { name: t.runs.current })).toBeTruthy();
    expect(screen.queryByLabelText(t.runHistory.baselineLabel)).toBeNull();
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
    // The registration rule: 200 characters, however many bytes they take.
    fireEvent.change(screen.getByLabelText(t.projectManage.renameLabel), { target: { value: '가'.repeat(200) } });
    expect(screen.getByLabelText(t.projectManage.renameLabel).getAttribute('aria-invalid')).toBeNull();
    expect((screen.getByRole('button', { name: t.projectManage.renameSave }) as HTMLButtonElement).disabled).toBe(false);
    fireEvent.change(screen.getByLabelText(t.projectManage.renameLabel), { target: { value: '가'.repeat(201) } });
    expect(screen.getByLabelText(t.projectManage.renameLabel).getAttribute('aria-invalid')).toBe('true');
    fireEvent.change(screen.getByLabelText(t.projectManage.renameLabel), { target: { value: '  결제 서비스 ' } });
    click(t.projectManage.renameSave);
    await flush();
    expect(calls.find(c => c.method === 'PATCH')!.body).toEqual({ name: '결제 서비스' });
    expect(screen.getByRole('heading', { level: 1, name: /결제 서비스/ })).toBeTruthy();
    click(t.projectManage.archive);
    await flush();
    expect(calls.find(c => c.method === 'PUT')!.body).toEqual({ archived: true });
    // The archived project's screen stays open (it leaves the default list: checked at the end).
    expect(screen.getByRole('heading', { level: 1, name: /결제 서비스/ })).toBeTruthy();
    expect(screen.getByText(t.projectManage.archived(new Date('2026-12-01T00:00:00Z').getFullYear() + '-12-01 ' + '09:00:00').slice(0, 10), { exact: false })).toBeTruthy();
    click(t.accounts.tabs.run);
    await flush();
    expect((screen.getByRole('button', { name: t.runs.start }) as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText(`${t.projectManage.archivedNoRun} ${t.projectManage.archivedUnarchiveHint}`)).toBeTruthy();
    await goTo('#/projects');
    expect(document.querySelector('ul.projects')!.textContent).not.toContain('결제 서비스');
  });

  it('deletes only after the exact name is typed, then returns to the list and says what happened', async () => {
    const { calls } = renderApp(backend({
      'GET /api/v1/projects': () => json(200, { items: [{ ...PROJECT, can_delete: true }], next_cursor: null }),
      'DELETE /api/v1/projects/p1': () => json(202, DELETION),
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
    expect(screen.getByRole('status').textContent).toContain(t.projectDeletion.requested('sample'));
    expect(screen.getByText(t.projectDeletion.states.running)).toBeTruthy();
  });

  it('shows a failed deletion with its reason and starts it again on request', async () => {
    const failed = { ...DELETION, state: 'failed', phase: 'removing_files', files_total: 4, files_removed: 3, files_failed: 1, failure_reason: 'artifact_files_not_removed' };
    let state: Record<string, unknown> = failed;
    const { calls } = renderApp(backend({
      'GET /api/v1/project-deletions': () => json(200, { items: [state] }),
      'POST /api/v1/project-deletions/p1/retry': () => { state = { ...failed, state: 'running', failure_reason: null, files_failed: 0, retries: 1 }; return json(200, state); },
    }), { hash: '#/projects' });
    await flush();
    expect(screen.getByRole('alert').textContent).toContain(t.projectDeletion.failures.artifact_files_not_removed);
    expect(screen.getByText(t.projectDeletion.files(3, 0, 1, 4))).toBeTruthy();
    // The state's colour repeats its word, as the run statuses do.
    expect(screen.getByText(t.projectDeletion.states.failed).className).toBe('badge tone-bad');
    click(t.projectDeletion.retry);
    await flush();
    expect(calls.some(c => c.method === 'POST' && c.url === '/api/v1/project-deletions/p1/retry')).toBe(true);
    expect(screen.getByText(t.projectDeletion.states.running).className).toBe('badge tone-info');
    expect(screen.queryByText(t.projectDeletion.retry)).toBeNull();
  });

  it('says when the deletions cannot be read and reads them again on request', async () => {
    let fail = true;
    const { calls } = renderApp(backend({
      'GET /api/v1/project-deletions': () => fail ? apiError(503, 'SERVICE_UNAVAILABLE', 'm', true) : json(200, { items: [{ ...DELETION, state: 'failed', failure_reason: 'storage_error' }] }),
    }), { hash: '#/projects' });
    await flush();
    const section = screen.getByRole('region', { name: t.projectDeletion.title });
    expect(within(section).getByRole('alert').textContent).toContain(t.projectDeletion.loadFailed);
    fail = false;
    fireEvent.click(within(section).getByRole('button', { name: t.projectDeletion.reload }));
    await flush();
    expect(calls.filter(c => c.url === '/api/v1/project-deletions')).toHaveLength(2);
    expect(screen.getByText(t.projectDeletion.failures.storage_error)).toBeTruthy();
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
