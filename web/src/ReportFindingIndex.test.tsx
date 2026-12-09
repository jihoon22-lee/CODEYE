// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import sectioned from '../../examples/report.json';
import { parseAnalysisReport } from './analysisReport';
import { ReportDocument } from './ReportPanel';
import { reportKo as t } from './locales/report-ko';
import { reportActionsKo as a } from './locales/report-actions-ko';
import { ko } from './locales/ko';
import { inView } from './test-utils';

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

describe('the overview folds its guidance and keeps its limits in view', () => {
  it('shows the gap count and the limits line with its count; the sentences, the reading guide and the export notes are folded or linked', () => {
    const report = shown();
    expect(report.sections!.gaps.length).toBeGreaterThan(0);
    render(<ReportDocument report={report} />);
    const facts = screen.getByLabelText(t.keyFacts.label);
    const gaps = within(facts).getByText(t.keyFacts.gaps).parentElement!;
    expect(gaps.classList.contains('kf-warn')).toBe(true);
    expect(inView(gaps)).toBe(true);
    const note = document.querySelector('.report-coverage-note')!;
    const summary = note.querySelector('summary')!;
    expect(inView(summary)).toBe(true);
    const sentences = note.querySelector('details > p')!;
    expect(summary.textContent).toContain(a.coverageLead);
    expect(summary.querySelector('.rcn-count')!.textContent).toMatch(/^\d+건$/);
    expect(sentences.textContent!.startsWith(summary.querySelector('.rcn-first')!.textContent!)).toBe(true);
    expect(inView(sentences)).toBe(false);
    // The link to the table of what each part did stays beside the line.
    expect(inView(within(note as HTMLElement).getByRole('button', { name: a.coverageLink }))).toBe(true);
    // The reading guide is in the written guide behind the help link, not on the overview.
    expect(screen.queryByText(t.readingGuide)).toBeNull();
    for (const link of screen.getAllByRole('link', { name: ko.help.label })) expect(link.getAttribute('href')).toBe(ko.help.report);
    // Every finding is a row in view, refuted ones included.
    const list = document.querySelector('.report-finding-index')!;
    for (const row of list.querySelectorAll('li')) expect(inView(row)).toBe(true);
  });
});
