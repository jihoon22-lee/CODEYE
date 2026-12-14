// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, render, screen } from '@testing-library/react';
import outputs from '../../internal/report/testdata/opening-outputs.json';
import sectioned from '../../examples/report.json';
import withSlices from '../../examples/report-slices.json';
import pullRequest from '../../examples/report-pull-request.json';
import { parseAnalysisReport, type AnalysisReport } from './analysisReport';
import { ReportDocument } from './ReportPanel';
import { actionPlan } from './reportActions';
import { ReportActions, ReportCoverageNote } from './ReportActions';
import { readingSummary } from './reportGroups';
import { reportKo as t } from './locales/report-ko';
import { reportActionsKo as a } from './locales/report-actions-ko';
import { codeLabels } from './locales/codeLabels';

afterEach(cleanup);

// The three outputs of one report show the opening the builder stored
// (overview.opening): internal/report/render_opening_test.go records what the
// Markdown and the HTML show of each example in opening-outputs.json, and
// this screen must show the same items, in the same order, with the same
// numbers and words.
type Doc = Record<string, any>;
const docs: Record<string, Doc> = { 'report.json': sectioned, 'report-slices.json': withSlices, 'report-pull-request.json': pullRequest };
type Output = { actions: string[]; candidates: string[]; secondary: string[]; mismatches: number[]; lead: string; notes: string[]; coverage: string; notices: string[] };
const expected = outputs as Record<string, Output>;

function example(name: string): Doc {
  const doc = structuredClone(docs[name]);
  doc.demo = false;
  doc.project = { name: 'Billing gateway', source: 'fixtures/modules/input' };
  return doc;
}

// earlier is an example as builder 28 published it: no stored opening. The
// structured fields the screen decides from are the same as in the builder-28
// copies (internal/report/testdata/builder28); only the builder's sentences
// differ, and the opening does not read them.
function earlier(name: string): Doc {
  const doc = example(name);
  doc.builder.version = '28';
  delete doc.overview.opening;
  return doc;
}

// atBuilder35 is an example as builder 35 published it: the stored opening of the AI review, with
// its review reason note, and no grades.
function atBuilder35(name: string): Doc {
  const doc = example(name);
  doc.builder.version = '35';
  delete doc.summary.areas;
  for (const row of [...doc.findings, ...doc.observations]) { delete row.reference; delete row.raw_confidence; }
  if (doc.secrets) { delete doc.secrets.not_scanned_files; delete doc.secrets.withheld_detections; }
  doc.overview.opening.notes.push({ code: 'review_reason', reason: doc.coverage.ai_review.reason });
  return doc;
}

function parsed(doc: Doc): AnalysisReport {
  return parseAnalysisReport(doc, doc.run_id);
}

function overviewOf(report: AnalysisReport) {
  render(<ReportDocument report={report} />);
  return screen.getByRole('tabpanel', { name: t.sections.overview });
}

const text = (el: Element | null) => (el?.textContent ?? '').replace(/\s+/g, ' ').trim();

describe('the stored overview opening', () => {
  it('covers every example the exports record', () => {
    expect(Object.keys(expected).sort()).toEqual(Object.keys(docs).sort());
  });

  it.each(Object.keys(docs))('%s shows what the Markdown and the HTML show', name => {
    const want = expected[name];
    const report = parsed(example(name));
    const opening = report.sections!.opening!;
    expect(opening).not.toBeNull();
    const plan = actionPlan(report, report.sections!);
    expect(plan.stored).toBe(true);
    expect(plan.actions.map(f => f.id)).toEqual(want.actions);
    expect(plan.candidates.map(f => f.id)).toEqual(want.candidates);
    expect(plan.secondary.map(f => f.id)).toEqual(want.secondary);
    expect(plan.mismatches.map(m => m.index)).toEqual(want.mismatches);

    const overview = overviewOf(report);
    const actions = overview.querySelector('.report-actions')!;
    expect(actions.getAttribute('data-opening')).toBe('stored');
    expect(text(actions.querySelector('.report-actions-lead'))).toBe(want.lead);
    expect([...actions.querySelectorAll('.report-actions-note')].map(text)).toEqual(want.notes);
    const cards = [...actions.querySelectorAll('[data-finding-card]')].map(el => el.getAttribute('data-finding-card'));
    expect(cards).toEqual(want.actions);
    const notices = [...actions.querySelectorAll('.report-ranked-actions > li')].slice(cards.length).map(text);
    expect(notices).toEqual(want.notices);
    const coverage = overview.querySelector('.report-coverage-note');
    if (want.coverage) {
      // The full text opens from one visible line; the exports show the same sentences.
      expect(text(coverage!.querySelector('summary strong'))).toBe(a.coverageLead);
      expect(text(coverage!.querySelector('details p'))).toBe(want.coverage);
      expect(text(coverage!.querySelector('button'))).toBe(a.coverageLink);
    }
    else expect(coverage).toBeNull();
    // The overview's reading row counts the same cards; a graded revision's rows are the area counts.
    const row = readingSummary(report).find(x => x.section === 'code_review' && x.label === t.reading.codeOutcome);
    if (want.actions.length > 0 && !report.areas) expect(row?.count).toBe(String(want.actions.length));
  });

  it('takes out what a person judged since publication without reordering the rest', () => {
    const report = parsed(example('report-slices.json'));
    const stored = report.sections!.opening!;
    const judged = stored.candidates[1];
    const plan = actionPlan(report, report.sections!, f => f.id === judged);
    expect(plan.candidates.map(f => f.id)).toEqual(stored.candidates.filter(id => id !== judged));
    expect(plan.opening).toBe(stored);
  });

  it('says so when people judged every card instead of reading the list as empty', () => {
    const report = parsed(example('report.json'));
    const plan = actionPlan(report, report.sections!, () => true);
    expect(plan.actions).toEqual([]);
    expect(plan.judged).toBe(report.sections!.opening!.actions.length);
  });

  it('derives the opening of an earlier builder and never reads one from it', () => {
    const doc = example('report.json');
    doc.builder.version = '28';
    const report = parsed(doc);
    expect(report.sections!.opening).toBeNull();
    const plan = actionPlan(report, report.sections!);
    expect(plan.stored).toBe(false);
    // The rules before builder 36: the AI items only.
    expect(plan.actions.map(f => f.id)).toEqual(['review_interpret_1']);
    const overview = overviewOf(report);
    expect(overview.querySelector('.report-actions')!.getAttribute('data-opening')).toBe('derived');
  });

  it('decides the opening of a builder-28 revision again when people judged every card, as the screen did', () => {
    const report = parsed(earlier('report.json'));
    const sections = report.sections!;
    const before = actionPlan(report, sections);
    expect(before.stored).toBe(false);
    expect(before.actions.map(f => f.id)).toEqual(['review_interpret_1']);
    const plan = actionPlan(report, sections, f => f.id === 'review_interpret_1');
    // The earlier screen chose without the judged card: no "all judged" line,
    // the lead of a review that found none or had no evidence, and the
    // overview's code count back among the further records.
    expect(plan.judged).toBe(0);
    expect(plan.opening.lead).not.toBe('actions');
    expect(plan.remainingAttention.some(x => x.code === 'actionable_findings' && x.section === 'code_review')).toBe(true);
    render(<ReportActions report={report} sections={sections} plan={plan} sectionKeys={[]} openFinding={() => {}} openComparison={() => {}} openSection={() => {}} />);
    const lead = text(document.querySelector('.report-actions-lead'));
    expect([t.codeReading.none, t.codeReading.noEvidence]).toContain(lead);
    expect(lead).not.toBe(a.allJudged(1));
  });

  it('words a partial review of a builder-28 revision with the earlier sentence', () => {
    const doc = earlier('report-slices.json');
    doc.coverage.ai_review.status = 'partial';
    const report = parsed(doc);
    const plan = actionPlan(report, report.sections!);
    expect(plan.stored).toBe(false);
    render(<ReportCoverageNote plan={plan} openCoverage={() => {}} />);
    const note = text(document.querySelector('.report-coverage-note'));
    expect(note).toContain(a.modelPartial);
    expect(note).not.toContain(a.openingModel.partial);
  });

  it('shows a review reason no label names as its code, and keeps it when a label is taken away', () => {
    const notes = (doc: Doc) => {
      const overview = overviewOf(parsed(doc));
      const found = [...overview.querySelectorAll('.report-actions-note')].map(text);
      cleanup();
      return found;
    };
    const later = atBuilder35('report-pull-request.json');
    const note = later.overview.opening.notes.find((n: { code: string }) => n.code === 'review_reason');
    expect(note).toBeTruthy();
    note.reason = 'review_reason_from_a_later_release';
    expect(notes(later)).toContain('review_reason_from_a_later_release');

    const known = atBuilder35('report-pull-request.json');
    const code: string = known.overview.opening.notes.find((n: { code: string }) => n.code === 'review_reason').reason;
    const saved = { reason: codeLabels.reasons[code], model: codeLabels.model_reasons[code] };
    delete codeLabels.reasons[code];
    delete codeLabels.model_reasons[code];
    try {
      expect(notes(known)).toContain(code);
    } finally {
      if (saved.reason !== undefined) codeLabels.reasons[code] = saved.reason;
      if (saved.model !== undefined) codeLabels.model_reasons[code] = saved.model;
    }
  });

  it('refuses a current revision without an opening or one naming an unknown finding', () => {
    const missing = example('report.json');
    delete missing.overview.opening;
    expect(() => parsed(missing)).toThrow();
    const unknown = example('report.json');
    unknown.overview.opening.actions = ['no_such_finding'];
    expect(() => parsed(unknown)).toThrow();
  });
});

// TC-1248: from builder 36 the stored opening may count the info-severity items it leaves to the
// list below (note actions_info); the screen says so in one line.
describe('the info note of the items to check first', () => {
  it('says how many info-severity items are in the list below', () => {
    const doc = example('report.json');
    const opening = doc.overview.opening;
    const id = opening.actions[0];
    doc.findings.find((f: Doc) => f.id === id).severity = 'info';
    opening.actions = [];
    opening.lead = 'none_found';
    opening.notes = [{ code: 'actions_info', count: 1 }];
    render(<ReportDocument report={parseAnalysisReport(doc, doc.run_id)} />);
    expect(screen.getAllByText(a.infoBelow(1)).length).toBeGreaterThan(0);
  });
});
