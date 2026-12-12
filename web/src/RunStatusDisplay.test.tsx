// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, screen } from '@testing-library/react';
import { advance, backend, flush, renderApp, runCalls } from './harness';
import { formatClock } from './format';
import { ko as t } from './locales/ko';
import { runProgressKo as rp } from './locales/run-progress-ko';
import { STAGE_ORDER, stageName, stageStateText } from './format';
import { statusSentence } from './runProgress';
import { parseRun } from './api';
import sectioned from '../../examples/report.json';
import { FakeEventSource, PROJECT, SESSION, inView, json, runView } from './test-utils';

// The run screen's words, as a person reads them: the status sentence, the elapsed time, the
// quiet notice, the one-line reason, the cancel flow and the recovery question. The run is opened
// by its address, as after a reload or from the history tab.

const NOW = new Date(2026, 10, 18, 12, 0, 0);
const ADDRESS = '#/projects/p1/runs/run1';

beforeEach(() => { vi.useFakeTimers(); vi.setSystemTime(NOW); FakeEventSource.reset(); });
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  window.history.replaceState(null, '', '/');
});

type Stage = { key: string; state: string; planned?: number | null; finished?: number; succeeded?: number; counts?: Record<string, number>; reasons?: string[] };
const stage = (s: Stage) => ({ planned: null, finished: 0, succeeded: 0, counts: {}, reasons: [], started_at: null, finished_at: null, ...s });
const minutesAgo = (n: number) => new Date(Date.now() - n * 60_000).toISOString();

// A run view as the server writes it at this moment: checked_at is the server's clock now.
function live(over: Record<string, unknown> = {}, stages: Stage[] = [], progress: Record<string, unknown> = {}, quietMinutes = 0) {
  return runView({
    status: 'running', version: 5, created_at: minutesAgo(15), started_at: minutesAgo(12), finished_at: null, duration_seconds: null,
    ...over,
  }, {
    plan_revision: 1, completed_tasks: 1, total_tasks: 4, estimated_percent: 25, waiting_reason: null,
    detail: 'recorded', stages: stages.map(stage), last_event_at: minutesAgo(quietMinutes), checked_at: new Date().toISOString(), ...progress,
  });
}
const screenText = () => document.querySelector('.run')!.textContent!;
const sentence = () => document.querySelector('.run-sentence')!.textContent!;
const announced = () => document.querySelector('.run-status [role="status"] .visually-hidden')!.textContent!;
const open = async (view: () => unknown, project: Record<string, unknown> = {}, eventSource = false, over: Parameters<typeof backend>[0] = {}) => {
  const app = renderApp(backend({
    'GET /api/v1/runs/run1': () => { const v = view(); return v === 'network' ? v : json(200, v); },
    'GET /api/v1/projects': () => json(200, { items: [{ ...PROJECT, ...project }], next_cursor: null }),
    ...over,
  }), { hash: ADDRESS, eventSource: eventSource ? FakeEventSource.factory : undefined });
  await flush();
  return app;
};
const RUNNING = [stage({ key: 'source', state: 'succeeded' }), stage({ key: 'static_analysis', state: 'running', planned: 5, finished: 2 })];

describe('status sentence and bar', () => {
  it('opened by address in polling mode: the sentence names the stage, the bar is described by it, the percent is an estimate', async () => {
    await open(() => live({}, RUNNING));
    expect(sentence()).toBe('분석기를 실행하고 있습니다. 검사 5개 중 2개 끝남.');
    const bar = screen.getByRole('progressbar');
    expect(bar.getAttribute('aria-labelledby')).toBe(document.querySelector('.run-sentence')!.id);
    expect(screen.getByRole('progressbar', { name: sentence() })).toBeTruthy();
    expect(screenText()).toContain('25%');
    expect(screenText()).toContain(rp.estimate);
    expect(screen.getByTitle(rp.estimateNote)).toBeTruthy();
    expect(document.title).toBe(t.pageTitle('분석 중 25% · sample'));
  });

  it('keeps plan revision, weights and ids in the details disclosure, not in the main flow', async () => {
    await open(() => live({}, RUNNING, { planned_weight: 4, finished_weight: 1, weight_basis: 'mixed', plan_changes: [] }));
    const details = [...document.querySelectorAll('.run details.disclosure')].find(d => d.querySelector('summary')!.textContent === t.runs.details)!;
    expect(details.textContent).toContain(t.runs.planValue(1, 1, 4));
    expect(details.textContent).toContain('run1');
    const outside = [...document.querySelector('.run')!.children].filter(e => e !== details && !e.contains(details)).map(e => e.textContent).join(' ');
    expect(outside).not.toContain('가중치');
    expect(outside).not.toContain('계획 1판');
  });

  it('reads a queued run from its waiting reason and never prints a code it does not know', async () => {
    await open(() => live({ status: 'queued', started_at: null }, [], { waiting_reason: 'capacity_full', plan_revision: null, estimated_percent: null }));
    expect(sentence()).toBe(t.runs.waitingLabels.capacity_full);
    cleanup();
    // A run read with the owner's personal token waits for the service's own agent, and says so.
    await open(() => live({ status: 'queued', started_at: null }, [], { waiting_reason: 'personal_token_not_available_on_node', plan_revision: null, estimated_percent: null }));
    expect(sentence()).toBe(t.runs.waitingLabels.personal_token_not_available_on_node);
    cleanup();
    await open(() => live({ status: 'queued', started_at: null }, [], { waiting_reason: 'moon_phase', plan_revision: null, estimated_percent: null }));
    expect(sentence()).toBe(rp.queuedUnknownReason);
    expect(screenText()).not.toContain('moon_phase');
  });

  it('shows an unknown stage neutrally and keeps the run out of the success words', async () => {
    await open(() => live({}, [stage({ key: 'telepathy', state: 'running', planned: 2, finished: 1 })]));
    expect(sentence()).toBe(rp.stageUnknownNow);
    expect(sentence()).not.toContain('telepathy');
  });
});

describe('every stage and waiting reason', () => {
  it('has a sentence for each known stage and each known waiting reason, with no raw code', () => {
    const at = (key: string) => parseRun(live({}, [stage({ key, state: 'running', planned: 4, finished: 1 })]));
    for (const key of STAGE_ORDER) {
      const text = statusSentence(at(key));
      expect(text, key).toContain(rp.stagePhrases[key]!.now);
      expect(text, key).not.toContain(key);
    }
    for (const reason of Object.keys(t.runs.waitingLabels)) {
      const queued = parseRun(live({ status: 'queued', started_at: null }, [], { waiting_reason: reason, plan_revision: null, estimated_percent: null }));
      expect(statusSentence(queued), reason).toBe(t.runs.waitingLabels[reason]);
    }
  });
});

describe('elapsed time', () => {
  it('counts from the start without more requests, and a queued run from its wait', async () => {
    const { calls } = await open(() => live({}, RUNNING));
    expect(screenText()).toContain('시작한 지 12분');
    const before = runCalls(calls).length;
    // Between polls the clock advances on its own.
    await advance(4900);
    expect(runCalls(calls).length).toBe(before);
    cleanup();
    const queuedAt = minutesAgo(3);
    await open(() => live({ status: 'queued', started_at: null }, [], { waiting_reason: null, plan_revision: null, estimated_percent: null, last_event_at: queuedAt }));
    expect(screenText()).toContain('대기 3분째');
    await advance(120_000);
    expect(screenText()).toContain('대기 5분째');
  });

  it('follows the server clock when the browser clock is wrong', async () => {
    // The server reads 12 minutes after the start; the browser clock is 2 hours behind.
    const server = new Date(NOW.getTime() + 2 * 3_600_000);
    await open(() => live({ started_at: new Date(server.getTime() - 12 * 60_000).toISOString() }, RUNNING, { checked_at: server.toISOString(), last_event_at: server.toISOString() }));
    expect(screenText()).toContain('시작한 지 12분');
    expect(screenText()).not.toContain('새 진행 기록');
  });

  it('a run that finished long ago shows how long it took, has no timer and no notice', async () => {
    const view = () => live({ status: 'failed', finished_at: minutesAgo(3000), duration_seconds: 750, created_at: minutesAgo(3020), started_at: minutesAgo(3013) },
      [stage({ key: 'static_analysis', state: 'failed', reasons: ['tool_not_configured'] })], { estimated_percent: 40 }, 3000);
    const { calls } = await open(view);
    expect(screenText()).toContain('걸린 시간 12분 30초');
    expect(screenText()).not.toContain('새 진행 기록');
    const requests = runCalls(calls).length;
    await advance(3_600_000);
    expect(screenText()).toContain('걸린 시간 12분 30초');
    expect(screenText()).not.toContain('새 진행 기록');
    expect(runCalls(calls).length).toBe(requests); // a finished run is not polled
  });
});

describe('no new progress', () => {
  it('appears after the stage threshold with the time of the last record, and clears at the next record', async () => {
    let quiet = 7;
    const { calls } = await open(() => live({}, RUNNING, {}, quiet));
    const last = formatClock(new Date(Date.now() - 7 * 60_000)).slice(0, 5);
    expect(screenText()).toContain('7분째 새 진행 기록이 없습니다.');
    expect(screenText()).toContain(rp.quiet.last(last));
    expect(screenText()).toContain(rp.quiet.reassure);
    expect(screenText()).toContain(rp.quiet.cancelOption);
    expect(screenText()).not.toContain(rp.quiet.admin); // not an admin
    // The notice does not claim the run is stuck.
    expect(screenText()).not.toMatch(/멈췄|먹통|고장/);
    // A new record at the next poll clears it.
    quiet = 0;
    await advance(5000);
    expect(runCalls(calls).length).toBeGreaterThan(1);
    expect(screenText()).not.toContain('새 진행 기록');
  });

  it('is not shown while the stage may be quiet that long', async () => {
    await open(() => live({}, [stage({ key: 'code_review', state: 'running', planned: 2, finished: 0 })], {}, 9));
    expect(screenText()).not.toContain('새 진행 기록');
    cleanup();
    await open(() => live({}, [stage({ key: 'code_review', state: 'running', planned: 2, finished: 0 })], {}, 16));
    expect(screenText()).toContain('16분째 새 진행 기록이 없습니다.');
  });

  it('speaks of what the page knows when the server cannot be reached', async () => {
    let down = false;
    const last = minutesAgo(4);
    await open(() => (down ? 'network' : live({}, RUNNING, { last_event_at: last })));
    expect(screenText()).not.toContain('새 진행 기록'); // 4 minutes is below the threshold of this stage
    down = true;
    await advance(180_000);
    // The shown view is now 7 minutes past the last record, but the page has not heard from the
    // server: it does not turn that into "no progress".
    expect(screen.getByRole('alert').textContent).toContain(t.runs.pollError);
    expect(screenText()).not.toContain('새 진행 기록');
  });
});

describe('no new progress after the page was away', () => {
  const hide = async (hidden: boolean) => {
    Object.defineProperty(document, 'visibilityState', { configurable: true, value: hidden ? 'hidden' : 'visible' });
    document.dispatchEvent(new Event('visibilitychange'));
    await flush();
  };
  afterEach(() => { Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' }); });

  it('does not turn a long absence into "no new progress" while the server has not answered again', async () => {
    let answer: ((r: Response) => void) | null = null;
    let wait = false;
    const last = minutesAgo(4);
    await open(() => live({}, RUNNING, { last_event_at: last }), {}, false, {
      'GET /api/v1/runs/run1': () => (wait ? new Promise<Response>(resolve => { answer = resolve; }) : json(200, live({}, RUNNING, { last_event_at: last }))),
    });
    expect(screenText()).not.toContain('새 진행 기록');
    await hide(true);
    await advance(20 * 60_000); // nothing is read while the tab is hidden
    wait = true;
    await hide(false); // shown again; the refresh is still pending
    await advance(1000);
    expect(screenText()).not.toContain('새 진행 기록');
    // The answer shows the run really was quiet for 24 minutes: now it is said.
    await act(async () => { answer!(json(200, live({}, RUNNING, { last_event_at: minutesAgo(24) }))); });
    await flush();
    expect(screenText()).toContain('24분째 새 진행 기록이 없습니다.');
  });
});

describe('no new progress for an admin', () => {
  it('names where to look at the analysis agent, and shows a viewer who can cancel', async () => {
    const admin = { 'GET /api/v1/session': () => json(200, { ...SESSION, is_admin: true }) };
    await open(() => live({}, RUNNING, {}, 7), {}, false, admin);
    expect(screenText()).toContain(rp.quiet.admin);
    cleanup();
    await open(() => live({}, RUNNING, {}, 7), { role: 'viewer', can_run: false, can_manage: false });
    expect(screenText()).toContain(rp.quiet.cancelNotAllowed);
    expect(screenText()).not.toContain(rp.quiet.cancelOption);
    expect(screenText()).not.toContain(rp.quiet.admin);
  });
});

describe('why it did not finish', () => {
  it('failed: the first failing stage and its reason, with links to the stage list', async () => {
    await open(() => live({ status: 'failed', finished_at: minutesAgo(1), duration_seconds: 60 },
      [stage({ key: 'source', state: 'succeeded' }), stage({ key: 'static_analysis', state: 'failed', reasons: ['tool_not_configured'] })]));
    expect(sentence()).toContain('분석이 실패했습니다.');
    expect(sentence()).toContain('정적 분석 단계');
    expect(sentence()).toContain('도구 메뉴에서 설치 방법을 확인하세요');
    // The headline sits directly under the status badge.
    expect(document.querySelector('.run-status')!.nextElementSibling!.className).toBe('run-now');
    // The link opens the stage list and moves focus to it.
    fireEvent.click(screen.getByRole('button', { name: rp.headline.toStages }));
    expect(document.activeElement?.tagName).toBe('H4');
    expect(screen.getByRole('button', { name: /정적 분석/ })).toBeTruthy();
    expect(screen.getByRole('button', { name: t.runs.retry })).toBeTruthy();
  });

  it('partial: says what did not finish, that the report is there, and links to its gaps once it is drawn', async () => {
    await open(() => live({ status: 'partial', report: { revision: 1, status: 'partial', sha256: 'a'.repeat(64), url: 'x' }, finished_at: minutesAgo(1), duration_seconds: 60 },
      [stage({ key: 'static_analysis', state: 'succeeded' }), stage({ key: 'code_review', state: 'partial', counts: { timed_out: 2 }, reasons: ['model_not_configured'] })]));
    expect(sentence()).toContain('일부만 끝났습니다.');
    expect(sentence()).toContain('끝나지 못한 곳: AI 코드 검토 단계.');
    expect(sentence()).toContain('시간 초과 2건.');
    expect(sentence()).toContain(rp.headline.reportKept);
    // The report request failed (the mock has no report): the link says so, not "still loading".
    fireEvent.click(screen.getByRole('button', { name: rp.headline.toGaps }));
    expect(screen.getByText(rp.headline.gapsFailed)).toBeTruthy();
  });

  it('a run whose report was refused: the report stage is where it stopped, reasons come only from the stage', async () => {
    await open(() => live({ status: 'failed', finished_at: minutesAgo(1), duration_seconds: 60 },
      [stage({ key: 'source', state: 'succeeded' }), stage({ key: 'static_analysis', state: 'succeeded', planned: 3, finished: 3, succeeded: 3 }), stage({ key: 'report', state: 'failed' })]));
    expect(sentence()).toBe('분석이 실패했습니다. 멈춘 곳: 보고서 작성 단계.');
    cleanup();
    // A run that ended before it had a source: the attempt's reason sits on the source stage.
    await open(() => live({ status: 'failed', finished_at: minutesAgo(1), duration_seconds: 5, snapshot_id: null }, [stage({ key: 'source', state: 'failed', reasons: ['source_auth_required'] })]));
    expect(sentence()).toContain('소스 준비 단계');
    expect(sentence()).toContain('플랫폼 GitHub 계정에 읽기 권한을 부여하세요');
  });

  it('the gap link opens the report\'s gap list once the report is drawn', async () => {
    const doc = structuredClone(sectioned) as Record<string, any>;
    doc.demo = false;
    doc.run_id = 'run1';
    await open(() => live({ status: 'partial', report: { revision: 1, status: 'partial', sha256: 'a'.repeat(64), url: 'x' }, finished_at: minutesAgo(1), duration_seconds: 60 },
      [stage({ key: 'code_review', state: 'partial', reasons: ['model_not_configured'] })]), {}, false, { 'GET /api/v1/runs/run1/report': () => json(200, doc) });
    await flush();
    const control = document.querySelector<HTMLElement>('[aria-controls="report-section-gaps"]')!;
    expect(control).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: rp.headline.toGaps }));
    expect(screen.queryByText(rp.headline.gapsLoading)).toBeNull();
    const selected = control.getAttribute('role') === 'tab' ? control.getAttribute('aria-selected') === 'true' : (document.getElementById('report-section-gaps') as HTMLDetailsElement).open;
    expect(selected).toBe(true);
  });

  it('cancelled and timed-out stages read in plain words, and an unknown reason is not printed raw', async () => {
    await open(() => live({ status: 'cancelled', finished_at: minutesAgo(1), duration_seconds: 60 }, [stage({ key: 'build', state: 'cancelled' })]));
    expect(sentence()).toBe('분석이 취소되었습니다. 멈춘 곳: 빌드 단계.');
    cleanup();
    await open(() => live({ status: 'failed', finished_at: minutesAgo(1), duration_seconds: 60 }, [stage({ key: 'test', state: 'failed', reasons: ['gremlins'], counts: { timed_out: 1 } })]));
    expect(sentence()).toContain(rp.headline.reasonUnknown);
    expect(sentence()).toContain('시간 초과 1건.');
    expect(sentence()).not.toContain('gremlins');
  });
});

describe('cancel as a flow', () => {
  it('shows the states the run passes through, from its status', async () => {
    let view = live({}, RUNNING);
    const app = await open(() => view, {}, false, { 'POST /api/v1/runs/run1/cancel': () => json(202, { id: 'run1', status: 'cancel_requested', version: 6, url: null }) });
    fireEvent.click(screen.getByRole('button', { name: t.runs.cancel }));
    fireEvent.click(screen.getByRole('button', { name: t.runs.cancelYes }));
    await flush();
    expect(app.calls.some(c => c.method === 'POST' && c.url === '/api/v1/runs/run1/cancel')).toBe(true);
    // The acknowledgement moves the screen to "requested" at once.
    const steps = () => [...document.querySelectorAll('.cancel-step')].map(li => `${li.className.replace('cancel-step cs-', '')}:${li.querySelector('strong')!.textContent}`);
    expect(steps()).toEqual([`current:${rp.cancelFlow.requested}`, `todo:${rp.cancelFlow.stopping}`, `todo:${rp.cancelFlow.done}`]);
    expect(announced()).toBe(rp.cancelRequested);
    // The node takes it: stopping tools and confirming the cleanup.
    view = live({ status: 'cancelling', version: 7 }, RUNNING);
    await advance(5000);
    expect(steps()).toEqual([`done:${rp.cancelFlow.requested}`, `current:${rp.cancelFlow.stopping}`, `todo:${rp.cancelFlow.done}`]);
    expect(screenText()).toContain(rp.cancelFlow.stoppingNow);
    // The buttons that no longer apply are disabled, with the reason beside them.
    const cancel = screen.getByRole('button', { name: t.runs.cancel }) as HTMLButtonElement;
    expect(cancel.disabled).toBe(true);
    expect(document.getElementById(cancel.getAttribute('aria-describedby')!)!.textContent).toBe(rp.cancelFlow.cancelButtonDone);
    const retry = screen.getByRole('button', { name: t.runs.retry }) as HTMLButtonElement;
    expect(retry.disabled).toBe(true);
    expect(screenText()).toContain(rp.cancelFlow.retryButtonWait);
    // Done: the flow gives way to the one-line result.
    view = live({ status: 'cancelled', version: 8, finished_at: minutesAgo(0), duration_seconds: 700 }, [stage({ key: 'static_analysis', state: 'cancelled' })]);
    await advance(5000);
    expect(document.querySelector('.cancel-flow')).toBeNull();
    expect(sentence()).toBe('분석이 취소되었습니다. 멈춘 곳: 정적 분석 단계.');
    expect(announced()).toBe(sentence());
  });

  it('a reload during the cancel shows the same flow (it comes from the status)', async () => {
    await open(() => live({ status: 'cancelling', version: 6 }, RUNNING));
    expect(document.querySelectorAll('.cancel-step')).toHaveLength(3);
    expect(document.querySelector('.cancel-step[aria-current="step"]')!.textContent).toContain(rp.cancelFlow.stopping);
  });

  it('a viewer sees who can cancel instead of the button', async () => {
    await open(() => live({}, RUNNING), { role: 'viewer', can_run: false, can_manage: false });
    expect(screen.queryByRole('button', { name: t.runs.cancel })).toBeNull();
    expect(screenText()).toContain(t.accounts.cancelNotAllowed);
  });
});

describe('a run that needs the user to confirm the node', () => {
  const view = () => live({ status: 'recovery_required', version: 8 }, [stage({ key: 'code_review', state: 'running' })]);

  it('asks the question in plain words, keeps the term in a disclosure, and keeps the confirm step', async () => {
    await open(view);
    expect(sentence()).toContain(rp.headline.recovery);
    expect(screenText()).toContain(rp.recovery.title);
    expect(screenText()).toContain(rp.recovery.what);
    expect(screenText()).toContain(rp.recovery.meaning);
    expect(screenText()).toContain(rp.recovery.after);
    const disclosure = [...document.querySelectorAll('.recover details')].find(d => d.querySelector('summary')!.textContent === rp.recovery.technical)!;
    expect(disclosure.textContent).toContain('recovery_required');
    // The system's words stay out of the part everyone reads.
    const plain = [...document.querySelectorAll('.recover > p, .recover > label')].map(e => e.textContent).join(' ');
    expect(plain).not.toMatch(/recovery_required|lease|프로세스 그룹/);
    const button = screen.getByRole('button', { name: t.runs.recover }) as HTMLButtonElement;
    expect(button.disabled).toBe(true);
    fireEvent.click(screen.getByLabelText(rp.recovery.check));
    expect(button.disabled).toBe(false);
  });

  // TC-1181: the screen says which of the two things happened. A node that stopped answering is not
  // described as a cleanup the node could not confirm, nor the other way round; the reason codes
  // and the task key appear only in the disclosure, their plain meaning in the part everyone reads.
  it('says by cause what happened and why, and keeps codes and task keys in the disclosure', async () => {
    const allEnded = [stage({ key: 'source', state: 'succeeded' }), stage({ key: 'build', state: 'failed' }), stage({ key: 'code_review', state: 'failed' })];
    await open(() => live({ status: 'recovery_required', version: 8, recovery: { attempt_id: 'a-1', cause: 'cleanup_unconfirmed',
      cleanup_notes: [{ task_key: 'review.verify.t002', code: 'escaped_descendant_alive' }] } }, allEnded));
    expect(sentence()).toContain(rp.headline.recoveryCleanup);
    expect(sentence()).not.toContain('마지막 단계');
    expect(screenText()).toContain(rp.recovery.whatCleanup);
    expect(screenText()).not.toContain(rp.recovery.whatUnresponsive);
    expect(screenText()).toContain(rp.recovery.notes.escaped_descendant_alive);
    const plain = [...document.querySelectorAll('.recover > p, .recover > ul, .recover > label')].map(e => e.textContent).join(' ');
    expect(plain).not.toMatch(/recovery_required|lease|프로세스 그룹|escaped_descendant_alive|review\.verify/);
    const disclosure = [...document.querySelectorAll('.recover details')].find(d => d.querySelector('summary')!.textContent === rp.recovery.technical)!;
    expect(disclosure.textContent).toContain(rp.recovery.technicalNote('review.verify.t002', 'escaped_descendant_alive'));
    expect(disclosure.textContent).toContain('cleanup_unconfirmed');
  });

  it('says the node stopped answering only when its lease expired', async () => {
    await open(() => live({ status: 'recovery_required', version: 8, recovery: { attempt_id: 'a-1', cause: 'lease_expired', cleanup_notes: [] } }, [stage({ key: 'code_review', state: 'running' })]));
    expect(sentence()).toContain(rp.headline.recoveryUnresponsive);
    expect(screenText()).toContain(rp.recovery.whatUnresponsive);
    expect(screenText()).not.toContain(rp.recovery.whatCleanup);
    expect(screenText()).not.toContain(rp.recovery.noNotes);
  });

  it('shows who can confirm to someone who cannot, with no control', async () => {
    await open(() => live({ status: 'recovery_required', version: 8, recovery: { attempt_id: 'a-1', cause: 'cleanup_unconfirmed', cleanup_notes: [] } }, [stage({ key: 'code_review', state: 'running' })]),
      { role: 'viewer', can_run: false, can_manage: false });
    // The reason is shown to everyone; only the question is not.
    expect(screenText()).toContain(rp.recovery.whatCleanup);
    expect(screenText()).toContain(rp.recovery.noNotes);
    expect(screenText()).toContain(rp.who.recover);
    expect(screen.queryByRole('button', { name: t.runs.recover })).toBeNull();
    expect(screen.queryByLabelText(rp.recovery.check)).toBeNull();
  });

  // TC-1187: a run whose attempt finished with results shows its report while it waits, says that
  // only the cleanup confirmation is left and that confirming does not run anything again, and
  // the confirmation ends it with that report.
  it('a finished run shows its report and says confirming will not run it again', async () => {
    const doc = structuredClone(sectioned) as Record<string, any>;
    doc.demo = false;
    doc.run_id = 'run1';
    const allEnded = [stage({ key: 'source', state: 'succeeded' }), stage({ key: 'code_review', state: 'partial', reasons: ['model_not_configured'] })];
    let confirmed = false;
    const app = await open(() => confirmed
      ? live({ status: 'partial', version: 10, report: { revision: 1, status: 'partial', sha256: 'a'.repeat(64), url: 'x' }, finished_at: minutesAgo(1), duration_seconds: 60 }, allEnded)
      : live({ status: 'recovery_required', version: 9, report: { revision: 1, status: 'partial', sha256: 'a'.repeat(64), url: 'x' },
        recovery: { attempt_id: 'a-1', cause: 'cleanup_unconfirmed', cleanup_notes: [{ code: 'escaped_descendant_alive' }], on_confirm: 'finish' } }, allEnded),
    {}, false, {
      'GET /api/v1/runs/run1/report': () => json(200, doc),
      'POST /api/v1/runs/run1/recover': () => { confirmed = true; return json(200, { id: 'run1', status: 'partial', version: 10, url: '/api/v1/runs/run1', retry: 'finished', attempt_id: 'a-1', epoch: 1 }); },
    });
    await flush();
    expect(sentence()).toContain(rp.headline.recoveryFinished);
    expect(screenText()).toContain(rp.recovery.whatFinished);
    expect(screenText()).toContain(rp.recovery.afterFinish);
    expect(screenText()).not.toContain(rp.recovery.after);
    expect(rp.recovery.afterFinish).toContain('다시 실행하지 않습니다');
    expect(document.querySelector('.run-report')).toBeTruthy();
    // The report's hints do not offer a retry while the run waits.
    expect(screen.queryByRole('button', { name: t.runs.retry })).toBeNull();
    expect(screen.queryByRole('button', { name: t.runs.recover })).toBeNull();
    const record = screen.getByRole('button', { name: rp.recovery.recordOnly }) as HTMLButtonElement;
    fireEvent.click(screen.getByLabelText(rp.recovery.check));
    fireEvent.click(record);
    await flush();
    expect(app.calls.find(c => c.method === 'POST' && c.url === '/api/v1/runs/run1/recover')?.body).toEqual({ cleanup_confirmed: true });
    expect(screen.getByText(t.runs.recovered('finished'))).toBeTruthy();
    expect(t.runs.recovered('finished')).toContain('다시 실행하지 않으며');
    expect(screen.queryByLabelText(rp.recovery.check)).toBeNull();
  });

  it('a finished run without its report yet says when it comes, and an archived project changes nothing', async () => {
    await open(() => live({ status: 'recovery_required', version: 8,
      recovery: { attempt_id: 'a-1', cause: 'cleanup_unconfirmed', cleanup_notes: [{ code: 'journal_torn' }], on_confirm: 'finish' } },
    [stage({ key: 'source', state: 'succeeded' })]), { archived_at: '2026-11-17T00:00:00Z' });
    expect(sentence()).toContain(rp.headline.recoveryFinishedNoReport);
    expect(screenText()).toContain(rp.recovery.whatFinishedNoReport);
    expect(screenText()).toContain(rp.recovery.afterFinish);
    expect(screenText()).not.toContain(rp.recovery.afterArchived);
    expect(document.querySelector('.run-report')).toBeNull();
    expect(screen.getByRole('button', { name: rp.recovery.recordOnly })).toBeTruthy();
  });

  it('has no timer-driven notice and no "no progress" claim', async () => {
    await open(() => live({ status: 'recovery_required', version: 8 }, [stage({ key: 'code_review', state: 'running' })], {}, 600));
    expect(screenText()).not.toContain('새 진행 기록');
  });
});

describe('live region', () => {
  it('says nothing at load, then announces the stage, not each tick of a count, and the failure at the end', async () => {
    let view = live({}, [stage({ key: 'static_analysis', state: 'running', planned: 5, finished: 1 })]);
    await open(() => view);
    expect(announced()).toBe('');
    view = live({ version: 6 }, [stage({ key: 'static_analysis', state: 'running', planned: 5, finished: 3 })], { estimated_percent: 60 });
    await advance(5000);
    expect(sentence()).toContain('검사 5개 중 3개 끝남.');
    expect(announced()).toBe(''); // a count is not announced
    view = live({ version: 7 }, [stage({ key: 'static_analysis', state: 'succeeded' }), stage({ key: 'code_review', state: 'running', planned: 2, finished: 0 })]);
    await advance(5000);
    expect(announced()).toBe(rp.stagePhrases.code_review!.now);
    view = live({ version: 8, status: 'failed', finished_at: minutesAgo(0), duration_seconds: 300 }, [stage({ key: 'code_review', state: 'failed', reasons: ['model_not_configured'] })]);
    await advance(5000);
    expect(announced()).toContain('분석이 실패했습니다.');
    // The live region holds no clock or percent.
    expect(document.querySelector('.run-status [role="status"]')!.textContent).not.toMatch(/\d+%|\d분/);
  });

  it('does not announce a run that finished long ago when the page loads', async () => {
    await open(() => live({ status: 'failed', finished_at: minutesAgo(3000), duration_seconds: 60 }, [stage({ key: 'build', state: 'failed' })], {}, 3000));
    expect(announced()).toBe('');
    expect(sentence()).toContain('분석이 실패했습니다.');
  });

  it('announces a change of the waiting reason of a queued run, not the first one', async () => {
    let reason = 'node_stale';
    await open(() => live({ status: 'queued', started_at: null }, [], { waiting_reason: reason, plan_revision: null, estimated_percent: null }));
    expect(announced()).toBe('');
    reason = 'capacity_full';
    await advance(5000);
    expect(announced()).toBe(t.runs.waitingLabels.capacity_full);
  });
});

describe('event stream mode', () => {
  it('updates the sentence from run.view, and keeps counting time after a reconnect', async () => {
    await open(() => live({ event_sequence: 3 }, RUNNING), {}, true);
    const es = FakeEventSource.last();
    act(() => es.open());
    expect(sentence()).toContain('검사 5개 중 2개 끝남.');
    act(() => {
      es.row(4);
      es.emit('run.view', live({ event_sequence: 4, version: 6 }, [stage({ key: 'static_analysis', state: 'running', planned: 5, finished: 4 })]));
    });
    expect(sentence()).toContain('검사 5개 중 4개 끝남.');
    await advance(180_000);
    expect(screenText()).toContain('시작한 지 15분');
    // The stream breaks and is opened again from a fresh read.
    act(() => es.fail());
    await flush();
    expect(sentence()).toContain('검사 5개 중 4개 끝남.');
    expect(screenText()).toContain('시작한 지 15분');
    // The stream is tried again later from a fresh read and carries on.
    await advance(30_000);
    const again = FakeEventSource.last();
    expect(again).not.toBe(es);
    act(() => {
      again.open();
      again.row(4);
      again.row(5);
      again.emit('run.view', live({ event_sequence: 5, version: 7, started_at: new Date(NOW.getTime() - 12 * 60_000).toISOString() }, [stage({ key: 'static_analysis', state: 'running', planned: 5, finished: 5 })]));
    });
    expect(sentence()).toContain('검사 5개 중 5개 끝남.');
    expect(screenText()).toContain('시작한 지 15분');
  });
});

describe('keyboard', () => {
  it('every control on a run screen is a native button, link, input or disclosure (the spec drives the stage button with Enter)', async () => {
    await open(() => live({ status: 'failed', finished_at: minutesAgo(1), duration_seconds: 60 }, [stage({ key: 'static_analysis', state: 'failed', reasons: ['tool_not_configured'] })]));
    const panel = document.querySelector('.run-panel')!;
    expect(panel.querySelectorAll('[role="button"], [onclick]').length).toBe(0);
    for (const control of panel.querySelectorAll('button, summary, input, a')) expect((control as HTMLElement).tabIndex).toBeGreaterThanOrEqual(0);
    // The headline links are real buttons that can be reached in order after the status.
    const names = [...panel.querySelectorAll('.run-links button')].map(b => b.textContent);
    expect(names).toEqual([rp.headline.toStages]);
  });
});

describe('the page title for a run opened by address', () => {
  it('names the run state, not the project alone, and drops the percent when the run is not being worked on', async () => {
    await open(() => live({}, RUNNING));
    expect(document.title).toBe(t.pageTitle('분석 중 25% · sample'));
    cleanup();
    await open(() => live({ status: 'recovery_required', version: 8 }, RUNNING));
    expect(document.title).toBe(t.pageTitle(`${t.runs.statusLabels.recovery_required} · sample`));
    cleanup();
    await open(() => live({ status: 'failed', finished_at: minutesAgo(1), duration_seconds: 60 }, [stage({ key: 'build', state: 'failed' })]));
    expect(document.title).toBe(t.pageTitle(`${t.runs.statusLabels.failed} · sample`));
  });
});

describe('a run that is not being worked on does not look as if it were', () => {
  it('no estimate bar, percent or caption on any finished run', async () => {
    for (const status of ['failed', 'partial', 'cancelled', 'completed']) {
      await open(() => live({ status, finished_at: minutesAgo(1), duration_seconds: 60 }, [stage({ key: 'build', state: status === 'completed' ? 'succeeded' : 'failed' })], { estimated_percent: 22 }));
      expect(document.querySelector('progress'), status).toBeNull();
      expect(screenText(), status).not.toContain('22%');
      expect(screenText(), status).not.toContain(rp.estimateNote);
      expect(screenText(), status).toContain('걸린 시간');
      cleanup();
    }
  });

  it('recovery_required: no ticking clock, no estimate, a "running" stage is shown as unconfirmed', async () => {
    const last = minutesAgo(40);
    await open(() => live({ status: 'recovery_required', version: 8 }, [stage({ key: 'source', state: 'succeeded' }), stage({ key: 'code_review', state: 'running', planned: 6, finished: 2 })], { estimated_percent: 60, last_event_at: last }));
    expect(screenText()).not.toContain('시작한 지');
    expect(screenText()).toContain('마지막 진행 기록 ');
    expect(document.querySelector('progress')).toBeNull();
    expect(screenText()).not.toContain('60%');
    const stageRow = screen.getByRole('button', { name: /AI 코드 검토/ });
    expect(stageRow.textContent).toContain(rp.recovery.unconfirmedStage);
    expect(stageRow.textContent).not.toContain('진행 중');
    const before = document.querySelector('.run-now')!.textContent;
    await advance(10 * 60_000);
    expect(document.querySelector('.run-now')!.textContent).toBe(before); // nothing ticks
  });

  it('cancelling: no estimate bar and the running stage reads as being stopped', async () => {
    await open(() => live({ status: 'cancelling', version: 7 }, [stage({ key: 'static_analysis', state: 'running', planned: 5, finished: 1 })]));
    expect(document.querySelector('progress')).toBeNull();
    expect(screen.getByRole('button', { name: /정적 분석/ }).textContent).toContain(rp.recovery.stoppingStage);
  });

  it('an acknowledged cancel is not called quiet before a view as new as the acknowledgement has come back', async () => {
    let view = live({}, RUNNING, { last_event_at: minutesAgo(7) });
    await open(() => view, {}, false, { 'POST /api/v1/runs/run1/cancel': () => json(202, { id: 'run1', status: 'cancel_requested', version: 6, url: null }) });
    expect(screenText()).toContain('새 진행 기록'); // quiet before the cancel
    fireEvent.click(screen.getByRole('button', { name: t.runs.cancel }));
    fireEvent.click(screen.getByRole('button', { name: t.runs.cancelYes }));
    await flush();
    expect(screenText()).not.toContain('새 진행 기록');
    expect(screenText()).not.toContain(rp.quiet.cancelling);
    view = live({ status: 'cancelling', version: 7 }, RUNNING, { last_event_at: minutesAgo(7) });
    await advance(5000);
    expect(screenText()).toContain(rp.quiet.cancelling);
  });
});

describe('the headline reads as one plain sentence', () => {
  it('drops the label\'s trailing qualifier and keeps the hint, while the stage row keeps the full label', async () => {
    await open(() => live({ status: 'failed', finished_at: minutesAgo(1), duration_seconds: 60 }, [stage({ key: 'static_analysis', state: 'failed', reasons: ['tool_not_configured'] })]));
    expect(sentence()).not.toMatch(/[()]/);
    expect(sentence()).toContain('사유: 노드 운영자가 이 분석 도구 경로를 지정하지 않아 실행하지 않음. 도구 메뉴에서 설치 방법을 확인하세요.');
    expect(document.querySelector('.stage-notes')!.textContent).toContain('(미지원, 0건 통과 아님)');
  });
});

describe('quiet notice after a night', () => {
  it('says hours, the date of a record from another day, and the time zone', async () => {
    await open(() => live({}, RUNNING, {}, 21 * 60));
    expect(screenText()).toContain('21시간째 새 진행 기록이 없습니다.');
    expect(screenText()).not.toContain('1260분');
    expect(screenText()).toContain('11월 17일 15:00');
    expect(screenText()).toContain('시간대 기준');
  });
});

describe('the gap link', () => {
  it('says the report is loading while its request is pending, and scrolls on the next frame once opened', async () => {
    const doc = structuredClone(sectioned) as Record<string, any>;
    doc.demo = false;
    doc.run_id = 'run1';
    let release: ((r: Response) => void) | null = null;
    const scroll = vi.fn();
    (Element.prototype as any).scrollIntoView = scroll;
    await open(() => live({ status: 'partial', report: { revision: 1, status: 'partial', sha256: 'a'.repeat(64), url: 'x' }, finished_at: minutesAgo(1), duration_seconds: 60 },
      [stage({ key: 'code_review', state: 'partial', reasons: ['model_not_configured'] })]), {}, false, { 'GET /api/v1/runs/run1/report': () => new Promise<Response>(resolve => { release = resolve; }) });
    fireEvent.click(screen.getByRole('button', { name: rp.headline.toGaps }));
    expect(screen.getByText(rp.headline.gapsLoading)).toBeTruthy();
    await act(async () => { release!(json(200, doc)); });
    await flush();
    scroll.mockClear();
    fireEvent.click(screen.getByRole('button', { name: rp.headline.toGaps }));
    expect(screen.queryByText(rp.headline.gapsLoading)).toBeNull();
    await advance(50); // the next frame
    expect(scroll).toHaveBeenCalled();
  });
});

describe('recover and retry by project state and role', () => {
  const failed = () => live({ status: 'failed', finished_at: minutesAgo(1), duration_seconds: 60 }, [stage({ key: 'build', state: 'failed' })]);
  const recovering = () => live({ status: 'recovery_required', version: 8 }, [stage({ key: 'code_review', state: 'running' })]);
  const archivedAt = '2026-11-17T00:00:00Z';

  it('an archived project says before the click that nothing will run again', async () => {
    await open(recovering, { archived_at: archivedAt });
    expect(screenText()).toContain(rp.recovery.afterArchived);
    expect(screenText()).not.toContain(rp.recovery.after);
    expect(screen.getByRole('button', { name: rp.recovery.recordOnly })).toBeTruthy();
    expect(screen.queryByRole('button', { name: t.runs.recover })).toBeNull();
  });

  it('otherwise the wording is true when the server answers not_queued', async () => {
    await open(recovering);
    expect(screenText()).toContain(rp.recovery.after);
    expect(rp.recovery.after).toContain('다시 실행하지 못하면 확인만 기록되고');
    expect(screen.getByRole('button', { name: t.runs.recover })).toBeTruthy();
  });

  it('retry: offered to a runner, absent in an archived project, explained to a viewer', async () => {
    await open(failed);
    expect(screen.getByRole('button', { name: t.runs.retry })).toBeTruthy();
    cleanup();
    await open(failed, { archived_at: archivedAt });
    expect(screen.queryByRole('button', { name: t.runs.retry })).toBeNull();
    expect(document.querySelector('.run-panel')!.textContent).toContain(t.projectManage.archivedNoRun);
    cleanup();
    await open(failed, { role: 'viewer', can_run: false, can_manage: false });
    expect(screenText()).toContain(rp.who.retry);
  });

  it('a viewer of an archived project is told who can confirm', async () => {
    await open(recovering, { archived_at: archivedAt, role: 'viewer', can_run: false, can_manage: false });
    expect(screenText()).toContain(rp.who.recover);
    expect(screen.queryByLabelText(rp.recovery.check)).toBeNull();
  });
});

describe('the clock after the page was away without a visibility change', () => {
  it('a jump of the system clock (wake from sleep) does not read as no progress before the server answers', async () => {
    let hold = false;
    const last = minutesAgo(4);
    await open(() => live({}, RUNNING, { last_event_at: last }), {}, false, {
      'GET /api/v1/runs/run1': () => (hold ? new Promise<Response>(() => {}) : json(200, live({}, RUNNING, { last_event_at: last }))),
    });
    expect(screenText()).not.toContain('새 진행 기록');
    hold = true;
    await advance(5000); // a poll starts and never answers
    vi.setSystemTime(new Date(Date.now() + 30 * 60_000));
    await advance(5000);
    expect(screenText()).not.toContain('새 진행 기록');
  });
});

describe('switching to another run', () => {
  it('the clock of the run left behind does not tick on the finished run opened next', async () => {
    const done = () => live({ id: 'run2', status: 'completed', finished_at: minutesAgo(100), duration_seconds: 600 }, [stage({ key: 'report', state: 'succeeded' })], {}, 100);
    await open(() => live({}, RUNNING), {}, false, { 'GET /api/v1/runs/run2': () => json(200, done()) });
    expect(screenText()).toContain('시작한 지 12분');
    window.history.replaceState(null, '', '/#/projects/p1/runs/run2');
    await act(async () => { window.dispatchEvent(new PopStateEvent('popstate')); });
    await flush();
    expect(screenText()).toContain('걸린 시간 10분');
    await advance(30 * 60_000);
    expect(screenText()).not.toContain('시작한 지');
    expect(screenText()).toContain('걸린 시간 10분');
    expect(screenText()).not.toContain('새 진행 기록');
  });
});

describe('a partial run whose stages were only skipped', () => {
  it('names the skipped stage and its reason instead of saying nothing', async () => {
    await open(() => live({ status: 'partial', finished_at: minutesAgo(1), duration_seconds: 60 }, [stage({ key: 'source', state: 'succeeded' }), stage({ key: 'documents', state: 'skipped', reasons: ['no_documents'] })]));
    expect(sentence()).toContain('일부만 끝났습니다.');
    expect(sentence()).toContain('제외된 곳: 문서 단계.');
    expect(sentence()).toContain(rp.headline.reportNone);
  });
});

describe('the run screen folds its guidance and keeps the stages that did not succeed in view', () => {
  const MIXED = [stage({ key: 'source', state: 'succeeded' }), stage({ key: 'documents', state: 'skipped', counts: { skipped_policy: 1 }, reasons: ['no_documents'] }),
    stage({ key: 'build', state: 'failed', planned: 1, finished: 1, counts: { failed: 1 }, reasons: ['toolchain_unavailable'] }),
    stage({ key: 'static_analysis', state: 'partial', planned: 4, finished: 4, succeeded: 3, counts: { failed: 1 } })];

  it('a running run: the failed, partial and skipped stage cards are open with their reasons; the estimate note is a title, the guide a link', async () => {
    await open(() => live({}, [...MIXED, stage({ key: 'code_review', state: 'running', planned: 4, finished: 1 })], { estimated_percent: 40 }));
    for (const state of ['failed', 'partial', 'skipped']) {
      const card = document.querySelector(`li.stage.st-${state}`)!;
      expect(card).toBeTruthy();
      expect(inView(card)).toBe(true);
    }
    expect(document.querySelector('li.stage.st-failed')!.textContent).toContain('사유');
    expect(screenText()).not.toContain(rp.estimateNote);
    expect(screen.getByTitle(rp.estimateNote).textContent).toContain(rp.estimate);
    expect(screen.getByRole('link', { name: t.help.label }).getAttribute('href')).toBe(t.help.run);
  });

  it('a finished run with its report: one compact row, the stage list folded, the stages that did not succeed named beside it', async () => {
    const doc = structuredClone(sectioned) as Record<string, any>;
    doc.demo = false;
    doc.run_id = 'run1';
    await open(() => live({ status: 'partial', report: { revision: 1, status: 'partial', sha256: 'a'.repeat(64), url: 'x' }, finished_at: minutesAgo(1), duration_seconds: 60 }, MIXED),
      {}, false, { 'GET /api/v1/runs/run1/report': () => json(200, doc) });
    await flush();
    expect(document.querySelector('.run')!.classList.contains('run-compact')).toBe(true);
    const list = document.querySelector('.run > details.disclosure') as HTMLDetailsElement;
    expect(list.open).toBe(false);
    expect(inView(list.querySelector('li.stage.st-failed')!)).toBe(false);
    const chips = [...list.querySelectorAll(':scope > summary .stage-chip')];
    expect(chips.map(c => c.textContent)).toEqual([['documents', 'skipped'], ['build', 'failed'], ['static_analysis', 'partial']].map(([k, st]) => `${stageName(k!)} ${stageStateText(st!)}`));
    for (const chip of chips) expect(inView(chip)).toBe(true);
    // The hints for a better result: title and count in view, the hints themselves folded.
    const hints = screen.getByRole('group', { name: new RegExp(`^${t.improve.title} · `) }) as HTMLDetailsElement;
    expect(hints.open).toBe(false);
    expect(inView(hints.querySelector(':scope > summary')!)).toBe(true);
    expect(hints.querySelector(':scope > summary')!.textContent).toMatch(/· \d+건$/);
    for (const item of hints.querySelectorAll('li')) expect(inView(item)).toBe(false);
  });
});
