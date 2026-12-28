// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { StageList } from './StageView';
import progressExample from '../../examples/run-stages.json';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import example from '../../examples/report-stages.json';
import { RUN_BODY, parseRun } from './api';
import { stagedReport } from './analysis/testReports';
import { backend, flush, renderApp } from './harness';
import { analysisStagesKo } from './locales/analysis-stages-ko';
import { ko as t } from './locales/ko';
import { runProgressKo as rp } from './locales/run-progress-ko';
import { QUIET_AFTER_MS, quietNotice } from './runProgress';
import { PROJECT, json, runView, type Call } from './test-utils';

const k = analysisStagesKo.choice;
const NOW = new Date('2026-12-22T04:00:00Z');
const ago = (minutes: number) => new Date(NOW.getTime() - minutes * 60_000).toISOString();
beforeEach(() => { vi.useFakeTimers(); vi.setSystemTime(NOW); });
afterEach(() => { cleanup(); vi.useRealTimers(); });

const KEYS = ['source', 'environment', 'documents', 'build', 'static_analysis', 'structure', 'checklist', 'test', 'code_review', 'conformance', 'app', 'load', 'recheck', 'summary'];
type StageOver = Record<string, Record<string, unknown>>;
const stageList = (over: StageOver) => KEYS.map(key => ({ key, state: 'waiting', planned: key === 'source' ? null : 1, finished: 0, succeeded: 0, counts: {}, reasons: [], started_at: null, finished_at: null, ...over[key] }));
const DONE = (from: number, to: number) => ({ state: 'succeeded', finished: 1, succeeded: 1, started_at: ago(from), finished_at: ago(to) });
const stagedRun = (over: StageOver, run: Record<string, unknown> = {}, progress: Record<string, unknown> = {}) => runView(
  { status: 'running', created_at: ago(70), started_at: ago(69), finished_at: null, duration_seconds: null, ...run },
  { stage: 'running', waiting_reason: null, total_tasks: 30, completed_tasks: 9, estimated_percent: 30, plan_revision: 1, detail: 'recorded', stages: stageList(over), last_event_at: ago(1), checked_at: ago(0), ...progress });

const SETUP = {
  is_admin: false, service_origin: null, model: { configured: true, id: 'm', probe: null }, git: { available: true, hosts: ['github.com'] }, readable_folders: ['/home/me'],
  analysis_defaults: { local: { send_source_to_model: true, run_build_scripts: true, fetch_dependencies: true }, git: { send_source_to_model: true, run_build_scripts: false, fetch_dependencies: true } },
  tools: null, github: { enabled: true, host: 'github.com', token: false, account: null, source: null, reason: null }, offline: false,
};
const open = async (project: Record<string, unknown>, over: Record<string, (call: Call) => Response | undefined> = {}, hash = '#/projects/p1', setup: unknown = SETUP) => {
  const app = renderApp(backend({ 'GET /api/v1/setup': () => json(200, setup), 'GET /api/v1/projects': () => json(200, { items: [{ ...PROJECT, ...project }], next_cursor: null }), ...over }), { hash });
  await flush();
  return app;
};
const openRun = (run: unknown, over: Record<string, (call: Call) => Response | undefined> = {}) => open({}, { 'GET /api/v1/runs/run1': () => json(200, run), ...over }, '#/projects/p1/runs/run1');
it('groups the activity by phase, keeps a partial result and opens its actual records', () => {
  const summary = parseRun(progressExample).progress.stages!;
  render(<StageList summary={summary} runStatus="running" />);
  const phases = screen.getByRole('list', { name: analysisStagesKo.phaseList });
  expect([...phases.children]).toHaveLength(6);
  const prepare = within(phases).getByText(analysisStagesKo.phases.preparation).closest('summary')!;
  expect(prepare.textContent).toContain(analysisStagesKo.recordStatus.partial);
  fireEvent.click(prepare);
  expect(prepare.closest('details')!.open).toBe(true);
  expect(within(prepare.closest('details')!).getAllByRole('button')).toHaveLength(2);
});

const rows = () => [...document.querySelectorAll<HTMLElement>('ol.stages > li')];
const rowOf = (name: string) => rows().find(r => r.querySelector('strong')!.textContent === name)!;
const ON = { send_source_to_model: true, run_build_scripts: true, fetch_dependencies: true };

describe('a running staged analysis', () => {
  it('lists the thirteen stages in order after the source, marks the one at work and says how the ended ones went', async () => {
    await openRun(stagedRun({
      source: { state: 'succeeded', started_at: ago(69), finished_at: ago(68) }, environment: DONE(68, 60), documents: DONE(60, 48),
      build: { state: 'skipped', finished: 1, counts: { skipped_policy: 1 }, reasons: ['repository_code_not_allowed'], started_at: ago(48), finished_at: ago(48) },
      static_analysis: { state: 'partial', planned: 9, finished: 9, succeeded: 8, counts: { failed: 1 }, started_at: ago(48), finished_at: ago(20) },
      structure: { state: 'running', planned: 5, finished: 3, succeeded: 3, started_at: ago(20) },
    }));
    expect(rows().map(r => r.querySelector('strong')!.textContent)).toEqual(KEYS.map(key => analysisStagesKo.names[key]));
    expect(rowOf('구조 분석').getAttribute('aria-current')).toBe('step');
    expect(rows().filter(r => r.hasAttribute('aria-current'))).toHaveLength(1);
    // A stage with more than one task says how far it is.
    expect(rowOf('구조 분석').textContent).toContain('5개 중 3개 끝남');
    expect(document.querySelector('.run-sentence')!.textContent).toBe(`${analysisStagesKo.phrases.structure!.now} 작업 5개 중 3개 끝남.`);
    expect(rowOf('환경 파악').textContent).toContain('✓ 끝남');
    expect(rowOf('환경 파악').textContent).toContain('걸린 시간 8분');
    expect(rowOf('빌드·실행 준비').textContent).toContain('✕ 못 함');
    expect(rowOf('빌드·실행 준비').textContent).toContain('저장소의 빌드 스크립트 실행');
    expect(rowOf('정적 분석').textContent).toContain(t.stages.states.partial);
    expect(rowOf('코드 검토').textContent).toContain(t.stages.states.waiting);
  });

  it('takes the first stage at work as the current one: a later stage whose tool ran ahead only says so', async () => {
    await openRun(stagedRun({
      source: { state: 'succeeded', started_at: ago(12), finished_at: ago(11) }, environment: DONE(11, 5), documents: { state: 'running', started_at: ago(5) },
      static_analysis: { state: 'running', planned: 10, finished: 1, succeeded: 1, started_at: ago(12) }, build: { state: 'plan_pending', planned: null },
    }));
    expect(rows().filter(r => r.hasAttribute('aria-current')).map(r => r.querySelector('strong')!.textContent)).toEqual(['문서 읽기']);
    expect(rowOf('정적 분석').textContent).toContain(analysisStagesKo.ahead);
    expect(rowOf('정적 분석').textContent).toContain('10개 중 1개 끝남');
    expect(rowOf('정적 분석').textContent).not.toContain('진행 중');
    expect(rowOf('빌드·실행 준비').textContent).toContain('◷ 대기');
    expect(document.querySelector('.run-sentence')!.textContent).toBe(analysisStagesKo.phrases.documents!.now);
  });

  it('counts nothing for a stage with one task and keeps a stage without tasks in its place', async () => {
    await openRun(stagedRun({ environment: DONE(68, 60), code_review: { state: 'running', started_at: ago(9) }, load: { state: 'no_tasks', planned: 0 } }));
    expect(document.querySelector('.run-sentence')!.textContent).toBe(analysisStagesKo.phrases.code_review!.now);
    expect(rowOf('코드 검토').textContent).not.toContain('개 중');
    expect(rows()).toHaveLength(14);
    expect(rowOf('부하 테스트').textContent).toContain(t.stages.states.no_tasks);
  });

  // The record's word comes with an ended stage (TC-1774): that its tasks ended says nothing of what
  // it could do. A server or node that sends none leaves the stage as ended.
  it('says what the record of an ended stage says, in the words of the report', async () => {
    const record = (status: string, more = {}) => ({ ...DONE(60, 50), record_status: status, conversation: null, ...more });
    await openRun(stagedRun({
      environment: record('done'), documents: record('partial'), build: record('not_done'), checklist: record('not_applicable'), structure: DONE(50, 40),
      static_analysis: record('done', { state: 'partial', planned: 9, finished: 9, succeeded: 8, counts: { failed: 1 }, reasons: ['staticcheck_failed'] }),
      test: { state: 'running', started_at: ago(9), record_status: null, conversation: null },
    }));
    expect(['환경 파악', '문서 읽기', '빌드·실행 준비', '점검 목록 작성', '정적 분석', '구조 분석'].map(name => rowOf(name).querySelector('.stage-toggle > span')!.textContent))
      .toEqual(['✓ 했음', '△ 일부', '✕ 못 함', '– 해당 없음', '✓ 했음', '✓ 끝남']);
    // A tool that failed stays beside the word.
    expect(rowOf('정적 분석').querySelector('.stage-notes')!.textContent).toContain(t.stages.countLabels.failed);
    expect(rowOf('빌드·실행 준비').className).toContain('st-skipped');
    expect(document.querySelector('.stages')!.textContent).not.toContain('성공');
  });

  it('counts a stage whose record says it was not done among the ones a run left undone', async () => {
    const all = Object.fromEntries(KEYS.map(key => [key, { ...DONE(60, 50), record_status: key === 'source' ? null : 'done', conversation: null }]));
    const stages = stageList({ ...all, build: { ...all.build, record_status: 'partial' }, app: { ...all.app, record_status: 'not_done' }, load: { ...all.load, record_status: 'not_applicable' } });
    await open({ last_run: { id: 'run1', status: 'completed' }, activity: { run: { id: 'run1', status: 'completed', requested_at: ago(70) }, other_active_runs: 0, detail: 'recorded', stages, last_event_at: ago(1), checked_at: ago(0), waiting_reason: null, last_report: null } }, {}, '#/projects');
    expect(document.querySelector('.activity')!.textContent).toContain(analysisStagesKo.undone('빌드·실행 준비, 앱 실행·QA'));
    cleanup();
    await openRun(stagedRun(Object.fromEntries(stages.map(x => [x.key, x])), { status: 'partial', finished_at: ago(1), duration_seconds: 60 }));
    expect(document.querySelector('.run-headline')!.textContent).toContain(rp.headline.notFinished('빌드·실행 준비, 앱 실행·QA'));
  });

  it('names the one stage the record left undone in the project list', async () => {
    const all = Object.fromEntries(KEYS.map(key => [key, { ...DONE(60, 50), record_status: key === 'source' ? null : 'done', conversation: null }]));
    await open({ last_run: { id: 'run1', status: 'completed' }, activity: { run: { id: 'run1', status: 'completed', requested_at: ago(70) }, other_active_runs: 0, detail: 'recorded',
      stages: stageList({ ...all, app: { ...all.app, record_status: 'not_done' } }), last_event_at: ago(1), checked_at: ago(0), waiting_reason: null, last_report: null } }, {}, '#/projects');
    expect(document.querySelector('.activity')!.textContent).toContain(analysisStagesKo.undone('앱 실행·QA'));
  });

  it('says which of its conversations a stage holds, in its row and in the sentence', async () => {
    await openRun(stagedRun({ environment: DONE(68, 60), code_review: { state: 'running', started_at: ago(9), record_status: null, conversation: { number: 3, total: 8 } } }));
    expect(rowOf('코드 검토').textContent).toContain('8묶음 중 3번째');
    expect(document.querySelector('.run-sentence')!.textContent).toBe(`${analysisStagesKo.phrases.code_review!.now} 8묶음 중 3번째.`);
    expect(document.querySelector('[aria-live] ')!.textContent).not.toContain('3번째');
  });

  it('waits longer before it calls a long stage quiet than it does for the earlier analysis', () => {
    const quiet = (key: string, minutes: number) => quietNotice(parseRun(stagedRun({ [key]: { state: 'running', started_at: ago(minutes) } }, {}, { last_event_at: ago(minutes) })), NOW.getTime(), true);
    expect(quiet('environment', 25)).toBeNull();
    expect(quiet('environment', 31)).not.toBeNull();
    expect(quiet('test', 50)).toBeNull();
    expect(quiet('code_review', 50)).toBeNull();
    expect(quiet('code_review', 61)).not.toBeNull();
    expect(quiet('app', 50)).toBeNull();
    expect(quiet('app', 61)).not.toBeNull();
    // A stage that tells each of its conversations is quiet after one.
    const telling = parseRun(stagedRun({ code_review: { state: 'running', started_at: ago(90), record_status: null, conversation: { number: 2, total: 8 } } }, {}, { last_event_at: ago(31) }));
    expect(quietNotice(telling, NOW.getTime(), true)).not.toBeNull();
    expect(QUIET_AFTER_MS.code_review).toBe(15 * 60_000);
  });

  it('names the stages in the project list the same way', async () => {
    const stages = stageList({ environment: DONE(60, 50), conformance: { state: 'running', started_at: ago(5) } });
    await open({ last_run: { id: 'run1', status: 'running' }, activity: { run: { id: 'run1', status: 'running', requested_at: ago(70) }, other_active_runs: 0, detail: 'recorded', stages, last_event_at: ago(1), checked_at: ago(0), waiting_reason: null, last_report: null } }, {}, '#/projects');
    expect(document.querySelector('.activity')!.textContent).toContain(t.stages.activeNow(analysisStagesKo.names.conformance!));
  });

  it('says in one sentence how many stages an ended staged run left undone, in the run and in the project list', async () => {
    const left = { state: 'skipped', finished: 1, counts: { skipped_policy: 1 }, reasons: ['repository_code_not_allowed'] };
    const ended = { ...Object.fromEntries(KEYS.map(key => [key, DONE(60, 50)])), build: left, static_analysis: { ...DONE(60, 50), state: 'partial' }, app: left };
    const undone = '빌드·실행 준비, 정적 분석, 앱 실행·QA';
    await openRun(stagedRun(ended, { status: 'partial', finished_at: ago(1), duration_seconds: 60 }));
    expect(document.querySelector('.run-headline')!.textContent).toContain(rp.headline.notFinished(undone));
    cleanup();
    await open({ last_run: { id: 'run1', status: 'partial' }, activity: { run: { id: 'run1', status: 'partial', requested_at: ago(70) }, other_active_runs: 0, detail: 'recorded', stages: stageList(ended), last_event_at: ago(1), checked_at: ago(0), waiting_reason: null, last_report: null } }, {}, '#/projects');
    expect(document.querySelector('.activity')!.textContent).toBe(`△ 일부만 완료 · ${analysisStagesKo.undone(undone)}`);
  });

  it('names where a cancelled staged run stopped, not a stage it left out on the way', async () => {
    await openRun(stagedRun({ build: { state: 'skipped', finished: 1, reasons: ['repository_code_not_allowed'] }, code_review: { state: 'cancelled', finished: 1, started_at: ago(9), finished_at: ago(8) } },
      { status: 'cancelled', finished_at: ago(8), duration_seconds: 60 }));
    expect(document.querySelector('.run-headline')!.textContent).toContain(rp.headline.failedAt(rp.stageNoun('코드 검토')));
  });

  it('keeps the earlier analysis as it was: its own names, only the stages with work', async () => {
    const stages = ['source', 'environment', 'documents', 'static_analysis', 'code_review', 'report'].map(key => ({ key, state: key === 'documents' ? 'no_tasks' : key === 'code_review' ? 'running' : key === 'report' ? 'waiting' : 'succeeded',
      planned: 6, finished: 2, succeeded: 2, counts: {}, reasons: [], started_at: ago(5), finished_at: null }));
    await openRun(stagedRun({}, {}, { stages }));
    expect(rows().map(r => r.querySelector('strong')!.textContent)).toEqual(['source', 'environment', 'static_analysis', 'code_review', 'report'].map(key => t.stages.names[key]));
    expect(document.querySelector('ol.stages-numbered')).toBeNull();
    expect(document.querySelector('.run-sentence')!.textContent).toBe(`${rp.stagePhrases.code_review!.now} 검토 작업 6개 중 2개 끝남.`);
  });

  // TC-1795: an analyzer the node lacks leaves the tasks of static analysis partly finished. The
  // stage is done all the same: the run, the report and the project list say so.
  describe('with a tool that could not run', () => {
    const all = Object.fromEntries(KEYS.map(key => [key, { ...DONE(60, 50), record_status: key === 'source' ? null : 'done' }]));
    const tool: StageOver = { ...all, static_analysis: { ...all.static_analysis, state: 'partial', planned: 8, finished: 8, succeeded: 7, counts: { unsupported: 1 }, reasons: ['tool_not_configured'] } };
    const headline = () => document.querySelector('.run-headline')!.textContent!;
    const activity = async (stages: StageOver) => {
      await open({ last_run: { id: 'run1', status: 'partial' }, activity: { run: { id: 'run1', status: 'partial', requested_at: ago(70) }, other_active_runs: 0, detail: 'recorded', stages: stageList(stages), last_event_at: ago(1), checked_at: ago(0), waiting_reason: null, last_report: null } }, {}, '#/projects');
      return document.querySelector('.activity')!.textContent;
    };
    const reportWith = (stages: Record<string, { status: string; reason?: string }>) => {
      const d = stagedReport(example, 'run1') as any;
      for (const s of d.analysis.stages) { delete s.reason; delete s.unblock; Object.assign(s, { status: 'done' }, stages[s.id]); }
      return d;
    };

    it('names the stages whose record is unfinished, with the reason their report gives', async () => {
      const stages = { ...tool, app: { ...tool.app, record_status: 'partial' }, recheck: { ...tool.recheck, record_status: 'partial' } };
      const why = '시간이 모자라 빈 파일을 넣어 보지 못했다';
      const report = reportWith({ app: { status: 'partial', reason: why }, recheck: { status: 'partial', reason: '상한을 넘은 문제가 남았다' } });
      await openRun(stagedRun(stages, { status: 'partial', finished_at: ago(1), duration_seconds: 60, report: { revision: 1 } }), { 'GET /api/v1/runs/run1/report': () => json(200, report) });
      expect(headline()).toBe(`${rp.headline.partial} 끝나지 못한 곳: 앱 실행·QA, 문제 재확인. 앱 실행·QA의 사유: ${why}. ${rp.headline.reportKept}`);
      cleanup();
      expect(await activity(stages)).toContain(analysisStagesKo.undone('앱 실행·QA, 문제 재확인'));
    });

    it('gives the tool\'s reason to no stage before the report is read', async () => {
      await openRun(stagedRun({ ...tool, static_analysis: { ...tool.static_analysis, record_status: 'partial' } }, { status: 'partial', finished_at: ago(1), duration_seconds: 60 }));
      expect(headline()).toBe(`${rp.headline.partial} ${rp.headline.notFinished(rp.stageNoun('정적 분석'))} ${rp.headline.reportNone}`);
    });

    it('blames no stage when every one of them is done', async () => {
      const report = reportWith({ load: { status: 'not_applicable', reason: '서버가 없다' } });
      await openRun(stagedRun({ ...tool, load: { ...tool.load, record_status: 'not_applicable' } }, { status: 'partial', finished_at: ago(1), duration_seconds: 60, report: { revision: 1 } }), { 'GET /api/v1/runs/run1/report': () => json(200, report) });
      expect(headline()).toBe(`${rp.headline.partial} ${analysisStagesKo.toolsOnly} ${rp.headline.reportKept}`);
      cleanup();
      expect(await activity(tool)).toBe('△ 일부만 완료');
    });

    it('believes the report where the run view has no record of a stage', async () => {
      const unsaid = Object.fromEntries(Object.entries(tool).map(([key, x]) => [key, { ...x, record_status: null }]));
      await openRun(stagedRun(unsaid, { status: 'partial', finished_at: ago(1), duration_seconds: 60, report: { revision: 1 } }), { 'GET /api/v1/runs/run1/report': () => json(200, reportWith({ app: { status: 'not_done', reason: '앱이 뜨지 않는다' } })) });
      expect(headline()).toContain(`끝나지 못한 곳: ${rp.stageNoun('앱 실행·QA')}. 사유: 앱이 뜨지 않는다.`);
    });

    it('is not where a cancelled run stopped', async () => {
      await openRun(stagedRun({ ...tool, code_review: { state: 'cancelled', finished: 1, started_at: ago(9), finished_at: ago(8) } }, { status: 'cancelled', finished_at: ago(8), duration_seconds: 60 }));
      expect(headline()).toContain(rp.headline.failedAt(rp.stageNoun('코드 검토')));
    });
  });

  it('leads from the headline of an unfinished staged run to what its report could not do', async () => {
    const ended = Object.fromEntries(KEYS.map(key => [key, DONE(60, 50)]));
    const run = stagedRun({ ...ended, app: { state: 'skipped', finished: 1, counts: { skipped_policy: 1 }, reasons: ['repository_code_not_allowed'] } },
      { status: 'partial', finished_at: ago(1), duration_seconds: 68 * 60, quality_verdict: 'attention_required', report: { revision: 1 } });
    await openRun(run, { 'GET /api/v1/runs/run1/report': () => json(200, stagedReport(example, 'run1')) });
    expect(document.querySelector('.run-headline')!.textContent).toContain('앱 실행·QA');
    // The report below lists its stages itself: they are not repeated beside the closed list.
    expect(document.querySelector('.stage-digest')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: rp.headline.toGaps }));
    await flush();
    expect(screen.getByRole('tab', { selected: true }).textContent).toContain('못 한 것과 이유');
  });
});

describe('starting an analysis', () => {
  const opened = () => fireEvent.click(screen.getByRole('button', { name: t.runs.start }));
  const group = () => screen.getByRole('group', { name: t.runs.start });

  it('says what it does and how long it takes before it starts, and offers no other analysis', async () => {
    const app = await open({ analysis: ON });
    expect(document.querySelectorAll('.project-actions button')).toHaveLength(1);
    expect(screen.queryByRole('group', { name: t.runs.start })).toBeNull();
    opened();
    expect(within(group()).getByText(k.line)).toBeTruthy();
    expect(group().querySelector('[data-staged-off]')).toBeNull();
    const start = within(group()).getByRole('button', { name: k.start });
    expect(document.activeElement).toBe(start);
    expect(app.calls.some(c => c.method === 'POST')).toBe(false);
    fireEvent.click(start);
    await flush();
    expect(app.calls.find(c => c.method === 'POST')!.body).toEqual(RUN_BODY);
  });

  it('closes without starting and gives the focus back to its button', async () => {
    const app = await open({ analysis: ON });
    opened();
    fireEvent.click(within(group()).getByRole('button', { name: k.close }));
    expect(screen.queryByRole('group', { name: t.runs.start })).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: t.runs.start }));
    expect(app.calls.some(c => c.method === 'POST')).toBe(false);
  });

  it('names the four stages that stay undone while the project does not run its code, and where to turn it on', async () => {
    await open({ analysis: { ...ON, run_build_scripts: false } });
    opened();
    const note = group().querySelector<HTMLElement>('[data-staged-off="code"]')!;
    for (const stage of ['build', 'test', 'app', 'load']) expect(note.textContent).toContain(analysisStagesKo.names[stage]);
    expect(within(note).getByRole('link', { name: k.openManage }).getAttribute('href')).toBe('#/projects/p1/manage');
    expect(within(group()).getByRole<HTMLButtonElement>('button', { name: k.start }).disabled).toBe(false);
  });

  it('sends someone who may not change it to the person who can', async () => {
    await open({ analysis: { ...ON, run_build_scripts: false }, role: 'runner', can_manage: false });
    opened();
    expect(group().querySelector('[data-staged-off="code"]')!.textContent).toContain(k.askManager);
    cleanup();
    const refused = { ...SETUP, available: { build_scripts: { available: false, reason: 'not_offered' }, model_review: { available: false, reason: 'model_not_configured' } } };
    await open({ analysis: ON }, {}, '#/projects/p1', refused);
    opened();
    expect(group().querySelector('[data-staged-off="code"]')!.textContent).toContain(k.askAdmin);
    expect(group().querySelector('[data-staged-off="model"]')!.textContent).toContain(t.quick.reasons.model_not_configured);
  });

  it('is what the start screen begins, which turns the code on in place', async () => {
    const app = await open({}, { 'POST /api/v1/projects': () => json(201, PROJECT) }, '#/projects');
    expect(document.querySelectorAll('.quick-form input[type="radio"]')).toHaveLength(0);
    fireEvent.change(screen.getByLabelText(t.quick.field), { target: { value: 'https://github.com/o/r' } });
    expect(screen.getByText(k.line)).toBeTruthy();
    expect(document.querySelector('.staged-note')!.textContent).not.toContain(k.pullRequest);
    const note = document.querySelector<HTMLElement>('[data-staged-off="code"]')!;
    fireEvent.click(within(note).getByRole('button', { name: k.turnOn }));
    expect(document.querySelector('[data-staged-off="code"]')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    const posts = app.calls.filter(c => c.method === 'POST');
    expect((posts[0]!.body as { analysis: unknown }).analysis).toEqual(ON);
    expect(posts[1]!.body).toEqual(RUN_BODY);
  });

  it('is what a pull request gets, and says what of it is looked at', async () => {
    const pr = { number: 7, url: 'https://github.com/o/r/pull/7', repository: 'github.com/o/r', title: 'Fix', base_ref: 'main', base_sha: 'a'.repeat(40),
      head_ref: 'fix', head_sha: 'b'.repeat(40), head_repository: 'o/r', changed_files: 3, resolved_at: ago(1),
      comment: { requested: false, state: 'not_requested', attempts: 0, next_attempt_at: null, reason: null, url: null, updated_at: ago(1) } };
    const app = await open({}, {
      'POST /api/v1/projects': () => json(201, PROJECT),
      'POST /api/v1/projects/p1/runs': () => json(202, { id: 'run1', status: 'queued', version: 1, url: '/api/v1/runs/run1' }),
      'GET /api/v1/runs/run1': () => json(200, { ...stagedRun({}), pull_request: pr }),
    }, '#/projects');
    fireEvent.change(screen.getByLabelText(t.quick.field), { target: { value: 'https://github.com/o/r/pull/7' } });
    expect(document.querySelector('.staged-note')!.textContent).toContain(k.pullRequest);
    fireEvent.click(screen.getByRole('button', { name: t.quick.submit }));
    await flush();
    const run = app.calls.find(c => c.method === 'POST' && c.url.endsWith('/runs'))!;
    expect(run.body).toEqual({ ...RUN_BODY, pull_request: { number: 7 } });
    expect(document.querySelector('.pull-request')!.textContent).toContain(t.pullRequest.filesStaged(3));
  });

  it('is what a schedule runs, and the form says what it could not do now', async () => {
    const schedule = { id: 's1', project_id: 'p1', cron: '@weekly', timezone: 'UTC', overlap: 'coalesce_latest', misfire: 'latest_once', enabled: true, version: 1, next_run_at: null,
      created_at: ago(1), updated_at: ago(1), last_occurrence: null, pending_occurrence: null, run: RUN_BODY };
    let items: unknown[] = [];
    const app = await open({ analysis: { ...ON, run_build_scripts: false } }, {
      'GET /api/v1/projects/p1/schedules': () => json(200, { items, can_manage: true }),
      'POST /api/v1/projects/p1/schedules': () => { items = [schedule]; return json(201, schedule); },
    });
    const form = screen.getByLabelText(t.schedules.cron).closest('form')!;
    expect(within(form).getByText(k.line)).toBeTruthy();
    expect(form.querySelector('[data-staged-off="code"]')).not.toBeNull();
    fireEvent.change(screen.getByLabelText(t.schedules.cron), { target: { value: '@weekly' } });
    fireEvent.click(screen.getByRole('button', { name: t.schedules.create }));
    await flush();
    expect((app.calls.find(c => c.method === 'POST')!.body as { run: unknown }).run).toEqual(RUN_BODY);
    expect(document.querySelector('ul.schedules')!.textContent).toContain('@weekly');
  });
});

describe('a run that asked for an analysis the service no longer does', () => {
  it('says to start again, and starting it again opens the new run', async () => {
    const replaced = stagedRun({ source: { state: 'cancelled', reasons: ['profile_replaced'] } }, { status: 'cancelled', started_at: null, finished_at: ago(1) });
    const app = await openRun(replaced, {
      'POST /api/v1/runs/run1/retry': () => json(202, { id: 'run2', status: 'queued', version: 1, url: '/api/v1/runs/run2', retry: 'new_run' }),
      'GET /api/v1/runs/run2': () => json(200, { ...stagedRun({}), id: 'run2' }),
    });
    expect(document.querySelector('.run-sentence')!.textContent).toBe(rp.headline.profileReplaced);
    fireEvent.click(screen.getByRole('button', { name: t.runs.retry }));
    await flush();
    expect(app.calls.some(c => c.method === 'GET' && c.url === '/api/v1/runs/run2')).toBe(true);
  });
});
