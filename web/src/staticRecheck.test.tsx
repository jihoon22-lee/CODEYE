// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, render } from '@testing-library/react';
import direct from '../../examples/report-direct-static.json';
import { parseAnalysisReport } from './analysisReport';
import { ReportDocument } from './ReportPanel';
import { StaticRecheckLines } from './ReportParts';
import { reportKo as t } from './locales/report-ko';
import { codeLabels } from './locales/codeLabels';

afterEach(cleanup);

type Doc = Record<string, any>;

function example(edit?: (doc: Doc) => void) {
  const doc = structuredClone(direct) as Doc;
  doc.demo = false;
  edit?.(doc);
  return parseAnalysisReport(doc, doc.run_id);
}

// TC-1570 (web): the static analysis rows a direct run rechecked: the row
// stays or goes to reference by its recheck, says the recheck in one line,
// and the code review section counts them apart from the candidates.
describe('the recheck of static analysis rows', () => {
  it('places the rows and says each recheck', () => {
    const report = example();
    const { container } = render(<ReportDocument report={report} />);
    const reference = container.querySelector('.static-reference');
    const lines = (root: Element | null) => [...(root?.querySelectorAll('[data-recheck-line]') ?? [])].map(e => e.getAttribute('data-recheck-line'));
    expect(lines(reference).sort()).toEqual(['inconclusive', 'refuted']);
    const all = lines(container);
    expect(all.filter(x => x === 'supported')).toHaveLength(1);
    const s = report.sections?.codeReview.direct?.static;
    expect(s?.rows).toBe(4);
    expect(container.querySelector('[data-static-recheck]')?.textContent).toBe(t.sections.direct.static(4, 1, 1, 1, 1));
    const reasons = [...container.querySelectorAll('.kf-reference li')].map(e => e.textContent);
    expect(reasons).toContain(`${codeLabels.reference.recheck_refuted} 1`);
  });

  it('shows the questions, the cited lines and a cut investigation', () => {
    const report = example();
    const refuted = report.findings.find(f => f.recheck?.outcome === 'refuted' && f.recheck.sessions.length === 0)!;
    const card = render(<StaticRecheckLines f={refuted} />).container;
    expect(card.textContent).toContain(t.recheck.questions);
    expect(card.textContent).toContain(t.recheck.refuting);
    cleanup();
    const cut = report.findings.find(f => f.recheck?.investigationCut)!;
    expect(render(<StaticRecheckLines f={cut} />).container.textContent).toContain(t.recheck.cut);
  });

  it('takes the static parts only from builder 41 on', () => {
    expect(() => example(doc => { doc.builder.version = '40'; })).toThrow('invalid report');
  });
});

// A path no record named: from builder 41 the setting and reason are absent
// together, and the screen says the path alone.
describe('a review path no record named', () => {
  it('reads the path without a setting and refuses half of one', () => {
    const report = example(doc => { delete doc.code_review.review_path.setting; delete doc.code_review.review_path.reason; });
    expect(report.sections?.codeReview.direct?.path).toEqual({ setting: '', path: 'direct', reason: '' });
    expect(() => example(doc => { delete doc.code_review.review_path.reason; })).toThrow('invalid report');
  });
});
