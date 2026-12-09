// The caller's own personal Git access tokens as GET /api/v1/account/git-credentials
// reports them (api/openapi.yaml GitCredential, docs/GITHUB.md#개인-토큰). No token is ever part of them.

export type GitCredentialCheck = { result: string; checked_at: string };

export type GitCredential = {
  host: string;
  // none, valid, rejected or unavailable; an unknown value is shown as it is.
  state: string;
  login: string | null;
  token_kind: string | null;
  last_check: GitCredentialCheck | null;
  saved_at: string | null;
  can_save: boolean;
  check_available_at: string | null;
  // The service's own agent can fetch with a personal token now; while false, analyses that read
  // with one wait (personal_token_not_available_on_node).
  personal_fetch_available: boolean;
};

export type GitCredentials = { items: GitCredential[]; personal_fetch_available: boolean };

function rec(v: unknown): Record<string, unknown> {
  if (typeof v !== 'object' || v === null || Array.isArray(v)) throw new TypeError('object');
  return v as Record<string, unknown>;
}
function str(v: unknown): string {
  if (typeof v !== 'string' || v === '') throw new TypeError('string');
  return v;
}
const nullableStr = (v: unknown): string | null => (v === null || v === undefined ? null : str(v));
function date(v: unknown): string {
  const s = str(v);
  if (Number.isNaN(Date.parse(s))) throw new TypeError('date');
  return s;
}
const nullableDate = (v: unknown): string | null => (v === null || v === undefined ? null : date(v));

export function parseGitCredential(v: unknown): GitCredential {
  const o = rec(v);
  if (typeof o.can_save !== 'boolean' || typeof o.personal_fetch_available !== 'boolean') throw new TypeError('boolean');
  let check: GitCredentialCheck | null = null;
  if (o.last_check != null) {
    const c = rec(o.last_check);
    check = { result: str(c.result), checked_at: date(c.checked_at) };
  }
  return {
    host: str(o.host), state: str(o.state), login: nullableStr(o.login), token_kind: nullableStr(o.token_kind), last_check: check,
    saved_at: nullableDate(o.saved_at), can_save: o.can_save, check_available_at: nullableDate(o.check_available_at),
    personal_fetch_available: o.personal_fetch_available,
  };
}

export function parseGitCredentials(v: unknown): GitCredentials {
  const o = rec(v);
  if (!Array.isArray(o.items)) throw new TypeError('array');
  if (typeof o.personal_fetch_available !== 'boolean') throw new TypeError('boolean');
  return { items: o.items.map(parseGitCredential), personal_fetch_available: o.personal_fetch_available };
}
