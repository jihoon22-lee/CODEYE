// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import sectioned from '../../examples/report.json';
import { parseAnalysisReport } from './analysisReport';
import { ReportDocument } from './ReportPanel';
import { reportKo as t } from './locales/report-ko';

afterEach(cleanup);

function shown() {
  const doc = structuredClone(sectioned) as Record<string, any>;
  doc.demo = false;
  return parseAnalysisReport(doc, doc.run_id);
}

describe('overview result summary', () => {
  it('counts the findings by severity from the structured findings and keeps refuted ones apart', () => {
    const report = shown();
    render(<ReportDocument report={report} />);
    const facts = screen.getByLabelText(t.keyFacts.label);
    const open = report.findings.filter(f => f.validation !== 'refuted').length;
    expect(within(facts).getByText(t.keyFacts.findings).nextElementSibling?.textContent).toBe(String(open));
    expect(within(facts).getByText(t.keyFacts.refuted).nextElementSibling?.textContent).toBe(String(report.findings.length - open));
    expect(within(facts).getByText(t.keyFacts.gaps).nextElementSibling?.textContent).toBe(String(report.sections!.gaps.length));
  });

  it('lists every finding, refuted ones included, and a row opens the finding in its section', () => {
    const report = shown();
    render(<ReportDocument report={report} />);
    const list = screen.getByLabelText(t.keyFacts.index(report.findings.filter(f => f.validation !== 'refuted').length, report.findings.filter(f => f.validation === 'refuted').length));
    expect(within(list).getAllByRole('listitem')).toHaveLength(report.findings.length);
    const refuted = report.findings.find(f => f.validation === 'refuted')!;
    fireEvent.click(within(list).getByRole('button', { name: refuted.displayTitle ?? refuted.title }));
    expect(screen.getByRole('tab', { name: t.sections.titles.code_review }).getAttribute('aria-selected')).toBe('true');
  });
});
