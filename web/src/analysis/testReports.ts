// Reports of staged runs for the tests of the screen and the stubbed browser: the repository's
// example (examples/report-stages.json) as it is, with no problem found, and with the tools' results
// alone. Each is a copy; the example is handed in because the browser specs read it from the disk.
/* eslint-disable @typescript-eslint/no-explicit-any */
type Json = any;
const copy = (d: Json): Json => JSON.parse(JSON.stringify(d));

export function stagedReport(example: Json, runID = 'run-staged'): Json {
  const d = copy(example);
  d.demo = false;
  d.run_id = runID;
  // As the report of a Git project reads: its address, its commit and when it ran, an analysis that
  // went on from another the day after it.
  const day = d.analysis?.earlier ? '2026-12-23' : '2026-12-22';
  d.project = { ...d.project, source: 'https://github.com/example-org/reading-room', started_at: `${day}T01:00:00Z`, finished_at: `${day}T03:12:00Z` };
  d.inputs = { ...d.inputs, source_kind: 'git', commit_sha: '4f9c2d1e8a7b6c5d4e3f2a1b0c9d8e7f6a5b4c3d' };
  return d;
}

// One confirmed issue cited in the lead is outside the priority cards.
export function reportWithFoldedSource(example: Json): Json {
  const d = stagedReport(example, 'run-folded-source');
  const x = d.analysis.assessment;
  const id = 'problem_extend-closed';
  const finding = d.findings.find((f: Json) => f.id === id);
  finding.severity = 'medium';
  finding.problem.occurs = 'rare';
  d.analysis.priorities = d.analysis.priorities.filter((p: Json) => p.finding_id !== id);
  x.actions = x.actions.filter((key: string) => key !== id);
  d.summary.priorities = [...x.actions];
  d.overview.opening.actions = [...x.actions];
  const group = d.analysis.results.error;
  group.folded = 1;
  group.finding_ids = [...x.actions, ...x.investigate, id];
  x.cases = group.finding_ids.map((key: string) => x.cases.find((c: Json) => c.finding_id === key));
  return d;
}

// A confirmed result and an unresolved question about the same behavior.
// Both stay in the folded list and are individually addressable.
export function reportWithRelatedQuestion(example: Json): Json {
  const d = reportWithFoldedSource(example);
  d.run_id = 'run-related';
  const x = d.analysis.assessment;
  const confirmed = d.findings.find((f: Json) => f.id === 'problem_extend-closed');
  const pending = d.findings.find((f: Json) => f.id === x.investigate[0]);
  pending.severity = 'medium';
  pending.title = '이용자 화면에서도 반납한 책을 연장할 수 있는지 확인이 필요합니다';
  pending.locations = copy(confirmed.locations);
  pending.evidence[0].location = copy(pending.locations[0]);
  pending.problem.occurs = 'rare';
  const question = x.cases.find((c: Json) => c.finding_id === pending.id);
  question.related_finding_id = confirmed.id;
  x.investigate = [];
  d.analysis.results.error.folded = 2;
  d.analysis.results.error.unconfirmed = 0;
  return d;
}

// Every stage ran and nothing was found: every item says what was looked at.
export function reportWithoutProblems(example: Json, runID = 'run-clean'): Json {
  const d = stagedReport(example, runID);
  const a = d.analysis;
  Object.assign(d, { status: 'completed', quality_verdict: 'no_actionable_findings' });
  a.overview = '책방의 책과 대여를 관리하는 웹 앱이다. 문서대로 설치되고 점검한 기능이 모두 된다.';
  a.priorities = [];
  for (const s of a.stages) {
    s.status = 'done';
    delete s.reason;
    delete s.unblock;
    s.recorded = true;
    s.counts.problems = 0;
    s.counts.commands_failed = 0;
    if (s.records?.judgements) s.records.judgements = [];
    for (const c of s.records?.concurrent_checks ?? []) { Object.assign(c, { result: 'correct', actual: c.expected }); delete c.problem_ids; }
  }
  const full = (looked: Json[]) => looked.map(l => ({ ...l, done: Math.max(l.total, 3), total: Math.max(l.total, 3) }));
  for (const item of ['error', 'vulnerability', 'doc_gap', 'improvement']) {
    const r = a.results[item];
    Object.assign(r, { count: 0, unconfirmed: 0, finding_ids: [], wrong_finding_ids: [], looked_at: full(r.looked_at) });
    delete r.text;
    delete r.folded;
  }
  const n = a.checklist.length;
  Object.assign(a.results.implementation, { works: n, broken: 0, unchecked: 0, looked_at: full(a.results.implementation.looked_at), text: '점검한 기능이 모두 되었다.' });
  a.results.not_done = { count: 0, not_applicable: [], parts: [] };
  a.results.doc_gap.promises = { met: a.promises.length, partial: 0, different: 0, missing: 0, not_tried: 0 };
  for (const p of a.promises) Object.assign(p, { result: 'met', finding_ids: [], locations: p.locations.length ? p.locations : [{ path: 'app/main.py', start_line: 1, end_line: 1 }] });
  for (const c of a.checklist) {
    Object.assign(c, { level: 'works', finding_ids: [] });
    Object.assign(c.test, { result: 'pass' });
    for (const check of [c.code_review.errors, c.code_review.security]) Object.assign(check, { result: 'clear', note: '문제를 찾지 못했다' });
    c.app.result = 'pass';
    for (const check of c.app.checks) check.result = 'pass';
  }
  // The platform's run of the project's own tests ends well too.
  Object.assign(d.tasks.find((x: Json) => x.key === 'test.python'), { status: 'succeeded', reason: null });
  const run = d.executions.find((x: Json) => x.name === 'test.run');
  Object.assign(run, { exit_code: 0, test_cases: { ...run.test_cases, counts: { passed: 14, failed: 0, skipped: 1 }, cases: run.test_cases.cases.filter((c: Json) => c.status !== 'failed') } });
  d.coverage.test_status = 'passed';
  for (const o of d.observations) if (o.judgement) o.judgement = { verdict: 'skip', reason: '실제로 지나지 않는 줄이다' };
  return toolFindingsOnly(d);
}

// The findings of the tools without the problems the stages recorded.
function toolFindingsOnly(d: Json): Json {
  const kept = new Set<string>();
  d.findings = d.findings.filter((f: Json) => { if (f.problem) return false; kept.add(f.id); return true; });
  d.code_review.finding_ids = d.code_review.finding_ids.filter((id: string) => kept.has(id));
  const opening = d.overview.opening;
  for (const list of ['actions', 'candidates', 'secondary', 'remaining_priorities']) opening[list] = opening[list].filter((id: string) => kept.has(id));
  opening.lead = opening.actions.length ? 'actions' : 'candidates';
  Object.assign(d.overview.sections.find((s: Json) => s.key === 'code_review').counts, { actionable: 0, findings: d.code_review.finding_ids.length, refuted: 0 });
  d.summary = { ...d.summary, actionable_findings: 0, pending_candidates: kept.size, refuted_findings: 0, total_findings: kept.size,
    priorities: d.summary.priorities.filter((id: string) => kept.has(id)) };
  return d;
}

const NO_MODEL = { reason: '모델이 설정되어 있지 않다', unblock: '관리자가 설정에서 모델을 연결한 다음 다시 분석한다' };
const TOOL_STAGES = ['environment', 'static_analysis', 'structure'];

// No model was connected: the tools' results are there, ten stages were not done. With
// everyStage no stage left a record of its own.
export function reportOfTools(example: Json, { runID = 'run-tools', everyStage = false } = {}): Json {
  const d = stagedReport(example, runID);
  const a = d.analysis;
  delete a.overview;
  Object.assign(a, { priorities: [], checklist: [], promises: [], recipes: [], commands: [] });
  for (const s of a.stages) {
    const part = !everyStage && TOOL_STAGES.includes(s.id);
    Object.assign(s, part ? { status: 'partial', reason: '모델이 설정되어 있지 않아 도구의 결과만 있다', unblock: NO_MODEL.unblock }
      : { status: 'not_done', ...NO_MODEL, recorded: false, records: {} });
    if (!part) { delete s.started_at; delete s.ended_at; }
    Object.assign(s.counts, { conversations: 0, commands: 0, commands_failed: 0, screens: 0, problems: 0, records: part ? s.counts.records : 0 });
  }
  // The tools' results are still there to read.
  const none = (looked: Json[]) => looked.map(l => ({ ...l, done: 0, total: l.unit === 'tool_results' ? l.total : 0 }));
  for (const item of ['error', 'vulnerability', 'doc_gap', 'improvement']) {
    const r = a.results[item];
    Object.assign(r, { count: 0, unconfirmed: 0, finding_ids: [], wrong_finding_ids: [], looked_at: none(r.looked_at) });
    delete r.text;
    delete r.folded;
  }
  a.results.doc_gap.promises = { met: 0, partial: 0, different: 0, missing: 0, not_tried: 0 };
  a.results.implementation = { count: 0, works: 0, broken: 0, unchecked: 0, looked_at: none(a.results.implementation.looked_at) };
  const open = a.stages.filter((s: Json) => s.status !== 'done');
  a.results.not_done = { count: open.length, not_applicable: [], parts: open.map((s: Json) => ({ kind: 'stage', stage: s.id, reason: s.reason, unblock: s.unblock })) };
  for (const o of d.observations) delete o.judgement;
  return toolFindingsOnly(d);
}

// What a saved output holds: longer than the screen shows at once.
export const SAVED_OUTPUT = Array.from({ length: 90 }, (_, i) => i === 0 ? '$ pytest -q' : `tests/test_loans.py::test_${String(i).padStart(2, '0')} PASSED`).join('\n') + '\n';
// A drawn screen of 390 by 300 stands in for the saved pictures.
export const SAVED_SCREEN = `<svg xmlns="http://www.w3.org/2000/svg" width="390" height="300"><rect width="390" height="300" fill="#fff"/><rect width="390" height="44" fill="#2f5d50"/><text x="16" y="28" fill="#fff" font-size="16">책방</text><g fill="#dfe6e3"><rect x="16" y="64" width="250" height="18"/><rect x="16" y="100" width="210" height="18"/><rect x="16" y="136" width="230" height="18"/></g><g fill="#2f5d50"><rect x="300" y="62" width="74" height="24"/><rect x="300" y="98" width="74" height="24"/><rect x="300" y="134" width="74" height="24"/></g></svg>`;

// The comparison of a staged report with an earlier one: every problem of this report is in both but
// the first, which is new. Of an analysis that went on from another the new ones are those it says
// so of, and a fixed one stands only with the earlier report.
export function stagedComparison(report: Json, baseline: Json | null): Json {
  const finding = (f: Json) => ({ finding_id: f.id, path: f.locations[0]?.path ?? '', start_line: f.locations[0]?.start_line ?? 0, end_line: f.locations[0]?.end_line ?? 0,
    severity: f.severity, validation: f.validation, category: f.category, disposition: 'open' });
  const tools = baseline !== null && !baseline.analysis;
  const known = report.findings.filter((f: Json) => f.fingerprint);
  const isNew = (f: Json, i: number) => report.analysis?.earlier ? f.problem && !f.problem.earlier : i === 0;
  const rows = (tools ? known.filter((f: Json) => !f.problem) : known).map((f: Json, i: number) => ({ f, state: f.problem?.verdict === 'fixed' ? 'resolved_observed' : isNew(f, i) ? 'new' : 'persisting' }));
  const counted = (state: string) => baseline ? rows.filter((x: Json) => x.state === state).length : 0;
  const states = new Map(rows.map(({ f, state }: Json) => [f.id, state]));
  const totals = { total_findings: report.summary.total_findings, actionable_findings: report.summary.actionable_findings,
    pending_candidates: report.summary.pending_candidates, refuted_findings: report.summary.refuted_findings, hidden_findings: 0 };
  const before = new Map((baseline?.analysis?.stages ?? []).map((s: Json) => [s.id, s.status]));
  return {
    run_id: report.run_id, project_id: 'p1', revision: report.revision, report_created_at: report.created_at,
    baseline: baseline && { run_id: baseline.run_id, report_created_at: baseline.created_at, revision: 1, selection: 'default' },
    comparable: baseline !== null, not_comparable_reason: baseline ? null : 'no_baseline', compared: tools ? 'tool_results' : 'all_results',
    differences: tools ? [{ key: 'profile', baseline: 'deep-review', current: 'stages' }] : [],
    stages: before.size ? report.analysis.stages.map((s: Json) => ({ id: s.id, title: s.title, baseline: before.get(s.id) ?? null, current: s.status })) : [],
    counts: { absent_unverified: 0, changed: 0, new: counted('new'), persisting: counted('persisting'), resolved_observed: counted('resolved_observed') },
    entries: baseline ? rows.map(({ f, state }: Json) => ({ fingerprint: f.fingerprint, state, reason: null, ambiguous: false, producer: f.problem ? 'model' : 'tool',
      analyzer: f.fingerprint_basis?.analyzer ?? 'codeye', rule: f.fingerprint_basis?.rule ?? 'rule', paths: f.locations.slice(0, 1).map((l: Json) => l.path),
      current: state === 'resolved_observed' ? [] : [finding(f)], baseline: state === 'new' ? [] : [finding(f)], changes: [], move_candidates: [], review: null })) : [],
    unidentified: { current: 0, baseline: 0 },
    findings: known.map((f: Json) => ({ finding_id: f.id, fingerprint: f.fingerprint, state: baseline ? states.get(f.id) ?? null : null, publication_disposition: 'open', current_disposition: 'open', review_match: 'none', review: null })),
    summary: { at_publication: totals, current: totals },
    can_review: true, checked_at: report.created_at,
  };
}
