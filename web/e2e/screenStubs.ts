// Made-up API answers for the project list, a running run and a finished run with its report, so the
// built web app can be opened in a browser without a service. The report is examples/report.json.
import { readFileSync } from 'node:fs';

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
  tools: null, github: null, offline: false };

export function report() {
  const d = JSON.parse(readFileSync(new URL('../../examples/report.json', import.meta.url), 'utf8'));
  d.demo = false;
  d.run_id = 'run-done';
  return d;
}

// The administrator's service tab: the address to share (with its copy button) and the switches.
export const SETTINGS = { others_model_review: true, others_build_scripts: false, schedule_skip_unchanged: true, schedule_skip_max_age_hours: 168,
  updated_at: ago(HOUR), service_origin: 'https://codeye.example.com', service_addresses: [{ origin: 'https://codeye.example.com', kind: 'configured' }] };
export const RETENTION = { mode: null, every_seconds: null, older_than_seconds: null, controller: null, nodes: [],
  files_queued: 0, files_failed: 0, deletions_running: 0, deletions_failed: 0 };
