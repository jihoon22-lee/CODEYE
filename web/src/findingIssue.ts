// The fix request and the GitHub issue of one finding (docs/API.md#발견의-수정-요청문과-github-이슈).
// Both texts are built by the server from the stored report; the browser only shows and copies them.

export type FixRequestText = { title: string; body: string };

export type FindingIssue = {
  number: number;
  url: string;
  host: string;
  repository: string;
  created_by: string;
  created_at: string;
  run_id: string;
  revision: number;
  finding_id: string;
  include_code: boolean; // what the attempt that made the issue sent
};

export type FindingIssuePreview = { title: string; body: string; include_code: boolean; repository: string; host: string };

// The write_issues permission check behind the button (docs/GITHUB.md#권한-확인). state and reason are
// open strings; only missing takes the button away, and that is the server's decision (can_create).
export type FindingIssuePermission = { state: string; reason: string; token_kind: string; checked_at: string };

export type FindingIssueState = {
  issue: FindingIssue | null;
  can_create: boolean;
  unavailable_reason: string | null; // open string: an unknown reason is shown with a generic text
  preview: FindingIssuePreview | null;
  github_permission?: FindingIssuePermission | null;
};

export type FindingIssueCreated = { issue: FindingIssue; created: boolean; adopted: boolean; existing: boolean };

const finding = (runID: string, findingID: string) => `/api/v1/runs/${encodeURIComponent(runID)}/findings/${encodeURIComponent(findingID)}`;

export function fixRequestURL(runID: string, findingID: string, revision: number, current: string | null): string {
  const q = new URLSearchParams({ revision: String(revision) });
  if (current) q.set('current', current);
  return `${finding(runID, findingID)}/fix-request?${q}`;
}

export function findingIssueURL(runID: string, findingID: string, revision?: number, includeCode?: boolean): string {
  const q = new URLSearchParams();
  if (revision !== undefined) q.set('revision', String(revision));
  if (includeCode) q.set('include_code', 'true');
  const query = q.toString();
  return `${finding(runID, findingID)}/issue${query ? `?${query}` : ''}`;
}

function rec(v: unknown): Record<string, unknown> {
  if (typeof v !== 'object' || v === null || Array.isArray(v)) throw new TypeError('object');
  return v as Record<string, unknown>;
}
function str(v: unknown): string {
  if (typeof v !== 'string' || v === '') throw new TypeError('string');
  return v;
}
function text(v: unknown): string {
  if (typeof v !== 'string') throw new TypeError('string');
  return v;
}
function int(v: unknown): number {
  if (typeof v !== 'number' || !Number.isInteger(v) || v < 1) throw new TypeError('integer');
  return v;
}
function bool(v: unknown): boolean {
  if (typeof v !== 'boolean') throw new TypeError('boolean');
  return v;
}
// Only an https address of the issue is offered as a link.
function httpsURL(v: unknown): string {
  const s = str(v);
  if (!/^https:\/\//.test(s)) throw new TypeError('url');
  return s;
}

export function parseFixRequest(v: unknown): FixRequestText {
  const o = rec(v);
  return { title: text(o.title), body: str(o.body) };
}

function parseIssue(v: unknown): FindingIssue {
  const o = rec(v);
  return {
    number: int(o.number), url: httpsURL(o.url), host: str(o.host), repository: str(o.repository), created_by: text(o.created_by),
    created_at: str(o.created_at), run_id: str(o.run_id), revision: int(o.revision), finding_id: str(o.finding_id),
    include_code: bool(o.include_code),
  };
}

function parsePermission(v: unknown): FindingIssuePermission {
  const o = rec(v);
  return { state: str(o.state), reason: str(o.reason), token_kind: str(o.token_kind), checked_at: str(o.checked_at) };
}

export function parseFindingIssueState(v: unknown): FindingIssueState {
  const o = rec(v);
  let preview: FindingIssuePreview | null = null;
  if (o.preview !== null && o.preview !== undefined) {
    const p = rec(o.preview);
    preview = { title: str(p.title), body: str(p.body), include_code: bool(p.include_code), repository: str(p.repository), host: str(p.host) };
  }
  return {
    issue: o.issue === null || o.issue === undefined ? null : parseIssue(o.issue),
    can_create: bool(o.can_create),
    unavailable_reason: o.unavailable_reason === null || o.unavailable_reason === undefined ? null : str(o.unavailable_reason),
    preview,
    github_permission: o.github_permission === null || o.github_permission === undefined ? null : parsePermission(o.github_permission),
  };
}

export function parseFindingIssueCreated(v: unknown): FindingIssueCreated {
  const o = rec(v);
  return { issue: parseIssue(o.issue), created: o.created === true, adopted: o.adopted === true, existing: o.existing === true };
}
