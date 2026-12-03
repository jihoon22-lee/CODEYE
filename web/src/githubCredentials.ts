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
  account: string | null;
  last_check: GitHubCheck | null;
  can_check: boolean;
  check_available_at: string | null;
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
    source: str(o.source), account: nullableStr(o.account), last_check: parseCheck(o.last_check), can_check: bool(o.can_check),
    check_available_at: o.check_available_at === null ? null : date(o.check_available_at),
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
