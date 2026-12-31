// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import sectioned from '../../examples/report.json';
import flat from '../../examples/report-go-vet.json';
import withSlices from '../../examples/report-slices.json';
import unscreened from '../../internal/report/testdata/report-unscreened.json';
import screenUnusable from '../../internal/report/testdata/report-screen-unusable.json';
import { parseAnalysisReport, sourceEvidenceURL } from './analysisReport';
import { ReportDocument } from './ReportPanel';
import { ReportPreview, explainReason } from './ReportParts';
import { reportKo as t } from './locales/report-ko';

afterEach(cleanup);

function openDisclosure(summary: HTMLElement) {
  const details = summary.closest('details')!;
  details.open = true;
  fireEvent(details, new Event('toggle'));
  return details;
}

function omitMetricExcerpts(doc: Record<string, any>) {
  for (const { metric } of doc.observations) {
    if (!metric) continue;
    delete metric.excerpt;
    delete metric.counterpart_excerpt;
  }
}

// examples/report.json is a report of fixtures/modules/input, stored with
// demo: true;
// examples/report-go-vet.json is a revision published before the sections.
function example(name: 'report.json' | 'report-go-vet.json' | 'report-slices.json' | 'report-unscreened.json' | 'report-screen-unusable.json'): Record<string, any> {
  const docs = { 'report.json': sectioned, 'report-go-vet.json': flat, 'report-slices.json': withSlices, 'report-unscreened.json': unscreened, 'report-screen-unusable.json': screenUnusable };
  const doc = structuredClone(docs[name]) as Record<string, any>;
  doc.demo = false;
  // Exercise the archived disclosure layout; new publication metadata enables tabs.
  delete doc.project;
  return doc;
}

// olderBuilder relabels doc as a revision of an earlier builder. Builder 22
// added the diagnostic triage and builder 26 the lead follow-ups, which an
// older revision does not carry.
function olderBuilder(doc: Record<string, any>, version: string) {
  doc.builder.version = version;
  if (Number(version) < 22 && doc.code_review) delete doc.code_review.diagnostic_triage;
  if (Number(version) < 26 && doc.code_review) delete doc.code_review.lead_followups;
}

describe('code-derived documentation coverage', () => {
  it('pairs a declared selector with its exact searched guides and omits the section when there are no gaps', () => {
    const doc = example('report.json');
    doc.project = { name: 'Report printer' };
    const guides = doc.documents.items
      .filter((item: { status: string; class: string }) => item.status === 'selected' && ['readme', 'design', 'other'].includes(item.class))
      .map(({ path, line_count }: { path: string; line_count: number }) => ({ path, line_count }));
    expect(guides.length).toBeGreaterThan(0);
    const gap = {
      kind: 'cli_option', symbol: '--report-zone', default: 'UTC', scope: '.',
      source: { path: 'cmd/tool/main.go', start_line: 12, end_line: 12 },
      searched: guides,
    };
    doc.documents.documentation_gaps = [gap];
    const { rerender } = render(<ReportDocument report={parseAnalysisReport(doc, doc.run_id)} />);
    const documentsTab = t.sections.titles.documents;
    fireEvent.click(screen.getByRole('tab', { name: documentsTab }));
    const panel = within(screen.getByRole('tabpanel', { name: documentsTab }));
    const table = within(panel.getByText(t.documentationGaps.heading).parentElement!);
    expect(table.getByText('--report-zone')).toBeTruthy();
    expect(table.getByText('UTC')).toBeTruthy();
    expect(table.getByText('cmd/tool/main.go:12')).toBeTruthy();
    for (const file of guides) {
      expect(table.getByText(file.line_count > 1 ? `${file.path}:1–${file.line_count}` : `${file.path}:1`)).toBeTruthy();
    }

    delete doc.documents.documentation_gaps;
    rerender(<ReportDocument report={parseAnalysisReport(doc, doc.run_id)} />);
    expect(screen.queryByText(t.documentationGaps.heading)).toBeNull();
  });
});

describe('existing test results', () => {
  const failure = { name: 'TestRetainsDeclaration', path: 'internal/billing/adjustment_test.go', line: 42 };
  const commit = '9'.repeat(40);
  function testReport() {
    const doc = example('report.json');
    olderBuilder(doc, '18');
    doc.inputs = { ...doc.inputs, profile: 'with-tests', source_kind: 'git', commit_sha: commit };
    doc.project = { name: 'Billing', source: 'https://github.com/example/billing' };
    doc.coverage.test_status = 'failed';
    const execution = { name: 'test.run', status: 'exited', cleanup: 'confirmed', cwd: '.' };
    doc.tasks.push(
      { key: 'test.go', status: 'failed', reason: 'test_command_failed' },
      { key: 'test.go.m02', status: 'succeeded', reason: null },
      { key: 'test.python', status: 'failed', reason: 'test_command_failed' },
    );
    doc.executions.push(
      { ...execution, task_key: 'test.go', exit_code: 1, go_test_failures: [failure] },
      { ...execution, task_key: 'test.go.m02', exit_code: 0, cwd: 'modules/fees' },
      { ...execution, task_key: 'test.python', exit_code: 2 },
    );
    return doc;
  }

  it('shows the failed test declaration, command exit and older task outcomes distinctly', () => {
    const doc = testReport();
    const { container } = render(<ReportDocument report={parseAnalysisReport(doc, doc.run_id)} />);
    fireEvent.click(screen.getByRole('button', { name: t.reading.viewArea(t.reading.testsOutcome) }));
    const results = container.querySelector<HTMLDetailsElement>('.report-test-results')!;
    expect(results.open).toBe(true);
    const table = within(results).getByRole('table');
    expect(within(table).getAllByRole('columnheader').map(cell => cell.textContent)).toEqual([t.tests.test, t.tests.declaration, t.sections.col.status]);
    const known = within(table).getByText(failure.name).closest('tr')!;
    const location = `${failure.path}:${failure.line}`;
    const link = within(known).getByRole('link', { name: t.sourceActionAt(t.viewTestCode, location) });
    expect(link.textContent).toBe(location);
    expect(link.getAttribute('href')).toBe(`https://github.com/example/billing/blob/${commit}/${failure.path}#L42-L42`);
    expect(within(known).getByText(t.tests.testFailed)).toBeTruthy();
    expect(within(known).getByText(t.tests.commandExit(1))).toBeTruthy();
    expect(within(table).getByText(t.tests.unidentified).closest('tr')?.textContent).toContain(t.tests.statuses.failed);
    expect(within(table).getByText(t.tests.statuses.passed).closest('tr')?.textContent).toContain(t.tests.commandExit(0));
    expect(within(table).queryByText('test.go')).toBeNull();
  });

  it('keeps the runner failure separate from passed assertions behind a zero exit', () => {
    const doc = testReport();
    doc.builder.version = '19';
    const key = 'test.javascript-unit';
    doc.tasks.push({ key, status: 'failed', reason: 'test_suite_failed' });
    doc.executions.push({ name: 'test.run', task_key: key, status: 'exited', exit_code: 0, cleanup: 'confirmed',
      stdout_truncated: false, stderr_truncated: false, cwd: '.',
      test_cases: { runner: 'vitest', counts: { passed: 2, failed: 0, skipped: 0 } } });
    const report = parseAnalysisReport(doc, doc.run_id);
    expect(report.testResults?.tasks.find(task => task.key === key)?.result).toBe('failed');
    const { container } = render(<ReportDocument report={report} />);
    const table = container.querySelector<HTMLElement>('.report-test-results table')!;
    const row = within(table).getByText('vitest').closest('tr')!;
    expect(within(row).getByText(t.tests.caseCounts(2, 0, 0))).toBeTruthy();
    expect(within(row).getByText(t.tests.commandExit(0))).toBeTruthy();
    expect(row.textContent).toContain('테스트 실행기가 실패를 보고함');
  });

  it('labels separate unittest roots with their relative discovery paths', () => {
    const doc = testReport();
    doc.builder.version = '19';
    const key = 'test.python.m01.dir01';
    doc.tasks.push({ key, status: 'succeeded', reason: null });
    const command = { name: 'test.run', task_key: key, status: 'exited', exit_code: 0, cleanup: 'confirmed',
      stdout_truncated: false, stderr_truncated: false, cwd: 'app',
      argv: ['launcher', 'python', '-B', '-m', 'unittest', 'discover', '--verbose', '-s', 'scripts', '-t', '.'],
      test_cases: { runner: 'unittest', counts: { passed: 3, failed: 0, skipped: 0 } } };
    doc.executions.push(command);
    const { container } = render(<ReportDocument report={parseAnalysisReport(doc, doc.run_id)} />);
    const table = container.querySelector<HTMLElement>('.report-test-results table')!;
    const row = within(table).getByText('unittest').closest('tr')!;
    expect(row.textContent).toContain('app/scripts');
    expect(row.textContent).toContain('통과 3');
    for (const path of ['../other', '[REDACTED]', 'tests', '.']) {
      command.argv[7] = path;
      const result = parseAnalysisReport(doc, doc.run_id).testResults;
      expect(result?.tasks.find(t => t.key === key)?.directory).toBe('app');
    }
  });

  it('shows a failing module-root unittest separately from tests directory results', () => {
    const doc = testReport();
    doc.builder.version = '19';
    const group = doc.tasks.find((x: { key: string }) => x.key === 'test.python');
    const command = doc.executions.find((x: { task_key: string }) => x.task_key === 'test.python');
    group.key = command.task_key = 'test.python-root.m01';
    command.cwd = 'app';
    command.exit_code = 1;
    command.stdout_truncated = command.stderr_truncated = false;
    command.test_cases = { runner: 'unittest', counts: { passed: 0, failed: 1, skipped: 0 } };
    doc.tasks.push({ ...group, key: 'test.python.m01', status: 'succeeded', reason: null });
    doc.executions.push({ ...command, task_key: 'test.python.m01', exit_code: 0,
      test_cases: { runner: 'unittest', counts: { passed: 1, failed: 0, skipped: 0 } } });
    const { container } = render(<ReportDocument report={parseAnalysisReport(doc, doc.run_id)} />);
    const table = container.querySelector<HTMLElement>('.report-test-results table')!;
    expect(within(table).getByText('unittest · 모듈 최상위').closest('tr')?.textContent).toContain('통과 0 · 실패 1');
    expect(within(table).getByText('unittest').closest('tr')?.textContent).toContain('통과 1 · 실패 0');
  });

  it('adds only finished package results, keeping a timeout and a failing declaration in view', () => {
    const doc = testReport();
    doc.builder.version = '19';
    const commands = doc.executions.filter((x: { name: string }) => x.name === 'test.run');
    for (const [i, key] of ['test.go', 'test.go.m02', 'test.python'].entries()) {
      const part = 'test.go.m01.p0' + (i + 1);
      const task = doc.tasks.find((x: {key: string}) => x.key === key);
      const exec = commands.find((x: {task_key: string}) => x.task_key === key);
      task.key = exec.task_key = part;
      exec.argv = ['unshare', '[REDACTED]', 'test', '-json', '-race', './part' + (i + 1) + '/...'];
      if (i === 2) {
        task.status = exec.status = 'timed_out';
        task.reason = 'timeout';
        exec.exit_code = null;
      } else {
        exec.stdout_truncated = exec.stderr_truncated = false;
        exec.test_cases = { runner: 'go', counts: { passed: i * 2, failed: 1 - i, skipped: i } };
      }
    }
    const second = doc.tasks.find((task: {key: string}) => task.key === 'test.go.m01.p02');
    const execution = commands.find((e: {task_key: string}) => e.task_key === second.key);
    const key = 'test.go.m01.p04';
    doc.tasks.push({ ...second, key, status: 'unsupported', reason: 'no_tests_executed' });
    doc.executions.push({ ...execution, task_key: key, argv: ['go', 'test', '-json', './part4/...'],
      test_cases: { runner: 'go', counts: { passed: 0, failed: 0, skipped: 1 } } });
    const report = parseAnalysisReport(doc, doc.run_id);
    expect(report.testResults?.tasks.map(x => x.result)).toEqual(['failed', 'passed', 'unverified', 'unverified']);
    const { container } = render(<ReportDocument report={report} />);
    fireEvent.click(screen.getByRole('button', { name: t.reading.viewArea(t.reading.testsOutcome) }));
    const results = container.querySelector('.report-test-results')!;
    expect(results.querySelector('summary')?.textContent).toContain('Go 테스트 4묶음 중 집계 3 · 미집계 1 · 통과 2 · 실패 1 · 건너뜀 2');
    expect(results.textContent).toContain(failure.name);
    for (const n of [1, 2, 3, 4]) {
      expect(results.textContent).toContain('묶음 ' + n);
      expect(results.textContent).toContain('./part' + n + '/...');
    }
    expect(results.textContent).not.toContain('[REDACTED]');
  });

  it('shows command metadata once for multiple failed tests in a single suite', () => {
    const doc = testReport();
    const execution = doc.executions.find((e: Record<string, unknown>) => e.task_key === 'test.go');
    execution.go_test_failures = [failure, { name: 'TestAnotherDeclaration', path: failure.path, line: 12 }];
    const { container } = render(<ReportDocument report={parseAnalysisReport(doc, doc.run_id)} />);
    fireEvent.click(screen.getByRole('button', { name: t.reading.viewArea(t.reading.testsOutcome) }));
    const results = container.querySelector<HTMLDetailsElement>('.report-test-results')!;
    expect(within(results).getAllByText(t.tests.commandExit(1))).toHaveLength(1);
    const other = within(results).getByText('TestAnotherDeclaration').closest('tr')!;
    expect(within(other).getByText(t.tests.testFailed)).toBeTruthy();
    expect(other.querySelector('.report-test-line')?.textContent).toBe(':12');
  });

  it('preserves a named failure and dependency reason when a Go command had both outcomes', () => {
    const doc = testReport();
    doc.tasks.find((task: Record<string, unknown>) => task.key === 'test.go').reason = 'test_dependencies_unavailable';
    doc.tasks.push({ key: 'test.go.m03', status: 'failed', reason: 'test_dependencies_unavailable' });
    doc.executions.push({ name: 'test.run', task_key: 'test.go.m03', status: 'exited', cleanup: 'confirmed', exit_code: 1, cwd: 'modules/deps' });
    const { container } = render(<ReportDocument report={parseAnalysisReport(doc, doc.run_id)} />);
    fireEvent.click(screen.getByRole('button', { name: t.reading.viewArea(t.reading.testsOutcome) }));
    const results = container.querySelector<HTMLDetailsElement>('.report-test-results')!;
    const observed = within(results).getByText(failure.name).closest('tr')!;
    expect(within(observed).getByText(t.tests.testFailed)).toBeTruthy();
    expect(within(observed).getByText(t.tests.commandExit(1))).toBeTruthy();
    expect(within(observed).getByText(t.reasons.test_dependencies_unavailable)).toBeTruthy();
    const withoutFailureEvidence = within(results).getByText('modules/deps').closest('tr')!;
    expect(within(withoutFailureEvidence).getByText(t.tests.unidentified)).toBeTruthy();
    expect(within(withoutFailureEvidence).getByText(t.tests.statuses.failed)).toBeTruthy();
    expect(within(withoutFailureEvidence).getByText(t.reasons.test_dependencies_unavailable)).toBeTruthy();
  });

  it('validates declaration evidence while preserving reports that predate it', () => {
    const doc = testReport();
    const run = doc.executions.find((e: Record<string, unknown>) => e.task_key === 'test.go');
    for (const failureRecords of [
      [{ ...failure, name: 'TestRetainsDeclaration/child' }],
      [{ ...failure, name: 'Testlowercase' }],
      [{ ...failure, path: '../outside_test.go' }],
      [{ ...failure, path: 'script.go' }],
      [{ ...failure, line: 0 }],
      [failure, failure],
    ]) {
      run.go_test_failures = failureRecords;
      expect(() => parseAnalysisReport(doc, doc.run_id)).toThrow('invalid report');
    }
    run.go_test_failures = [failure];
    run.cleanup = 'unconfirmed';
    expect(() => parseAnalysisReport(doc, doc.run_id)).toThrow('invalid report');
    run.cleanup = 'confirmed';
    olderBuilder(doc, '17');
    expect(() => parseAnalysisReport(doc, doc.run_id)).toThrow('invalid report');
    delete run.go_test_failures;
    expect(parseAnalysisReport(doc, doc.run_id).testResults?.tasks[0].failures).toEqual([]);
  });

  it('keeps the declaration without a source link or test name in code-free reports', () => {
    const doc = testReport();
    const removeExcerpts = (value: unknown) => {
      if (!value || typeof value !== 'object') return;
      for (const [name, item] of Object.entries(value)) {
        if (['excerpt', 'counterpart_excerpt'].includes(name)) Reflect.deleteProperty(value, name);
        else removeExcerpts(item);
      }
    };
    removeExcerpts(doc);
    doc.export.include_code = false;
    expect(() => parseAnalysisReport(doc, doc.run_id)).toThrow('invalid report');
    const run = doc.executions.find((e: Record<string, unknown>) => e.task_key === 'test.go');
    run.go_test_failures = [{ path: failure.path, line: failure.line }];
    const { container } = render(<ReportDocument report={parseAnalysisReport(doc, doc.run_id)} />);
    fireEvent.click(screen.getByRole('button', { name: t.reading.viewArea(t.reading.testsOutcome) }));
    const results = container.querySelector<HTMLDetailsElement>('.report-test-results')!;
    expect(results.querySelector('.report-test-line')?.closest('code')?.textContent).toBe(`${failure.path}:${failure.line}`);
    expect(within(results).getByText(t.tests.nameWithheld)).toBeTruthy();
    expect(within(results).queryByText(failure.name)).toBeNull();
    expect(within(results).queryByRole('link')).toBeNull();
  });
});

describe('analysis sections', () => {
  it('shows the lead follow-ups in the code review tab with the shared reason words and rejects counts the rows do not give', () => {
    const doc = example('report.json');
    doc.project = { name: 'Leads' };
    Object.assign(doc.tasks.find((x: { key: string }) => x.key === 'review.leads'), { status: 'succeeded', reason: null });
    doc.coverage.review_calls.push({ ...doc.coverage.review_calls[0], task_key: 'review.leads', role: 'leads' });
    const leads = doc.code_review.lead_followups;
    const slots = leads.tasks_planned - 1;
    expect(leads.tasks_not_run.no_review_scope).toBe(slots);
    Object.assign(leads, {
      leads_asked: 2, leads_resolved: 1, leads_unresolved: { lead_definition_not_found: 1 },
      tasks_run: 1, tasks_accepted: 1, tasks_not_run: { no_review_scope: slots }, calls: 1, new_excerpts: 1, new_lines: 12,
      dispositions: { refined: 1, contested: 1 },
    });
    render(<ReportDocument report={parseAnalysisReport(doc, doc.run_id)} />);
    const name = t.sections.titles.code_review;
    fireEvent.click(screen.getByRole('tab', { name }));
    const block = screen.getByRole('tabpanel', { name }).querySelector<HTMLElement>('.report-lead-followups')!;
    const l = t.sections.leads;
    expect(within(block).getByText(l.heading)).toBeTruthy();
    expect(within(block).getByText(l.asked(2, 1))).toBeTruthy();
    expect(within(block).getByText(l.tasks(slots + 1, 1, 1, 1))).toBeTruthy();
    expect(within(block).getByText(l.added(1, 12))).toBeTruthy();
    // Reasons in the words of the shared catalog, never the bare codes.
    for (const code of ['lead_definition_not_found', 'no_review_scope']) {
      expect(explainReason(code)).not.toBe(code);
      expect(within(block).getByText(explainReason(code))).toBeTruthy();
      expect(within(block).queryByText(code)).toBeNull();
    }
    expect(within(block).getByText(l.disposition.contested)).toBeTruthy();
    expect(within(block).getByText(l.disposition.refined)).toBeTruthy();

    const broken = (edit: (x: Record<string, any>, d: Record<string, any>) => void) => {
      const d = structuredClone(doc);
      edit(d.code_review.lead_followups, d);
      return () => parseAnalysisReport(d, d.run_id);
    };
    expect(broken(() => {})).not.toThrow();
    expect(broken(x => { x.tasks_run = 2; })).toThrow();
    expect(broken(x => { x.calls = 2; })).toThrow();
    expect(broken(x => { x.tasks_not_run = { no_review_scope: slots, no_leads: 1 }; })).toThrow();
    expect(broken(x => { x.leads_unresolved = {}; })).toThrow();
    expect(broken(x => { x.dispositions = { withdrawn: 1 }; })).toThrow();
    expect(broken(x => { x.tasks_accepted = 0; })).toThrow();
    expect(broken((_, d) => { d.builder.version = '25'; })).toThrow();
  });

  it('shows the read-only exploration counts in the code review tab and rejects counts the calls do not give', () => {
    const doc = example('report.json');
    doc.project = { name: 'Exploration' };
    const call = doc.coverage.review_calls.find((c: { role: string }) => c.role === 'investigate');
    Object.assign(call, { turns: 3, tool_calls: 4, tool_calls_sha256: '0'.repeat(64) });
    const counts = { calls: 1, tool_calls: 4, reads_requested: 3, reads_served: 2, reads_refused: 1, searches: 1, lines_read: 14, files_read: 2 };
    doc.code_review.exploration = { run: counts, roles: [{ ...counts, role: 'investigate' }], refusals: { secret_withheld: 1 } };
    render(<ReportDocument report={parseAnalysisReport(doc, doc.run_id)} />);
    const name = t.sections.titles.code_review;
    fireEvent.click(screen.getByRole('tab', { name }));
    const block = screen.getByRole('tabpanel', { name }).querySelector<HTMLElement>('.report-exploration')!;
    const e = t.sections.explore;
    expect(within(block).getByText(e.heading)).toBeTruthy();
    expect(within(block).getByText(e.run(1, 4, 3, 2, 1, 1))).toBeTruthy();
    expect(within(block).getByText(e.lines(14, 2))).toBeTruthy();
    expect(within(block).getByText(e.refusal.secret_withheld)).toBeTruthy();
    expect(within(block).queryByText('secret_withheld')).toBeNull();

    const broken = (edit: (x: Record<string, any>, d: Record<string, any>) => void) => {
      const d = structuredClone(doc);
      edit(d.code_review.exploration, d);
      return () => parseAnalysisReport(d, d.run_id);
    };
    expect(broken(() => {})).not.toThrow();
    expect(broken(x => { x.run.calls = 2; })).toThrow();
    expect(broken(x => { x.run.reads_served = 3; })).toThrow();
    expect(broken(x => { x.roles[0].role = 'documents'; })).toThrow();
    expect(broken((_, d) => { delete d.code_review.exploration; })).toThrow();
    expect(broken((_, d) => { d.builder.version = '26'; })).toThrow();
    // An older revision without the fields still reads.
    const older = example('report.json');
    olderBuilder(older, '26');
    expect(() => parseAnalysisReport(older, older.run_id)).not.toThrow();
  });

  it('counts the hypotheses about diagnostics outside shipped code, from builder 25 on', () => {
    const withCount = (builder: string) => {
      const doc = example('report-slices.json');
      olderBuilder(doc, builder);
      doc.code_review.hypotheses_not_shipped = 1;
      doc.overview.sections.find((x: { key: string }) => x.key === 'code_review').counts.hypotheses_not_shipped = 1;
      return doc;
    };
    const doc = withCount('25');
    expect(parseAnalysisReport(doc, doc.run_id).sections!.codeReview.hypothesesNotShipped).toBe(1);
    expect(t.sections.countLabels['code_review.hypotheses_not_shipped']).toContain('진단의 AI 가설');
    expect(parseAnalysisReport(example('report-slices.json'), doc.run_id).sections!.codeReview.hypothesesNotShipped).toBe(0);
    const old = withCount('24');
    expect(() => parseAnalysisReport(old, old.run_id)).toThrow();
  });

  it('counts the candidates left out because their evidence is not shipped code, from builder 24 on', () => {
    const withCount = (builder: string) => {
      const doc = example('report-slices.json');
      olderBuilder(doc, builder);
      doc.code_review.candidates_not_shipped = 2;
      doc.overview.sections.find((x: { key: string }) => x.key === 'code_review').counts.candidates_not_shipped = 2;
      return doc;
    };
    const doc = withCount('24');
    expect(parseAnalysisReport(doc, doc.run_id).sections!.codeReview.candidatesNotShipped).toBe(2);
    expect(t.sections.countLabels['code_review.candidates_not_shipped']).toContain('테스트·예제 코드만 인용');
    expect(parseAnalysisReport(example('report-slices.json'), doc.run_id).sections!.codeReview.candidatesNotShipped).toBe(0);
    const old = withCount('23');
    expect(() => parseAnalysisReport(old, old.run_id)).toThrow();
  });

  it('labels a legacy clipped document excerpt beside its whole pinned citation', () => {
    const doc = example('report.json');
    olderBuilder(doc, '17');
    const sha = '9'.repeat(40);
    doc.inputs = { ...doc.inputs, source_kind: 'git', commit_sha: sha };
    doc.project = { name: 'Billing', source: 'https://github.com/example/billing' };
    const comparison = doc.documents.comparisons[0];
    comparison.statement = '보고서 저장본의 입력을 확인한다.';
    comparison.status = 'unknown';
    comparison.code_evidence_ids = [];
    const citation = doc.documents.evidence.find((e: Record<string, unknown>) => e.id === comparison.document_evidence_ids[0]);
    citation.start_line = 1;
    citation.end_line = 16;
    citation.excerpt = { start_line: 1, end_line: 13, text: 'stored line\n'.repeat(12) + 'last stored line' };
    render(<ReportDocument report={parseAnalysisReport(doc, doc.run_id)} />);
    const tab = screen.getByRole('tab', { name: t.sections.titles.documents });
    fireEvent.click(tab);
    const panel = screen.getByRole('tabpanel', { name: t.sections.titles.documents });
    const row = within(panel).getByRole('heading', { name: comparison.statement }).closest('details')!;
    row.open = true;
    expect(within(row).getByText('인용 1–16행 · 저장 발췌 1–13행')).toBeTruthy();
    expect(within(row).getByText('last stored line')).toBeTruthy();
    const url = `https://github.com/example/billing/blob/${sha}/${citation.path}#L1-L16`;
    expect(Array.from(row.querySelectorAll('a')).some(a => a.getAttribute('href') === url)).toBe(true);
  });

  it('allows larger exact document excerpts only on current code-included reports', () => {
    const doc = example('report.json');
    const match = doc.documents.evidence.find((e: Record<string, unknown>) => e.kind === 'document');
    const lines = Array.from({length: 16}, (_, i) => `line ${i + 1}: ${'x'.repeat(112)}`);
    const start = match.start_line, end = start + lines.length - 1;
    const full = { start_line: start, end_line: end, text: lines.join('\n') };
    match.end_line = end;
    match.excerpt = full;
    olderBuilder(doc, '18');
    expect(parseAnalysisReport(doc, doc.run_id).sections!.documents.citations.find(c => c.id === match.id)?.excerpt?.end).toBe(end);
    olderBuilder(doc, '17');
    expect(() => parseAnalysisReport(doc, doc.run_id)).toThrow('invalid report');
    olderBuilder(doc, '18');
    const model = doc.findings.find((f: Record<string, unknown>) => doc.code_review.finding_ids.includes(f.id));
    const witness = model.evidence.find((e: Record<string, unknown>) => e.kind === 'code' && e.location);
    witness.kind = 'document';
    witness.location = { ...witness.location, path: match.path, start_line: start, end_line: end };
    witness.excerpt = full;
    expect(parseAnalysisReport(doc, doc.run_id).findings.find(f => f.id === model.id)?.evidence.find(e => e.id === witness.id)?.excerpt?.end).toBe(end);
    witness.kind = 'code';
    expect(() => parseAnalysisReport(doc, doc.run_id)).toThrow('invalid report');
    witness.kind = 'document';
    match.excerpt = { ...full, end_line: end - 1, text: lines.slice(0, -1).join('\n') };
    expect(() => parseAnalysisReport(doc, doc.run_id)).toThrow('invalid report');
    match.excerpt = { ...full, end_line: start + 11, text: lines.slice(0, 12).join('\n') };
    olderBuilder(doc, '17');
    delete witness.excerpt;
    expect(parseAnalysisReport(doc, doc.run_id).sections!.documents.citations.find(c => c.id === match.id)?.excerpt?.end).toBe(start + 11);
  });

  it('counts only successful accepted regular diagnostics in both static summaries', () => {
    const doc = example('report.json');
    const report = parseAnalysisReport(doc, doc.run_id);
    delete report.areas; // the task-count row of a revision before builder 36
    const sections = report.sections!;
    const source = sections.staticAnalysis.languages.flatMap(language => language.tools)[0];
    const tools = Array.from({length: 119}, (_, index) => ({
      ...source, task: 'check.m' + index, analyzer: 'go.vet', purpose: 'diagnostics',
      status: index < 73 ? 'succeeded' : 'unsupported', result: index < 73 ? 'accepted' : 'not_in_result_manifest',
      observations: [], findings: [], rules: [],
    }));
    // The old aggregate stage includes three specialized tasks even when
    // older tool rows don't state their purpose.
    const specialized = ['lizard', 'jscpd', 'gitleaks'].map(task => ({
      ...tools[0], task, purpose: null,
    }));
    sections.staticAnalysis = { stage: { state: 'partial', tasks: 122, succeeded: 76 },
      languages: [{ ecosystem: 'go', tools: [...tools, ...specialized] }] };
    sections.metrics.tasks = ['lizard', 'jscpd'];
    sections.secrets.tasks = ['gitleaks'];
    render(<ReportDocument report={report} />);
    expect(screen.getByText('결과 확보 73/119개 작업')).toBeTruthy();
    expect(screen.getByRole('cell', { name: '결과 확보 73/119개 작업 · 주요 코드 진단 0건' })).toBeTruthy();
    expect(screen.queryByText(/작업 122개 중 76개 성공/)).toBeNull();
  });

  it('uses the unique named symbol for a broad finding and leaves ambiguous excerpts unhighlighted', () => {
    const lines = [
      '// danger only appears in commentary here', 'use std::collections::HashMap;', '', 'fn unrelated() {}', '',
      'pub unsafe fn danger(p: *const i32) -> i32 {', '    *p', '}', '', 'fn another() {}',
    ];
    const preview = (text: string[]) => <ReportPreview path="src/lib.rs" start={1} end={10} title="`danger` 검토" excerpt={{ start: 1, end: 10, text: text.join('\n') }} />;
    const { container, rerender } = render(preview(lines));
    expect(screen.getByLabelText(t.excerptAt('src/lib.rs:5–9'))).toBeTruthy();
    expect(container.querySelector('.source-line[data-focus="true"]')?.textContent).toContain(lines[5]);
    expect(container.querySelector('.source-window')?.textContent).toContain(lines[6]);
    expect(container.querySelector('.source-window')?.textContent).not.toContain(lines[1]);
    rerender(preview([...lines.slice(0, 9), 'fn another() { danger(); }']));
    expect(container.querySelectorAll('.source-line')).toHaveLength(10);
    expect(container.querySelector('.source-line[data-focus="true"]')).toBeNull();
  });

  it('shows primary action zero and accepted model scope without prompting for empty document comparisons', () => {
    const doc = example('report-slices.json');
    const report = parseAnalysisReport(doc, doc.run_id);
    delete report.areas; // the action and model rows of a revision before builder 36
    report.findings = [];
    report.sections!.documents.comparisons = [];
    const modules = report.sections!.codeReview.ledger!.modules;
    const eligible = modules.reduce((count, m) => count + m.eligible, 0);
    const accepted = modules.reduce((count, m) => count + (m.accepted ?? 0), 0);
    const lines = report.sections!.codeReview.ledger!.files?.reduce((sum, f) => ({ accepted: sum.accepted + f.accepted, total: sum.total + f.total }), { accepted: 0, total: 0 });
    render(<ReportDocument report={report} />);
    expect(screen.getByRole('cell', { name: t.reading.actionCounts(0, 0) })).toBeTruthy();
    expect(screen.getByRole('cell', { name: t.reading.modelScope(accepted, eligible, lines) })).toBeTruthy();
    expect(screen.queryByRole('button', { name: t.reading.openDocumentAnalysis })).toBeNull();
    expect(screen.queryByText(t.reading.noDocumentAssessment)).toBeNull();
  });

  it('shows verified test exits and the reason for a test that did not run', () => {
    const doc = example('report.json');
    doc.inputs.profile = 'with-tests';
    doc.coverage.test_status = 'partial';
    doc.tasks.push(
      { key: 'test.go', status: 'succeeded', required_for_verdict: true, reason: null },
      { key: 'test.python', status: 'unsupported', required_for_verdict: true, reason: 'test_tool_unavailable' },
    );
    doc.executions.push({ task_key: 'test.go', name: 'test.run', status: 'exited', exit_code: 0, cleanup: 'confirmed' });
    render(<ReportDocument report={parseAnalysisReport(doc, doc.run_id)} />);
    const results = openDisclosure(screen.getByText(t.tests.summary.partial, { selector: 'summary' }));
    const go = within(results).getByText(t.tests.suites.go).closest('tr')!;
    expect(within(go).getByText(t.tests.statuses.passed)).toBeTruthy();
    expect(within(go).getByText(t.tests.commandExit(0))).toBeTruthy();
    const python = within(results).getByText(t.tests.suites.python).closest('tr')!;
    expect(within(python).getByText(t.sections.taskStatus.unsupported)).toBeTruthy();
    expect(within(python).getByText(t.reasons.test_tool_unavailable)).toBeTruthy();
  });

  it('shows contextual environment and document sources without raw evidence identifiers', () => {
    const doc = example('report.json');
    const commit = 'a'.repeat(40);
    doc.project = { name: 'Billing gateway', source: 'https://github.com/example/billing.git' };
    doc.inputs.source_kind = 'git';
    doc.inputs.commit_sha = commit;
    render(<ReportDocument report={parseAnalysisReport(doc, doc.run_id)} />);
    for (const key of ['environment', 'documents'] as const) {
      const name = t.sections.titles[key];
      fireEvent.click(screen.getByRole('tab', { name }));
      const panel = screen.getByRole('tabpanel', { name });
      for (const citation of doc[key].evidence) {
        expect(panel.textContent).not.toContain(citation.id);
        expect(panel.textContent).not.toContain(citation.blob_sha256.slice(0, 12));
      }
    }
    fireEvent.click(screen.getByRole('tab', { name: t.sections.titles.environment }));
    const environment = screen.getByRole('tabpanel', { name: t.sections.titles.environment });
    const evidence = doc.environment.evidence[0];
    const place = `${evidence.path}:${evidence.start_line}`;
    const control = within(environment).getByLabelText(t.sourceActionAt(t.viewManifest, place));
    const excerpt = openDisclosure(control);
    const source = within(excerpt).getByRole('link', { name: t.sourceActionAt(t.openSource, place) });
    expect(source.getAttribute('href')).toBe(`https://github.com/example/billing/blob/${commit}/${evidence.path}#L${evidence.start_line}-L${evidence.end_line}`);
  });

  it('keeps the unselected review reason in code-review details', () => {
    const doc = example('report.json');
    doc.project = { name: 'Billing gateway' };
    const text = '이 단계에서 검토할 대상이 선택되지 않음 (미검토)';
    render(<ReportDocument report={parseAnalysisReport(doc, doc.run_id)} />);
    const overview = screen.getByRole('tabpanel', { name: t.sections.overview });
    expect(within(overview.querySelector<HTMLElement>('.report-executive')!).queryByText(text, { exact: false })).toBeNull();
    const name = t.sections.titles.code_review;
    fireEvent.click(screen.getByRole('tab', { name }));
    // The role row, and the slot follow-ups that the same reason left unrun.
    expect(within(screen.getByRole('tabpanel', { name })).getAllByText(text, { exact: false }).length).toBeGreaterThan(0);
  });

  it('keeps Python and Rust API citations at their source lines and retains the authored guide', () => {
    const doc = example('report.json');
    const evidence = doc.documents.evidence.find((item: Record<string, unknown>) => item.kind === 'document');
    evidence.path = 'src/example/api.py';
    evidence.directive_path = 'docs/api.md';
    const parsed = parseAnalysisReport(doc, doc.run_id);
    expect(parsed.sections?.documents.citations.find(item => item.id === evidence.id)).toMatchObject({
      kind: 'document', path: 'src/example/api.py', directivePath: 'docs/api.md', line: evidence.start_line,
    });
    evidence.directive_path = 'docs/api.rst';
    expect(parseAnalysisReport(doc, doc.run_id).sections?.documents.citations.find(item => item.id === evidence.id))
      .toMatchObject({ path: 'src/example/api.py', directivePath: 'docs/api.rst' });
    evidence.path = 'src/example/api.rs';
    expect(() => parseAnalysisReport(doc, doc.run_id)).toThrow();
    evidence.directive_path = 'README.md';
    expect(parseAnalysisReport(doc, doc.run_id).sections?.documents.citations.find(item => item.id === evidence.id))
      .toMatchObject({ path: 'src/example/api.rs', directivePath: 'README.md' });
  });

  it('shows run identity and navigates the published report tabs by keyboard', () => {
    const doc = example('report.json');
    doc.project = {name:'Billing',source:'/srv/billing',started_at:'2026-01-01T10:00:00Z',finished_at:'2026-01-01T10:02:00Z'};
    const report = parseAnalysisReport(doc, doc.run_id);
    render(<ReportDocument report={report} />);
    const hero = screen.getByRole('heading', { name: 'Billing' }).closest('header')!;
    expect(within(hero).getByText('/srv/billing')).toBeTruthy();
    expect(report.status).toBe('partial');
    expect(within(hero).getByText('일부만 완료')).toBeTruthy();
    const time = (label: string) => within(hero).getByText(label, { exact: true }).parentElement?.querySelector('time');
    expect(time(t.start)?.dateTime).toBe(doc.project.started_at);
    expect(time(t.finish)?.dateTime).toBe(doc.project.finished_at);
    expect(within(hero).getByText('2분 0초')).toBeTruthy();
    expect(within(hero).queryByText(t.commit, { exact: true })).toBeNull();
    expect(within(hero).queryByText('분석 종료', {exact: true})).toBeNull();
    const input = screen.getByText(t.reading.provenance).closest('details')!;
    expect(input.open).toBe(false);
    expect(within(input).getByText('/srv/billing')).toBeTruthy();
    expect(within(input).getByText('시작 시각')).toBeTruthy();
    expect(within(input).getByText('종료 시각')).toBeTruthy();
    const tab = screen.getByRole('tab',{name:t.sections.overview});
    expect(tab.getAttribute('aria-selected')).toBe('true');
    const order = ['environment', 'documents', 'static_analysis', 'metrics', 'secrets', 'code_review', 'gaps'];
    let previous = tab;
    for (const key of order) {
      fireEvent.keyDown(previous, { key: 'ArrowRight' });
      const current = screen.getByRole('tab', { name: t.sections.titles[key] });
      expect(current.getAttribute('aria-selected')).toBe('true');
      expect(current.getAttribute('aria-controls')).toBe('report-section-' + key);
      expect(document.activeElement).toBe(current);
      expect(screen.getByRole('tabpanel', { name: t.sections.titles[key] })).toBeTruthy();
      previous = current;
    }
    fireEvent.keyDown(previous, { key: 'Home' });
    expect(document.activeElement).toBe(tab);
  });

  it('summarizes one supported finding with its impact and next action before detailed findings', () => {
    const doc = example('report.json');
    doc.project = { name: 'Billing', source: '/srv/billing' };
    const report = parseAnalysisReport(doc, doc.run_id);
    report.sections!.documents.comparisons = [];
    const finding = report.findings.find(f => f.validation === 'supported')!;
    const { rerender } = render(<ReportDocument report={report} />);

    const overview = screen.getByRole('tabpanel', { name: t.sections.overview });
    const judgment = within(overview).getByRole('region', { name: finding.title });
    expect(within(judgment).getByText('문제 의심')).toBeTruthy();
    expect(within(judgment).getByText(finding.impact)).toBeTruthy();
    expect(judgment.textContent).toContain(finding.recommendation);
    expect(overview.querySelectorAll('.report-executive')).toHaveLength(1);
    expect(overview.querySelector('.report-overview-results table')).toBeTruthy();
    expect(overview.querySelector('.model-reading-list')).toBeNull();
    expect(within(overview).queryByText(t.counts.total)).toBeNull();
    finding.validation = 'reproduced';
    rerender(<ReportDocument report={report} />);
    expect(within(judgment).getByText('재현됨')).toBeTruthy();
  });

  it('offers one collapsed glossary using only the rendered decision and its citation', () => {
    const doc = example('report.json');
    doc.project = { name: 'Billing' };
    const report = parseAnalysisReport(doc, doc.run_id);
    report.sections!.documents.comparisons = [];
    const finding = report.findings.find(f => f.validation === 'supported')!;
    finding.title = '대기 중인 promise가 완료되지 않음';
    finding.impact = '잘못된 JSON 요청에 파싱 오류를 포함한 500 응답을 반환합니다.';
    finding.recommendation = 'JSON 파싱 실패를 400으로 처리합니다.';
    const { rerender } = render(<ReportDocument report={report} />);
    const overview = screen.getByRole('tabpanel', { name: t.sections.overview });
    const toggle = within(overview).getByText(t.reading.glossary);
    const glossary = toggle.closest('details')!;
    expect(glossary.open).toBe(false);
    expect(Array.from(glossary.querySelectorAll('dt'), term => term.textContent)).toEqual([
      'Promise', 'JSON 파싱', 'HTTP 400', 'HTTP 500', '파일과 줄 번호',
    ]);
    finding.title = '작업 400개를 대기열에 보관한다.';
    finding.impact = '작업을 500회 실행해 PromiseQueue의 대기 시간을 비교합니다.';
    finding.recommendation = 'JSON 파일의 크기를 5000바이트로 제한하고 요청 수를 400으로 처리합니다.';
    rerender(<ReportDocument report={report} />);
    expect(Array.from(glossary.querySelectorAll('dt'), term => term.textContent)).toEqual(['파일과 줄 번호']);
  });

  it('states an actual known reason when the overview lacks evidence', () => {
    const doc = example('report.json');
    doc.project = { name: 'Billing' };
    const report = parseAnalysisReport(doc, doc.run_id);
    const sections = report.sections!;
    sections.documents.comparisons = [];
    sections.codeReview.findings = [];
    sections.codeReview.strengths = [];
    report.observations = [];
    const { rerender } = render(<ReportDocument report={{ ...report, aiReview: 'not_performed', aiReviewReasons: ['model_source_not_approved'] }} />);
    const overview = screen.getByRole('tabpanel', { name: t.sections.overview });
    expect(within(overview).getByRole('heading', { name: t.reading.noFindings })).toBeTruthy();
    expect(within(overview).getByText(t.reasons.model_source_not_approved)).toBeTruthy();
    expect(within(overview).queryByText(t.reading.glossary)).toBeNull();
    rerender(<ReportDocument report={{ ...report, aiReviewReasons: ['unrecognized:HTTP 400'] }} />);
    expect(within(overview).queryByText(/HTTP 400/)).toBeNull();
    expect(within(overview).queryByText(t.reading.glossary)).toBeNull();
  });

  it('shows a brief document comparison and preserves distinct accessible source actions', () => {
    const doc = example('report.json');
    doc.project = { name: 'Billing' };
    const report = parseAnalysisReport(doc, doc.run_id);
    const sections = report.sections!;
    const comparison = sections.documents.comparisons.find(c => c.status === 'match')!;
    comparison.scope = '.';
    comparison.codeRefs.push(comparison.codeRefs[0]);
    sections.codeReview.findings = [];
    render(<ReportDocument report={report} />);

    const overview = screen.getByRole('tabpanel', { name: t.sections.overview });
    const judgment = within(overview).getByRole('region', { name: comparison.statement });
    expect(within(judgment).getByText(t.reading.comparisonStatus.match)).toBeTruthy();
    expect(within(judgment).getByText(comparison.reason)).toBeTruthy();
    expect(within(judgment).getAllByText(t.viewDocument, { selector: 'summary' })).toHaveLength(1);
    expect(within(judgment).getAllByText(t.viewCode, { selector: 'summary' })).toHaveLength(1);
    const excerpt = within(judgment).getByText(t.viewDocument);
    const citation = sections.documents.citations.find(c => comparison.documentRefs.includes(c.id))!;
    expect(excerpt.closest('details')!.open).toBe(false);
    expect(openDisclosure(excerpt).querySelector('pre')?.textContent).toContain(citation.excerpt!.text.split('\n')[0]);
    expect(within(judgment).queryByRole('link')).toBeNull();
    expect(within(overview).queryByText(t.scopeTitle)).toBeNull();
    expect(within(overview).queryByText(sections.codeReview.strengths[0].title)).toBeNull();

    fireEvent.click(screen.getByRole('tab', { name: t.sections.titles.documents }));
    const panel = screen.getByRole('tabpanel', { name: t.sections.titles.documents });
    expect(within(panel).getByText(comparison.statement)).toBeTruthy();
    expect(within(panel).queryByText('구현 근거', { exact: true })).toBeNull();
    expect(Array.from(panel.querySelectorAll('.report-card-meta code')).every(scope => scope.textContent !== '.')).toBe(true);
  });

  it('shows one published follow-up result and one independent high priority action', () => {
    const doc = example('report.json');
    olderBuilder(doc, '16');
    doc.project = { name: 'Billing', source: '/srv/billing' };
    const key = 'review.contract';
    const forOtherTask = (row: { key: string }) => row.key !== key;
    const role = { key, result: 'accepted', task_status: 'succeeded' };
    doc.tasks = [...doc.tasks.filter(forOtherTask), { key, status: 'succeeded', required_for_verdict: false, reason: null }];
    doc.coverage.ai_review.optional_tasks = [...doc.coverage.ai_review.optional_tasks.filter(forOtherTask), role];
    doc.code_review.roles = [...doc.code_review.roles.filter(forOtherTask), role];
    doc.coverage.review_calls.push({ ...doc.coverage.review_calls[0], task_key: key, role: 'contract' });
    const row = doc.documents.comparisons.find((r: { status: string }) => r.status === 'match')!;
    const action = doc.findings.find((f: { validation: string }) => f.validation === 'supported')!;
    row.followup = true;
    action.severity = 'high';
    const view = () => <ReportDocument report={parseAnalysisReport(doc, doc.run_id)} />;
    const { rerender } = render(view());
    const judgment = within(screen.getByRole('region', { name: row.statement }));
    expect(judgment.getByText(t.reading.followedContract)).toBeTruthy();
    expect(judgment.getByText(row.reason)).toBeTruthy();
    expect(judgment.getByText(t.reading.priorityAction).parentElement?.textContent).toContain(action.title);
    expect(judgment.queryByRole('heading', { name: action.title })).toBeNull();

    const rejected = structuredClone(doc);
    rejected.coverage.ai_review.optional_tasks = [];
    expect(() => parseAnalysisReport(rejected, rejected.run_id)).toThrow();
    const invalidOutcome = structuredClone(doc);
    invalidOutcome.documents.comparisons[0].status = 'unknown';
    expect(() => parseAnalysisReport(invalidOutcome, invalidOutcome.run_id)).toThrow();

    action.severity = 'low';
    rerender(view());
    const currentDecision = screen.getByRole('tabpanel', { name: t.sections.overview }).querySelector<HTMLElement>('.report-executive')!;
    expect(within(currentDecision).queryByText(t.reading.priorityAction)).toBeNull();
    action.severity = 'high';

    const modelText = row.reason;
    doc.export.include_code = false;
    omitMetricExcerpts(doc);
    const omitted = '원문 생략(코드 미포함 내보내기).';
    for (const finding of doc.findings) for (const e of finding.evidence) delete e.excerpt;
    for (const section of [doc.environment, doc.documents, doc.code_review]) for (const e of section.evidence) delete e.excerpt;
    for (const r of doc.documents.comparisons) r.reason = r.statement = omitted;
    for (const contract of doc.documents.contracts) contract.statement = omitted;
    rerender(view());
    const projected = within(screen.getByRole('region', { name: t.reading.omitted }));
    expect(projected.getByText(t.reading.comparisonStatus.match)).toBeTruthy();
    expect(projected.getByText(t.reading.followedContract)).toBeTruthy();
    expect(projected.getByText(t.reading.priorityAction)).toBeTruthy();
    expect(projected.queryByText(modelText)).toBeNull();
    expect(projected.queryByText(action.title)).toBeNull();
    expect(projected.queryByRole('link')).toBeNull();
    expect(projected.getAllByText(/gateway\.go:/).length).toBeGreaterThan(0);
  });

  it('keeps a scoped new source observation with an unresolved comparison', () => {
    const doc = example('report.json');
    olderBuilder(doc, '16');
    doc.project = { name: 'Callbacks' };
    const key = 'review.contract';
    const keep = (entry: {key: string}) => entry.key !== key;
    const role = { key, result: 'accepted', task_status: 'succeeded' };
    doc.tasks = [...doc.tasks.filter(keep), { key, status: 'succeeded', required_for_verdict: false }];
    doc.coverage.ai_review.optional_tasks = [...doc.coverage.ai_review.optional_tasks.filter(keep), role];
    doc.code_review.roles = [...doc.code_review.roles.filter(keep), role];
    doc.coverage.review_calls.push({ ...doc.coverage.review_calls[0], task_key: key, role: 'contract' });
    for (const comparison of doc.documents.comparisons) comparison.status = 'unknown';
    const row = doc.documents.comparisons[0];
    const priorReason = row.reason;
    const newReason = '유효한 항목에서 콜백 호출은 보이지만 공개 진입점과의 연결은 확인되지 않았습니다.';
    const priorEvidence = doc.documents.evidence.find((e: {id: string}) => row.code_evidence_ids.includes(e.id))!;
    const priorLocation = `${priorEvidence.path}:${priorEvidence.start_line}–${priorEvidence.end_line}`;
    const newEvidence = { id: 'extra-evidence', path: priorEvidence.path, start_line: 21, end_line: 22, kind: 'code',
      excerpt: { start_line: 21, end_line: 22, text: 'if valid {\n  callback(value)' } };
    const newLocation = `${newEvidence.path}:21–22`;
    doc.documents.evidence.push(newEvidence);
    const refs = [newEvidence.id, priorEvidence.id];
    row.additional_observation = { reason: newReason, code_evidence_ids: refs };
    const parse = () => {
      const report = parseAnalysisReport(doc, doc.run_id);
      report.sections!.codeReview.findings = [];
      report.sections!.codeReview.strengths = [];
      return report;
    };
    const { rerender } = render(<ReportDocument report={parse()} />);
    const opening = within(screen.getByRole('region', { name: t.reading.documentComparison }));
    expect(opening.getByText(t.reading.comparisonStatus.unknown)).toBeTruthy();
    const codeRow = opening.getByText(t.reading.comparisonCode, {exact:true}).closest('div')!;
    expect(within(codeRow).getByText(newReason)).toBeTruthy();
    expect(Array.from(codeRow.querySelectorAll('summary'), el => el.getAttribute('aria-label'))).toEqual([
      t.sourceActionAt(t.viewCode, newLocation), t.sourceActionAt(t.viewCode, priorLocation),
    ]);
    expect(opening.queryByText(priorReason)).toBeNull();
    expect(opening.queryByText(t.reading.followedContract)).toBeNull();
    expect(opening.getByText(t.reading.comparisonCount.unknown).nextElementSibling?.textContent).toBe(t.reading.comparisonItems(doc.documents.comparisons.length));
    fireEvent.click(opening.getByRole('button', { name: t.reading.openDocumentAnalysis }));
    const detail = within(screen.getByRole('tabpanel', { name: t.sections.titles.documents }));
    expect(detail.getByText(priorReason)).toBeTruthy();
    expect(detail.getByText(newReason, {exact: false})).toBeTruthy();
    const newCode = detail.getByLabelText(t.sourceActionAt(t.viewCode, newLocation));
    const activeComparison = document.activeElement?.closest('tr');
    expect(activeComparison).toBeTruthy();
    expect(within(activeComparison!).getAllByLabelText(t.sourceActionAt(t.viewCode, priorLocation))).toHaveLength(1);
    expect(openDisclosure(newCode).querySelector('pre')?.textContent).toContain('callback(value)');

    row.additional_observation.code_evidence_ids = row.code_evidence_ids;
    expect(parse).toThrow();
    row.additional_observation.code_evidence_ids = refs;
    newEvidence.kind = 'test';
    expect(parse).toThrow();
    newEvidence.kind = 'code';
    doc.export.include_code = false;
    omitMetricExcerpts(doc);
    const omitted = '원문 생략(코드 미포함 내보내기).';
    for (const finding of doc.findings) for (const e of finding.evidence) delete e.excerpt;
    for (const section of [doc.environment, doc.documents, doc.code_review]) for (const e of section.evidence) delete e.excerpt;
    for (const c of doc.documents.comparisons) c.reason = c.statement = omitted;
    for (const contract of doc.documents.contracts) contract.statement = omitted;
    expect(parse).toThrow();
    row.additional_observation.reason = omitted;
    rerender(<ReportDocument report={parse()} />);
    fireEvent.click(screen.getByRole('tab', { name: t.sections.overview }));
    const projected = within(screen.getByRole('region', { name: t.reading.omitted }));
    expect(projected.queryByText(t.reading.comparisonCode)).toBeNull();
    expect(projected.getByText(newLocation)).toBeTruthy();
    expect(projected.getByText(t.reading.comparisonStatus.unknown)).toBeTruthy();
    expect(projected.queryByText(newReason, {exact: false})).toBeNull();
    delete row.additional_observation;
    expect(parse().sections?.documents.comparisons[0].additional).toBeUndefined();
  });

  it('shows one representative document claim as unverified when it is the only anchored result', () => {
    const doc = example('report.json');
    doc.project = { name: 'Documentation' };
    const report = parseAnalysisReport(doc, doc.run_id);
    const sections = report.sections!;
    const comparison = sections.documents.comparisons.find(row => row.documentRefs.length > 0)!;
    sections.documents.comparisons = [{ ...comparison, status: 'unknown', codeRefs: [] },
      { ...comparison, status: 'unknown', codeRefs: [], statement: '별도의 동작' }];
    sections.codeReview.findings = [];
    sections.codeReview.strengths = [];
    report.observations = [];
    render(<ReportDocument report={report} />);

    const overview = screen.getByRole('tabpanel', { name: t.sections.overview });
    const judgment = within(overview).getByRole('region', { name: t.reading.documentComparison });
    expect(within(judgment).getByText(t.reading.codeEvidenceMissing)).toBeTruthy();
    expect(within(judgment).getByText(comparison.statement)).toBeTruthy();
    expect(within(judgment).getByText(t.reading.comparisonDocument)).toBeTruthy();
    expect(within(judgment).getByText(t.reading.comparisonCode, {exact:true})).toBeTruthy();
    expect(within(judgment).queryByText(t.modelReading)).toBeNull();
    expect(within(judgment).getByText(t.viewDocument)).toBeTruthy();
    expect(within(judgment).queryByText(t.viewCode)).toBeNull();
    expect(within(overview).queryByText('별도의 동작')).toBeNull();
  });

  it('breaks an unknown tie with one question sharing the subject, scope and exact document citation', () => {
    const doc = example('report.json');
    doc.project = { name: 'Queue' };
    const report = parseAnalysisReport(doc, doc.run_id);
    const { documents, codeReview } = report.sections!;
    codeReview.findings = [];
    codeReview.strengths = [];
    const base = documents.comparisons.find(row => row.documentRefs.length > 0)!;
    const shared = base.documentRefs[0];
    const row = (statement: string) => ({ ...base, statement, scope: '.', status: 'unknown', codeRefs: [], followup: undefined });
    const first = row('지원 범위와 실행 환경을 설명한다.');
    const queue = row('대기열 항목은 연결을 끊어도 보존된다.');
    const restore = row('복원 기록을 읽을 수 있다.');
    documents.comparisons = [first, queue, restore];
    const question = { question: '대기열 보존 조건을 확인한다.', appliesTo: '.', evidence: [shared] };
    documents.questions = [{ ...question, appliesTo: 'other' }, { ...question, evidence: ['wrong-citation'] }, question,
      { ...question, question: '복원 기록을 확인한다.' }];

    const { rerender } = render(<ReportDocument report={report} />);
    const judgment = () => within(screen.getByRole('region', { name: t.reading.documentComparison }));
    expect(judgment().getByText(queue.statement)).toBeTruthy();
    expect(judgment().queryByText(first.statement)).toBeNull();
    expect(judgment().getByText(t.reading.codeEvidenceMissing)).toBeTruthy();
    fireEvent.click(judgment().getByRole('button', { name: t.reading.openDocumentAnalysis }));
    const selected = screen.getByRole('heading', { name: queue.statement });
    expect(document.activeElement).toBe(selected);
    expect(within(selected.closest('tr')!).getByText(t.reading.comparisonStatus.unknown)).toBeTruthy();

    fireEvent.click(screen.getByRole('tab', { name: t.sections.overview }));
    documents.questions = [{ ...question, question: '대기열 또는 복원 동작을 확인한다.' }, { ...question, question: '지원 범위 확인' }];
    rerender(<ReportDocument report={report} />);
    expect(judgment().getByText(first.statement)).toBeTruthy();
    documents.questions = [];
    rerender(<ReportDocument report={report} />);
    expect(judgment().getByText(first.statement)).toBeTruthy();

    const omitted = '원문 생략(코드 미포함 내보내기).';
    documents.questions = [{ ...question, question: omitted }];
    documents.comparisons = [first, queue, restore].map(row => ({ ...row, statement: omitted, reason: omitted }));
    rerender(<ReportDocument report={{ ...report, includesCode: false }} />);
    const projected = within(screen.getByRole('region', { name: t.reading.omitted }));
    expect(projected.getByText(t.reading.comparisonStatus.unknown)).toBeTruthy();
    expect(projected.queryByText(queue.statement)).toBeNull();
    fireEvent.click(projected.getByRole('button', { name: t.reading.openDocumentAnalysis }));
    expect(document.activeElement).toBe(screen.getByRole('heading', { name: t.documentReading.withheldBehavior(1) }));
  });

  it('adds a matched option for the same named behavior and exact code range', () => {
    const doc = example('report.json');
    doc.project = { name: 'Queue', source: 'https://github.com/owner/queue.git' };
    doc.inputs.source_kind = 'git';
    doc.inputs.commit_sha = 'a'.repeat(40);
    const report = parseAnalysisReport(doc, doc.run_id);
    const { documents, codeReview } = report.sections!;
    codeReview.findings = [];
    const match = documents.comparisons.find(row => row.status === 'match')!;
    const lead = { ...match, statement: 'limit.clearQueue()는 대기 중인 작업을 버린다.' };
    const peer = { ...match, statement: 'rejectOnClear가 활성화된 경우 clearQueue()는 대기 중인 promise를 AbortError로 거부한다.' };
    const wrongOperation = { ...peer, statement: 'rejectOnClear가 활성화된 경우 dispose()는 모든 작업을 버린다.' };
    const code = documents.citations.find(c => match.codeRefs.includes(c.id))!;
    documents.citations.push({ ...code, id: 'another-range', end: code.end + 1 });
    const wrongRange = { ...peer, codeRefs: ['another-range'], statement: 'rejectOnClear가 활성화된 경우 clearQueue()는 다른 동작을 한다.' };
    documents.comparisons = [lead, wrongOperation, wrongRange, peer];
    render(<ReportDocument report={report} />);

    const judgment = screen.getByRole('region', { name: lead.statement });
    expect(within(judgment).getByText(t.reading.option)).toBeTruthy();
    expect(within(judgment).getByText(peer.statement)).toBeTruthy();
    expect(within(judgment).queryByText(wrongOperation.statement)).toBeNull();
    expect(within(judgment).queryByText(wrongRange.statement)).toBeNull();
    expect(within(judgment).getAllByText(t.viewCode, { selector: 'summary' })).toHaveLength(1);
  });

  it('keeps one code-cited unknown explicitly unconfirmed', () => {
    const doc = example('report.json');
    doc.project = { name: 'Billing' };
    const report = parseAnalysisReport(doc, doc.run_id);
    const { documents, codeReview } = report.sections!;
    const known = documents.comparisons.find(c => c.status === 'match')!;
    const unanchored = documents.comparisons.find(c => c.status === 'unknown')!;
    const uncertain = { ...known, status: 'unknown', reason: '최대 반복 횟수는 보이지만 전체 호출 경로는 확인되지 않았습니다.' };
    documents.comparisons = [unanchored, uncertain, { ...uncertain, statement: '다른 계약' }];
    codeReview.findings = [];
    codeReview.strengths = [];
    const { rerender } = render(<ReportDocument report={report} />);
    const overview = () => screen.getByRole('tabpanel', { name: t.sections.overview }).querySelector<HTMLElement>('.report-executive')!;
    expect(within(overview()).getByText(t.reading.codeEvidenceMissing)).toBeTruthy();
    expect(within(overview()).getByRole('heading', { name: t.reading.documentComparison })).toBeTruthy();
    expect(within(overview()).getByText(t.reading.comparisonCode, {exact:true})).toBeTruthy();
    expect(within(overview()).getByText(uncertain.reason)).toBeTruthy();
    expect(within(overview()).queryByText(unanchored.statement)).toBeNull();
    expect(within(overview()).queryByText('다른 계약')).toBeNull();

    documents.comparisons = [uncertain, known];
    rerender(<ReportDocument report={report} />);
    expect(within(overview()).queryByText(t.reading.codeEvidenceMissing)).toBeNull();
    expect(within(overview()).getByText(t.reading.comparisonStatus.match)).toBeTruthy();
  });

  it('preserves unmatched backticks and escapes source text in the comparison rows', () => {
    const doc = example('report.json');
    doc.project = { name: 'Documentation' };
    const report = parseAnalysisReport(doc, doc.run_id);
    const { documents, codeReview } = report.sections!;
    codeReview.findings = [];
    codeReview.strengths = [];
    const base = documents.comparisons.find(row => row.documentRefs.length > 0)!;
    documents.comparisons = [{ ...base, status: 'unknown', codeRefs: [],
      statement: '설명서는 `Read(path)` 호출을 설명한다. <img src=x>',
      reason: '코드에서 `<script>probe()</script>`와 ``예시``를 확인했다. 짝 없는 `' }];
    render(<ReportDocument report={report} />);
    const judgment = screen.getByRole('region', { name: t.reading.documentComparison });
    const rows = judgment.querySelectorAll('.report-comparison-rows > div');
    expect(Array.from(rows, row => row.querySelector('dt')?.textContent)).toEqual([t.reading.comparisonDocument, t.reading.comparisonCode]);
    expect(rows[0].querySelector('p > code')?.textContent).toBe('Read(path)');
    expect(rows[0].querySelector('p')?.textContent).toContain('<img src=x>');
    expect(rows[1].querySelector('p > code')?.textContent).toBe('<script>probe()</script>');
    expect(rows[1].querySelector('p')?.textContent).toContain('``예시``를 확인했다. 짝 없는 `');
    expect(judgment.querySelectorAll('img, script')).toHaveLength(0);
  });

  it('leads with a product behavior and keeps all unknown comparisons in a compact assessment', () => {
    const doc = example('report.json');
    doc.project = { name: 'Notifications' };
    const report = parseAnalysisReport(doc, doc.run_id);
    const { documents, codeReview } = report.sections!;
    const base = documents.comparisons.find(row => row.documentRefs.length > 0)!;
    const productRow = { ...base, status: 'unknown', statement: '이전에 받은 알림을 다시 열 수 있다.', codeRefs: [] };
    const productProof = { ...codeReview.strengths[0], scope: 'gateway' };
    documents.comparisons = [
      productRow,
      { ...productRow, statement: '지원 도구는 요청 전 환경을 확인한다.' },
      { ...productRow, statement: '시험 보고서를 만든다.', scope: 'fixtures' },
    ];
    codeReview.findings = [];
    codeReview.citations = [
      { id: 'qa', kind: 'code', path: 'scripts/qa-reports.sh', line: 1, end: 2, excerpt: null },
      ...codeReview.citations,
    ];
    codeReview.strengths = [
      { title: '시험 준비', benefit: '시험용 보고서를 생성한다.', scope: '.', refs: ['qa'] },
      productProof,
    ];
    const { rerender } = render(<ReportDocument report={report} />);
    const opening = within(screen.getByRole('region', { name: productProof.title }));
    expect(opening.getByText(t.reading.recordedStrength)).toBeTruthy();
    expect(opening.getByText(productProof.benefit)).toBeTruthy();
    expect(opening.getByText(t.reading.documentAssessmentTotal(3))).toBeTruthy();
    expect(opening.getByText(t.reading.comparisonCount.unknown).nextElementSibling?.textContent).toBe('3개');
    expect(opening.getByText(productProof.scope)).toBeTruthy();
    expect(opening.getByText(productRow.statement, { exact: false })).toBeTruthy();
    expect(opening.queryByText('시험용 보고서를 생성한다.')).toBeNull();
    expect(opening.queryByText(documents.comparisons[1].statement)).toBeNull();

    fireEvent.click(opening.getByRole('button', { name: t.reading.openDocumentAnalysis }));
    expect(document.activeElement?.closest('tr')?.textContent).toContain(productRow.statement);
    fireEvent.click(screen.getByRole('tab', { name: t.sections.overview }));

    rerender(<ReportDocument report={{ ...report, includesCode: false }} />);
    const codeFree = within(screen.getByRole('region', { name: t.reading.omitted }));
    expect(codeFree.getByText(t.reading.comparisonCount.unknown).nextElementSibling?.textContent).toBe('3개');
    expect(codeFree.queryByText(productProof.title)).toBeNull();
    expect(codeFree.queryByText(productProof.benefit)).toBeNull();
    expect(codeFree.queryByText(productRow.statement, { exact: false })).toBeNull();
  });

  it('shows the recorded limitation before conditional advice while retaining the stored finding', () => {
    const doc = example('report.json');
    doc.project = { name: 'Events' };
    const report = parseAnalysisReport(doc, doc.run_id);
    report.sections!.documents.comparisons = [];
    const finding = report.findings.find(f => f.validation === 'supported')!;
    finding.conditions[0].statement = '운영체제에서 파일 알림이 동시에 전달되면 큐가 재시작된다.';
    finding.verification = ['운영체제의 파일 알림 전달 순서를 확인한다.'];
    finding.recommendation = '파일 알림 큐를 교체한다.';
    const premise = '운영체제의 파일 알림이 동시에 전달되는지는 확인되지 않았다.';
    finding.limitations = ['verification_call_failed', premise, '추가 입력의 종류는 확인하지 않았다.'];
    const { rerender } = render(<ReportDocument report={report} />);
    const opening = within(screen.getByRole('region', { name: finding.title }));
    expect(opening.getByText(t.reading.supported)).toBeTruthy();
    expect(opening.getByText(premise, { exact: false })).toBeTruthy();
    const limitation = opening.getByText(t.reading.findingLimitation);
    const advice = opening.getByText(t.reading.conditionalAction);
    expect(limitation.compareDocumentPosition(advice) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(opening.queryByText(t.reading.nextAction)).toBeNull();
    expect(opening.getByText(finding.recommendation, { exact: false })).toBeTruthy();
    expect(opening.queryByText('추가 입력의 종류는 확인하지 않았다.')).toBeNull();
    expect(finding.validation).toBe('supported');

    finding.limitations = ['verification_call_failed'];
    rerender(<ReportDocument report={report} />);
    expect(opening.queryByText(t.reading.findingLimitation)).toBeNull();
    expect(opening.getByText(t.reading.nextAction)).toBeTruthy();
  });

  it('retains a related strength and its wider source without repeating a heading as its benefit', () => {
    const doc = example('report.json');
    doc.project = { name: 'Requests' };
    const report = parseAnalysisReport(doc, doc.run_id);
    const { documents, codeReview } = report.sections!;
    documents.comparisons = [];
    codeReview.findings = [];
    const proof = codeReview.strengths[0];
    const first = codeReview.citations.find(c => proof.refs.includes(c.id) && c.kind === 'code')!;
    const wider = { ...first, id: 'wider', end: first.end + 2, excerpt: null };
    const title = '재시도 중단';
    const related = { ...proof, title: '재시도 제한', benefit: '오류가 이어지면 요청 횟수를 제한한다.', refs: [wider.id] };
    codeReview.citations.push(wider);
    codeReview.strengths = [{ ...proof, title, benefit: '재시도  중단.' }, related];

    render(<ReportDocument report={report} />);
    const opening = within(screen.getByRole('region', { name: t.reading.relatedStrengths(title, related.title) }));
    expect(opening.getByText(related.benefit)).toBeTruthy();
    expect(opening.queryByText('재시도 중단.')).toBeNull();
    expect(opening.getByText(`${wider.path}:${wider.line}–${wider.end}`)).toBeTruthy();
  });

  it('shows one literal document example with its source and omits it from code-free or older reports', () => {
    const doc = example('report.json');
    doc.project = { name: 'Examples' };
    const report = parseAnalysisReport(doc, doc.run_id);
    const { documents, codeReview } = report.sections!;
    codeReview.findings = [];
    codeReview.strengths = [];
    const first = documents.comparisons[0];
    const citation = documents.citations.find(c => first.documentRefs.includes(c.id))!;
    citation.excerpt = { start: 1, end: 4, text: '```js\npreview("raw");\n//=> "<img src=x>"\n```' };
    documents.comparisons = [{ ...first, status: 'unknown', statement: 'preview("raw") returns "<img src=x>".' }];
    const { rerender } = render(<ReportDocument report={report} />);
    const overview = screen.getByRole('tabpanel', { name: t.sections.overview });
    const row = within(overview).getByText(t.reading.documentExample).closest('p')!;
    expect([...row.querySelectorAll('code')].map(code => code.textContent)).toEqual(['preview("raw")', '"<img src=x>"']);
    expect(row.querySelector('img')).toBeNull();
    expect(row.nextElementSibling?.querySelector('summary')?.getAttribute('aria-label')).toContain('README.md');
    expect(within(overview).getByText(t.reading.codeEvidenceMissing)).toBeTruthy();

    rerender(<ReportDocument report={{ ...report, includesCode: false }} />);
    expect(within(overview).queryByText(t.reading.documentExample)).toBeNull();
    citation.excerpt = null;
    rerender(<ReportDocument report={report} />);
    expect(within(overview).queryByText(t.reading.documentExample)).toBeNull();
  });

  it('opens saved overview evidence first and keeps the fixed-commit link', () => {
    const doc = example('report.json');
    const sha = 'a'.repeat(40);
    doc.project = { name: 'Billing', source: 'https://git.example.test:8443/Owner/Billing.git/' };
    doc.inputs.source_kind = 'git';
    doc.inputs.commit_sha = sha;
    const comparison = doc.documents.comparisons.find((c: { status: string }) => c.status === 'match');
    const citation = doc.documents.evidence.find((e: { id: string }) => comparison.code_evidence_ids.includes(e.id));
    citation.excerpt = { ...citation.excerpt, end_line: citation.excerpt.start_line, text: citation.excerpt.text.split('\n')[0] };
    const view = () => {
      const report = parseAnalysisReport(doc, doc.run_id);
      report.sections!.codeReview.findings = [];
      return <ReportDocument report={report} />;
    };
    const { rerender } = render(view());
    const hero = screen.getByRole('heading', { name: 'Billing' }).closest('header')!;
    expect(within(hero).getByText(doc.project.source)).toBeTruthy();
    expect(within(hero).getByText(t.commit)).toBeTruthy();
    expect(within(hero).getByText(sha.slice(0, 12)).getAttribute('title')).toBe(sha);
    expect(within(hero).getByText(t.published).parentElement?.querySelector('time')?.dateTime).toBe(doc.created_at);
    expect(within(hero).queryByText(t.duration)).toBeNull();
    const overview = screen.getByRole('tabpanel', { name: t.sections.overview });
    const url = `https://git.example.test:8443/Owner/Billing/blob/${sha}/${citation.path}#L${citation.start_line}-L${citation.end_line}`;
    const visibleRange = `${citation.path}:${citation.start_line}–${citation.end_line}`;
    const excerptRange = `${citation.path}:${citation.excerpt.start_line}`;
    const openingSource = within(overview).getByLabelText(t.sourceActionAt(t.viewCode, visibleRange));
    expect(openingSource.tagName).toBe('SUMMARY');
    expect(openingSource.closest('details')!.open).toBe(false);
    const opened = within(openDisclosure(openingSource));
    expect(opened.getByLabelText(t.excerptAt(excerptRange)).textContent).toContain(citation.excerpt.text);
    const link = opened.getByRole('link', { name: t.sourceActionAt(t.openSource, visibleRange) });
    expect(link.getAttribute('href')).toBe(url);
    expect(link.getAttribute('rel')).toBe('noopener noreferrer');

    fireEvent.click(screen.getByRole('tab', { name: t.sections.titles.documents }));
    const panel = screen.getByRole('tabpanel', { name: t.sections.titles.documents });
    const comparisonCard = within(panel).getByRole('heading', { name: comparison.statement }).closest('tr')!;
    const control = within(comparisonCard).getByLabelText(t.sourceActionAt(t.viewCode, visibleRange));
    expect(control.closest('details')!.open).toBe(false);
    const details = openDisclosure(control);
    expect(within(details).getByRole('link', { name: t.sourceActionAt(t.openSource, visibleRange) }).getAttribute('href')).toBe(url);
    expect(within(details).getByLabelText(t.excerptAt(excerptRange))).toBeTruthy();

    fireEvent.click(screen.getByRole('tab', { name: t.sections.overview }));
    delete citation.excerpt;
    rerender(view());
    expect(within(overview).getByRole('link', { name: t.sourceActionAt(t.viewCode, visibleRange) }).getAttribute('href')).toBe(url);
  });

  it('opens all 24 saved model lines and rejects a long excerpt outside its citation', () => {
    const doc = example('report.json');
    doc.project = { name: 'Routes' };
    const comparison = doc.documents.comparisons.find((row: {code_evidence_ids: string[]}) => row.code_evidence_ids.length)!;
    const evidence = doc.documents.evidence.find((row: {id: string}) => row.id === comparison.code_evidence_ids[0])!;
    const lines = Array.from({ length: 24 }, (_, i) => `// route line ${i + 1}`);
    lines[12] = '  const parsed = await input.json();';
    lines[21] = '  return Response.json(result, { status: 500 });';
    evidence.path = 'route.ts';
    evidence.start_line = 1;
    evidence.end_line = 24;
    evidence.excerpt = { start_line: 1, end_line: 24, text: lines.join('\n') };
    const report = parseAnalysisReport(doc, doc.run_id);
    render(<ReportDocument report={report} />);
    fireEvent.click(screen.getByRole('tab', { name: t.sections.titles.documents }));
    const panel = screen.getByRole('tabpanel', { name: t.sections.titles.documents });
    const card = within(panel).getByRole('heading', { name: comparison.statement }).closest('tr')!;
    const control = within(card).getByLabelText(t.sourceActionAt(t.viewCode, 'route.ts:1–24'));
    const details = openDisclosure(control);
    const code = within(details).getByLabelText(t.excerptAt('route.ts:1–24'));
    expect(Array.from(code.querySelectorAll('.source-line'), (line) => line.lastChild?.textContent)).toEqual(lines);
    evidence.end_line = 23;
    expect(() => parseAnalysisReport(doc, doc.run_id)).toThrow();
  });

  it('does not put repository links in code-free or local reports, fork PRs or malformed ranges and URLs', () => {
    const doc = example('report.json');
    const sha = '1'.repeat(64);
    const source = 'https://github.com/owner/repo';
    doc.project = { name: 'Billing', source };
    doc.inputs.source_kind = 'git';
    doc.inputs.commit_sha = sha;
    const base = () => parseAnalysisReport(doc, doc.run_id).sourceBase;
    expect(base()).toBe(`${source}/blob/${sha}`);
    expect(sourceEvidenceURL(base(), '서비스/a #?.go', 4, 4)).toBe(`${source}/blob/${sha}/%EC%84%9C%EB%B9%84%EC%8A%A4/a%20%23%3F.go#L4-L4`);
    expect(sourceEvidenceURL(base(), 'src/a.go', 5, 4)).toBeUndefined();
    expect(sourceEvidenceURL(base(), 'src/../a.go', 4, 8)).toBeUndefined();

    doc.export.include_code = false;
    expect(base).toThrow();
    omitMetricExcerpts(doc);
    for (const finding of doc.findings) for (const evidence of finding.evidence) delete evidence.excerpt;
    for (const section of [doc.environment, doc.documents, doc.code_review]) {
      for (const evidence of section.evidence ?? []) delete evidence.excerpt;
    }
    expect(base()).toBeUndefined();
    doc.export.include_code = true;
    doc.inputs.source_kind = 'local';
    expect(base()).toBeUndefined();
    doc.inputs.source_kind = 'git';
    doc.pull_request = { head_repository: 'Owner/Repo' };
    expect(base()).toBe(`${source}/blob/${sha}`);
    doc.pull_request = { head_repository: 'fork/repo' };
    expect(base()).toBeUndefined();
    delete doc.pull_request;

    for (const invalid of [
      'http://github.com/owner/repo', 'https://user@github.com/owner/repo', 'https://127.1/owner/repo',
      'https://github.com/owner/repo?', 'https://github.com/owner/repo#', 'https://github.com/owner/../repo',
      'https://github.com/owner/%2Frepo', 'https://github.com/owner/repo\n',
    ]) {
      doc.project.source = invalid;
      expect(base(), invalid).toBeUndefined();
    }
    doc.project.source = source;
    doc.inputs.commit_sha = 'main';
    expect(base()).toBeUndefined();
  });

  it('prioritizes one supported follow-up over isolated strengths without calling it confirmed', () => {
    const doc = example('report-slices.json');
    doc.project = { name: 'Billing' };
    const report = parseAnalysisReport(doc, doc.run_id);
    report.sections!.documents.comparisons = [];
    const other = example('report.json');
    const main = parseAnalysisReport(other, other.run_id);
    report.sections!.codeReview.strengths = main.sections!.codeReview.strengths;
    report.sections!.codeReview.citations.push(...main.sections!.codeReview.citations);
    render(<ReportDocument report={report} />);
    // The candidates fold below the action items lists every pending finding; the decision is one card.
    const overview = within(screen.getByRole('tabpanel', { name: t.sections.overview }).querySelector<HTMLElement>('.report-executive')!);
    expect(overview.getAllByText(t.validation.inconclusive)).toHaveLength(1);
    expect(overview.getAllByText(t.reading.nextCheck)).toHaveLength(1);
    expect(overview.queryByText(t.reading.recordedStrength)).toBeNull();
    expect(overview.queryByText(t.reading.nextAction)).toBeNull();
  });

  it('joins a recorded strength to a verification step only when the subject and product source agree', () => {
    const doc = example('report-slices.json');
    const sha = 'b'.repeat(40);
    doc.project = { name: 'Billing', source: 'https://github.com/owner/billing.git' };
    doc.inputs.source_kind = 'git';
    doc.inputs.commit_sha = sha;
    const report = parseAnalysisReport(doc, doc.run_id);
    const { codeReview, documents } = report.sections!;
    const pending = report.findings.find(f => codeReview.findings.includes(f.id) && f.validation === 'inconclusive')!;
    pending.title = '백업 실패 시 일부 파일이 남을 수 있음';
    pending.verification = [
      '백업 호출자의 실패 처리와 부분 백업 보존 계약을 확인한다.',
      '백업 목록과 복원 경로가 부분 파일을 어떻게 취급하는지 확인한다.',
    ];
    codeReview.findings = [pending.id];
    const e = pending.evidence.find(e => e.kind === 'code' && e.path && e.lines)!;
    const path = e.path!;
    const start = e.lines!.end + 1;
    codeReview.citations = [
      { id: 'same-file', path, kind: 'code', line: start, end: start + 3, excerpt: null },
      { id: 'same-subject', path: 'other.go', kind: 'code', line: start, end: start + 3, excerpt: null },
      { id: 'both', path, kind: 'code', line: start + 4, end: start + 7, excerpt: null },
    ];
    codeReview.strengths = [
      { title: '테마 읽기 실패 처리', benefit: '기본 테마를 불러온다.', refs: ['same-file'], scope: '.' },
      { title: '백업 로그 확인', benefit: '백업 요청을 기록한다.', refs: ['same-subject'], scope: '.' },
      { title: '백업 무결성 확인', benefit: '압축 전 데이터의 무결성을 검사한다.', refs: ['both'], scope: '.' },
    ];
    documents.comparisons = [{ status: 'unknown', statement: '두 번째 동작', reason: '구현 행 미확인', scope: '.', documentRefs: [], codeRefs: [] }];
    render(<ReportDocument report={report} />);

    const overview = screen.getByRole('tabpanel', { name: t.sections.overview });
    const judgment = within(overview).getByRole('region', { name: codeReview.strengths[2].title });
    expect(within(judgment).getByText(t.reading.recordedStrength)).toBeTruthy();
    expect(within(judgment).getByText(codeReview.strengths[2].benefit)).toBeTruthy();
    expect(within(judgment).getByText(t.reading.unresolvedBehavior)).toBeTruthy();
    expect(judgment.textContent).toContain(pending.title);
    expect(judgment.textContent).toContain(pending.verification[1]);
    expect(judgment.textContent).not.toContain(pending.verification[0]);
    expect(within(judgment).getByText(t.reading.documentAssessmentTotal(1))).toBeTruthy();
    expect(within(judgment).queryByText(codeReview.strengths[0].benefit)).toBeNull();
    expect(within(judgment).queryByText(codeReview.strengths[1].benefit)).toBeNull();
    const confirmed = within(judgment).getByRole('link', { name: new RegExp(t.reading.confirmedCode) });
    const check = within(judgment).getByRole('link', { name: new RegExp(t.reading.followupCode) });
    expect(confirmed.getAttribute('href')).toContain(`/blob/${sha}/${path}#L${start + 4}-L${start + 7}`);
    expect(check.getAttribute('href')).toContain(`/blob/${sha}/${path}#L${e.lines!.start}-L${e.lines!.end}`);
    fireEvent.click(within(judgment).getByRole('button', { name: t.reading.openDocumentAnalysis }));
    const tab = screen.getByRole('tab', { name: t.sections.titles.documents });
    expect(tab.getAttribute('aria-selected')).toBe('true');
    expect(document.activeElement).toBe(tab);
  });

  it('presents located static diagnostics as observations when project behavior is unverified', () => {
    const doc = example('report.json');
    doc.project = { name: 'Billing' };
    const report = parseAnalysisReport(doc, doc.run_id);
    const sections = report.sections!;
    sections.documents.comparisons = [];
    sections.codeReview.strengths = [];
    sections.codeReview.findings = [];
    render(<ReportDocument report={{ ...report, aiReview: 'not_performed' }} />);
    const overview = screen.getByRole('tabpanel', { name: t.sections.overview });
    expect(within(overview).getByText(t.reading.staticStatus)).toBeTruthy();
    openDisclosure(within(overview).getByText(t.reading.operations));
    expect(within(overview).getByText(t.coverage).parentElement?.textContent).toContain(t.ai.not_performed);
    expect(within(overview).queryByText(t.reading.nextAction)).toBeNull();
  });

  it('shows the overview first, one collapsible section per analysis kind and the same numbers as the document', () => {
    const doc = example('report.json');
    doc.observations[0].evidence_state = 'source_manifest_mismatch';
    doc.summary.unresolved_observations = 1;
    const r = parseAnalysisReport(doc, doc.run_id);
    expect(r.sections).not.toBeNull();
    const { container } = render(<ReportDocument report={r} />);
    const article = screen.getByRole('article', { name: t.title });
    // The overview comes before the analysis sections in reading order.
    const overview = within(article).getByRole('heading', { name: t.sections.overview });
    const details = Array.from(article.querySelectorAll('details.report-section[id]'));
    const order = ['environment', 'documents', 'static_analysis', 'metrics', 'secrets', 'code_review', 'gaps'];
    expect(details.map((d) => d.id)).toEqual(order.map((k) => 'report-section-' + k));
    expect([...order].sort()).toEqual(doc.overview.sections.map((x: { key: string }) => x.key).sort());
    for (const d of details) expect(overview.compareDocumentPosition(d) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    // The same numbers are available when the reader opens analysis statistics.
    openDisclosure(screen.getByText(t.reading.operations));
    const total = Array.from(container.querySelectorAll('.report-counts > div')).find((x) => x.querySelector('dt')?.textContent === t.counts.total);
    expect(total?.querySelector('dd')?.textContent).toBe(String(doc.summary.total_findings));
    expect(within(article).getByText(t.sectionedCounts.raw).nextElementSibling?.textContent).toBe(String(doc.summary.raw_observations));
    expect(within(article).getByText(t.sectionedCounts.unresolved).nextElementSibling?.textContent).toBe('1');
    // Every section count is the stored number; a graded revision's structure and secrets sections
    // show the area's stored count instead, and an AI review that did not run is one line.
    for (const s of doc.overview.sections) {
      if (s.key === 'gaps' || r.areas && (s.key === 'metrics' || s.key === 'secrets' || s.key === 'code_review' && r.aiReview !== 'performed' && r.aiReview !== 'partial')) continue;
      const dl = container.querySelector(`[data-section-counts="${s.key}"]`)!;
      for (const [k, n] of Object.entries(s.counts as Record<string, number>)) {
        const row = Array.from(dl.querySelectorAll('div')).find((x) => x.querySelector('dt')?.textContent === t.sections.countLabels[s.key + '.' + k]);
        expect(row?.querySelector('dd')?.textContent, s.key + '.' + k).toBe(String(n));
      }
    }
    // States are text with an icon, never color alone.
    expect(within(article).getAllByText(/△ 일부만 완료/).length).toBeGreaterThan(0);
    // The measurement section, separate from regular diagnostics, explains why jscpd did not run.
    const jscpdRow = () => within(article).getAllByText(/^jscpd/).map((x) => x.closest('tr')!).filter(Boolean);
    const measurements = container.querySelector('#report-section-metrics') as HTMLElement;
    const duplication = within(measurements).getByRole('heading', { name: '코드 중복', hidden: true }).parentElement!;
    expect(duplication.textContent).toContain(t.sections.taskStatus.unsupported);
    expect(duplication.textContent).not.toContain('이 범위에서 기준에 해당하는 항목 없음');
    const staticSection = container.querySelector('#report-section-static_analysis') as HTMLElement;
    const all = staticSection.querySelector('details.report-more') as HTMLDetailsElement;
    all.open = true;
    fireEvent(all, new Event('toggle'));
    expect(jscpdRow().find((tr) => tr.cells.length === 9)).toBeUndefined();
    // Model interpretation is labeled with its role.
    expect(within(article).getAllByText(t.sections.model).length).toBeGreaterThan(0);
    expect(within(article).getAllByText(/하위 호출이 실패하면 최대 3번 재시도한다/).length).toBeGreaterThan(0);
    // Each finding is listed once, in the static or the code review section
    // (with every disclosure open).
    for (const more of Array.from(container.querySelectorAll('details.report-more')) as HTMLDetailsElement[]) {
      if (more.open) continue;
      more.open = true;
      fireEvent(more, new Event('toggle'));
    }
    expect(container.querySelectorAll('details.report-section .finding-card').length).toBe(doc.findings.length);
    // The opening focuses on documented behavior with implementation evidence.
    const judgments = container.querySelectorAll('.report-executive .card-title');
    expect(judgments).toHaveLength(1);
    expect(judgments[0].textContent).toBe(r.sections!.documents.comparisons.find(c => c.status === 'match')!.statement);
  });

  it('opens a section from the overview and moves focus to it from the keyboard', async () => {
    const doc = example('report.json');
    const r = parseAnalysisReport(doc, doc.run_id);
    const { container } = render(<ReportDocument report={r} />);
    const environment = container.querySelector('#report-section-environment') as HTMLDetailsElement;
    // Sections the overview points at start open; the rest are collapsed.
    expect(environment.open).toBe(true);
    openDisclosure(screen.getByText(t.reading.operations));
    const table = screen.getByRole('heading', { name: t.sections.stateTable }).nextElementSibling!;
    const button = within(table as HTMLElement).getByRole('button', { name: t.sections.titles.metrics });
    const metrics = container.querySelector('#report-section-metrics') as HTMLDetailsElement;
    expect(metrics.open).toBe(false);
    fireEvent.click(button);
    expect(metrics.open).toBe(true);
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(document.activeElement).toBe(metrics.querySelector('summary'));
  });

  it('keeps the flat layout for a revision published before the sections', () => {
    const doc = example('report-go-vet.json');
    const r = parseAnalysisReport(doc, doc.run_id);
    expect(r.sections).toBeNull();
    const { container } = render(<ReportDocument report={r} />);
    expect(container.querySelector('#report-section-overview')).toBeNull();
    expect(screen.getByRole('heading', { name: t.findings })).toBeTruthy();
    expect(container.querySelectorAll('details.finding-card').length).toBe(doc.findings.length);
  });

  it('rejects sections that drop, duplicate or invent an observation, finding or count', () => {
    const base = () => example('report.json');
    const ok = base();
    expect(() => parseAnalysisReport(ok, ok.run_id)).not.toThrow();
    const cases: Array<[string, (d: Record<string, any>) => void]> = [
      ['block missing', (d) => delete d.secrets],
      ['finding in both sections', (d) => d.code_review.finding_ids.push(d.static_analysis.languages[0].tools.find((x: any) => x.finding_ids.length).finding_ids[0])],
      ['finding dropped', (d) => d.code_review.finding_ids.pop()],
      ['observation dropped', (d) => (d.metrics.metrics[0].observation_ids = [])],
      ['observation in two sections', (d) => d.metrics.metrics[0].observation_ids.push(d.secrets.detections[0].observation_id)],
      ['section counts do not add up', (d) => d.overview.sections.find((s: any) => s.key === 'code_review').counts.findings++],
      ['gap count invented', (d) => d.overview.sections.find((s: any) => s.key === 'gaps').counts.gaps++],
      ['model performed with a reason', (d) => (d.documents.model.reason = 'x')],
      ['gaps without sections', (d) => {
        for (const k of ['overview', 'environment', 'documents', 'static_analysis', 'metrics', 'secrets', 'code_review']) delete d[k];
      }],
    ];
    for (const [name, edit] of cases) {
      const d = base();
      edit(d);
      expect(() => parseAnalysisReport(d, d.run_id), name).toThrow();
    }
  });

  it('shows what each dependency task prepared, or why not, in the environment section', () => {
    const doc = example('report.json');
    const row = (over: Record<string, unknown>) => ({
      task_key: 'deps.go', task_status: 'succeeded', task_reason: null, result: 'accepted',
      module: 'go:.', ecosystem: 'go', path: '.', manager: 'go', manager_version: 'go1.27.4',
      state: 'prepared', reason: null, pinned: true, lockfile: 'go.sum', declared: 6, prepared: 6, failed: 0, cache_kind: 'shared',
      failed_items: [], limitations: ['dependencies_prepared'], ...over,
    });
    doc.environment.dependencies = [
      row({}),
      row({ task_key: 'deps.go.m01', module: 'go:svc/a', path: 'svc/a', state: 'partial', reason: 'module_not_on_proxy', declared: 4, prepared: 3, failed: 1,
        failed_items: [{ name: 'example.com/private/lib', reason: 'module_not_on_proxy' }], limitations: ['dependencies_partially_prepared', 'dependency_versions_not_pinned'], pinned: false }),
      row({ task_key: 'deps.go.m02', module: 'go:svc/b', task_status: 'skipped_policy', task_reason: 'no_dependencies', state: 'skipped', reason: 'no_dependencies', declared: 0, prepared: 0, limitations: [] }),
      // The record did not reach the report: only the task's facts.
      { task_key: 'deps.go.m03', task_status: 'failed', task_reason: null, result: 'result_missing', module: null, ecosystem: null, path: null, manager: null, manager_version: null,
        state: null, reason: null, pinned: null, lockfile: null, declared: null, prepared: null, failed: null, cache_kind: null, failed_items: [], limitations: [] },
    ];
    doc.gaps.push({ section: 'environment', code: 'dependency_versions_not_pinned', subject: 'deps.go.m01', detail: null });
    doc.overview.sections.find((s: any) => s.key === 'gaps').counts.gaps = doc.gaps.length;
    const r = parseAnalysisReport(doc, doc.run_id);
    expect(r.sections!.environment.dependencies.length).toBe(4);
    const { container } = render(<ReportDocument report={r} />);
    const section = container.querySelector('#report-section-environment') as HTMLElement;
    const d = t.sections.dependencies;
    within(section).getByRole('heading', { name: d.heading });
    expect(within(section).getByText(d.lead)).toBeTruthy();
    const table = Array.from(section.querySelectorAll('table')).find((x) => x.querySelector('th')?.textContent === t.sections.col.module && x.textContent!.includes(d.col.manager))!;
    const cells = Array.from(table.querySelectorAll('tbody tr')).map((tr) => Array.from(tr.querySelectorAll('td')).map((td) => td.textContent));
    expect(cells).toEqual([
      ['go:.', 'go 1.27.4', d.state.prepared, '6/6', '—', t.reasons.dependencies_prepared],
      ['go:svc/a', 'go 1.27.4', d.state.partial, '3/4 ' + d.failed(1), t.reasons.module_not_on_proxy, t.reasons.dependencies_partially_prepared + ' ' + t.reasons.dependency_versions_not_pinned],
      ['go:svc/b', 'go 1.27.4', d.state.skipped, '0/0', t.reasons.no_dependencies, '—'],
      ['deps.go.m03', '—', t.sections.taskStatus.failed, '—', d.record.result_missing, '—'],
    ]);
    const failed = within(section).getByRole('heading', { name: d.failedItems }).nextElementSibling!;
    expect(failed.textContent).toBe('go:svc/a example.com/private/lib — ' + t.reasons.module_not_on_proxy);
    const gaps = container.querySelector('#report-section-gaps') as HTMLElement;
    expect(within(gaps).getByText(t.sections.gapLabels.dependency_versions_not_pinned)).toBeTruthy();
  });

  it('leaves the dependency table out when no dependency task was planned', () => {
    const doc = example('report.json');
    delete doc.environment.dependencies;
    const env = doc.overview.sections.find((s: any) => s.key === 'environment').counts;
    delete env.dependencies;
    delete env.dependencies_prepared;
    const r = parseAnalysisReport(doc, doc.run_id);
    expect(r.sections!.environment.dependencies).toEqual([]);
    const { container } = render(<ReportDocument report={r} />);
    const section = container.querySelector('#report-section-environment') as HTMLElement;
    expect(within(section).queryByRole('heading', { name: t.sections.dependencies.heading })).toBeNull();
    expect(section.querySelector('[data-count="dependencies"]')).toBeNull();
  });

  // examples/report-slices.json is a stored report of
  // fixtures/modules/slices/input under call ceiling 15.
  it('shows the per-module review ledger with the stored numbers and never calls the sent scope verified', () => {
    const doc = example('report-slices.json');
    const r = parseAnalysisReport(doc, doc.run_id);
    const ledger = r.sections!.codeReview.ledger!;
    expect(ledger.modules.length).toBe(doc.code_review.ledger.modules.length);
    const { container } = render(<ReportDocument report={r} />);
    const section = container.querySelector('#report-section-code_review') as HTMLElement;
    const heading = within(section).getByRole('heading', { name: t.sections.ledger.heading });
    let next = heading.nextElementSibling;
    while (next && !next.querySelector('table')) next = next.nextElementSibling;
    const table = next!.querySelector('table')!;
    for (const m of doc.code_review.ledger.modules) {
      const row = Array.from(table.querySelectorAll('tbody tr')).find((tr) => tr.querySelector('code')?.textContent === m.module_id)!;
      const cells = Array.from(row.querySelectorAll('td .report-cell-value')).map((cell) => cell.textContent);
      // Builder 8: the class after the module, the secondary files left out
      // within the ceiling after the files not planned.
      expect(cells[1]).toBe(t.sections.ledger.classes[m.class]);
      expect(cells.slice(3)).toEqual([m.files_eligible, m.files_sent_to_model, m.files_accepted, m.bytes_sent, m.files_truncated, m.files_withheld, m.files_unreadable,
        m.files_budget_exhausted, m.files_not_planned, m.files_secondary_not_reached ?? 0, m.files_not_sent, m.files_with_completed_review].map(String));
    }
    expect(within(section).getByText(t.sections.ledger.refusedSlots(doc.code_review.ledger.primary_slots_budget_exhausted))).toBeTruthy();
    // The slots fold into runs of one state; every slice task is behind the disclosure.
    expect(within(section).getByText(t.sections.ledger.slotSpan('s001', 's005', 5))).toBeTruthy();
    expect(within(section).queryByText('review.investigate.s004')).toBeNull();
    const more = within(section).getByText(t.sections.ledger.allModules(doc.code_review.ledger.modules.length)).closest('details') as HTMLDetailsElement;
    more.open = true;
    fireEvent(more, new Event('toggle'));
    expect(within(section).getAllByText('review.investigate.s004').length).toBe(1);
    expect(within(section).getByText(t.sections.ledger.calls(String(doc.code_review.ledger.calls_used), String(doc.code_review.ledger.max_calls)))).toBeTruthy();
    const lineDetails = within(section).getByText(t.sections.ledger.allFiles(doc.code_review.ledger.files.length)).closest('details')!;
    lineDetails.open = true;
    fireEvent(lineDetails, new Event('toggle'));
    expect(within(lineDetails).getByText(doc.code_review.ledger.files[0].path)).toBeTruthy();
    expect(within(lineDetails).getByText(t.sections.ledger.lines.remaining)).toBeTruthy();
    expect(section.textContent).not.toMatch(/검증된 범위입니다|verified/);
    // Slice findings are listed once, in the code review section.
    const slice = doc.findings.filter((f: { id: string }) => f.id.startsWith('review_s')).length;
    expect(slice).toBeGreaterThan(0);
    const other = section.querySelector('details.report-more:not([open])') as HTMLDetailsElement | null;
    if (other) {
      other.open = true;
      fireEvent(other, new Event('toggle'));
    }
    expect(section.querySelectorAll('details.finding-card').length).toBe(doc.code_review.finding_ids.length);
  });

  it('rejects a ledger whose module files do not add up or whose overview scope differs', () => {
    const cases: Array<[string, (d: Record<string, any>) => void]> = [
      ['module files do not add up', (d) => d.code_review.ledger.modules[0].files_sent_to_model++],
      ['completed beyond sent', (d) => (d.code_review.ledger.modules[0].files_with_completed_review = 99)],
      ['accepted file status differs', (d) => (d.code_review.ledger.files[0].investigation = 'not_requested')],
      ['accepted module file count differs', (d) => d.code_review.ledger.modules[0].files_accepted++],
      ['overview scope differs', (d) => d.overview.sections.find((s: any) => s.key === 'code_review').counts.files_sent_to_model++],
    ];
    for (const [name, edit] of cases) {
      const d = example('report-slices.json');
      edit(d);
      expect(() => parseAnalysisReport(d, d.run_id), name).toThrow();
    }
  });

  // internal/report/testdata/report-unscreened.json: the same fixture without
  // a secrets scan at the default ceiling.
  it('reviews the modules without a secrets screen and says the input was not screened', () => {
    const doc = example('report-unscreened.json');
    const r = parseAnalysisReport(doc, doc.run_id);
    const ledger = r.sections!.codeReview.ledger!;
    expect(ledger.modules.length).toBeGreaterThan(0);
    expect(ledger.status).toBe('complete');
    const { container } = render(<ReportDocument report={r} />);
    const section = container.querySelector('#report-section-code_review') as HTMLElement;
    expect(within(section).getByText(t.sections.ledger.lineStatus.complete)).toBeTruthy();
    const gaps = container.querySelector('#report-section-gaps') as HTMLElement;
    expect(within(gaps).getByText(t.sections.gapLabels.model_input_not_screened)).toBeTruthy();
    expect(within(gaps).queryByText(t.sections.gapLabels.review_scope_skipped)).toBeNull();
    // No secrets task ran: the fixed not-screened sentence.
    const secrets = container.querySelector('#report-section-secrets') as HTMLElement;
    expect(within(secrets).getByText(t.sections.modelInput.not_screened)).toBeTruthy();
  });

  // internal/report/testdata/report-screen-unusable.json: the same fixture
  // after a secrets scan that ran but failed.
  it('names the failed secrets task when the review ran without a usable screen', () => {
    const doc = example('report-screen-unusable.json');
    const r = parseAnalysisReport(doc, doc.run_id);
    const { container } = render(<ReportDocument report={r} />);
    const secrets = container.querySelector('#report-section-secrets') as HTMLElement;
    expect(within(secrets).getByText(/탐지 작업 gitleaks의 결과를 쓸 수 없어/)).toBeTruthy();
    expect(within(secrets).queryByText(t.sections.modelInput.not_screened)).toBeNull();
    const gaps = container.querySelector('#report-section-gaps') as HTMLElement;
    expect(within(gaps).getByText(t.sections.gapLabels.model_input_not_screened)).toBeTruthy();
    expect(doc.tasks.some((x: { reason: string | null }) => x.reason === 'secret_screen_failed')).toBe(false);
  });
});

it('gives a projected flat tool finding a localized title without replacing its stored identity', () => {
  const doc = example('report-go-vet.json');
  const stored = doc.findings[0];
  const observation = doc.observations.find((o: Record<string, unknown>) => o.id === stored.observation_ids[0]);
  expect(observation).toBeTruthy();
  observation.tool = 'java.spotbugs';
  observation.rule_id = 'EI_EXPOSE_REP2';
  stored.title = 'java.spotbugs EI_EXPOSE_REP2 진단 (sample.java:4)';
  const report = parseAnalysisReport(doc, doc.run_id);
  expect(report.findings[0]).toMatchObject({ title: stored.title, fingerprint: stored.fingerprint ?? null,
    displayTitle: expect.stringContaining('외부에서 받은 가변 객체를 그대로 저장') });
});

// TC-1080: the sections of the report in the web app. The reading note of the rule tables is in the
// guide behind the report's help link; a failed tool's status stays on the section page, not inside a
// fold of its own.
describe('static analysis section page markers', () => {
  it('keeps the failed-tool markers while the reading note is in the guide', () => {
    const doc = structuredClone(sectioned) as any;
    doc.demo = false;
    const r = parseAnalysisReport(doc, doc.run_id);
    const { container } = render(<ReportDocument report={r} />);
    // The section page opens from its tab, as in the web app.
    fireEvent.click(screen.getByRole('tab', { name: /^정적 분석/ }));
    const section = container.querySelector('#report-section-static_analysis') as HTMLElement;
    expect(section.textContent).toContain('go vet');
    expect(section.textContent).not.toContain('억제되지 않은 진단을 언어·분석기·규칙으로 묶었습니다');
    const failed = within(section).getAllByText(new RegExp(t.sections.taskStatus.failed!));
    expect(failed.length).toBeGreaterThan(0);
    for (const marker of failed) expect(marker.closest('details')).toBeNull();
  });

  const page = (tab: RegExp, key: string) => {
    const doc = structuredClone(sectioned) as any;
    doc.demo = false;
    const { container } = render(<ReportDocument report={parseAnalysisReport(doc, doc.run_id)} />);
    fireEvent.click(screen.getByRole('tab', { name: tab }));
    return container.querySelector(`#report-section-${key}`) as HTMLElement;
  };

  it('folds what fetching dependencies covers while each module that was not fetched stays in view', () => {
    const section = page(/^환경/, 'environment');
    const lead = section.querySelector('details[data-dependencies-lead]') as HTMLDetailsElement;
    expect(lead.open).toBe(false);
    expect(lead.querySelector(':scope > summary')!.textContent).toBe(t.sections.dependencies.leadTitle);
    // The limit is folded, not removed.
    expect(lead.textContent).toContain('받지 못한 모듈에서는 분석기가 import를 확인하지 못했을 수 있습니다');
    const failed = within(section).getByText(t.sections.dependencies.state.failed!);
    expect(failed.closest('details')).toBeNull();
  });

  it('keeps the structure limit line while what CCN and clones mean is in the guide', () => {
    const section = page(/^구조/, 'metrics');
    expect(section.textContent).toContain('기준값을 넘은 측정값입니다.');
    expect(section.textContent).not.toContain('독립 경로를 나타내는 값입니다');
    expect(section.textContent).not.toContain('토큰 흐름이 반복되는 블록을 쌍으로 셉니다');
  });

  it('keeps the gaps limit line while how rows are grouped is in the guide', () => {
    const section = page(/^분석 공백/, 'gaps');
    const limit = within(section).getByText(/분석하지 못했거나 일부만 분석한 범위입니다/);
    expect(limit.closest('details')).toBeNull();
    expect(section.textContent).not.toContain('같은 공백과 세부를 한 행으로 묶었습니다');
  });
});
