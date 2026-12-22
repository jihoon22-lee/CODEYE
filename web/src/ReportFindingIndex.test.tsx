// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import sectioned from '../../examples/report.json';
import { AREAS, parseAnalysisReport } from './analysisReport';
import { codeLabels } from './locales/codeLabels';
import { ReportDocument } from './ReportPanel';
import { reportKo as t } from './locales/report-ko';
import { reportActionsKo as a } from './locales/report-actions-ko';
import { ko } from './locales/ko';
import { inView } from './test-utils';

afterEach(cleanup);

function shown(edit?: (doc: Record<string, any>) => void) {
  const doc = structuredClone(sectioned) as Record<string, any>;
  doc.demo = false;
  edit?.(doc);
  return parseAnalysisReport(doc, doc.run_id);
}

// TC-1250: from builder 36 the numbers beside the title are the stored area counts and the gaps; the
// reference count is one folded line with its reasons; the list opens with the default list, folds
// the reference findings by reason, and keeps every finding as a row. The AI mark is on AI items only.
describe('overview result summary', () => {
  it('shows the stored area counts and folds the reference count with its reasons', () => {
    const report = shown();
    const areas = report.areas!;
    expect(areas).toBeDefined();
    render(<ReportDocument report={report} />);
    const facts = screen.getByLabelText(t.keyFacts.label);
    for (const area of AREAS) {
      expect(within(facts).getByText(codeLabels.areas[area]).nextElementSibling?.textContent).toBe(String(areas[area]));
    }
    expect(within(facts).getByText(t.keyFacts.gaps).nextElementSibling?.textContent).toBe(String(report.sections!.gaps.length));
    const reference = document.querySelector('.kf-reference')!;
    expect(reference.querySelector('summary')!.textContent).toBe(`${codeLabels.areas.reference} ${areas.reference}`);
    expect(inView(reference.querySelector('summary')!)).toBe(true);
    for (const li of reference.querySelectorAll('li')) expect(inView(li)).toBe(false);
  });

  it('lists the default list, folds the reference findings by reason, and a row opens the finding in its section', () => {
    const report = shown();
    render(<ReportDocument report={report} />);
    const shownRows = report.findings.filter(f => !f.reference);
    const list = screen.getByLabelText(t.keyFacts.indexDefault(shownRows.length));
    expect(within(list).getAllByRole('listitem')).toHaveLength(report.findings.length);
    const visible = [...list.querySelectorAll('li')].filter(inView);
    expect(visible).toHaveLength(shownRows.length);
    const ai = new Set(report.sections!.codeReview.findings);
    for (const f of report.findings) {
      const row = within(list).getByRole('button', { name: f.displayTitle ?? f.title }).closest('li')!;
      expect(row.querySelector('.fi-ai') !== null).toBe(ai.has(f.id));
    }
    const folded = report.findings.find(f => f.reference)!;
    expect(list.querySelector(`details[data-fold="${folded.reference}"] summary`)!.textContent)
      .toBe(t.keyFacts.referenceReason(codeLabels.reference[folded.reference!], 1));
    fireEvent.click(within(list).getByRole('button', { name: folded.displayTitle ?? folded.title }));
    expect(screen.getByRole('tab', { name: t.sections.titles.code_review }).getAttribute('aria-selected')).toBe('true');
  });

  it('shows an earlier revision with its own counts and every finding in one list', () => {
    const report = shown(doc => { doc.builder.version = '35'; });
    expect(report.areas).toBeUndefined();
    render(<ReportDocument report={report} />);
    const facts = screen.getByLabelText(t.keyFacts.label);
    const open = report.findings.filter(f => f.validation !== 'refuted').length;
    expect(within(facts).getByText(t.keyFacts.findings).nextElementSibling?.textContent).toBe(String(open));
    expect(within(facts).getByText(t.keyFacts.refuted).nextElementSibling?.textContent).toBe(String(report.findings.length - open));
    const list = screen.getByLabelText(t.keyFacts.index(open, report.findings.length - open));
    for (const row of list.querySelectorAll('li')) expect(inView(row)).toBe(true);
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
    for (const link of screen.getAllByRole('link', { name: ko.help.label })) expect(link.getAttribute('href')).toBe(ko.help.earlierReport);
    // Every finding on the default list is a row in view.
    const list = document.querySelector('.report-finding-index')!;
    expect([...list.querySelectorAll('li')].filter(inView)).toHaveLength(report.findings.filter(f => !f.reference).length);
  });
});

// TC-1251: a report in a file the snapshot withholds for its name is a row of the secrets table (rule
// and place, marked outside the snapshot, never a value); the files no scan read are one line with
// their count and paths. A revision before builder 36 cannot hold either.
describe('files withheld for a secret-like name', () => {
  const withheld = (doc: Record<string, any>) => {
    doc.secrets.withheld_detections = [{ task_key: doc.secrets.task_keys[0], path: 'app/.env', rule_id: 'generic-api-key', start_line: 2, end_line: 2 }];
    doc.secrets.not_scanned_files = ['.ssh', 'deploy/id.pem'];
  };

  it('lists the reports as detections and the files no scan read in one line', () => {
    const report = shown(withheld);
    expect(report.sections!.secrets.withheld).toEqual([{ rule: 'generic-api-key', place: 'app/.env:2' }]);
    const { container } = render(<ReportDocument report={report} />);
    if (report.project) fireEvent.click(within(container).getByRole('tab', { name: t.sections.titles.secrets }));
    const section = container.querySelector('#report-section-secrets') as HTMLElement;
    const row = section.querySelector('[data-withheld]')!;
    expect(row.textContent).toBe(`app/.env:2 ${t.keyFacts.withheldFile}`);
    expect(row.closest('tr')!.textContent).toContain('generic-api-key');
    expect(section.querySelector('[data-secrets-not-scanned="2"]')!.textContent).toBe(t.keyFacts.secretsNotScanned(2, '.ssh, deploy/id.pem'));
  });

  it('ignores them on a revision before builder 36', () => {
    const report = shown((doc) => { withheld(doc); doc.builder.version = '35'; });
    expect(report.sections!.secrets.withheld).toEqual([]);
    expect(report.sections!.secrets.notScannedFiles).toEqual([]);
  });
});

// TC-1256: tool results with the same analyzer, rule and message are one row of the default list; the
// heading counts the results and the rows, and the row folds every place, each opening its finding.
describe('repeated tool results', () => {
  it('shows them as one row with their places folded', () => {
    const report = shown();
    const ai = new Set(report.sections!.codeReview.findings);
    const tool = report.findings.find(f => !ai.has(f.id) && !f.reference && f.observations.length > 0 && f.places?.length)!;
    const copies = [1, 2].map(n => ({ ...tool, id: `${tool.id}_${n}`, places: [{ ...tool.places![0], start: tool.places![0].start + 100 * n }] }));
    report.findings.push(...copies);
    const results = report.findings.filter(f => !f.reference && !['false_positive', 'suppressed', 'accepted_risk', 'fixed_by_user'].includes(f.disposition)).length;
    render(<ReportDocument report={report} />);
    const list = document.querySelector('.report-finding-index')!;
    const rows = list.querySelectorAll(':scope > ul > li');
    expect(list.querySelector('h6')!.textContent).toBe(t.keyFacts.indexDefaultRows(results, rows.length));
    expect(rows.length).toBe(results - 2);
    const places = list.querySelector('.fi-places')!;
    expect(places.querySelector('summary')!.textContent).toBe(t.keyFacts.indexPlaces(3));
    expect(places.querySelectorAll('li')).toHaveLength(3);
  });
});
