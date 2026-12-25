// The analysis of a staged run as the report stores it (report.analysis, docs/REPORT.md#분석-결과):
// the thirteen stages, the six result items, the checklist, the promises, the recipes and the
// commands. Every number here is the report's. A state this screen does not know reaches it raw.

export const STAGE_IDS = ['environment', 'documents', 'build', 'static_analysis', 'structure', 'checklist', 'test',
  'code_review', 'conformance', 'app', 'load', 'recheck', 'summary'] as const;
export type StageID = typeof STAGE_IDS[number];
export const RESULT_ITEMS = ['error', 'vulnerability', 'implementation', 'doc_gap', 'improvement', 'not_done'] as const;
export type ResultItem = typeof RESULT_ITEMS[number];
export const PROBLEM_ITEMS = ['error', 'vulnerability', 'doc_gap', 'improvement'] as const;
export type ProblemItem = typeof PROBLEM_ITEMS[number];
export const PROMISE_RESULTS = ['met', 'partial', 'different', 'missing', 'not_tried'] as const;
export type PromiseResult = typeof PROMISE_RESULTS[number];

export type Lines = { path: string; start: number; end: number };
export type LookedAt = { stage: StageID; unit: string; done: number; total: number };
export type StageCounts = { conversations: number; commands: number; commandsFailed: number; screens: number; records: number; problems: number };
export type RecordRow = Record<string, unknown>;
export type AnalysisStage = {
  id: StageID; title: string; order: number; task: string; status: string;
  reason?: string; unblock?: string; decidedBy: string; condition?: string;
  recorded: boolean; started?: string; ended?: string; counts: StageCounts;
  // The models that answered the stage's conversations; empty when none did.
  models: { model: string; effort?: string }[];
  // The stage's own lists, by the names of schemas/analysis-result.schema.json. The names are open.
  records: Record<string, RecordRow[]>;
};
export type ProblemResult = {
  // findings lists the confirmed problems, then the unconfirmed ones, then the folded ones: the ones
  // that are rare or do not happen now, confirmed or not.
  text?: string; count: number; unconfirmed: number; folded: number; findings: string[];
  // Problems that stand away from what the pull request of the run changed; empty for every other run.
  outside: string[];
  // Problems of an earlier analysis that are no longer there; no count of the item holds them.
  fixed: string[];
  wrong: string[]; hidden: string[]; lookedAt: LookedAt[];
  // outsideChange: the promises of the documents the change of a pull request does not touch.
  promises?: Record<PromiseResult, number> & { outsideChange?: number };
};
export type ImplementationResult = { text?: string; count: number; works: number; broken: number; unchecked: number; lookedAt: LookedAt[] };
export type NotDonePart = { stage: StageID; kind: string; id?: string; title?: string; reason?: string; unblock?: string };
export type NotDoneResult = { text?: string; count: number; parts: NotDonePart[]; notApplicable: StageID[] };
export type ReviewCheck = { result: string; files: string[]; note?: string };
export type AppCheck = { id: string; result: string; action?: string; expected?: string; actual?: string; note?: string; commands: string[]; screen?: string };
export type ChecklistItem = {
  id: string; kind: string; name: string; howToCheck: string; location: Lines; level: string;
  test: { result: string; origin?: string; path?: string; note?: string; commands: string[] };
  errors: ReviewCheck; security: ReviewCheck;
  app: { result: string; checks: AppCheck[] };
  findings: string[];
};
export type DocPromise = {
  id: string; kind: string; text: string; location: Lines; result: string; locations: Lines[];
  searched?: string; note?: string; commands: string[]; findings: string[];
};
export type Recipe = { component: string; steps: { name: RecipeStep; text: string }[]; settings: string[]; services: string[]; commands: string[] };
export const RECIPE_STEPS = ['install', 'build', 'test', 'start', 'ready_check', 'stop'] as const;
export type RecipeStep = typeof RECIPE_STEPS[number];
export type SavedFile = { name?: string; artifact?: string; bytes: number; cut: boolean; notSaved?: string };
export type AnalysisCommand = {
  id: string; stage: StageID; kind: string; purpose?: string; command: string; state: string; exit: number | null; signal?: string;
  started: string; ended?: string; ready?: boolean; output?: SavedFile; screen?: SavedFile;
};
// The analysis this one went on from, and how many of the problems the items list are new and what
// became of the others.
export type EarlierAnalysis = { run: string; finished: string; new: number; kept: number; confirmed: number; fixed: number; notChecked: number };
export type StagedAnalysis = {
  overview?: string;
  earlier?: EarlierAnalysis;
  stages: AnalysisStage[];
  results: { [K in ProblemItem]: ProblemResult } & { implementation: ImplementationResult; not_done: NotDoneResult };
  priorities: { finding: string; reason: string }[];
  checklist: ChecklistItem[];
  promises: DocPromise[];
  recipes: Recipe[];
  commands: AnalysisCommand[];
};
// Where a problem of an earlier analysis comes from and what this one made of it. commands are those
// of evidenceRun: the same number is another command here. changed: the code it stands on changed
// and nobody looked at the problem again since; gone: its places the source no longer has.
export type EarlierProblem = { state: string; foundRun: string; foundAt: string; evidenceRun: string; commands: string[]; changed: boolean; gone: string[] };
// What a stage recorded about one finding (finding.problem); tool findings have none. occurs is how
// often it happens; a report from before the stages said so has none. earlier: only a problem an
// earlier analysis found has it.
export type Problem = {
  id: string; stage: StageID; item: string; recordedItem?: string; recordedSeverity?: string; occurs?: string;
  verdict?: string; verdictReason?: string; brokenPromise?: string; userHarm?: string;
  checklist?: string; promise?: string; commands: string[]; earlier?: EarlierProblem;
};

const invalid = (): never => {
  throw new TypeError('invalid analysis');
};
const object = (v: unknown): Record<string, unknown> =>
  typeof v === 'object' && v !== null && !Array.isArray(v) ? (v as Record<string, unknown>) : invalid();
const str = (v: unknown): string => typeof v === 'string' ? v : invalid();
const bool = (v: unknown): boolean => typeof v === 'boolean' ? v : invalid();
const count = (v: unknown): number => typeof v === 'number' && Number.isSafeInteger(v) && v >= 0 ? v : invalid();
const array = <T>(v: unknown, fn: (value: unknown) => T): T[] => Array.isArray(v) ? v.map(fn) : invalid();
const list = <T>(v: unknown, fn: (value: unknown) => T): T[] => v === undefined ? [] : array(v, fn);
// An optional text: absent and empty read the same.
const text = (v: unknown): string | undefined => v === undefined || v === '' ? undefined : str(v);
// Only the fields that are there, so an absent text stays absent.
const present = <T extends object>(o: T): T => Object.fromEntries(Object.entries(o).filter(([, v]) => v !== undefined)) as T;
const stageID = (v: unknown): StageID => {
  const id = str(v);
  return (STAGE_IDS as readonly string[]).includes(id) ? id as StageID : invalid();
};
const lines = (v: unknown): Lines => {
  const l = object(v);
  return { path: str(l.path), start: count(l.start_line), end: count(l.end_line) };
};
const lookedAt = (v: unknown): LookedAt => {
  const l = object(v);
  return { stage: stageID(l.stage), unit: str(l.unit), done: count(l.done), total: count(l.total) };
};
const savedFile = (v: unknown): SavedFile | undefined => {
  if (v === undefined) return undefined;
  const f = object(v);
  return present({ name: text(f.name), artifact: text(f.artifact_id), bytes: count(f.bytes), cut: f.cut === true, notSaved: text(f.not_saved) });
};
const reviewCheck = (v: unknown): ReviewCheck => {
  const c = object(v);
  return present({ result: str(c.result), files: list(c.files, str), note: text(c.note) });
};

function stage(v: unknown, index: number): AnalysisStage {
  const s = object(v);
  const c = object(s.counts);
  if (stageID(s.id) !== STAGE_IDS[index]) invalid();
  return present({
    id: stageID(s.id), title: str(s.title), order: count(s.order), task: str(s.task_key), status: str(s.status),
    reason: text(s.reason), unblock: text(s.unblock), decidedBy: str(s.decided_by), condition: text(s.condition),
    recorded: bool(s.recorded), started: text(s.started_at), ended: text(s.ended_at),
    counts: { conversations: count(c.conversations), commands: count(c.commands), commandsFailed: count(c.commands_failed),
      screens: count(c.screens), records: count(c.records), problems: count(c.problems) },
    models: list(s.models, v => { const m = object(v); return present({ model: str(m.model), effort: text(m.effort) }); }),
    records: Object.fromEntries(Object.entries(s.records === undefined ? {} : object(s.records)).map(([name, rows]) => [name, array(rows, object)])),
  });
}

function problemResult(v: unknown, known: (id: string) => string): ProblemResult {
  const r = object(v);
  const findings = array(r.finding_ids, x => known(str(x)));
  const out: ProblemResult = present({
    text: text(r.text), count: count(r.count), unconfirmed: count(r.unconfirmed), folded: r.folded === undefined ? 0 : count(r.folded), findings,
    outside: list(r.outside_finding_ids, x => known(str(x))), fixed: list(r.fixed_finding_ids, x => known(str(x))),
    wrong: array(r.wrong_finding_ids, x => known(str(x))), hidden: list(r.hidden_finding_ids, x => known(str(x))),
    lookedAt: array(r.looked_at, lookedAt),
    promises: r.promises === undefined ? undefined : (() => {
      const p = object(r.promises);
      return present({ ...Object.fromEntries(PROMISE_RESULTS.map(k => [k, count(p[k])])) as Record<PromiseResult, number>,
        outsideChange: p.outside_change === undefined ? undefined : count(p.outside_change) });
    })(),
  });
  // The folded problems are the last ones of the list, the unconfirmed ones the last before them.
  if (out.unconfirmed + out.folded > findings.length || out.count !== findings.length) invalid();
  return out;
}

// parseStagedAnalysis reads report.analysis. findingIDs are the report's findings: a problem the
// analysis names must be one of them.
export function parseStagedAnalysis(value: unknown, findingIDs: Iterable<string>): StagedAnalysis {
  const a = object(value);
  const ids = new Set(findingIDs);
  const known = (id: string) => ids.has(id) ? id : invalid();
  const finding = (v: unknown) => known(str(v));
  if (!Array.isArray(a.stages) || a.stages.length !== STAGE_IDS.length) invalid();
  const r = object(a.results);
  const implementation = object(r.implementation);
  const notDone = object(r.not_done);
  return present({
    overview: text(a.overview),
    earlier: a.earlier === undefined ? undefined : (() => {
      const e = object(a.earlier);
      return { run: str(e.run_id), finished: str(e.finished_at), new: count(e.new), kept: count(e.kept), confirmed: count(e.confirmed), fixed: count(e.fixed), notChecked: count(e.not_checked) };
    })(),
    stages: (a.stages as unknown[]).map(stage),
    results: {
      error: problemResult(r.error, known), vulnerability: problemResult(r.vulnerability, known),
      doc_gap: problemResult(r.doc_gap, known), improvement: problemResult(r.improvement, known),
      implementation: present({ text: text(implementation.text), count: count(implementation.count), works: count(implementation.works),
        broken: count(implementation.broken), unchecked: count(implementation.unchecked), lookedAt: array(implementation.looked_at, lookedAt) }),
      not_done: present({
        text: text(notDone.text), count: count(notDone.count),
        parts: array(notDone.parts, v => {
          const p = object(v);
          return present({ stage: stageID(p.stage), kind: str(p.kind), id: text(p.id), title: text(p.title), reason: text(p.reason), unblock: text(p.unblock) });
        }),
        notApplicable: array(notDone.not_applicable, stageID),
      }),
    },
    priorities: array(a.priorities, v => { const p = object(v); return { finding: finding(p.finding_id), reason: str(p.reason) }; }),
    checklist: array(a.checklist, v => {
      const c = object(v);
      const test = object(c.test), review = object(c.code_review), app = object(c.app);
      return {
        id: str(c.id), kind: str(c.kind), name: str(c.name), howToCheck: str(c.how_to_check), location: lines(c.location), level: str(c.level),
        test: present({ result: str(test.result), origin: text(test.origin), path: text(test.test_path), note: text(test.note), commands: list(test.commands, str) }),
        errors: reviewCheck(review.errors), security: reviewCheck(review.security),
        app: { result: str(app.result), checks: array(app.checks, x => {
          const k = object(x);
          return present({ id: str(k.id), result: str(k.result), action: text(k.action), expected: text(k.expected), actual: text(k.actual),
            note: text(k.note), commands: list(k.commands, str), screen: text(k.screen) });
        }) },
        findings: array(c.finding_ids, finding),
      };
    }),
    promises: array(a.promises, v => {
      const p = object(v);
      return present({ id: str(p.id), kind: str(p.kind), text: str(p.text), location: lines(p.location), result: str(p.result),
        locations: array(p.locations, lines), searched: text(p.searched), note: text(p.note), commands: list(p.commands, str), findings: array(p.finding_ids, finding) });
    }),
    recipes: array(a.recipes, v => {
      const x = object(v);
      return { component: str(x.component_id), settings: array(x.settings, str), services: array(x.services, str), commands: array(x.commands, str),
        steps: RECIPE_STEPS.flatMap(name => { const value = text(x[name]); return value === undefined ? [] : [{ name, text: value }]; }) };
    }),
    commands: array(a.commands, v => {
      const c = object(v);
      if (c.exit_code !== null && !Number.isSafeInteger(c.exit_code)) invalid();
      return present({ id: str(c.id), stage: stageID(c.stage), kind: str(c.kind), purpose: text(c.purpose), command: str(c.command), state: str(c.state),
        exit: c.exit_code as number | null, signal: text(c.signal), started: str(c.started_at), ended: text(c.ended_at),
        ready: c.ready === undefined ? undefined : bool(c.ready), output: savedFile(c.output), screen: savedFile(c.screen) });
    }),
  });
}

export function parseProblem(v: unknown): Problem {
  const p = object(v);
  return present({ id: str(p.id), stage: stageID(p.stage), item: str(p.result_item), recordedItem: text(p.recorded_item), recordedSeverity: text(p.recorded_severity),
    occurs: text(p.occurs), verdict: text(p.verdict), verdictReason: text(p.verdict_reason), brokenPromise: text(p.broken_promise), userHarm: text(p.user_harm),
    checklist: text(p.checklist_id), promise: text(p.promise_id), commands: array(p.commands, str),
    earlier: p.earlier === undefined ? undefined : (() => {
      const e = object(p.earlier);
      return { state: str(e.state), foundRun: str(e.found_run_id), foundAt: str(e.found_at), evidenceRun: str(e.evidence_run_id), commands: array(e.commands, str), changed: e.changed === true, gone: list(e.gone, str) };
    })() });
}

// A problem whose verdict an earlier analysis gave: this one did not argue it again.
export const judgedEarlier = (x: Problem) => x.earlier?.state === 'kept' || x.earlier?.state === 'not_checked';

// Where a finding stands among the result items: its list, the fold of what stands outside the
// change of a pull request, of what is fixed, of what is wrong or of what a person's judgement hid.
// null for a finding no item lists (a tool finding).
export type ProblemPlace = { item: ProblemItem; list: 'open' | 'outside' | 'fixed' | 'wrong' | 'hidden' };
const lists = ['open', 'outside', 'fixed', 'wrong', 'hidden'] as const;
export function problemPlace(analysis: StagedAnalysis, id: string): ProblemPlace | null {
  for (const item of PROBLEM_ITEMS) {
    const r = analysis.results[item];
    for (const list of lists) if (r[list === 'open' ? 'findings' : list].includes(id)) return { item, list };
  }
  return null;
}

// Keep the first match just as a single lookup does, even in older reports
// where more than one row can refer to the same finding.
export function problemIndex(analysis: StagedAnalysis) {
  const places = new Map<string, ProblemPlace>();
  for (const item of PROBLEM_ITEMS) {
    const r = analysis.results[item];
    for (const list of lists) {
      for (const id of r[list === 'open' ? 'findings' : list]) {
        if (!places.has(id)) places.set(id, { item, list });
      }
    }
  }
  const promiseByFinding = new Map<string, DocPromise>();
  for (const promise of analysis.promises) {
    for (const id of promise.findings) if (!promiseByFinding.has(id)) promiseByFinding.set(id, promise);
  }
  return {
    placeOf: (id: string) => places.get(id) ?? null,
    promiseByFinding,
    promises: firstBy(analysis.promises, x => x.id),
    checklist: firstBy(analysis.checklist, x => x.id),
  };
}

export function firstBy<T>(rows: T[], id: (row: T) => string): ReadonlyMap<string, T> {
  const index = new Map<string, T>();
  for (const row of rows) {
    const key = id(row);
    if (!index.has(key)) index.set(key, row);
  }
  return index;
}

// How a stage ended, for what an entry of looked_at says: a count, or that the stage did not run.
export const stageStatus = (analysis: StagedAnalysis, id: StageID) => analysis.stages.find(s => s.id === id)?.status ?? '';
export const stageDid = (analysis: StagedAnalysis, id: StageID) => !['not_done', 'not_applicable'].includes(stageStatus(analysis, id));
// Nothing was looked at for an item: every stage that feeds it went through none of its things, and
// not because there were none (a finished stage of a project without tool results).
export const nothingLookedAt = (analysis: StagedAnalysis, looked: LookedAt[]) =>
  looked.every(l => l.done === 0 && stageStatus(analysis, l.stage) !== 'done');
// The tools left results and no stage read them (no model was connected): they are in no result item.
export const toolResultsUnread = (observations: { judgement?: unknown }[]) => observations.length > 0 && observations.every(o => o.judgement === undefined);
