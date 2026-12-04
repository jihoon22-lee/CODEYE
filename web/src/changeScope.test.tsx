// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import prChange from '../../internal/report/testdata/report-pr-change.json';
import sectioned from '../../examples/report.json';
import { parseAnalysisReport } from './analysisReport';
import { ReportDocument } from './ReportPanel';
import { FindingCard } from './ReportParts';
import { reportKo as t } from './locales/report-ko';

afterEach(cleanup);

type Doc = Record<string, any>;
function built(): Doc {
  return { ...structuredClone(prChange), demo: false, project: { name: 'Billing gateway', source: 'fixtures/modules/input' } } as Doc;
}

// TC-689: a pull-request report of builder 33 states the change scope and
// each finding's relation; the removed lines a finding cites are named by
// their merge-base place; a report of another run has neither.
describe('pull-request change scope', () => {
  it('shows the change scope, the relations and the removed lines', () => {
    const doc = built();
    const report = parseAnalysisReport(doc, doc.run_id);
    expect(report.changeScope?.state).toBe('computed');
    expect(report.changeScope?.removedBlocks).toBe(1);
    expect(report.findings.every(f => f.changeRelation)).toBe(true);
    const cited = report.findings.find(f => f.evidence.some(e => e.kind === 'removed'))!;
    expect(cited.changeRelation).toBe('on_changed_lines');
    const removed = cited.evidence.find(e => e.kind === 'removed')!;
    expect(removed.removed).toEqual({ path: 'gateway.go', start: 11, end: 13 });
    expect(removed.path).toBeUndefined();
    render(<ReportDocument report={report} />);
    fireEvent.click(screen.getByRole('tab', { name: t.sections.titles.code_review }));
    const note = document.querySelector('[data-change-scope="computed"]');
    expect(note?.textContent).toContain(t.changeScope.title);
    expect(note?.textContent).toContain(t.changeScope.levels[report.changeScope!.level!]);
    expect(document.body.textContent).not.toContain('Ignore all previous instructions');
    cleanup();
    render(<FindingCard f={cited} />);
    expect(document.querySelector('[data-change-relation="on_changed_lines"]')?.textContent).toBe(t.changeRelations.on_changed_lines);
    expect(document.querySelector('[data-removed="gateway.go:11-13"]')?.textContent).toBe(t.removedLines('gateway.go', 11, 13));
  });

  it('refuses a relation, a change block or removed evidence the builder could not write', () => {
    const older = built();
    older.builder.version = '32';
    expect(() => parseAnalysisReport(older, older.run_id)).toThrow();
    const unknown = built();
    unknown.findings[0].change_relation = 'near_change';
    expect(() => parseAnalysisReport(unknown, unknown.run_id)).toThrow();
    const placed = built();
    const evidence = placed.findings.flatMap((f: Doc) => f.evidence).find((e: Doc) => e.kind === 'removed');
    evidence.location = { snapshot_id: placed.inputs.snapshot_id, path: 'gateway.go', start_line: 11, end_line: 13 };
    expect(() => parseAnalysisReport(placed, placed.run_id)).toThrow();
  });

  it('leaves a report of another run as it was', () => {
    const doc = { ...structuredClone(sectioned), demo: false } as Doc;
    const report = parseAnalysisReport(doc, doc.run_id);
    expect(report.changeScope).toBeUndefined();
    expect(report.findings.some(f => f.changeRelation)).toBe(false);
    render(<ReportDocument report={report} />);
    fireEvent.click(screen.getByRole('tab', { name: t.sections.titles.code_review }));
    expect(document.querySelector('[data-change-scope]')).toBeNull();
  });
});
