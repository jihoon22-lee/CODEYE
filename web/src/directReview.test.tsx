// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, render } from '@testing-library/react';
import direct from '../../examples/report-direct.json';
import sectioned from '../../examples/report.json';
import { parseAnalysisReport } from './analysisReport';
import { ReportDocument } from './ReportPanel';
import { FindingCard } from './ReportParts';
import { reportKo as t } from './locales/report-ko';
import { codeLabels } from './locales/codeLabels';

afterEach(cleanup);

type Doc = Record<string, any>;

function example(source: Doc, edit?: (doc: Doc) => void) {
  const doc = structuredClone(source) as Doc;
  doc.demo = false;
  edit?.(doc);
  return parseAnalysisReport(doc, doc.run_id);
}

// TC-1572 (web): the report screen shows the AI review that read the
// repository: the path that ran, the counts, each review with its outcome,
// time and counts, what the AI read, each finding's recheck, the questions
// and refuting lines of a refuted one, and the three reference labels.
describe('the AI review that read the repository', () => {
  it('shows the path, the reviews and what the AI read', () => {
    const report = example(direct);
    const d = report.sections?.codeReview.direct;
    expect(d?.recheck.candidates).toBe(4);
    const { container } = render(<ReportDocument report={report} />);
    const block = container.querySelector('.report-direct');
    expect(block?.getAttribute('data-review-path')).toBe('direct');
    const text = block?.textContent ?? '';
    for (const want of [
      t.sections.direct.path('direct'),
      t.sections.direct.sessions(2, 2),
      t.sections.direct.recheck(4, 1, 1, 1, 1),
      t.sections.direct.outcome.time_limit,
      t.sections.direct.minutes(2400),
      t.sections.direct.coverageHeading,
      t.sections.direct.coverageLine(1, 1, 12),
    ]) expect(text).toContain(want);
  });

  // TC-1575 (web): no internal words on the card.
  it('shows each finding with its recheck and the reference labels', () => {
    const report = example(direct);
    const { container } = render(<ReportDocument report={report} />);
    // A refuted finding is folded under the refuted results, as before.
    const outcomes = [...container.querySelectorAll('[data-recheck]')].map(e => e.getAttribute('data-recheck'));
    expect(new Set(outcomes)).toEqual(new Set(['supported', 'inconclusive', 'not_rechecked']));
    expect(container.textContent).toContain(t.codeReading.refuted(1));
    // The reference group: the reasons on the first screen and the folds of
    // the finding index carry the recheck labels.
    const reasons = [...container.querySelectorAll('.kf-reference li')].map(e => e.textContent);
    expect(reasons).toContain(`${codeLabels.reference.recheck_refuted} 1`);
    expect(reasons).toContain(`${codeLabels.reference.recheck_inconclusive} 1`);
    for (const code of ['recheck_refuted', 'recheck_inconclusive']) {
      expect(container.querySelector(`.fi-fold[data-fold="${code}"] > summary`)?.textContent).toContain(codeLabels.reference[code]);
    }
    expect(codeLabels.reference.recheck_refuted).toBe('다시 확인: 문제 아님');
    expect(codeLabels.reference.recheck_inconclusive).toBe('다시 확인: 판단 보류');
    expect(codeLabels.reference.recheck_not_done).toBe('다시 확인 못 함');
    const refuted = report.findings.find(f => f.recheck?.outcome === 'refuted')!;
    expect(refuted.reference).toBe('recheck_refuted');
    expect(refuted.recheck?.questions).toEqual(['Where is the file closed?', 'Which caller reaches it?']);
    expect(refuted.recheck?.refuting).toHaveLength(1);
    cleanup();
    const card = render(<FindingCard f={refuted} />).container;
    expect(card.querySelector('[data-recheck]')?.textContent).toBe(t.recheck.outcome.refuted);
    const text = card.textContent ?? '';
    for (const want of [t.recheck.runs(1, 1), t.recheck.sessions(['d01']), t.recheck.questions, 'Which caller reaches it?', t.recheck.refuting, 'bad/bad.go']) expect(text).toContain(want);
    for (const internal of ['candidate', 'slot', 'barrier', 'session profile']) expect(text).not.toContain(internal);
  });

  it('names a product-code finding the recheck did not reach as not rechecked', () => {
    const report = example(direct, doc => {
      // The test-code finding the recheck did not reach, as if it were product code.
      const f = doc.findings.find((x: Doc) => x.recheck?.outcome === 'not_rechecked');
      f.reference = 'recheck_not_done';
      doc.summary.areas.reference_by_reason.test_or_example_code -= 1;
      doc.summary.areas.reference_by_reason.recheck_not_done = 1;
    });
    const { container } = render(<ReportDocument report={report} />);
    expect(container.querySelector('.fi-fold[data-fold="recheck_not_done"] > summary')?.textContent).toContain(codeLabels.reference.recheck_not_done);
  });

  it('keeps the list of reviews when none ended with a result', () => {
    const report = { ...example(direct), aiReview: 'not_performed' };
    const { container } = render(<ReportDocument report={report} />);
    expect(container.querySelector('[data-ai-not-run]')).not.toBeNull();
    expect(container.querySelector('.report-direct')?.textContent).toContain(t.sections.direct.outcome.time_limit);
  });

  it('draws no reviews for a review not requested and counts the files it does not list', () => {
    const notRequested = { ...example(direct), aiReview: 'not_requested' };
    const { container } = render(<ReportDocument report={notRequested} />);
    expect(container.querySelector('.report-direct')).toBeNull();
    cleanup();
    const cut = example(direct, doc => {
      const c = doc.code_review.session_coverage;
      c.not_opened = ['bad/a.go'];
      c.not_opened_files = 3;
      c.files_in_scope += 3;
    });
    const page = render(<ReportDocument report={cut} />).container;
    expect(page.querySelector('[data-not-listed]')?.textContent).toBe(t.sections.direct.notListed(2));
  });

  it('takes a recheck only from builder 40 on and reads a run without the path', () => {
    expect(() => example(direct, doc => { doc.builder.version = '39'; })).toThrow('invalid report');
    const plain = example(sectioned);
    expect(plain.sections?.codeReview.direct).toBeNull();
    const { container } = render(<ReportDocument report={plain} />);
    expect(container.querySelector('.report-direct')).toBeNull();
    expect(container.querySelector('[data-recheck]')).toBeNull();
  });
});
