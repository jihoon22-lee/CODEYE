// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import assessed from '../../../examples/report-assessment.json';
import example from '../../../examples/report-stages.json';
import continuedExample from '../../../examples/report-stages-continued.json';
import pullExample from '../../../examples/report-stages-pull-request.json';
import earlier from '../../../examples/report.json';
import { createApi } from '../api';
import { formatInstant } from '../format';
import { analysisKo as t } from '../locales/analysis-ko';
import { codeText } from '../locales/codeLabels';
import { findingActionsKo } from '../locales/finding-actions-ko';
import { ko } from '../locales/ko';
import { reportKo } from '../locales/report-ko';
import { parseAnalysisReport } from '../analysisReport';
import { ReportDocument, ReportPanel } from '../ReportPanel';
import { apiError, inView, json, mockFetch, storedReport, type Handler } from '../test-utils';
import { followUp, type AssessmentCase } from './model';
import { SAVED_OUTPUT, reportOfTools, reportWithFoldedSource, reportWithRelatedQuestion, reportWithoutProblems, stagedComparison, stagedReport } from './testReports';

/* eslint-disable @typescript-eslint/no-explicit-any */
afterEach(cleanup);

// The report as the run screen shows it, with the API answering from the given reports; runs answers
// for the other runs a report leads to.
function open(d: any, { baseline = null, files, runs, finding = null, comparison = false }: { baseline?: any; files?: Handler; runs?: Handler; finding?: string | null; comparison?: boolean } = {}) {
  const m = mockFetch(call => {
    const url = call.url.split('?')[0]!;
    if (runs && /\/runs\/[^/]+$/.test(url)) return runs(call);
    if (url.includes('/analysis-files/')) return files ? files(call) : new Response(SAVED_OUTPUT, { status: 200, headers: { 'Content-Type': 'text/plain; charset=utf-8' } });
    if (url.endsWith('/comparison')) return json(200, stagedComparison(d, baseline));
    if (url.endsWith(`/runs/${d.run_id}/report`)) return json(200, d);
    return apiError(404, 'NOT_FOUND');
  });
  render(<ReportPanel api={createApi({ fetch: m.fetch })} runID={d.run_id} finding={finding} comparison={comparison} findingHref={(id, run = d.run_id) => `#/runs/${run}/findings/${id}`} />);
  return m;
}
const show = (d: any) => render(<ReportDocument report={parseAnalysisReport(d, d.run_id)} />);
describe('the summary and the details of an assessment', () => {
  it('puts counts first and preserves every sentence and space in a long editorial lead', () => {
    const d = stagedReport(assessed);
    const sentence = '반납이 끝난 대출은 이전 화면에서도 바뀌지 않아야 합니다.';
    d.analysis.overview = (sentence + '  ').repeat(10) + '반납 뒤 다시 확인하세요.';
    show(d);
    const hero = document.querySelector('.assessment-hero')!;
    const paragraphs = [...hero.querySelectorAll('p')];
    expect(paragraphs.length).toBeGreaterThan(1);
    expect(paragraphs.map(p => p.textContent).join('')).toBe(d.analysis.overview);
    expect(paragraphs.every(p => p.textContent?.trim().endsWith('.'))).toBe(true);
    expect(hero.querySelector('.assessment-tally')?.nextElementSibling).toBe(paragraphs[0]);
  });

  it('leaves short text, an unbroken sentence and explicit line breaks intact', () => {
    for (const text of [assessed.analysis.overview, '기한을 '.repeat(90) + '확인해 주세요.', '대출을 마쳤습니다.\n반납도 확인했습니다. '.repeat(10).trim()]) {
      const d = stagedReport(assessed);
      d.analysis.overview = text;
      show(d);
      const parts = document.querySelectorAll('.assessment-hero p');
      expect(parts).toHaveLength(1);
      expect(parts[0]?.textContent).toBe(text);
      cleanup();
    }
  });

  it('can read a long lead without sentence segmentation', () => {
    const d = stagedReport(assessed);
    d.analysis.overview = '이전 화면에서는 연장이 가능합니다. '.repeat(20).trim();
    vi.stubGlobal('Intl', Object.create(Intl, { Segmenter: { value: undefined } }));
    try {
      show(d);
      expect(document.querySelector('.assessment-hero p')?.textContent).toBe(d.analysis.overview);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it('keeps the source finding, reasons, opposing opinions, command references and question', () => {
    show(stagedReport(assessed));
    expect(screen.getByRole('tab', { name: '요약 결과' }).getAttribute('aria-selected')).toBe('true');
    expect(document.querySelectorAll('.assessment-grid')[0]?.children).toHaveLength(2);
    expect(document.querySelectorAll('.assessment-grid')[1]?.children).toHaveLength(1);
    fireEvent.click(document.querySelector('[data-summary-id="problem_loan-limit"] .assessment-jump')!);
    const finding = document.querySelector<HTMLDetailsElement>('details[data-finding-id="problem_loan-limit"]')!;
    expect(finding.open).toBe(true);
    expect(finding.querySelectorAll('.assessment-dissent li')).toHaveLength(2);
    expect(finding.querySelector('.assessment-trial')?.textContent).toContain('C3');
    expect(finding.querySelector('.assessment-trial')?.textContent).toContain('C2');
    fireEvent.click(finding.querySelector('.assessment-return')!);
    expect(document.activeElement).toBe(document.querySelector('[data-summary-id="problem_loan-limit"] .assessment-jump'));
  });

  it('links a folded source without promoting it or changing the return point of its usual link', () => {
    const d = reportWithFoldedSource(assessed);
    const id = 'problem_extend-closed';
    const source = () => document.querySelector<HTMLButtonElement>('[data-lead-finding="problem_extend-closed"]')!;
    const row = () => document.querySelector<HTMLButtonElement>('[data-summary-id="problem_extend-closed"] .assessment-jump')!;
    show(d);
    const nav = screen.getByRole('navigation', { name: '소견의 근거 보기' });
    expect(within(nav).getAllByRole('button')).toEqual([source()]);
    expect(source().textContent).toContain(row().textContent);
    expect(document.querySelectorAll('[data-summary-id]')).toHaveLength(3);
    expect(document.querySelectorAll('.assessment-action')).toHaveLength(2);
    expect(row().closest('details')!.open).toBe(false);
    for (const origin of [source, row]) {
      if (origin === row) row().closest('details')!.open = true;
      fireEvent.click(origin());
      const card = document.querySelector<HTMLDetailsElement>(`details[data-finding-id="${id}"]`)!;
      expect(card.open).toBe(true);
      fireEvent.click(card.querySelector('.assessment-return')!);
      expect(document.activeElement).toBe(origin());
      expect(row().closest('details')!.open).toBe(origin === row);
    }
  });

  it('groups one behavior without hiding a decision and returns to the original button', () => {
    show(reportWithRelatedQuestion(assessed));
    const question = 'problem_branch-delay', conclusion = 'problem_extend-closed';
    const jump = (id: string) => document.querySelector<HTMLButtonElement>(`.assessment-pair [data-summary-id="${id}"] button`)!;
    const detail = (id: string) => document.querySelector<HTMLDetailsElement>(`details[data-finding-id="${id}"]`)!;
    expect(document.querySelectorAll('.assessment-pair')).toHaveLength(1);
    expect(document.querySelectorAll('[data-summary-id]')).toHaveLength(3);
    expect(document.querySelector('.assessment-tally')?.textContent).toContain('접힌 항목 2건');
    for (const [first, next] of [[question, conclusion], [conclusion, question]] as const) {
      jump(first).closest('details')!.open = true;
      fireEvent.click(jump(first));
      expect(detail(first).open).toBe(true);
      fireEvent.click(detail(first).querySelector('.assessment-related button')!);
      expect(detail(next).open).toBe(true);
      fireEvent.click(detail(next).querySelector('.assessment-return')!);
      expect(document.activeElement).toBe(jump(first));
    }
  });

  it('does not list a priority twice or link to a folded issue the lead did not cite', () => {
    const d = reportWithFoldedSource(assessed);
    d.analysis.assessment.sources = [...d.analysis.assessment.actions];
    show(d);
    expect(document.querySelector('.assessment-sources')).toBeNull();
  });

  it('counts pending verdicts on folded rows and opens the missing checks without changing the phase states', async () => {
    const d = stagedReport(assessed);
    const group = d.analysis.results.error;
    group.folded = 1;
    group.unconfirmed = 0;
    const x = d.analysis.assessment;
    const pending = d.findings.find((f: { id: string }) => f.id === x.investigate[0]);
    pending.severity = 'medium';
    x.investigate = [];
    show(d);
    const tally = document.querySelector('.assessment-tally')!;
    expect(tally.textContent).toContain('접힌 항목 1건');
    expect(tally.textContent).toContain('확인 못 한 항목 1건');
    expect(document.querySelector('.an-card[data-item="error"]')?.textContent).toContain('확인 못 함 1');
    expect(document.querySelector('.an-card[data-item="implementation"]')?.textContent).toContain('점검 실패');
    expect(document.querySelectorAll('.assessment-phases li')).toHaveLength(6);
    const gaps = document.querySelector<HTMLDetailsElement>('.assessment-gaps')!;
    expect(gaps.textContent).toContain(`검사 공백 ${d.summary.areas.gaps}건`);
    expect(gaps.querySelector('table')).toBeNull();
    fireEvent.click(gaps.querySelector('summary')!);
    await waitFor(() => expect(gaps.querySelector('table')).not.toBeNull());
    expect(document.querySelectorAll('.assessment-phases li')).toHaveLength(6);
    expect(group.unconfirmed).toBe(0);
  });

  it('keeps the whole explanation and conditional remedy in the detail of an uncertain issue', () => {
    const d = stagedReport(assessed);
    const id = d.analysis.assessment.investigate[0];
    const f = d.findings.find((item: { id: string }) => item.id === id);
    const why = '검토 의견과 정상 실행 조건을 대조한 상세 기록입니다. '.repeat(30).trim();
    f.problem.verdict_reason = why;
    const pending = d.analysis.assessment.cases.find((item: { finding_id: string }) => item.finding_id === id);
    pending.trials = [{ ...d.analysis.assessment.cases[0].trials[0], control_actual: '다른 관측값' }];
    show(d);
    const card = document.querySelector(`[data-summary-id="${id}"]`)!;
    expect(card.textContent).toContain('가능한 영향');
    expect(card.textContent).toContain('대조 조건과 기대값');
    expect(card.textContent).toContain(f.conditions[0].statement);
    expect(card.textContent).not.toContain(why);
    expect(card.textContent).not.toContain(f.recommendation.summary);
    fireEvent.click(card.querySelector('.assessment-jump')!);
    const detail = document.querySelector(`details[data-finding-id="${id}"] .assessment-case`)!;
    expect(detail.textContent).toContain(why);
    expect(detail.textContent).toContain('문제가 확인된 경우의 조치');
    expect(detail.textContent).toContain(f.recommendation.summary);
    expect(detail.textContent).toContain('다른 관측값');
  });

  it('selects the next check from the evidence available for this case', () => {
    const row: AssessmentCase = { finding: 'demo', trials: [], dissent: [] };
    expect(followUp(row, true)).toBe('checkUsage');
    row.dissent.push({ stage: 'code_review', result: 'problem', subject: 'a', note: '기록함' },
      { stage: 'code_review', result: 'clear', subject: 'a', note: '다른 의견' });
    expect(followUp(row, true)).toBe('checkDispute');
    const plan = { condition: '해당 입력', control: '다른 입력', expected: '기대', controlExpected: '정상' };
    row.trials.push(plan);
    expect(followUp(row, true)).toBe('checkTrial');
    const measured = { ...plan, experiment: 'C1', normal: 'C2', actual: '차이', controlActual: '다른 결과' };
    row.trials.push(measured);
    expect(followUp(row, true)).toBe('checkControl');
    row.trials.push({ ...measured, actual: plan.expected, controlActual: plan.controlExpected });
    expect(followUp(row, true)).toBe('checkMatch');
    row.trials.push({ ...measured, controlActual: plan.controlExpected });
    expect(followUp(row, true)).toBe('checkDifference');
    expect(followUp(row, false)).toBe('checkRecord');
  });

  it('distinguishes an unsuccessful control and a normal result from the cited proof', () => {
    const d = stagedReport(assessed);
    const trials = d.analysis.assessment.cases[0].trials;
    const q = trials[0];
    trials.unshift({ ...q, control_actual: '정상 대조 실패', actual: '해석할 수 없는 결과' }, { ...q, actual: q.expected });
    show(d);
    const jump = document.querySelector('[data-summary-id="problem_loan-limit"]')!;
    expect(jump.textContent).toContain(q.actual);
    expect(jump.textContent).not.toContain('해석할 수 없는 결과');
    fireEvent.click(jump.querySelector('.assessment-jump')!);
    const cells = document.querySelectorAll('details[data-finding-id="problem_loan-limit"] .assessment-trial');
    expect(cells).toHaveLength(3);
    expect(cells[0]?.textContent).toContain('정상 대조가 예상과 달라');
    expect(cells[1]?.textContent).toContain('기대한 대로');
    expect(cells[2]?.textContent).toContain('재현 근거로 확인');
  });

  it('shows comparable identities separately and compares the same six phases', async () => {
    open(stagedReport(assessed), { baseline: stagedReport(example, 'baseline') });
    await waitFor(() => expect(document.querySelectorAll('.assessment-delta > div')).toHaveLength(5));
    fireEvent.click(screen.getByRole('button', { name: /비교 결과 보기/ }));
    expect(document.querySelectorAll('.an-compare tbody tr')).toHaveLength(6);
    expect(document.querySelector('.an-compare')?.textContent).toContain('실행 QA');
  });

  it('uses real records when editing fails, without dropping the scope or an unresolved finding', () => {
    const d = stagedReport(assessed);
    delete d.analysis.overview;
    const x = d.analysis.assessment;
    delete x.heading;
    x.sources = [];
    x.editing = 'fallback';
    for (const row of x.cases) delete row.text;
    show(d);
    expect(document.querySelector('.assessment-hero')?.textContent).toContain('분석 기록을 그대로');
    expect(document.querySelectorAll('[data-summary-id]')).toHaveLength(3);
    expect(document.querySelector('.assessment-limits')?.textContent).toContain('분관 연결');
    expect(document.querySelector('[data-summary-id="problem_loan-limit"]')?.textContent).toContain('한도 초과 대출');
  });
});

const card = (item: string) => document.querySelector<HTMLElement>(`.an-card[data-item="${item}"]`)!;
const stageRow = (stage: string) => document.querySelector<HTMLElement>(`.an-stage-index [data-stage="${stage}"]`)!;
const panel = () => document.querySelector<HTMLElement>('[role="tabpanel"]:not([hidden])')!;
const tab = (name: string) => fireEvent.click(screen.getByRole('tab', { name }));
const unfold = (summary: Element) => { const d = summary.closest('details')!; d.open = true; fireEvent(d, new Event('toggle')); return d; };
const ITEMS = ['error', 'vulnerability', 'implementation', 'doc_gap', 'improvement', 'not_done'];
const listed = (root: ParentNode) => [...root.querySelectorAll<HTMLElement>('[data-finding-id]')].map(x => x.dataset.findingId);
const often = (root: ParentNode) => [...root.querySelectorAll('[data-occurs]')].map(x => x.textContent);

describe('what limits a staged report', () => {
  // TC-1833: the exports list the report's limitations; the screen has the same list, in words.
  it('is listed with the facts of the run', () => {
    const d = stagedReport(example) as any;
    d.limitations = ['stage_held_without_pictures:model_request_refused'];
    show(d);
    const facts = screen.getByText(t.tabs.details!).closest('details')!;
    expect(within(facts).getByText(codeText('stage_held_without_pictures:model_request_refused')!)).toBeTruthy();
    expect(facts.textContent).not.toContain('model_request_refused');
    cleanup();
    show({ ...d, limitations: [] });
    expect(within(screen.getByText(t.tabs.details!).closest('details')!).queryByText(reportKo.scope)).toBeNull();
  });
});

describe('the first page of a staged report', () => {
  it('shows the paragraph, the six items with their counts, the problems to look at first and the thirteen stages', () => {
    show(stagedReport(example));
    const a = example.analysis;
    expect(screen.getByText(a.overview)).toBeTruthy();
    expect([...document.querySelectorAll<HTMLElement>('.an-card')].map(c => c.dataset.item)).toEqual(ITEMS);
    expect(within(card('error')).getByText('5건')).toBeTruthy();
    expect(within(card('vulnerability')).getByText('1건')).toBeTruthy();
    expect(within(card('not_done')).getByText('4건')).toBeTruthy();
    expect(card('implementation').textContent).toContain('됨 2');
    expect([...document.querySelectorAll<HTMLElement>('[data-open-finding]')].map(b => b.dataset.openFinding)).toEqual(a.priorities.map(p => p.finding_id));
    expect([...document.querySelectorAll<HTMLElement>('.an-stage-index > li')].map(l => l.dataset.stage)).toEqual(a.stages.map(s => s.id));
    const phases = document.querySelectorAll('.phase-index > li');
    expect(phases).toHaveLength(6);
    expect(phases[2]!.textContent).toContain(t.stageStatus.not_done);
    expect(phases[4]!.textContent).toContain(t.stageStatus.partial);
    // A stage that was not done says why and what would let it be done, without a click.
    const structure = a.stages.find(s => s.id === 'structure')!;
    expect(stageRow('structure').textContent).toContain(t.stageStatus.not_done);
    expect(within(stageRow('structure')).getByText(structure.reason!)).toBeTruthy();
    expect(within(stageRow('structure')).getByText(structure.unblock!)).toBeTruthy();
  });

  it('says what was looked at for every item nothing was found for', () => {
    show(reportWithoutProblems(example));
    for (const item of ['error', 'vulnerability', 'doc_gap', 'improvement']) {
      expect(within(card(item)).getByText(t.first.none)).toBeTruthy();
      expect(within(card(item)).getByText(t.first.looked)).toBeTruthy();
      expect(card(item).querySelectorAll('[data-looked]').length).toBeGreaterThan(0);
    }
    expect(within(card('error')).getByText(`${t.stages.code_review}: 점검 항목 7개 중 7개`)).toBeTruthy();
    expect(within(card('not_done')).getByText(t.first.nothing)).toBeTruthy();
    expect(screen.getByText(t.first.noPriorities)).toBeTruthy();
  });

  it('tells tool results a stage without a model left unread from a project without tool results', () => {
    const line = () => card('vulnerability').querySelector('[data-looked="static_analysis"]')!.textContent;
    const d = reportOfTools(example, { everyStage: true });
    show(d);
    expect(line()).toBe(`${t.stages.static_analysis}: 도구 결과 6개를 읽지 못함`);
    cleanup();
    for (const item of ['error', 'vulnerability', 'improvement']) for (const l of d.analysis.results[item].looked_at) l.total = 0;
    show(d);
    expect(line()).toBe(`${t.stages.static_analysis}: 도구 결과 없음 · 판정 미실행`);
    const stage = d.analysis.stages.find((x: {id: string}) => x.id === 'static_analysis');
    for (const [status, expected] of [['done', '없음'], ['partial', '대상 수 확인 불가'], ['not_applicable', '대상 없음']]) {
      cleanup();
      stage.status = status;
      stage.recorded = true;
      show(d);
      expect(line()).toBe(`${t.stages.static_analysis}: 도구 결과 ${expected}`);
      expect(line()).not.toContain('0/0');
    }
  });

  it('says an item was not looked at instead of a zero when no stage of it ran', () => {
    show(reportOfTools(example));
    for (const item of ['error', 'vulnerability', 'doc_gap', 'improvement', 'implementation']) {
      expect(within(card(item)).getByText(t.first.notLooked)).toBeTruthy();
      expect(within(card(item)).queryByText(t.first.none)).toBeNull();
    }
    expect(document.querySelectorAll('.an-stage-index > [data-stage-status="not_done"]')).toHaveLength(10);
    expect(within(stageRow('documents')).getByText('모델이 설정되어 있지 않다')).toBeTruthy();
    expect(within(stageRow('documents')).getByText('관리자가 설정에서 모델을 연결한 다음 다시 분석한다')).toBeTruthy();
    // Tool results nobody read are not a project without any (TC-1776).
    expect(card('error').querySelector('[data-looked="static_analysis"]')!.textContent).toBe(`${t.stages.static_analysis}: 도구 결과 6개 중 0개`);
    // The results of the tools are counted apart, with the way to them.
    const tools = document.querySelector<HTMLElement>('.an-tool-results')!;
    expect(within(tools).getByText(t.toolResults.title)).toBeTruthy();
    fireEvent.click(within(tools).getByRole('button', { name: t.first.openStage(t.stages.static_analysis!) }));
    expect(screen.getByRole('tab', { selected: true }).textContent).toContain(t.tabs.stages);
    expect(document.getElementById('analysis-stage-static_analysis')!.getAttribute('aria-expanded')).toBe('true');
  });

  // TC-1081
  it('opens the guide where a report of the stages is explained', () => {
    show(example);
    const links = screen.getAllByRole('link', { name: ko.help.label });
    expect(links.map(link => link.getAttribute('href'))).toEqual(links.map(() => ko.help.report));
  });

  // TC-1796
  it('has no box of unread tool results when the tools found nothing', () => {
    const d = reportOfTools(example, { everyStage: true });
    const areas = d.summary.areas;
    for (const area of ['static_analysis', 'structure', 'duplication', 'secrets']) areas[area] = 0;
    show(d);
    expect(document.querySelector('.an-tool-results')).toBeNull();
    // The records of both stages are among the stages all the same.
    fireEvent.click(screen.getByRole('tab', { name: new RegExp(t.tabs.stages) }));
    for (const id of ['static_analysis', 'structure']) expect(document.getElementById('analysis-stage-' + id)).not.toBeNull();
    cleanup();
    areas.secrets = 1;
    show(d);
    expect(document.querySelector('.an-tool-results')).not.toBeNull();
  });

  // TC-1901
  it('says what a stage took from the last analysis and what is no longer in the way', () => {
    const d = stagedReport(example) as any;
    const at = (id: string) => d.analysis.stages.find((x: any) => x.id === id);
    at('documents').condition = 'stage_documents_unchanged';
    at('build').records.cleared = [
      { id: 'mail-server', title: '메일 서버', result: 'works', reason: '가짜 메일 서버를 띄웠다', evidence: ['C1'] },
      { id: 'old-python', title: 'Python 3.8', result: 'not_needed', reason: '3.12로 올렸다' },
    ];
    show(d);
    const words = codeText('stage_documents_unchanged')!;
    expect(words).toContain('지난 분석');
    expect(within(stageRow('documents')).getByText(words)).toBeTruthy();
    // A stage done by a conversation has nothing to explain, whatever the one before it said.
    for (const id of ['environment', 'build', 'static_analysis']) expect(stageRow(id).querySelector('.an-why, .an-same-reason')).toBeNull();
    fireEvent.click(stageRow('build').querySelector('button')!);
    const row = document.getElementById('analysis-stage-documents')!.closest('li')!;
    expect(within(row).getByText(words)).toBeTruthy();
    const table = document.querySelector<HTMLElement>('[data-record="cleared"]')!;
    expect(within(table).getByText(t.records.cleared!)).toBeTruthy();
    expect([...table.querySelectorAll('th')].map(x => x.textContent)).toEqual([t.fields.title, t.fields.result, t.fields.reason, t.fields.evidence]);
    expect([...table.querySelectorAll('tbody tr')].map(x => x.textContent)).toEqual([expect.stringContaining('메일 서버'), expect.stringContaining('Python 3.8')]);
    expect([...table.querySelectorAll<HTMLElement>('[data-result]')].map(x => [x.dataset.result, x.textContent!.includes(t.values.result![x.dataset.result!]!)])).toEqual([['works', true], ['not_needed', true]]);
  });

  it('gives the reason of the summary stage when there is no paragraph', () => {
    show(reportOfTools(example, { everyStage: true }));
    const lead = document.querySelector<HTMLElement>('.an-overview')!;
    expect(within(lead).getByText(t.first.noOverview)).toBeTruthy();
    expect(within(lead).getByText('모델이 설정되어 있지 않다')).toBeTruthy();
    expect(document.querySelectorAll('.an-stage-index > [data-stage-status="not_done"]')).toHaveLength(13);
  });

  it('keeps the earlier screen for a report without an analysis', () => {
    const d = structuredClone(earlier) as any;
    d.demo = false;
    show(d);
    expect(document.querySelector('.staged-report')).toBeNull();
    expect(document.querySelector('.an-card')).toBeNull();
    expect(document.querySelector('[aria-controls="report-section-gaps"]')).not.toBeNull();
  });
});

describe('the pages of the items', () => {
  it('lists the problems in the report\'s order, the unsettled ones apart and the wrong ones folded', () => {
    show(stagedReport(example));
    tab('에러');
    const ids = [...panel().querySelectorAll<HTMLElement>('[data-finding-id]')].map(x => x.dataset.findingId);
    expect(ids).toEqual(example.analysis.results.error.finding_ids);
    const unsettled = panel().querySelector<HTMLElement>('[data-problems="unconfirmed"]')!;
    expect(within(unsettled).getAllByText(t.verdict.unconfirmed!).length).toBeGreaterThan(0);
    expect(unsettled.querySelectorAll('[data-finding-id]')).toHaveLength(1);
    expect(panel().querySelector('[data-problems="confirmed"] [data-verdict]')!.textContent).toContain(t.verdict.reproduced);
    tab('취약점');
    const wrong = panel().querySelector<HTMLDetailsElement>('[data-problems="wrong"]')!;
    expect(wrong.open).toBe(false);
    expect(within(wrong).getByText(t.problem.wrong(1))).toBeTruthy();
    // An improvement is rechecked as the others are.
    tab('보강할 부분');
    expect([...panel().querySelectorAll<HTMLElement>('summary [data-verdict]')].map(x => x.dataset.verdict)).toEqual(['confirmed_by_code', 'confirmed_by_code', 'confirmed_by_code']);
  });

  // TC-1912
  it('says of every problem how often it happens and folds the ones that are rare or do not happen now below the others', () => {
    show(stagedReport(example));
    const { improvement } = example.analysis.results;
    expect(within(card('improvement')).getByText(t.first.count(improvement.count))).toBeTruthy();
    expect(within(card('improvement')).getByText('드물거나 지금은 생기지 않음 2')).toBeTruthy();
    expect(card('error').textContent).not.toContain('드물거나');
    expect(often(document.querySelector('.an-priorities')!)).toHaveLength(example.analysis.priorities.length);
    tab('보강할 부분');
    const fold = panel().querySelector<HTMLDetailsElement>('details[data-problems="folded"]')!;
    expect(fold.open).toBe(false);
    expect(within(fold).getByText('드물거나 지금은 생기지 않는 문제 2개')).toBeTruthy();
    expect(listed(fold)).toEqual(improvement.finding_ids.slice(1));
    expect(listed(panel().querySelector('[data-problems="confirmed"]')!)).toEqual(improvement.finding_ids.slice(0, 1));
    expect(often(panel())).toEqual(['가끔 생김', '드물게 생김', '지금은 생기지 않음']);
    tab('에러');
    expect(panel().querySelector('[data-problems="folded"]')).toBeNull();
    expect(often(panel())[0]).toBe('흔히 생김');
    // The recheck decided it, so its record tells it with the verdict.
    fireEvent.click(screen.getByRole('tab', { name: new RegExp(t.tabs.stages!) }));
    fireEvent.click(document.getElementById('analysis-stage-recheck')!);
    const record = document.getElementById('analysis-stage-recheck-record')!;
    expect([...record.querySelectorAll('th')].map(x => x.textContent)).toContain('얼마나 자주');
    expect(often(record)).toHaveLength(example.findings.filter((f: any) => f.problem).length);
  });

  // TC-1912
  it('names each contributing stage once without turning unrelated commands into reports', () => {
    const d = stagedReport(example);
    const target = d.findings.find((f: {id: string}) => f.id === 'problem_test-create-loan-limit');
    const source = d.artifacts.find((a: {task_key: string}) => a.task_key === 'stage.app');
    target.evidence.push({id: 'joint', kind: 'tool', description: '단계가 남긴 기록입니다.', artifact_id: source.id});
    show(d);
    tab('에러');
    expect(panel().querySelector(`[data-finding-id="${target.id}"]`)!.textContent).toContain(t.problem.foundIn([t.stages.test, t.stages.app].join(' · ')));
  });

  it('has only the fold where every problem of an item is folded', () => {
    const d = stagedReport(example);
    d.analysis.results.improvement.folded = 3;
    show(d);
    const numbers = within(card('improvement'));
    expect(numbers.getByText(t.first.listed(0))).toBeTruthy();
    expect(numbers.getByText(t.first.folded(3))).toBeTruthy();
    expect(numbers.getByText(t.first.count(3))).toBeTruthy();
    tab('보강할 부분');
    expect(listed(panel().querySelector('[data-problems="folded"]')!)).toEqual(example.analysis.results.improvement.finding_ids);
    expect(panel().querySelector('[data-problems="confirmed"], .an-empty')).toBeNull();
  });

  // TC-1912
  it('opens the fold for a problem that an address names', async () => {
    Element.prototype.scrollIntoView = vi.fn();
    const id = example.analysis.results.improvement.finding_ids.at(-1)!;
    open(stagedReport(example), { finding: id });
    await waitFor(() => expect(screen.getByRole('tab', { selected: true }).textContent).toContain('보강할 부분'));
    expect(panel().querySelector<HTMLDetailsElement>('[data-problems="folded"]')!.open).toBe(true);
    const row = panel().querySelector<HTMLDetailsElement>(`[data-finding-id="${id}"]`)!;
    expect(row.open).toBe(true);
    expect(inView(row.querySelector('.finding-body')!)).toBe(true);
  });

  // TC-1912
  it('says nothing of how often and folds nothing in a report from before a problem said it', () => {
    const d = stagedReport(storedReport('builder43/report-stages'));
    show(d);
    expect(card('improvement').textContent).not.toContain('드물거나');
    tab('보강할 부분');
    expect(listed(panel())).toEqual(d.analysis.results.improvement.finding_ids);
    // Only what the recheck moved here was argued again then.
    const argued = d.findings.filter((f: any) => f.problem?.result_item === 'improvement' && f.problem.verdict).map((f: any) => f.id);
    expect([...panel().querySelectorAll('summary [data-verdict]')].map(x => x.closest<HTMLElement>('[data-finding-id]')!.dataset.findingId)).toEqual(argued);
    fireEvent.click(screen.getByRole('tab', { name: new RegExp(t.tabs.stages!) }));
    fireEvent.click(document.getElementById('analysis-stage-recheck')!);
    expect([...document.querySelectorAll('#analysis-stage-recheck-record th')].map(x => x.textContent)).toEqual([t.fields.problem_id, t.fields.result, t.fields.reason]);
    expect(document.querySelector('[data-occurs], [data-problems="folded"]')).toBeNull();
  });

  it('says of one problem when it happens, what it does, why it is worth fixing, how to fix it and what shows it', async () => {
    open(stagedReport(example));
    await screen.findByRole('article', { name: reportKo.title });
    const id = 'problem_review-create-loan-double-lend';
    const f = (example.findings as any[]).find(x => x.id === id);
    tab('에러');
    const body = unfold(panel().querySelector(`[data-finding-id="${id}"] > summary`)!);
    for (const name of [t.problem.when, t.problem.what, t.problem.worth, t.problem.fix]) expect(within(body).getByText(name)).toBeTruthy();
    expect(within(body).getByText(f.impact)).toBeTruthy();
    expect(within(body).getByText(f.recommendation.summary)).toBeTruthy();
    const command = f.problem.commands[0];
    const ref = within(body).getAllByRole('button', { name: t.command.open(command) })[0]!;
    fireEvent.click(ref);
    expect(ref.getAttribute('aria-expanded')).toBe('true');
    expect(within(body).getByRole('region', { name: t.command.open(command) })).toBeTruthy();
  });

  it('shows a promise beside the code that breaks it and leads to a problem kept under another item', () => {
    show(stagedReport(example));
    tab('문서와 구현 차이');
    const limit = example.analysis.promises.find(p => p.id === 'loan-limit')!;
    expect(panel().textContent).toContain(limit.text);
    const link = panel().querySelector<HTMLElement>('[data-open-finding="problem_test-create-loan-limit"]')
      ?? within(panel()).getAllByRole('button').find(b => b.textContent!.includes((example.findings as any[]).find(f => f.id === 'problem_test-create-loan-limit').title))!;
    fireEvent.click(link);
    expect(screen.getByRole('tab', { selected: true }).textContent).toContain('에러');
    expect(panel().querySelector<HTMLDetailsElement>('[data-finding-id="problem_test-create-loan-limit"]')!.open).toBe(true);
  });

  it('gives every checklist item one row with the review, the test and the try, and narrows the list', () => {
    show(stagedReport(example));
    tab('구현 수준');
    const rows = () => [...panel().querySelectorAll<HTMLElement>('details[data-checklist]')].map(r => r.dataset.checklist);
    expect(rows()).toEqual(example.analysis.checklist.map(c => c.id));
    const lend = panel().querySelector<HTMLElement>('[data-checklist="create-loan"] > summary')!;
    expect(lend.textContent).toContain(t.implementation.level.broken);
    expect(lend.textContent).toContain(t.implementation.testResult.fail);
    // The load stage's checks count towards the level, so the row shows them where there are any.
    const load = [...unfold(lend).querySelectorAll('.an-row')].find(r => r.querySelector('dt')!.textContent === t.stages.load)!;
    expect(load.textContent).toContain('201이 셋이었고 같은 책의 대여가 세 건 남았다');
    expect([...load.querySelectorAll<HTMLElement>('[data-result]')].map(r => r.dataset.result)).toEqual(['correct', 'broken']);
    expect([...unfold(panel().querySelector('[data-checklist="login"] > summary')!).querySelectorAll('dt')].map(d => d.textContent)).not.toContain(t.stages.load);
    fireEvent.click(within(panel()).getByRole('button', { name: t.implementation.broken }));
    expect(rows()).toEqual(example.analysis.checklist.filter(c => c.level === 'broken').map(c => c.id));
    fireEvent.click(within(panel()).getByRole('button', { name: t.implementation.noTest }));
    expect(rows()).toEqual(['import-books']);
    const body = unfold(panel().querySelector('[data-checklist="import-books"] > summary')!);
    expect(within(body).getByText(t.implementation.howToCheck)).toBeTruthy();
    expect(within(body).getByText(example.analysis.checklist.find(c => c.id === 'import-books')!.how_to_check)).toBeTruthy();
  });

  it('lists what was not done with the reason and what would let it be done', () => {
    show(stagedReport(example));
    tab('못 한 것과 이유');
    for (const part of example.analysis.results.not_done.parts) {
      const row = [...panel().querySelectorAll<HTMLElement>('.an-part')].find(x => x.textContent!.includes(part.reason!))!;
      expect(row).toBeTruthy();
      if (part.unblock) expect(row.textContent).toContain(part.unblock);
    }
    // TC-1777: the module the repository's settings leave out, with its language.
    expect(panel().querySelector('.report-repository-settings')!.textContent).toMatch(/제외 설정으로 분석하지 않은 모듈.*Python.*legacy/);
  });
});

describe('the report of a pull request', () => {
  it('counts the problems of the change, and says how much of it was looked at and what stands outside', () => {
    show(stagedReport(pullExample));
    const line = document.querySelector<HTMLElement>('[data-change-scope]')!;
    expect(line.textContent).toContain(t.change.computed(3, 8, 41));
    expect(line.textContent).toContain(t.change.outsideCount(6));
    const { error, improvement } = pullExample.analysis.results;
    expect(within(card('error')).getByText(t.first.count(error.finding_ids.length))).toBeTruthy();
    expect(within(card('error')).getByText(t.first.outside(error.outside_finding_ids.length))).toBeTruthy();
    expect(within(card('improvement')).getByText(t.first.none)).toBeTruthy();
    expect(within(card('improvement')).getByText(t.first.outside(improvement.outside_finding_ids.length))).toBeTruthy();
    expect(document.querySelector('[data-base-scan]')!.textContent).toContain(t.change.baseScan(2, 2, 0, 0));
  });

  it('keeps the problems outside the change in a fold of their own, and the promises it does not touch as a count', () => {
    show(stagedReport(pullExample));
    tab('에러');
    const ids = (root: ParentNode) => [...root.querySelectorAll<HTMLElement>('[data-finding-id]')].map(x => x.dataset.findingId);
    const { error, improvement } = pullExample.analysis.results;
    const outside = panel().querySelector<HTMLDetailsElement>('[data-problems="outside"]')!;
    expect(outside.open).toBe(false);
    expect(within(outside).getByText(t.problem.outside(error.outside_finding_ids.length))).toBeTruthy();
    expect(ids(outside)).toEqual(error.outside_finding_ids);
    expect(ids(panel())).toEqual([...error.finding_ids, ...error.outside_finding_ids]);
    tab('보강할 부분');
    expect(within(panel()).getByText(t.problem.noneInChange)).toBeTruthy();
    expect(ids(panel().querySelector('[data-problems="outside"]')!)).toEqual(improvement.outside_finding_ids);
    tab('문서와 구현 차이');
    expect(panel().querySelector('[data-promises="outside"]')!.textContent).toBe(t.promise.outsideChange + '3');
  });

  it('opens the fold for a problem outside the change that an address names', async () => {
    Element.prototype.scrollIntoView = vi.fn();
    const id = pullExample.analysis.results.vulnerability.outside_finding_ids[0]!;
    open(stagedReport(pullExample), { finding: id });
    await waitFor(() => expect(screen.getByRole('tab', { selected: true }).textContent).toContain('취약점'));
    expect(panel().querySelector<HTMLDetailsElement>('[data-problems="outside"]')!.open).toBe(true);
    expect(panel().querySelector<HTMLDetailsElement>(`[data-finding-id="${id}"]`)!.open).toBe(true);
  });

  it('says why the changed lines are not known, and which changed files the stages were not told of', () => {
    const d = stagedReport(pullExample);
    d.pull_request.change = { state: 'unavailable', unavailable: 'history_too_large', files_changed: 0, files_listed: 0, lines_added: 0, lines_removed: 0, removed_blocks: 0, limitations: [] };
    show(d);
    expect(document.querySelector('[data-change-scope]')!.textContent).toContain(t.change.wholeFiles(t.change.unavailable.history_too_large!));
    cleanup();
    const many = stagedReport(pullExample);
    many.pull_request.change.files_changed = 500;
    many.pull_request.change.files_listed = 400;
    show(many);
    expect(document.querySelector('[data-change-scope]')!.textContent).toContain(t.change.filesLeft(100));
  });

  it('says nothing of a change for any other report', () => {
    show(stagedReport(example));
    expect(document.querySelector('[data-change-scope], [data-base-scan]')).toBeNull();
    tab('에러');
    expect(panel().querySelector('[data-problems="outside"]')).toBeNull();
  });
});

describe('the report of an analysis that went on from the last one', () => {
  const last = continuedExample.analysis.earlier;
  const { error } = continuedExample.analysis.results;
  const [FIXED] = error.fixed_finding_ids as [string];
  const KEPT = 'problem_review-delete-book-any-member', AGAIN = 'problem_review-create-loan-double-lend';
  const NOT_CHECKED = 'problem_test-create-loan-limit', NEW = 'problem_review-return-loan-fee-one-day-short';
  const found = `처음 찾음 ${formatInstant(last.finished_at).slice(0, 10)}`;
  const problem = (d: any, id: string) => d.findings.find((f: any) => f.id === id);
  const row = (id: string) => panel().querySelector<HTMLElement>(`[data-finding-id="${id}"] > summary`)!;
  const since = (root: ParentNode) => [...root.querySelectorAll('[data-since]')].map(x => x.textContent);
  // What a problem says of itself since the last analysis, once it is opened.
  const story = (id: string) => [...unfold(row(id)).querySelectorAll<HTMLElement>('.an-row')].find(x => x.querySelector('dt')!.textContent === '지난 분석 뒤')!;

  // TC-1933
  it('says how many problems are new, went on and are fixed, and of each when it was found and what became of it', () => {
    show(stagedReport(continuedExample));
    const line = () => document.querySelector('.report-hero .an-earlier')!.textContent;
    const at = formatInstant(last.finished_at).slice(0, 16);
    expect(line()).toBe(`지난 분석(${at}) 뒤 새로 찾음 1 · 이어짐 8(그대로 5, 다시 확인함 2, 다시 확인 못 함 1) · 고쳐짐 1`);
    expect(within(card('error')).getByText('고쳐짐 1')).toBeTruthy();
    expect(card('vulnerability').textContent).not.toContain('고쳐짐');
    cleanup();
    let d = stagedReport(continuedExample);
    Object.assign(d.analysis.earlier, { new: 9, kept: 0, confirmed: 0, not_checked: 0, fixed: 0 });
    show(d);
    expect(line()).toBe(`지난 분석(${at}) 뒤 새로 찾음 9 · 이어짐 0 · 고쳐짐 0`);
    cleanup();

    d = stagedReport(continuedExample);
    // One a person had put aside is not argued again though its code changed; one that was can stay unsettled.
    problem(d, 'problem_review-list-books-page-over-end').problem.earlier.changed = true;
    problem(d, 'problem_app-list-books-narrow-title-hidden').problem.verdict = 'unconfirmed';
    problem(d, NOT_CHECKED).problem.earlier.gone = ['app/limits.py:3'];
    show(d);
    expect(since(document.querySelector('.an-priorities')!)).toEqual([`이어짐 · 그대로 · ${found}`, `이어짐 · 다시 확인함 · ${found}`, '＋ 새로 찾음']);
    tab('에러');
    expect([...error.finding_ids, ...error.fixed_finding_ids, ...error.wrong_finding_ids].map(id => [id, ...since(row(id))])).toEqual([
      [AGAIN, `이어짐 · 다시 확인함 · ${found}`], ['problem_app-list-books-narrow-title-hidden', `이어짐 · 다시 봤지만 확인 못 함 · ${found}`],
      [NEW, '＋ 새로 찾음'], [NOT_CHECKED, `이어짐 · 다시 확인 못 함 · ${found}`],
      [FIXED, found], ['problem_review-import-books-partial-save', `이어짐 · 다시 확인함 · ${found}`]]);
    expect(story(NOT_CHECKED).textContent).toContain('지금 소스에 없는 위치 app/limits.py:3');
    expect(story(AGAIN).textContent).not.toContain('없는 위치');
    expect(story(NOT_CHECKED).textContent).toContain(t.earlier.uncertain);
    expect(row(NOT_CHECKED).closest('details')!.textContent).toContain(t.earlier.reason);
    expect(story('problem_app-list-books-narrow-title-hidden').textContent).toContain(t.earlier.uncertain);
    tab('보강할 부분');
    expect(since(row('problem_review-list-books-page-over-end'))).toEqual([`이어짐 · 다시 따지지 않음 · ${found}`]);
    expect(story('problem_review-list-books-page-over-end').textContent).toContain('사람이 판정해 숨긴 문제라서 다시 따지지 않았습니다.');
    // The record of the recheck lists only what this analysis argued.
    fireEvent.click(screen.getByRole('tab', { name: new RegExp(t.tabs.stages!) }));
    fireEvent.click(document.getElementById('analysis-stage-recheck')!);
    const argued = continuedExample.findings.filter((f: any) => f.problem && !['kept', 'not_checked'].includes(f.problem.earlier?.state)).map(f => f.id);
    expect(argued).toHaveLength(5);
    expect([...document.querySelectorAll<HTMLElement>('#analysis-stage-recheck-record td [data-open-finding]')].map(x => x.dataset.openFinding)).toEqual(argued);
  });

  // TC-1933
  it('keeps the fixed problems in a fold of their own, each with what showed it', async () => {
    open(stagedReport(continuedExample));
    await screen.findByRole('article', { name: reportKo.title });
    tab('에러');
    expect(listed(panel().querySelector('[data-problems="confirmed"]')!)).toEqual(error.finding_ids);
    const folds = [...panel().querySelectorAll<HTMLDetailsElement>('details[data-problems]')];
    expect(folds.map(x => [x.querySelector('summary')!.textContent, x.open, listed(x)])).toEqual([
      ['고쳐진 문제 1건', false, error.fixed_finding_ids], ['다시 보니 틀린 것 1건', false, error.wrong_finding_ids]]);
    const { verdict_reason: why } = problem(continuedExample, FIXED).problem;
    expect(row(FIXED).querySelector('[data-verdict]')!.textContent).toBe('✓ 고쳐짐');
    expect(within(row(FIXED)).getByText(why)).toBeTruthy();
    const body = unfold(row(FIXED));
    expect(story(FIXED).textContent).toContain('이번에 다시 확인하니 고쳐져 있었습니다.');
    expect(within(body).getByRole('heading', { name: '고쳐졌다고 본 근거' })).toBeTruthy();
    expect(within(body).getByRole('button', { name: t.command.open('C49') })).toBeTruthy();
    // What the recheck named shows it, not the place where the problem stood.
    expect([...body.querySelectorAll('.an-evidence-places li')].map(x => x.textContent)).toEqual(['app/loans.py:92']);
    expect(body.querySelector('.an-evidence')!.textContent).toContain('FEE_PER_DAY');
    // Nothing is left to ask a fix for, and a link to it says so.
    const ask = (id: string) => within(unfold(row(id))).queryByRole('button', { name: new RegExp(findingActionsKo.copyRequest) });
    expect([ask(FIXED), ask(NEW)].map(Boolean)).toEqual([false, true]);
    cleanup();
    const d = stagedReport(continuedExample);
    d.analysis.checklist[0].finding_ids = [FIXED];
    show(d);
    tab('구현 수준');
    const item = unfold(panel().querySelector(`[data-checklist="${d.analysis.checklist[0].id}"] > summary`)!);
    expect(item.querySelector(`[data-open-finding="${FIXED}"]`)!.closest('li')!.textContent).toContain('에러 · 고쳐짐');
  });

  const run = { id: last.run_id, project_id: 'p1', status: 'completed', version: 3, snapshot_id: 'snap', quality_verdict: null, report: { revision: 1 },
    progress: { completed_tasks: 1, total_tasks: 1, estimated_percent: 100, waiting_reason: null, plan_revision: 1 } };
  // TC-1933
  it('leads from a problem it did not argue again to the report of the analysis that did, and says when it is gone', async () => {
    const m = open(stagedReport(continuedExample), { runs: () => json(200, run) });
    await screen.findByRole('article', { name: reportKo.title });
    const asked = () => m.calls.filter(c => c.url.endsWith(`/runs/${last.run_id}`)).length;
    tab('에러');
    expect(asked()).toBe(0);
    const told = story(NOT_CHECKED);
    expect(told.textContent).toContain('문제가 있는 코드가 바뀌었지만 이번에는 다시 확인하지 못했습니다.');
    expect(told.textContent).toContain(`처음 찾은 때 ${formatInstant(last.finished_at)}`);
    expect(told.textContent).toContain('지난 판정의 근거 명령 C8, C50');
    expect(within(told).getByRole('link', { name: '그 분석의 보고서에서 보기' }).getAttribute('href')).toBe(`#/runs/${last.run_id}/findings/${NOT_CHECKED}`);
    // The same number is another command here, so none opens one.
    expect(within(unfold(row(NOT_CHECKED))).queryByRole('button', { name: /^명령 C/ })).toBeNull();
    await waitFor(() => expect(asked()).toBe(1));
    // The next problem of that analysis does not ask for it again.
    tab('취약점');
    expect(story(KEPT).textContent).toContain('문제가 있는 코드가 그대로여서 지난 판정을 두었습니다.');
    expect(within(story(KEPT)).getByRole('link')).toBeTruthy();
    // One argued again rests on this analysis alone.
    tab('에러');
    expect(story(AGAIN).textContent).toContain('이번에 다시 확인했습니다.');
    expect(story(AGAIN).textContent).not.toContain('지난 판정의 근거');
    expect(asked()).toBe(1);
    cleanup();

    const answers: [Handler, boolean][] = [[() => apiError(404, 'NOT_FOUND'), true], [() => json(200, { ...run, report: null }), true], [() => apiError(503, 'UNAVAILABLE'), false]];
    for (const [runs, gone] of answers) {
      const m = open(stagedReport(continuedExample), { runs });
      await screen.findByRole('article', { name: reportKo.title });
      tab('취약점');
      story(KEPT);
      await waitFor(() => expect(m.calls.some(c => c.url.endsWith(`/runs/${last.run_id}`))).toBe(true));
      if (gone) await waitFor(() => expect(story(KEPT).textContent).toContain('그 분석의 보고서는 지워졌습니다.'));
      else await new Promise(resolve => setTimeout(resolve, 20));
      expect(Boolean(within(story(KEPT)).queryByRole('link'))).toBe(!gone);
      expect(story(KEPT).textContent!.includes('지워졌습니다')).toBe(gone);
      expect(story(KEPT).textContent).toContain('명령 C51');
      cleanup();
    }
  });

  // TC-1933
  it('leaves out of a card what the comparison with the last analysis would say again', async () => {
    const read = async (baseline: string) => {
      open(stagedReport(continuedExample), { baseline: stagedReport(example, baseline) });
      await screen.findByRole('article', { name: reportKo.title });
      tab('에러');
      await waitFor(() => expect(document.querySelector('.finding-history')).not.toBeNull());
      return [KEPT, AGAIN, NEW, FIXED].map(id => row(id)?.textContent ?? '').join('');
    };
    expect(await read(last.run_id)).not.toMatch(/계속 남음|새로 나타남|해결 관찰/);
    // What that comparison says of each stands inside: problems of one function do not mix.
    const history = (id: string) => unfold(row(id)).querySelector('.finding-history strong')!.textContent;
    expect([history(AGAIN), history(NEW), history(FIXED)]).toEqual([ko.history.states.persisting, ko.history.states.new, ko.history.states.resolved_observed]);
    cleanup();
    expect(await read('run-other')).toMatch(/계속 남음/);
  });

  // TC-1933
  it('says nothing of an earlier analysis in the report of a first one', () => {
    for (const first of [example, pullExample]) {
      show(stagedReport(first));
      for (const name of [t.tabs.overview!, ...ITEMS.map(i => t.items[i]!), t.tabs.stages!]) {
        fireEvent.click(screen.getByRole('tab', { name: new RegExp(name) }));
        expect(document.querySelector('[data-since], .an-earlier, [data-problems="fixed"]')).toBeNull();
        expect(document.body.textContent).not.toMatch(/지난 분석|새로 찾음|이어짐|고쳐짐|고쳐진|처음 찾/);
      }
      cleanup();
    }
  });
});

describe('the record of a stage', () => {
  it('opens to what the stage left and to its commands with their saved output', async () => {
    const m = open(stagedReport(example));
    await screen.findByRole('article', { name: reportKo.title });
    fireEvent.click(within(stageRow('build')).getByRole('button'));
    const row = document.getElementById('analysis-stage-build')!;
    expect(row.getAttribute('aria-expanded')).toBe('true');
    const record = document.getElementById(row.getAttribute('aria-controls')!)!;
    expect(within(record).getByText(t.stage.recipes)).toBeTruthy();
    const commands = example.analysis.commands.filter(c => c.stage === 'build');
    const fold = unfold(record.querySelector('[data-stage-commands="build"] > summary')!);
    expect(fold.querySelectorAll('.an-command-list > li')).toHaveLength(commands.length);
    const saved = commands.find(c => (c as any).output?.artifact_id)! as any;
    unfold([...fold.querySelectorAll('.an-command-list summary')].find(s => s.querySelector('b')!.textContent === saved.id)!);
    // A long output shows its first and last lines; the rest is one click away.
    const all = await within(fold).findByRole('button', { name: t.command.whole });
    expect(m.calls.some(c => c.url === `/api/v1/runs/run-staged/analysis-files/${saved.output.artifact_id}`)).toBe(true);
    const lines = SAVED_OUTPUT.trimEnd().split('\n');
    expect(fold.textContent).toContain(lines[0]);
    expect(fold.textContent).toContain(lines.at(-1));
    expect(fold.textContent).not.toContain(lines[40]);
    fireEvent.click(all);
    expect(fold.textContent).toContain(lines[40]);
  });

  it('says why an output was not saved, and offers to read again one the server did not give', async () => {
    const d = stagedReport(example);
    const [first, second] = d.analysis.commands.filter((c: any) => c.stage === 'build' && c.output?.artifact_id);
    first.output = { bytes: 10, not_saved: '저장 상한을 넘었다' };
    open(d, { files: () => apiError(500, 'INTERNAL') });
    await screen.findByRole('article', { name: reportKo.title });
    fireEvent.click(within(stageRow('build')).getByRole('button'));
    const fold = unfold(document.querySelector('[data-stage-commands="build"] > summary')!);
    const rowOf = (id: string) => [...fold.querySelectorAll('.an-command-list summary')].find(s => s.querySelector('b')!.textContent === id)!;
    unfold(rowOf(first.id));
    expect(within(fold).getByText(t.command.notSaved('저장 상한을 넘었다'))).toBeTruthy();
    unfold(rowOf(second.id));
    expect((await within(fold).findByRole('alert')).textContent).toContain(t.command.failed);
    expect(within(fold).getByRole('button', { name: t.command.retry })).toBeTruthy();
  });

  it('says an output whose retention is over is gone, without offering to read it again', async () => {
    open(stagedReport(example), { files: () => apiError(410, 'RAW_EVIDENCE_REMOVED') });
    await screen.findByRole('article', { name: reportKo.title });
    fireEvent.click(within(stageRow('build')).getByRole('button'));
    const fold = unfold(document.querySelector('[data-stage-commands="build"] > summary')!);
    unfold(fold.querySelector('.an-command-list summary')!);
    expect(await within(fold).findByText(t.command.removed)).toBeTruthy();
    expect(within(fold).queryByRole('button', { name: t.command.retry })).toBeNull();
  });

  it('shows the tests the platform ran before the test stage, with the ones that failed', () => {
    show(stagedReport(example));
    fireEvent.click(within(stageRow('test')).getByRole('button'));
    const body = document.getElementById('analysis-stage-test-record')!;
    const ran = body.querySelector<HTMLElement>('[data-test-status="failed"]')!;
    expect(within(body).getByRole('heading', { name: t.stage.toolTests })).toBeTruthy();
    expect(ran.textContent).toContain('tests/test_books.py::test_books_survive_a_restart');
  });
  it('names the model that did a stage and gives a command that ended at once its time', () => {
    const d = stagedReport(example);
    const c = d.analysis.commands.find((x: any) => x.stage === 'build');
    Object.assign(c, { started_at: '2026-12-22T01:10:00.100Z', ended_at: '2026-12-22T01:10:00.350Z' });
    show(d);
    fireEvent.click(within(stageRow('build')).getByRole('button'));
    const { model, effort } = example.analysis.stages.find(x => x.id === 'build')!.models[0]!;
    expect(screen.getByText(t.stage.models([`${model} (${effort})`]))).toBeTruthy();
    const fold = unfold(document.querySelector('[data-stage-commands="build"] > summary')!);
    expect(unfold(fold.querySelector('.an-command-list summary')!).textContent).toContain(t.command.underSecond);
  });

  it('shows the screens a stage saved, by their saved file', () => {
    show(stagedReport(example));
    fireEvent.click(within(stageRow('app')).getByRole('button'));
    const images = [...document.querySelectorAll<HTMLImageElement>('#analysis-stage-app-record .an-screens img')];
    const saved = example.analysis.commands.filter(c => c.stage === 'app' && (c as any).screen);
    expect(images.map(i => i.getAttribute('src'))).toEqual(saved.map(c => `/api/v1/runs/run-staged/analysis-files/${(c as any).screen.artifact_id}`));
    expect(images.every(i => i.alt !== '')).toBe(true);
  });
});

describe('the comparison with an earlier analysis', () => {
  it('puts the stage states of both analyses side by side', async () => {
    const baseline = reportOfTools(example, { runID: 'run-tools' });
    open(stagedReport(example), { baseline, comparison: true });
    const table = within(await screen.findByRole('region', { name: t.comparison.stages })).getByRole('table');
    const rows = within(table).getAllByRole('row').slice(1);
    expect(rows).toHaveLength(13);
    const cells = (row: HTMLElement) => within(row).getAllByRole('cell').map(c => c.textContent);
    expect(cells(rows[1]!)[0]).toContain(t.stageStatus.not_done);
    expect(cells(rows[1]!)[1]).toContain(t.stageStatus.done);
    expect(cells(rows[1]!)[1]).toContain(t.comparison.changed);
    const changed = example.analysis.stages.filter((x, i) => x.status !== baseline.analysis.stages[i].status).map(x => t.stages[x.id]);
    expect(rows.filter(r => r.dataset.changed).map(r => within(r).getByRole('rowheader').textContent)).toEqual(changed);
  });

  it('says that only the tools\' results were compared with an analysis of the earlier form', async () => {
    const baseline = { ...structuredClone(earlier), demo: false, run_id: 'run-before' } as any;
    open(stagedReport(example), { baseline, comparison: true });
    expect(await screen.findByText(ko.history.comparedTools)).toBeTruthy();
    expect(screen.getByText('분석 방식: 이전 방식 → 단계별 분석')).toBeTruthy();
    expect(screen.queryByRole('region', { name: t.comparison.stages })).toBeNull();
  });

  it('says there is nothing to compare with for the first analysis', async () => {
    open(stagedReport(example), { comparison: true });
    expect(await screen.findByText(ko.history.notComparable.no_baseline!)).toBeTruthy();
    expect(screen.queryByText(ko.history.comparedTools)).toBeNull();
  });

  it('reads a compared problem that has no place in the code', async () => {
    const d = stagedReport(example);
    const f = d.findings.find((x: any) => x.problem && x.fingerprint);
    f.locations = [];
    open(d, { baseline: reportOfTools(example), comparison: true });
    await screen.findByRole('region', { name: t.comparison.stages });
    expect(screen.queryByRole('alert')).toBeNull();
  });
});

describe('moving about the staged report', () => {
  it('moves between the pages with the arrow keys and keeps one tab stop', () => {
    show(stagedReport(example));
    const list = screen.getByRole('tablist', { name: t.tabs.label });
    const tabs = within(list).getAllByRole('tab');
    expect(tabs.map(x => x.querySelector('span:not([class])')!.textContent)).toEqual([t.tabs.overview, ...ITEMS.map(i => t.items[i]), t.tabs.stages]);
    tabs[0]!.focus();
    fireEvent.keyDown(tabs[0]!, { key: 'ArrowDown' });
    expect(document.activeElement).toBe(tabs[1]);
    expect(tabs[1]!.getAttribute('aria-selected')).toBe('true');
    expect(tabs.filter(x => x.tabIndex === 0)).toEqual([tabs[1]]);
    fireEvent.keyDown(tabs[1]!, { key: 'End' });
    expect(document.activeElement).toBe(tabs.at(-1));
  });

  it('opens the problem an address names on the page of its item', async () => {
    const scroll = vi.fn();
    Element.prototype.scrollIntoView = scroll;
    const id = example.analysis.results.vulnerability.finding_ids[0]!;
    open(stagedReport(example), { finding: id });
    await waitFor(() => expect(screen.getByRole('tab', { selected: true }).textContent).toContain('취약점'));
    const row = panel().querySelector<HTMLDetailsElement>(`[data-finding-id="${id}"]`)!;
    expect(row.open).toBe(true);
    expect(inView(row.querySelector('.finding-body')!)).toBe(true);
  });
});
