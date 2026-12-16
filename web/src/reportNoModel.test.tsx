// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import sectioned from '../../examples/report.json';
import { parseAnalysisReport, type AnalysisReport } from './analysisReport';
import { ReportDocument } from './ReportPanel';
import { reportKo as t } from './locales/report-ko';

afterEach(cleanup);

type Doc = Record<string, any>;
const aiOnlyGap = (g: Doc) => g.section === 'code_review' || g.code === 'model_not_performed' || g.code === 'overlap_not_assessed';

// noModelDoc is the stored example as a run with no model configured: the AI review did not run,
// no call record was sent (no request digest) and the gap count leaves out the gaps that only say so.
function noModelDoc(): Doc {
  const doc = structuredClone(sectioned) as Doc;
  doc.demo = false;
  doc.project = { name: 'Billing gateway', source: 'fixtures/modules/input' };
  doc.coverage.ai_review = { status: 'not_performed', reason: 'review_results_not_accepted',
    required_tasks: [{ key: 'review.investigate', task_status: 'unsupported', result: 'not_succeeded', reason: 'model_not_configured' }], optional_tasks: [] };
  for (const c of doc.coverage.review_calls) Object.assign(c, { request_sha256: '', model: '', opencode_version: '', outcome: 'model_not_configured' });
  doc.summary.areas.gaps = doc.gaps.filter((g: Doc) => !aiOnlyGap(g)).length;
  return doc;
}
const parsed = (doc: Doc): AnalysisReport => parseAnalysisReport(doc, doc.run_id);

function overview(report: AnalysisReport) {
  const { container } = render(<ReportDocument report={report} />);
  fireEvent.click(screen.getByRole('tab', { name: t.sections.overview }));
  return container;
}

// TC-1399: a graded revision shows one gap count wherever a gap count is shown. The gaps that only
// say the AI review did not run are one separate line and stay listed in the gaps section's fold.
describe('one gap count', () => {
  it('counts the stored gap count on the coverage line, the state table and the summary', () => {
    const doc = noModelDoc();
    const all = doc.gaps.length, shown = doc.summary.areas.gaps;
    expect(all).toBeGreaterThan(shown);
    const container = overview(parsed(doc));
    const note = container.querySelector('.report-coverage-note details p')!.textContent!;
    expect(note).toContain(t.sections.attentionText.analysis_gaps(shown));
    expect(note).not.toContain(t.sections.attentionText.analysis_gaps(all));
    const fold = screen.getByText(t.reading.operations).closest('details')!;
    fold.open = true; fireEvent(fold, new Event('toggle'));
    const text = container.textContent!;
    expect(text).toContain(t.sections.summary.gapsAIOnly(all - shown));
    expect(text).not.toContain(t.sections.countLabels['gaps.gaps'] + ' ' + all);
    expect(text).toContain(t.sections.countLabels['gaps.gaps'] + ' ' + shown);
  });
});


// TC-1400: when the AI review did not run, the AI section's first line says so with its status
// words; without a model they are "실행 안 함 · 모델 없음".
describe('the AI section of a review that did not run', () => {
  it('says the review did not run, and why', () => {
    const report = parsed(noModelDoc());
    const { container } = render(<ReportDocument report={report} />);
    fireEvent.click(screen.getByRole('tab', { name: t.sections.titles.code_review }));
    const body = container.querySelector('#report-section-code_review')!;
    expect(body.querySelector('[data-ai-not-run]')!.textContent).toBe(t.reading.aiNoModel);
    expect(body.textContent).not.toContain(t.codeReading.noEvidence);
    expect(container.querySelector('[data-area="code_review"]')!.textContent).toBe('—');
  });
  it('keeps the other status words when a model was configured', () => {
    const doc = noModelDoc();
    doc.coverage.ai_review.required_tasks[0].reason = 'model_unavailable';
    const { container } = render(<ReportDocument report={parsed(doc)} />);
    fireEvent.click(screen.getByRole('tab', { name: t.sections.titles.code_review }));
    expect(container.querySelector('#report-section-code_review [data-ai-not-run]')!.textContent).toBe(t.reading.aiNoResult);
  });
});
