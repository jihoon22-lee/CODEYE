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

  // A folded finding keeps its own relation; the finding that stays has the
  // strongest and names the folded finding whose place gave it.
  it('shows the relation a folded finding gave and checks it', () => {
    function folded(relation: string, from?: string): Doc {
      const doc = built();
      const f = doc.findings.find((x: Doc) => x.id === 'review_investigate_1');
      f.merged_findings = [{ id: 'review_s001_investigate_1', task_key: 'review.investigate.s001', title: '같은 결함', condition: '조건', impact: '영향', severity: 'medium',
        evidence: [{ id: 'e1', kind: 'code', location: { snapshot_id: doc.inputs.snapshot_id, path: 'gateway.go', start_line: 10, end_line: 11 }, blob_sha256: 'a'.repeat(64) }],
        counterevidence_ids: [], change_relation: relation }];
      if (from) f.change_relation_from = from;
      return doc;
    }
    const doc = folded('on_changed_lines', 'review_s001_investigate_1');
    const f = parseAnalysisReport(doc, doc.run_id).findings.find(x => x.id === 'review_investigate_1')!;
    expect(f.changeRelationFrom).toBe('review_s001_investigate_1');
    expect(f.merged?.[0].changeRelation).toBe('on_changed_lines');
    render(<FindingCard f={f} />);
    expect(document.querySelector('[data-change-relation-from="review_s001_investigate_1"]')?.textContent)
      .toBe(`${t.changeRelations.on_changed_lines} · ${t.changeRelationFrom('review_s001_investigate_1')}`);
    for (const bad of [folded('on_changed_lines', 'review_s009_investigate_1'), folded('in_changed_file', 'review_s001_investigate_1'), folded('')]) {
      if (bad.findings[1].merged_findings[0].change_relation === '') delete bad.findings[1].merged_findings[0].change_relation;
      expect(() => parseAnalysisReport(bad, bad.run_id)).toThrow();
    }
  });

  it('names the reason removed lines were withheld', () => {
    const doc = built();
    doc.pull_request.change.limitations = ['removed_lines_withheld:high_entropy'];
    const report = parseAnalysisReport(doc, doc.run_id);
    expect(report.changeScope?.limitations).toEqual(['removed_lines_withheld:high_entropy']);
    render(<ReportDocument report={report} />);
    fireEvent.click(screen.getByRole('tab', { name: t.sections.titles.code_review }));
    expect(document.querySelector('[data-change-scope="computed"]')?.textContent).toContain('(high_entropy)');
  });

  // TC-807: the merge-base secrets scan (A116) shows as counts in the change
  // scope, the flagged files by base path and rule, and why files were not
  // scanned by label; a report without it shows none.
  it('shows the merge-base secrets scan as counts', () => {
    const doc = built();
    expect(parseAnalysisReport(doc, doc.run_id).changeScope?.baseScan).toEqual({ files: 1, clean: 1, flagged: 0, findings: 0, notScanned: 0, reasons: [], flaggedFiles: [] });
    doc.pull_request.change.base_scan = { analyzer: 'gitleaks', files: 4, clean: 1, flagged: 2, findings: 3, not_scanned: 1, not_scanned_reasons: ['time_budget'],
      flagged_files: [{ path: 'config/client.go', rules: ['sidekiq-secret'] }] };
    doc.pull_request.change.limitations = ['removed_lines_withheld:base_not_scanned', 'removed_lines_withheld:base_secret'];
    const report = parseAnalysisReport(doc, doc.run_id);
    render(<ReportDocument report={report} />);
    fireEvent.click(screen.getByRole('tab', { name: t.sections.titles.code_review }));
    const note = document.querySelector('[data-change-scope="computed"]')?.textContent ?? '';
    expect(note).toContain(t.changeScope.baseScan(4, 1, 2, 3, 1));
    expect(note).toContain(t.changeScope.baseNotScanned(t.changeScope.baseReasons.time_budget!));
    expect(note).not.toContain('time_budget');
    expect(note).toContain(t.changeScope.baseFlagged(t.changeScope.baseFlaggedFile('config/client.go', 'sidekiq-secret')));
    expect(note).toContain(t.changeScope.baseFlaggedMore(1));
    expect(note).toContain('(base_secret)');
    cleanup();
    delete doc.pull_request.change.base_scan;
    const without = parseAnalysisReport(doc, doc.run_id);
    expect(without.changeScope?.baseScan).toBeUndefined();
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
