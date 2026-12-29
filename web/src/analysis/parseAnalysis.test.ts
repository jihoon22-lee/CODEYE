import { describe, expect, it } from 'vitest';
import assessed from '../../../examples/report-assessment.json';
import example from '../../../examples/report-stages.json';
import continuedExample from '../../../examples/report-stages-continued.json';
import pullExample from '../../../examples/report-stages-pull-request.json';
import earlier from '../../../examples/report.json';
import { parseAnalysisReport } from '../analysisReport';
import { storedReport } from '../test-utils';
import { PROBLEM_ITEMS, STAGE_IDS, firstBy, nothingLookedAt, problemIndex, problemPlace } from './model';
import { reportOfTools, reportWithRelatedQuestion, reportWithoutProblems, stagedReport } from './testReports';

/* eslint-disable @typescript-eslint/no-explicit-any */
const parse = (d: any) => parseAnalysisReport(d, d.run_id);

describe('assessment report', () => {
  it('preserves the same issue, controlled trial and opposing views', () => {
    const a = parse(stagedReport(assessed)).analysis!;
    const x = a.assessment!;
    expect(x.phases.map(p => p.status)).toEqual(['done', 'done', 'done', 'done', 'partial', 'done']);
    expect(x.actions).toEqual(a.priorities.map(p => p.finding));
    const row = problemIndex(a).cases.get(x.actions[0]!)!;
    expect(row.dissent.map(n => n.result)).toEqual(['clear', 'problem']);
    expect(row.trials[0]).toMatchObject({ controlActual: '승인되어 5권이 됨', actual: '승인되어 6권으로 늘어남' });
    expect(parse(stagedReport(example)).analysis?.assessment).toBeUndefined();
  });

  it('resolves a question and a confirmed observation without weakening either decision', () => {
    const d = reportWithRelatedQuestion(assessed);
    const parsed = parse(d).analysis!;
    const index = problemIndex(parsed);
    const question = 'problem_branch-delay', conclusion = 'problem_extend-closed';
    expect(index.counterparts.get(question)).toBe(conclusion);
    expect(index.counterparts.get(conclusion)).toBe(question);
    expect(index.cases.get(conclusion)?.relatedFinding).toBeUndefined();
    expect(parsed.assessment?.cases.length).toBe(3);
    for (const invalid of ['', 'problem_missing', question, 'problem_loan-limit']) {
      const changed = reportWithRelatedQuestion(assessed);
      changed.analysis.assessment.cases[1].related_finding_id = invalid;
      expect(() => parse(changed)).toThrow();
    }
    const legacy = reportWithRelatedQuestion(assessed);
    legacy.builder.version = '48';
    expect(() => parse(legacy)).toThrow();
    delete legacy.analysis.assessment.cases[1].related_finding_id;
    expect(problemIndex(parse(legacy).analysis!).counterparts.size).toBe(0);
    d.analysis.assessment.cases[2].related_finding_id = question;
    expect(() => parse(d)).toThrow();
  });

  it('rejects a different decision, missing high impact, conflicting evidence and unobserved reproduction', () => {
    const edits: ((x: any) => void)[] = [
      x => { x.actions.reverse(); }, x => { x.investigate = []; }, x => { x.cases.pop(); },
      x => { x.revision.report_version = 'other'; }, x => { x.phases[0].status = 'not_done'; },
      x => { x.cases[0].text.severity = 'low'; }, x => { x.cases[0].text.evidence_id = x.cases[1].text.evidence_id; },
      x => { x.cases[0].dissent.pop(); }, x => { x.cases[0].trials[0].normal = 'C3'; },
      x => { delete x.cases[0].trials[0].control_actual; }, x => { x.cases[0].trials = []; },
    ];
    for (const edit of edits) {
      const d = stagedReport(assessed);
      edit(d.analysis.assessment);
      expect(() => parse(d), String(edit)).toThrow();
    }
    const d = stagedReport(assessed);
    delete d.analysis.assessment;
    expect(() => parse(d)).toThrow();
  });
});

describe('report.analysis of a staged run', () => {
  it('indexes problems and their first references just like a direct lookup', () => {
    for (const raw of [example, pullExample, continuedExample]) {
      const report = parse(stagedReport(raw));
      const a = report.analysis!;
      const index = problemIndex(a);
      for (const f of report.findings) {
        expect(index.placeOf(f.id)).toEqual(problemPlace(a, f.id));
        expect(index.promiseByFinding.get(f.id)).toBe(a.promises.find(p => p.findings.includes(f.id)));
      }
      for (const x of a.checklist) expect(index.checklist.get(x.id)).toBe(x);
      for (const x of a.promises) expect(index.promises.get(x.id)).toBe(x);
    }
    const rows = [{ id: 'one' }, { id: 'one' }];
    expect(firstBy(rows, row => row.id).get('one')).toBe(rows[0]);
  });

  it('reads the thirteen stages in order, the six items and the lists of the example', () => {
    const a = parse(stagedReport(example)).analysis!;
    expect(a.stages.map(s => s.id)).toEqual([...STAGE_IDS]);
    expect(a.stages.map(s => s.order)).toEqual(STAGE_IDS.map((_, i) => i + 1));
    expect(a.results.error.findings).toEqual(example.analysis.results.error.finding_ids);
    expect(a.results.implementation).toMatchObject({ count: 7, works: 2, broken: 5, unchecked: 0 });
    expect(a.checklist).toHaveLength(example.analysis.checklist.length);
    expect(a.commands).toHaveLength(example.analysis.commands.length);
    expect(a.promises.map(p => p.result)).toEqual(example.analysis.promises.map(p => p.result));
  });

  it('reads the results of the tests the platform ran, which no profile without test tasks has', () => {
    const d = stagedReport(example);
    expect(parse(d).testResults).toMatchObject({ status: 'failed', tasks: [{ key: 'test.python', result: 'failed', cases: { passed: 13, failed: 1, skipped: 1 } }] });
    expect(parse(reportWithoutProblems(example)).testResults).toMatchObject({ status: 'passed' });
    expect(() => parse({ ...d, inputs: { ...d.inputs, profile: 'deep-review' } })).toThrow(TypeError);
  });

  it('reads a report without problems, one of the tools alone and one no stage left a record in', () => {
    const clean = parse(reportWithoutProblems(example)).analysis!;
    expect(clean.results.error).toMatchObject({ count: 0, findings: [] });
    expect(nothingLookedAt(clean, clean.results.error.lookedAt)).toBe(false);
    const tools = parse(reportOfTools(example)).analysis!;
    expect(tools.stages.filter(s => s.status === 'not_done')).toHaveLength(10);
    expect(nothingLookedAt(tools, tools.results.error.lookedAt)).toBe(true);
    const none = parse(reportOfTools(example, { everyStage: true })).analysis!;
    expect(none.stages.every(s => s.status === 'not_done' && s.reason && s.unblock)).toBe(true);
    expect(none.overview).toBeUndefined();
  });

  it('reads a stage whose empty records are left out', () => {
    const d = stagedReport(example);
    for (const s of d.analysis.stages) delete s.records;
    expect(parse(d).analysis!.stages.every(s => Object.keys(s.records).length === 0)).toBe(true);
  });

  it('reads what stands outside the change of a pull request apart from its own problems', () => {
    const r = parse(stagedReport(pullExample));
    const a = r.analysis!;
    const error = pullExample.analysis.results.error;
    expect(a.results.error.findings).toEqual(error.finding_ids);
    expect(a.results.error.outside).toEqual(error.outside_finding_ids);
    expect(problemPlace(a, error.outside_finding_ids[0]!)).toEqual({ item: 'error', list: 'outside' });
    expect(a.results.doc_gap.promises!.outsideChange).toBe(3);
    expect(r.changeScope).toMatchObject({ state: 'computed', files: 3, listed: 3, added: 8, removed: 41 });
    const whole = parse(stagedReport(example)).analysis!;
    expect(whole.results.error.outside).toEqual([]);
    expect(whole.results.doc_gap.promises).not.toHaveProperty('outsideChange');
    const unknown = stagedReport(pullExample);
    unknown.analysis.results.error.outside_finding_ids = ['problem_nowhere'];
    expect(() => parse(unknown)).toThrow();
  });

  // TC-1912
  it('reads how often a problem happens and how many of an item are folded', () => {
    const r = parse(stagedReport(example));
    const { error, improvement } = r.analysis!.results;
    expect([improvement.count, improvement.unconfirmed, improvement.folded]).toEqual([3, 0, 2]);
    expect([error.count, error.unconfirmed, error.folded]).toEqual([5, 1, 0]);
    expect(improvement.findings.map(id => r.findings.find(f => f.id === id)!.problem!.occurs)).toEqual(['sometimes', 'rare', 'none']);
    // The unconfirmed and the folded ones are different problems.
    const over = stagedReport(example);
    over.analysis.results.error.folded = 5;
    expect(() => parse(over)).toThrow(TypeError);
  });

  // TC-1912
  it('reads a report from before a problem said how often it happens', () => {
    for (const name of ['report-stages', 'report-stages-pull-request']) {
      const r = parse({ ...storedReport(`builder43/${name}`), demo: false });
      expect(PROBLEM_ITEMS.map(item => r.analysis!.results[item].folded)).toEqual([0, 0, 0, 0]);
      expect(r.findings.filter(f => f.problem)).not.toHaveLength(0);
      expect(r.findings.filter(f => f.problem && 'occurs' in f.problem)).toHaveLength(0);
    }
  });

  // TC-1933
  it('reads what became of the problems of the last analysis', () => {
    const r = parse(stagedReport(continuedExample));
    const a = r.analysis!, last = continuedExample.analysis.earlier;
    expect(a.earlier).toEqual({ run: last.run_id, finished: last.finished_at, new: 1, kept: 5, confirmed: 2, fixed: 1, notChecked: 1 });
    const [fixed] = continuedExample.analysis.results.error.fixed_finding_ids;
    expect(PROBLEM_ITEMS.map(item => a.results[item].fixed)).toEqual([[fixed], [], [], []]);
    expect(problemPlace(a, fixed!)).toEqual({ item: 'error', list: 'fixed' });
    const earlierOf = (id: string) => r.findings.find(f => f.id === id)!.problem!.earlier;
    expect(earlierOf('problem_test-create-loan-limit')).toEqual({ state: 'not_checked', foundRun: last.run_id, foundAt: last.finished_at, evidenceRun: last.run_id, commands: ['C8', 'C50'], changed: true, gone: [] });
    expect(earlierOf('problem_review-delete-book-any-member')).toMatchObject({ state: 'kept', commands: ['C51'], changed: false });
    expect(earlierOf('problem_review-return-loan-fee-one-day-short')).toBeUndefined();
    const unknown = stagedReport(continuedExample);
    unknown.analysis.results.error.fixed_finding_ids = ['problem_nowhere'];
    expect(() => parse(unknown)).toThrow(TypeError);
    // A first analysis has nothing of it.
    const first = parse(stagedReport(example));
    expect(first.analysis).not.toHaveProperty('earlier');
    expect(PROBLEM_ITEMS.map(item => first.analysis!.results[item].fixed)).toEqual([[], [], [], []]);
    expect(first.findings.filter(f => f.problem && 'earlier' in f.problem)).toHaveLength(0);
  });

  it('refuses an analysis whose item names a finding the report does not hold, or that misses a stage', () => {
    const unknown = stagedReport(example);
    unknown.analysis.results.error.finding_ids.push('problem_nowhere');
    expect(() => parse(unknown)).toThrow();
    const short = stagedReport(example);
    short.analysis.stages.pop();
    expect(() => parse(short)).toThrow();
  });

  it('leaves the report of an earlier form without an analysis', () => {
    const d = structuredClone(earlier) as any;
    d.demo = false;
    expect(parse(d).analysis).toBeUndefined();
  });
});
