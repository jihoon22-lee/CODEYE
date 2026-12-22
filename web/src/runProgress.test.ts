import { describe, expect, it } from 'vitest';
import { parseRun, type RunView } from './api';
import { announcement, cancelFlow, failureHeadline, recoveryExplanation, formatDurationSeconds, formatSpan, quietNotice, QUIET_AFTER_MS, serverNowMs, statusSentence, timingText } from './runProgress';
import { ko as t } from './locales/ko';
import { runProgressKo as r } from './locales/run-progress-ko';
import { runView } from './test-utils';

const NOW = Date.parse('2026-11-18T03:30:00Z');
const at = (minutesAgo: number) => new Date(NOW - minutesAgo * 60_000).toISOString();

type Stage = { key: string; state: string; planned?: number | null; finished?: number; counts?: Record<string, number>; reasons?: string[] };
const stage = (s: Stage) => ({ planned: null, finished: 0, succeeded: 0, counts: {}, reasons: [], started_at: null, finished_at: null, ...s });

function view(over: Record<string, unknown> = {}, stages: Stage[] | null = [], progress: Record<string, unknown> = {}): RunView {
  const detail = stages === null ? {} : { detail: 'recorded', stages: stages.map(stage), last_event_at: at(1), checked_at: new Date(NOW).toISOString() };
  return parseRun(runView({ created_at: at(30), started_at: at(20), finished_at: null, duration_seconds: null, ...over },
    { plan_revision: 1, completed_tasks: 2, total_tasks: 6, estimated_percent: 33, waiting_reason: null, ...detail, ...progress }));
}
const running = (stages: Stage[], over: Record<string, unknown> = {}) => view({ status: 'running', ...over }, stages);

describe('status sentence', () => {
  it('names the running stage in plain words, with its count', () => {
    expect(statusSentence(running([{ key: 'source', state: 'succeeded' }, { key: 'static_analysis', state: 'running', planned: 5, finished: 2 }])))
      .toBe('분석기를 실행하고 있습니다. 검사 5개 중 2개 끝남.');
    expect(statusSentence(running([{ key: 'code_review', state: 'running', planned: 4, finished: 1 }]))).toBe('AI가 코드를 검토하고 있습니다. 검토 작업 4개 중 1개 끝남.');
    expect(statusSentence(running([{ key: 'source', state: 'running' }]))).toBe(r.stagePhrases.source!.now);
    expect(statusSentence(running([{ key: 'environment', state: 'running' }]))).toBe(r.stagePhrases.environment!.now);
    expect(statusSentence(running([{ key: 'report', state: 'running' }]))).toBe(r.stagePhrases.report!.now);
  });

  it('has no "N of M" when the plan is not confirmed, and none before anything finished', () => {
    expect(statusSentence(running([{ key: 'static_analysis', state: 'running', planned: null, finished: 2 }]))).toBe('분석기를 실행하고 있습니다. 검사 2개 끝남.');
    expect(statusSentence(running([{ key: 'static_analysis', state: 'running', planned: null, finished: 0 }]))).toBe('분석기를 실행하고 있습니다.');
  });

  it('says every running stage when several run together', () => {
    const s = statusSentence(running([{ key: 'static_analysis', state: 'running', planned: 3, finished: 1 }, { key: 'code_review', state: 'running', planned: 2, finished: 0 }]));
    expect(s).toContain('분석기를 실행하고 있습니다. 검사 3개 중 1개 끝남.');
    expect(s).toContain('함께 AI가 코드를 검토하고 있습니다. 검토 작업 2개 중 0개 끝남.');
  });

  it('describes a run without a running stage by its status and what the plan says', () => {
    expect(statusSentence(view({ status: 'preparing' }, []))).toBe(r.preparing);
    expect(statusSentence(view({ status: 'finalizing' }, [{ key: 'report', state: 'waiting' }]))).toBe(r.finalizing);
    expect(statusSentence(running([{ key: 'source', state: 'succeeded' }, { key: 'documents', state: 'plan_pending' }]))).toBe(r.planning);
    expect(statusSentence(running([{ key: 'source', state: 'succeeded' }, { key: 'documents', state: 'waiting' }]))).toBe(r.between);
  });

  it('falls back to the task count when the server records no stages', () => {
    expect(statusSentence(running(null as unknown as Stage[]))).toBe(r.runningUnrecorded(t.runs.tasksValue(2, 6)));
    const none = view({ status: 'running' }, null);
    expect(none.progress.stages).toBeUndefined();
    expect(statusSentence(none)).toBe(r.runningUnrecorded(t.runs.tasksValue(2, 6)));
  });

  it('reads a queued run from its waiting reason and never shows an unknown code', () => {
    const queued = (reason: string | null) => view({ status: 'queued', started_at: null }, [], { waiting_reason: reason, plan_revision: null, estimated_percent: null });
    expect(statusSentence(queued('capacity_full'))).toBe(t.runs.waitingLabels.capacity_full);
    expect(statusSentence(queued('node_stale'))).toBe(t.runs.waitingLabels.node_stale);
    expect(statusSentence(queued(null))).toBe(r.queued);
    const unknown = statusSentence(queued('quota_of_the_future'));
    expect(unknown).toBe(r.queuedUnknownReason);
    expect(unknown).not.toContain('quota_of_the_future');
  });

  it('never shows a raw unknown stage key or status, and does not read an unknown status as success', () => {
    const s = statusSentence(running([{ key: 'telepathy', state: 'running', planned: 2, finished: 0 }]));
    expect(s).toBe(r.stageUnknownNow);
    expect(s).not.toContain('telepathy');
    expect(statusSentence(view({ status: 'hovering' }, []))).toBe(r.unknownStatus);
    expect(announcement(view({ status: 'hovering' }, []))).toBe(r.unknownStatus);
  });

  it('describes the cancel states and finished runs', () => {
    expect(statusSentence(view({ status: 'cancel_requested' }, []))).toBe(r.cancelRequested);
    expect(statusSentence(view({ status: 'cancelling' }, []))).toBe(r.cancelling);
    expect(statusSentence(view({ status: 'completed' }, []))).toBe(r.completed);
    expect(statusSentence(view({ status: 'completed', report: { revision: 1 } }, []))).toBe(r.completedReport);
  });

  it('announces a change of stage but not a change of the count', () => {
    const a = announcement(running([{ key: 'static_analysis', state: 'running', planned: 5, finished: 2 }]));
    const b = announcement(running([{ key: 'static_analysis', state: 'running', planned: 5, finished: 3 }, { key: 'documents', state: 'succeeded' }]));
    expect(a).toBe(b);
    expect(announcement(running([{ key: 'code_review', state: 'running', planned: 2, finished: 0 }]))).not.toBe(a);
    expect(announcement(null)).toBe(r.loading);
  });
});

describe('elapsed time', () => {
  it('counts from the start for a running run and from the queue event for a queued one', () => {
    expect(timingText(running([]), NOW)).toBe('시작한 지 20분');
    const queued = view({ status: 'queued', started_at: null, created_at: at(90) }, []);
    expect(timingText(queued, NOW)).toBe('대기 1분째'); // the latest event, a minute ago, not the request 90 minutes ago
    expect(timingText(view({ status: 'queued', started_at: null }, null), NOW)).toBe('대기 30분째'); // no stage record: from the request
  });

  it('reads a run that began a moment ago without a number', () => {
    expect(timingText(running([], { started_at: new Date(NOW - 20_000).toISOString() }), NOW)).toBe(r.timing.runningJustNow);
  });

  it('shows how long a finished run took, and nothing when the server did not say', () => {
    expect(timingText(view({ status: 'failed', finished_at: at(1), duration_seconds: 750 }, []), NOW)).toBe('걸린 시간 12분 30초');
    expect(timingText(view({ status: 'completed', finished_at: at(1), duration_seconds: 45 }, []), NOW)).toBe('걸린 시간 45초');
    expect(timingText(view({ status: 'completed', finished_at: at(1), duration_seconds: 7500 }, []), NOW)).toBe('걸린 시간 2시간 5분');
    expect(timingText(view({ status: 'failed', duration_seconds: null }, []), NOW)).toBeNull();
  });

  it('shows nothing for an older server without times', () => {
    const old = parseRun(runView({ status: 'running' }));
    expect(timingText(old, NOW)).toBeNull();
  });

  it('formats spans by the grain a person reads', () => {
    expect(formatSpan(30_000)).toBe('1분 미만');
    expect(formatSpan(12 * 60_000 + 59_000)).toBe('12분');
    expect(formatSpan(125 * 60_000)).toBe('2시간 5분');
    expect(formatSpan(180 * 60_000)).toBe('3시간');
    expect(formatSpan((3 * 24 + 4) * 3_600_000)).toBe('3일 4시간');
    expect(formatDurationSeconds(59)).toBe('59초');
    expect(formatDurationSeconds(3600)).toBe('1시간');
  });

  it('anchors to the server clock, not the browser clock', () => {
    const run = running([]);
    // The browser runs 10 minutes ahead of the server: the view arrived at browser time NOW+10min.
    const viewAt = NOW + 10 * 60_000;
    expect(serverNowMs(run, viewAt, viewAt + 5_000)).toBe(NOW + 5_000);
    expect(timingText(run, serverNowMs(run, viewAt, viewAt))).toBe('시작한 지 20분');
    // Without a server reading the browser clock stands in.
    expect(serverNowMs(view({ status: 'running' }, null), 5, 99)).toBe(99);
  });
});

describe('no new progress', () => {
  const quiet = (stages: Stage[], minutesQuiet: number, over: Record<string, unknown> = {}) => {
    const run = running(stages, over);
    run.progress.stages!.last_event_at = at(minutesQuiet);
    return run;
  };

  it('appears only after the stage threshold and says when the last record was', () => {
    const stages = [{ key: 'static_analysis', state: 'running' }];
    expect(quietNotice(quiet(stages, 4), NOW, true)).toBeNull();
    const notice = quietNotice(quiet(stages, 7), NOW, true);
    expect(notice?.quietMs).toBe(7 * 60_000);
    expect(notice?.lastAt.toISOString()).toBe(at(7));
  });

  it('waits longer for a model review than for discovery', () => {
    expect(QUIET_AFTER_MS.code_review).toBeGreaterThan(QUIET_AFTER_MS.environment!);
    expect(quietNotice(quiet([{ key: 'environment', state: 'running' }], 4), NOW, true)).not.toBeNull();
    expect(quietNotice(quiet([{ key: 'code_review', state: 'running' }], 10), NOW, true)).toBeNull();
    expect(quietNotice(quiet([{ key: 'code_review', state: 'running' }], 16), NOW, true)).not.toBeNull();
    // Several running stages: the longest threshold counts.
    expect(quietNotice(quiet([{ key: 'environment', state: 'running' }, { key: 'code_review', state: 'running' }], 10), NOW, true)).toBeNull();
  });

  it('treats an unknown stage as one that may be quiet for long', () => {
    expect(quietNotice(quiet([{ key: 'telepathy', state: 'running' }], 12), NOW, true)).toBeNull();
    expect(quietNotice(quiet([{ key: 'telepathy', state: 'running' }], 16), NOW, true)).not.toBeNull();
  });

  it('is absent when this page has not heard from the server, and for runs nobody is working on', () => {
    expect(quietNotice(quiet([{ key: 'static_analysis', state: 'running' }], 30), NOW, false)).toBeNull();
    for (const status of ['queued', 'completed', 'failed', 'recovery_required', 'hovering']) {
      expect(quietNotice(quiet([{ key: 'static_analysis', state: 'running' }], 300, { status }), NOW, true)).toBeNull();
    }
    const noRecord = running([{ key: 'static_analysis', state: 'running' }]);
    noRecord.progress.stages!.last_event_at = null;
    expect(quietNotice(noRecord, NOW, true)).toBeNull();
    expect(quietNotice(view({ status: 'running' }, null), NOW, true)).toBeNull();
  });

  it('marks a quiet cancel', () => {
    expect(quietNotice(quiet([], 4, { status: 'cancelling' }), NOW, true)?.cancelling).toBe(true);
    expect(quietNotice(quiet([], 2, { status: 'cancelling' }), NOW, true)).toBeNull();
  });
});

describe('failure headline', () => {
  const ended = (status: string, stages: Stage[], over: Record<string, unknown> = {}) => view({ status, finished_at: at(1), duration_seconds: 60, ...over }, stages);

  it('names the first stage that did not succeed and its reason in the catalog words, with the hint', () => {
    const h = failureHeadline(ended('failed', [
      { key: 'source', state: 'succeeded' },
      { key: 'static_analysis', state: 'failed', reasons: ['tool_not_configured'], counts: { failed: 1 } },
      { key: 'code_review', state: 'failed', reasons: ['model_not_configured'] },
    ]));
    expect(h.stageKey).toBe('static_analysis');
    expect(h.text).toContain('분석이 실패했습니다.');
    expect(h.text).toContain('정적 분석 단계');
    expect(h.text).toContain('도구 메뉴에서 설치 방법을 확인하세요');
    expect(h.text).not.toContain('tool_not_configured');
  });

  it('says what part of a partial run did not finish and that the report is still there', () => {
    const stages = [{ key: 'static_analysis', state: 'succeeded' }, { key: 'code_review', state: 'partial', reasons: ['model_not_configured'], counts: { timed_out: 2 } }];
    const withReport = failureHeadline(ended('partial', stages, { report: { revision: 1 } }));
    expect(withReport.stageKey).toBe('code_review');
    expect(withReport.text).toContain('일부만 끝났습니다.');
    expect(withReport.text).toContain('끝나지 못한 곳: AI 코드 검토 단계.');
    expect(withReport.text).toContain('시간 초과 2건.');
    expect(withReport.text).toContain(r.headline.reportKept);
    expect(failureHeadline(ended('partial', stages)).text).toContain(r.headline.reportNone);
  });

  it('covers a cancelled run, a recovery wait and a run status the server may add', () => {
    expect(failureHeadline(ended('cancelled', [{ key: 'build', state: 'cancelled' }])).text).toBe('분석이 취소되었습니다. 멈춘 곳: 빌드 단계.');
    expect(failureHeadline(ended('cancelled', [{ key: 'build', state: 'cancelled' }], { report: { revision: 1 } })).text).toContain(r.headline.reportSoFar);
    // A run that asked for an analysis the service no longer does says to start again, and names no stage.
    expect(failureHeadline(ended('cancelled', [{ key: 'source', state: 'cancelled', reasons: ['profile_replaced'] }]))).toEqual({
      text: '분석 방식이 바뀌어 다시 시작해야 합니다.', lead: '분석 방식이 바뀌어 다시 시작해야 합니다.', rest: '', stageKey: null });
    expect(failureHeadline(ended('recovery_required', [{ key: 'code_review', state: 'running' }])).text).toBe(`${r.headline.recovery} 마지막 단계: AI 코드 검토 단계.`);
    expect(failureHeadline(ended('timed_out', [{ key: 'test', state: 'failed', counts: { timed_out: 1 } }])).text).toContain(r.headline.timedOut);
  });

  it('is honest when no stage says where it stopped, and never shows an unknown code raw', () => {
    expect(failureHeadline(ended('failed', null as unknown as Stage[])).text).toBe(`${r.headline.failed} ${r.headline.noStage}`);
    const h = failureHeadline(ended('failed', [{ key: 'telepathy', state: 'failed', reasons: ['mind_blocked'] }]));
    expect(h.text).toContain(r.stageNounUnknown);
    expect(h.text).toContain(r.headline.reasonUnknown);
    expect(h.text).not.toContain('telepathy');
    expect(h.text).not.toContain('mind_blocked');
    // A stage state this screen does not know is where it stopped only when no failure is named.
    expect(failureHeadline(ended('failed', [{ key: 'build', state: 'exploded' }])).stageKey).toBe('build');
  });

  // TC-1181: the recovery headline says which of the two things happened, and names a last stage
  // only while one is still recorded as running. A run whose stages all ended (a real run: every
  // task finished, one model-call task was failed because its cleanup was unconfirmed, and an
  // earlier stage had failed on its own) names no stage at all.
  it('says why a run waits for recovery and never names a stage that was not cut short', () => {
    const allEnded = [
      { key: 'source', state: 'succeeded' },
      { key: 'build', state: 'failed', reasons: ['build_failed'] },
      { key: 'static_analysis', state: 'succeeded' },
      { key: 'code_review', state: 'failed', reasons: ['handler_error'] },
      { key: 'report', state: 'succeeded' },
    ];
    const cleanup = { recovery: { attempt_id: 'a1', cause: 'cleanup_unconfirmed', cleanup_notes: [{ task_key: 'review.verify.t002', code: 'escaped_descendant_alive' }] } };
    const h = failureHeadline(ended('recovery_required', allEnded, cleanup));
    expect(h.text).toBe(r.headline.recoveryCleanup);
    expect(h.stageKey).toBeNull();
    expect(h.text).not.toContain(r.stageNoun('빌드'));
    const lost = failureHeadline(ended('recovery_required', [{ key: 'source', state: 'succeeded' }, { key: 'static_analysis', state: 'running' }, { key: 'code_review', state: 'running' }],
      { recovery: { attempt_id: 'a1', cause: 'lease_expired', cleanup_notes: [] } }));
    expect(lost.lead).toBe(r.headline.recoveryUnresponsive);
    expect(lost.rest).toBe('마지막 단계: AI 코드 검토 단계.');
    expect(lost.stageKey).toBe('code_review');
    // A cause this screen does not know reads as the neutral sentence.
    expect(failureHeadline(ended('recovery_required', allEnded, { recovery: { attempt_id: 'a1', cause: 'meteor', cleanup_notes: [] } })).text).toBe(r.headline.recovery);
  });

  it('explains the recovery by cause, with each note in plain words and unknown codes neutral', () => {
    const ended2 = (recovery: unknown) => view({ status: 'recovery_required', recovery }, []);
    const lost = recoveryExplanation(ended2({ attempt_id: 'a', cause: 'lease_expired', cleanup_notes: [] }));
    expect(lost.what).toBe(r.recovery.whatUnresponsive);
    expect(lost.notes).toEqual([]);
    expect(lost.notesMissing).toBe(false);
    const unconfirmed = recoveryExplanation(ended2({ attempt_id: 'a', cause: 'cleanup_unconfirmed', cleanup_notes: [
      { task_key: 'review.verify.t002', code: 'escaped_descendant_alive' }, { code: 'journal_torn' }, { code: 'from_the_future' }] }));
    expect(unconfirmed.what).toBe(r.recovery.whatCleanup);
    expect(unconfirmed.notes.map(n => n.text)).toEqual([r.recovery.notes.escaped_descendant_alive, r.recovery.notes.journal_torn, r.recovery.noteUnknown]);
    expect(unconfirmed.notes[0]).toMatchObject({ task: 'review.verify.t002', code: 'escaped_descendant_alive' });
    expect(unconfirmed.notes[1]!.task).toBeNull();
    expect(recoveryExplanation(ended2({ attempt_id: 'a', cause: 'cleanup_unconfirmed', cleanup_notes: [] })).notesMissing).toBe(true);
    // A server that does not send the field.
    expect(recoveryExplanation(view({ status: 'recovery_required' }, [])).what).toBe(r.recovery.what);
    expect(recoveryExplanation(null).what).toBe(r.recovery.what);
    // Every code of the closed set has its own plain sentence; none carries system terms.
    for (const text of Object.values(r.recovery.notes)) expect(text).not.toMatch(/recovery_required|lease|프로세스 그룹|_/);
  });

  it('keeps the detail of a reason code', () => {
    const h = failureHeadline(ended('failed', [{ key: 'source', state: 'failed', reasons: ['source_unreachable'] }]));
    expect(h.text).toContain('네트워크를 확인하고 다시 시도하세요');
  });
});

describe('cancel flow', () => {
  it('follows the status', () => {
    expect(cancelFlow('cancel_requested')?.map(s => s.state)).toEqual(['current', 'todo', 'todo']);
    expect(cancelFlow('cancelling')?.map(s => s.state)).toEqual(['done', 'current', 'todo']);
    expect(cancelFlow('cancelling')?.[1]?.detail).toBe(r.cancelFlow.stoppingNow);
    for (const status of ['queued', 'running', 'cancelled', 'recovery_required', 'hovering']) expect(cancelFlow(status)).toBeNull();
  });
});
