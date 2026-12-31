// Validate the projection used by the report view before rendering any model or tool text.
import { excerptFits, parseSections, parseExcerpt, type Excerpt, type Sections } from './parseReportSections';
import { diagnosticFindingTitle } from './locales/report-ko';
import { providerErrors } from './providerErrors';
import { parseProblem, parseStagedAnalysis, STAGE_IDS, type Problem, type StageID, type StagedAnalysis } from './analysis/model';

export type Evidence = {
  id: string;
  kind: string;
  description: string;
  path?: string;
  lines?: { start: number; end: number };
  artifact?: string;
  // The command this evidence is the result of (kind execution, report.analysis.commands).
  command?: string;
  excerpt?: Excerpt | null;
  // Why a located code or document citation of a report with code shows no
  // text (excerpt_omitted; a revision before builder 28 stated none, so its
  // missing text reads as not stored).
  omitted?: string;
  // Lines a pull request removed (kind removed, builder 33): merge-base path
  // and lines; such evidence has no snapshot place.
  removed?: { path: string; start: number; end: number };
};
export type Finding = {
  id: string;
  // fp2 identity; absent in code-free exports and in reports from older builders.
  fingerprint: string | null;
  // The disposition stamped at publication (immutable); the current one comes from the comparison.
  disposition: string;
  title: string;
  displayTitle?: string;
  category: string;
  severity: string;
  validation: string;
  impact: string;
  claims: { assertion: string; kind: string; evidence: string[] }[];
  severityReason: string;
  conditions: { statement: string; status: string; evidence: string[] }[];
  recommendation: string;
  verification: string[];
  limitations: string[];
  evidence: Evidence[];
  counter: string[];
  // Snapshot paths of the finding's locations and its tool diagnostics.
  locations: string[];
  // The same locations with their line ranges, in the report's order.
  places?: { path: string; start: number; end: number }[];
  // Who produced the finding (fingerprint_basis.producer): a tool diagnostic or an AI code
  // review candidate; absent in code-free exports and reports from older builders.
  producer?: 'tool' | 'model';
  observations: string[];
  // Why the finding is reference ("참고") rather than on the default list (builder 36 on,
  // findings[].reference): docs/REPORT.md#기본-목록과-참고. Absent on the default list.
  reference?: string;
  // The candidate a lead follow-up refined, its lead, the follow-up task and
  // the original title (builder 26; the omission text in a code-free export).
  refinement?: { task: string; candidate: string; lead: string; originalTitle: string };
  // AI review findings of other review scopes the builder folded into this
  // one as the same defect (builder 32, findings[].merged_findings): their
  // finding IDs, investigation tasks, severities, own statements (the
  // omission text in a code-free export) and evidence places. None of it is
  // this finding's evidence; the card shows it in a disclosure of its own.
  merged?: MergedFinding[];
  // Where the finding lies relative to a pull request's change (builder 33,
  // pull-request reports only): derived by the platform from its locations,
  // the strongest among it and the findings folded into it.
  changeRelation?: 'on_changed_lines' | 'in_changed_file' | 'outside_change';
  // The folded finding whose place gave changeRelation, when this finding's
  // own place did not (findings[].change_relation_from).
  changeRelationFrom?: string;
  // A supported AI review finding of a report with code (builder 31 on) none
  // of whose located code or document evidence shows text: the verdict is
  // the verification record's, but the lines it rests on are not visible.
  // The Go renderers add the same note (citedTextAbsent).
  citedTextAbsent?: true;
  // What the recheck did with a direct review finding's candidate (builder
  // 40, findings[].recheck): the outcome, runs, the evidence IDs of the lines
  // a refuting run cited, its questions (absent in a code-free export) and
  // the sessions that found it.
  recheck?: FindingRecheck;
  // What a stage of a staged run recorded about the finding (builder 43 on).
  problem?: Problem;
};
export type FindingRecheck = { outcome: string; runsDone: number; runsPlanned: number; refuting: string[]; questions: string[]; sessions: string[]; investigationCut: boolean };
// A direct review finding on the default list whose recheck did not answer (builder 42,
// internal/report UnrecheckedListed): shown as "다시 확인 못 함" with the runs that answered.
// Earlier builders put it in reference (recheck_not_done), so its stored place tells it.
export const unrecheckedListed = (f: Pick<Finding, 'recheck' | 'reference'>) =>
  !!f.recheck && f.recheck.sessions.length > 0 && (f.recheck.outcome === 'not_rechecked' || f.recheck.outcome === 'not_run') && f.reference === undefined;
const RECHECK_OUTCOMES = ['supported', 'refuted', 'inconclusive', 'not_rechecked', 'not_run'];
function findingRecheck(v: unknown, builder: unknown): FindingRecheck {
  const x = object(v);
  const outcome = str(x.outcome);
  if (!(typeof builder === 'string' && Number(builder) >= 40) || !RECHECK_OUTCOMES.includes(outcome)) invalid();
  // A cut investigation is stated from builder 41 (docs/REPORT.md#정적-분석-결과-다시-확인).
  if (x.investigation_cut !== undefined && (x.investigation_cut !== true || Number(builder) < 41)) invalid();
  return { outcome, runsDone: count(x.runs_done), runsPlanned: count(x.runs_planned), refuting: array(x.refuting_evidence_ids, str),
    questions: array(x.questions ?? [], str), sessions: array(x.sessions, str), investigationCut: x.investigation_cut === true };
}
export type MergedFinding = {
  id: string;
  task: string;
  severity: string;
  title: string;
  condition: string;
  impact: string;
  // The folded finding's evidence places; counter marks those its verdict
  // cited against it.
  places: { path: string; start: number; end: number; counter: boolean }[];
  // Its own relation to a pull request's change (builder 33 on).
  changeRelation?: 'on_changed_lines' | 'in_changed_file' | 'outside_change';
};
export type Task = { key: string; status: string; reason: string | null; required?: boolean };
export type GoTestFailure = { name?: string; path: string; line: number };
export type CaseResults = { runner: string; passed: number; failed: number; skipped: number;
  cases: { name: string; status: string; path?: string; line?: number }[] };
type TestResult = Task & {
  cases?: CaseResults;
  part?: { number: number; targets: string[] };
  attempted: boolean; directory: string | null; exit: number | null; result: 'passed' | 'failed' | 'unverified';
  failures: GoTestFailure[];
};
export type ObservationPlace = { path: string; start: number; end: number };
export type RelatedObservation = {
  kind: string; message: string | null; location: ObservationPlace | null; state: string; excerpt: Excerpt | null;
};
export type Observation = {
  id: string;
  rule: string;
  tool: string | null;
  message: string | null;
  path: string | null;
  location: ObservationPlace | null;
  state: string;
  evidenceState: string | null;
  // The tool's own severity, and whether an in-source suppression hid it.
  severity: string | null;
  suppressed: boolean;
  // Why the observation's file is not shipped code (test, example, benchmark,
  // generated, vendored; builder 23); null for shipped code and older reports.
  pathClass?: string | null;
  // Why the result is reference ("참고"), builder 36 on; absent on the default list.
  reference?: string;
  // What the static analysis stage decided after reading the code (builder 43 on).
  judgement?: { verdict: string; reason: string; finding?: string };
  related?: RelatedObservation[];
  // Structure or duplication measurement (never a finding).
  metric: { name: string; value: number; threshold: number; unit: string; counterpart?: ObservationPlace; excerpt?: Excerpt | null; counterpartExcerpt?: Excerpt | null } | null;
};
// ChangeScope is what the AI review of a pull-request run saw of the change
// (pull_request.change, builder 33): docs/REPORT.md#변경-범위.
export type ChangeScope = {
  state: 'computed' | 'unavailable' | 'not_recorded';
  unavailable?: string;
  mergeBase?: string;
  // The files of the change, and how many of them the review or the stages were told of.
  files: number;
  listed: number;
  added: number;
  removed: number;
  level?: string;
  description?: string;
  removedBlocks: number;
  limitations: string[];
  // The secrets scan of the merge-base text (A116), as counts; absent when
  // no record states one.
  baseScan?: { files: number; clean: number; flagged: number; findings: number; notScanned: number; reasons: string[]; flaggedFiles: { path: string; rules: string[] }[] };
};

// RepositorySettings is what the repository's .codeye.yml did to the run
// (repository_settings, builder 34): docs/REPORT.md#저장소-설정.
export type RepositorySettings = {
  state: 'applied' | 'absent' | 'ignored_by_project' | 'rejected' | 'unavailable' | 'not_recorded';
  source: 'head' | 'base' | null;
  baseSHA: string | null;
  sha256: string | null;
  reason: string | null;
  pullRequestChange: 'changed' | 'unchanged' | 'unknown' | null;
  exclude: { pattern: string; files: number; observations: number }[];
  include: { paths: string[]; outsideFiles: number; observations: number } | null;
  disableRules: { analyzer: string; rule: string; observations: number }[];
  rejected: { entry: string; analyzer: string | null; index: number; value: string | null; reason: string }[];
  ignoredFiles: string[];
  excludedFiles: number;
  // The modules no analyzer was planned for: the exclude patterns match all their source. '.' is the root.
  excludedModules: { ecosystem: string; path: string }[];
  suppressedObservations: number;
  suppressedFindings: number;
};

export type AnalysisReport = {
  project?: {name: string; source: string | null; start: string | null; finish: string | null};
  changeScope?: ChangeScope;
  repositorySettings?: RepositorySettings;
  commit?: string | null;
  // The kind (personal, platform, none, unknown) and host of the credential the Git snapshot was fetched with.
  sourceCredential?: { kind: string; host: string };
  sourceBase?: string;
  includesCode?: boolean;
  published?: string | null;
  runID: string;
  revision: number;
  snapshot: string;
  status: string;
  verdict: string;
  scopeMode?: string;
  testStatus?: string;
  aiReview: string;
  aiReviewReasons: string[];
  counts: {
    total: number;
    actionable: number;
    pending: number;
    refuted: number;
    raw: number;
    unresolved: number;
  };
  // Observations of counts.raw that are structure metrics (omitted as 0).
  metricObservations: number;
  // Finding IDs to look at first (summary.priorities), in the builder's order.
  priorities: string[];
  // The first screen's counts (summary.areas, builder 36 on); absent for earlier revisions.
  areas?: AreaCounts;
  scope: {
    inventory: number | null;
    processed: number | null;
    exposed: number | null;
  };
  calls: {
    role: string;
    requested?: boolean;
    purpose?: string;
    model: string;
    version: string;
    outcome: string;
    pack: string;
    /** What the model provider answered a call that ended because of it, and whether the call was not sent for an earlier one (A136). */
    providerStatus?: number;
    providerError?: string;
    providerEarlier?: boolean;
  }[];
  findings: Finding[];
  observations: Observation[];
  tasks: Task[];
  testResults?: { status: string; tasks: TestResult[] };
  limitations: string[];
  // Analysis sections; null for revisions published before they existed,
  // which keep the flat layout.
  sections: Sections | null;
  // The thirteen stages and the six result items of a staged run (builder 43 on);
  // absent for every other run, which keeps the sectioned layout.
  analysis?: StagedAnalysis;
};

const invalid = (): never => {
  throw new TypeError('invalid report');
};
function object(v: unknown): Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
    ? (v as Record<string, unknown>)
    : invalid();
}
function str(v: unknown): string {
  return typeof v === 'string' ? v : invalid();
}
function nullable(v: unknown): string | null {
  return v == null ? null : str(v);
}
function count(v: unknown): number {
  return typeof v === 'number' && Number.isSafeInteger(v) && v >= 0
    ? v
    : invalid();
}
function array<T>(v: unknown, fn: (value: unknown) => T): T[] {
  return Array.isArray(v) ? v.map(fn) : invalid();
}

function parseCaseResults(raw: unknown, includesCode: boolean): CaseResults {
  const entry = object(raw);
  const runner = str(entry.runner);
  const totals = object(entry.counts);
  const passed = count(totals.passed), failed = count(totals.failed), skipped = count(totals.skipped);
  const total = passed + failed + skipped;
  if (!['go','unittest','pytest','jest','vitest','node-test','playwright','cargo','nextest','ctest','maven','gradle'].includes(runner) ||
      total === 0 || total > 1_000_000 || !includesCode && entry.cases !== undefined) invalid();
  const remaining = new Map([['passed', passed], ['failed', failed], ['skipped', skipped]]);
  const cases = array(entry.cases ?? [], v => {
    const item = object(v);
    const name = str(item.name), status = str(item.status);
    const path = item.path === undefined ? undefined : str(item.path);
    const line = item.line === undefined ? undefined : count(item.line);
    const available = remaining.get(status) ?? 0;
    if (!name.trim() || name.trim() !== name || /\p{Cc}/u.test(name) || new TextEncoder().encode(name).length > 512 ||
        available < 1 || (path === undefined) !== (line === undefined) || path !== undefined && (!snapshotPath(path) || !line)) invalid();
    remaining.set(status, available - 1);
    return { name, status, path, line };
  });
  if (cases.length > 128) invalid();
  return { runner, passed, failed, skipped, cases };
}

// Accept the same HTTPS owner/repository form as the registered Git source.
// Parsing the original string prevents URL normalization from accepting a path
// that contains escaped delimiters or dot segments.
function pinnedSourceBase(source: string | null | undefined, commit: string | null, head: string | null) {
  if (!source || source.length > 2048 || !commit || ![40, 64].includes(commit.length) || /[^a-f0-9]/.test(commit)) return;
  const repo = /^https:\/\/([a-z0-9.-]+(?::[0-9]{1,5})?)\/([a-z0-9][a-z0-9._-]{0,99})\/([a-z0-9._-]{1,100})\/?$/i.exec(source);
  if (!repo || repo[0] !== source || repo[1].length > 253 || source.includes('..')) return;
  const [, authority, owner, repository] = repo;
  const name = repository.endsWith('.git') ? repository.slice(0, -4) : repository;
  if (!name || name === '.' || !/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*(?::[0-9]{1,5})?$/i.test(authority)) return;
  try {
    const url = new URL(source);
    if (/^[0-9.]+$/.test(url.hostname) || (head && head.toLowerCase() !== `${owner}/${name}`.toLowerCase())) return;
    return `${url.origin}/${owner}/${name}/blob/${commit}`;
  } catch {
    return;
  }
}

function snapshotPath(path: string) {
  return !/[\\:\x00-\x1f\x7f]/.test(path) && new TextEncoder().encode(path).length <= 4096 &&
    path.split('/').every(part => part && part !== '.' && part !== '..');
}

export function sourceEvidenceURL(base: string | undefined, path: string, start: number, end: number) {
  if (!base || !Number.isSafeInteger(start) || !Number.isSafeInteger(end) || start < 1 || end < start || !snapshotPath(path)) return;
  try {
    return `${base}/${path.split('/').map(encodeURIComponent).join('/')}#L${start}-L${end}`;
  } catch {
    return;
  }
}
function evidence(v: unknown, expandedDocuments: boolean, includesCode: boolean): Evidence {
  const e = object(v);
  const loc = e.location == null ? null : object(e.location);
  const kind = str(e.kind);
  const lines = loc ? { start: count(loc.start_line), end: count(loc.end_line) } : undefined;
  const excerpt = parseExcerpt(e.excerpt, expandedDocuments && kind === 'document' ? lines : undefined);
  const omitted = includesCode && loc && !excerpt && (kind === 'code' || kind === 'document')
    ? (typeof e.excerpt_omitted === 'string' && e.excerpt_omitted ? e.excerpt_omitted : 'excerpt_not_stored') : undefined;
  let removed: Evidence['removed'];
  if (kind === 'removed' || e.removed != null) {
    const x = object(e.removed);
    const start = count(x.start_line), end = count(x.end_line);
    if (kind !== 'removed' || loc || start < 1 || end < start) invalid();
    removed = { path: str(x.path), start, end };
  }
  return {
    id: str(e.id),
    kind,
    description: str(e.description),
    path: loc ? str(loc.path) : undefined,
    lines,
    excerpt,
    artifact: nullable(e.artifact_id) ?? undefined,
    ...(e.command_id == null ? {} : { command: str(e.command_id) }),
    ...(omitted ? { omitted } : {}),
    ...(removed ? { removed } : {}),
  };
}

// parseChangeScope reads pull_request.change (builder 33 on) as
// internal/report validates its shape.
function parseChangeScope(v: unknown, builder: unknown): ChangeScope {
  const c = object(v);
  const state = str(c.state);
  if ((state !== 'computed' && state !== 'unavailable' && state !== 'not_recorded') || Number(builder) < 33) invalid();
  const out: ChangeScope = { state: state as ChangeScope['state'], files: count(c.files_changed), listed: count(c.files_listed), added: count(c.lines_added), removed: count(c.lines_removed),
    removedBlocks: count(c.removed_blocks), limitations: array(c.limitations, str) };
  if (state === 'computed') {
    out.mergeBase = str(c.merge_base);
    out.level = str(c.level);
    out.description = str(c.description);
  } else if (state === 'unavailable') {
    out.unavailable = str(c.unavailable);
  }
  if (c.base_scan != null) {
    const b = object(c.base_scan);
    out.baseScan = { files: count(b.files), clean: count(b.clean), flagged: count(b.flagged), findings: count(b.findings), notScanned: count(b.not_scanned),
      reasons: b.not_scanned_reasons == null ? [] : array(b.not_scanned_reasons, str),
      flaggedFiles: b.flagged_files == null ? [] : array(b.flagged_files, (f) => { const o = object(f); return { path: str(o.path), rules: array(o.rules, str) }; }) };
  }
  return out;
}

const SETTINGS_STATES = ['applied', 'absent', 'ignored_by_project', 'rejected', 'unavailable', 'not_recorded'];

// parseRepositorySettings reads repository_settings as
// internal/report validates it: the per-entry counts add up to the totals.
function parseRepositorySettings(v: unknown): RepositorySettings {
  const s = object(v);
  const state = str(s.state);
  if (!SETTINGS_STATES.includes(state) || s.path !== '.codeye.yml') invalid();
  const opt = (x: unknown) => x === undefined ? null : str(x);
  const source = opt(s.source);
  const change = opt(s.pull_request_change);
  if ((source !== null && source !== 'head' && source !== 'base') || (change !== null && !['changed', 'unchanged', 'unknown'].includes(change))) invalid();
  const exclude = array(s.exclude, x => { const o = object(x); return { pattern: str(o.pattern), files: count(o.files), observations: count(o.observations) }; });
  const include = s.include === undefined ? null : (() => {
    const o = object(s.include);
    return { paths: array(o.paths, str), outsideFiles: count(o.outside_files), observations: count(o.observations) };
  })();
  const disableRules = array(s.disable_rules, x => { const o = object(x); return { analyzer: str(o.analyzer), rule: str(o.rule), observations: count(o.observations) }; });
  const rejected = array(s.rejected, x => {
    const o = object(x);
    const index = o.index;
    if (typeof index !== 'number' || !Number.isInteger(index) || index < -1) invalid();
    return { entry: str(o.entry), analyzer: opt(o.analyzer), index: index as number, value: opt(o.value), reason: str(o.reason) };
  });
  const out: RepositorySettings = { state: state as RepositorySettings['state'], source: source as RepositorySettings['source'], baseSHA: opt(s.base_sha), sha256: opt(s.sha256),
    reason: opt(s.reason), pullRequestChange: change as RepositorySettings['pullRequestChange'], exclude, include, disableRules, rejected, ignoredFiles: array(s.ignored_files, str),
    excludedFiles: count(s.excluded_files),
    excludedModules: s.excluded_modules === undefined ? [] : array(s.excluded_modules, x => { const o = object(x); return { ecosystem: str(o.ecosystem), path: str(o.path) }; }),
    suppressedObservations: count(s.suppressed_observations), suppressedFindings: count(s.suppressed_findings) };
  const files = exclude.reduce((n, x) => n + x.files, 0) + (include?.outsideFiles ?? 0);
  const observations = exclude.reduce((n, x) => n + x.observations, 0) + (include?.observations ?? 0) + disableRules.reduce((n, x) => n + x.observations, 0);
  if (files !== out.excludedFiles || observations !== out.suppressedObservations || (out.excludedModules.length > 0 && (!exclude.length || !out.excludedFiles))) invalid();
  return out;
}

// changeRelation reads a finding's relation to a pull request's change
// (builder 33 on), as internal/report validates it.
function changeRelation(v: unknown, builder: unknown): NonNullable<Finding['changeRelation']> {
  if ((v !== 'on_changed_lines' && v !== 'in_changed_file' && v !== 'outside_change') || Number(builder) < 33) invalid();
  return v as NonNullable<Finding['changeRelation']>;
}
// LATER_MARKERS are the limitation codes the report builder gave a meaning at
// a later builder: the first builder that writes them. In a revision of an
// older builder the same string is model text (the older builder did not strip
// it), so it is no marker. The Go reader applies the same rule
// (internal/report/validate.go, withoutLaterMarkers); a test reads the Go
// constants.
export const LATER_MARKERS: Record<string, number> = { candidate_not_shipped: 24, hypothesis_not_shipped: 25 };

export function withoutLaterMarkers(limitations: string[], builder: unknown): string[] {
  if (typeof builder !== 'string' || !/^[0-9]+$/.test(builder)) return limitations;
  const canonical = String(Number(builder)) === builder;
  return limitations.filter(note => !(note in LATER_MARKERS) || (canonical && Number(builder) >= LATER_MARKERS[note]));
}

function finding(v: unknown, expandedDocuments: boolean, builder: unknown, includesCode = false): Finding {
  const f = object(v);
  return checkRelations({
    id: str(f.id),
    fingerprint: nullable(f.fingerprint),
    disposition: str(f.disposition),
    title: str(f.title),
    category: str(f.category),
    severity: str(f.severity),
    validation: str(f.validation),
    impact: str(f.impact),
    severityReason: str(f.severity_reason),
    claims: array(f.claims, (v) => {
      const c = object(v);
      return {
        assertion: str(c.assertion),
        kind: str(c.kind),
        evidence: array(c.evidence_ids, str),
      };
    }),
    conditions: array(f.conditions, (v) => {
      const c = object(v);
      return { statement: str(c.statement), status: typeof c.status === 'string' ? c.status : '', evidence: array(c.evidence_ids ?? [], str) };
    }),
    recommendation: str(object(f.recommendation).summary),
    verification: array(f.verification, str),
    limitations: withoutLaterMarkers(array(f.limitations, str), builder),
    evidence: array(f.evidence, v => evidence(v, expandedDocuments, includesCode)),
    counter: array(f.counterevidence_ids, str),
    locations: array(f.locations ?? [], (l) => str(object(l).path)),
    // Only for links and the fix request: a location without a valid line range is left out here
    // (the path stays in locations) rather than refusing the whole report.
    places: array(f.locations ?? [], (v) => {
      const l = object(v);
      const start = l.start_line, end = l.end_line;
      return Number.isSafeInteger(start) && Number.isSafeInteger(end) && (start as number) >= 1 && (end as number) >= (start as number)
        ? [{ path: str(l.path), start: start as number, end: end as number }] : [];
    }).flat(),
    ...(f.fingerprint_basis == null ? {} : { producer: producer(object(f.fingerprint_basis).producer) }),
    observations: array(f.observation_ids ?? [], str),
    ...(f.reference == null || !graded(builder) ? {} : { reference: referenceCode(f.reference) }),
    ...(f.lead_refinement == null ? {} : { refinement: leadRefinement(f.lead_refinement, str(f.id), builder) }),
    ...(f.merged_findings == null ? {} : { merged: mergedFindings(f.merged_findings, str(f.id), builder) }),
    ...(f.change_relation == null ? {} : { changeRelation: changeRelation(f.change_relation, builder) }),
    ...(f.change_relation_from == null ? {} : { changeRelationFrom: str(f.change_relation_from) }),
    ...(f.recheck == null ? {} : { recheck: findingRecheck(f.recheck, builder) }),
    ...(f.problem == null ? {} : { problem: parseProblem(f.problem) }),
  });
}

// RELATION_RANK orders relations: the first is the closest to the change.
const RELATION_RANK = { on_changed_lines: 0, in_changed_file: 1, outside_change: 2 } as const;

// checkRelations checks a finding's relation against its folded findings,
// as internal/report validates it: each folded finding of a finding with a
// relation has its own, none closer than the finding's, and the source names
// one of the same relation.
function checkRelations<T extends Finding>(f: T): T {
  const merged = f.merged ?? [];
  if (merged.some(m => (m.changeRelation == null) !== (f.changeRelation == null) ||
    (f.changeRelation != null && m.changeRelation != null && RELATION_RANK[m.changeRelation] < RELATION_RANK[f.changeRelation]))) invalid();
  if (f.changeRelationFrom != null && !merged.some(m => m.id === f.changeRelationFrom && m.changeRelation === f.changeRelation)) invalid();
  return f;
}

// mergedFindings reads the findings folded into an investigation finding
// (builder 32 on), as internal/report validates their structure.
function mergedFindings(v: unknown, id: string, builder: unknown): NonNullable<Finding['merged']> {
  const out = array(v, (m): MergedFinding => {
    const x = object(m);
    const counter = new Set(array(x.counterevidence_ids, str));
    const places = array(x.evidence, (e) => {
      const item = object(e);
      const l = object(item.location);
      const start = l.start_line, end = l.end_line;
      if (!Number.isSafeInteger(start) || !Number.isSafeInteger(end) || (start as number) < 1 || (end as number) < (start as number)) invalid();
      return { path: str(l.path), start: start as number, end: end as number, counter: counter.has(str(item.id)) };
    });
    const item = { id: str(x.id), task: str(x.task_key), severity: str(x.severity), title: str(x.title), condition: str(x.condition), impact: str(x.impact), places,
      ...(x.change_relation == null ? {} : { changeRelation: changeRelation(x.change_relation, builder) }) };
    const slot = /^review_(?:(s[0-9]{3})_)?investigate_[0-9]+$/.exec(item.id);
    if (!slot || item.task !== (slot[1] ? 'review.investigate.' + slot[1] : 'review.investigate') || item.id === id || places.length === 0 ||
      item.title.trim() === '' || item.condition.trim() === '' || item.impact.trim() === '') invalid();
    return item;
  });
  if (Number(builder) < 32 || out.length === 0 || !/^review_(s[0-9]{3}_)?investigate_[0-9]+$/.test(id)) invalid();
  return out;
}

// The reference reasons (internal/report/grade.go), in the order a reader sees them.
export const REFERENCE_REASONS = ['test_or_example_code', 'compiler_version_differs', 'repository_turned_off', 'extra_check', 'tidy_up', 'tool_low_severity', 'deprecated_api', 'noisy_rule',
  'less_complex', 'not_a_problem', 'merged_into_ai_item', 'unreviewed', 'recheck_refuted', 'recheck_fixed', 'recheck_inconclusive', 'recheck_not_done'] as const;
export const AREAS = ['static_analysis', 'structure', 'duplication', 'secrets', 'code_review'] as const;
export const graded = (builder: unknown) => typeof builder === 'string' && /^(?:3[6-9]|[4-9][0-9]|[1-9][0-9]{2,})$/.test(builder);
// The graded fields are read only from builder 36 on; the server's reader refuses them in an
// earlier revision, so the screen leaves them out there instead of reading them.
function referenceCode(v: unknown): string {
  const code = str(v);
  if (!(REFERENCE_REASONS as readonly string[]).includes(code)) invalid();
  return code;
}
// summary.areas (builder 36 on): the default list by area, the reference count split by reason and
// by area, and the one gap count every output shows.
export type AreaCounts = { [K in typeof AREAS[number]]: number } & {
  reference: number; byReason: Record<string, number>; byArea: Record<string, number>; gaps: number;
};
function splitCounts(v: unknown, codes: readonly string[]): Record<string, number> {
  const out: Record<string, number> = {};
  for (const [code, n] of Object.entries(v == null ? {} : object(v))) {
    if (!codes.includes(code) || count(n) < 1) invalid();
    out[code] = n as number;
  }
  return out;
}
function areaCounts(v: unknown): AreaCounts {
  const a = object(v);
  const byReason = splitCounts(a.reference_by_reason, REFERENCE_REASONS);
  const byArea = splitCounts(a.reference_by_area, AREAS);
  const out = { static_analysis: count(a.static_analysis), structure: count(a.structure), duplication: count(a.duplication),
    secrets: count(a.secrets), code_review: count(a.code_review), reference: count(a.reference), byReason, byArea, gaps: count(a.gaps) };
  const sum = (x: Record<string, number>) => Object.values(x).reduce((p, q) => p + q, 0);
  if (sum(byReason) !== out.reference || sum(byArea) !== out.reference) invalid();
  return out;
}
// aiReviewRan reports an AI review that ran, whole or in part (internal/report AIReviewRan).
export const aiReviewRan = (report: { aiReview: string }) => report.aiReview === 'performed' || report.aiReview === 'partial';
// sentReviewCalls is the number of model calls the run sent: a call that was never sent (no model
// configured, a provider failure earlier in the run) has no request digest (internal/report
// sentReviewCalls).
export const sentReviewCalls = (report: { calls: { requested?: boolean }[] }) => report.calls.filter(c => c.requested).length;
// noModel reports an AI review that did not run because no model was configured: a required review
// task says so and no call was sent (internal/report noModel).
export const noModel = (report: { aiReviewReasons: string[]; calls: { requested?: boolean }[] }) =>
  sentReviewCalls(report) === 0 && report.aiReviewReasons.includes('model_not_configured');
// modelInputSent reports a run that sent source to a model: its AI review ran or a call was sent.
export const modelInputSent = (report: { aiReview: string; calls: { requested?: boolean }[] }) => aiReviewRan(report) || sentReviewCalls(report) > 0;

function producer(v: unknown): 'tool' | 'model' {
  return v === 'tool' || v === 'model' ? v : invalid();
}

// leadRefinement reads the lineage of a refined investigation finding
// (builder 26 on): the follow-up task of the finding's own slot, an
// investigation candidate and a lead, as internal/report validates it.
function leadRefinement(v: unknown, id: string, builder: unknown): NonNullable<Finding['refinement']> {
  const x = object(v);
  const out = { task: str(x.task_key), candidate: str(x.candidate_id), lead: str(x.lead), originalTitle: str(x.original_title) };
  const slot = /^review_(?:(s[0-9]{3})_)?investigate_[0-9]+$/.exec(id);
  if (Number(builder) < 26 || !slot || out.task !== (slot[1] ? 'review.leads.' + slot[1] : 'review.leads') ||
    !/^investigate_[1-9][0-9]*$/.test(out.candidate) || !/^lead_[1-9]$/.test(out.lead) || out.originalTitle === '') invalid();
  return out;
}

// A package group names its targets at the end of go test. Do not
// expose the launcher, flags or a command's temporary directories here.
function testPart(key: string, argv: unknown): TestResult['part'] {
  const number = /^test\.go(?:\.m[0-9]{2,})?\.p0([1-8])$/.exec(key)?.[1];
  if (!number) return undefined;
  const targets: string[] = [];
  if (Array.isArray(argv)) {
    for (let i = argv.length - 1; i >= 0; i--) {
      const arg = argv[i];
      if (typeof arg !== 'string' || arg !== '.' && (!arg.startsWith('./') || !snapshotPath(arg.slice(2).replace(/\/\.\.\.$/, '')))) break;
      targets.push(arg);
    }
  }
  return { number: Number(number), targets: targets.reverse() };
}

function testDirectory(key: string, cwd: string, argv: unknown): string | null {
  if (cwd !== '.' && (cwd === '[REDACTED]' || !snapshotPath(cwd))) return null;
  if (key.split('.')[1] !== 'python' || !Array.isArray(argv)) return cwd;
  const end = argv.at(-2) === '-t' && argv.at(-1) === '.' ? argv.length - 2 : argv.length;
  const command = ['-m', 'unittest', 'discover', '--verbose', '-s'];
  if (end < 6 || !command.every((arg, i) => argv[end - 6 + i] === arg)) return cwd;
  const last = argv[end - 1];
  if (typeof last !== 'string') return cwd;
  const start = last.replace(/^\.\//, '');
  if (start === 'tests' || start.includes('[REDACTED]') || !snapshotPath(start)) return cwd;
  const path = cwd === '.' ? start : cwd + '/' + start;
  return snapshotPath(path) ? path : cwd;
}

export function parseAnalysisReport(
  value: unknown,
  expectedID: string,
): AnalysisReport {
  const r = object(value);
  if (
    r.schema_version !== '0.1' ||
    r.demo !== false ||
    r.run_id !== expectedID ||
    !['completed', 'partial', 'failed', 'cancelled'].includes(str(r.status))
  )
    invalid();
  const s = object(r.summary);
  const counts = {
    total: count(s.total_findings),
    actionable: count(s.actionable_findings),
    pending: count(s.pending_candidates),
    refuted: count(s.refuted_findings),
    raw: count(s.raw_observations),
    unresolved: s.unresolved_observations === undefined && r.overview == null ? 0 : count(s.unresolved_observations),
  };
  const builderVersion = r.builder != null ? object(r.builder).version : undefined;
  const builder18 = typeof builderVersion === 'string' && /^(?:1[89]|[2-9][0-9]|[1-9][0-9]{2,})$/.test(builderVersion);
  const pathClasses = typeof builderVersion === 'string' && /^(?:2[3-9]|[3-9][0-9]|[1-9][0-9]{2,})$/.test(builderVersion);
  const includesCode = r.export != null && object(r.export).include_code === true;
  const expandedDocuments = builder18 && includesCode;
  const findings = array(r.findings, v => finding(v, expandedDocuments, builderVersion, includesCode));
  // A new problem can be reported by multiple stages. Only actual
  // record pointers link another stage, not a command it happened to use.
  if (r.analysis != null && Array.isArray(r.artifacts)) {
    const byTask = new Map(STAGE_IDS.map(stage => ['stage.' + stage, stage] as const));
    const stages = new Map<string, StageID>();
    for (const artifact of r.artifacts) {
      const stage = byTask.get(artifact?.task_key);
      if (stage && typeof artifact.id === 'string') stages.set(artifact.id, stage);
    }
    for (const { problem, evidence } of findings) {
      if (!problem || problem.earlier) continue;
      for (const e of evidence) {
        const stage = e.kind === 'tool' && e.artifact && stages.get(e.artifact);
        if (stage && stage !== problem.stage && !problem.alsoRecorded?.includes(stage)) (problem.alsoRecorded ??= []).push(stage);
      }
    }
  }
  let unresolved = 0;
  const observations = array(r.observations, (v) => {
    const o = object(v),
      loc = o.location == null ? null : object(o.location);
    if (o.evidence_state !== 'verified_against_source_manifest') unresolved++;
    const location = loc ? { path: str(loc.path), start: count(loc.start_line), end: count(loc.end_line) } : null;
    return {
      id: str(o.id),
      rule: str(o.rule_id),
      tool: nullable(o.tool),
      message: nullable(o.raw_message),
      state: str(o.location_state),
      evidenceState: nullable(o.evidence_state),
      path: location ? location.path + ':' + location.start : null,
      location,
      severity: nullable(o.raw_severity),
      suppressed: o.suppressed === true,
      ...(o.reference == null || !graded(builderVersion) ? {} : { reference: referenceCode(o.reference) }),
      ...(o.judgement == null ? {} : { judgement: (() => {
        const j = object(o.judgement);
        return { verdict: str(j.verdict), reason: str(j.reason), ...(j.finding_id == null ? {} : { finding: str(j.finding_id) }) };
      })() }),
      pathClass: o.path_class === undefined ? null : (() => {
        const c = str(o.path_class);
        // Only builder 23 on, only for a located observation, one of the five classes.
        if (!pathClasses || !location || !['test', 'example', 'benchmark', 'generated', 'vendored'].includes(c)) invalid();
        return c;
      })(),
      related: array(o.related_locations ?? [], item => {
        const note = object(item);
        const kind = str(note.kind);
        const state = str(note.location_state);
        const excerpt = parseExcerpt(note.excerpt);
        const loc = note.location == null ? null : object(note.location);
        const position = loc && { path: str(loc.path), start: count(loc.start_line), end: count(loc.end_line) };
        if (!['reported_position', 'tool_note', 'condition_assumption', 'assumed_branch', 'tool_flow_step'].includes(kind) ||
          Boolean(position) !== (state === 'resolved') || loc && loc.snapshot_id !== object(r.inputs).snapshot_id ||
          position && (position.start < 1 || position.end < position.start) ||
          excerpt && (!position || !excerptFits(excerpt, position.start, position.end, false))) invalid();
        return { kind, message: nullable(note.raw_message), location: position, state, excerpt };
      }),
      metric: o.metric == null ? null : (() => {
        const m = object(o.metric);
        const name = str(m.name);
        const metric = { name, value: count(m.value), threshold: count(m.threshold), unit: str(m.unit),
          excerpt: parseExcerpt(m.excerpt), counterpartExcerpt: parseExcerpt(m.counterpart_excerpt) };
        if (m.counterpart === undefined) return metric;
        const other = object(m.counterpart);
        const counterpart = { path: str(other.path), start: count(other.start_line), end: count(other.end_line) };
        if (name !== 'duplicated_lines' || other.snapshot_id !== object(r.inputs).snapshot_id ||
          counterpart.start < 1 || counterpart.end < counterpart.start) invalid();
        return { ...metric, counterpart };
      })(),
    };
  });
  const metricObservations = s.metric_observations == null ? 0 : count(s.metric_observations);
  const priorities = array(s.priorities ?? [], str);
  if (
    !priorities.every((id) => findings.some((f) => f.id === id)) ||
    findings.length !== counts.total ||
    counts.raw !== observations.length ||
    (r.overview != null && counts.unresolved !== unresolved) ||
    metricObservations !== observations.filter((o) => o.metric !== null).length
  )
    invalid();
  const coverage = object(r.coverage);
  const aiReview = object(coverage.ai_review);
  const input = object(r.inputs);
  const commit = nullable(input.commit_sha);
  const sourceCredential = input.source_credential == null ? undefined : (() => {
    const c = object(input.source_credential);
    if (input.source_kind !== 'git') invalid();
    return { kind: str(c.kind), host: str(c.host) };
  })();
  const project = r.project == null ? undefined : (() => {
    const p = object(r.project);
    return { name: str(p.name), source: nullable(p.source), start: nullable(p.started_at), finish: nullable(p.finished_at) };
  })();
  for (const observation of observations) {
    if (observation.related.length > 64 || observation.related.length > 0 &&
      (!['cpp.cppcheck', 'cpp.clang_tidy', 'cpp.gcc_analyzer', 'any.opengrep'].includes(observation.tool ?? '') ||
        observation.related.some(note => !includesCode && (note.message !== null || note.excerpt !== null)))) invalid();
    const metric: Observation['metric'] = observation.metric;
    if (!metric) continue;
    for (const [excerpt, place] of [[metric.excerpt, observation.location], [metric.counterpartExcerpt, metric.counterpart]] as const) {
      if (excerpt && (!includesCode || !place || observation.evidenceState !== 'verified_against_source_manifest' ||
        !excerptFits(excerpt, place.start, place.end, false))) invalid();
    }
  }
  const sections = parseSections(r, observations.map(o => o.id), findings.map(f => f.id), counts.total, includesCode, expandedDocuments);
  const observationByID = new Map(observations.map(o => [o.id, o]));
  for (const f of findings) {
    const o = observationByID.get(f.observations[0]);
    if (f.validation === 'unreviewed' && o?.tool && !o.metric) {
      f.displayTitle = diagnosticFindingTitle(f.title, o.tool, o.rule, o.message);
    }
  }
  const modelFindings = new Set(sections?.codeReview.findings);
  const builder31 = typeof builderVersion === 'string' && /^(?:3[1-9]|[4-9][0-9]|[1-9][0-9]{2,})$/.test(builderVersion);
  for (const finding of findings) {
    for (const evidence of finding.evidence) {
      if (evidence.excerpt && (!includesCode || !evidence.lines || (evidence.kind !== 'code' && evidence.kind !== 'document') ||
        !excerptFits(evidence.excerpt, evidence.lines.start, evidence.lines.end, modelFindings.has(finding.id)))) invalid();
    }
    const cited = finding.evidence.filter(e => e.path !== undefined && (e.kind === 'code' || e.kind === 'document'));
    if (builder31 && includesCode && finding.validation === 'supported' && modelFindings.has(finding.id) &&
        cited.length > 0 && cited.every(e => !e.excerpt)) finding.citedTextAbsent = true;
  }
  const head = r.pull_request == null ? null : nullable(object(r.pull_request).head_repository);
  const changeScope = r.pull_request == null || object(r.pull_request).change == null ? undefined : parseChangeScope(object(r.pull_request).change, builderVersion);
  const tasks = array(r.tasks, (v) => {
    const task = object(v);
    return { key: str(task.key), status: str(task.status), reason: nullable(task.reason), required: task.required_for_verdict === true };
  });
  // The profiles whose runs have the platform's test tasks (internal/report readsTests): a staged run
  // has them from its first builder on.
  const readsTests = input.profile === 'with-tests' || input.profile === 'stages' && Number(builderVersion) >= 43;
  const executions = new Map<string, Record<string, unknown>>();
  const caseResults = new Map<string, CaseResults>();
  const failedTests = new Map<string, GoTestFailure[]>();
  for (const execution of array(r.executions ?? [], object)) {
    if (execution.test_cases !== undefined) {
      const key = str(execution.task_key);
      if (!readsTests || !builder18 || Number(builderVersion) < 19 || !key.startsWith('test.') ||
          execution.name !== 'test.run' || execution.cleanup !== 'confirmed' || execution.status !== 'exited' ||
          execution.stdout_truncated !== false || execution.stderr_truncated !== false ||
          typeof execution.exit_code !== 'number' || !Number.isSafeInteger(execution.exit_code) || execution.exit_code < 0 ||
          !tasks.some(task => task.key === key) || executions.has(key)) invalid();
      caseResults.set(key, parseCaseResults(execution.test_cases, includesCode));
    }
    if (execution.name === 'test.run') {
      const key = str(execution.task_key);
      if (failedTests.has(key) || executions.has(key) && (caseResults.has(key) || execution.go_test_failures !== undefined)) invalid();
      executions.set(key, execution);
    }
    if (execution.go_test_failures === undefined) continue;
    const key = str(execution.task_key);
    const exit = execution.exit_code;
    const cwd = str(execution.cwd);
    if (!readsTests || coverage.test_status !== 'failed' || !builder18 ||
      execution.name !== 'test.run' || !/^test\.go(?:\.m[0-9]{2,})?(?:\.p0[1-8])?$/.test(key) || execution.status !== 'exited' || execution.cleanup !== 'confirmed' ||
      typeof exit !== 'number' || !Number.isSafeInteger(exit) || exit < 1 || (cwd !== '.' && (cwd === '[REDACTED]' || !snapshotPath(cwd))) ||
      !tasks.some(task => task.key === key && task.status === 'failed' && ['test_command_failed', 'test_dependencies_unavailable'].includes(task.reason ?? '')) || failedTests.has(key)) invalid();
    const failures = array(execution.go_test_failures, value => {
      const record = object(value);
      const path = str(record.path);
      const line = count(record.line);
      const name = record.name === undefined ? undefined : str(record.name);
      const validName = name !== undefined && /^Test(?!\p{Ll})[\p{L}\p{Nd}_]*(?![\s\S])/u.test(name) && new TextEncoder().encode(name).length <= 128;
      if (!snapshotPath(path) || !path.endsWith('_test.go') || line < 1 || cwd !== '.' && !path.startsWith(cwd + '/') ||
        (includesCode ? !validName : name !== undefined)) invalid();
      return { name, path, line };
    });
    if (!failures.length || failures.length > 64 || includesCode &&
      new Set(failures.map(failure => JSON.stringify([failure.name, failure.path, failure.line]))).size !== failures.length) invalid();
    failedTests.set(key, failures);
  }
  const testResults = readsTests ? (() => {
    return {
      status: str(coverage.test_status),
      tasks: tasks.filter(task => task.key.startsWith('test.')).map((task): TestResult => {
        const e = executions.get(task.key);
        const exit = typeof e?.exit_code === 'number' && Number.isSafeInteger(e.exit_code) ? e.exit_code : null;
        const confirmed = e?.status === 'exited' && e.cleanup === 'confirmed' && exit !== null && exit >= 0;
        const failed = exit !== 0 || task.reason === 'test_suite_failed' || (caseResults.get(task.key)?.failed ?? 0) > 0;
        const result = confirmed && task.status === 'succeeded' && exit === 0 ? 'passed' :
          confirmed && task.status === 'failed' && failed && task.reason !== 'no_tests_executed' ? 'failed' : 'unverified';
        const cwd = typeof e?.cwd === 'string' ? e.cwd : '';
        const directory = testDirectory(task.key, cwd, e?.argv);
        return { ...task, part: testPart(task.key, e?.argv), attempted: e !== undefined, directory, exit, result, failures: failedTests.get(task.key) ?? [], cases: caseResults.get(task.key) };
      }),
    };
  })() : undefined;
  function metric(key: string) {
    return coverage[key] == null ? null : count(coverage[key]);
  }
  return {
    scope: {
      inventory: metric('inventory_files'),
      processed: metric('tool_processed_files'),
      exposed: metric('llm_exposed_files'),
    },
    calls: array(coverage.review_calls ?? [], (v) => {
      const c = object(v);
      return {
        role: str(c.role),
        requested: typeof c.request_sha256 === 'string' && c.request_sha256.length > 0,
        purpose: nullable(c.purpose) ?? undefined,
        model: str(c.model),
        version: str(c.opencode_version),
        outcome: str(c.outcome),
        pack: str(c.pack_sha256),
        ...(typeof c.provider_status === 'number' ? { providerStatus: count(c.provider_status) } : {}),
        ...(typeof c.provider_error === 'string' && providerErrors.includes(c.provider_error) ? { providerError: c.provider_error } : {}),
        ...(c.provider_failure_earlier === true ? { providerEarlier: true } : {}),
      };
    }),
    project,
    commit,
    ...(sourceCredential ? { sourceCredential } : {}),
    includesCode,
    sourceBase: includesCode && input.source_kind === 'git' ? pinnedSourceBase(project?.source, commit, head) : undefined,
    ...(changeScope ? { changeScope } : {}),
    // An earlier builder never wrote the section; one relabelled to it is not shown.
    ...(r.repository_settings == null || Number(builderVersion) < 34 ? {} : { repositorySettings: parseRepositorySettings(r.repository_settings) }),
    published: nullable(r.created_at),
    runID: expectedID,
    revision: count(r.revision),
    snapshot: str(input.snapshot_id),
    status: str(r.status),
    verdict: str(r.quality_verdict),
    scopeMode: nullable(coverage.scope_mode) ?? undefined,
    testStatus: nullable(coverage.test_status) ?? undefined,
    aiReview: str(aiReview.status),
    aiReviewReasons: [
      ...array(aiReview.required_tasks ?? [], task => nullable(object(task).reason)),
      nullable(aiReview.reason),
    ].filter((reason): reason is string => Boolean(reason)),
    counts,
    metricObservations,
    priorities,
    ...(s.areas == null || !graded(builderVersion) ? {} : { areas: areaCounts(s.areas) }),
    findings,
    observations,
    tasks,
    testResults,
    limitations: array(r.limitations, str),
    sections,
    ...(r.analysis == null ? {} : { analysis: parseStagedAnalysis(r.analysis, findings, includesCode, Number(builderVersion), tasks.some(t => t.key === 'stage.judgment')) }),
  };
}

export { reportURL, analysisFileURL } from './reportLinks';
