// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { parseAnalysisReport } from './analysisReport';
import { ReportDocument } from './ReportPanel';
import { ReportCalls } from './ReportParts';

afterEach(cleanup);

function doc() {
  return {
    schema_version: '0.1',
    demo: false,
    run_id: 'run1',
    revision: 2,
    status: 'partial',
    quality_verdict: 'inconclusive',
    inputs: { snapshot_id: 'snap1' },
    summary: {
      total_findings: 1,
      actionable_findings: 0,
      pending_candidates: 1,
      refuted_findings: 0,
      raw_observations: 0,
    },
    coverage: { ai_review: { status: 'partial' } },
    observations: [],
    tasks: [
      { key: 'review.verify', status: 'failed', reason: 'model_timeout' },
    ],
    limitations: ['모델 반증 미완료'],
    findings: [
      {
        id: 'finding1',
        title: '마지막 표본이 누락될 수 있습니다',
        category: 'correctness',
        severity: 'low',
        validation: 'inconclusive',
        disposition: 'open',
        severity_reason: '미검토 영향',
        impact: '합계가 달라짐',
        conditions: [{ statement: '입력 한 개' }],
        recommendation: { summary: '종료 조건을 확인' },
        verification: ['빈 입력과 단일 입력 확인'],
        limitations: [],
        counterevidence_ids: ['ev1'],
        claims: [
          {
            assertion: '루프가 마지막 표본 전에 종료됨',
            kind: 'inferred',
            evidence_ids: ['ev1'],
          },
        ],
        evidence: [
          {
            id: 'ev1',
            kind: 'code',
            description: '<img src="https://example.invalid/x">',
            location: { path: 'metrics.go', start_line: 2, end_line: 5 },
          },
        ],
      },
    ],
  };
}
describe('published report', () => {
  it('identifies a supplemental route call in the details', () => {
    const input = doc();
    const primary = { role: 'documents', model: 'sample/model', outcome: 'accepted', opencode_version: '1.0', pack_sha256: 'a'.repeat(64) };
    const report = parseAnalysisReport({
      ...input, coverage: { ...input.coverage, review_calls: [primary, { ...primary, purpose: 'workflow_selection' }] },
    }, 'run1');
    render(<ReportCalls report={report} />);
    fireEvent.click(screen.getByText('모델 호출 기록'));
    expect(screen.getByText(/HTTP 경로 보충 선택/)).toBeTruthy();
  });

  it('names what the model provider answered a call, and a call not sent for it', () => {
    const input = doc();
    const failed = { role: 'investigate', model: 'local/Local LLM', outcome: 'model_unavailable', opencode_version: '2.4.5', pack_sha256: 'a'.repeat(64),
      request_sha256: 'b'.repeat(64), provider_status: 530, provider_error: 'provider.internal' };
    const held = { ...failed, role: 'verify', opencode_version: '', request_sha256: '', provider_failure_earlier: true };
    const report = parseAnalysisReport({ ...input, coverage: { ...input.coverage, review_calls: [failed, held] } }, 'run1');
    expect(report.calls.map(c => [c.providerStatus, c.providerError, c.providerEarlier ?? false]))
      .toEqual([[530, 'provider.internal', false], [530, 'provider.internal', true]]);
    // A type outside the list is not shown; the status still is.
    const unlisted = parseAnalysisReport({ ...input, coverage: { ...input.coverage, review_calls: [{ ...failed, provider_error: 'provider.network' }] } }, 'run1');
    expect(unlisted.calls.map(c => [c.providerStatus, c.providerError])).toEqual([[530, undefined]]);
    render(<ReportCalls report={report} />);
    fireEvent.click(screen.getByText('모델 호출 기록'));
    const items = screen.getAllByRole('listitem').map(li => li.textContent ?? '');
    expect(items[0]).toContain('공급자 HTTP 530 provider.internal');
    expect(items[0]).not.toContain('보내지 않음');
    expect(items[1]).toContain('앞선 호출의 공급자 실패로 보내지 않음');
  });

  it('shows structured gaps, evidence and the pinned revision with code-free export as the default', () => {
    const r = parseAnalysisReport(doc(), 'run1');
    const { container } = render(<ReportDocument report={r} />);
    expect(screen.getByText('모델 반증 미완료')).toBeTruthy();
    expect(screen.getByText('남은 후보')).toBeTruthy();
    const card = screen.getByText(r.findings[0]!.title).closest('details')!;
    fireEvent.click(card.querySelector('summary')!);
    expect(card.open).toBe(true);
    expect(screen.getByText('metrics.go:2–5')).toBeTruthy();
    expect(container.querySelector('img')).toBeNull();
    const link = screen.getByRole('link', { name: 'HTML' });
    expect(link.getAttribute('href')).toContain(
      'include_code=false&revision=2',
    );
    fireEvent.click(screen.getByRole('checkbox', { name: '코드 포함' }));
    expect(link.getAttribute('href')).toContain('include_code=true&revision=2');
    // The summary view by default; the full one asks for detail=full.
    expect(link.getAttribute('href')).not.toContain('detail=');
    expect(screen.getByRole('link', { name: 'HTML 전체' }).getAttribute('href')).toContain('format=html&include_code=true&revision=2&detail=full');
    // SARIF follows the same code choice and is always complete.
    expect(screen.getByRole('link', { name: 'SARIF' }).getAttribute('href')).toContain('format=sarif&include_code=true&revision=2');
    expect(screen.queryByRole('link', { name: 'SARIF 전체' })).toBeNull();
  });
  it('rejects another run, malformed counts, and demonstration records', () => {
    expect(() => parseAnalysisReport(doc(), 'other')).toThrow();
    const r = doc();
    r.summary.total_findings++;
    expect(() => parseAnalysisReport(r, 'run1')).toThrow();
    expect(() =>
      parseAnalysisReport({ ...doc(), demo: true }, 'run1'),
    ).toThrow();
  });
  // (docs/ANALYZERS.md) a structure metric is counted apart, marked as no defect,
  // and the summary count must match the observations that carry one.
  it('shows structure metrics apart from findings and rejects a count that does not match', () => {
    const metricDoc = () => ({
      ...doc(),
      summary: { ...doc().summary, raw_observations: 1, metric_observations: 1 },
      observations: [
        {
          id: 'obs1',
          rule_id: 'cyclomatic_complexity',
          raw_message: 'classify(...) at src/complex.py:4: NCSS 34, CCN 17',
          location_state: 'resolved',
          location: { path: 'src/complex.py', start_line: 4, end_line: 4 },
          metric: { name: 'cyclomatic_complexity', value: 17, threshold: 16, unit: 'count' },
        },
      ],
    });
    const r = parseAnalysisReport(metricDoc(), 'run1');
    expect(r.metricObservations).toBe(1);
    expect(r.counts.total).toBe(1);
    render(<ReportDocument report={r} />);
    expect(screen.getByText('그중 구조 지표(결함 아님)')).toBeTruthy();
    expect(screen.getByText('(구조 지표, 결함 아님: 17 ≥ 16)')).toBeTruthy();
    const missing = metricDoc();
    delete (missing.summary as { metric_observations?: number }).metric_observations;
    expect(() => parseAnalysisReport(missing, 'run1')).toThrow();
    const unmarked = metricDoc();
    (unmarked.observations[0] as { metric?: unknown }).metric = undefined;
    expect(() => parseAnalysisReport(unmarked, 'run1')).toThrow();
    const plain = parseAnalysisReport(doc(), 'run1');
    expect(plain.metricObservations).toBe(0);
  });
});
