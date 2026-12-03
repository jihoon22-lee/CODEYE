// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { backend, flush, renderApp } from './harness';
import { createApi, parseRun } from './api';
import { isTerminalRun, runStatusLabel } from './format';
import { ko as t } from './locales/ko';
import { runProgressKo as rp } from './locales/run-progress-ko';
import { RunHistory } from './RunHistory';
import { SchedulePanel } from './SchedulePanel';
import { statusSentence } from './runProgress';
import { json, mockFetch, runView, type Handler } from './test-utils';
import skippedExample from '../../examples/run-skipped.json';

// A scheduled run whose sources, tools and settings equal its schedule's previous analysis ends
// skipped (docs/EXECUTION.md#입력이-같은-예약-실행의-생략): final but not completed, no report of
// its own, and every screen points at the run whose report stands.

const NOW = new Date(2026, 11, 3, 12, 0, 0);
const BASIS = 'run0';
const SKIP = { reason: 'inputs_unchanged', basis_run_id: BASIS, basis_report: { revision: 2, url: `/api/v1/runs/${BASIS}/report` } };
const STAGES = [
  { key: 'source', state: 'succeeded' },
  { key: 'static_analysis', state: 'skipped', reasons: ['inputs_unchanged'] },
  { key: 'report', state: 'skipped', reasons: ['inputs_unchanged'] },
].map(s => ({ planned: null, finished: 0, succeeded: 0, counts: {}, reasons: [], started_at: null, finished_at: null, ...s }));
const skippedView = (skip: unknown = SKIP) => runView({
  status: 'skipped', version: 4, trigger: { kind: 'schedule', schedule_id: 'sch1', scheduled_for: '2026-12-03T00:00:00Z' },
  created_at: '2026-12-03T00:00:01Z', started_at: '2026-12-03T00:00:03Z', finished_at: '2026-12-03T00:00:06Z', duration_seconds: 3, skip,
}, { stage: 'skipped', waiting_reason: null, detail: 'recorded', stages: STAGES, last_event_at: '2026-12-03T00:00:06Z', checked_at: NOW.toISOString() });

beforeEach(() => { vi.useFakeTimers(); vi.setSystemTime(NOW); });
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  window.history.replaceState(null, '', '/');
});

describe('a skipped run', () => {
  it('is final, not completed, and says why without a report', () => {
    expect(isTerminalRun('skipped')).toBe(true);
    expect(runStatusLabel('skipped')).toBe(t.runs.statusLabels.skipped);
    const run = parseRun(skippedView());
    expect(run.skip).toEqual({ reason: 'inputs_unchanged', basis_run_id: BASIS, basis_report_revision: 2 });
    expect(run.reportRevision).toBeUndefined();
    expect(statusSentence(run)).toBe(rp.skipped);
    expect(parseRun(skippedView({ ...SKIP, basis_report: null })).skip!.basis_report_revision).toBeNull();
    const example = parseRun(skippedExample);
    expect(example.status).toBe('skipped');
    expect(example.skip!.basis_report_revision).toBe(1);
    expect(statusSentence(example)).toBe(rp.skipped);
  });

  it('opened by address: the badge, the sentence, a link to the report that stands, a retry that analyses, and no polling', async () => {
    const { calls } = renderApp(backend({ 'GET /api/v1/runs/run1': () => json(200, skippedView()) }), { hash: '#/projects/p1/runs/run1' });
    await flush();
    const panel = document.querySelector('.run')!;
    expect(panel.querySelector('.badge.s-skipped')!.textContent).toContain(t.runs.statusLabels.skipped);
    expect(panel.querySelector('.run-sentence')!.textContent).toBe(rp.skipped);
    const link = screen.getByRole('link', { name: rp.skippedBasis(2) }) as HTMLAnchorElement;
    expect(link.getAttribute('href')).toBe(`#/projects/p1/runs/${BASIS}`);
    expect(screen.getByRole('button', { name: t.runs.retry })).toBeTruthy();
    expect(calls.some(c => c.url.startsWith('/api/v1/runs/run1/report'))).toBe(false);
    const reads = calls.filter(c => c.url === '/api/v1/runs/run1').length;
    await vi.advanceTimersByTimeAsync(30_000);
    expect(calls.filter(c => c.url === '/api/v1/runs/run1').length).toBe(reads);
  });

  it('whose basis report is gone says so instead of a link', async () => {
    renderApp(backend({ 'GET /api/v1/runs/run1': () => json(200, skippedView({ ...SKIP, basis_report: null })) }), { hash: '#/projects/p1/runs/run1' });
    await flush();
    expect(screen.queryByRole('link', { name: rp.skippedBasis(2) })).toBeNull();
    expect(document.querySelector('.run')!.textContent).toContain(rp.skippedBasisGone);
  });
});

const ITEM = {
  id: 'run1', status: 'skipped', trigger: { kind: 'schedule', schedule_id: 'sch1', scheduled_for: '2026-12-03T00:00:00Z' }, pull_request: null,
  created_at: '2026-12-03T00:00:01Z', started_at: '2026-12-03T00:00:03Z', finished_at: '2026-12-03T00:00:06Z', duration_seconds: 3,
  source_revision: null, quality_verdict: null, has_report: false, report_revision: null, basis_run_id: BASIS,
};

describe('run history', () => {
  it('shows a skipped run with its basis and no source version', async () => {
    const handler: Handler = () => json(200, { items: [ITEM], next_cursor: null });
    const api = createApi({ fetch: mockFetch(handler).fetch, eventSource: null });
    render(<RunHistory api={api} projectId="p1" openRunId={null} href={id => `#/projects/p1/runs/${id}`} />);
    await flush();
    const row = document.querySelector('.run-history-item')!;
    expect(row.textContent).toContain(t.runs.statusLabels.skipped);
    expect(row.textContent).toContain(t.runHistory.notAnalysed);
    expect(row.textContent).toContain(t.runHistory.noReport);
    expect(screen.getByRole('link', { name: t.runHistory.openBasis }).getAttribute('href')).toBe(`#/projects/p1/runs/${BASIS}`);
  });
});

const SCHEDULE = {
  id: 'sch1', project_id: 'p1', cron: '@daily', timezone: 'UTC', overlap: 'coalesce_latest', misfire: 'latest_once', enabled: true, version: 1,
  next_run_at: '2026-12-04T00:00:00Z', created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z', skip_unchanged: null, skips_unchanged: true,
  last_occurrence: { scheduled_for: '2026-12-03T00:00:00Z', state: 'enqueued', reason: null, missed_from: null, decided_at: '2026-12-03T00:00:00Z', run_id: 'run1', run_status: 'skipped', basis_run_id: BASIS },
  pending_occurrence: null,
};

describe('schedule panel', () => {
  it('names the run whose report stands and the choice in effect', async () => {
    const handler: Handler = () => json(200, { items: [SCHEDULE, { ...SCHEDULE, id: 'sch2', skip_unchanged: false, skips_unchanged: false, last_occurrence: null }], can_manage: false });
    const api = createApi({ fetch: mockFetch(handler).fetch, eventSource: null });
    render(<SchedulePanel api={api} projectId="p1" />);
    await flush();
    const [first, second] = Array.from(document.querySelectorAll('.schedules > li'));
    expect(first!.textContent).toContain(t.schedules.skipsOn(false));
    expect(first!.textContent).toContain(t.schedules.lastSkipped);
    expect(screen.getByRole('link', { name: t.schedules.openBasis }).getAttribute('href')).toBe(`#/projects/p1/runs/${BASIS}`);
    expect(second!.textContent).toContain(t.schedules.skipsOff(true));
    expect(second!.textContent).not.toContain(t.schedules.lastSkipped);
  });

  it('says why the last scheduled run analysed instead of skipping', async () => {
    const why = 'basis_report_not_repeatable:limitation:analysis_artifact_missing';
    const analysed = { ...SCHEDULE, last_occurrence: { ...SCHEDULE.last_occurrence, run_status: 'partial', basis_run_id: null, inputs_reason: why } };
    const off = { ...analysed, id: 'sch2', skip_unchanged: false, skips_unchanged: false };
    const handler: Handler = () => json(200, { items: [analysed, off], can_manage: false });
    const api = createApi({ fetch: mockFetch(handler).fetch, eventSource: null });
    render(<SchedulePanel api={api} projectId="p1" />);
    await flush();
    const [first, second] = Array.from(document.querySelectorAll('.schedules > li'));
    expect(first!.textContent).toContain(t.schedules.analysedBecause(t.schedules.inputsReasons.basis_report_not_repeatable!));
    expect(first!.textContent).toContain(why);
    expect(first!.textContent).not.toContain(t.schedules.lastSkipped);
    // A schedule that never skips does not explain each analysis.
    expect(second!.textContent).not.toContain(why);
  });

  it('sends the schedule’s own choice only when one is picked', async () => {
    const m = mockFetch(call => call.method === 'POST' ? json(201, SCHEDULE) : json(200, { items: [], can_manage: true }));
    const api = createApi({ fetch: m.fetch, eventSource: null });
    render(<SchedulePanel api={api} projectId="p1" />);
    await flush();
    const cron = screen.getByLabelText(t.schedules.cron);
    const submit = () => { fireEvent.click(screen.getByRole('button', { name: t.schedules.create })); };
    fireEvent.change(cron, { target: { value: '@daily' } });
    submit();
    await flush();
    fireEvent.change(cron, { target: { value: '@weekly' } });
    fireEvent.change(screen.getByLabelText(t.schedules.skipChoice), { target: { value: 'false' } });
    submit();
    await flush();
    const posts = m.calls.filter(c => c.method === 'POST').map(c => c.body as Record<string, unknown>);
    expect(posts).toHaveLength(2);
    expect(posts[0]).not.toHaveProperty('skip_unchanged');
    expect(posts[1]!.skip_unchanged).toBe(false);
  });
});
