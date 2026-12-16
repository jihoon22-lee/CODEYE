// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import sectioned from '../../examples/report.json';
import { parseAnalysisReport, type AnalysisReport } from './analysisReport';
import { ReportDocument } from './ReportPanel';
import { ReportCalls } from './ReportParts';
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

// TC-1401: a graded revision counts and shows only the model calls it sent; the run records name a
// call never sent as not sent.
describe('only sent calls are calls', () => {
  it('counts the calls sent in the state table and names the records never sent', () => {
    const doc = noModelDoc();
    const records = doc.coverage.review_calls.length;
    const container = overview(parsed(doc));
    const fold = screen.getByText(t.reading.operations).closest('details')!;
    fold.open = true; fireEvent(fold, new Event('toggle'));
    const text = container.textContent!;
    expect(text).toContain(t.sections.countLabels['code_review.calls'] + ' 0');
    expect(text).not.toContain(t.sections.countLabels['code_review.calls'] + ' ' + records);
    cleanup();
    const { container: calls } = render(<ReportCalls report={parsed(doc)} />);
    expect(calls.querySelectorAll('li')).toHaveLength(records);
    for (const li of calls.querySelectorAll('li')) expect(li.textContent!.startsWith(t.callNotSent + ' · ')).toBe(true);
  });
  it('counts the calls sent of a review that ran', () => {
    const doc = structuredClone(sectioned) as Doc;
    doc.demo = false;
    doc.coverage.review_calls[0].request_sha256 = '';
    const report = parsed(doc);
    const { container } = render(<ReportDocument report={report} />);
    fireEvent.click(screen.getByRole('tab', { name: t.sections.titles.code_review }));
    const body = container.querySelector('#report-section-code_review')!;
    expect(body.textContent).toContain(t.sections.callsLine(doc.coverage.review_calls.length - 1, doc.code_review.accepted_calls));
  });
});

function secretsSection(doc: Doc) {
  const { container } = render(<ReportDocument report={parsed(doc)} />);
  fireEvent.click(screen.getByRole('tab', { name: t.sections.titles.secrets }));
  return container.querySelector('#report-section-secrets')!;
}

// TC-1402: a graded secrets section says what the model input held back only when source went to a
// model; a run without AI says nothing of AI there.
describe('the secrets section and the AI', () => {
  it('says nothing of the model input without a model', () => {
    expect(secretsSection(noModelDoc()).querySelector('[data-model-input]')).toBeNull();
  });
  it('keeps the sentence when source went to a model', () => {
    const doc = structuredClone(sectioned) as Doc;
    doc.demo = false;
    expect(secretsSection(doc).querySelector('[data-model-input]')!.textContent).toBe(t.sections.modelInput[doc.secrets.model_input as 'withheld']);
    cleanup();
    const sent = noModelDoc();
    sent.coverage.review_calls[0].request_sha256 = 'a'.repeat(64);
    expect(secretsSection(sent).querySelector('[data-model-input]')).not.toBeNull();
  });
});

// TC-1403: an empty default list with detections in the reference says where they are.
describe('the secrets detections with only reference ones', () => {
  it('says the reference detections are below', () => {
    const doc = structuredClone(sectioned) as Doc;
    doc.demo = false;
    const id = doc.secrets.detections[0].observation_id;
    doc.observations.find((o: Doc) => o.id === id).reference = 'test_or_example_code';
    doc.summary.areas.secrets = 0;
    doc.summary.areas.reference += 1;
    doc.summary.areas.reference_by_area = { ...doc.summary.areas.reference_by_area, secrets: 1 };
    doc.summary.areas.reference_by_reason = { ...doc.summary.areas.reference_by_reason, test_or_example_code: (doc.summary.areas.reference_by_reason?.test_or_example_code ?? 0) + 1 };
    const text = secretsSection(doc).textContent!;
    expect(text).toContain(t.sections.noSecretsDefault(1));
    expect(text).not.toContain(t.sections.noSecrets);
  });
});

// TC-1404, TC-1405: the AI row of the state table shows the words of the AI section's first line,
// and the scope fold says once that the review did not run.
describe('the AI state of a review that did not run', () => {
  it('shows the first line\'s words in the state table, and the not-performed sentence once', () => {
    const doc = noModelDoc();
    const ov = doc.overview.sections.find((x: Doc) => x.key === 'code_review');
    ov.state = 'partial';
    const container = overview(parsed(doc));
    const fold = screen.getByText(t.reading.operations).closest('details')!;
    fold.open = true; fireEvent(fold, new Event('toggle'));
    const cell = fold.querySelector('[data-ai-not-run-state]');
    expect(cell!.textContent).toBe('– ' + t.reading.aiNoModel);
    const said = container.textContent!.split('AI 검토를 하지 못했습니다.').length - 1;
    expect(said).toBeLessThanOrEqual(1);
  });
});
