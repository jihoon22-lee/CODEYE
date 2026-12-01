// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import type { Observation } from './analysisReport';
import type { StaticTool } from './parseReportSections';
import { InspectionReading, MeasurementReading, StaticDiagnosticReading } from './ReportInspections';

afterEach(cleanup);

const stage = { state: 'succeeded', tasks: 1, succeeded: 1 };
function tool(task: string, analyzer: string, changes: Partial<StaticTool> = {}): StaticTool {
  return {
    task, analyzer, required: false, status: 'succeeded', reason: null, result: 'accepted',
    tool: task, version: '1', purpose: 'diagnostics', inScope: 5, processed: 5,
    rulePack: null, units: {}, limitations: [], observations: [], findings: [], rules: [], metrics: 0, secrets: 0,
    ...changes,
  };
}

it('separates formatter success, failed Go package analysis, and standalone type checking that was not planned', () => {
  const tools = [
    tool('go-vet', 'go.vet', { status: 'failed', reason: 'dependency_unavailable', processed: null }),
    tool('gofmt', 'go.gofmt'),
    tool('staticcheck', 'go.staticcheck', { status: 'unsupported', reason: 'tool_not_configured', processed: 0 }),
  ];
  render(<InspectionReading language={{ ecosystem: 'go', tools }} byID={new Map()} />);
  expect(screen.getByText(/검사한 파일의 서식 일치.*대상 파일 5개 중 5개 처리/)).toBeTruthy();
  expect(screen.getByText(/실패.*의존성/)).toBeTruthy();
  expect(screen.getByText(/미지원.*도구 경로/)).toBeTruthy();
  expect(screen.getByText('이 실행에 계획된 검사 없음')).toBeTruthy();
  expect(screen.queryByText('검사 범위에서 보고된 진단 없음')).toBeNull();
});

it('displays both verified clone ranges and submitted file scope', () => {
  const jscpd = tool('jscpd', 'any.jscpd', { purpose: 'metrics', metrics: 1, processed: 3, units: { excluded_third_party_directory: 2 } });
  const observation: Observation = {
    id: 'observation1', rule: 'duplicated_code', tool: 'any.jscpd', message: null,
    path: 'src/a.ts:4', location: { path: 'src/a.ts', start: 4, end: 19 }, state: 'resolved',
    evidenceState: 'verified_against_source_manifest', severity: null, suppressed: false,
    metric: { name: 'duplicated_lines', value: 15, threshold: 10, unit: 'lines', counterpart: { path: 'test/b.ts', start: 7, end: 22 } },
  };
  const sections = { staticAnalysis: { stage, languages: [{ ecosystem: 'any', tools: [jscpd] }] }, metrics: {
    stage, tasks: ['jscpd'], groups: [{ name: 'duplicated_lines', unit: 'lines', thresholds: [10], max: 15, observations: [observation.id] }],
  } };
  render(<MeasurementReading sections={sections} byID={new Map([[observation.id, observation]])} />);
  expect(screen.getByText(/대상 파일 5개 중 3개를 도구에 전달/)).toBeTruthy();
  expect(screen.getByText(/외부 코드 디렉터리에서 2개 파일 제외/)).toBeTruthy();
  expect(screen.getByText('src/a.ts:4–19')).toBeTruthy();
  expect(screen.getByText('test/b.ts:7–22')).toBeTruthy();
});

it('groups repeated analyzer outcomes and retains their recorded scopes', () => {
  const failure = { status: 'unsupported', reason: 'tool_not_configured', processed: 0 };
  const tools = [
    tool('staticcheck', 'go.staticcheck', failure),
    tool('staticcheck.m01', 'go.staticcheck', failure),
    tool('staticcheck.m02', 'go.staticcheck', { paths: ['src/main.go'] }),
  ];
  const { container } = render(<InspectionReading language={{ ecosystem: 'go', tools }} byID={new Map()} />);
  expect(screen.getAllByText(/미지원.*도구 경로/)).toHaveLength(1);
  expect(screen.getAllByText('Go의 오류 가능성·성능·유지보수 규칙을 검사합니다.')).toHaveLength(1);
  const group = screen.getByText('모듈별 검사 2개 보기').closest('details');
  expect(group?.textContent).not.toContain('staticcheck.m01');
  expect(container.textContent).toContain('기록된 처리 파일 1개 보기');
});

it('groups clones sharing one stored range and keeps older tool text expandable', () => {
  const jscpd = tool('jscpd', 'any.jscpd', { purpose: 'metrics', metrics: 2 });
  const shared = { path: 'src/a.ts', start: 4, end: 19 };
  const observations: Observation[] = [
    { id: 'first', rule: 'duplicated_code', tool: 'any.jscpd', message: null, path: 'src/a.ts', location: shared,
      state: 'resolved', evidenceState: 'verified_against_source_manifest', severity: null, suppressed: false,
      metric: { name: 'duplicated_lines', value: 15, threshold: 10, unit: 'lines', counterpart: { path: 'src/b.ts', start: 1, end: 16 } } },
    { id: 'legacy', rule: 'duplicated_code', tool: 'any.jscpd', message: 'Found 15 lines (4-19) duplicated on file old.ts (1-16)', path: 'src/a.ts', location: shared,
      state: 'resolved', evidenceState: 'verified_against_source_manifest', severity: null, suppressed: false,
      metric: { name: 'duplicated_lines', value: 15, threshold: 10, unit: 'lines' } },
  ];
  const sections = { staticAnalysis: { stage, languages: [{ ecosystem: 'any', tools: [jscpd] }] }, metrics: {
    stage, tasks: ['jscpd'], groups: [{ name: 'duplicated_lines', unit: 'lines', thresholds: [10], max: 15, observations: observations.map(o => o.id) }],
  } };
  render(<MeasurementReading sections={sections} byID={new Map(observations.map(o => [o.id, o]))} />);
  expect(screen.getByText('같은 범위를 공유한 중복 2쌍 · 저장된 위치 2개')).toBeTruthy();
  expect(screen.getByText('중복 1쌍의 위치 보기')).toBeTruthy();
  expect(screen.queryByText(/이전 보고서에는 상대 블록 위치/)).toBeNull();
  fireEvent.click(screen.getAllByRole('button', { name: '상세 보기', hidden: true })[1]);
  expect(screen.getByText('도구가 기록한 위치 보기')).toBeTruthy();
  expect(screen.getByText(/이전 보고서에는 상대 블록 위치/)).toBeTruthy();
  expect(screen.queryByText(/스냅샷에서 확인하지 못했습니다/)).toBeNull();
});

it('expands one individual metric result and reveals its exact stored code', () => {
  const name = 'cyclomatic_complexity';
  const lizard = tool('lizard', 'any.lizard', { purpose: 'metrics', metrics: 2 });
  const observations: Observation[] = ['first', 'second'].map((id, index) => ({
    id, rule: 'complex_function', tool: 'any.lizard', message: null, path: `src/${id}.go:4`,
    location: { path: `src/${id}.go`, start: 4, end: 19 }, state: 'resolved',
    evidenceState: 'verified_against_source_manifest', severity: null, suppressed: false,
    metric: { name, value: 30 - index, threshold: 16, unit: 'ccn',
      excerpt: { start: 3, end: 5, text: `// detail\nfunc ${id}() {\n}` } },
  }));
  const sections = { staticAnalysis: { stage, languages: [{ ecosystem: 'any', tools: [lizard] }] }, metrics: {
    stage, tasks: ['lizard'], groups: [{ name, unit: 'ccn', thresholds: [16], max: 30, observations: observations.map(o => o.id) }],
  } };
  const { container } = render(<MeasurementReading sections={sections} byID={new Map(observations.map(o => [o.id, o]))} />);
  expect(container.querySelectorAll('pre')).toHaveLength(0);
  fireEvent.click(screen.getAllByRole('button', { name: '상세 보기' })[0]);
  expect(container.querySelectorAll('pre')).toHaveLength(1);
  expect(container.querySelector('pre')?.textContent).toContain('func first()');
  fireEvent.click(screen.getByRole('button', { name: '상세 보기' }));
  expect(container.querySelectorAll('pre')).toHaveLength(1);
  expect(container.querySelector('pre')?.textContent).toContain('func second()');
});

it('opens only the selected static diagnostic with stored, matching source', () => {
  const longerDiagnostic = 'A detailed diagnostic ' + 'with additional tool context '.repeat(5).trim();
  const observations: Observation[] = ['redundantAssignment', 'anotherRule'].map((rule, n) => ({
    id: rule, rule, tool: 'cpp.cppcheck', message: n === 0 ? 'Recorded diagnostic' : longerDiagnostic, path: 'src/state.c:' + (n + 4),
    location: { path: 'src/state.c', start: n + 4, end: n + 4 }, state: 'resolved',
    evidenceState: 'verified_against_source_manifest', severity: null, suppressed: false, metric: null,
  }));
  const languages = [{ ecosystem: 'cpp', tools: [tool('cppcheck', 'cpp.cppcheck', { observations: observations.map(o => o.id) })] }];
  const findings = [{ observations: ['redundantAssignment'], evidence: [{
    id: 'source', kind: 'code', description: '', path: 'src/state.c', lines: { start: 4, end: 4 },
    excerpt: { start: 4, end: 4, text: 'state.left = 5;' },
  }] }];
  const { container } = render(<StaticDiagnosticReading languages={languages} findings={findings} byID={new Map(observations.map(o => [o.id, o]))} severityOf={new Map()} />);
  expect(container.querySelector('pre')).toBeNull();
  const button = (rule: string) => screen.getByText(rule).closest('tr')!.querySelector('button')!;
  fireEvent.click(button('redundantAssignment'));
  expect(container.querySelector('pre')?.textContent).toContain('state.left = 5;');
  expect(screen.getAllByText('Recorded diagnostic')).toHaveLength(1);
  fireEvent.click(button('anotherRule'));
  expect(container.querySelector('pre')).toBeNull();
  expect(screen.getByText(longerDiagnostic)).toBeTruthy();
  expect(screen.getByText('이 위치에 저장된 코드 발췌가 없습니다.')).toBeTruthy();
});

it('prefers main source over a fixture when rule severity ties across tools', () => {
  const raw = [
    ['fixture-low', 'fixtures/low.go', 'low'],
    ['fixture-high', 'fixtures/high.go', 'high'],
    ['source-low', 'internal/report/impl.go', 'low'],
  ];
  const observations: Observation[] = raw.map(([rule, file, severity]) => ({
    id: rule, rule, tool: null, message: rule, path: file + ':5',
    location: { path: file, start: 5, end: 5 }, state: 'resolved',
    evidenceState: 'verified_against_source_manifest', severity, suppressed: false, metric: null,
  }));
  const languages = [{ ecosystem: 'go', tools: [
    tool('go-vet', 'go.vet', { observations: ['fixture-low', 'fixture-high'] }),
    tool('staticcheck', 'go.staticcheck', { observations: ['source-low'] }),
  ] }];
  const { container } = render(<StaticDiagnosticReading languages={languages} findings={[]} byID={new Map(observations.map(o => [o.id, o]))} severityOf={new Map()} />);
  const groups = [...container.querySelectorAll('tbody tr')].map(row => row.querySelector('td code')?.textContent);
  expect(groups).toEqual(['fixture-high', 'source-low', 'fixture-low']);
});

it('explains a legacy SpotBugs rule once and keeps both reported locations', () => {
  const rule = 'EI_EXPOSE_REP', analyzer = 'java.spotbugs';
  const description = '반환한 가변 객체를 바꾸면 객체 내부 상태도 함께 바뀔 수 있습니다.';
  const observations: Observation[] = [4, 8].map(start => ({
    id: 'java-' + start, rule, tool: analyzer, message: start === 4 ? 'spotbugs reported ' + rule : null,
    path: 'src/Settings.java:' + start,
    location: { path: 'src/Settings.java', start, end: start },
    state: 'resolved', evidenceState: 'verified_against_source_manifest', severity: 'low', suppressed: false, metric: null,
  }));
  const languages = [{ ecosystem: 'java', tools: [tool('spotbugs', analyzer, { observations: observations.map(o => o.id) })] }];
  render(<StaticDiagnosticReading languages={languages} findings={[]}
    byID={new Map(observations.map(o => [o.id, o]))} severityOf={new Map()} />);
  expect(screen.getAllByText(description)).toHaveLength(1);
  fireEvent.click(screen.getByRole('button', { name: '상세 보기' }));
  expect(screen.getByText('src/Settings.java:8')).toBeTruthy();
  expect(screen.getAllByText(description)).toHaveLength(1);
  expect(screen.queryByText('spotbugs reported ' + rule)).toBeNull();
});

it('words a tool row\'s limitations and coverage counters with the raw code in its title', () => {
  const mypy = tool('mypy', 'python.mypy', {
    limitations: ['python_version_unknown', 'type_stubs_missing', 'code_nobody_defined', 'no_file_reached_clone_thresholds'],
    units: { analyzed_clean: 3, syntax_error: 1, import_unresolved: 2, format_input_limit: 4 },
  });
  const { container } = render(<InspectionReading language={{ ecosystem: 'python', tools: [mypy] }} byID={new Map()} />);
  const notes = container.querySelector('.inspection-coverage-notes');
  expect(notes).not.toBeNull();
  expect(notes!.querySelector('summary')!.textContent).toBe('범위 단위와 한계 6개 보기');
  const text = notes!.textContent!;
  expect(text).toContain('Python 버전 선언을 찾지 못해');
  expect(text).toContain('분석 완료, 진단 없음: 3');
  expect(text).toContain('구문 오류로 해석하지 못해 처리 파일에서 뺀 Python 파일');
  // A code with no text is shown as it is, never dropped.
  expect(text).toContain('code_nobody_defined');
  // The raw code stays in a title; the entries already
  // worded on their own line are not said twice.
  expect(container.querySelector('[title="python_version_unknown"]')).not.toBeNull();
  expect(notes!.querySelector('small code')).toBeNull();
  expect(text).not.toContain('format_input_limit');
  expect(text).not.toContain('no_file_reached_clone_thresholds');
});

it('shows no coverage notes for a row without limitations or counters', () => {
  const { container } = render(<InspectionReading language={{ ecosystem: 'go', tools: [tool('go-vet', 'go.vet')] }} byID={new Map()} />);
  expect(container.querySelector('.inspection-coverage-notes')).toBeNull();
});

it('keeps the raw reason code of a failed row in a title', () => {
  const failed = tool('mypy', 'python.mypy', { status: 'failed', reason: 'mypy_failed', processed: null });
  const { container } = render(<InspectionReading language={{ ecosystem: 'python', tools: [failed] }} byID={new Map()} />);
  const reason = container.querySelector('[title="mypy_failed"]');
  expect(reason?.textContent).toContain('mypy가 구문 오류가 아닌 오류');
});

it.each(['failed','succeeded'])('labels each grouped check with its recorded module path (%s)', status=>{
  const tools=['go-vet','go-vet.m01'].map(k=>tool(k,'go.vet',{status, observations:[]}));
  const dependencies=['.','svc/a'].map((path,i)=>({task:i?'deps.go.m01':'deps.go',ecosystem:'go',path}));
  render(<InspectionReading language={{ecosystem:'go',tools}} byID={new Map()} environment={{ modules: [], dependencies }} />);
  const rows=screen.getByText('모듈별 검사 2개 보기').closest('details')!.querySelectorAll(':scope > ul > li');
  expect(rows).toHaveLength(2);
  expect(rows[0].textContent).toContain('.');
  expect(rows[1].textContent).toContain('svc/a');
  expect(rows[1].textContent).not.toContain('go-vet.m01');
});
