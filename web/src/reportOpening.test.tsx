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
import { readingSummary } from './reportGroups';
import { reportKo as t } from './locales/report-ko';
import { reportActionsKo as a } from './locales/report-actions-ko';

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
    if (want.coverage) expect(text(coverage)).toBe(`${a.coverageLead} ${want.coverage} ${a.coverageLink}`);
    else expect(coverage).toBeNull();
    // The overview's reading row counts the same cards.
    const row = readingSummary(report).find(x => x.section === 'code_review' && x.label === t.reading.codeOutcome);
    if (want.actions.length > 0) expect(row?.count).toBe(String(want.actions.length));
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
    expect(plan.actions.map(f => f.id)).toEqual(expected['report.json'].actions);
    const overview = overviewOf(report);
    expect(overview.querySelector('.report-actions')!.getAttribute('data-opening')).toBe('derived');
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
