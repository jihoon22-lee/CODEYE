// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, render } from '@testing-library/react';
import sectioned from '../../examples/report.json';
import { parseAnalysisReport } from './analysisReport';
import { FindingSourceLink } from './ReportParts';
import { codeLabels } from './locales/codeLabels';

afterEach(cleanup);

type Doc = Record<string, any>;

function example(edit?: (doc: Doc) => void) {
  const doc = structuredClone(sectioned) as Doc;
  doc.demo = false;
  edit?.(doc);
  return parseAnalysisReport(doc, doc.run_id);
}

// TC-453 (web): a finding's cited range without stored text states why,
// as the Markdown and HTML do.
describe('a citation without stored text', () => {
  it('shows the reason the report records', () => {
    const report = example();
    const finding = report.findings.find(f => f.id === 'review_interpret_1')!;
    const missing = finding.evidence.find(e => e.omitted)!;
    expect(missing.omitted).toBe('excerpt_not_stored');
    expect(missing.excerpt).toBeNull();
    const { container } = render(<FindingSourceLink evidence={missing} />);
    expect(container.querySelector('.report-source-omitted')?.textContent).toBe(codeLabels.reasons.excerpt_not_stored);
  });

  it('reads a revision without reasons as not stored', () => {
    const older = example(doc => {
      doc.builder.version = '27';
      for (const f of doc.findings) for (const e of f.evidence) delete e.excerpt_omitted;
    });
    const evidence = older.findings.find(f => f.id === 'review_interpret_1')!.evidence;
    expect(evidence.some(e => e.omitted === 'excerpt_not_stored')).toBe(true);
    // Evidence with stored text or without a location claims nothing.
    for (const e of evidence) if (e.excerpt || !e.path) expect(e.omitted).toBeUndefined();
  });

  it('names every reason in the shared catalog', () => {
    for (const code of ['excerpt_not_stored', 'excerpt_secret_withheld', 'excerpt_report_budget', 'review_evidence_excerpt_missing']) {
      expect(codeLabels.reasons[code]).toBeTruthy();
    }
  });
});
