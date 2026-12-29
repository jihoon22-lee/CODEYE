import { phaseKeys, phaseRecords, type PhaseKey } from './analysisPhases';
import { analysisFileURL, reportURL } from './reportLinks';
import { providerErrors } from './providerErrors';
import { comparisonURL, parseComparison, parseFindingReview, type FindingReviewBody } from './comparison';
import { parseCommentPreview, parseRunPullRequest, pullRequestRunBody, type RunPullRequest } from './pullRequest';
import { findingIssueURL, fixRequestURL, parseFindingIssueCreated, parseFindingIssueState, parseFixRequest } from './findingIssue';
import { parseGitHubCredential, parseGitHubCredentials, parseGitHubPermissionCheck, parseProjectGitHubPermissions } from './githubCredentials';
import { parseGitCredential, parseGitCredentials } from './gitCredentials';
import { parseChecklist, parseFaults, type ChecklistEdit, type ChecklistFault } from './checklist';
import {
  auditQuery, parseAdminProvider, parseAdminProviders, parseAdminSourceRoot, parseAdminSourceRoots, parseAuditPage, parseMember, parseMembers, parseRole, parseSession,
  parseEnabledUser, parseUser, parseUserPage, parseUserWithLink, type AuditFilter, type CreateUserBody, type MemberRole, type ProjectRole,
} from './accounts';
// Same-origin client for the CODEYE control API (docs/API.md, api/openapi.yaml).
// Credentials are the HttpOnly session cookie, which the browser attaches itself.
// The CSRF token lives only in this object's memory.

export type ErrorKind = 'network' | 'http' | 'invalid_response' | 'aborted';

export class ApiError extends Error {
  constructor(
    readonly kind: ErrorKind,
    readonly status: number,
    readonly code: string,
    readonly retryable: boolean,
    readonly requestId: string | null = null,
    // Server text, shown only for validation-style rejections; never for session calls.
    readonly serverMessage: string | null = null,
    // Seconds to wait before the next attempt (429: Retry-After or details.retry_after_seconds).
    readonly retryAfter: number | null = null,
    // A refused folder path: the folders this user may read (error.details.readable_folders).
    readonly readableFolders: string[] | null = null,
    readonly reason: string | null = null,
    // The refused parts of a checklist (error.details.faults): places and reasons, never values.
    readonly faults: ChecklistFault[] = [],
  ) {
    super(`${kind}:${status}:${code}`);
    this.name = 'ApiError';
  }
}

export const retryable = (error: unknown) => {
  if (!(error instanceof ApiError)) return false;
  if (error.kind === 'network' || error.kind === 'invalid_response') return true;
  return error.retryable && ![401, 403, 404].includes(error.status);
};

export type Source =
  | { kind: 'local'; source_root_id: string; relative_path: string }
  // branch absent: the repository's default branch, resolved at each acquisition.
  | { kind: 'git'; provider_id: string; repository_url: string; branch?: string };

// A project's own analysis choices; the node `codeye up` starts follows them. fetch_dependencies:
// fetch the third-party dependencies the modules declare before the analyzers run.
export type AnalysisChoices = { send_source_to_model: boolean; run_build_scripts: boolean; fetch_dependencies: boolean };
// A project's stored choices: comment_on_pull_request is the remembered result-comment choice of
// its pull-request runs (absent: off); inline_comment_limit is how many findings a run that posts
// its result comment may also comment on the changed lines (absent: 10, 0: off).
// ignore_repository_settings: the project does not apply the repository's .codeye.yml (absent: applied).
export type ProjectChoices = AnalysisChoices & { comment_on_pull_request?: boolean; omit_comment_report_link?: boolean; inline_comment_limit?: number; ignore_repository_settings?: boolean };

export type Project = {
  id: string;
  name: string;
  source: Source;
  revision: number;
  source_status: string;
  capability_gaps: string[];
  last_run: { id: string; status: string } | null;
  // The caller's role and what it allows (the server still enforces every action).
  role: ProjectRole;
  can_run: boolean;
  can_manage: boolean;
  // Only the owner deletes a project. Older servers do not send it (false).
  can_delete?: boolean;
  // When the project was archived (null while it is not): it takes no new run.
  archived_at?: string | null;
  // The owner's personal token reads this project's source (never who the owner's GitHub account is).
  owner_personal_token?: boolean;
  // Optional: older servers do not send it (docs/API.md).
  activity?: ProjectActivity;
  analysis?: ProjectChoices;
};
export type ProjectPage = { items: Project[]; next_cursor: string | null };
// The project list's filters: a name substring and archived (true: only archived projects).
export type ProjectFilter = { name?: string; archived?: boolean };
// One row of a project's run list (GET /projects/{id}/runs). Times and the verdict are the
// server's; null means not known yet (never "none").
export type RunListItem = {
  id: string;
  status: string;
  // The kind of analysis the run was asked for (open string); null when the server does not say.
  profile: string | null;
  trigger: RunTrigger;
  pull_request: number | null;
  created_at: string;
  started_at: string | null;
  finished_at: string | null;
  duration_seconds: number | null;
  source_revision: string | null;
  quality_verdict: string | null;
  has_report: boolean;
  report_revision: number | null;
  // A skipped run only: the run whose report stands for the same inputs (docs/EXECUTION.md#입력이-같은-예약-실행의-생략).
  basis_run_id?: string;
};
export type RunListPage = { items: RunListItem[]; next_cursor: string | null };
// GET /projects/{id}/trend (docs/REPORT.md#프로젝트-추세). Every number is the server's: the
// summary is the revision's at publication, the change the comparison's entry counts against the
// run's default baseline; null means withheld (with the reason) or not known, never zero. A partial
// run or baseline is compared: new counts only what the baseline could have seen, new_left_out the rest.
export type TrendSummary = { total_findings: number; actionable_findings: number; pending_candidates: number; refuted_findings: number; hidden_findings: number };
export type TrendChange = { counts: Record<'new' | 'persisting' | 'changed' | 'absent_unverified' | 'resolved_observed', number>; new: number; new_left_out: number };
export type TrendPoint = {
  run_id: string;
  status: string;
  pull_request: number | null;
  profile: string;
  scope: string;
  created_at: string;
  started_at: string | null;
  finished_at: string | null;
  duration_seconds: number | null;
  // merged_findings: AI review findings the revision folded into others (builder 32 on); its
  // action items count each such defect once where an earlier builder counted it per review scope.
  // carried_findings: the action items an earlier analysis found (builder 44 on).
  report: { revision: number; status: string; quality_verdict: string; published_at: string; ai_review: string; summary: TrendSummary | null; merged_findings: number; carried_findings: number } | null;
  baseline: { run_id: string; revision: number; status: string } | null;
  comparable: boolean;
  not_comparable_reason: string | null;
  change: TrendChange | null;
};
// partial: the server's deadline came before some points were computed (not_computed_yet); asking again continues.
export type ProjectTrend = { project_id: string; limit: number; points: TrendPoint[]; more: boolean; partial: boolean };
// DELETE /projects/{id} and GET /project-deletions: a project deletion the server carries out in the background.
// state running | failed | completed (open strings); the counts come from the server's job row.
export type ProjectDeletion = {
  project_id: string; project_name: string; requested_at: string; state: string; phase: string; step: number; steps: number;
  runs_total: number; rows_deleted: number; files_total: number; files_removed: number; files_kept: number; files_failed: number;
  retries: number; waiting_reason: string | null; failure_reason: string | null; conflict_table: string | null;
  blocking_runs: string[]; updated_at: string; finished_at: string | null;
};
// GET /admin/retention: one periodic retention sweep (the controller's or a node's).
export type RetentionSweep = {
  scope: string; node_id: string | null; node_name: string | null; mode: string; older_than_seconds: number;
  started_at: string; finished_at: string | null; outcome: string | null; reason: string | null;
  candidates: number; candidate_bytes: number; removed: number; removed_bytes: number; failed: number; more: boolean;
  detail: Record<string, number>;
};
export type RetentionStatus = {
  mode: string | null; every_seconds: number | null; older_than_seconds: number | null;
  controller: RetentionSweep | null; nodes: RetentionSweep[];
  files_queued: number; files_failed: number; deletions_running: number; deletions_failed: number;
};
export type SourceRoot = { id: string; label: string };
export type Provider = { id: string; kind: string; host: string }; // kind: github | ghes
export type { SessionInfo } from './accounts';
export type RunAck = { id: string; status: string; version: number; url: string | null };
// One displayed stage. `key` and `state` are open strings: an unrecognised value must reach the UI
// as "unknown (raw)", never be read as success.
export type StageView = {
  key: string;
  state: string;
  planned: number | null; // a number only when the plan is confirmed
  finished: number;
  succeeded: number;
  counts: Record<string, number>; // non-zero terminal statuses only
  reasons: string[];
  started_at: string | null;
  finished_at: string | null;
  // A staged analysis: what the record of an ended stage says became of it (done, partial, not_done,
  // not_applicable; open string), and the conversation a running stage of several holds. null when
  // the server or the node does not say.
  record_status: string | null;
  conversation: { number: number; total: number } | null;
};
export type PhaseView = Pick<StageView, 'state' | 'planned' | 'finished' | 'succeeded' | 'record_status'> & {
  key: PhaseKey;
  stages: string[];
};
export type AgentCounts = {
  active: number; queued: number; finished: number; failed: number; recovery_required: number;
  wait_ms: number; work_ms: number;
  waiting: Record<string, number>; active_roles: Record<string, number>; resources: Record<string, number>;
};
export type AgentLimits = { max_active_agents: number; max_model_requests: number; review_workflow: boolean };
export type AgentQueue = AgentCounts & AgentLimits & { nodes: (AgentCounts & { id: string; name: string })[] };

export type StageSummary = {
  agents?: AgentCounts;
  phases?: PhaseView[];
  detail: string; // recorded | not_recorded (open string)
  stages: StageView[];
  last_event_at: string | null;
  checked_at: string | null;
};
// detail is null exactly when the project has no run (run === null).
export type ProjectActivity = Omit<StageSummary, 'detail'> & {
  detail: string | null;
  run: { id: string; status: string; requested_at: string } | null;
  other_active_runs: number;
  waiting_reason?: string | null; // only when the representative run is queued
  last_report: { run_id: string; revision: number; published_at: string } | null;
};
// One plan revision after the first: a task added after the plan was fixed.
export type PlanChange = { revision: number; reason: string; stage: string | null; weight: number; planned_weight: number; recorded_at: string | null };
export type RunProgress = {
  stage: string;
  plan_revision: number | null;
  completed_tasks: number;
  total_tasks: number | null;
  estimated_percent: number | null;
  waiting_reason: string | null;
  // Optional additions; undefined when the server predates them (treated as not recorded).
  stages?: StageSummary;
  // Optional additions: the weighted plan behind estimated_percent and why its denominator changed.
  planned_weight?: number | null;
  finished_weight?: number | null;
  weight_basis?: string | null; // task_count | declared | mixed (open string)
  plan_changes?: PlanChange[];
};
// Why the run exists. kind is an open string; schedule runs name their occurrence.
export type RunTrigger = { kind: string; schedule_id?: string; scheduled_for?: string };
// Why a run ended skipped: its inputs equal the basis run's, whose newest report (null when it is
// gone) stands. A skipped run analysed nothing and has no report of its own.
export type RunSkip = { reason: string; basis_run_id: string; basis_report_revision: number | null };
// An operator's confirmation that a recovery_required attempt's processes are gone, and what the
// node that ran it answered. node_state is pending | acknowledged | recovery_processes_alive |
// unverifiable | rejected (open string). node_id, node_name and lease_epoch reach administrators
// only; the screen shows them when the server sent them and never asks for them otherwise.
export type OperatorRecovery = {
  attempt_id: string;
  confirmed_at: string;
  node_state: string;
  node_code: string | null;
  verification: string | null;
  processes_alive: number;
  answered_at: string | null;
  node_id?: string;
  node_name?: string | null;
  lease_epoch?: number;
};
export type RunView = {
  id: string;
  project_id: string;
  status: string; // open string: an unrecognised value must reach the UI as "unknown"
  version: number;
  // The run's event sequence when the view was read; the event stream cursor. Absent on servers without streaming.
  event_sequence?: number;
  trigger?: RunTrigger;
  // Times of the run as the history shows them. Absent on a server that predates them: the screen
  // then shows no elapsed time instead of a guess.
  created_at?: string;
  started_at?: string | null;
  finished_at?: string | null;
  duration_seconds?: number | null;
  snapshot_id: string | null;
  quality_verdict: string | null;
  reportRevision?: number;
  progress: RunProgress;
  // When retention (codeye cleanup) removed this run's raw tool output; the report itself is unchanged.
  raw_evidence_removed_at?: string | null;
  // A pull-request run's pinned pull request and comment state.
  pull_request?: RunPullRequest;
  skip?: RunSkip;
  // Present only when an operator confirmed the recovery of one of the run's attempts.
  operator_recoveries?: OperatorRecovery[];
  // Which credential the Git fetch used or tried (personal, platform, none, unknown) and the host.
  source_credential?: { kind: string; host: string } | null;
  // Why a recovery_required run waits for a person; absent for every other status and on servers
  // that predate it.
  recovery?: RunRecovery;
};
// cause is lease_expired (the node stopped answering) or cleanup_unconfirmed (the node finished but
// could not confirm that a program it started had ended); both open strings. cleanup_notes are
// the node's closed codes for the latter (open strings here), each with the task it concerns when
// there is one; empty when no reason was recorded.
// on_confirm: what confirming the cleanup does, finish (the attempt finished with results; the run
// ends with its report and nothing runs again) or retry (failed and queued again); open string,
// absent on servers that predate it (they always retry).
export type RunRecovery = { attempt_id: string; cause: string; cleanup_notes: { task_key?: string; code: string }[]; on_confirm?: string };

// Every analysis takes the thirteen stages of the analysis guide in order.
export const RUN_BODY = { profile: 'stages', source_policy: 'latest_at_acquire', scope: { kind: 'full' } } as const;
export type ManualRunBody = {
  profile: 'stages';
  source_policy: 'latest_at_acquire';
  scope: { kind: 'full' } | { kind: 'paths'; paths: string[] };
};

// Either a declared source, or an absolute folder path on the server that it maps onto a folder
// the user may read. open_existing: the same folder or repository again opens its project.
export type CreateProjectBody = { name?: string; analysis?: AnalysisChoices; open_existing?: boolean } & ({ source: Source } | { local_path: string });
export type RetryAck = RunAck & { retry: string }; // same_run | new_run (open string)
// POST /runs/{id}/recover: the run that runs again (or the confirmed run when retry is not_queued or
// finished: finished ends the run with its results and runs nothing again).
export type RecoveryAck = RetryAck & { attempt_id: string; epoch: number };

// GET /setup: what this service can do for the signed-in user, and why not. Tool paths and
// hints reach administrators only.
export type SetupTool = { name: string; status: string; version: string | null; path: string | null; hint: string | null; reason: string | null };
// reason is an open string: no_git_host, no_allowed_folder, offline, no_state_dir, not_offered,
// model_not_configured, node_disabled, unknown.
export type SetupAvailable = { available: boolean; reason: string | null };
export const SETUP_AVAILABLE_KEYS = ['git_url', 'local_path', 'pull_requests', 'model_review', 'build_scripts', 'fetch_dependencies'] as const;
export type SetupAvailableKey = (typeof SETUP_AVAILABLE_KEYS)[number];
export type Setup = {
  is_admin: boolean;
  service_origin: string | null;
  model: { configured: boolean; id: string | null; probe: string | null } | null;
  git: { available: boolean; hosts: string[] } | null;
  readable_folders: string[];
  analysis_defaults: { local: AnalysisChoices; git: AnalysisChoices };
  // Absent from older servers: everything counts as available there.
  available: Partial<Record<SetupAvailableKey, SetupAvailable>>;
  tools: { detected_at: string | null; tools: SetupTool[] } | null;
  github: SetupGitHub | null;
  github_connections?: SetupGitHub[];
  offline: boolean;
  // Only when asked for (include=project_languages) and only from a server that knows it:
  // the ecosystems the latest reports of the user's readable projects name. Absent otherwise.
  project_languages?: string[];
};
export type SetupGitHub = { enabled: boolean; host: string; token: boolean; account: string | null; source: string | null; reason: string | null };
// One address the service answers on and what kind of network reaches it.
export type ServiceAddressKind = 'configured' | 'this_machine' | 'name' | 'lan' | 'vpn';
export type ServiceAddress = { origin: string; kind: ServiceAddressKind };
// GET/PUT /admin/settings: the two service switches, the address to share and every address the service answers on.
// schedule_skip_*: skipping a scheduled run whose inputs did not change, and the basis report's maximum age (absent on an older server).
export type ServiceSettings = { agent_queue?: AgentQueue; others_model_review: boolean; others_build_scripts: boolean; schedule_skip_unchanged?: boolean; schedule_skip_max_age_hours?: number;
  updated_at: string; service_origin: string | null; service_addresses: ServiceAddress[];
  // The served certificate file's end date (null without TLS) and the service watch's record (null for a controller
  // without the installation's state directory); undefined from an older server.
  tls?: CertificateStatus | null; self_recovery?: SelfRecovery | null };
export type CertificateStatus = { path: string; state: 'valid' | 'expiring' | 'expired' | 'unreadable'; not_after: string | null; days_remaining: number | null; reason: string | null };
export type ServiceRecovery = { noticed_at: string; found: string[]; unit_result: string | null; action: string; outcome: string;
  finished_at: string | null; running_again_at: string | null; detail: string | null };
export type SelfRecovery = { recoveries: ServiceRecovery[]; operator_stop: { at: string; by: string } | null;
  gave_up: { at: string; reason: string; attempts: number } | null; record_unreadable: boolean };
export type ServiceSettingsPatch = Partial<Pick<ServiceSettings, 'others_model_review' | 'others_build_scripts' | 'schedule_skip_unchanged' | 'schedule_skip_max_age_hours'>> & Partial<AgentLimits>;
export const runtimeTools = ['python', 'java', 'go', 'cargo', 'node'] as const;
export type RuntimeTool = typeof runtimeTools[number];
export type RuntimePaths = Partial<Record<RuntimeTool, string>>;
export type RuntimePathSettings = { editable: boolean; auto_detect: boolean; paths: RuntimePaths; automatic_paths: RuntimePaths };

/** How the calls reach the provider's credential: the key CODEYE passes (managed), OpenCode's data directory (store) or the service account's whole OpenCode home (home). */
export type OpenCodeLogin = 'managed' | 'store' | 'home';
export type OpenCodeSettingsInput = { executable: string; config_file: string; credential_file: string; model: string;
  opencode_login: OpenCodeLogin; opencode_data_dir: string };
/** A model registered in the selected OpenCode config file: names only. */
export type RegisteredModel = { id: string; name: string; provider: string; default: boolean };
export type OpenCodeSettings = OpenCodeSettingsInput & {
  /** Registered models, where they were read from, the file read from the default location, and why none could be listed. */
  models: RegisteredModel[]; models_source: 'config_file' | 'default_config' | 'none'; models_file: string; models_error: string;
  /** The file registers more models than listed (a bound on the list and on the entries examined). */
  models_truncated: boolean;
  editable: boolean; configured: boolean; effective_model: string | null; probe: string | null; reason: string | null;
  /** What the model provider answered a failed connection check: HTTP status and OpenCode's error type; null when not named. */
  provider_status: number | null; provider_error: string | null;
};
/** What the service found for the OpenCode connection on its own machine (admin only); nothing in it is applied. */
export type DetectedSupport = 'tested' | 'untested' | 'unknown';
export type OpenCodeDetection = {
  /** path is the form the executable field takes; version is '' when --version did not answer. */
  executables: { path: string; version: string; support: DetectedSupport }[];
  /** path is the form the config_file field takes, '' when the file lies outside the service account's home. */
  config_file: { exists: boolean; name: string; path: string; models: RegisteredModel[]; models_truncated: boolean; models_error: string };
  /** The service account's OpenCode data directory (a stored login) exists. */
  login: { store_found: boolean };
};
export type AddSourceRootBody = { path: string; label?: string; everyone?: boolean };

// ---- schedules (members list; managers create and delete) ----
// run_status is the occurrence's run now; a skipped run names the run whose report stands (basis_run_id).
export type ScheduleOccurrence = { scheduled_for: string; state: string; reason: string | null; missed_from: string | null; decided_at: string; run_id: string | null;
  run_status?: string | null; basis_run_id?: string | null; inputs_reason?: string | null };
export type Schedule = {
  id: string;
  project_id: string;
  cron: string;
  timezone: string;
  overlap: string;
  misfire: string;
  enabled: boolean;
  version: number;
  next_run_at: string | null;
  created_at: string;
  updated_at: string;
  last_occurrence: ScheduleOccurrence | null;
  pending_occurrence: { scheduled_for: string; missed_from: string | null } | null;
  // The schedule's own choice (null: the service default) and the value in effect.
  skip_unchanged?: boolean | null;
  skips_unchanged?: boolean;
  // What each occurrence asks for (open string).
  run?: { profile: string };
};
export type ScheduleList = { items: Schedule[]; can_manage: boolean };
export type CreateScheduleBody = { cron: string; timezone: string; overlap?: string; misfire?: string; skip_unchanged?: boolean; run: typeof RUN_BODY };

// The subset of EventSource the run stream uses; injectable for tests.
export type EventSourceLike = {
  readonly readyState: number;
  onopen: ((event: Event) => void) | null;
  onmessage: ((event: MessageEvent) => void) | null;
  onerror: ((event: Event) => void) | null;
  addEventListener(type: string, listener: (event: MessageEvent) => void): void;
  close(): void;
};
export type EventSourceFactory = (url: string) => EventSourceLike;

function defaultEventSource(): EventSourceFactory | null {
  const ES = (globalThis as { EventSource?: new (url: string) => EventSourceLike }).EventSource;
  // Same origin: the browser attaches the session cookie itself.
  return typeof ES === 'function' ? url => new ES(url) : null;
}

export type ApiOptions = {
  fetch?: typeof fetch;
  onUnauthorized?: () => void;
  // A 403 PASSWORD_CHANGE_REQUIRED from any call: the session may only change its password.
  onPasswordChangeRequired?: () => void;
  // undefined: the browser's EventSource when it exists; null: never stream (polling only).
  eventSource?: EventSourceFactory | null;
};

type Query = { method: string; path: string; body?: unknown; headers?: Record<string, string>; signal?: AbortSignal; session?: boolean };

export function createApi(options: ApiOptions = {}) {
  let csrf: string | null = null;
  let onUnauthorized = options.onUnauthorized;
  let onPasswordChangeRequired = options.onPasswordChangeRequired;
  const doFetch: typeof fetch = (...args) => (options.fetch ?? globalThis.fetch)(...args);

  async function requestText(q: Query): Promise<{ text: string; status: number }> {
    const headers: Record<string, string> = { Accept: 'application/json', ...q.headers };
    if (q.body !== undefined) headers['Content-Type'] = 'application/json';
    if (q.method !== 'GET' && csrf) headers['X-CODEYE-CSRF'] = csrf;
    let response: Response;
    try {
      response = await doFetch(q.path, {
        method: q.method,
        headers,
        body: q.body === undefined ? undefined : JSON.stringify(q.body),
        credentials: 'same-origin',
        cache: 'no-store',
        redirect: 'error',
        referrerPolicy: 'no-referrer',
        signal: q.signal,
      });
    } catch (error) {
      if (error instanceof DOMException && error.name === 'AbortError') throw new ApiError('aborted', 0, 'aborted', false);
      throw new ApiError('network', 0, 'network', true);
    }
    let text: string;
    try {
      text = await response.text();
    } catch {
      throw new ApiError('network', response.status, 'network', true);
    }
    if (!response.ok) {
      const error = httpError(response.status, text, response.headers);
      if (response.status === 401 && !q.session) onUnauthorized?.();
      if (response.status === 403 && error.code === 'PASSWORD_CHANGE_REQUIRED') onPasswordChangeRequired?.();
      throw error;
    }
    return { text, status: response.status };
  }

  async function request<T>(q: Query, parse: (value: unknown) => T): Promise<T> {
    return parseResponse(await requestText(q), parse);
  }

  function parseResponse<T>({ text, status }: { text: string; status: number }, parse: (value: unknown) => T): T {
    let value: unknown = undefined;
    if (text !== '') {
      try {
        value = JSON.parse(text);
      } catch {
        // An HTML page (for example a dev server's fallback) is not an API answer.
        throw new ApiError('invalid_response', status, 'invalid_response', false);
      }
    }
    try {
      return parse(value);
    } catch {
      throw new ApiError('invalid_response', status, 'invalid_response', false);
    }
  }

  const json = <T>(q: Query, parse: (v: unknown) => T) => request(q, parse);
  const run = (id: string) => `/api/v1/runs/${encodeURIComponent(id)}`;
  const schedules = (projectId: string) => `/api/v1/projects/${encodeURIComponent(projectId)}/schedules`;
  const project = (id: string) => `/api/v1/projects/${encodeURIComponent(id)}`;
  const adminUser = (id: string) => `/api/v1/admin/users/${encodeURIComponent(id)}`;
  const grant = (rootId: string, userId: string) => `/api/v1/admin/source-roots/${encodeURIComponent(rootId)}/grants/${encodeURIComponent(userId)}`;
  const eventSource = options.eventSource === undefined ? defaultEventSource() : options.eventSource;

  return {
    setCsrf(token: string | null) { csrf = token; },
    setOnUnauthorized(handler: (() => void) | undefined) { onUnauthorized = handler; },
    setOnPasswordChangeRequired(handler: (() => void) | undefined) { onPasswordChangeRequired = handler; },
    getSession: (signal?: AbortSignal) => json({ method: 'GET', path: '/api/v1/session', signal, session: true }, parseSession),
    createSession: (launchToken: string) => json({ method: 'POST', path: '/api/v1/session', body: { launch_token: launchToken }, session: true }, parseSession),
    deleteSession: () => json({ method: 'DELETE', path: '/api/v1/session', session: true }, () => undefined),
    // Every failed sign-in is the same 401; it is not a lost session, so it does not call onUnauthorized.
    // The caller's own personal Git tokens (docs/GITHUB.md#개인-토큰). The token is sent once on save and never read back.
    listGitCredentials: (signal?: AbortSignal) => json({ method: 'GET', path: '/api/v1/account/git-credentials', signal }, parseGitCredentials),
    saveGitCredential: (host: string, token: string) => json({ method: 'PUT', path: '/api/v1/account/git-credentials', body: { host, token } }, parseGitCredential),
    checkGitCredential: (host: string) => json({ method: 'POST', path: '/api/v1/account/git-credentials/check', body: { host } }, parseGitCredential),
    removeGitCredential: (host: string) => json({ method: 'POST', path: '/api/v1/account/git-credentials/remove', body: { host } }, parseGitCredential),
    loginWithPassword: (identifier: string, password: string) =>
      json({ method: 'POST', path: '/api/v1/session', body: identifier.includes('@') ? { email: identifier, password } : { username: identifier, password }, session: true }, parseSession),
    registerAccount: (email: string, password: string) =>
      json({ method: 'POST', path: '/api/v1/account/register', body: { email, password }, session: true }, parseSession),
    // current_password is sent only when the user has one (has_password).
    changePassword: (body: { current_password?: string; new_password: string }) =>
      json({ method: 'POST', path: '/api/v1/session/password', body }, parseSession),
    // A login-link-only user (the first administrator) chooses the email and password it signs in with.
    setLoginEmail: (email: string, password: string) =>
      json({ method: 'POST', path: '/api/v1/session/email', body: { email, new_password: password } }, parseSession),
    // The checklist and the run recipes a project keeps between analyses. A save sends the whole list
    // with the revision that was read; a newer one is a 409.
    getChecklist: (projectId: string, signal?: AbortSignal) => json({ method: 'GET', path: `${project(projectId)}/checklist`, signal }, parseChecklist),
    saveChecklist: (projectId: string, edit: ChecklistEdit) => json({ method: 'PUT', path: `${project(projectId)}/checklist`, body: edit }, parseChecklist),
    // ---- owner and manager: the repository's GitHub permissions, the members and the audit ----
    // Whether the credentials that do this project's GitHub work may do it (read-only requests to GitHub; kept 30 seconds).
    checkProjectGitHubPermissions: (projectId: string, signal?: AbortSignal) =>
      json({ method: 'GET', path: `${project(projectId)}/github-permissions`, signal }, parseProjectGitHubPermissions),
    listMembers: (projectId: string, signal?: AbortSignal) => json({ method: 'GET', path: `${project(projectId)}/members`, signal }, parseMembers),
    addMember: (projectId: string, identifier: string, role: MemberRole) =>
      json({ method: 'POST', path: `${project(projectId)}/members`, body: identifier.includes('@') ? { email: identifier, role } : { username: identifier, role } }, parseMember),
    setMemberRole: (projectId: string, userId: string, role: MemberRole) =>
      json({ method: 'PUT', path: `${project(projectId)}/members/${encodeURIComponent(userId)}`, body: { role } }, parseMember),
    removeMember: (projectId: string, userId: string) =>
      json({ method: 'DELETE', path: `${project(projectId)}/members/${encodeURIComponent(userId)}` }, () => undefined),
    listProjectAudit: (projectId: string, filter: AuditFilter, cursor: string | null, signal?: AbortSignal) =>
      json({ method: 'GET', path: `${project(projectId)}/audit${auditQuery(filter, cursor)}`, signal }, parseAuditPage),
    // ---- administrator (accounts and access grants only; no project access) ----
    listUsers: (cursor: string | null, signal?: AbortSignal) =>
      json({ method: 'GET', path: `/api/v1/admin/users?limit=200${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`, signal }, parseUserPage),
    createUser: (body: CreateUserBody) => json({ method: 'POST', path: '/api/v1/admin/users', body }, parseUserWithLink),
    disableUser: (id: string) => json({ method: 'POST', path: `${adminUser(id)}/disable` }, parseUser),
    enableUser: (id: string, resetPassword: boolean) => json({ method: 'POST', path: `${adminUser(id)}/enable`, body: { reset_password: resetPassword } }, parseEnabledUser),
    setUserAdmin: (id: string, isAdmin: boolean) => json({ method: 'PUT', path: `${adminUser(id)}/admin`, body: { is_admin: isAdmin } }, parseUser),
    resetPassword: (id: string) => json({ method: 'POST', path: `${adminUser(id)}/password-reset` }, parseUserWithLink),
    listAdminSourceRoots: (signal?: AbortSignal) => json({ method: 'GET', path: '/api/v1/admin/source-roots', signal }, parseAdminSourceRoots),
    grantSourceRoot: (rootId: string, userId: string) => json({ method: 'PUT', path: grant(rootId, userId) }, () => undefined),
    revokeSourceRoot: (rootId: string, userId: string) => json({ method: 'DELETE', path: grant(rootId, userId) }, () => undefined),
    addSourceRoot: (body: AddSourceRootBody) => json({ method: 'POST', path: '/api/v1/admin/source-roots', body }, parseAdminSourceRoot),
    setSourceRootEveryone: (rootId: string, everyone: boolean) =>
      json({ method: 'PUT', path: `/api/v1/admin/source-roots/${encodeURIComponent(rootId)}/everyone`, body: { everyone } }, () => undefined),
    listAdminProviders: (signal?: AbortSignal) => json({ method: 'GET', path: '/api/v1/admin/providers', signal }, parseAdminProviders),
    addProvider: (host: string) => json({ method: 'POST', path: '/api/v1/admin/providers', body: { host } }, parseAdminProvider),
    listGitHubCredentials: (signal?: AbortSignal) => json({ method: 'GET', path: '/api/v1/admin/github-credentials', signal }, parseGitHubCredentials),
    // Sends the start's check (GET /user with the stored token) once more; at most once a minute per host.
    checkGitHubCredential: (host: string) => json({ method: 'POST', path: '/api/v1/admin/github-credentials/check', body: { host } }, parseGitHubCredential),
    // Saves a platform token for a configured host after GET /user answered for it; the token is sent once and never read back.
    saveGitHubToken: (host: string, token: string) => json({ method: 'PUT', path: '/api/v1/admin/github-credentials/token', body: { host, token } }, parseGitHubCredential),
    removeGitHubToken: (host: string) => json({ method: 'POST', path: '/api/v1/admin/github-credentials/token/remove', body: { host } }, parseGitHubCredential),
    // What the platform credential may do on a repository (read-only requests to GitHub; kept 30 seconds).
    checkGitHubPermissions: (host: string, repository: string, signal?: AbortSignal) => {
      const q = new URLSearchParams({ host });
      if (repository) q.set('repository', repository);
      return json({ method: 'GET', path: `/api/v1/admin/github-credentials/permissions?${q}`, signal }, parseGitHubPermissionCheck);
    },
    getSettings: (signal?: AbortSignal) => json({ method: 'GET', path: '/api/v1/admin/settings', signal }, parseSettings),
    putSettings: (patch: ServiceSettingsPatch) =>
      json({ method: 'PUT', path: '/api/v1/admin/settings', body: patch }, parseSettings),
    getRuntimePaths: (signal?: AbortSignal) =>
      json({ method: 'GET', path: '/api/v1/admin/runtime-paths', signal }, parseRuntimePaths),
    saveRuntimePaths: (paths: RuntimePaths) =>
      json({ method: 'PATCH', path: '/api/v1/admin/runtime-paths', body: {paths} }, parseRuntimePaths),
    getOpenCodeSettings: (signal?: AbortSignal) =>
      json({ method: 'GET', path: '/api/v1/admin/opencode', signal }, parseOpenCodeSettings),
    putOpenCodeSettings: (body: OpenCodeSettingsInput) =>
      json({ method: 'PUT', path: '/api/v1/admin/opencode', body }, parseOpenCodeSettings),
    getOpenCodeDetection: (signal?: AbortSignal) =>
      json({ method: 'GET', path: '/api/v1/admin/opencode/detected', signal }, parseOpenCodeDetection),
    probeOpenCodeSettings: () =>
      json({ method: 'POST', path: '/api/v1/admin/opencode/probe' }, parseOpenCodeSettings),
    listAudit: (filter: AuditFilter, cursor: string | null, signal?: AbortSignal) =>
      json({ method: 'GET', path: `/api/v1/audit${auditQuery(filter, cursor)}`, signal }, parseAuditPage),
    listSourceRoots: (signal?: AbortSignal) => json({ method: 'GET', path: '/api/v1/source-roots', signal }, items(parseSourceRoot)),
    listProviders: (signal?: AbortSignal) => json({ method: 'GET', path: '/api/v1/providers', signal }, items(parseProvider)),
    listProjects: (cursor?: string | null, signal?: AbortSignal, filter: ProjectFilter = {}) => {
      const q: string[] = [];
      if (cursor) q.push(`cursor=${encodeURIComponent(cursor)}`);
      if (filter.name && filter.name.trim() !== '') q.push(`name=${encodeURIComponent(filter.name.trim())}`);
      if (filter.archived) q.push('archived=true');
      return json({ method: 'GET', path: '/api/v1/projects' + (q.length ? `?${q.join('&')}` : ''), signal }, parseProjectPage);
    },
    getProject: (id: string, signal?: AbortSignal) => json({ method: 'GET', path: project(id), signal }, parseProject),
    renameProject: (id: string, name: string) => json({ method: 'PATCH', path: project(id), body: { name } }, parseProject),
    setProjectArchived: (id: string, archived: boolean) => json({ method: 'PUT', path: `${project(id)}/archived`, body: { archived } }, parseProject),
    // 202: the deletion has started; the rows and files go in the background.
    deleteProject: (id: string) => json({ method: 'DELETE', path: project(id) }, parseDeletion),
    listProjectDeletions: (signal?: AbortSignal) => json({ method: 'GET', path: '/api/v1/project-deletions', signal }, items(parseDeletion)),
    retryProjectDeletion: (id: string) => json({ method: 'POST', path: `/api/v1/project-deletions/${encodeURIComponent(id)}/retry` }, parseDeletion),
    getRetention: (signal?: AbortSignal) => json({ method: 'GET', path: '/api/v1/admin/retention', signal }, parseRetention),
    listProjectRuns: (id: string, cursor: string | null, signal?: AbortSignal) =>
      json({ method: 'GET', path: `${project(id)}/runs${cursor ? `?cursor=${encodeURIComponent(cursor)}` : ''}`, signal }, parseRunListPage),
    getProjectTrend: (id: string, limit: number, signal?: AbortSignal) =>
      json({ method: 'GET', path: `${project(id)}/trend?limit=${limit}`, signal }, parseProjectTrend),
    // 201 a new project; 200 the existing project of the same folder or repository (open_existing).
    createProject: (body: CreateProjectBody) => json({ method: 'POST', path: '/api/v1/projects', body }, parseProject),
    // Sends only what changed: the service keeps every other choice as it is stored, also one
    // another person changed after this screen read the project.
    setProjectAnalysis: (projectId: string, changes: Partial<ProjectChoices>) =>
      json({ method: 'PATCH', path: `${project(projectId)}/analysis`, body: changes }, parseProject),
    // languages: also ask for the languages of the user's projects (the tools screen); an older
    // server ignores the parameter and answers without them.
    getSetup: (signal?: AbortSignal, options?: { languages?: boolean }) =>
      json({ method: 'GET', path: options?.languages ? '/api/v1/setup?include=project_languages' : '/api/v1/setup', signal }, parseSetup),
    // The run to follow: the same run again (same_run) or a new one (new_run).
    retryRun: (id: string) => json({ method: 'POST', path: `${run(id)}/retry` }, parseRetryAck),
    // A recovery_required run: the user states that no process of its attempt is left on the node.
    recoverRun: (id: string) => json({ method: 'POST', path: `${run(id)}/recover`, body: { cleanup_confirmed: true } }, parseRecoveryAck),
    createRun: (projectId: string, idempotencyKey: string, body: ManualRunBody = RUN_BODY) =>
      json({ method: 'POST', path: `/api/v1/projects/${encodeURIComponent(projectId)}/runs`, body, headers: { 'Idempotency-Key': idempotencyKey } }, parseAck),
    // A pull-request run; comment null follows the project's remembered choice.
    createPullRequestRun: (projectId: string, idempotencyKey: string, number: number, comment: boolean | null) =>
      json({ method: 'POST', path: `/api/v1/projects/${encodeURIComponent(projectId)}/runs`, body: pullRequestRunBody(number, comment), headers: { 'Idempotency-Key': idempotencyKey } }, parseAck),
    // The comment the run posts or would post; nothing is posted.
    previewPullRequestComment: (id: string, signal?: AbortSignal) => json({ method: 'GET', path: `${run(id)}/pull-request-comment`, signal }, parseCommentPreview),
    getRun: (id: string, signal?: AbortSignal) => json({ method: 'GET', path: run(id), signal }, parseRun),
    getReport: async (id: string, signal?: AbortSignal) => {
      // Start both transfers together. A server error still takes precedence
      // if the parser chunk also fails to load.
      const loading = import('./analysisReport').catch(() => null);
      const response = await requestText({ method: 'GET', path: reportURL(id, 'json', true), signal });
      const parser = await loading;
      if (signal?.aborted) throw new ApiError('aborted', 0, 'aborted', false);
      if (!parser) throw new ApiError('network', 0, 'network', true);
      return parseResponse(response, v => parser.parseAnalysisReport(v, id));
    },
    // The saved output of a staged run's command, as the text it is.
    getAnalysisFile: async (id: string, artifactId: string, signal?: AbortSignal) =>
      (await requestText({ method: 'GET', path: analysisFileURL(id, artifactId), headers: { Accept: 'text/plain, */*;q=0.1' }, signal })).text,
    cancelRun: (id: string) => json({ method: 'POST', path: `${run(id)}/cancel` }, parseAck),
    // null when this browser (or test) has no EventSource: callers poll instead.
    openRunEvents: eventSource === null ? null : (id: string, cursor: number) => eventSource(runEventsURL(id, cursor)),
    listSchedules: (projectId: string, signal?: AbortSignal) => json({ method: 'GET', path: schedules(projectId), signal }, parseScheduleList),
    createSchedule: (projectId: string, body: CreateScheduleBody, idempotencyKey: string) =>
      json({ method: 'POST', path: schedules(projectId), body, headers: { 'Idempotency-Key': idempotencyKey } }, parseSchedule),
    // The comparison of one published revision with its baseline, and human finding reviews.
    // baseline: a run the user chose to compare with (its newest report); absent, the server's default.
    getComparison: (id: string, revision: number, signal?: AbortSignal, baseline?: string | null) =>
      json({ method: 'GET', path: comparisonURL(id, revision) + (baseline ? `&baseline=${encodeURIComponent(baseline)}` : ''), signal }, v => parseComparison(v, id, revision)),
    // version: the fingerprint's current review version (If-Match), or null for its first review (If-None-Match: *).
    createFindingReview: (projectId: string, body: FindingReviewBody, version: number | null, idempotencyKey: string) =>
      json({
        method: 'POST',
        path: `/api/v1/projects/${encodeURIComponent(projectId)}/finding-reviews`,
        body,
        headers: { 'Idempotency-Key': idempotencyKey, ...(version === null ? { 'If-None-Match': '*' } : { 'If-Match': `"${version}"` }) },
      }, parseFindingReview),
    // The fix request of one finding, built by the server from the stored report.
    getFixRequest: (runId: string, findingId: string, revision: number, current: string | null, signal?: AbortSignal) =>
      json({ method: 'GET', path: fixRequestURL(runId, findingId, revision, current), signal }, parseFixRequest),
    // The GitHub issue of a finding's identity, or why none can be made, with the text it would have.
    getFindingIssue: (runId: string, findingId: string, revision: number, includeCode: boolean, signal?: AbortSignal) =>
      json({ method: 'GET', path: findingIssueURL(runId, findingId, revision, includeCode), signal }, parseFindingIssueState),
    // One issue per finding identity: the same key is resent until a definitive answer.
    createFindingIssue: (runId: string, findingId: string, revision: number, includeCode: boolean, idempotencyKey: string) =>
      json({ method: 'POST', path: findingIssueURL(runId, findingId), body: { revision, include_code: includeCode }, headers: { 'Idempotency-Key': idempotencyKey } }, parseFindingIssueCreated),
    deleteSchedule: (projectId: string, id: string, version: number) =>
      json({ method: 'DELETE', path: `${schedules(projectId)}/${encodeURIComponent(id)}`, headers: { 'If-Match': `"${version}"` } }, () => undefined),
  };
}

export type Api = ReturnType<typeof createApi>;

export const runEventsURL = (id: string, cursor: number) => `/api/v1/runs/${encodeURIComponent(id)}/events?cursor=${cursor}`;

// A wait in whole seconds, or null when the value is absent or not a sane non-negative number.
function seconds(v: unknown): number | null {
  const n = typeof v === 'string' && /^\d{1,6}$/.test(v.trim()) ? Number(v.trim()) : typeof v === 'number' ? v : NaN;
  return Number.isInteger(n) && n >= 0 && n <= 86_400 ? n : null;
}

function httpError(status: number, text: string, headers?: Headers): ApiError {
  let code = `http_${status}`;
  let retryable = status >= 500 || status === 429 || status === 408;
  let requestId: string | null = null;
  let message: string | null = null;
  let retryAfter = status === 429 ? seconds(headers?.get('Retry-After') ?? undefined) : null;
  let readable: string[] | null = null;
  let reason: string | null = null;
  let faults: ChecklistFault[] = [];
  try {
    const body: unknown = JSON.parse(text);
    const error = isRecord(body) && isRecord(body.error) ? body.error : null;
    if (error) {
      if (typeof error.code === 'string' && error.code !== '') code = error.code.slice(0, 80);
      if (typeof error.retryable === 'boolean') retryable = error.retryable;
      if (typeof error.request_id === 'string') requestId = error.request_id.slice(0, 80);
      if (typeof error.message === 'string') message = error.message.slice(0, 300);
      if (isRecord(error.details) && typeof error.details.reason === 'string') reason = error.details.reason.slice(0, 80);
      if (status === 429 && isRecord(error.details)) {
        // Both carry the same seconds; take the longer one if they ever disagree.
        const fromBody = seconds(error.details.retry_after_seconds);
        if (fromBody !== null) retryAfter = Math.max(retryAfter ?? 0, fromBody);
      }
      if (isRecord(error.details)) faults = parseFaults(error.details.faults);
      if (isRecord(error.details) && Array.isArray(error.details.readable_folders)) {
        readable = error.details.readable_folders.filter((x): x is string => typeof x === 'string' && x !== '').slice(0, 200);
      }
    }
  } catch { /* non-JSON error body: keep the status-derived defaults */ }
  return new ApiError('http', status, code, retryable, requestId, message, retryAfter, readable, reason, faults);
}

// ---- response validation: anything unexpected is an invalid_response, never a guess ----

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v);
}
function str(v: unknown): string {
  if (typeof v !== 'string' || v === '') throw new TypeError('string');
  return v;
}
function nullableStr(v: unknown): string | null {
  if (v === null || v === undefined) return null;
  return str(v);
}
function int(v: unknown, min = 0): number {
  if (typeof v !== 'number' || !Number.isInteger(v) || v < min) throw new TypeError('integer');
  return v;
}
function nullableInt(v: unknown, min = 0): number | null {
  return v === null || v === undefined ? null : int(v, min);
}
function rec(v: unknown): Record<string, unknown> {
  if (!isRecord(v)) throw new TypeError('object');
  return v;
}
function list<T>(item: (v: unknown) => T) {
  return (v: unknown): T[] => {
    if (!Array.isArray(v)) throw new TypeError('array');
    return v.map(item);
  };
}

// source-roots and providers answer {items: [...]}, never a bare array.
function items<T>(item: (v: unknown) => T) {
  return (v: unknown): T[] => list(item)(rec(v).items);
}

function parseSourceRoot(v: unknown): SourceRoot {
  const o = rec(v);
  return { id: str(o.id), label: str(o.label) };
}
function parseProvider(v: unknown): Provider {
  const o = rec(v);
  return { id: str(o.id), kind: str(o.kind), host: str(o.host) };
}
function parseSource(v: unknown): Source {
  const o = rec(v);
  if (o.kind === 'local') return { kind: 'local', source_root_id: str(o.source_root_id), relative_path: str(o.relative_path) };
  if (o.kind === 'git') return { kind: 'git', provider_id: str(o.provider_id), repository_url: str(o.repository_url), ...(o.branch == null ? {} : { branch: str(o.branch) }) };
  throw new TypeError('source kind');
}
function parseProject(v: unknown): Project {
  const o = rec(v);
  return {
    id: str(o.id),
    name: typeof o.name === 'string' ? o.name : '',
    source: parseSource(o.source),
    revision: int(o.revision, 1),
    source_status: str(o.source_status),
    capability_gaps: list(str)(o.capability_gaps ?? []),
    last_run: o.last_run === null || o.last_run === undefined ? null : parseLastRun(o.last_run),
    role: parseRole(o.role),
    can_run: bool(o.can_run),
    can_manage: bool(o.can_manage),
    can_delete: o.can_delete === true,
    archived_at: o.archived_at == null ? null : date(o.archived_at),
    owner_personal_token: o.owner_personal_token === true,
    ...(o.activity == null ? {} : { activity: parseActivity(o.activity) }),
    ...(o.analysis == null ? {} : { analysis: parseChoices(o.analysis) }),
  };
}
function parseChoices(v: unknown): ProjectChoices {
  const o = rec(v);
  // Older servers and stored records do not send fetch_dependencies: absent means on.
  return { send_source_to_model: bool(o.send_source_to_model), run_build_scripts: bool(o.run_build_scripts), fetch_dependencies: o.fetch_dependencies == null ? true : bool(o.fetch_dependencies),
    ...(o.omit_comment_report_link == null ? {} : { omit_comment_report_link: bool(o.omit_comment_report_link) }),
    ...(o.comment_on_pull_request == null ? {} : { comment_on_pull_request: bool(o.comment_on_pull_request) }),
    ...(o.ignore_repository_settings == null ? {} : { ignore_repository_settings: bool(o.ignore_repository_settings) }),
    ...(typeof o.inline_comment_limit === 'number' && Number.isInteger(o.inline_comment_limit) && o.inline_comment_limit >= 0 ? { inline_comment_limit: o.inline_comment_limit } : {}) };
}
function optionalStr(v: unknown): string | null {
  return typeof v === 'string' && v !== '' ? v : null;
}
function parseSetup(v: unknown): Setup {
  const o = rec(v);
  const d = rec(o.analysis_defaults);
  let model: Setup['model'] = null;
  if (o.model != null) {
    const m = rec(o.model);
    model = { configured: bool(m.configured), id: nullableStr(m.id), probe: nullableStr(m.probe) };
  }
  let git: Setup['git'] = null;
  if (o.git != null) {
    const g = rec(o.git);
    git = { available: bool(g.available), hosts: list(str)(g.hosts ?? []) };
  }
  let tools: Setup['tools'] = null;
  if (o.tools != null) {
    const r = rec(o.tools);
    tools = {
      detected_at: optionalStr(r.detected_at),
      tools: list((x: unknown): SetupTool => {
        const t = rec(x);
        return { name: str(t.name), status: str(t.status), version: optionalStr(t.version), path: optionalStr(t.path), hint: optionalStr(t.hint), reason: optionalStr(t.reason) };
      })(r.tools ?? []),
    };
  }
  const available: Setup['available'] = {};
  if (o.available != null) {
    const a = rec(o.available);
    for (const key of SETUP_AVAILABLE_KEYS) {
      if (a[key] == null) continue;
      const x = rec(a[key]);
      available[key] = { available: bool(x.available), reason: nullableStr(x.reason) };
    }
  }
  let github: Setup['github'] = null;
  if (o.github != null) {
    const g = rec(o.github);
    github = { enabled: bool(g.enabled), host: str(g.host), token: bool(g.token), account: nullableStr(g.account), source: nullableStr(g.source), reason: nullableStr(g.reason) };
  }
  return {
    is_admin: o.is_admin === true,
    service_origin: nullableStr(o.service_origin),
    model, git, readable_folders: list(str)(o.readable_folders ?? []), analysis_defaults: { local: parseChoices(d.local), git: parseChoices(d.git) },
    available, tools, github, github_connections: list(parseSetupGitHub)(o.github_connections ?? []), offline: o.offline === true,
    // Tolerant: a value of another shape is treated as absent, never as a failed answer.
    ...(Array.isArray(o.project_languages) ? { project_languages: o.project_languages.filter((x): x is string => typeof x === 'string').slice(0, 32) } : {}),
  };
}
function parseSetupGitHub(v: unknown): SetupGitHub {
  const g = rec(v);
  return { enabled: bool(g.enabled), host: str(g.host), token: bool(g.token), account: nullableStr(g.account), source: nullableStr(g.source), reason: nullableStr(g.reason) };
}
function parseAgentCounts(v: unknown): AgentCounts {
  const o = rec(v);
  const active = int(o.active), queued = int(o.queued), finished = int(o.finished), failed = int(o.failed);
  const waiting = counts(o.waiting);
  if (failed > finished || Object.values(waiting).reduce((sum, n) => sum + n, 0) !== queued) throw new TypeError('agent counts');
  return { active, queued, finished, failed, recovery_required: int(o.recovery_required), work_ms: int(o.work_ms), wait_ms: int(o.wait_ms),
    waiting, resources: counts(o.resources), active_roles: counts(o.active_roles) };
}
function parseAgentQueue(v: unknown): AgentQueue {
  const o = rec(v);
  return { ...parseAgentCounts(o), max_active_agents: int(o.max_active_agents), max_model_requests: int(o.max_model_requests),
    review_workflow: bool(o.review_workflow), nodes: list(x => ({ ...parseAgentCounts(x), id: str(rec(x).id), name: str(rec(x).name) }))(o.nodes) };
}
function parseSettings(v: unknown): ServiceSettings {
  const o = rec(v);
  return { others_model_review: bool(o.others_model_review), others_build_scripts: bool(o.others_build_scripts),
    ...(o.schedule_skip_unchanged === undefined ? {} : { schedule_skip_unchanged: bool(o.schedule_skip_unchanged) }),
    ...(o.schedule_skip_max_age_hours === undefined ? {} : { schedule_skip_max_age_hours: int(o.schedule_skip_max_age_hours, 1) }),
    updated_at: date(o.updated_at), service_origin: nullableStr(o.service_origin),
    service_addresses: list(parseServiceAddress)(o.service_addresses ?? []),
    ...(o.tls === undefined ? {} : { tls: o.tls === null ? null : parseCertificate(o.tls) }),
    ...(o.agent_queue === undefined ? {} : { agent_queue: parseAgentQueue(o.agent_queue) }),
    ...(o.self_recovery === undefined ? {} : { self_recovery: o.self_recovery === null ? null : parseSelfRecovery(o.self_recovery) }) };
}
function parseCertificate(v: unknown): CertificateStatus {
  const o = rec(v);
  const state = o.state === 'valid' || o.state === 'expiring' || o.state === 'expired' ? o.state : 'unreadable';
  return { path: str(o.path), state, not_after: typeof o.not_after === 'string' ? date(o.not_after) : null,
    days_remaining: typeof o.days_remaining === 'number' ? o.days_remaining : null, reason: typeof o.reason === 'string' ? o.reason : null };
}
function parseSelfRecovery(v: unknown): SelfRecovery {
  const o = rec(v);
  const optDate = (x: unknown) => typeof x === 'string' ? date(x) : null;
  const optStr = (x: unknown) => typeof x === 'string' && x !== '' ? x : null;
  const stop = o.operator_stop == null ? null : rec(o.operator_stop);
  const gave = o.gave_up == null ? null : rec(o.gave_up);
  return {
    recoveries: Array.isArray(o.recoveries) ? o.recoveries.map(x => { const r = rec(x);
      return { noticed_at: date(r.noticed_at), found: Array.isArray(r.found) ? r.found.map(str) : [], unit_result: optStr(r.unit_result), action: str(r.action),
        outcome: str(r.outcome), finished_at: optDate(r.finished_at), running_again_at: optDate(r.running_again_at), detail: optStr(r.detail) }; }) : [],
    operator_stop: stop && { at: date(stop.at), by: str(stop.by) },
    gave_up: gave && { at: date(gave.at), reason: str(gave.reason), attempts: typeof gave.attempts === 'number' ? gave.attempts : 0 },
    record_unreadable: o.record_unreadable === true,
  };
}
function parseRuntimePaths(v: unknown): RuntimePathSettings {
  const o = rec(v);
  function paths(value: unknown): RuntimePaths {
    const source = rec(value);
    const parsed: RuntimePaths = {};
    for (const name of runtimeTools) if (Object.hasOwn(source, name)) parsed[name] = str(source[name]);
    return parsed;
  }
  return { editable: bool(o.editable), auto_detect: bool(o.auto_detect), paths: paths(o.paths), automatic_paths: paths(o.automatic_paths) };
}
function parseOpenCodeSettings(v: unknown): OpenCodeSettings {
  const o = rec(v);
  const field = (name: 'executable' | 'config_file' | 'credential_file' | 'model') => o[name] === '' ? '' : str(o[name]);
  return { executable: field('executable'), config_file: field('config_file'), credential_file: field('credential_file'), model: field('model'),
    opencode_login: o.opencode_login === 'store' || o.opencode_login === 'home' ? o.opencode_login : 'managed',
    opencode_data_dir: typeof o.opencode_data_dir === 'string' ? o.opencode_data_dir : '',
    editable: bool(o.editable), configured: bool(o.configured), effective_model: nullableStr(o.effective_model),
    probe: nullableStr(o.probe), reason: nullableStr(o.reason),
    provider_status: typeof o.provider_status === 'number' && Number.isInteger(o.provider_status) && o.provider_status >= 100 && o.provider_status <= 599 ? o.provider_status : null,
    provider_error: typeof o.provider_error === 'string' && providerErrors.includes(o.provider_error) ? o.provider_error : null,
    models: Array.isArray(o.models) ? o.models.map(m => { const r = rec(m);
      return { id: str(r.id), name: str(r.name), provider: str(r.provider), default: bool(r.default) }; }) : [],
    models_source: o.models_source === 'config_file' || o.models_source === 'default_config' ? o.models_source : 'none',
    models_file: typeof o.models_file === 'string' ? o.models_file : '', models_error: typeof o.models_error === 'string' ? o.models_error : '', models_truncated: o.models_truncated === true };
}
function parseOpenCodeDetection(v: unknown): OpenCodeDetection {
  const o = rec(v);
  const cf = rec(o.config_file);
  const support = (x: unknown): DetectedSupport => x === 'tested' || x === 'untested' ? x : 'unknown';
  return {
    executables: Array.isArray(o.executables) ? o.executables.map(e => { const r = rec(e);
      return { path: str(r.path), version: typeof r.version === 'string' ? r.version : '', support: support(r.support) }; }) : [],
    config_file: { exists: cf.exists === true, name: typeof cf.name === 'string' ? cf.name : '', path: typeof cf.path === 'string' ? cf.path : '',
      models: Array.isArray(cf.models) ? cf.models.map(m => { const r = rec(m);
        return { id: str(r.id), name: str(r.name), provider: str(r.provider), default: bool(r.default) }; }) : [],
      models_truncated: cf.models_truncated === true, models_error: typeof cf.models_error === 'string' ? cf.models_error : '' },
    login: { store_found: rec(o.login).store_found === true },
  };
}
const ADDRESS_KINDS: readonly ServiceAddressKind[] = ['configured', 'this_machine', 'name', 'lan', 'vpn'];
function parseServiceAddress(v: unknown): ServiceAddress {
  const o = rec(v);
  const kind = str(o.kind);
  if (!(ADDRESS_KINDS as readonly string[]).includes(kind)) throw new TypeError('address kind');
  return { origin: str(o.origin), kind: kind as ServiceAddressKind };
}
function date(v: unknown): string {
  const s = str(v);
  if (Number.isNaN(Date.parse(s))) throw new TypeError('date');
  return s;
}
function nullableDate(v: unknown): string | null {
  return v === null || v === undefined ? null : date(v);
}
function counts(v: unknown): Record<string, number> {
  if (v === null || v === undefined) return {};
  const o = rec(v);
  const out: Record<string, number> = {};
  for (const [k, n] of Object.entries(o)) out[k] = int(n);
  return out;
}
function parseStage(v: unknown): StageView {
  const o = rec(v);
  return {
    key: str(o.key),
    state: str(o.state),
    planned: nullableInt(o.planned),
    finished: int(o.finished ?? 0),
    succeeded: int(o.succeeded ?? 0),
    counts: counts(o.counts),
    reasons: list(str)(o.reasons ?? []),
    started_at: nullableDate(o.started_at),
    finished_at: nullableDate(o.finished_at),
    record_status: nullableStr(o.record_status),
    conversation: o.conversation == null ? null : { number: int(rec(o.conversation).number, 1), total: int(rec(o.conversation).total, 1) },
  };
}
// A phase is an optional projection. When a newer server has a different
// mapping, the complete stage list remains available.
function parsePhases(v: unknown, stages: StageView[]): PhaseView[] | undefined {
  if (!Array.isArray(v) || v.length !== phaseKeys.length) return undefined;
  const byKey = new Map(stages.map(s => [s.key, s]));
  const phases: PhaseView[] = [];
  for (const key of phaseKeys) {
    const o = rec(v[phases.length]);
    const ids = list(str)(o.stages);
    const expected = phaseRecords[key];
    if (o.key !== key || ids.length !== expected.length || ids.some((id, i) => id !== expected[i] || !byKey.has(id))) return undefined;
    const planned = nullableInt(o.planned), finished = int(o.finished), succeeded = int(o.succeeded);
    const members = ids.map(id => byKey.get(id)!);
    const total = (field: 'planned' | 'finished' | 'succeeded') => members.reduce((n, s) => n + (s[field] ?? 0), 0);
    if (planned !== (members.some(s => s.planned === null) ? null : total('planned')) ||
        finished !== total('finished') || succeeded !== total('succeeded') || succeeded > finished ||
        (planned !== null && finished > planned)) throw new TypeError('phase counts');
    phases.push({ key, stages: ids, state: str(o.state), planned, finished, succeeded, record_status: nullableStr(o.record_status) });
  }
  return phases;
}
// Shared by project activity and run progress: detail, stages, last_event_at, checked_at.
function parseStageSummary(o: Record<string, unknown>): StageSummary {
  return { detail: str(o.detail), ...parseStageFacts(o) };
}
function parseStageFacts(o: Record<string, unknown>): Omit<StageSummary, 'detail'> {
  const stages = list(parseStage)(o.stages ?? []);
  const phases = parsePhases(o.phases, stages);
  return {
    stages,
    ...(phases && { phases }),
    ...(o.agents === undefined ? {} : { agents: parseAgentCounts(o.agents) }),
    last_event_at: nullableDate(o.last_event_at),
    checked_at: nullableDate(o.checked_at),
  };
}
function parseActivity(v: unknown): ProjectActivity {
  const o = rec(v);
  let run: ProjectActivity['run'] = null;
  if (o.run != null) {
    const r = rec(o.run);
    run = { id: str(r.id), status: str(r.status), requested_at: date(r.requested_at) };
  }
  let lastReport: ProjectActivity['last_report'] = null;
  if (o.last_report != null) {
    const r = rec(o.last_report);
    lastReport = { run_id: str(r.run_id), revision: int(r.revision, 1), published_at: date(r.published_at) };
  }
  return {
    ...parseStageFacts(o),
    // The server sends detail: null exactly when there is no run.
    detail: run === null ? nullableStr(o.detail) : str(o.detail),
    run,
    other_active_runs: int(o.other_active_runs ?? 0),
    ...(o.waiting_reason === undefined ? {} : { waiting_reason: nullableStr(o.waiting_reason) }),
    last_report: lastReport,
  };
}
function parseLastRun(v: unknown): { id: string; status: string } {
  const o = rec(v);
  return { id: str(o.id), status: str(o.status) };
}
function parseDeletion(v: unknown): ProjectDeletion {
  const o = rec(v);
  return {
    project_id: str(o.project_id), project_name: typeof o.project_name === 'string' ? o.project_name : '', requested_at: date(o.requested_at),
    state: str(o.state), phase: str(o.phase), step: int(o.step), steps: int(o.steps, 1),
    runs_total: int(o.runs_total), rows_deleted: int(o.rows_deleted), files_total: int(o.files_total), files_removed: int(o.files_removed),
    files_kept: int(o.files_kept), files_failed: int(o.files_failed), retries: int(o.retries),
    waiting_reason: nullableStr(o.waiting_reason), failure_reason: nullableStr(o.failure_reason), conflict_table: nullableStr(o.conflict_table),
    blocking_runs: o.blocking_runs == null ? [] : list(str)(o.blocking_runs), updated_at: date(o.updated_at), finished_at: nullableDate(o.finished_at),
  };
}
function parseSweep(v: unknown): RetentionSweep {
  const o = rec(v);
  return {
    scope: str(o.scope), node_id: nullableStr(o.node_id), node_name: nullableStr(o.node_name), mode: str(o.mode), older_than_seconds: int(o.older_than_seconds),
    started_at: date(o.started_at), finished_at: nullableDate(o.finished_at), outcome: nullableStr(o.outcome), reason: nullableStr(o.reason),
    candidates: int(o.candidates), candidate_bytes: int(o.candidate_bytes), removed: int(o.removed), removed_bytes: int(o.removed_bytes),
    failed: int(o.failed), more: o.more === true, detail: counts(o.detail),
  };
}
function parseRetention(v: unknown): RetentionStatus {
  const o = rec(v);
  return {
    mode: nullableStr(o.mode), every_seconds: nullableInt(o.every_seconds), older_than_seconds: nullableInt(o.older_than_seconds),
    controller: o.controller == null ? null : parseSweep(o.controller), nodes: o.nodes == null ? [] : list(parseSweep)(o.nodes),
    files_queued: int(o.files_queued), files_failed: int(o.files_failed), deletions_running: int(o.deletions_running), deletions_failed: int(o.deletions_failed),
  };
}
function parseRunListItem(v: unknown): RunListItem {
  const o = rec(v);
  const n = (x: unknown) => (x == null ? null : int(x, 0));
  return {
    id: str(o.id),
    status: str(o.status),
    profile: nullableStr(o.profile),
    trigger: parseTrigger(o.trigger),
    pull_request: n(o.pull_request),
    created_at: date(o.created_at),
    started_at: nullableDate(o.started_at),
    finished_at: nullableDate(o.finished_at),
    duration_seconds: n(o.duration_seconds),
    source_revision: nullableStr(o.source_revision),
    quality_verdict: nullableStr(o.quality_verdict),
    has_report: bool(o.has_report),
    report_revision: n(o.report_revision),
    ...(o.basis_run_id == null ? {} : { basis_run_id: str(o.basis_run_id) }),
  };
}
function parseRunListPage(v: unknown): RunListPage {
  const o = rec(v);
  return { items: list(parseRunListItem)(o.items), next_cursor: nullableStr(o.next_cursor) };
}
const TREND_STATES = ['new', 'persisting', 'changed', 'absent_unverified', 'resolved_observed'] as const;
const TREND_WITHOUT_REPORT = ['no_report', 'report_unreadable', 'not_computed_yet'];
function parseTrendPoint(v: unknown): TrendPoint {
  const o = rec(v);
  const n = (x: unknown) => (x == null ? null : int(x, 0));
  let report: TrendPoint['report'] = null;
  if (o.report != null) {
    const r = rec(o.report);
    let summary: TrendSummary | null = null;
    if (r.summary != null) {
      const s = rec(r.summary);
      summary = { total_findings: int(s.total_findings), actionable_findings: int(s.actionable_findings), pending_candidates: int(s.pending_candidates),
        refuted_findings: int(s.refuted_findings), hidden_findings: int(s.hidden_findings) };
    }
    report = { revision: int(r.revision, 1), status: str(r.status), quality_verdict: str(r.quality_verdict), published_at: date(r.published_at), ai_review: str(r.ai_review), summary,
      merged_findings: r.merged_findings == null ? 0 : int(r.merged_findings), carried_findings: r.carried_findings == null ? 0 : int(r.carried_findings) };
    // A failed or cancelled report shows no counts; a published completed or partial one does.
    if ((summary === null) !== (report.status === 'failed' || report.status === 'cancelled')) throw new TypeError('trend summary');
  }
  let baseline: TrendPoint['baseline'] = null;
  if (o.baseline != null) {
    const b = rec(o.baseline);
    baseline = { run_id: str(b.run_id), revision: int(b.revision, 1), status: str(b.status) };
  }
  let change: TrendChange | null = null;
  if (o.change != null) {
    const c = rec(o.change);
    const raw = rec(c.counts);
    const counts = Object.fromEntries(TREND_STATES.map(s => [s, int(raw[s])])) as TrendChange['counts'];
    change = { counts, new: int(c.new), new_left_out: int(c.new_left_out) };
    // The counted and the left-out new entries are the comparison's new entries.
    if (change.new + change.new_left_out !== counts.new) throw new TypeError('trend change');
  }
  const comparable = bool(o.comparable);
  const reason = nullableStr(o.not_comparable_reason);
  // Numbers only for a compared point, and a reason exactly when there are none. A point without
  // a report says why: none published, unreadable, or not computed before the server's deadline.
  if (comparable !== (change !== null) || comparable === (reason !== null)) throw new TypeError('trend point');
  if (report === null ? !TREND_WITHOUT_REPORT.includes(reason ?? '') : reason === 'no_report' || reason === 'report_unreadable') throw new TypeError('trend report');
  if (baseline !== null && report === null) throw new TypeError('trend baseline');
  return {
    run_id: str(o.run_id),
    status: str(o.status),
    pull_request: n(o.pull_request),
    profile: str(o.profile),
    scope: str(o.scope),
    created_at: date(o.created_at),
    started_at: nullableDate(o.started_at),
    finished_at: nullableDate(o.finished_at),
    duration_seconds: n(o.duration_seconds),
    report,
    baseline,
    comparable,
    not_comparable_reason: reason,
    change,
  };
}
function parseProjectTrend(v: unknown): ProjectTrend {
  const o = rec(v);
  const trend = { project_id: str(o.project_id), limit: int(o.limit, 1), points: list(parseTrendPoint)(o.points), more: bool(o.more), partial: bool(o.partial) };
  if (trend.partial !== trend.points.some(p => p.not_comparable_reason === 'not_computed_yet')) throw new TypeError('trend partial');
  return trend;
}
function parseProjectPage(v: unknown): ProjectPage {
  const o = rec(v);
  return { items: list(parseProject)(o.items), next_cursor: nullableStr(o.next_cursor) };
}
function parseAck(v: unknown): RunAck {
  const o = rec(v);
  return { id: str(o.id), status: str(o.status), version: int(o.version, 1), url: nullableStr(o.url) };
}
function parseRetryAck(v: unknown): RetryAck {
  return { ...parseAck(v), retry: str(rec(v).retry) };
}
function parseRecoveryAck(v: unknown): RecoveryAck {
  const o = rec(v);
  return { ...parseRetryAck(v), attempt_id: str(o.attempt_id), epoch: int(o.epoch, 1) };
}
function parsePlanChange(v: unknown): PlanChange {
  const o = rec(v);
  return { revision: int(o.revision, 2), reason: str(o.reason), stage: nullableStr(o.stage), weight: int(o.weight, 1), planned_weight: int(o.planned_weight, 1), recorded_at: nullableDate(o.recorded_at) };
}
function parseTrigger(v: unknown): RunTrigger {
  const o = rec(v);
  return {
    kind: str(o.kind),
    ...(o.schedule_id == null ? {} : { schedule_id: str(o.schedule_id) }),
    ...(o.scheduled_for == null ? {} : { scheduled_for: date(o.scheduled_for) }),
  };
}
// Also parses the run.view event of the run event stream (the same document).
export function parseRun(v: unknown): RunView {
  const o = rec(v);
  const p = rec(o.progress);
  const percent = p.estimated_percent === null || p.estimated_percent === undefined ? null : p.estimated_percent;
  if (percent !== null && (typeof percent !== 'number' || percent < 0 || percent > 100)) throw new TypeError('percent');
  return {
    id: str(o.id),
    project_id: str(o.project_id),
    status: str(o.status),
    version: int(o.version, 1),
    ...(o.event_sequence === undefined ? {} : { event_sequence: int(o.event_sequence) }),
    ...(o.trigger == null ? {} : { trigger: parseTrigger(o.trigger) }),
    ...(o.created_at == null ? {} : { created_at: date(o.created_at) }),
    ...(o.started_at === undefined ? {} : { started_at: nullableDate(o.started_at) }),
    ...(o.finished_at === undefined ? {} : { finished_at: nullableDate(o.finished_at) }),
    ...(o.duration_seconds === undefined ? {} : { duration_seconds: o.duration_seconds === null ? null : int(o.duration_seconds, 0) }),
    snapshot_id: nullableStr(o.snapshot_id),
    quality_verdict: nullableStr(o.quality_verdict),
    ...(o.report == null ? {} : {reportRevision:int(rec(o.report).revision, 1)}),
    ...(o.raw_evidence_removed_at == null ? {} : { raw_evidence_removed_at: date(o.raw_evidence_removed_at) }),
    ...(o.pull_request == null ? {} : { pull_request: parseRunPullRequest(o.pull_request) }),
    ...(o.skip == null ? {} : { skip: parseRunSkip(o.skip) }),
    ...(o.operator_recoveries == null ? {} : { operator_recoveries: list(parseOperatorRecovery)(o.operator_recoveries) }),
    ...(o.source_credential == null ? {} : { source_credential: { kind: str(rec(o.source_credential).kind), host: str(rec(o.source_credential).host) } }),
    ...(o.recovery == null ? {} : { recovery: parseRunRecovery(o.recovery) }),
    progress: {
      stage: typeof p.stage === 'string' ? p.stage : '',
      plan_revision: nullableInt(p.plan_revision, 1),
      completed_tasks: int(p.completed_tasks),
      total_tasks: nullableInt(p.total_tasks),
      estimated_percent: percent,
      waiting_reason: nullableStr(p.waiting_reason),
      ...(p.detail == null ? {} : { stages: parseStageSummary(p) }),
      ...(p.planned_weight === undefined ? {} : { planned_weight: nullableInt(p.planned_weight) }),
      ...(p.finished_weight === undefined ? {} : { finished_weight: nullableInt(p.finished_weight) }),
      ...(p.weight_basis === undefined ? {} : { weight_basis: nullableStr(p.weight_basis) }),
      ...(p.plan_changes === undefined ? {} : { plan_changes: list(parsePlanChange)(p.plan_changes) }),
    },
  };
}
function parseOperatorRecovery(v: unknown): OperatorRecovery {
  const o = rec(v);
  return {
    attempt_id: str(o.attempt_id), confirmed_at: date(o.confirmed_at), node_state: str(o.node_state), node_code: nullableStr(o.node_code),
    verification: nullableStr(o.verification), processes_alive: int(o.processes_alive), answered_at: nullableDate(o.answered_at),
    ...(o.node_id == null ? {} : { node_id: str(o.node_id) }),
    ...(o.node_name === undefined ? {} : { node_name: nullableStr(o.node_name) }),
    ...(o.lease_epoch == null ? {} : { lease_epoch: int(o.lease_epoch, 1) }),
  };
}
function parseRunRecovery(v: unknown): RunRecovery {
  const o = rec(v);
  return {
    attempt_id: str(o.attempt_id), cause: str(o.cause),
    cleanup_notes: o.cleanup_notes == null ? [] : list((n: unknown) => {
      const x = rec(n);
      return { ...(x.task_key == null ? {} : { task_key: str(x.task_key) }), code: str(x.code) };
    })(o.cleanup_notes),
    ...(o.on_confirm == null ? {} : { on_confirm: str(o.on_confirm) }),
  };
}
function parseRunSkip(v: unknown): RunSkip {
  const o = rec(v);
  return { reason: str(o.reason), basis_run_id: str(o.basis_run_id), basis_report_revision: o.basis_report == null ? null : int(rec(o.basis_report).revision, 1) };
}
function parseOccurrence(v: unknown): ScheduleOccurrence {
  const o = rec(v);
  return { scheduled_for: date(o.scheduled_for), state: str(o.state), reason: nullableStr(o.reason), missed_from: nullableDate(o.missed_from), decided_at: date(o.decided_at), run_id: nullableStr(o.run_id),
    ...(o.run_status === undefined ? {} : { run_status: nullableStr(o.run_status) }),
    ...(o.basis_run_id === undefined ? {} : { basis_run_id: nullableStr(o.basis_run_id) }),
    ...(o.inputs_reason === undefined ? {} : { inputs_reason: nullableStr(o.inputs_reason) }) };
}
function bool(v: unknown): boolean {
  if (typeof v !== 'boolean') throw new TypeError('boolean');
  return v;
}
function parseSchedule(v: unknown): Schedule {
  const o = rec(v);
  let pending: Schedule['pending_occurrence'] = null;
  if (o.pending_occurrence != null) {
    const q = rec(o.pending_occurrence);
    pending = { scheduled_for: date(q.scheduled_for), missed_from: nullableDate(q.missed_from) };
  }
  return {
    id: str(o.id),
    project_id: str(o.project_id),
    cron: str(o.cron),
    timezone: str(o.timezone),
    overlap: str(o.overlap),
    misfire: str(o.misfire),
    ...(o.run == null ? {} : { run: { profile: str(rec(o.run).profile) } }),
    enabled: bool(o.enabled),
    version: int(o.version, 1),
    next_run_at: nullableDate(o.next_run_at),
    created_at: date(o.created_at),
    updated_at: date(o.updated_at),
    last_occurrence: o.last_occurrence == null ? null : parseOccurrence(o.last_occurrence),
    pending_occurrence: pending,
    ...(o.skip_unchanged === undefined ? {} : { skip_unchanged: o.skip_unchanged === null ? null : bool(o.skip_unchanged) }),
    ...(o.skips_unchanged === undefined ? {} : { skips_unchanged: bool(o.skips_unchanged) }),
  };
}
function parseScheduleList(v: unknown): ScheduleList {
  const o = rec(v);
  return { items: list(parseSchedule)(o.items), can_manage: bool(o.can_manage) };
}
