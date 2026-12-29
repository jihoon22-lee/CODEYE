// Made-up API answers for every screen of the web app (the project list and its tabs, a running run and
// a finished run with its report and comparison, the tools, the account, the administrator's tabs and the
// sign-in), so the built web app can be opened in a browser without a service. Most answers are the
// repository's examples (examples/*.json) with the example names of this file.
import { existsSync, readFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import { SAVED_OUTPUT, SAVED_SCREEN, reportOfTools, reportWithFoldedSource, reportWithRelatedQuestion, reportWithoutProblems, stagedComparison, stagedReport } from '../src/analysis/testReports';

const T0 = Date.now();
const ago = (ms: number) => new Date(T0 - ms).toISOString();
const MIN = 60_000, HOUR = 3_600_000;

// An administrator: the run screen then also offers the folded restart command inside the hints.
export const SESSION = { user_id: '11111111-2222-4333-8444-555555555555', csrf_token: 'x', expires_at: '2099-01-01T00:00:00Z',
  username: null, email: 'dana@example.com', display_name: 'Dana', is_admin: true, must_change_password: false, has_password: true };

type Stage = Record<string, unknown> & { key: string; state: string };
const stage = (key: string, state: string, o: Record<string, unknown> = {}): Stage => ({ key, state, planned: 1, finished: state === 'succeeded' ? 1 : 0,
  succeeded: state === 'succeeded' ? 1 : 0, counts: {}, reasons: [], started_at: null, finished_at: null, ...o });

// A running run with a skipped, a partial and a failed stage: the markers the screens must keep in view.
const STAGES_RUNNING = [
  stage('source', 'succeeded', { planned: null, started_at: ago(9 * MIN), finished_at: ago(8.8 * MIN) }),
  stage('environment', 'succeeded', { started_at: ago(8.7 * MIN), finished_at: ago(8.2 * MIN) }),
  stage('documents', 'skipped', { finished: 1, counts: { skipped_policy: 1 }, reasons: ['no_documents'], finished_at: ago(8.2 * MIN) }),
  stage('static_analysis', 'partial', { planned: 6, finished: 4, succeeded: 3, counts: { failed: 1 }, reasons: ['staticcheck_failed'], started_at: ago(8 * MIN) }),
  stage('build', 'failed', { planned: 1, finished: 1, counts: { failed: 1 }, reasons: ['toolchain_unavailable'], started_at: ago(7 * MIN), finished_at: ago(6 * MIN) }),
  stage('code_review', 'running', { planned: 6, finished: 2, succeeded: 2, started_at: ago(5 * MIN) }),
  stage('report', 'waiting', { planned: null }),
];
const STAGES_DONE = STAGES_RUNNING.map(s => s.state === 'running'
  ? { ...s, state: 'partial', finished: 6, succeeded: 5, counts: { failed: 1 }, reasons: ['review_answer_rejected'], finished_at: ago(10 * MIN) }
  : s.key === 'report' ? { ...s, state: 'succeeded', finished: 1, succeeded: 1, started_at: ago(9 * MIN), finished_at: ago(8.5 * MIN) } : s);

const progress = (stages: Stage[], o: Record<string, unknown>) => ({ stage: 'running', plan_revision: 2, completed_tasks: 18, total_tasks: 31, estimated_percent: 58,
  waiting_reason: null, planned_weight: 40, finished_weight: 23, weight_basis: 'mixed', plan_changes: [], detail: 'recorded', stages,
  last_event_at: ago(40_000), checked_at: ago(10_000), ...o });

export const RUN_RUNNING = { id: 'run-live', project_id: 'p1', status: 'running', version: 31, event_sequence: 120,
  trigger: { kind: 'manual' }, created_at: ago(9.5 * MIN), started_at: ago(9 * MIN), finished_at: null, duration_seconds: null,
  snapshot_id: 'snap-live-0001', quality_verdict: null, progress: progress(STAGES_RUNNING, {}) };
export const RUN_DONE = { id: 'run-done', project_id: 'p1', status: 'partial', version: 44, event_sequence: 210,
  trigger: { kind: 'manual' }, created_at: ago(2 * HOUR), started_at: ago(2 * HOUR - 20_000), finished_at: ago(2 * HOUR - 11 * MIN), duration_seconds: 640,
  snapshot_id: 'snap-done-0001', quality_verdict: 'attention_required', report: { revision: 1 },
  progress: progress(STAGES_DONE, { stage: 'done', completed_tasks: 31, total_tasks: 31, estimated_percent: 100, finished_weight: 40 }) };

const analysis = { send_source_to_model: true, run_build_scripts: false, fetch_dependencies: true };
const projectBase = { revision: 3, source_status: 'verified', capability_gaps: ['source_access_unverified'], role: 'owner', can_run: true, can_manage: true, can_delete: true, analysis };
const git = (repo: string, branch = 'main') => ({ kind: 'git', provider_id: 'gh', repository_url: repo, branch });
const act = (run: unknown, stages: Stage[], o: Record<string, unknown> = {}) => ({ run, other_active_runs: 0, detail: 'recorded', stages, last_event_at: null, checked_at: null, last_report: null, ...o });
const published = (id: string, h: number) => ({ run_id: id, revision: 1, published_at: ago(h * HOUR) });
export const PROJECTS = [
  { ...projectBase, id: 'p1', name: 'billing-gateway', source: git('https://github.com/example-org/billing-gateway'), last_run: { id: 'run-live', status: 'running' },
    activity: act({ id: 'run-live', status: 'running', requested_at: ago(9.5 * MIN) }, STAGES_RUNNING, { last_report: published('run-done', 2) }) },
  { ...projectBase, id: 'p2', name: 'order-service', source: git('https://github.com/example-org/order-service'), last_run: { id: 'r2', status: 'partial' },
    activity: act({ id: 'r2', status: 'partial', requested_at: ago(5 * HOUR) }, STAGES_DONE, { last_report: published('r2', 5) }) },
  { ...projectBase, id: 'p4', name: 'infra-tools', source: { kind: 'local', source_root_id: 'root1', relative_path: 'team/infra-tools' }, last_run: { id: 'r4', status: 'failed' },
    activity: act({ id: 'r4', status: 'failed', requested_at: ago(30 * HOUR) }, [STAGES_DONE[0]!, { ...STAGES_DONE[1]!, state: 'failed', reasons: ['toolchain_unavailable'] }]) },
  { ...projectBase, id: 'p6', name: 'notification-worker-with-a-rather-long-project-name', source: git('https://github.com/example-org/notification-worker-with-a-rather-long-project-name'),
    last_run: null, role: 'viewer', can_run: false, can_manage: false, activity: act(null, [], { detail: null }) },
];

// One option the service does not offer, so the start form has a limit to show.
export const SETUP = { is_admin: true, service_origin: null, model: { configured: true, id: 'Local LLM', probe: 'ok' }, git: { available: true, hosts: ['github.com'] },
  readable_folders: ['/srv/projects'], analysis_defaults: { local: analysis, git: analysis },
  available: { git_url: { available: true, reason: null }, local_path: { available: true, reason: null }, pull_requests: { available: true, reason: null },
    model_review: { available: true, reason: null }, build_scripts: { available: false, reason: 'not_offered' }, fetch_dependencies: { available: true, reason: null } },
  tools: null, github: null, offline: false,
  github_connections: [{ enabled: true, host: 'github.com', token: true, account: 'example-platform', source: null, reason: null }] };

// examples/*.json with the example organisation and host of these screens.
function example(name: string) {
  const text = readFileSync(new URL(`../../examples/${name}`, import.meta.url), 'utf8')
    .replaceAll('acme/', 'example-org/').replaceAll('.example.test', '.example.com').replaceAll('@example.test', '@example.com')
    .replaceAll('octo-platform', 'example-platform').replaceAll('/home/codeye', '/srv/example').replaceAll('/home/user', '/srv/example');
  return JSON.parse(text);
}

export function report() {
  const d = JSON.parse(readFileSync(new URL('../../examples/report.json', import.meta.url), 'utf8'));
  d.demo = false;
  d.run_id = 'run-done';
  return d;
}

// The administrator's service tab: the address to share (with its copy button) and the switches.
export const SETTINGS = { agent_queue: example('agent-queue.json'), others_model_review: true, others_build_scripts: false, schedule_skip_unchanged: true, schedule_skip_max_age_hours: 168,
  updated_at: ago(HOUR), service_origin: 'https://codeye.example.com', service_addresses: [{ origin: 'https://codeye.example.com', kind: 'configured' }],
  // A certificate inside the 30-day warning, one automatic recovery after the OOM kill, a failed one and the watch giving up.
  tls: { path: '/home/svc/.config/codeye/tls/codeye.example.com.crt', state: 'expiring', not_after: ago(-21 * 24 * HOUR), days_remaining: 21, subject: 'CN=codeye.example.com', position: 1, chain_length: 1 },
  self_recovery: {
    recoveries: [
      { noticed_at: ago(2 * HOUR), found: ['agent'], unit_result: null, action: 'reload_unit', outcome: 'failed', finished_at: ago(2 * HOUR - 60_000), running_again_at: null,
        detail: 'systemctl --user reload codeye.service failed (exit 1); still not running: agent' },
      { noticed_at: ago(26 * HOUR), found: ['unit_failed', 'postgres', 'controller', 'agent'], unit_result: 'oom-kill', action: 'start_unit', outcome: 'recovered',
        finished_at: ago(26 * HOUR - 40_000), running_again_at: ago(26 * HOUR - 40_000) },
    ],
    operator_stop: null, gave_up: { at: ago(HOUR), reason: 'repeated_failures', attempts: 3 }, record_unreadable: false,
  } };
export const RETENTION = { mode: null, every_seconds: null, older_than_seconds: null, controller: null, nodes: [],
  files_queued: 0, files_failed: 0, deletions_running: 0, deletions_failed: 0 };

// A member without the administrator role: no admin menu, no tool paths, no restart command.
export const MEMBER = { ...SESSION, user_id: '0b5f3c1e-7d2a-4c11-9a63-2f0e5b8d4a10', email: 'erin@example.com', display_name: 'Erin', is_admin: false };

// The tools screen: examples/tools.json with a missing and an unusable tool, the languages of the user's projects.
const SETUP_TOOLS = () => {
  const found = example('tools.json');
  const tools = (found.tools as Record<string, unknown>[]).map(x => Object.fromEntries(['name', 'status', 'version', 'path', 'hint', 'reason']
    .filter(k => typeof x[k] === 'string').map(k => [k, x[k]])));
  return { ...SETUP, tools: { detected_at: found.detected_at, tools }, project_languages: ['go'] };
};

// A run list with a failed, a skipped and a partial run besides the finished ones.
const runItem = (id: string, status: string, h: number, o: Record<string, unknown> = {}) => ({ id, status, profile: 'deep-review', trigger: { kind: 'manual' }, pull_request: null,
  created_at: ago(h * HOUR), started_at: ago(h * HOUR - 20_000), finished_at: status === 'running' ? null : ago(h * HOUR - 11 * MIN),
  duration_seconds: status === 'running' ? null : 640, source_revision: status === 'skipped' ? null : '4f9c2d1e8a7b6c5d4e3f2a1b0c9d8e7f6a5b4c3d',
  quality_verdict: o.has_report === false ? null : 'attention_required', has_report: true, report_revision: 1, ...o });
const RUNS = [runItem('run-live', 'running', 0.2, { has_report: false, report_revision: null, quality_verdict: null }), runItem('run-done', 'partial', 2),
  runItem('r-failed', 'failed', 26, { has_report: false, report_revision: null }), runItem('r-skipped', 'skipped', 50, { has_report: false, report_revision: null, basis_run_id: 'run-done', trigger: { kind: 'schedule', schedule_id: 's1' } }),
  runItem('r-old', 'completed', 74, { profile: 'stages' })];

const USER = (id: string, username: string, name: string, o: Record<string, unknown> = {}) => ({ id, username, display_name: name, is_admin: false, must_change_password: false,
  has_password: true, disabled: false, disabled_at: null, created_at: ago(30 * 24 * HOUR), last_login_at: ago(3 * HOUR), ...o });
const USERS = [USER(SESSION.user_id, 'dana', 'Dana', { is_admin: true }), USER(MEMBER.user_id, 'erin', 'Erin'),
  USER('6c2a9d14-31f8-4be0-8d57-91a3e0c4f7b2', 'fred', 'Fred', { must_change_password: true, has_password: false, last_login_at: null }),
  USER('7d3b0e25-42a9-4cf1-9e68-02b4d1f5a8c3', 'gina', 'Gina', { disabled: true, disabled_at: ago(48 * HOUR) })];
const ROOTS = { items: [{ id: 'root1', label: 'team-root', path: '/srv/projects', everyone: false, created_at: ago(30 * 24 * HOUR),
  grants: [{ user_id: SESSION.user_id, username: 'dana', granted_at: ago(29 * 24 * HOUR) }] }] };
const RUNTIMES = { editable: true, auto_detect: true, paths: { java: '/opt/jdk-21' }, automatic_paths: { go: '/usr/local/go/bin/go', python: '/usr/bin/python3' } };
// The OpenCode connection with the login mode that reads the service account's whole OpenCode home.
const LOCAL_MODEL = { id: 'local/local-llm', name: 'Local LLM', provider: 'local', default: true };
const OPENCODE = { executable: '/usr/local/bin/opencode', config_file: '/srv/example/.config/opencode/opencode.json', credential_file: '', model: 'local/local-llm',
  opencode_login: 'home', opencode_data_dir: '', editable: true, configured: true, effective_model: 'local/local-llm', probe: 'verified', reason: null,
  models: [LOCAL_MODEL], models_source: 'config_file', models_file: '/srv/example/.config/opencode/opencode.json', models_error: '', models_truncated: false };
const DETECTED = { executables: [{ path: '/usr/local/bin/opencode', version: '1.0.0', support: 'untested' }],
  config_file: { exists: true, name: 'opencode.json', path: '/srv/example/.config/opencode/opencode.json', models: [LOCAL_MODEL], models_truncated: false, models_error: '' },
  login: { store_found: true } };

// A pull request run whose result comment failed and whose line comments were partly left out.
export const RUN_PR = { ...RUN_DONE, id: 'run-pr', pull_request: { number: 42, url: 'https://github.com/example-org/billing-gateway/pull/42', repository: 'example-org/billing-gateway',
  title: 'Retry the gateway call once', base_ref: 'main', base_sha: '1a2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b', head_ref: 'retry-once', head_sha: '9f8e7d6c5b4a39281706f5e4d3c2b1a098765432',
  head_repository: 'example-org/billing-gateway', changed_files: 3,
  comment: { requested: true, state: 'failed', attempts: 3, next_attempt_at: null, reason: 'github_forbidden', url: null,
    inline: { state: 'partial', limit: 20, posted: 1, already_posted: 0, outside_changes: 2, over_limit: 0, not_posted: 1, reason: 'review_rejected', review_url: null } } } };
// A project deletion that could not remove some files.
const DELETIONS = { items: [{ project_id: 'p9', project_name: 'legacy-batch', requested_at: ago(3 * HOUR), state: 'failed', phase: 'files', step: 3, steps: 4,
  runs_total: 12, rows_deleted: 480, files_total: 40, files_removed: 37, files_kept: 0, files_failed: 3, retries: 2, waiting_reason: null,
  failure_reason: 'files_not_removed', conflict_table: null, blocking_runs: [], updated_at: ago(HOUR), finished_at: null }] };

// Staged runs: one running, and finished ones with problems, the one that went on from it, with none,
// with the tools' results alone and compared with an analysis of the earlier form.
const STAGED = ['source', 'environment', 'documents', 'build', 'static_analysis', 'structure', 'checklist', 'test', 'code_review', 'conformance', 'app', 'load', 'recheck', 'summary'];
const STAGED_RUNNING = STAGED.map((key, i): Stage =>
  key === 'source' ? stage(key, 'succeeded', { planned: null, started_at: ago(62 * MIN), finished_at: ago(61 * MIN) })
  : key === 'build' ? stage(key, 'partial', { finished: 1, counts: { skipped_policy: 1 }, reasons: ['repository_code_not_allowed'], started_at: ago(50 * MIN), finished_at: ago(48 * MIN), record_status: 'partial' })
  : i < 8 ? stage(key, 'succeeded', { record_status: key === 'test' ? 'not_done' : 'done', started_at: ago((60 - 6 * i) * MIN), finished_at: ago((56 - 6 * i) * MIN) })
  : key === 'code_review' ? stage(key, 'running', { planned: 1, finished: 0, succeeded: 0, started_at: ago(9 * MIN), conversation: { number: 3, total: 8 } })
  : stage(key, 'waiting', {}));
export const RUN_STAGED_LIVE = { ...RUN_RUNNING, id: 'run-staged-live', profile: 'stages', created_at: ago(62 * MIN), started_at: ago(62 * MIN),
  progress: progress(STAGED_RUNNING, { completed_tasks: 21, total_tasks: 31, estimated_percent: 46 }) };
// A finished staged run, with the stages its report says were not done.
const stagedRun = (id: string) => {
  const stages = (STAGED_REPORTS[id]!().analysis as { stages: { id: string; status: string }[] }).stages;
  const ended = STAGED_RUNNING.map((s): Stage => {
    const status = stages.find(x => x.id === s.key)?.status;
    const left = status === 'not_done' ? (id === 'run-tools' ? { state: 'skipped', reasons: ['model_not_configured'] } : { state: 'failed', counts: { timed_out: 1 }, reasons: [] })
      : status === 'partial' && id === 'run-tools' ? { state: 'partial', reasons: ['model_not_configured'] } : { state: 'succeeded', succeeded: 1, reasons: [] };
    return { ...s, planned: 1, finished: 1, succeeded: 0, counts: {}, started_at: ago(160 * MIN), finished_at: ago(150 * MIN), record_status: left.state === 'succeeded' ? status ?? null : null, conversation: null, ...left };
  });
  return { ...RUN_DONE, id, status: ended.some(s => s.state !== 'succeeded') ? 'partial' : 'completed', profile: 'stages', created_at: ago(170 * MIN), started_at: ago(169 * MIN), finished_at: ago(20 * MIN), duration_seconds: 149 * 60,
    progress: progress(ended, { stage: 'done', completed_tasks: 31, total_tasks: 31, estimated_percent: 100, finished_weight: 40 }) };
};
const stagedExample = () => example('report-stages.json');
const continuedExample = () => {
  const d = example('report-stages-continued.json');
  return JSON.parse(JSON.stringify(d).replaceAll(d.analysis.earlier.run_id, 'run-staged'));
};
const STAGED_REPORTS: Record<string, () => Record<string, unknown>> = {
  'run-long-overview': () => {
    const d = stagedReport(example('report-assessment.json'), 'run-long-overview');
    d.analysis.overview = Array(4).fill(d.analysis.overview).join(' ');
    return d;
  },
  'run-related': () => reportWithRelatedQuestion(example('report-assessment.json')),
  'run-folded-source': () => reportWithFoldedSource(example('report-assessment.json')),
  'run-assessment': () => stagedReport(example('report-assessment.json'), 'run-assessment'),
  'run-staged': () => stagedReport(stagedExample(), 'run-staged'), 'run-continued': () => stagedReport(continuedExample(), 'run-continued'), 'run-clean': () => reportWithoutProblems(stagedExample(), 'run-clean'),
  'run-tools': () => reportOfTools(stagedExample(), { runID: 'run-tools' }), 'run-after-old': () => stagedReport(stagedExample(), 'run-after-old'),
};
const BASELINES: Record<string, string | null> = { 'run-long-overview': null, 'run-related': null, 'run-folded-source': null, 'run-assessment': null, 'run-staged': 'run-tools', 'run-continued': 'run-staged', 'run-clean': null, 'run-tools': 'run-staged', 'run-after-old': 'run-done' };

export type Who = 'admin' | 'member' | 'anonymous' | 'unavailable' | 'forced';
const ORIGIN = 'http://codeye.test';
const TYPES: Record<string, string> = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml', '.woff2': 'font/woff2', '.json': 'application/json' };

// Serves the built app from dist and answers the API from the values above, then opens the hash route.
// fail answers the matching API paths with a server error; hang never answers them (a loading state).
export async function openStubbed(page: Page, hash: string, { who = 'admin', dist = new URL('../dist/', import.meta.url), fail, hang }: { who?: Who; dist?: URL; fail?: RegExp; hang?: RegExp } = {}) {
  if (!existsSync(new URL('index.html', dist))) throw new Error('web/dist가 없습니다. npm run build 뒤에 실행합니다');
  const json = (body: unknown, status = 200) => ({ status, contentType: 'application/json', body: JSON.stringify(body) });
  const error = (status: number, code: string) => json({ error: { code, message: code.toLowerCase(), retryable: false, request_id: 'r' } }, status);
  const missing = error(404, 'NOT_FOUND');
  const accounts = example('accounts.json');
  let settings = SETTINGS;
  await page.route('**/*', route => {
    const url = new URL(route.request().url());
    if (url.origin !== ORIGIN) return route.abort();
    const p = url.pathname;
    const method = route.request().method();
    if (!p.startsWith('/api/')) {
      const file = new URL('.' + (p === '/' ? '/index.html' : p), dist);
      if (!existsSync(file)) return route.fulfill({ status: 404 });
      const ext = p === '/' ? '.html' : p.slice(p.lastIndexOf('.'));
      return route.fulfill({ status: 200, contentType: TYPES[ext] ?? 'application/octet-stream', body: readFileSync(file) });
    }
    if (fail?.test(p)) return route.fulfill(error(500, 'INTERNAL'));
    if (hang?.test(p)) return;
    if (p === '/api/v1/session') {
      if (who === 'anonymous') return route.fulfill(error(401, 'UNAUTHENTICATED'));
      if (who === 'unavailable') return route.fulfill(error(503, 'UNAVAILABLE'));
      return route.fulfill(json(who === 'member' ? MEMBER : who === 'forced' ? { ...MEMBER, must_change_password: true } : SESSION));
    }
    const admin = who === 'admin';
    if (p.startsWith('/api/v1/admin/') && !admin) return route.fulfill(error(403, 'FORBIDDEN'));
    if (p === '/api/v1/source-roots') return route.fulfill(json({ items: [{ id: 'root1', label: 'team-root' }] }));
    if (p === '/api/v1/providers') return route.fulfill(json({ items: [{ id: 'gh', kind: 'github', host: 'github.com' }] }));
    if (p === '/api/v1/setup') return route.fulfill(json(url.search.includes('project_languages') ? { ...SETUP_TOOLS(), is_admin: admin } : { ...SETUP, is_admin: admin }));
    if (p === '/api/v1/project-deletions') return route.fulfill(json(who === 'admin' ? DELETIONS : { items: [] }));
    if (p === '/api/v1/projects') return route.fulfill(json({ items: PROJECTS, next_cursor: null }));
    const project = /^\/api\/v1\/projects\/([^/]+)$/.exec(p);
    if (project) { const found = PROJECTS.find(x => x.id === project[1]); return route.fulfill(found ? json(found) : missing); }
    if (/\/schedules$/.test(p)) return route.fulfill(json({ ...example('schedules.json'), can_manage: true }));
    if (/\/projects\/[^/]+\/runs$/.test(p)) return route.fulfill(json({ items: RUNS, next_cursor: null }));
    if (/\/projects\/[^/]+\/trend$/.test(p)) return route.fulfill(json({ ...example('project-trend.json'), project_id: 'p1' }));
    if (/\/projects\/[^/]+\/checklist$/.test(p)) return route.fulfill(json(example('project-checklist.json').checklist));
    if (/\/projects\/[^/]+\/github-permissions$/.test(p)) return route.fulfill(json(accounts.project_github_permissions[0]));
    if (/\/projects\/[^/]+\/members$/.test(p)) return route.fulfill(json(accounts.members));
    if (/\/projects\/[^/]+\/audit$/.test(p) || p === '/api/v1/audit') return route.fulfill(json(accounts.audit));
    if (/finding-reviews/.test(p)) return route.fulfill(json({ items: [] }));
    if (p === '/api/v1/runs/run-live') return route.fulfill(json(RUN_RUNNING));
    if (p === '/api/v1/runs/run-done') return route.fulfill(json(RUN_DONE));
    if (p === '/api/v1/runs/run-staged-live') return route.fulfill(json(RUN_STAGED_LIVE));
    const staged = /^\/api\/v1\/runs\/([^/]+)(?:\/(report|comparison|analysis-files\/.+))?$/.exec(p);
    if (staged && Object.hasOwn(STAGED_REPORTS, staged[1]!)) {
      const [, id, part] = staged;
      if (!part) return route.fulfill(json(stagedRun(id!)));
      const d = STAGED_REPORTS[id!]!();
      if (part === 'report') return route.fulfill(json(d));
      const baseline = BASELINES[id!];
      if (part === 'comparison') return route.fulfill(json(stagedComparison(d, baseline ? { ...STAGED_REPORTS[baseline]?.(), run_id: baseline, created_at: ago(30 * HOUR) } : null)));
      const command = (d.analysis as { commands: { screen?: { artifact_id?: string } }[] }).commands.find(c => part.endsWith(c.screen?.artifact_id ?? '-'));
      return route.fulfill(command ? { status: 200, contentType: 'image/svg+xml', body: SAVED_SCREEN } : { status: 200, contentType: 'text/plain; charset=utf-8', body: SAVED_OUTPUT });
    }
    if (p === '/api/v1/runs/run-pr') return route.fulfill(json(RUN_PR));
    if (p === '/api/v1/runs/run-pr/report') return route.fulfill(json({ ...report(), run_id: 'run-pr' }));
    if (p === '/api/v1/runs/run-pr/pull-request-comment') return route.fulfill(json({ body: '## CODEYE\n\n발견 4건 (example)', head_sha: RUN_PR.pull_request.head_sha, current_head_sha: null, head_moved: false, report_revision: 1 }));
    if (p === '/api/v1/runs/run-done/report') return route.fulfill(json(report()));
    if (p === '/api/v1/runs/run-done/comparison') return route.fulfill(json({ ...example('comparison.json'), run_id: 'run-done', revision: 1 }));
    if (p === '/api/v1/account/git-credentials') return route.fulfill(json(accounts.git_credentials));
    if (p === '/api/v1/admin/users') return route.fulfill(json({ items: USERS, next_cursor: null }));
    if (p === '/api/v1/admin/retention') return route.fulfill(json(RETENTION));
    if (p === '/api/v1/admin/settings') {
      if (method === 'PUT') settings = { ...settings, ...JSON.parse(route.request().postData() ?? '{}') };
      return route.fulfill(json(settings));
    }
    if (p === '/api/v1/admin/source-roots') return route.fulfill(json(ROOTS));
    if (p === '/api/v1/admin/providers') return route.fulfill(json({ items: [{ id: 'gh', kind: 'github', host: 'github.com', api_url: null }] }));
    if (p === '/api/v1/admin/github-credentials') return route.fulfill(json(accounts.github_credentials));
    if (p === '/api/v1/admin/github-credentials/permissions') return route.fulfill(json(accounts.github_permissions[0]));
    if (p === '/api/v1/admin/runtime-paths') return route.fulfill(json(RUNTIMES));
    if (p === '/api/v1/admin/opencode') return route.fulfill(json(OPENCODE));
    if (p === '/api/v1/admin/opencode/detected') return route.fulfill(json(DETECTED));
    return route.fulfill(missing);
  });
  // The run screen polls instead of opening an event stream.
  await page.addInitScript(() => { (window as { EventSource?: unknown }).EventSource = undefined; });
  await page.goto(`${ORIGIN}/${hash}`);
}

// A project's trend with as many runs as asked for, one of them with far more findings than the rest
// and one far longer. Call it after openStubbed: a later route answers first.
export async function stubTrend(page: Page, runs: (limit: number) => number) {
  await page.route(/\/projects\/[^/]+\/trend\?/, route => {
    const limit = Number(new URL(route.request().url()).searchParams.get('limit'));
    const n = runs(limit);
    const points = Array.from({ length: n }, (_, i) => {
      const at = ago((i * 26 + 3) * HOUR), status = i % 3 ? 'partial' : 'completed';
      const base = i < n - 1 ? { run_id: `trend-${i + 1}`, revision: 1, status: 'partial' } : null;
      return {
        run_id: `trend-${i}`, status, pull_request: null, profile: 'stages', scope: 'full', created_at: at, started_at: at, finished_at: at,
        duration_seconds: i === 2 ? 10_700 : 640 + (i * 97) % 400,
        report: { revision: 1, status, quality_verdict: 'attention_required', published_at: at, merged_findings: 0, ai_review: 'performed',
          summary: { total_findings: 40, actionable_findings: i === 5 ? 412 : 6 + (i * 5) % 9, pending_candidates: 3, refuted_findings: 2, hidden_findings: 0 } },
        baseline: base, comparable: base !== null, not_comparable_reason: base ? null : 'no_baseline',
        change: base && { new: i === 5 ? 398 : (i * 3) % 5, new_left_out: 0,
          counts: { new: i === 5 ? 398 : (i * 3) % 5, persisting: 3, changed: 0, absent_unverified: i % 2, resolved_observed: i === 4 ? 400 : (i * 2) % 4 } },
      };
    });
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ project_id: 'p1', limit, more: limit < 50, partial: false, points }) });
  });
}
