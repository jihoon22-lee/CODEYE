// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen, within } from '@testing-library/react';
import trend from '../../examples/project-trend.json';
import { backend, flush, renderApp } from './harness';
import { ko as t } from './locales/ko';
import { trendKo } from './locales/trend-ko';
import { PROJECT, inView, json, mockFetch } from './test-utils';
import { createApi } from './api';
import { formatInstant } from './format';
import { ProjectTrend } from './ProjectTrend';

// TC-1076: the tabs of a project screen. Each tab's explanation is behind its one help link; a failed
// or skipped run, a trend point left out, a role's limits and what deleting removes stay in view; the
// side explanations of the settings are folded under one line.

beforeEach(() => vi.useFakeTimers());
afterEach(() => { cleanup(); vi.useRealTimers(); window.history.replaceState(null, '', '/'); });

const run = (id: string, status: string, o: Record<string, unknown> = {}) => ({ id, status, trigger: { kind: 'manual' }, pull_request: null,
  created_at: '2026-12-01T09:00:00Z', started_at: null, finished_at: null, duration_seconds: null, source_revision: null, quality_verdict: null,
  has_report: false, report_revision: null, ...o });
const ANALYSIS = { send_source_to_model: true, run_build_scripts: false, fetch_dependencies: true };

async function openTab(tab: string, project: Record<string, unknown> = {}, over: Record<string, () => Response> = {}) {
  renderApp(backend({
    'GET /api/v1/projects': () => json(200, { items: [{ ...PROJECT, analysis: ANALYSIS, can_delete: true, ...project }], next_cursor: null }),
    ...over,
  }), { hash: `#/projects/p1/${tab}` });
  await flush();
}
const helpLinks = () => screen.getAllByRole('link', { name: t.help.label });

describe('project tabs', () => {
  it('run history: the failed and skipped runs keep their status in view; the intro is behind the help link', async () => {
    await openTab('runs', {}, { 'GET /api/v1/projects/p1/runs': () => json(200, { items: [run('r1', 'failed'), run('r2', 'skipped'), run('r3', 'partial', { has_report: true, report_revision: 1 })], next_cursor: null }) });
    expect(helpLinks().map(a => a.getAttribute('href'))).toEqual([t.help.runs]);
    const list = document.querySelector('.run-history-list')!;
    for (const status of ['failed', 'skipped', 'partial']) {
      const badge = list.querySelector(`.badge.s-${status}`)!;
      expect(inView(badge)).toBe(true);
    }
    expect(within(list as HTMLElement).getByText(t.runHistory.notAnalysed)).toBeTruthy();
  });

  it('trend: a failed run keeps its reason in view and the explanation is behind the help link', async () => {
    vi.useRealTimers();
    const m = mockFetch(() => json(200, { ...trend, project_id: 'p1' }));
    render(<ProjectTrend api={createApi({ fetch: m.fetch })} projectId="p1" href={r => `#/r/${r}`} compareHref={r => `#/c/${r}`} />);
    expect(helpLinks().map(a => a.getAttribute('href'))).toEqual([t.help.trend]);
    const table = await screen.findByRole('table');
    expect(inView(within(table).getAllByText(trendKo.reasons.report_failed)[0]!)).toBe(true);
    expect(inView(within(table).getAllByText(trendKo.newLeftOut(1), { exact: false })[0]!)).toBe(true);
  });

  it('members: a viewer sees its role and what the role cannot do, in view', async () => {
    await openTab('members', { role: 'viewer', can_run: false, can_manage: false });
    expect(helpLinks().map(a => a.getAttribute('href'))).toEqual([t.help.members]);
    expect(inView(screen.getByText(t.accounts.members.readOnly))).toBe(true);
    expect(inView(screen.getByText(t.accounts.roleAllows.viewer!))).toBe(true);
  });

  it('settings: the repository settings state and what deleting removes stay in view; the side explanation is folded', async () => {
    await openTab('manage');
    expect(helpLinks().map(a => a.getAttribute('href'))).toEqual([t.help.manage]);
    const m = t.projectManage;
    expect(inView(screen.getByText(m.repositorySettingsApplied))).toBe(true);
    const fold = document.querySelector<HTMLDetailsElement>('details[data-repository-settings-explain]')!;
    expect(fold.open).toBe(false);
    expect(fold.querySelector('summary')!.textContent).toBe(m.repositorySettingsWhat);
    expect(inView(screen.getByText(m.repositorySettingsExplain))).toBe(false);
    for (const text of [m.deleteExplain, m.deleteKept, m.deleteActive, m.deleteBackground, ...m.deleteItems]) expect(inView(screen.getByText(text))).toBe(true);
  });

  it('settings of an archived project: the archived line stays in view', async () => {
    await openTab('manage', { archived_at: '2026-12-01T09:00:00Z' });
    expect(inView(screen.getByText(t.projectManage.archived(formatInstant('2026-12-01T09:00:00Z')), { exact: false }))).toBe(true);
  });
});
