// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { ApiError, createApi, parseRun, runEventsURL } from './api';
import { json, mockFetch, runView } from './test-utils';
import runProgress from '../../examples/run-progress.json';
import stagedRun from '../../examples/run-stages.json';
import queue from '../../examples/agent-queue.json';
import schedules from '../../examples/schedules.json';

const rejection = async (promise: Promise<unknown>) => promise.then(() => null, (e: unknown) => e as ApiError);

describe('run progress contract parsing', () => {
  it('reads scoped agent counts and rejects a missing waiting reason', () => {
    const withAgents = (agents: unknown) => ({ ...stagedRun, progress: { ...stagedRun.progress, agents } });
    const { nodes, max_active_agents, max_model_requests, review_workflow, ...agents } = queue;
    expect(parseRun(withAgents(agents)).progress.stages?.agents).toEqual(agents);
    expect(() => parseRun(withAgents({ ...agents, waiting: {} }))).toThrow();
  });

  it('parses the repository RunView example with trigger, event_sequence and plan changes', () => {
    const v = parseRun(runProgress);
    expect(v.event_sequence).toBe(22);
    expect(v.trigger).toEqual({ kind: 'schedule', schedule_id: runProgress.trigger.schedule_id, scheduled_for: runProgress.trigger.scheduled_for });
    expect(v.progress).toMatchObject({ plan_revision: 2, planned_weight: 11, finished_weight: 3, weight_basis: 'mixed', estimated_percent: 27.3 });
    expect(v.progress.plan_changes).toEqual([{ revision: 2, reason: 'task_added', stage: 'code_review', weight: 3, planned_weight: 11, recorded_at: '2026-11-18T03:00:20Z' }]);
  });

  it('reads what the records of a staged run say and the conversation it holds (null in an older server)', () => {
    const stages = parseRun(stagedRun).progress.stages!.stages;
    const of = (key: string) => stages.find(s => s.key === key)!;
    expect([of('source'), of('build'), of('test')].map(s => s.record_status)).toEqual([null, 'partial', 'not_done']);
    expect(of('code_review').conversation).toEqual({ number: 3, total: 8 });
    const old = structuredClone(stagedRun) as { progress: { stages: Record<string, unknown>[] } };
    for (const s of old.progress.stages) { delete s.record_status; delete s.conversation; }
    expect(parseRun(old).progress.stages!.stages.every(s => s.record_status === null && s.conversation === null)).toBe(true);
    const bad = structuredClone(stagedRun);
    bad.progress.stages[8]!.conversation = { number: 0, total: 8 };
    expect(() => parseRun(bad)).toThrow();
  });

  it('keeps exact phase task counts and falls back to the original records for unknown mappings', () => {
    expect(parseRun(stagedRun).progress.stages!.phases).toEqual(stagedRun.progress.phases);
    const bad = structuredClone(stagedRun);
    bad.progress.phases[1]!.finished++;
    expect(() => parseRun(bad)).toThrow();
    const newer = structuredClone(stagedRun);
    newer.progress.phases[2]!.key = 'renamed';
    expect(parseRun(newer).progress.stages!.phases).toBeUndefined();
    expect(parseRun(newer).progress.stages!.stages).toHaveLength(14);
  });

  it('keeps run views without progress fields valid (fields absent, not invented)', () => {
    const v = parseRun(runView());
    expect(v.event_sequence).toBeUndefined();
    expect(v.trigger).toBeUndefined();
    expect('planned_weight' in v.progress || 'plan_changes' in v.progress).toBe(false);
  });

  it('reads the run times of the repository example and leaves them absent for an older server', () => {
    expect(parseRun(runProgress)).toMatchObject({ created_at: '2026-11-18T03:00:00Z', started_at: '2026-11-18T03:00:01Z', finished_at: null, duration_seconds: null });
    const old = parseRun(runView());
    expect('created_at' in old || 'started_at' in old || 'finished_at' in old || 'duration_seconds' in old).toBe(false);
    expect(parseRun(runView({ status: 'failed', created_at: '2026-11-18T03:00:00Z', started_at: '2026-11-18T03:00:01Z', finished_at: '2026-11-18T03:05:01Z', duration_seconds: 300 })))
      .toMatchObject({ finished_at: '2026-11-18T03:05:01Z', duration_seconds: 300 });
  });

  it('rejects malformed plan changes and sequences instead of guessing', async () => {
    for (const bad of [
      runView({ event_sequence: -1 }),
      runView({}, { plan_changes: [{ revision: 1, reason: 'task_added', stage: null, weight: 1, planned_weight: 1, recorded_at: null }] }),
      runView({}, { plan_changes: [{ revision: 2, reason: 'task_added', stage: null, weight: 0, planned_weight: 1, recorded_at: null }] }),
      runView({ trigger: { kind: 'schedule', scheduled_for: 'yesterday' } }),
      runView({ started_at: 'soon' }),
      runView({ duration_seconds: -3 }),
    ]) {
      expect(await rejection(createApi({ fetch: mockFetch(() => json(200, bad)).fetch }).getRun('run1'))).toMatchObject({ kind: 'invalid_response' });
    }
  });

  it('parses the repository schedule list example', async () => {
    const m = mockFetch(() => json(200, schedules));
    const list = await createApi({ fetch: m.fetch }).listSchedules('p1');
    expect(m.calls[0]!.url).toBe('/api/v1/projects/p1/schedules');
    expect(list.can_manage).toBe(true);
    expect(list.items.map(s => [s.overlap, s.misfire, s.enabled, s.next_run_at, s.skip_unchanged, s.skips_unchanged])).toEqual([
      ['coalesce_latest', 'latest_once', true, '2026-11-19T03:00:00Z', null, true],
      ['skip', 'skip', false, null, false, false],
      ['coalesce_latest', 'latest_once', true, '2026-11-19T00:00:00Z', true, true],
    ]);
    expect(list.items[0]!.last_occurrence).toMatchObject({ state: 'enqueued', run_status: 'running', basis_run_id: null, inputs_reason: 'inputs_changed:source' });
    expect(list.items[1]!.last_occurrence).toMatchObject({ state: 'skipped', reason: 'overlap_active', run_id: null, run_status: null, basis_run_id: null });
    // An occurrence whose run was skipped for unchanged inputs stays enqueued; its run says so and names the basis.
    expect(list.items[2]!.last_occurrence).toMatchObject({ state: 'enqueued', run_id: '9d1f3b5a-7c9e-4b2d-8f4a-6c8e0a2b4d71', run_status: 'skipped', basis_run_id: '5a1c3e7f-9b2d-4e6a-8c0f-1d3b5a7c9e24', inputs_reason: null });
  });

  it('opens the event stream only when an EventSource exists', () => {
    const urls: string[] = [];
    const fake = (url: string) => { urls.push(url); return { readyState: 0, onopen: null, onmessage: null, onerror: null, addEventListener() {}, close() {} }; };
    expect(createApi({ eventSource: null }).openRunEvents).toBeNull();
    createApi({ eventSource: fake }).openRunEvents!('run/1', 7);
    expect(urls).toEqual(['/api/v1/runs/run%2F1/events?cursor=7']);
    expect(runEventsURL('r', 0)).toBe('/api/v1/runs/r/events?cursor=0');
  });
});
