// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import conditionCases from '../../internal/report/testdata/action_conditions.json';
import sectioned from '../../examples/report.json';
import withSlices from '../../examples/report-slices.json';
import pullRequest from '../../examples/report-pull-request.json';
import foldedReport from '../../internal/report/testdata/report-folded.json';
import { parseAnalysisReport, type AnalysisReport, type Finding } from './analysisReport';
import { ReportDocument } from './ReportPanel';
import { FindingCard } from './ReportParts';
import { actionPlan } from './reportActions';
import { readingSummary } from './reportGroups';
import { reportKo as t } from './locales/report-ko';
import { ko } from './locales/ko';
import { reportActionsKo as a } from './locales/report-actions-ko';

afterEach(cleanup);

type Doc = Record<string, any>;
const docs = { 'report.json': sectioned, 'report-slices.json': withSlices, 'report-pull-request.json': pullRequest };
function example(name: keyof typeof docs): Doc {
  const doc = structuredClone(docs[name]) as Doc;
  doc.demo = false;
  doc.project = { name: 'Billing gateway', source: 'fixtures/modules/input' };
  return doc;
}

// The report example with findings and comparisons to act on, like the
// saved export's scenario (internal/report/render_actions_test.go). The
// parsed report is edited: the parser checks the stored counts.
function scenario(): AnalysisReport {
  const doc = example('report.json');
  const report = parseAnalysisReport(doc, doc.run_id);
  const base = report.findings.find(f => f.id === 'review_interpret_1')!;
  base.severity = 'high';
  base.observations = [];
  base.conditions = [
    { statement: 'send가 두 번 이상 실패하는 경우', status: 'verified', evidence: [base.evidence[0].id] },
    { statement: '호출자가 반환 오류만 기록하는 경우', status: 'assumed', evidence: [] },
  ];
  base.evidence[0].excerpt = { start: 3, end: 9, text: 'func Forward() error {\n\tvar err error\n\tfor i := 0; i < MaxRetries; i++ {\n\t\terr = send()\n\t}\n\treturn err\n}' };
  base.limitations = ['호출자가 오류를 따로 기록하는지는 확인하지 못했다.'];
  const sections = report.sections!;
  const copy = (id: string, patch: Partial<Finding>) => {
    const f: Finding = { ...structuredClone(base), id, ...patch };
    report.findings.push(f);
    sections.codeReview.findings.push(id);
  };
  copy('review_second', { title: '빈 응답을 성공으로 취급한다', severity: 'medium', validation: 'reproduced' });
  copy('review_third', { title: '로그에 요청 본문이 남는다', severity: 'low' });
  copy('review_fixture', { title: '예제 입력의 검증이 없다', locations: ['fixtures/data.go'],
    evidence: [{ id: 'ev_fixture', kind: 'code', description: 'x', path: 'fixtures/data.go', lines: { start: 4, end: 6 } }], conditions: [], claims: [] });
  copy('review_pending', { title: '취소 신호를 확인하지 않을 수 있다', validation: 'inconclusive', verification: ['취소된 컨텍스트로 Forward를 호출해 반환 시간을 확인한다.'] });
  const first = sections.documents.comparisons[0];
  sections.documents.comparisons.push(
    { ...first, status: 'partial', statement: '재시도 사이에 지연을 둔다.', reason: '지연 없이 곧바로 다시 호출한다.' },
    { ...first, status: 'mismatch', statement: '마지막 오류를 호출자에게 돌려준다.', scope: 'svc/a', reason: '`Forward`는 마지막이 아닌 첫 오류를 돌려준다.' });
  return asEarlierBuilder(report);
}

// asEarlierBuilder drops the stored opening and the grades of a parsed report
// a test edited: the screen then decides the opening from the edited report,
// as it does for a revision of a builder before 29.
function asEarlierBuilder(report: AnalysisReport): AnalysisReport {
  report.sections!.opening = null;
  delete report.areas;
  for (const row of [...report.findings, ...report.observations]) delete row.reference;
  return report;
}

// ungraded drops the grades of a parsed report: the overview of a revision
// before builder 36, with its AI-centred opening and the diagnostics fold.
function ungraded(report: AnalysisReport): AnalysisReport {
  delete report.areas;
  for (const row of [...report.findings, ...report.observations]) delete row.reference;
  return report;
}

function parsed(name: keyof typeof docs): AnalysisReport {
  const doc = example(name);
  return parseAnalysisReport(doc, doc.run_id);
}

function overviewOf(report: AnalysisReport) {
  render(<ReportDocument report={report} />);
  return { report, overview: screen.getByRole('tabpanel', { name: t.sections.overview }) };
}

describe('action-first overview', () => {
  it('opens with action cards, most severe first, carrying the fix and the check', () => {
    const { report, overview } = overviewOf(scenario());
    const cards = [...overview.querySelectorAll<HTMLElement>('.report-action-card:not(.report-mismatch-card)')];
    expect(cards.map(card => card.querySelector('h6')!.textContent)).toEqual([
      '재시도 반복에서 앞선 시도의 오류를 덮어씀', '빈 응답을 성공으로 취급한다', '로그에 요청 본문이 남는다']);
    const first = within(cards[0]);
    expect(first.getByText(t.validation.supported)).toBeTruthy();
    expect(first.getByText(a.conditions.verified)).toBeTruthy();
    expect(first.getByText(a.conditions.assumed)).toBeTruthy();
    expect(first.getByText(a.impact)).toBeTruthy();
    expect(first.getByText(a.recommendation)).toBeTruthy();
    expect(first.getByText(a.verification)).toBeTruthy();
    expect(first.getByText('호출자가 오류를 따로 기록하는지는 확인하지 못했다.')).toBeTruthy();
    expect(cards[0].textContent).toContain('func Forward() error {');
    expect(first.getByRole('button', { name: a.evidenceLink(1, 0) })).toBeTruthy();
    expect(within(cards[1]).getByText(t.validation.reproduced)).toBeTruthy();
    // The cards come before the status table.
    const table = overview.querySelector('#report-coverage')!;
    expect(cards[2].compareDocumentPosition(table) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    // The card count is the number the overview row prints.
    const row = readingSummary(report).find(x => x.section === 'code_review' && x.label === t.reading.codeOutcome)!;
    expect(row.count).toBe(String(cards.length));
  });

  it('lists document mismatches with the promise, the observed behaviour and both places, mismatches first', () => {
    const { overview } = overviewOf(scenario());
    const cards = [...overview.querySelectorAll<HTMLElement>('.report-mismatch-card')];
    expect(cards.map(card => card.querySelector('h6')!.textContent)).toEqual(['마지막 오류를 호출자에게 돌려준다.', '재시도 사이에 지연을 둔다.']);
    const first = within(cards[0]);
    expect(first.getByText(a.observed)).toBeTruthy();
    expect(first.getByText(a.documentLocation)).toBeTruthy();
    expect(first.getByText(a.codeLocation)).toBeTruthy();
    expect(first.getByText(a.interpretation)).toBeTruthy();
    expect(first.getByText('Forward', { selector: 'code' })).toBeTruthy();
  });

  it('collapses candidates, secondary-path items and tool diagnostics grouped by rule', () => {
    const { overview } = overviewOf(scenario());
    const fold = (title: string) => within(overview).getByText(title).closest('details')!;
    expect(fold(a.candidates(1)).open).toBe(false);
    expect(fold(a.secondary(1)).open).toBe(false);
    const diagnostics = fold(a.diagnosticsTriaged(2, 0, 1, 2, 1));
    expect(diagnostics.open).toBe(false);
    expect(within(diagnostics).getAllByText(a.diagnosticCount(1))).toHaveLength(2);
    expect(diagnostics.textContent).toContain('SA4006');
    expect(diagnostics.textContent).toContain('gateway.go:13');
    expect(fold(a.candidates(1)).textContent).toContain('취소된 컨텍스트로 Forward를 호출해 반환 시간을 확인한다.');
    // Neither is an action card.
    expect(overview.querySelectorAll('.report-action-card[data-finding-card="review_pending"]')).toHaveLength(0);
    expect(overview.querySelectorAll('.report-action-card[data-finding-card="review_fixture"]')).toHaveLength(0);
  });

  it('lists a candidate that was not sent to verification in the secondary-path fold with its fixed label', () => {
    for (const includesCode of [true, false]) {
      const report = scenario();
      report.includesCode = includesCode;
      const f = report.findings.find(x => x.id === 'review_fixture')!;
      f.validation = 'unreviewed';
      f.limitations = ['candidate_not_shipped'];
      f.verification = ['호출자와 테스트에서 후보의 발생 조건을 확인하세요.'];
      const plan = actionPlan(report, report.sections!);
      expect(plan.secondary.map(x => x.id)).toContain('review_fixture');
      expect(plan.actions.map(x => x.id)).not.toContain('review_fixture');
      const { overview } = overviewOf(report);
      const fold = within(overview).getByText(a.secondary(1) + a.secondaryNotShipped(1)).closest('details')!;
      expect(fold.open).toBe(false);
      expect(fold.textContent).toContain(a.notShippedLabel);
      expect(fold.textContent).toContain(a.notShippedText);
      expect(fold.textContent).toContain('fixtures/data.go');
      expect(fold.textContent).not.toContain('호출자와 테스트에서 후보의 발생 조건을 확인하세요.');
      expect(overview.querySelectorAll('.report-action-card[data-finding-card="review_fixture"]')).toHaveLength(0);
      cleanup();
    }
  });

  it('lists a hypothesis about diagnostics outside shipped code with its verified state, never as an action', () => {
    const report = scenario();
    const f = report.findings.find(x => x.id === 'review_fixture')!;
    f.validation = 'supported';
    f.limitations = ['hypothesis_not_shipped'];
    const plan = actionPlan(report, report.sections!);
    expect(plan.secondary.map(x => x.id)).toContain('review_fixture');
    expect(plan.actions.map(x => x.id)).not.toContain('review_fixture');
    expect(plan.candidates.map(x => x.id)).not.toContain('review_fixture');
    const { overview } = overviewOf(report);
    const fold = within(overview).getByText(a.secondary(1) + a.secondaryHypotheses(1)).closest('details')!;
    expect(fold.open).toBe(false);
    expect(fold.textContent).toContain(a.hypothesisNotShippedLabel);
    expect(fold.textContent).toContain(a.hypothesisNotShippedText);
    expect(fold.textContent).not.toContain(a.notShippedLabel);
    expect(overview.querySelectorAll('.report-action-card[data-finding-card="review_fixture"]')).toHaveLength(0);
  });

  it('keeps the code-free export to locations and states', () => {
    const report = scenario();
    report.includesCode = false;
    const omitted = '(코드 미포함: 생략)';
    for (const f of report.findings) {
      f.title = `${f.category} 항목 (${f.locations[0]})`;
      f.impact = f.recommendation = f.severityReason = omitted;
      f.verification = f.limitations = [];
      f.conditions = f.claims = [];
      for (const e of f.evidence) delete e.excerpt;
    }
    for (const c of report.sections!.documents.comparisons) c.statement = c.reason = omitted;
    const { overview } = overviewOf(report);
    expect(overview.textContent).not.toContain('func Forward');
    expect(overview.textContent).toContain(a.leadCodeFree);
    expect(overview.querySelectorAll('.report-action-card:not(.report-mismatch-card)').length).toBeGreaterThan(0);
    expect(within(overview).getAllByText(t.validation.supported).length).toBeGreaterThan(0);
    const opening = overview.querySelector('.report-actions')!;
    expect(opening.textContent).not.toContain(omitted);
  });

  it('says plainly what an empty list means for an accepted review, a missing review and a failed run', () => {
    const accepted = overviewOf(asEarlierBuilder(parsed('report-slices.json'))).overview;
    expect(within(accepted).getByText(t.codeReading.none)).toBeTruthy();
    expect(within(accepted).getByText(a.noneNotAProof)).toBeTruthy();
    expect(within(accepted).queryByText(a.notAssessed)).toBeNull();
    cleanup();
    const missing = overviewOf(asEarlierBuilder(parsed('report-pull-request.json'))).overview;
    expect(within(missing).getByText(a.notAssessed)).toBeTruthy();
    expect(within(missing).queryByText(t.codeReading.none)).toBeNull();
    cleanup();
    const stopped = asEarlierBuilder(parsed('report-slices.json'));
    stopped.status = 'failed';
    const failed = overviewOf(stopped).overview;
    expect(within(failed).getByText(a.notAssessed)).toBeTruthy();
    expect(within(failed).queryByText(t.codeReading.none)).toBeNull();
  });

  it('shows what was not analysed under the verdict and links to the status table', () => {
    const { overview } = overviewOf(scenario());
    const note = overview.querySelector('.report-coverage-note')!;
    expect(note.textContent).toContain(a.coverageLead);
    expect(note.textContent).toContain('분석하지 못했거나 일부만 분석한 범위가 7건 있습니다.');
    // The note is one visible line in the column beside the items to check first, not hidden in a fold.
    expect(note.querySelector('summary')!.textContent).toContain(a.coverageLead);
    expect(overview.querySelector('.report-action-card')).not.toBeNull();
    const table = overview.querySelector<HTMLElement>('#report-coverage')!;
    fireEvent.click(within(note as HTMLElement).getByRole('button', { name: a.coverageLink }));
    expect(document.activeElement).toBe(table);
  });

  it('plans the same findings the overview row counts', () => {
    const report = scenario();
    const plan = actionPlan(report, report.sections!);
    expect(plan.actions.map(f => f.id)).toEqual(['review_interpret_1', 'review_second', 'review_third']);
    expect(plan.secondary.map(f => f.id)).toEqual(['review_fixture']);
    expect(plan.candidates.map(f => f.id).sort()).toEqual(['review_pending'].sort());
    expect(plan.opening.lead).toBe('actions');
    expect(plan.mismatches.map(m => m.comparison.status)).toEqual(['mismatch', 'partial']);
  });
  it('lists the confirmed secondary findings before an unconfirmed more severe one', () => {
    const report = scenario();
    const fixture = report.findings.find(f => f.id === 'review_fixture')!;
    fixture.severity = 'low';
    report.findings.push({ ...structuredClone(fixture), id: 'review_fixture_pending', severity: 'critical', validation: 'unreviewed', observations: [] });
    report.sections!.codeReview.findings.push('review_fixture_pending');
    expect(actionPlan(report, report.sections!).secondary.map(f => f.id)).toEqual(['review_fixture', 'review_fixture_pending']);
  });
  it('opens the evidence of a card in the code analysis tab and names the document comparison', () => {
    const { overview } = overviewOf(scenario());
    fireEvent.click(within(overview.querySelector<HTMLElement>('[data-finding-card="review_second"]')!).getByRole('button', { name: a.evidenceLink(1, 0) }));
    const tab = screen.getByRole('tab', { name: t.sections.titles.code_review });
    expect(tab.getAttribute('aria-selected')).toBe('true');
    const panel = screen.getByRole('tabpanel', { name: t.sections.titles.code_review });
    expect(panel.querySelector('.report-finding-heading')?.textContent).toBe('빈 응답을 성공으로 취급한다');
    cleanup();
    const again = overviewOf(scenario()).overview;
    fireEvent.click(within(again.querySelector<HTMLElement>('.report-mismatch-card')!).getByRole('button', { name: a.openComparison }));
    expect(screen.getByRole('tab', { name: t.sections.titles.documents }).getAttribute('aria-selected')).toBe('true');
  });

  it('splits the diagnostics by triage result with the default severity, the reason and what was not triaged', () => {
    const { overview } = overviewOf(ungraded(parsed('report.json')));
    const diagnostics = within(overview).getByText(a.diagnosticsTriaged(2, 0, 1, 2, 1)).closest('details')!;
    expect(diagnostics.textContent).toContain(a.diagnosticsTriageNote);
    const buckets = [...diagnostics.querySelectorAll<HTMLElement>('.report-diag-bucket')];
    expect(buckets.map(b => b.dataset.bucket)).toEqual(['attention', 'not_triaged']);
    const attention = within(buckets[0]);
    expect(attention.getByText(a.diagnosticBucket.attention(1))).toBeTruthy();
    expect(buckets[0].textContent).toContain('SA6005');
    expect(attention.getByText(a.triageClassification.unclear)).toBeTruthy();
    expect(buckets[0].textContent).toContain('호출자 코드가 입력에 없어 진단의 영향을 판단할 수 없다.');
    expect(attention.getByText(a.defaultSeverity(t.severity.low))).toBeTruthy();
    // The diagnostic the interpret role covered is not triaged, and the fold says so.
    expect(buckets[1].textContent).toContain('SA4006');
    expect(buckets[1].textContent).toContain(a.diagnosticBucketNote.not_triaged + ' ' + a.diagnosticInterpreted(1));
  });

  it('says how many diagnostics of the fold and of each triage result are on paths that are not shipped code', () => {
    const doc = example('report.json');
    // The example's SA4006 diagnostic stands for one in a test file.
    const marked = doc.observations.filter((o: Doc) => o.rule_id === 'SA4006');
    expect(marked).toHaveLength(1);
    marked[0].path_class = 'test';
    const report = ungraded(parseAnalysisReport(doc, doc.run_id));
    expect(report.observations.find(o => o.rule === 'SA4006')!.pathClass).toBe('test');
    const { overview } = overviewOf(report);
    const diagnostics = within(overview).getByText(a.diagnosticsTriaged(2, 0, 1, 2, 1)).closest('details')!;
    const rows = [...diagnostics.querySelectorAll<HTMLElement>('.report-diag-paths')].map(x => x.textContent);
    // The fold as a whole, then the not triaged bucket that holds the diagnostic; the other bucket says nothing.
    expect(rows).toEqual([a.diagnosticPaths(1, 1), a.diagnosticPaths(1, 0)]);
    expect(diagnostics.querySelector('.report-diag-bucket[data-bucket="not_triaged"] .report-diag-paths')).not.toBeNull();
    expect(diagnostics.querySelector('.report-diag-bucket[data-bucket="attention"] .report-diag-paths')).toBeNull();
    // Without a class (the report as stored) the fold shows no such row.
    cleanup();
    const plain = within(overviewOf(ungraded(parsed('report.json'))).overview).getByText(a.diagnosticsTriaged(2, 0, 1, 2, 1)).closest('details')!;
    expect(plain.querySelectorAll('.report-diag-paths')).toHaveLength(0);
    // A class needs builder 23, a location and one of the five classes.
    const broken = (edit: (d: Doc) => void) => {
      const d = example('report.json');
      edit(d);
      return () => parseAnalysisReport(d, d.run_id);
    };
    expect(broken(d => { d.builder.version = '22'; delete d.code_review.lead_followups; })).not.toThrow();
    expect(broken(d => { d.builder.version = '22'; delete d.code_review.lead_followups; d.observations[0].path_class = 'test'; })).toThrow();
    expect(broken(d => { d.observations[0].path_class = 'unknown'; })).toThrow();
    expect(broken(d => { d.observations[0].path_class = 'test'; d.observations[0].location = null; d.observations[0].location_state = 'unresolved'; })).toThrow();
  });

  it('keeps a harmless group with its reason and cited code, and a refuted problem with a link to its finding', () => {
    const report = ungraded(parsed('report.json'));
    const triage = report.sections!.codeReview.triage!;
    const g = triage.groups[0];
    Object.assign(g, { classification: 'harmless', bucket: 'harmless', reason: '앞선 검사가 이 경로를 막는다.', locations: [{ path: 'svc/a/gateway.go', start: 3, end: 9 }] });
    let { overview } = overviewOf(report);
    let bucket = overview.querySelector<HTMLElement>('.report-diag-bucket[data-bucket="harmless"]')!;
    expect(within(bucket).getByText(a.diagnosticBucket.harmless(1))).toBeTruthy();
    expect(within(bucket).getByText(a.triageClassification.harmless)).toBeTruthy();
    expect(bucket.textContent).toContain('앞선 검사가 이 경로를 막는다.');
    expect(bucket.textContent).toContain('svc/a/gateway.go');
    cleanup();
    Object.assign(g, { classification: 'problem', bucket: 'refuted', reason: null, locations: [], finding: 'review_investigate_1' });
    ({ overview } = overviewOf(report));
    bucket = overview.querySelector<HTMLElement>('.report-diag-bucket[data-bucket="refuted"]')!;
    expect(within(bucket).getByText(a.diagnosticBucket.refuted(1))).toBeTruthy();
    expect(within(bucket).getByText(a.triageRefuted)).toBeTruthy();
    fireEvent.click(within(bucket).getByRole('button', { name: a.openFinding }));
    expect(screen.getByRole('tab', { name: t.sections.titles.code_review }).getAttribute('aria-selected')).toBe('true');
  });

  it('renders an older revision without triage as one list and rejects a triage it cannot place', () => {
    const doc = example('report.json');
    delete doc.code_review.diagnostic_triage;
    doc.tasks = doc.tasks.filter((x: Doc) => !/^review\.(triage|verify)\.t/.test(x.key));
    const older = ungraded(parseAnalysisReport(doc, doc.run_id));
    expect(older.sections!.codeReview.triage).toBeNull();
    const { overview } = overviewOf(older);
    const diagnostics = within(overview).getByText(a.diagnostics(2, 2, 1)).closest('details')!;
    expect(diagnostics.querySelectorAll('.report-diag-bucket')).toHaveLength(0);
    const broken = (edit: (d: Doc) => void) => {
      const d = example('report.json');
      edit(d);
      return () => parseAnalysisReport(d, d.run_id);
    };
    expect(broken(d => { d.code_review.diagnostic_triage.groups[0].observation_ids = ['obs_unknown']; })).toThrow();
    expect(broken(d => { d.code_review.diagnostic_triage.groups[0].bucket = 'harmless'; })).toThrow();
    expect(broken(d => { d.code_review.diagnostic_triage.triaged = 2; })).toThrow();
  });

  it('says a partial review that found nothing may have missed what it did not read', () => {
    const report = asEarlierBuilder(parsed('report-slices.json'));
    report.aiReview = 'partial';
    const { overview } = overviewOf(report);
    expect(within(overview).getByText(a.nonePartial)).toBeTruthy();
    expect(within(overview).getByText(a.noneNotAProof)).toBeTruthy();
  });
});

describe('a finding a lead follow-up refined', () => {
  it('shows the original candidate, its lead and the follow-up, and only on an investigation finding', () => {
    const doc = example('report.json');
    const lineage = { task_key: 'review.leads', candidate_id: 'investigate_1', lead: 'lead_1', original_title: '재시도 뒤 오류를 잃을 수 있음' };
    doc.findings.find((f: Doc) => f.id === 'review_investigate_1').lead_refinement = lineage;
    const report = parseAnalysisReport(doc, doc.run_id);
    expect(report.findings.find(f => f.id === 'review_investigate_1')!.refinement).toEqual(
      { task: 'review.leads', candidate: 'investigate_1', lead: 'lead_1', originalTitle: lineage.original_title });
    render(<FindingCard f={report.findings.find(f => f.id === 'review_investigate_1')!} />);
    expect(screen.getAllByText(t.refinement).length).toBeGreaterThan(0);
    expect(screen.getAllByText(lineage.original_title).length).toBeGreaterThan(0);

    const other = example('report.json');
    other.findings.find((f: Doc) => f.id === 'review_interpret_1').lead_refinement = lineage;
    expect(() => parseAnalysisReport(other, other.run_id)).toThrow();
    const older = example('report.json');
    older.builder.version = '25';
    delete older.code_review.lead_followups;
    older.findings.find((f: Doc) => f.id === 'review_investigate_1').lead_refinement = lineage;
    expect(() => parseAnalysisReport(older, older.run_id)).toThrow();
  });
});

// TC-638: a finding into which the builder folded another review scope's
// finding of the same defect (builder 32) shows how many and from which
// task; the parser refuses a fold on a finding that is no investigation
// finding, of another task, or in an earlier builder's report.
describe('a finding that folds another review scope', () => {
  it('shows the folded findings and refuses a malformed fold', () => {
    const doc = example('report.json');
    const location = { snapshot_id: doc.inputs.snapshot_id, path: 'svc/folded_only.go', start_line: 5, end_line: 6 };
    const merged = [{ id: 'review_s001_investigate_2', task_key: 'review.investigate.s001', title: '합친 결과의 제목', condition: '합친 결과의 조건', impact: '합친 결과의 영향',
      severity: 'low', evidence: [{ id: 'ev_x', kind: 'code', location, blob_sha256: 'c'.repeat(64) }], counterevidence_ids: [] }];
    doc.findings.find((f: Doc) => f.id === 'review_investigate_1').merged_findings = merged;
    const report = parseAnalysisReport(doc, doc.run_id);
    const shown = report.findings.find(f => f.id === 'review_investigate_1')!;
    expect(shown.merged).toEqual([{ id: 'review_s001_investigate_2', task: 'review.investigate.s001', severity: 'low', title: '합친 결과의 제목', condition: '합친 결과의 조건',
      impact: '합친 결과의 영향', places: [{ path: 'svc/folded_only.go', start: 5, end: 6, counter: false }] }]);
    // The folded finding's evidence is not the shown finding's.
    expect(shown.evidence.some(e => e.id === 'ev_x')).toBe(false);
    // A review left on the folded finding's identity is shown in its entry, not applied.
    const status = [{ findingID: 'review_s001_investigate_2', fingerprint: null, match: 'applied', issue: { number: 7, url: 'https://github.com/acme/widget/issues/7' },
      review: { version: 1, disposition: 'false_positive', reason: '', pathPrefix: null, expiresAt: null, expired: false, actorID: 'u', createdAt: '2026-12-01T00:00:00Z', runID: 'r', reportRevision: 1, findingID: 'review_s001_investigate_2' } }];
    render(<FindingCard f={shown} merged={status as never} />);
    expect(screen.getAllByText(t.merged).length).toBeGreaterThan(0);
    const disclosure = document.querySelector('[data-merged="review_s001_investigate_2"] details')!;
    expect(disclosure.hasAttribute('open')).toBe(false);
    for (const text of ['합친 결과의 제목', '합친 결과의 조건', '합친 결과의 영향', 'svc/folded_only.go:5-6', 'review.investigate.s001', '#7']) expect(disclosure.textContent).toContain(text);
    expect(disclosure.querySelector('[data-merged-review="false_positive"]')?.textContent).toContain('적용하지 않음');
    cleanup();
    // The built report with a fold says in its code review section how many were folded.
    const built = { ...structuredClone(foldedReport), demo: false, project: { name: 'Billing gateway', source: 'fixtures/modules/slices/input' } } as Doc;
    const folded = parseAnalysisReport(built, built.run_id);
    expect(folded.sections!.codeReview.mergedFindings).toBe(1);
    render(<ReportDocument report={folded} />);
    fireEvent.click(screen.getByRole('tab', {name: t.sections.titles.code_review}));
    expect(document.querySelector('[data-merged-total="1"]')?.textContent).toBe(t.mergedTotal(1));
    const free = example('report.json');
    free.findings.find((f: Doc) => f.id === 'review_investigate_1').merged_findings = [{ ...merged[0], title: '' }];
    expect(() => parseAnalysisReport(free, free.run_id)).toThrow();

    const other = example('report.json');
    other.findings.find((f: Doc) => f.id === 'review_interpret_1').merged_findings = merged;
    expect(() => parseAnalysisReport(other, other.run_id)).toThrow();
    const wrongTask = example('report.json');
    wrongTask.findings.find((f: Doc) => f.id === 'review_investigate_1').merged_findings = [{ ...merged[0], task_key: 'review.investigate.s002' }];
    expect(() => parseAnalysisReport(wrongTask, wrongTask.run_id)).toThrow();
    const older = example('report.json');
    older.builder.version = '31';
    older.findings.find((f: Doc) => f.id === 'review_investigate_1').merged_findings = merged;
    expect(() => parseAnalysisReport(older, older.run_id)).toThrow();
  });
});

it('keeps one action group, no inline reading guide and folded coverage records', () => {
  const doc = example('report.json');
  const report = parseAnalysisReport(doc, doc.run_id);
  render(<ReportDocument report={report} />);
  const group = document.querySelector('.report-actions .report-group')!;
  expect(group.textContent).toContain('비밀정보로 보이는 값');
  expect(group.textContent).not.toMatch(/unreviewed|supported|inconclusive|refuted|reproduced|review_interpret_1/);
  expect(group.textContent?.match(/발생 조건/g)).toHaveLength(1);
  // The reading guide is the written guide behind the help link, not a block of the overview.
  expect(screen.queryByText('읽는 법')).toBeNull();
  expect(screen.getAllByRole('link', {name: ko.help.label}).length).toBeGreaterThan(0);
  expect(screen.queryByRole('heading', {name: '함께 확인할 것'})).toBeNull();
  fireEvent.click(screen.getByRole('tab', {name: t.sections.titles.code_review}));
  for (const title of [/단서 후속 조사.*0/, /모듈 3개 중 2개/]) {
    expect([...document.querySelectorAll('summary')].some(el => title.test(el.textContent ?? '') && !el.parentElement?.hasAttribute('open'))).toBe(true);
  }
});

it('links failed checks to a single explanation and keeps the zero warning at the check', () => {
  const doc = example('report.json');
  render(<ReportDocument report={parseAnalysisReport(doc, doc.run_id)} />);
  fireEvent.click(screen.getByRole('tab', {name: t.sections.titles.static_analysis}));
  const links = screen.getAllByRole('button', {name: /분석 공백 보기 · 0건은 통과가 아님/});
  expect(links.length).toBeGreaterThan(0);
  fireEvent.click(links[0]);
  expect(screen.getByRole('tab', {name: t.sections.titles.gaps}).getAttribute('aria-selected')).toBe('true');
  expect(within(screen.getByRole('tabpanel', {name: t.sections.titles.gaps})).getAllByText(/노드의 toolchain이 없거나/)).toHaveLength(1);
});

it.each(conditionCases)('renders condition rows for $name', ({ conditions, keep }) => {
  const report = scenario();
  const finding = report.findings.find(f => f.id === 'review_interpret_1')!;
  finding.conditions = conditions.map(c => ({ ...c, evidence: ['same-evidence'] }));
  const { overview } = overviewOf(report);
  const card = overview.querySelector('[data-finding-card="review_interpret_1"]')!;
  const rows = Array.from(card.querySelectorAll('dt')).filter(dt => [a.conditions.assumed, a.conditions.verified].includes(dt.textContent!));
  expect(rows.map(dt => [dt.textContent, dt.nextElementSibling?.textContent])).toEqual(keep.map(i => [a.conditions[conditions[i].status], conditions[i].statement]));
});

it('names the review task and file line coverage tables', () => {
  const { report } = overviewOf(parsed('report-slices.json'));
  fireEvent.click(screen.getByRole('tab', {name: t.sections.titles.code_review}));
  expect(report.sections!.codeReview.ledger?.files?.length).toBeGreaterThan(0);
  expect(screen.getByText('구간별 검토 작업과 파일별 검토 줄 수').tagName).toMatch(/^H[1-6]$/);
});

it('uses the published badges in the reading guide and localizes the rejected reproduction reason', () => {
  const guide = t.guideLines.join(' ');
  for(const state of ['unreviewed','inconclusive','refuted','supported','reproduced']) expect(guide).toContain(t.validation[state]);
  expect(t.reasons.reproduction_claim_rejected).toContain(t.validation.inconclusive);
  expect(t.reasons.reproduction_claim_rejected).not.toMatch(/inconclusive/);
});

it('keeps section attention and opens the refuted priority from the coverage fold', () => {
  const report=asEarlierBuilder(parsed('report.json'));
  const f=report.findings.find(x=>x.validation==='refuted')!;
  report.priorities=[f.id];
  report.sections!.attention=[
    {section:'static_analysis',code:'actionable_findings',count:1},
    {section:'code_review',code:'actionable_findings',count:1},
    {section:'static_analysis',code:'pending_candidates',count:3},
  ];
  const {overview}=overviewOf(report);
  const fold=within(overview).getByText(t.reading.operations).closest('details')!;
  fold.open=true; fireEvent(fold,new Event('toggle'));
  const entries=Array.from(fold.querySelectorAll('ul.attention li'));
  expect(entries.map(x=>x.textContent)).toHaveLength(3);
  expect(entries[0].textContent).toContain(t.sections.titles.static_analysis);
  expect(entries[1].textContent).toContain(t.sections.attentionText.pending_candidates(3));
  expect(entries[2].textContent).toBe((f.displayTitle??f.title)+' — '+t.validation.refuted+' · '+t.severity[f.severity]);
  fireEvent.click(within(entries[2] as HTMLElement).getByRole('button'));
  expect(screen.getByRole('tab',{name:t.sections.titles.code_review}).getAttribute('aria-selected')).toBe('true');
  expect(document.activeElement?.closest('details[data-finding-id]')?.getAttribute('data-finding-id')).toBe(f.id);
});

it.each(['not_performed','performed'])('explains notices without code actions (%s) and leaves missing destinations as text', status=>{
  const report=asEarlierBuilder(parsed('report.json'));report.findings=[];report.aiReview=status;
  report.sections!.attention=[{code:'secrets_detected',section:'missing',count:1}];
  const {overview}=overviewOf(report);
  const list=overview.querySelector('.report-ranked-actions')!;
  expect(list.textContent).toContain(t.sections.attentionText.secrets_detected(1));
  expect(list.querySelector('button,a')).toBeNull();
  expect(overview.querySelector('.report-actions')?.textContent).toContain('아래 항목');
  expect(overview.querySelector('.report-actions')?.textContent).not.toContain('목록이 비어');
});

it('shows Korean badge words for every validation state in the overview', () => {
  const report = scenario();
  report.priorities.push('review_investigate_1');
  const { overview } = overviewOf(report);
  const fold = within(overview).getByText(t.reading.operations).closest('details')!;
  fold.open = true;
  fireEvent(fold, new Event('toggle'));
  for (const state of ['supported', 'unreviewed', 'refuted', 'inconclusive', 'reproduced']) {
    expect(overview.textContent).toContain(t.validation[state]);
    expect(overview.textContent).not.toMatch(new RegExp('\\b' + state + '\\b'));
  }
});
