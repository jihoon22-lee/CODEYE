import { describe, expect, it } from 'vitest';
import example from '../../../examples/report-stages.json';
import earlier from '../../../examples/report.json';
import { parseAnalysisReport } from '../analysisReport';
import { STAGE_IDS, nothingLookedAt } from './model';
import { reportOfTools, reportWithoutProblems, stagedReport } from './testReports';

/* eslint-disable @typescript-eslint/no-explicit-any */
const parse = (d: any) => parseAnalysisReport(d, d.run_id);

describe('report.analysis of a staged run', () => {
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
