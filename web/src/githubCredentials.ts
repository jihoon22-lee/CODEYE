// The platform GitHub credentials of the installation as GET /api/v1/admin/github-credentials
// reports them (api/openapi.yaml GitHubCredential). No token is ever part of them.

export type GitHubCheck = {
  result: string;
  checked_at: string;
  checked_by: 'start' | 'administrator';
  checked_by_user_id: string | null;
  checked_by_username: string | null;
};

export type GitHubCredential = {
  host: string;
  kind: string | null;
  state: string;
  reason: string | null;
  token_file: string | null;
  source: string;
  config_source: string | null;
  account: string | null;
  last_check: GitHubCheck | null;
  can_check: boolean;
  can_save: boolean;
  can_remove: boolean;
  check_available_at: string | null;
  // How many accounts keep a personal token for this host (who, and the tokens, are never shown).
  personal_tokens?: number;
};

export type GitHubCredentials = { managed: boolean; check_interval_seconds: number; items: GitHubCredential[] };

function rec(v: unknown): Record<string, unknown> {
  if (typeof v !== 'object' || v === null || Array.isArray(v)) throw new TypeError('object');
  return v as Record<string, unknown>;
}
function str(v: unknown): string {
  if (typeof v !== 'string' || v === '') throw new TypeError('string');
  return v;
}
const nullableStr = (v: unknown): string | null => (v === null ? null : str(v));
function date(v: unknown): string {
  const s = str(v);
  if (Number.isNaN(Date.parse(s))) throw new TypeError('date');
  return s;
}
function bool(v: unknown): boolean {
  if (typeof v !== 'boolean') throw new TypeError('boolean');
  return v;
}

function parseCheck(v: unknown): GitHubCheck | null {
  if (v === null) return null;
  const o = rec(v);
  const by = o.checked_by;
  if (by !== 'start' && by !== 'administrator') throw new TypeError('checked_by');
  return { result: str(o.result), checked_at: date(o.checked_at), checked_by: by, checked_by_user_id: nullableStr(o.checked_by_user_id), checked_by_username: nullableStr(o.checked_by_username) };
}

export function parseGitHubCredential(v: unknown): GitHubCredential {
  const o = rec(v);
  return {
    host: str(o.host), kind: nullableStr(o.kind), state: str(o.state), reason: nullableStr(o.reason), token_file: nullableStr(o.token_file),
    source: str(o.source), config_source: nullableStr(o.config_source), account: nullableStr(o.account), last_check: parseCheck(o.last_check),
    can_check: bool(o.can_check), can_save: bool(o.can_save), can_remove: bool(o.can_remove),
    check_available_at: o.check_available_at === null ? null : date(o.check_available_at),
    ...(typeof o.personal_tokens === 'number' && Number.isInteger(o.personal_tokens) && o.personal_tokens >= 0 ? { personal_tokens: o.personal_tokens } : {}),
  };
}

export function parseGitHubCredentials(v: unknown): GitHubCredentials {
  const o = rec(v);
  const items = o.items;
  if (!Array.isArray(items)) throw new TypeError('array');
  const interval = o.check_interval_seconds;
  if (typeof interval !== 'number' || !Number.isInteger(interval) || interval < 1) throw new TypeError('interval');
  return { managed: bool(o.managed), check_interval_seconds: interval, items: items.map(parseGitHubCredential) };
}

// What the platform credential may do on a repository as GET /api/v1/admin/github-credentials/permissions
// reports it (api/openapi.yaml GitHubPermissionCheck). States and reasons are open strings here: an
// unknown one is shown as it is, never as granted.

export type GitHubCapability = { name: string; state: string; reason: string };

export type GitHubInstallation = { repository_selection: string; total_count: number; includes_repository: boolean | null };

export type GitHubPermissionCheck = {
  host: string;
  repository: string | null;
  checked_at: string;
  token_kind: string;
  scopes: string[] | null;
  account: string | null;
  installation: GitHubInstallation | null;
  capabilities: GitHubCapability[];
};

function text(v: unknown): string {
  if (typeof v !== 'string') throw new TypeError('string');
  return v;
}

export function parseGitHubCapability(v: unknown): GitHubCapability {
  const o = rec(v);
  return { name: str(o.name), state: str(o.state), reason: str(o.reason) };
}

// One capability for a project's managers: whose credential does that work (platform, personal: the
// owner's token, none: no stored token). The answer names no account, scope or token kind.
export type ProjectGitHubCapability = GitHubCapability & { credential: string };

// GET /api/v1/projects/{id}/github-permissions. unavailable_reason: the project has no GitHub
// repository to check (the capabilities are then empty). checked_at is null when GitHub was not asked.
export type ProjectGitHubPermissions = {
  host: string | null;
  repository: string | null;
  unavailable_reason: string | null;
  checked_at: string | null;
  capabilities: ProjectGitHubCapability[];
};

export function parseProjectGitHubPermissions(v: unknown): ProjectGitHubPermissions {
  const o = rec(v);
  if (!Array.isArray(o.capabilities)) throw new TypeError('array');
  return {
    host: nullableStr(o.host), repository: nullableStr(o.repository), unavailable_reason: nullableStr(o.unavailable_reason),
    checked_at: o.checked_at === null ? null : date(o.checked_at),
    capabilities: o.capabilities.map(c => ({ ...parseGitHubCapability(c), credential: str(rec(c).credential) })),
  };
}

export function parseGitHubPermissionCheck(v: unknown): GitHubPermissionCheck {
  const o = rec(v);
  if (!Array.isArray(o.capabilities)) throw new TypeError('array');
  let scopes: string[] | null = null;
  if (o.scopes !== null) {
    if (!Array.isArray(o.scopes)) throw new TypeError('array');
    scopes = o.scopes.map(str);
  }
  let installation: GitHubInstallation | null = null;
  if (o.installation !== null) {
    const i = rec(o.installation);
    const count = i.total_count;
    if (typeof count !== 'number' || !Number.isInteger(count) || count < 0) throw new TypeError('count');
    const includes = i.includes_repository;
    if (includes !== null && typeof includes !== 'boolean') throw new TypeError('boolean');
    installation = { repository_selection: text(i.repository_selection), total_count: count, includes_repository: includes };
  }
  return {
    host: str(o.host), repository: nullableStr(o.repository), checked_at: date(o.checked_at), token_kind: str(o.token_kind),
    scopes, account: nullableStr(o.account), installation, capabilities: o.capabilities.map(parseGitHubCapability),
  };
}
